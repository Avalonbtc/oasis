import { useEffect, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';

interface TelemetryDeltaItem {
  id: string;
  system?: unknown;
  mining?: unknown;
  system_observed_at?: string;
  mining_observed_at?: string;
  last_heartbeat_at?: string;
}

interface MachineStatusEventPayload {
  machine_id?: string;
  MachineID?: string;
  online?: boolean;
  Online?: boolean;
  offline_since?: string | null;
  OfflineSince?: string | null;
  offline_reason?: string;
  OfflineReason?: string;
  at?: string;
  At?: string;
}

interface MachineLike {
  id: string;
  status?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface OasisStreamStatus {
  connected: boolean;
  reconnecting: boolean;
}

function mergeDeltaIntoMachine(m: MachineLike, d: TelemetryDeltaItem): MachineLike {
  const prevStatus = m.status ?? {};
  // Prevent a late telemetry.delta frame from flipping a freshly-offline machine back to green.
  if (prevStatus.online === false && typeof prevStatus.offline_since === 'string') {
    const offMs = Date.parse(prevStatus.offline_since);
    const hbMs = d.last_heartbeat_at ? Date.parse(d.last_heartbeat_at) : NaN;
    if (Number.isFinite(offMs) && (!Number.isFinite(hbMs) || hbMs <= offMs)) {
      return m;
    }
  }
  const nextStatus: Record<string, unknown> = {
    ...prevStatus,
    online: true,
    offline_since: null,
    offline_reason: '',
  };
  if (d.system !== undefined) nextStatus.system = d.system;
  if (d.mining !== undefined) nextStatus.mining = d.mining;
  if (d.system_observed_at) nextStatus.system_observed_at = d.system_observed_at;
  if (d.mining_observed_at) nextStatus.mining_observed_at = d.mining_observed_at;
  if (d.last_heartbeat_at) nextStatus.last_heartbeat_at = d.last_heartbeat_at;
  return { ...m, status: nextStatus };
}

function patchStatusIntoMachine(
  m: MachineLike,
  online: boolean,
  offlineSince?: string | null,
  offlineReason?: string,
  at?: string,
): MachineLike {
  const prevStatus = m.status ?? {};
  const nextStatus: Record<string, unknown> = {
    ...prevStatus,
    online,
  };
  if (online) {
    nextStatus.offline_since = null;
    nextStatus.offline_reason = '';
    if (at) {
      nextStatus.last_online_at = at;
      nextStatus.last_heartbeat_at = at;
    }
  } else {
    nextStatus.offline_since = offlineSince ?? at ?? prevStatus.offline_since ?? new Date().toISOString();
    nextStatus.offline_reason = offlineReason || prevStatus.offline_reason || 'heartbeat_timeout';
  }
  return { ...m, status: nextStatus };
}

/**
 * Subscribes to /api/v1/stream (SSE):
 * - Applies 5s `telemetry.delta` frames directly into React Query caches (0 extra HTTP polls).
 * - Immediately patches `machine.status` online/offline transitions at 0ms and follows up with refetch.
 * - Tracks live connection state and force-refreshes telemetry on reconnect so stale caches never masquerade as online.
 */
export function useOasisStream(enabled: boolean): OasisStreamStatus {
  const queryClient = useQueryClient();
  const [status, setStatus] = useState<OasisStreamStatus>({
    connected: true,
    reconnecting: false,
  });

  useEffect(() => {
    if (!enabled) {
      setStatus({ connected: true, reconnecting: false });
      return;
    }

    const initialOffline = typeof navigator !== 'undefined' && navigator.onLine === false;
    setStatus({ connected: !initialOffline, reconnecting: initialOffline });

    const source = new EventSource('/api/v1/stream', { withCredentials: true });
    let statusTimer: number | null = null;
    let eventTimer: number | null = null;
    let jobTimer: number | null = null;
    let hadError = initialOffline;
    let hasOpenedOnce = false;

    const refreshFleetState = () => {
      if (document.hidden) return;
      void queryClient.invalidateQueries({ queryKey: ['telemetry'] });
      void queryClient.invalidateQueries({
        predicate: (q) => q.queryKey[0] === 'machines' && q.queryKey.length === 2,
      });
    };

    const onOpen = () => {
      const shouldRefresh = hadError || hasOpenedOnce;
      hadError = false;
      hasOpenedOnce = true;
      setStatus({ connected: true, reconnecting: false });
      if (shouldRefresh) {
        refreshFleetState();
      }
    };

    const onError = () => {
      hadError = true;
      setStatus({ connected: false, reconnecting: true });
    };

    const onBrowserOffline = () => {
      hadError = true;
      setStatus({ connected: false, reconnecting: true });
    };

    const onBrowserOnline = () => {
      refreshFleetState();
    };

    const onDelta = (ev: Event) => {
      if (document.hidden) return;
      let parsed: { items?: TelemetryDeltaItem[] } | null = null;
      try {
        parsed = JSON.parse((ev as MessageEvent<string>).data) as { items?: TelemetryDeltaItem[] };
      } catch {
        return;
      }
      const items = parsed?.items;
      if (!Array.isArray(items) || items.length === 0) return;

      const byId = new Map<string, TelemetryDeltaItem>();
      for (const it of items) {
        if (it?.id) byId.set(it.id, it);
      }
      if (byId.size === 0) return;

      queryClient.setQueryData(
        ['telemetry'],
        (old: { machines?: MachineLike[]; online_count?: number; total_count?: number } | undefined) => {
          if (!old || !Array.isArray(old.machines)) return old;
          let changed = false;
          const nextMachines = old.machines.map((m) => {
            const d = byId.get(m.id);
            if (!d) return m;
            const next = mergeDeltaIntoMachine(m, d);
            if (next !== m) changed = true;
            return next;
          });
          if (!changed) return old;
          const onlineCount = nextMachines.reduce((acc, m) => acc + (m.status?.online ? 1 : 0), 0);
          return { ...old, machines: nextMachines, online_count: onlineCount };
        },
      );

      for (const [id, d] of byId.entries()) {
        if (queryClient.getQueryData(['machines', id])) {
          queryClient.setQueryData(['machines', id], (old: MachineLike | undefined) => {
            if (!old || typeof old !== 'object') return old;
            return mergeDeltaIntoMachine(old, d);
          });
        }
      }
    };

    const onStatus = (ev: Event) => {
      let parsed: MachineStatusEventPayload | null = null;
      try {
        parsed = JSON.parse((ev as MessageEvent<string>).data) as MachineStatusEventPayload;
      } catch {
        parsed = null;
      }
      const id = parsed?.machine_id ?? parsed?.MachineID;
      const online = typeof parsed?.online === 'boolean'
        ? parsed.online
        : typeof parsed?.Online === 'boolean'
          ? parsed.Online
          : undefined;
      if (id && typeof online === 'boolean') {
        const offlineSince = parsed?.offline_since ?? parsed?.OfflineSince;
        const offlineReason = parsed?.offline_reason ?? parsed?.OfflineReason;
        const at = parsed?.at ?? parsed?.At;

        queryClient.setQueryData(
          ['telemetry'],
          (old: { machines?: MachineLike[]; online_count?: number; total_count?: number } | undefined) => {
            if (!old || !Array.isArray(old.machines)) return old;
            let changed = false;
            const nextMachines = old.machines.map((m) => {
              if (m.id !== id) return m;
              changed = true;
              return patchStatusIntoMachine(m, online, offlineSince, offlineReason, at);
            });
            if (!changed) return old;
            const onlineCount = nextMachines.reduce((acc, m) => acc + (m.status?.online ? 1 : 0), 0);
            return { ...old, machines: nextMachines, online_count: onlineCount };
          },
        );
        if (queryClient.getQueryData(['machines', id])) {
          queryClient.setQueryData(['machines', id], (old: MachineLike | undefined) => {
            if (!old || typeof old !== 'object') return old;
            return patchStatusIntoMachine(old, online, offlineSince, offlineReason, at);
          });
        }
      }

      if (document.hidden || statusTimer !== null) return;
      statusTimer = window.setTimeout(() => {
        statusTimer = null;
        refreshFleetState();
      }, 1200);
    };
    const onEvent = () => {
      if (document.hidden || eventTimer !== null) return;
      eventTimer = window.setTimeout(() => {
        eventTimer = null;
        if (document.hidden) return;
        void queryClient.invalidateQueries({
          predicate: (q) =>
            q.queryKey[0] === 'machines' &&
            (q.queryKey.length === 2 ||
              q.queryKey[2] === 'recent-unread' ||
              q.queryKey[2] === 'messages'),
        });
      }, 2500);
    };
    const onJob = () => {
      if (document.hidden || jobTimer !== null) return;
      jobTimer = window.setTimeout(() => {
        jobTimer = null;
        if (document.hidden) return;
        void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      }, 1500);
    };
    const onVisibility = () => {
      if (!document.hidden) {
        refreshFleetState();
        void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      }
    };

    source.addEventListener('open', onOpen);
    source.addEventListener('error', onError);
    source.addEventListener('telemetry.delta', onDelta);
    source.addEventListener('machine.status', onStatus);
    source.addEventListener('machine.event', onEvent);
    source.addEventListener('job.status', onJob);
    window.addEventListener('offline', onBrowserOffline);
    window.addEventListener('online', onBrowserOnline);
    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      if (statusTimer !== null) window.clearTimeout(statusTimer);
      if (eventTimer !== null) window.clearTimeout(eventTimer);
      if (jobTimer !== null) window.clearTimeout(jobTimer);
      source.removeEventListener('open', onOpen);
      source.removeEventListener('error', onError);
      source.removeEventListener('telemetry.delta', onDelta);
      source.removeEventListener('machine.status', onStatus);
      source.removeEventListener('machine.event', onEvent);
      source.removeEventListener('job.status', onJob);
      window.removeEventListener('offline', onBrowserOffline);
      window.removeEventListener('online', onBrowserOnline);
      document.removeEventListener('visibilitychange', onVisibility);
      source.close();
    };
  }, [enabled, queryClient]);

  return status;
}
