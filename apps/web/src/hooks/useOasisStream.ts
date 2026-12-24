import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';

interface TelemetryDeltaItem {
  id: string;
  system?: unknown;
  mining?: unknown;
  system_observed_at?: string;
  mining_observed_at?: string;
  last_heartbeat_at?: string;
}

interface MachineLike {
  id: string;
  status?: Record<string, unknown>;
  [key: string]: unknown;
}

function mergeDeltaIntoMachine(m: MachineLike, d: TelemetryDeltaItem): MachineLike {
  const prevStatus = m.status ?? {};
  const nextStatus: Record<string, unknown> = {
    ...prevStatus,
    online: true,
  };
  if (d.system !== undefined) nextStatus.system = d.system;
  if (d.mining !== undefined) nextStatus.mining = d.mining;
  if (d.system_observed_at) nextStatus.system_observed_at = d.system_observed_at;
  if (d.mining_observed_at) nextStatus.mining_observed_at = d.mining_observed_at;
  if (d.last_heartbeat_at) nextStatus.last_heartbeat_at = d.last_heartbeat_at;
  return { ...m, status: nextStatus };
}

/**
 * Subscribes to /api/v1/stream (SSE):
 * - Applies 5s `telemetry.delta` frames directly into React Query caches (0 extra HTTP polls).
 * - Coalesces structural invalidations for online/offline, events, and job status changes.
 */
export function useOasisStream(enabled: boolean) {
  const queryClient = useQueryClient();

  useEffect(() => {
    if (!enabled) return;
    const source = new EventSource('/api/v1/stream', { withCredentials: true });
    let statusTimer: number | null = null;
    let eventTimer: number | null = null;
    let jobTimer: number | null = null;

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
            changed = true;
            return mergeDeltaIntoMachine(m, d);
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

    const onStatus = () => {
      if (document.hidden || statusTimer !== null) return;
      statusTimer = window.setTimeout(() => {
        statusTimer = null;
        if (document.hidden) return;
        void queryClient.invalidateQueries({ queryKey: ['telemetry'] });
      }, 5000);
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
        void queryClient.invalidateQueries({ queryKey: ['telemetry'] });
        void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      }
    };

    source.addEventListener('telemetry.delta', onDelta);
    source.addEventListener('machine.status', onStatus);
    source.addEventListener('machine.event', onEvent);
    source.addEventListener('job.status', onJob);
    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      if (statusTimer !== null) window.clearTimeout(statusTimer);
      if (eventTimer !== null) window.clearTimeout(eventTimer);
      if (jobTimer !== null) window.clearTimeout(jobTimer);
      source.removeEventListener('telemetry.delta', onDelta);
      source.removeEventListener('machine.status', onStatus);
      source.removeEventListener('machine.event', onEvent);
      source.removeEventListener('job.status', onJob);
      document.removeEventListener('visibilitychange', onVisibility);
      source.close();
    };
  }, [enabled, queryClient]);
}
