import { FormEvent, lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  Copy,
  Fan,
  FileText,
  Gauge,
  Info,
  Monitor,
  Pickaxe,
  Play,
  Power,
  RefreshCw,
  RotateCw,
  Rocket,
  Settings,
  Square,
  Star,
  Terminal,
  Trash2,
  Wifi,
  WifiOff,
  X,
  Zap,
} from 'lucide-react';
import { api, safeRandomUUID } from '../../api/client';
import type { components } from '../../api/schema.d.ts';
import { CoinIcon } from '../../components/CoinIcon';

type MachineView = components['schemas']['MachineView'];
import { useNow } from '../../hooks/useNow';
import { ActionMenu } from '../../components/ActionMenu';
import { summarizeOCProfile, type OCProfile } from '../overclock/OCEditorModal';
import { Chart } from '../../components/Chart';
const TerminalPanel = lazy(() => import('../../components/TerminalPanel').then((m) => ({ default: m.TerminalPanel })));
const BiosPanel = lazy(() => import('../bios/BiosPage').then((m) => ({ default: m.BiosPanel })));
const OCEditorModal = lazy(() => import('../overclock/OCEditorModal').then((m) => ({ default: m.OCEditorModal })));
import {
  classifyTemp,
  deriveMachineRow,
  formatBytes,
  formatDuration,
  formatHashrate,
  type MachineInput,
  type SoftwareProcess,
} from './model';
const MachineFormModal = lazy(() => import('./MachineFormModal').then((m) => ({ default: m.MachineFormModal })));

interface MachineDetailPageProps {
  machineId: string;
  onBack: () => void;
  onEditSheet?: (sheetId: string) => void;
}

type DetailTab =
  | 'overview'
  | 'flight'
  | 'overclock'
  | 'autofan'
  | 'performance'
  | 'messages'
  | 'software'
  | 'sensors'
  | 'bios'
  | 'console'
  | 'ssh'
  | 'logs'
  | 'settings';

function resolveGpuOCDisplay(
  rawProfile: unknown,
  vendor: string,
  vendorKey: string,
  rawIdx: number,
  liveCore: number | null,
  liveMem: number | null,
  livePL: number | null,
): { core: string; mem: string; pl: string; hasOverride: boolean } {
  const p = (rawProfile && typeof rawProfile === 'object' ? rawProfile : {}) as OCProfile;
  const isNV = vendor.toLowerCase().includes('nvidia');
  const isAMD = vendor.toLowerCase().includes('amd');
  const perGpu = p.per_gpu ?? {};
  const ov = perGpu[vendorKey] ?? perGpu[String(rawIdx)];
  const hasOverride = Boolean(ov && Object.keys(ov).length > 0);

  const globalCore = isNV
    ? p.nvidia?.lock_core_mhz ?? p.nvidia?.core_offset_mhz
    : isAMD
      ? p.amd?.core_clock_mhz
      : undefined;
  const globalMem = isNV
    ? p.nvidia?.lock_mem_mhz ?? p.nvidia?.mem_offset_mhz
    : isAMD
      ? p.amd?.mem_clock_mhz
      : undefined;
  const globalPL = isNV ? p.nvidia?.power_limit_w : isAMD ? p.amd?.power_limit_w : undefined;

  const coreVal = p.enabled ? (ov?.lock_core_mhz ?? ov?.core_offset_mhz ?? globalCore ?? liveCore) : liveCore;
  const memVal = p.enabled ? (ov?.lock_mem_mhz ?? ov?.mem_offset_mhz ?? globalMem ?? liveMem) : liveMem;
  const plVal = p.enabled ? (ov?.power_limit_w ?? globalPL ?? livePL) : livePL;

  return {
    core: coreVal != null ? String(coreVal) : '-',
    mem: memVal != null ? String(memVal) : '-',
    pl: plVal != null ? String(Math.round(plVal)) : '-',
    hasOverride,
  };
}

const VALID_DETAIL_TABS = new Set<DetailTab>([
  'overview',
  'flight',
  'overclock',
  'autofan',
  'performance',
  'messages',
  'software',
  'sensors',
  'bios',
  'console',
  'ssh',
  'logs',
  'settings',
]);

function readDetailTabFromUrl(): DetailTab {
  const raw = new URLSearchParams(window.location.search).get('tab');
  return raw && VALID_DETAIL_TABS.has(raw as DetailTab) ? (raw as DetailTab) : 'overview';
}

export function MachineDetailPage({ machineId, onBack, onEditSheet }: MachineDetailPageProps) {
  const now = useNow(15_000);
  const qc = useQueryClient();
  const [tab, setTab] = useState<DetailTab>(readDetailTabFromUrl);

  useEffect(() => {
    const expectedPath = `/machines/${encodeURIComponent(machineId)}`;
    if (window.location.pathname !== expectedPath) return;
    const params = new URLSearchParams(window.location.search);
    if (tab === 'overview') params.delete('tab');
    else params.set('tab', tab);
    const qs = params.toString();
    const nextUrl = qs ? `${window.location.pathname}?${qs}` : window.location.pathname;
    if (nextUrl !== window.location.pathname + window.location.search) {
      window.history.replaceState(null, '', nextUrl);
    }
  }, [machineId, tab]);

  useEffect(() => {
    const onPopState = () => {
      setTab(readDetailTabFromUrl());
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);
  const [showEdit, setShowEdit] = useState(false);
  const [showApplyModal, setShowApplyModal] = useState(false);
  const [showCmdModal, setShowCmdModal] = useState(false);
  const [cmdText, setCmdText] = useState('uptime');
  const [applySheetId, setApplySheetId] = useState('');
  const [termMode, setTermMode] = useState<'agent' | 'ssh'>('agent');
  const [consoleInst, setConsoleInst] = useState('');
  const [logInst, setLogInst] = useState('');
  const [logAutoPoll, setLogAutoPoll] = useState(false);
  const [logText, setLogText] = useState('');
  const [logModalOpen, setLogModalOpen] = useState(false);
  const [msgFilter, setMsgFilter] = useState<'all' | 'problems' | 'agent' | 'job' | 'audit'>('all');
  const [unreadOnly, setUnreadOnly] = useState(false);
  const [histHours, setHistHours] = useState(6);
  const [sensorCategory, setSensorCategory] = useState<'all' | 'temp' | 'fan' | 'voltage' | 'power' | 'other'>('all');
  const [sensorSearch, setSensorSearch] = useState('');
  const [sensorPage, setSensorPage] = useState(1);
  const [sensorPageSize, setSensorPageSize] = useState(12);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);
  const [allowControllerPower, setAllowControllerPower] = useState(false);

  // Adopt modal state
  const [adopting, setAdopting] = useState<SoftwareProcess | null>(null);
  const [adoptName, setAdoptName] = useState('adopted-miner');
  const [adoptStop, setAdoptStop] = useState('');
  const [adoptStart, setAdoptStart] = useState('');
  const [adoptPidScript, setAdoptPidScript] = useState('');

  // Resolve unknown job target modal state
  const [resolvingTarget, setResolvingTarget] = useState<string | null>(null);
  const [resolveStatus, setResolveStatus] = useState<'reconcile' | 'succeeded' | 'failed' | 'cancelled'>('reconcile');
  const [resolveNote, setResolveNote] = useState('');

  // Bootstrap state
  const [bootstrapServerUrl, setBootstrapServerUrl] = useState(() => window.location.origin);
  const [bootstrapDownloadBase, setBootstrapDownloadBase] = useState('');
  const [bootstrapTlsPin, setBootstrapTlsPin] = useState('');

  // Watchdog policy form
  const [wdEnabled, setWdEnabled] = useState(true);
  const [wdWarmup, setWdWarmup] = useState(120);
  const [wdBadTimeout, setWdBadTimeout] = useState(180);
  const [wdCooldown, setWdCooldown] = useState(60);
  const [wdWindow, setWdWindow] = useState(600);
  const [wdMaxRestarts, setWdMaxRestarts] = useState(5);
  const [wdMinHS, setWdMinHS] = useState('');
  const [wdAllowReboot, setWdAllowReboot] = useState(false);
  const [wdRebootCooldown, setWdRebootCooldown] = useState(1800);
  const [wdAllowBMC, setWdAllowBMC] = useState(false);
  const [wdBMCCooldown, setWdBMCCooldown] = useState(1800);

  // OC modal state
  const [ocModalOpen, setOcModalOpen] = useState(false);
  const [ocFocusGpu, setOcFocusGpu] = useState<{ key: string; label: string } | undefined>(undefined);
  const [ocTplPick, setOcTplPick] = useState('');
  const [topbarSlot, setTopbarSlot] = useState<HTMLElement | null>(null);
  const [copiedIp, setCopiedIp] = useState(false);

  useEffect(() => {
    setSensorPage(1);
  }, [machineId, sensorCategory, sensorSearch, sensorPageSize]);

  useEffect(() => {
    setTopbarSlot(document.getElementById('oasis-topbar-worker-slot'));
  }, []);

  // AutoFan policy form
  const [afEnabled, setAfEnabled] = useState(false);
  const [afTargetCore, setAfTargetCore] = useState(65);
  const [afTargetMem, setAfTargetMem] = useState(85);
  const [afMinFan, setAfMinFan] = useState(30);
  const [afMaxFan, setAfMaxFan] = useState(100);
  const [afCritTemp, setAfCritTemp] = useState(85);
  const [afCritAction, setAfCritAction] = useState('');
  const [afRebootErr, setAfRebootErr] = useState(false);

  const { data } = useQuery({
    queryKey: ['machines', machineId],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}', { params: { path: { id: machineId } } });
      if (res.error) throw new Error('machine fetch failed');
      return res.data;
    },
    placeholderData: () => {
      const tel = qc.getQueryData<{ machines?: MachineView[] }>(['telemetry']);
      return tel?.machines?.find((m) => m.id === machineId);
    },
    staleTime: 15_000,
  });

  useEffect(() => {
    const pol = (data?.policy ?? {}) as Record<string, unknown>;
    setWdEnabled(pol.enabled !== false);
    setWdWarmup(typeof pol.warmup_sec === 'number' ? pol.warmup_sec : 120);
    setWdBadTimeout(typeof pol.bad_timeout_sec === 'number' ? pol.bad_timeout_sec : 180);
    setWdCooldown(typeof pol.cooldown_sec === 'number' ? pol.cooldown_sec : 60);
    setWdWindow(typeof pol.restart_window_sec === 'number' ? pol.restart_window_sec : 600);
    setWdMaxRestarts(typeof pol.max_restarts_in_window === 'number' ? pol.max_restarts_in_window : 5);
    setWdMinHS(typeof pol.min_hashrate_hs === 'number' ? String(pol.min_hashrate_hs) : '');
    setWdAllowReboot(Boolean(pol.allow_host_reboot));
    setWdRebootCooldown(typeof pol.host_reboot_cooldown_s === 'number' ? pol.host_reboot_cooldown_s : 1800);
    setWdAllowBMC(Boolean(pol.allow_bmc_recovery));
    setWdBMCCooldown(typeof pol.bmc_recovery_cooldown_s === 'number' ? pol.bmc_recovery_cooldown_s : 1800);
  }, [data?.policy]);

  useEffect(() => {
    const af = (data?.autofan ?? {}) as Record<string, unknown>;
    setAfEnabled(Boolean(af.enabled));
    setAfTargetCore(typeof af.target_core_temp_c === 'number' && af.target_core_temp_c > 0 ? af.target_core_temp_c : 65);
    setAfTargetMem(typeof af.target_mem_temp_c === 'number' ? af.target_mem_temp_c : 85);
    setAfMinFan(typeof af.min_fan_pct === 'number' && af.min_fan_pct > 0 ? af.min_fan_pct : 30);
    setAfMaxFan(typeof af.max_fan_pct === 'number' && af.max_fan_pct > 0 ? af.max_fan_pct : 100);
    setAfCritTemp(typeof af.critical_temp_c === 'number' ? af.critical_temp_c : 85);
    setAfCritAction(typeof af.critical_action === 'string' ? af.critical_action : '');
    setAfRebootErr(Boolean(af.reboot_on_error));
  }, [data?.autofan]);

  const { data: ocTemplatesData } = useQuery({
    queryKey: ['oc-templates', data?.farm_id ?? ''],
    queryFn: async () => {
      const res = await api.GET('/api/v1/oc-templates', {
        params: { query: data?.farm_id ? { farm_id: data.farm_id } : {} },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: tab === 'overclock' || ocModalOpen,
    staleTime: 60_000,
  });

  const { data: sheetsData } = useQuery({
    queryKey: ['flight-sheets'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/flight-sheets');
      if (res.error) throw new Error('flight sheets fetch failed');
      return res.data;
    },
    enabled: showApplyModal || tab === 'flight',
    staleTime: 60_000,
  });

  const { data: recentUnread, refetch: refetchRecent } = useQuery({
    queryKey: ['machines', machineId, 'recent-unread'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/messages', {
        params: { path: { id: machineId }, query: { unread: true, limit: 6 } },
      });
      if (res.error) return null;
      return res.data;
    },
  });

  const { data: messagesData, refetch: refetchMessages } = useQuery({
    queryKey: ['machines', machineId, 'messages', unreadOnly],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/messages', {
        params: { path: { id: machineId }, query: { unread: unreadOnly, limit: 150 } },
      });
      if (res.error) throw new Error('failed to load messages');
      return res.data;
    },
    enabled: tab === 'messages',
    staleTime: 30_000,
  });

  const { data: histSys } = useQuery({
    queryKey: ['machines', machineId, 'history', 'system', histHours],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/history', {
        params: { path: { id: machineId }, query: { kind: 'system', hours: histHours, limit: 180 } },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: tab === 'performance' || tab === 'overview',
    staleTime: 30_000,
  });

  const { data: histMining } = useQuery({
    queryKey: ['machines', machineId, 'history', 'mining', histHours],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/history', {
        params: { path: { id: machineId }, query: { kind: 'mining', hours: histHours, limit: 180 } },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: tab === 'performance' || tab === 'overview',
    staleTime: 30_000,
  });

  const rawInlineSensors = data?.status?.sensors;
  const hasInlineSensors = Array.isArray(rawInlineSensors)
    ? rawInlineSensors.length > 0
    : Boolean(
        rawInlineSensors &&
          typeof rawInlineSensors === 'object' &&
          Array.isArray((rawInlineSensors as { items?: unknown[] }).items) &&
          (rawInlineSensors as { items: unknown[] }).items.length > 0,
      );

  const { data: sensorsData, refetch: refetchSensors } = useQuery({
    queryKey: ['machines', machineId, 'bmc', 'sensors'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/bmc/{kind}', {
        params: { path: { id: machineId, kind: 'sensors' } },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: tab === 'sensors' && !hasInlineSensors,
    staleTime: 60_000,
  });

  const { data: bmcEventsData } = useQuery({
    queryKey: ['machines', machineId, 'bmc', 'events'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/bmc/{kind}', {
        params: { path: { id: machineId, kind: 'events' } },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: tab === 'logs' && Boolean(data?.bmc_config),
  });

  const machineInput = data as unknown as MachineInput | undefined;
  const row = useMemo(() => (machineInput ? deriveMachineRow(machineInput, now) : null), [machineInput, now]);
  const st = machineInput?.status;
  const hw = st?.hardware;
  const sys = st?.system;
  const miningInstances = st?.mining ?? [];
  const softwareList = sys?.software ?? [];

  useEffect(() => {
    if (!consoleInst && miningInstances.length > 0) setConsoleInst(miningInstances[0].instance);
    if (!logInst && miningInstances.length > 0) setLogInst(miningInstances[0].instance);
  }, [miningInstances, consoleInst, logInst]);

  const logReqIdRef = useRef(0);
  const logFetchingRef = useRef(false);
  const fetchLog = async (inst: string) => {
    if (!inst) return;
    const reqId = ++logReqIdRef.current;
    logFetchingRef.current = true;
    try {
      const res = await api.GET('/api/v1/machines/{id}/instances/{inst}/log', {
        params: { path: { id: machineId, inst } },
      });
      if (reqId !== logReqIdRef.current) return;
      if (res.error || !res.data) {
        setLogText(res.response.status === 409 ? '矿机 Agent 当前离线，无法实时拉取日志。' : '日志拉取失败。');
        return;
      }
      setLogText(res.data.log || '(暂无日志输出)');
    } catch {
      if (reqId === logReqIdRef.current) setLogText('日志拉取失败。');
    } finally {
      if (reqId === logReqIdRef.current) logFetchingRef.current = false;
    }
  };

  useEffect(() => {
    if (!logAutoPoll || (tab !== 'logs' && !logModalOpen) || !logInst) return;
    void fetchLog(logInst);
    const id = window.setInterval(() => {
      if (document.hidden || logFetchingRef.current) return;
      void fetchLog(logInst);
    }, 3000);
    return () => window.clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [logAutoPoll, tab, logModalOpen, logInst, machineId]);

  const formatLocalTime = (iso: unknown): string => {
    if (typeof iso !== 'string' || !iso) return '';
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) return iso.slice(11, 16);
    const hh = String(d.getHours()).padStart(2, '0');
    const mm = String(d.getMinutes()).padStart(2, '0');
    return `${hh}:${mm}`;
  };

  const tempChartOption = useMemo(() => {
    const samples = (histSys?.samples ?? []) as Array<Record<string, unknown>>;
    const xs: string[] = [];
    const cpuTemps: Array<number | null> = [];
    const cpuPcts: Array<number | null> = [];
    for (const s of samples) {
      const obs = formatLocalTime(s.observed_at);
      const d = (s.data ?? s) as Record<string, unknown>;
      xs.push(obs);
      cpuTemps.push(typeof d.cpu_temp_c === 'number' ? d.cpu_temp_c : null);
      cpuPcts.push(typeof d.cpu_pct === 'number' ? d.cpu_pct : null);
    }
    return {
      legend: { data: ['CPU 温度 (°C)', 'CPU 占用 (%)'] },
      xAxis: { data: xs },
      series: [
        { name: 'CPU 温度 (°C)', data: cpuTemps, lineStyle: { color: '#f59e0b', width: 2 } },
        { name: 'CPU 占用 (%)', data: cpuPcts, lineStyle: { color: '#3b82f6', width: 2 }, areaStyle: { color: 'rgba(59,130,246,0.1)' } },
      ],
    };
  }, [histSys]);

  const hashrateChartOption = useMemo(() => {
    const samples = (histMining?.samples ?? []) as Array<Record<string, unknown>>;
    const xs: string[] = [];
    const hsVals: Array<number | null> = [];
    for (const s of samples) {
      const obs = formatLocalTime(s.observed_at);
      const d = (s.data ?? s) as Record<string, unknown>;
      const list = Array.isArray(d.instances) ? d.instances : Array.isArray(d) ? d : [];
      let sum = 0;
      let any = false;
      for (const it of list as Array<Record<string, unknown>>) {
        const stats = it.stats as Record<string, unknown> | undefined;
        if (typeof stats?.hashrate_hs === 'number') {
          sum += stats.hashrate_hs;
          any = true;
        }
      }
      xs.push(obs);
      hsVals.push(any ? sum : null);
    }
    return {
      xAxis: { data: xs },
      series: [{ name: '总算力 (H/s)', data: hsVals, lineStyle: { color: '#2ecc71', width: 2 }, areaStyle: { color: 'rgba(46,204,113,0.12)' } }],
    };
  }, [histMining]);

  const dispatchJob = useMutation({
    mutationFn: async (input: { kind: string; action: Record<string, unknown> }) => {
      const res = await api.POST('/api/v1/jobs', {
        body: {
          kind: input.kind,
          action: input.action,
          canary: false,
          concurrency: 1,
          idempotency_key: safeRandomUUID(),
          targets: [{ machine_id: machineId, machine_name: data?.name ?? machineId }],
        },
      });
      if (res.error || !res.data) throw new Error('下发任务失败');
      return res.data;
    },
    onSuccess: (job) => {
      setShowApplyModal(false);
      setShowCmdModal(false);
      setAdopting(null);
      setFeedback({ kind: 'ok', text: `任务已创建：${job.kind} (${job.id.slice(0, 8)})` });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
      void refetchMessages();
      void refetchRecent();
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const cancelJobMutation = useMutation({
    mutationFn: async (jobId: string) => {
      const res = await api.POST('/api/v1/jobs/{id}/cancel', { params: { path: { id: jobId } } });
      if (res.error) throw new Error('取消任务失败');
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '已发送取消请求' });
      void refetchMessages();
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const resolveMutation = useMutation({
    mutationFn: async () => {
      if (!resolvingTarget) return;
      const res = await api.POST('/api/v1/job-targets/{id}/resolve', {
        params: { path: { id: resolvingTarget } },
        body: { status: resolveStatus, note: resolveNote.trim() },
      });
      if (res.error) throw new Error('核实/裁决失败');
    },
    onSuccess: () => {
      setResolvingTarget(null);
      setResolveNote('');
      setFeedback({ kind: 'ok', text: '已完成目标处理' });
      void refetchMessages();
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const dismissMutation = useMutation({
    mutationFn: async (messageKey: string) => {
      const res = await api.POST('/api/v1/machines/{id}/messages/dismiss', {
        params: { path: { id: machineId } },
        body: { message_key: messageKey },
      });
      if (res.error) throw new Error('标记已读失败');
    },
    onSuccess: () => {
      void refetchRecent();
      void refetchMessages();
    },
  });

  const savePolicyMutation = useMutation({
    mutationFn: async () => {
      if (!data) throw new Error('machine not loaded');
      const policy: Record<string, unknown> = {
        ...(data.policy && typeof data.policy === 'object' ? data.policy : {}),
        enabled: wdEnabled,
        warmup_sec: Number(wdWarmup) || 120,
        bad_timeout_sec: Number(wdBadTimeout) || 180,
        cooldown_sec: Number(wdCooldown) || 60,
        restart_window_sec: Number(wdWindow) || 600,
        max_restarts_in_window: Number(wdMaxRestarts) || 5,
        allow_host_reboot: wdAllowReboot,
        host_reboot_cooldown_s: Number(wdRebootCooldown) || 1800,
        allow_bmc_recovery: wdAllowBMC,
        bmc_recovery_cooldown_s: Number(wdBMCCooldown) || 1800,
      };
      if (wdMinHS.trim() && Number.isFinite(Number(wdMinHS))) {
        policy.min_hashrate_hs = Number(wdMinHS);
      } else {
        delete policy.min_hashrate_hs;
      }
      const res = await api.PUT('/api/v1/machines/{id}', {
        params: { path: { id: machineId } },
        body: {
          version: data.version,
          name: data.name,
          host: data.host,
          port: data.port,
          username: data.username,
          host_key: data.host_key,
          group_name: data.group_name,
          tags: data.tags ?? [],
          is_controller: data.is_controller,
          bmc_config: data.bmc_config ?? undefined,
          policy,
        },
      });
      if (res.error) throw new Error(res.response.status === 409 ? '版本冲突，请刷新后重试' : '保存看门狗策略失败');
      return res.data;
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '看门狗策略已保存' });
      void qc.invalidateQueries({ queryKey: ['machines', machineId] });
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const saveOCMutation = useMutation({
    mutationFn: async (input: { profile: OCProfile; applyNow: boolean; templateId?: string }) => {
      const res = await api.PUT('/api/v1/machines/{id}/oc', {
        params: { path: { id: machineId } },
        body: {
          ...(input.templateId ? { oc_template_id: input.templateId } : {}),
          profile: input.profile,
          apply_now: input.applyNow,
        },
      });
      if (res.error || !res.data) throw new Error('保存超频配置失败');
      return res.data;
    },
    onSuccess: (res) => {
      setOcModalOpen(false);
      setOcFocusGpu(undefined);
      void qc.invalidateQueries({ queryKey: ['machines', machineId] });
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
      setFeedback({
        kind: 'ok',
        text: res.job_id ? `超频配置已保存并立即下发（任务 ID：${res.job_id.slice(0, 8)}）` : '超频配置已保存',
      });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const saveAutofanMutation = useMutation({
    mutationFn: async () => {
      const res = await api.PUT('/api/v1/machines/{id}/autofan', {
        params: { path: { id: machineId } },
        body: {
          enabled: afEnabled,
          target_core_temp_c: Number(afTargetCore) || 65,
          target_mem_temp_c: Number(afTargetMem) || 0,
          min_fan_pct: Number(afMinFan) || 30,
          max_fan_pct: Number(afMaxFan) || 100,
          critical_temp_c: Number(afCritTemp) || 0,
          critical_action: afCritAction,
          reboot_on_error: afRebootErr,
        },
      });
      if (res.error || !res.data) throw new Error('保存 AutoFan 配置失败');
      return res.data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['machines', machineId] });
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
      setFeedback({ kind: 'ok', text: 'AutoFan 温控策略已保存并尝试实时推送到 Agent' });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const testConnMutation = useMutation({
    mutationFn: async () => {
      const res = await api.POST('/api/v1/machines/{id}/test', { params: { path: { id: machineId } } });
      if (res.error) throw new Error('SSH/Agent 连通性测试失败');
    },
    onSuccess: () => setFeedback({ kind: 'ok', text: '连通性测试成功' }),
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const bootstrapMutation = useMutation({
    mutationFn: async () => {
      const res = await api.POST('/api/v1/machines/{id}/bootstrap', {
        params: { path: { id: machineId } },
        body: {
          server_url: bootstrapServerUrl.trim(),
          download_base: bootstrapDownloadBase.trim(),
          ...(bootstrapTlsPin.trim() ? { tls_pin_sha256: bootstrapTlsPin.trim() } : {}),
        },
      });
      if (res.error) throw new Error('Agent SSH 安装失败');
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '已触发 SSH Bootstrap 部署 Agent' });
      void qc.invalidateQueries({ queryKey: ['machines', machineId] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const deleteMutation = useMutation({
    mutationFn: async () => {
      const res = await api.DELETE('/api/v1/machines/{id}', { params: { path: { id: machineId } } });
      if (res.error) throw new Error('删除矿机失败');
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
      void qc.invalidateQueries({ queryKey: ['machines'] });
      onBack();
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  if (!row || !data) {
    return (
      <div style={{ padding: '18px 0' }}>
        <p className="muted">加载矿机详情...</p>
      </div>
    );
  }

  const sheetsMap = new Map<string, string>();
  for (const inst of miningInstances) {
    if (inst.sheet_id) sheetsMap.set(inst.sheet_id, inst.sheet_name || '飞行表');
  }
  const sheetEntries = Array.from(sheetsMap.entries());

  const loadStr = Array.isArray(sys?.load) ? sys.load.map((n) => n.toFixed(2)).join(' ') : '—';
  const memText =
    sys?.memory_total_b && sys?.memory_used_b != null
      ? `${formatBytes(sys.memory_used_b)} / ${formatBytes(sys.memory_total_b)}`
      : formatBytes(hw?.memory_b ?? sys?.memory_total_b);

  const filteredMessages = (messagesData?.messages ?? []).filter((m) => {
    if (msgFilter === 'all') return true;
    if (msgFilter === 'problems') return m.level === 'warning' || m.level === 'error';
    return m.source === msgFilter;
  });

  const rawSensors = sensorsData?.data ?? st?.sensors;
  const sensorItems = (
    Array.isArray(rawSensors)
      ? rawSensors
      : (rawSensors as { items?: unknown[] } | undefined)?.items ?? []
  ) as Array<{
    name?: string;
    kind?: string;
    reading?: number | string | null;
    unit?: string;
    health?: string | null;
  }>;
  const unsupportedCaps = (
    !Array.isArray(rawSensors)
      ? (rawSensors as { unsupported?: string[] } | undefined)?.unsupported ?? []
      : []
  ).filter((c) => c !== 'dcmi_power') as string[];

  const classifySensorKind = (it: { kind?: string; unit?: string }): 'temp' | 'fan' | 'voltage' | 'power' | 'other' => {
    const k = (it.kind || '').toLowerCase();
    if (k === 'temp' || k === 'fan' || k === 'voltage' || k === 'power') return k;
    const u = (it.unit || '').toLowerCase().trim();
    if (u === '°c' || u === 'c' || u === 'degrees c') return 'temp';
    if (u === 'rpm') return 'fan';
    if (u === 'v' || u === 'volts') return 'voltage';
    if (u === 'w' || u === 'watts') return 'power';
    return 'other';
  };

  const sensorCounts = { all: sensorItems.length, temp: 0, fan: 0, voltage: 0, power: 0, other: 0 };
  let hottestSensor: { name: string; reading: number } | null = null;
  let activeFan: { name: string; reading: number } | null = null;
  let okSensors = 0;
  let alertSensors = 0;
  for (const it of sensorItems) {
    const cat = classifySensorKind(it);
    sensorCounts[cat]++;
    const num = typeof it.reading === 'number' ? it.reading : typeof it.reading === 'string' ? Number(it.reading) : NaN;
    if (cat === 'temp' && Number.isFinite(num) && (!hottestSensor || num > hottestSensor.reading)) {
      hottestSensor = { name: it.name || 'Temp', reading: num };
    }
    if (cat === 'fan' && Number.isFinite(num) && num > 0 && (!activeFan || num > activeFan.reading)) {
      activeFan = { name: it.name || 'Fan', reading: num };
    }
    const h = (it.health || '').toLowerCase();
    if (h === 'ok') okSensors++;
    else if (h === 'warning' || h === 'critical' || h === 'nc' || h === 'cr' || h === 'nr') alertSensors++;
  }
  const sensorQuery = sensorSearch.trim().toLowerCase();
  const filteredSensors = sensorItems.filter((it) => {
    if (sensorCategory !== 'all' && classifySensorKind(it) !== sensorCategory) return false;
    if (sensorQuery && !(it.name || '').toLowerCase().includes(sensorQuery)) return false;
    return true;
  });
  const sensorMaxPage = Math.max(1, Math.ceil(filteredSensors.length / sensorPageSize));
  const clampedSensorPage = Math.min(sensorPage, sensorMaxPage);
  const pageSensors = filteredSensors.slice((clampedSensorPage - 1) * sensorPageSize, clampedSensorPage * sensorPageSize);
  const gpuDriverEntries = row.gpuDrivers;
  const primaryDriver = gpuDriverEntries.map((d) => `${d.prefix} ${d.version}`).join(' · ');
  const hasFlightSheet = sheetEntries.length > 0;
  const isVirtualNic = (name?: string) =>
    /^(lo|docker\d*|br-|veth|virbr|cni|flannel|cali|tun\d*|tap\d*|wg\d*|tailscale|zt|kube|podman|dummy|sit\d*|ip6tnl)/i.test(
      (name || '').trim(),
    );
  const allNics = hw?.nics ?? [];
  const physicalNics = allNics.filter((n) => !isVirtualNic(n.name));
  const activePhysicalNics = physicalNics.filter((n) => Boolean(n.address && !n.address.startsWith('127.')));
  const localIps = Array.from(
    new Set(
      allNics.length > 0
        ? activePhysicalNics.map((n) => n.address || '').filter(Boolean)
        : (sys?.addresses ?? []).filter((a) => a && !a.startsWith('127.') && !a.startsWith('172.17.')),
    ),
  );
  const macSource = activePhysicalNics.length > 0 ? activePhysicalNics : physicalNics;
  const macAddrs = Array.from(new Set(macSource.map((n) => n.mac || '').filter(Boolean)));
  const remoteIpText = localIps[0] || row.host;

  // Compute CPU row metrics for HASH / FAN / MEM / PL columns.
  let cpuHashrateSum = 0;
  let hasCpuHashrate = false;
  for (const inst of miningInstances) {
    const hs = inst.stats?.hashrate_hs;
    const hasGpuRates = Array.isArray(inst.stats?.gpu_hs) && inst.stats.gpu_hs.length > 0;
    if (!hasGpuRates && typeof hs === 'number' && Number.isFinite(hs)) {
      cpuHashrateSum += hs;
      hasCpuHashrate = true;
    }
  }
  const cpuHashrateHS = hasCpuHashrate ? cpuHashrateSum : row.gpus.length === 0 ? row.totalHashrateHS : null;
  const memPct =
    sys?.memory_total_b && sys?.memory_used_b != null && sys.memory_total_b > 0
      ? Math.round((sys.memory_used_b / sys.memory_total_b) * 100)
      : null;
  const cpuFanText = activeFan ? `${Math.round(activeFan.reading)} RPM` : '-';
  const cpuFanTitle = activeFan ? `${activeFan.name}: ${Math.round(activeFan.reading)} RPM` : undefined;
  const cpuPackages = (sys?.cpu_packages ?? []).filter(
    (p): p is { index: number; power_w: number } => typeof p.power_w === 'number' && Number.isFinite(p.power_w),
  );
  const ocProf = (data.oc_profile && typeof data.oc_profile === 'object' ? data.oc_profile : {}) as OCProfile;
  const cpuPLText =
    cpuPackages.length >= 2
      ? `${cpuPackages.map((p) => Math.round(p.power_w)).join('/')}W`
      : ocProf.enabled && ocProf.cpu?.governor
        ? ocProf.cpu.governor
        : sys?.cpu_power_w != null
          ? `${Math.round(sys.cpu_power_w)}W`
          : '-';
  const cpuPLTitle =
    cpuPackages.length >= 2
      ? cpuPackages.map((p) => `CPU${p.index} ${p.power_w.toFixed(1)}W`).join(' · ')
      : undefined;

  const seenDisks = new Set<string>();
  const uniqueDisks = (hw?.disks ?? []).filter((d) => {
    const key = (d.name || d.mount || '').trim();
    if (!key) return true;
    if (seenDisks.has(key)) return false;
    seenDisks.add(key);
    return true;
  });
  const diskSummary =
    uniqueDisks.length > 0
      ? uniqueDisks
          .map((d) => (d.model ? `${d.model} ${formatBytes(d.total_b)}` : `${d.name || d.mount} (${formatBytes(d.used_b)}/${formatBytes(d.total_b)})`))
          .join(' · ')
      : '—';

  const topbarActions = (
    <>
      <ActionMenu
        label=""
        icon={<Power size={15} />}
        buttonClassName="topbar-icon-btn"
        title="电源 / BMC"
        align="right"
        disabled={dispatchJob.isPending}
        items={[
          {
            id: 'os-reboot',
            label: 'OS 重启 (sudo reboot)',
            hint: '带内',
            danger: true,
            onSelect: () => {
              if (window.confirm(`确认通过 Agent 在 ${data.name} 执行 sudo reboot？`)) {
                dispatchJob.mutate({ kind: 'command', action: { cmd: 'sudo reboot' } });
              }
            },
          },
          { id: 'sep-p', label: '', separator: true },
          {
            id: 'bmc-on',
            label: 'BMC 开机 (ON)',
            hint: row.hasBmc ? '带外' : '未配置',
            icon: <Zap size={12} />,
            disabled: !row.hasBmc,
            onSelect: () => {
              if (window.confirm(`确认向 ${data.name} 下发 BMC 开机 (ON)？`)) {
                dispatchJob.mutate({ kind: 'power', action: { action: 'on', allow_controller: allowControllerPower } });
              }
            },
          },
          {
            id: 'bmc-soft',
            label: 'BMC 优雅关机 (SOFT)',
            hint: row.hasBmc ? '带外' : '未配置',
            disabled: !row.hasBmc,
            onSelect: () => {
              if (window.confirm(`确认向 ${data.name} 下发 BMC 优雅关机 (SOFT)？`)) {
                dispatchJob.mutate({ kind: 'power', action: { action: 'soft', allow_controller: allowControllerPower } });
              }
            },
          },
          {
            id: 'bmc-reset',
            label: 'BMC 强制重启 (RESET)',
            hint: row.hasBmc ? '带外' : '未配置',
            danger: true,
            disabled: !row.hasBmc,
            onSelect: () => {
              if (window.confirm(`确认向 ${data.name} 下发 BMC 强制重启 (RESET)？`)) {
                dispatchJob.mutate({ kind: 'power', action: { action: 'reset', allow_controller: allowControllerPower } });
              }
            },
          },
          {
            id: 'bmc-cycle',
            label: 'BMC 电源循环 (CYCLE)',
            hint: row.hasBmc ? '带外' : '未配置',
            danger: true,
            disabled: !row.hasBmc,
            onSelect: () => {
              if (window.confirm(`确认向 ${data.name} 下发 BMC 电源循环 (CYCLE)？`)) {
                dispatchJob.mutate({ kind: 'power', action: { action: 'cycle', allow_controller: allowControllerPower } });
              }
            },
          },
          {
            id: 'bmc-off',
            label: 'BMC 强制断电 (OFF)',
            hint: row.hasBmc ? '带外' : '未配置',
            danger: true,
            disabled: !row.hasBmc,
            onSelect: () => {
              if (window.confirm(`确认向 ${data.name} 下发 BMC 强制断电 (OFF)？`)) {
                dispatchJob.mutate({ kind: 'power', action: { action: 'off', allow_controller: allowControllerPower } });
              }
            },
          },
        ]}
      />

      <button className="topbar-icon-btn" title="执行 Shell 命令" onClick={() => setShowCmdModal(true)}>
        <Terminal size={15} />
      </button>

      <button className="topbar-icon-btn" title="应用飞行表" onClick={() => setShowApplyModal(true)}>
        <Rocket size={15} />
      </button>

      <ActionMenu
        label=""
        icon={<Monitor size={15} />}
        buttonClassName="topbar-icon-btn"
        title="远程终端"
        align="right"
        items={[
          {
            id: 'term-agent',
            label: 'AgentHub 终端',
            hint: 'WSS',
            onSelect: () => {
              setTermMode('agent');
              setTab('ssh');
            },
          },
          {
            id: 'term-ssh',
            label: '紧急 SSH 终端',
            hint: 'SSH',
            onSelect: () => {
              setTermMode('ssh');
              setTab('ssh');
            },
          },
          { id: 'sep-t', label: '', separator: true },
          {
            id: 'term-miner',
            label: '矿工控制台',
            hint: 'PTY',
            onSelect: () => setTab('console'),
          },
        ]}
      />

      <ActionMenu
        label=""
        icon={<Pickaxe size={15} />}
        buttonClassName="topbar-icon-btn"
        title="矿工操作"
        align="right"
        disabled={dispatchJob.isPending}
        items={[
          {
            id: 'start',
            label: '启动全部矿工',
            icon: <Play size={12} />,
            onSelect: () => dispatchJob.mutate({ kind: 'miner', action: { action: 'start' } }),
          },
          {
            id: 'restart',
            label: '重启全部矿工',
            icon: <RotateCw size={12} />,
            onSelect: () => dispatchJob.mutate({ kind: 'miner', action: { action: 'restart' } }),
          },
          { id: 'sep-m', label: '', separator: true },
          {
            id: 'stop',
            label: '停止全部矿工',
            icon: <Square size={12} />,
            danger: true,
            onSelect: () => dispatchJob.mutate({ kind: 'miner', action: { action: 'stop' } }),
          },
        ]}
      />

      <button
        className="topbar-icon-btn"
        title="超频设置"
        onClick={() => {
          setOcFocusGpu(undefined);
          setOcModalOpen(true);
        }}
      >
        <Gauge size={15} />
      </button>

      <button className="topbar-icon-btn" title="AutoFan 温控" onClick={() => setTab('autofan')}>
        <Fan size={15} />
      </button>

      <button
        className="topbar-icon-btn"
        title="实时日志"
        onClick={() => {
          const targetInst = logInst || miningInstances[0]?.instance || 'cpu';
          setLogInst(targetInst);
          setLogModalOpen(true);
          void fetchLog(targetInst);
        }}
      >
        <FileText size={15} />
      </button>

      <button className="topbar-icon-btn" title="设定" onClick={() => setTab('settings')}>
        <Settings size={15} />
      </button>

      <button
        className="topbar-icon-btn"
        title="刷新数据"
        onClick={() => void qc.invalidateQueries({ queryKey: ['machines', machineId] })}
      >
        <RefreshCw size={14} />
      </button>
    </>
  );

  return (
    <div>
      {topbarSlot && createPortal(topbarActions, topbarSlot)}

      {/* Exact HiveOS Floating Worker Identity Header (Screenshot 2) */}
      <div className="wk-ident">
        <div className="wk-ident-title">
          <button type="button" className="star-btn" title="返回矿机列表" onClick={onBack}>
            <Star size={16} />
          </button>
          <h1>{row.name}</h1>
          {row.online ? (
            <Wifi size={15} style={{ color: 'var(--accent)' }} />
          ) : (
            <WifiOff size={15} style={{ color: '#cfd6df', opacity: 0.78 }} />
          )}
          {data.is_controller && <span className="chip-badge ctrl">主控</span>}
          {row.hasBmc && (
            <span className={`bmc-dot ${row.bmcOnline ? '' : 'off'}`}>
              BMC{row.powerState ? `:${row.powerState}` : ''}
            </span>
          )}
        </div>

        {miningInstances.length > 0 && (
          <div className="wk-top-miner-box">
            {miningInstances.map((inst) => {
              const coin = (inst.stats?.coin || inst.configured_coin || '?').toUpperCase();
              const pool = (inst.pool || '').replace(/^[a-z+]+:\/\//i, '');
              return (
                <div key={inst.instance}>
                  <div className="wk-top-miner-head">
                    <span>
                      {inst.miner_name || inst.instance}
                      {inst.stats?.version || inst.package_version
                        ? ` (${inst.stats?.version || inst.package_version})`
                        : ''}
                    </span>
                    <span className="muted mono" style={{ fontWeight: 400, fontSize: 11 }}>
                      {inst.sheet_name && (
                        <>
                          {inst.sheet_name}{' '}
                          {inst.sheet_id && onEditSheet && (
                            <button type="button" className="stage-link-btn" onClick={() => onEditSheet(inst.sheet_id!)}>
                              编辑
                            </button>
                          )}
                        </>
                      )}
                    </span>
                  </div>
                  <div className="wk-top-miner-body mono">
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                      <span className="chip-badge coin">
                        <CoinIcon symbol={coin} size={13} />
                        {coin}
                      </span>
                      <span className="muted">{pool || 'custom pool'}</span>
                    </span>
                    <span style={{ display: 'inline-flex', alignItems: 'center', gap: 10 }}>
                      {inst.stats?.accepted != null && (
                        <span style={{ color: 'var(--accent)', fontSize: 11 }}>
                          A {inst.stats.accepted}
                          {(inst.stats.rejected ?? 0) > 0 && (
                            <span style={{ color: 'var(--danger)' }}> R {inst.stats.rejected}</span>
                          )}
                        </span>
                      )}
                      <strong style={{ color: inst.stats?.hashrate_hs ? 'var(--accent)' : '#8b95a5' }}>
                        {inst.stats?.hashrate_hs != null ? formatHashrate(inst.stats.hashrate_hs) : 'n/a'}
                      </strong>
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        )}

        <div className="wk-ident-meta">
          <div className="wk-ident-left">
            <span>
              {row.online ? '在线' : '掉线'}{' '}
              <strong className="mono" style={{ color: row.online ? '#d7dde6' : '#cfd6df' }}>
                {row.online
                  ? formatDuration(row.minerUptimeSec)
                  : row.offlineDurationSec != null
                    ? formatDuration(row.offlineDurationSec)
                    : '从未连接'}
              </strong>
            </span>
            {localIps.length > 0 && (
              <span className="mono">
                IP {localIps.slice(0, 2).join('  ')}
              </span>
            )}
            <span className="mono">Agent {row.agentVersion}</span>
            <span className="mono">LA {row.online ? loadStr : '—'}</span>
            {!topbarSlot && <span className="wk-band-tools">{topbarActions}</span>}
          </div>

          <div className="wk-ident-right">
            {hw?.kernel && <span className="mono">{hw.kernel}</span>}
            {primaryDriver && <span className="hw-green">{primaryDriver}</span>}
            {row.gpus.length > 0 ? (
              <span className="hw-green">
                {row.gpus[0].model} × {row.gpus.length}
              </span>
            ) : (
              <span className="hw-green">{row.logicalCpus ?? '—'}T CPU</span>
            )}
          </div>
        </div>
      </div>

      {/* Dismissible recent unread chips (Screenshot 3) */}
      {(recentUnread?.messages ?? []).length > 0 && (
        <div className="wk-recent-chips">
          {(recentUnread?.messages ?? []).map((m, i) => {
            const key = String(m.message_key ?? m.id ?? i);
            const lvl = String(m.level ?? 'info');
            const ageText = typeof m.at === 'string' ? formatLocalTime(m.at) : '';
            return (
              <span key={key} className={`msg-chip ${lvl}`}>
                <span>{String(m.message ?? m.code ?? 'event')}</span>
                {ageText && <span className="mc-age">{ageText}</span>}
                <button type="button" title="忽略" onClick={() => dismissMutation.mutate(key)}>
                  <X size={11} />
                </button>
              </span>
            );
          })}
          <button
            type="button"
            className="icon-btn"
            style={{ height: 22, minWidth: 22, padding: 0 }}
            title="清空当前未读提示"
            onClick={() => {
              for (const [i, m] of (recentUnread?.messages ?? []).entries()) {
                const key = String(m.message_key ?? m.id ?? i);
                dismissMutation.mutate(key);
              }
            }}
          >
            <Trash2 size={13} />
          </button>
        </div>
      )}

      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn btn-sm btn-ghost" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      {/* Exact HiveOS Floating Sub-Tabs (Screenshot 2) */}
      <div className="tab-bar">
        {([
          ['overview', '概述'],
          ['flight', '飞行表'],
          ['overclock', '超频'],
          ['autofan', 'Autofan'],
          ['sensors', 'BMC'],
          ['bios', 'BIOS'],
          ['performance', '统计'],
          ['messages', '活动'],
          ['software', '软件'],
          ['console', '控制台'],
          ['ssh', '终端'],
          ['logs', '日志'],
          ['settings', '设定'],
        ] as Array<[DetailTab, string]>).map(([k, label]) => (
          <button key={k} className={`tab-btn ${tab === k ? 'active' : ''}`} onClick={() => setTab(k)}>
            <span>{label}</span>
            {k === 'flight' && !hasFlightSheet && (
              <AlertTriangle size={12} style={{ color: 'var(--danger)' }} />
            )}
          </button>
        ))}
      </div>

      {tab === 'overview' && (
        <div>
          {/* Live hashrate & temperature charts shown by default at top of overview */}
          <div className="wk-overview-charts" style={{ marginBottom: 16 }}>
            <div className="card">
              <div className="kpi-label">
                <span>总算力趋势 · <strong className="mono" style={{ color: 'var(--accent)' }}>{formatHashrate(row.totalHashrateHS)}</strong></span>
                <div style={{ display: 'inline-flex', gap: 3 }}>
                  {([1, 6, 24] as const).map((h) => (
                    <button
                      key={h}
                      type="button"
                      className={`btn btn-sm ${histHours === h ? 'btn-blue' : 'btn-ghost'}`}
                      style={{ padding: '1px 6px', fontSize: 10.5 }}
                      onClick={() => setHistHours(h)}
                    >
                      {h}h
                    </button>
                  ))}
                </div>
              </div>
              <Chart option={hashrateChartOption} height={170} />
            </div>

            <div className="card">
              <div className="kpi-label">
                <span>CPU 温度与占用</span>
                <span className="muted mono" style={{ fontSize: 10.5 }}>内存 {memText}</span>
              </div>
              <Chart option={tempChartOption} height={170} />
            </div>
          </div>

          {/* Minimal right-aligned GPU/CPU column headers (Screenshot 3: HASH | TEMP | FAN | POWER | CORE | MEM | PL | [所有]) */}
          <div className="wk-gpu-head">
            <div />
            <div />
            <div className="num wk-hide-md">HASH</div>
            <div className="num">TEMP</div>
            <div className="num wk-hide-md">FAN</div>
            <div className="num wk-hide-md">POWER</div>
            <div className="num">CORE</div>
            <div className="num">MEM</div>
            <div className="num wk-hide-md">PL</div>
            <div className="num">
              <button
                type="button"
                className="wk-gpu-oc-btn"
                title="编辑整机超频"
                onClick={() => {
                  setOcFocusGpu(undefined);
                  setOcModalOpen(true);
                }}
              >
                <Gauge size={13} />
                <span>所有</span>
              </button>
            </div>
          </div>

          <div className="wk-gpu-list">
            {row.gpus.map((g, i) => {
              const isNV = g.vendor.toLowerCase().includes('nvidia');
              const isAMD = g.vendor.toLowerCase().includes('amd');
              const vendorKey = isNV ? `nvidia:${i}` : isAMD ? `amd:${i}` : String(i);
              const busLabel = g.busId || (g.bus != null ? `${g.bus.toString(16).padStart(2, '0')}:00.0` : '—');
              const ocDisp = resolveGpuOCDisplay(
                data.oc_profile,
                g.vendor,
                vendorKey,
                i,
                g.coreMHz,
                g.memMHz,
                g.powerLimitW,
              );
              const memDesc = [g.memVendor, g.memType].filter(Boolean).join(' ');
              const plRange =
                g.powerMinW != null && g.powerDefaultW != null && g.powerMaxW != null
                  ? `PL ${Math.round(g.powerMinW)} W, ${Math.round(g.powerDefaultW)} W, ${Math.round(g.powerMaxW)} W`
                  : g.powerLimitW != null
                    ? `PL ${Math.round(g.powerLimitW)} W`
                    : '';
              const subParts = [
                memDesc,
                g.vbios,
                plRange,
                g.memTempC != null ? `显存 ${g.memTempC.toFixed(0)}°C` : '',
              ].filter(Boolean);
              const vendorBadge = g.subVendor || (g.vendor ? g.vendor.toUpperCase() : '');
              return (
                <div key={g.id} className="wk-gpu-row">
                  <div className="wk-gpu-id">
                    <strong>GPU {i}</strong>
                    <span>{busLabel}</span>
                  </div>
                  <div className="wk-gpu-model">
                    <div className="wk-gpu-model-top">
                      <span className={isNV ? 'nv' : isAMD ? 'amd' : 'nv'}>{g.model}</span>
                      {(g.vramMB != null || vendorBadge) && (
                        <span className="muted mono" style={{ fontSize: 11 }}>
                          {[g.vramMB != null ? `${g.vramMB} MB` : '', vendorBadge].filter(Boolean).join(' · ')}
                        </span>
                      )}
                    </div>
                    <div className="wk-gpu-model-sub">
                      {subParts.length > 0 ? subParts.join(' · ') : g.vendor || 'GPU'}
                    </div>
                  </div>
                  <div className={`wk-gpu-num wk-hide-md ${g.hashrateHS != null ? 'hash' : ''}`}>
                    {g.hashrateHS != null ? formatHashrate(g.hashrateHS) : ''}
                  </div>
                  <div className={`wk-gpu-num ${g.level}`}>
                    {g.tempC != null ? `${g.tempC.toFixed(0)}°` : ''}
                  </div>
                  <div className="wk-gpu-num fan wk-hide-md">
                    {g.fanPct != null ? `${g.fanPct.toFixed(0)}%` : ''}
                  </div>
                  <div className="wk-gpu-num wk-hide-md">
                    {g.powerW != null ? `${g.powerW.toFixed(0)}W` : ''}
                  </div>
                  <div className="wk-gpu-num">{ocDisp.core}</div>
                  <div className="wk-gpu-num">{ocDisp.mem}</div>
                  <div className="wk-gpu-num wk-hide-md">{ocDisp.pl}</div>
                  <div className="wk-gpu-num">
                    <button
                      type="button"
                      className={`wk-gpu-oc-btn ${ocDisp.hasOverride ? 'active' : ''}`}
                      title={ocDisp.hasOverride ? `GPU ${i} 单卡超频（已单独配置）` : `GPU ${i} 单卡超频`}
                      onClick={() => {
                        setOcFocusGpu({ key: vendorKey, label: `GPU ${i} ${g.model}` });
                        setOcModalOpen(true);
                      }}
                    >
                      <Gauge size={16} />
                    </button>
                  </div>
                </div>
              );
            })}

            {/* CPU Row aligned to the exact same 10-column grid */}
            <div className="wk-gpu-row">
              <div className="wk-gpu-id">
                <strong>CPU</strong>
                <span>{hw?.cpu?.sockets || 1}S/{hw?.cpu?.cores || '—'}C</span>
              </div>
              <div className="wk-gpu-model">
                <div className="wk-gpu-model-top">
                  <span className="cpu">{hw?.cpu?.model || `${row.logicalCpus ?? '—'} 线程处理器`}</span>
                </div>
                <div className="wk-gpu-model-sub">
                  {row.logicalCpus ?? '—'} threads · 内存 {memText}
                </div>
              </div>
              <div className={`wk-gpu-num wk-hide-md ${cpuHashrateHS != null ? 'hash' : ''}`}>
                {cpuHashrateHS != null ? formatHashrate(cpuHashrateHS) : '-'}
              </div>
              <div className={`wk-gpu-num ${classifyTemp(row.cpuTempC, row.gpuTempLimit)}`}>
                {row.cpuTempC != null ? `${row.cpuTempC.toFixed(0)}°` : '-'}
              </div>
              <div className="wk-gpu-num fan wk-hide-md" title={cpuFanTitle}>{cpuFanText}</div>
              <div className="wk-gpu-num wk-hide-md">
                {sys?.cpu_power_w != null ? `${sys.cpu_power_w.toFixed(0)}W` : '-'}
              </div>
              <div className="wk-gpu-num">
                {row.cpuPct != null ? `${row.cpuPct.toFixed(0)}%` : '-'}
              </div>
              <div className="wk-gpu-num" title={memText}>
                {memPct != null ? `${memPct}%` : '-'}
              </div>
              <div className="wk-gpu-num wk-hide-md" title={cpuPLTitle}>{cpuPLText}</div>
              <div className="wk-gpu-num">
                <button
                  type="button"
                  className="wk-gpu-oc-btn"
                  title="CPU / 整机调优"
                  onClick={() => {
                    setOcFocusGpu(undefined);
                    setOcModalOpen(true);
                  }}
                >
                  <Gauge size={16} />
                </button>
              </div>
            </div>
          </div>

          {/* 4 Flat Info Cards directly below GPU rows (Screenshot 3) */}
          <div className="wk-bottom-cards">
            <div className="wk-info-card">
              <div className="val">
                <Zap size={14} style={{ color: 'var(--blue-bolt)' }} />
                <span>{row.powerW != null ? `${row.powerW.toFixed(0)} W` : '-'}</span>
              </div>
              <div className="lbl">功耗</div>
            </div>

            <div className="wk-info-card">
              <div className="val mono">
                <span>oasis-{row.agentVersion}</span>
                <Info size={12} style={{ color: '#6b7480' }} />
              </div>
              <div className="lbl">系统版本</div>
            </div>

            <div className="wk-info-card">
              {gpuDriverEntries.length > 0 ? (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 1, fontSize: 12 }} className="mono">
                  {gpuDriverEntries.map((d) => (
                    <span key={d.prefix} style={{ color: d.isAMD ? '#e04f4f' : 'var(--accent)' }}>
                      {d.prefix} {d.version}
                    </span>
                  ))}
                </div>
              ) : (
                <div className="val green mono">
                  <span>{row.logicalCpus ?? '—'}T</span>
                </div>
              )}
              <div className="lbl">{gpuDriverEntries.length > 0 ? '驱动' : 'CPU 拓扑'}</div>
            </div>

            <div
              className="wk-info-card"
              style={{ cursor: 'pointer' }}
              onClick={() => setTab('sensors')}
              title="点击查看 BMC 传感器与电源"
            >
              <div className={`val ${row.bmcOnline ? 'green' : ''}`}>
                <span>{row.hasBmc ? (row.powerState || (row.bmcOnline ? '在线' : '已配置')) : '未配置'}</span>
              </div>
              <div className="lbl">BMC 带外 · {row.sensorCount} 传感器</div>
            </div>
          </div>

          {/* Borderless 2-Column System Spec List directly on #1b1f25 (Screenshot 3) */}
          <div className="wk-specs-grid">
            <div className="wk-spec-row"><span className="k">主板</span><span className="v">{hw?.board || '—'}</span></div>
            <div className="wk-spec-row"><span className="k">系统类型</span><span className="v">{hw?.os || 'linux'}</span></div>
            <div className="wk-spec-row">
              <span className="k">CPU</span>
              <span className="v">
                <span>{row.logicalCpus ? `${row.logicalCpus} × ` : ''}{hw?.cpu?.model || '待采集'}</span>
                {hw?.cpu?.aes && (
                  <span style={{ color: 'var(--accent)', fontWeight: 600, fontSize: 11.5 }}>AES加密</span>
                )}
              </span>
            </div>
            <div className="wk-spec-row"><span className="k">内核</span><span className="v">{hw?.kernel || '—'}</span></div>
            <div className="wk-spec-row"><span className="k">磁盘模型</span><span className="v">{diskSummary}</span></div>
            <div className="wk-spec-row">
              <span className="k">远程IP</span>
              <span className="v">
                <span>{remoteIpText}</span>
                <button
                  type="button"
                  className="icon-btn"
                  style={{ height: 18, minWidth: 18, padding: 0 }}
                  title="复制 IP"
                  onClick={() => {
                    void navigator.clipboard?.writeText(remoteIpText);
                    setCopiedIp(true);
                    window.setTimeout(() => setCopiedIp(false), 1200);
                  }}
                >
                  <Copy size={11} style={{ color: copiedIp ? 'var(--accent)' : undefined }} />
                </button>
              </span>
            </div>
            <div className="wk-spec-row"><span className="k">BIOS</span><span className="v">{hw?.bios || '—'}</span></div>
            <div className="wk-spec-row">
              <span className="k">本地 IP</span>
              <span className="v">
                {localIps.length > 0 ? (
                  localIps.map((ip) => (
                    <span key={ip} style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                      <span>{ip}</span>
                      <button
                        type="button"
                        className="icon-btn"
                        style={{ height: 18, minWidth: 18, padding: 0 }}
                        title="复制本地 IP"
                        onClick={() => void navigator.clipboard?.writeText(ip)}
                      >
                        <Copy size={10} />
                      </button>
                    </span>
                  ))
                ) : '—'}
              </span>
            </div>
            <div className="wk-spec-row">
              <span className="k">BMC</span>
              <span className="v">
                {row.hasBmc
                  ? String((data.bmc_config as Record<string, unknown>)?.host ?? (data.bmc_config as Record<string, unknown>)?.url ?? '已配置')
                  : '未配置'}
              </span>
            </div>
            <div className="wk-spec-row">
              <span className="k">Mac地址</span>
              <span className="v">{macAddrs.length > 0 ? macAddrs.join(' · ') : '—'}</span>
            </div>
          </div>

        </div>
      )}

      {tab === 'flight' && (
        <div className="card">
          <div className="toolbar" style={{ justifyContent: 'space-between' }}>
            <div className="toolbar" style={{ marginBottom: 0 }}>
              <button className="btn btn-primary" onClick={() => setShowApplyModal(true)}>应用飞行表</button>
              <button className="btn" disabled={dispatchJob.isPending} onClick={() => dispatchJob.mutate({ kind: 'miner', action: { action: 'start' } })}>启动全部</button>
              <button className="btn" disabled={dispatchJob.isPending} onClick={() => dispatchJob.mutate({ kind: 'miner', action: { action: 'restart' } })}>重启全部</button>
              <button className="btn btn-danger" disabled={dispatchJob.isPending} onClick={() => dispatchJob.mutate({ kind: 'miner', action: { action: 'stop' } })}>停止全部</button>
            </div>
          </div>
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>实例</th>
                  <th>飞行表</th>
                  <th>目标状态</th>
                  <th>实际状态</th>
                  <th>算力 / 算法</th>
                  <th>份额 A/R</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {miningInstances.length === 0 && <tr><td colSpan={7} className="muted">暂无托管矿工实例</td></tr>}
                {miningInstances.map((inst) => (
                  <tr key={inst.instance}>
                    <td className="mono" style={{ fontWeight: 600 }}>{inst.instance}</td>
                    <td>
                      {inst.sheet_id && onEditSheet ? (
                        <button className="btn" style={{ padding: '2px 8px', fontSize: 12 }} onClick={() => onEditSheet(inst.sheet_id!)}>
                          {inst.sheet_name || '编辑飞行表'}
                        </button>
                      ) : (
                        inst.sheet_name || '—'
                      )}
                    </td>
                    <td>{inst.desired || '—'}</td>
                    <td><span className={`badge ${inst.phase === 'running' ? 'badge-online' : 'badge-warn'}`}>{inst.phase || 'unknown'}</span></td>
                    <td className="mono">
                      <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                        <CoinIcon symbol={inst.stats?.coin || inst.configured_coin} size={14} />
                        <span>{formatHashrate(inst.stats?.hashrate_hs ?? null)} / {inst.stats?.algorithm || inst.configured_algo || '—'}</span>
                      </span>
                    </td>
                    <td className="mono">{inst.stats?.accepted ?? '—'} / {inst.stats?.rejected ?? '—'}</td>
                    <td>
                      <div className="toolbar" style={{ marginBottom: 0 }}>
                        <button className="btn" onClick={() => dispatchJob.mutate({ kind: 'miner', action: { action: 'restart', instance: inst.instance } })}>重启</button>
                        <button className="btn btn-danger" onClick={() => dispatchJob.mutate({ kind: 'miner', action: { action: 'stop', instance: inst.instance } })}>停止</button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {tab === 'performance' && (
        <div>
          <div className="toolbar">
            {([1, 6, 24, 168] as const).map((h) => (
              <button key={h} className={`btn ${histHours === h ? 'btn-primary' : ''}`} onClick={() => setHistHours(h)}>
                {h === 168 ? '7 天' : `${h} 小时`}
              </button>
            ))}
          </div>
          <div className="card" style={{ marginBottom: 14 }}>
            <div className="kpi-label">历史算力趋势</div>
            <Chart option={hashrateChartOption} height={240} />
          </div>
          <div className="card">
            <div className="kpi-label">CPU 温度与占用趋势</div>
            <Chart option={tempChartOption} height={240} />
          </div>
        </div>
      )}

      {tab === 'messages' && (
        <div className="card">
          <div className="toolbar" style={{ justifyContent: 'space-between' }}>
            <div className="toolbar" style={{ marginBottom: 0 }}>
              {([
                ['all', '全部'],
                ['problems', '告警与错误'],
                ['agent', '矿机事件'],
                ['job', '任务'],
                ['audit', '操作记录'],
              ] as const).map(([k, label]) => (
                <button key={k} className={`btn ${msgFilter === k ? 'btn-primary' : ''}`} onClick={() => setMsgFilter(k)}>
                  {label}
                </button>
              ))}
            </div>
            <div className="toolbar" style={{ marginBottom: 0 }}>
              <label className="checkbox-row">
                <input type="checkbox" checked={unreadOnly} onChange={(e) => setUnreadOnly(e.target.checked)} />
                仅未读
              </label>
              <button className="btn" onClick={() => void refetchMessages()}>刷新</button>
            </div>
          </div>

          {filteredMessages.length === 0 ? (
            <p className="muted">暂无活动记录</p>
          ) : (
            <ul className="msg-feed">
              {filteredMessages.map((m, idx) => {
                const key = String(m.message_key ?? m.id ?? idx);
                const level = String(m.level ?? 'info');
                const source = String(m.source ?? 'agent');
                const detail = (m.detail ?? {}) as Record<string, unknown>;
                const jobStatus = String(detail.status ?? '');
                const output = typeof detail.output === 'string' ? detail.output : '';
                return (
                  <li key={key} className={`msg-feed-item ${level}`}>
                    <div className="msg-feed-head">
                      <span className="mono muted" style={{ fontSize: 12 }}>{String(m.at ?? '—')}</span>
                      <span className="chip-badge">{source}</span>
                      {Boolean(m.instance) && <span className="chip-badge cpu">{String(m.instance)}</span>}
                      <span>{String(m.message ?? m.code ?? 'event')}</span>
                      <span style={{ marginLeft: 'auto', display: 'inline-flex', gap: 6 }}>
                        {source === 'job' && (jobStatus === 'queued' || jobStatus === 'running') && Boolean(detail.job_id) && (
                          <button className="btn btn-danger" style={{ padding: '2px 8px', fontSize: 12 }} onClick={() => cancelJobMutation.mutate(String(detail.job_id))}>
                            取消任务
                          </button>
                        )}
                        {source === 'job' && (jobStatus === 'unknown' || jobStatus === 'reconciling') && Boolean(detail.target_id) && (
                          <button className="btn" style={{ padding: '2px 8px', fontSize: 12 }} onClick={() => setResolvingTarget(String(detail.target_id))}>
                            核实与对账
                          </button>
                        )}
                        {!unreadOnly && (
                          <button className="btn" style={{ padding: '2px 8px', fontSize: 12 }} onClick={() => dismissMutation.mutate(key)}>
                            忽略
                          </button>
                        )}
                      </span>
                    </div>
                    {output && (
                      <details>
                        <summary className="muted" style={{ cursor: 'pointer', fontSize: 12 }}>查看输出</summary>
                        <pre className="log-viewer" style={{ marginTop: 6, maxHeight: 220 }}>{output}</pre>
                      </details>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      )}

      {tab === 'software' && (
        <div className="card">
          <div className="alert-banner warn" style={{ marginBottom: 12 }}>
            未纳管矿工仅做识别，不会按进程名盲杀。纳管后请填写精确停止、启动与 PID 查询命令。
          </div>
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>PID</th>
                  <th>可执行文件</th>
                  <th>托管实例</th>
                  <th>命令行</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {softwareList.length === 0 && <tr><td colSpan={5} className="muted">当前未发现矿工进程</td></tr>}
                {softwareList.map((sw) => (
                  <tr key={sw.pid}>
                    <td className="mono">{sw.pid}</td>
                    <td className="mono">{sw.executable}</td>
                    <td>{sw.managed_instance ? <span className="badge badge-online">{sw.managed_instance}</span> : <span className="badge badge-warn">未纳管</span>}</td>
                    <td className="mono muted" style={{ whiteSpace: 'normal', maxWidth: 420 }}>{sw.cmdline || '—'}</td>
                    <td>
                      {sw.adoption_required && (
                        <button className="btn btn-primary" onClick={() => setAdopting(sw)}>绑定启停方式</button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {tab === 'sensors' && (
        <div>
          <div className="card" style={{ marginBottom: 14 }}>
            <div className="toolbar" style={{ justifyContent: 'space-between' }}>
              <div className="toolbar" style={{ marginBottom: 0 }}>
                <span className="badge badge-online">电源：{row.powerState || '未知'}</span>
                <span className="muted mono">整机功耗：{row.powerW != null ? `${row.powerW.toFixed(1)} W` : '—'}</span>
                <span className="muted mono">传感器：{row.sensorCount} 项</span>
              </div>
              <button className="btn" onClick={() => void refetchSensors()}>刷新</button>
            </div>
            {data.is_controller && (
              <label className="checkbox-row" style={{ marginBottom: 10 }}>
                <input type="checkbox" checked={allowControllerPower} onChange={(e) => setAllowControllerPower(e.target.checked)} />
                允许对主控节点执行危险电源操作 (allow_controller)
              </label>
            )}
            <div className="toolbar" style={{ marginBottom: 0 }}>
              {(['on', 'soft', 'reset', 'cycle', 'off'] as const).map((act) => (
                <button
                  key={act}
                  className={`btn ${act === 'off' || act === 'cycle' ? 'btn-danger' : ''}`}
                  disabled={dispatchJob.isPending || !row.hasBmc}
                  onClick={() => {
                    if (window.confirm(`确认向 ${data.name} 下发电源操作: ${act}？`)) {
                      dispatchJob.mutate({ kind: 'power', action: { action: act, allow_controller: allowControllerPower } });
                    }
                  }}
                >
                  {act.toUpperCase()}
                </button>
              ))}
            </div>
          </div>

          <div className="card" style={{ marginBottom: 14 }}>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))', gap: 10, marginBottom: 12 }}>
              <div style={{ padding: '8px 10px', borderRadius: 4, background: 'var(--bg-input)' }}>
                <div className="muted" style={{ fontSize: 11 }}>最高温度</div>
                <div className="mono" style={{ fontWeight: 600 }}>
                  {hottestSensor ? `${hottestSensor.reading.toFixed(1)} °C` : '—'}
                </div>
                {hottestSensor && <div className="muted" style={{ fontSize: 10.5 }}>{hottestSensor.name}</div>}
              </div>
              <div style={{ padding: '8px 10px', borderRadius: 4, background: 'var(--bg-input)' }}>
                <div className="muted" style={{ fontSize: 11 }}>活跃风扇</div>
                <div className="mono" style={{ fontWeight: 600 }}>
                  {activeFan ? `${activeFan.reading.toFixed(0)} RPM` : '—'}
                </div>
                {activeFan && <div className="muted" style={{ fontSize: 10.5 }}>{activeFan.name}</div>}
              </div>
              <div style={{ padding: '8px 10px', borderRadius: 4, background: 'var(--bg-input)' }}>
                <div className="muted" style={{ fontSize: 11 }}>传感器健康</div>
                <div className="mono" style={{ fontWeight: 600 }}>
                  <span style={{ color: 'var(--accent)' }}>{okSensors} OK</span>
                  {alertSensors > 0 && <span style={{ color: 'var(--warn)', marginLeft: 8 }}>{alertSensors} 告警</span>}
                </div>
                <div className="muted" style={{ fontSize: 10.5 }}>共 {sensorItems.length} 项</div>
              </div>
            </div>

            {unsupportedCaps.length > 0 && (
              <div className="alert-banner warn" style={{ marginBottom: 10 }}>
                设备未提供的能力：{unsupportedCaps.join(', ')}
              </div>
            )}

            <div className="toolbar" style={{ flexWrap: 'wrap', gap: 6, marginBottom: 10 }}>
              {([
                ['all', '全部'],
                ['temp', '温度'],
                ['fan', '风扇'],
                ['voltage', '电压'],
                ['power', '功耗'],
                ['other', '其他'],
              ] as const)
                .filter(([k]) => k === 'all' || sensorCounts[k] > 0)
                .map(([k, label]) => (
                  <button
                    key={k}
                    type="button"
                    className={`btn btn-sm ${sensorCategory === k ? 'btn-primary' : ''}`}
                    onClick={() => setSensorCategory(k)}
                  >
                    {label} ({sensorCounts[k]})
                  </button>
                ))}
              <div className="toolbar-spacer" />
              <input
                className="input"
                style={{ width: 180, padding: '4px 8px', fontSize: 12 }}
                placeholder="搜索传感器名称..."
                value={sensorSearch}
                onChange={(e) => setSensorSearch(e.target.value)}
              />
              <select
                className="input"
                style={{ width: 'auto', padding: '4px 8px', fontSize: 12 }}
                value={sensorPageSize}
                onChange={(e) => setSensorPageSize(Number(e.target.value))}
              >
                <option value={12}>12 条/页</option>
                <option value={24}>24 条/页</option>
                <option value={50}>50 条/页</option>
              </select>
            </div>

            <div className="table-wrap">
              <table className="data-table dense-table">
                <thead>
                  <tr><th>传感器</th><th>读数</th><th>单位</th><th>健康</th></tr>
                </thead>
                <tbody>
                  {pageSensors.length === 0 && (
                    <tr><td colSpan={4} className="muted">{sensorItems.length === 0 ? '暂无 BMC 传感器数据' : '无匹配传感器'}</td></tr>
                  )}
                  {pageSensors.map((it, i) => {
                    const hl = (it.health || '').toLowerCase();
                    const badgeCls =
                      hl === 'ok'
                        ? 'badge-online'
                        : hl === 'warning' || hl === 'nc' || hl === 'lnc' || hl === 'unc'
                          ? 'badge-warn'
                          : hl === 'critical' || hl === 'cr' || hl === 'nr'
                            ? 'badge-offline'
                            : '';
                    const readingText =
                      typeof it.reading === 'number'
                        ? Number.isInteger(it.reading)
                          ? String(it.reading)
                          : it.reading.toFixed(3).replace(/\.?0+$/, '')
                        : (it.reading ?? '—');
                    return (
                      <tr key={`${it.name ?? 's'}-${i}`}>
                        <td>{it.name || '—'}</td>
                        <td className="mono">{readingText}</td>
                        <td className="mono muted">{it.unit || '—'}</td>
                        <td>
                          {badgeCls ? (
                            <span className={`badge ${badgeCls}`}>{it.health}</span>
                          ) : (
                            <span className="muted">{it.health || '未知'}</span>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>

            {filteredSensors.length > 0 && (
              <div className="toolbar" style={{ marginTop: 10, marginBottom: 0, justifyContent: 'space-between' }}>
                <span className="muted mono" style={{ fontSize: 12 }}>
                  共 {filteredSensors.length} 项 · 第 {clampedSensorPage} / {sensorMaxPage} 页
                </span>
                <div style={{ display: 'inline-flex', gap: 6 }}>
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={clampedSensorPage <= 1}
                    onClick={() => setSensorPage((p) => Math.max(1, p - 1))}
                  >
                    上一页
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    disabled={clampedSensorPage >= sensorMaxPage}
                    onClick={() => setSensorPage((p) => Math.min(sensorMaxPage, p + 1))}
                  >
                    下一页
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {tab === 'overclock' && (
        <div className="card">
          <div className="toolbar" style={{ justifyContent: 'space-between' }}>
            <div>
              <strong>当前超频配置：</strong>
              <span className="mono muted" style={{ marginLeft: 8 }}>{summarizeOCProfile(data.oc_profile)}</span>
            </div>
            <div style={{ display: 'flex', gap: 6 }}>
              <button
                className="btn btn-sm btn-primary"
                onClick={() => {
                  setOcFocusGpu(undefined);
                  setOcModalOpen(true);
                }}
              >
                <Zap size={12} /> 编辑整机超频
              </button>
              <button
                className="btn btn-sm btn-danger"
                disabled={saveOCMutation.isPending}
                onClick={() => saveOCMutation.mutate({ profile: { enabled: false }, applyNow: false })}
              >
                禁用超频
              </button>
            </div>
          </div>

          <div className="card" style={{ background: 'var(--bg-input)', marginTop: 10 }}>
            <div className="kpi-label" style={{ marginBottom: 8 }}>从超频模板快速应用</div>
            <div className="toolbar" style={{ marginBottom: 0 }}>
              <select className="input" style={{ maxWidth: 320 }} value={ocTplPick} onChange={(e) => setOcTplPick(e.target.value)}>
                <option value="">选择超频模板...</option>
                {(ocTemplatesData?.templates ?? []).map((t) => (
                  <option key={t.id} value={t.id}>{t.name} ({summarizeOCProfile(t.config)})</option>
                ))}
              </select>
              <button
                className="btn btn-sm btn-primary"
                disabled={!ocTplPick || saveOCMutation.isPending}
                onClick={() => {
                  const hit = (ocTemplatesData?.templates ?? []).find((t) => t.id === ocTplPick);
                  if (hit) {
                    saveOCMutation.mutate({
                      templateId: hit.id,
                      profile: (hit.config ?? { enabled: true }) as OCProfile,
                      applyNow: true,
                    });
                  }
                }}
              >
                应用并立即下发
              </button>
            </div>
          </div>

          <pre className="log-viewer" style={{ marginTop: 12, maxHeight: 260 }}>
            {JSON.stringify(data.oc_profile ?? { enabled: false }, null, 2)}
          </pre>
        </div>
      )}

      {tab === 'autofan' && (
        <form
          className="card"
          onSubmit={(e: FormEvent) => {
            e.preventDefault();
            saveAutofanMutation.mutate();
          }}
        >
          <div className="kpi-label" style={{ marginBottom: 10 }}>
            <span>AutoFan 闭环温控守护（由 Ubuntu oasis-agent 每 5s 执行）</span>
          </div>
          <div className="form-grid">
            <div className="form-field full">
              <label className="checkbox-row">
                <input type="checkbox" checked={afEnabled} onChange={(e) => setAfEnabled(e.target.checked)} />
                <strong>启用 AutoFan 自动调速</strong>
              </label>
            </div>
            <div className="form-field">
              <label className="form-label">目标核心温度 (°C)</label>
              <input className="input mono" type="number" value={afTargetCore} onChange={(e) => setAfTargetCore(Number(e.target.value))} />
            </div>
            <div className="form-field">
              <label className="form-label">目标显存温度 (°C, 0=忽略)</label>
              <input className="input mono" type="number" value={afTargetMem} onChange={(e) => setAfTargetMem(Number(e.target.value))} />
            </div>
            <div className="form-field">
              <label className="form-label">最低风扇转速 (%)</label>
              <input className="input mono" type="number" min={0} max={100} value={afMinFan} onChange={(e) => setAfMinFan(Number(e.target.value))} />
            </div>
            <div className="form-field">
              <label className="form-label">最高风扇转速 (%)</label>
              <input className="input mono" type="number" min={0} max={100} value={afMaxFan} onChange={(e) => setAfMaxFan(Number(e.target.value))} />
            </div>
            <div className="form-field">
              <label className="form-label">临界保护温度 (°C, 0=不触发)</label>
              <input className="input mono" type="number" value={afCritTemp} onChange={(e) => setAfCritTemp(Number(e.target.value))} />
            </div>
            <div className="form-field">
              <label className="form-label">临界高温动作</label>
              <select className="input" value={afCritAction} onChange={(e) => setAfCritAction(e.target.value)}>
                <option value="">仅上报 Critical 告警</option>
                <option value="stop_miner">自动停止矿工</option>
                <option value="reboot">自动重启 Ubuntu 主机</option>
              </select>
            </div>
            <div className="form-field full">
              <label className="checkbox-row">
                <input type="checkbox" checked={afRebootErr} onChange={(e) => setAfRebootErr(e.target.checked)} />
                风扇/温度读取异常时标记重启保护
              </label>
            </div>
          </div>
          <div style={{ marginTop: 12, display: 'flex', justifyContent: 'flex-end' }}>
            <button type="submit" className="btn btn-primary" disabled={saveAutofanMutation.isPending}>
              {saveAutofanMutation.isPending ? '保存并推送中...' : '保存并实时同步'}
            </button>
          </div>
        </form>
      )}

      {tab === 'bios' && (
        <Suspense fallback={<div className="muted" style={{ padding: 12 }}>加载 BIOS 面板...</div>}>
          <BiosPanel machineId={machineId} machineName={data.name} hasBmc={row.hasBmc} />
        </Suspense>
      )}

      {tab === 'console' && (
        <div className="card">
          <div className="toolbar">
            <select className="input" style={{ maxWidth: 260 }} value={consoleInst} onChange={(e) => setConsoleInst(e.target.value)}>
              <option value="">选择运行实例...</option>
              {miningInstances.map((i) => <option key={i.instance} value={i.instance}>{i.instance} ({i.phase})</option>)}
            </select>
          </div>
          {consoleInst ? (
            <Suspense fallback={<div className="muted" style={{ padding: 12 }}>加载控制台...</div>}>
              <TerminalPanel machineId={machineId} instance={consoleInst} />
            </Suspense>
          ) : (
            <p className="muted">当前没有可连接的托管矿工实例。</p>
          )}
        </div>
      )}

      {tab === 'ssh' && (
        <div className="card">
          <div className="toolbar">
            <button className={`btn ${termMode === 'agent' ? 'btn-primary' : ''}`} onClick={() => setTermMode('agent')}>AgentHub 终端</button>
            <button className={`btn ${termMode === 'ssh' ? 'btn-primary' : ''}`} onClick={() => setTermMode('ssh')}>紧急 SSH 终端</button>
          </div>
          <Suspense fallback={<div className="muted" style={{ padding: 12 }}>加载终端...</div>}>
            <TerminalPanel machineId={machineId} mode={termMode} />
          </Suspense>
        </div>
      )}

      {tab === 'logs' && (
        <div className="card">
          <div className="toolbar" style={{ justifyContent: 'space-between' }}>
            <div className="toolbar" style={{ marginBottom: 0 }}>
              <select className="input" style={{ maxWidth: 220 }} value={logInst} onChange={(e) => { setLogInst(e.target.value); void fetchLog(e.target.value); }}>
                <option value="">选择实例...</option>
                {miningInstances.map((i) => <option key={i.instance} value={i.instance}>{i.instance}</option>)}
              </select>
              <button className="btn btn-primary" disabled={!logInst} onClick={() => void fetchLog(logInst)}>拉取日志</button>
              <label className="checkbox-row">
                <input type="checkbox" checked={logAutoPoll} onChange={(e) => setLogAutoPoll(e.target.checked)} />
                自动刷新 (3s)
              </label>
            </div>
          </div>
          <pre className="log-viewer">{logText || '请选择实例并点击「拉取日志」'}</pre>
          {row.hasBmc && (
            <details style={{ marginTop: 14 }}>
              <summary className="muted" style={{ cursor: 'pointer' }}>BMC 硬件事件 (SEL)</summary>
              <pre className="log-viewer" style={{ marginTop: 8, maxHeight: 220 }}>
                {JSON.stringify(bmcEventsData?.data ?? { items: [] }, null, 2)}
              </pre>
            </details>
          )}
        </div>
      )}

      {tab === 'settings' && (
        <div className="form-grid">
          <form
            className="card"
            onSubmit={(e: FormEvent) => {
              e.preventDefault();
              savePolicyMutation.mutate();
            }}
          >
            <div className="kpi-label" style={{ marginBottom: 10 }}>看门狗与自动恢复策略</div>
            <div className="form-grid">
              <div className="form-field full">
                <label className="checkbox-row">
                  <input type="checkbox" checked={wdEnabled} onChange={(e) => setWdEnabled(e.target.checked)} />
                  启用单调时钟看门狗
                </label>
              </div>
              <div className="form-field"><label className="form-label">预热时间 (s)</label><input className="input mono" type="number" value={wdWarmup} onChange={(e) => setWdWarmup(Number(e.target.value))} /></div>
              <div className="form-field"><label className="form-label">异常超时 (s)</label><input className="input mono" type="number" value={wdBadTimeout} onChange={(e) => setWdBadTimeout(Number(e.target.value))} /></div>
              <div className="form-field"><label className="form-label">重启冷却 (s)</label><input className="input mono" type="number" value={wdCooldown} onChange={(e) => setWdCooldown(Number(e.target.value))} /></div>
              <div className="form-field"><label className="form-label">窗口秒数 / 最大重启次数</label><div style={{ display: 'flex', gap: 6 }}><input className="input mono" type="number" value={wdWindow} onChange={(e) => setWdWindow(Number(e.target.value))} /><input className="input mono" type="number" value={wdMaxRestarts} onChange={(e) => setWdMaxRestarts(Number(e.target.value))} /></div></div>
              <div className="form-field"><label className="form-label">最低算力阈值 (H/s，可选)</label><input className="input mono" value={wdMinHS} onChange={(e) => setWdMinHS(e.target.value)} placeholder="留空不限制" /></div>
              <div className="form-field"><label className="form-label">整机重启冷却 (s)</label><input className="input mono" type="number" value={wdRebootCooldown} onChange={(e) => setWdRebootCooldown(Number(e.target.value))} /></div>
              <div className="form-field full">
                <label className="checkbox-row">
                  <input type="checkbox" checked={wdAllowReboot} onChange={(e) => setWdAllowReboot(e.target.checked)} />
                  连续失败后允许看门狗重启主机（第 2 级自愈）
                </label>
              </div>
              <div className="form-field">
                <label className="checkbox-row">
                  <input
                    type="checkbox"
                    checked={wdAllowBMC}
                    disabled={!row.hasBmc}
                    onChange={(e) => setWdAllowBMC(e.target.checked)}
                  />
                  启用 BMC 带外硬断电冷启自愈（第 3 级）
                </label>
                {!row.hasBmc && <span className="muted" style={{ fontSize: 11 }}>请先配置 BMC 后启用</span>}
              </div>
              <div className="form-field">
                <label className="form-label">BMC 自愈冷却 (s)</label>
                <input className="input mono" type="number" value={wdBMCCooldown} onChange={(e) => setWdBMCCooldown(Number(e.target.value))} />
              </div>
            </div>
            <div style={{ marginTop: 12, display: 'flex', justifyContent: 'flex-end' }}>
              <button type="submit" className="btn btn-primary" disabled={savePolicyMutation.isPending}>
                {savePolicyMutation.isPending ? '保存中...' : '保存策略'}
              </button>
            </div>
          </form>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="card">
              <div className="kpi-label">连接与资产操作</div>
              <div className="toolbar">
                <button className="btn" disabled={testConnMutation.isPending} onClick={() => testConnMutation.mutate()}>测试连通性</button>
                <button className="btn btn-primary" onClick={() => setShowEdit(true)}>编辑矿机信息</button>
                <button
                  className="btn btn-danger"
                  disabled={deleteMutation.isPending}
                  onClick={() => {
                    if (window.confirm(`确认删除矿机 ${data.name}？此操作为软删除。`)) deleteMutation.mutate();
                  }}
                >
                  删除矿机
                </button>
              </div>
              <div className="muted mono" style={{ fontSize: 12 }}>
                版本 v{data.version} · SSH 凭据: {data.has_ssh_secret ? '已配置' : '未配置'} · Agent 令牌: {data.has_agent_token ? '已签发' : '未签发'}
              </div>
            </div>

            <div className="card">
              <div className="kpi-label">SSH Bootstrap 安装 / 重装 Agent</div>
              <div className="form-field" style={{ marginBottom: 8 }}>
                <label className="form-label">主控 Server URL</label>
                <input className="input mono" value={bootstrapServerUrl} onChange={(e) => setBootstrapServerUrl(e.target.value)} />
              </div>
              <div className="form-field" style={{ marginBottom: 8 }}>
                <label className="form-label">二进制下载前缀（可选）</label>
                <input className="input mono" value={bootstrapDownloadBase} onChange={(e) => setBootstrapDownloadBase(e.target.value)} />
              </div>
              <div className="form-field" style={{ marginBottom: 10 }}>
                <label className="form-label">TLS SHA-256 指纹（可选）</label>
                <input className="input mono" value={bootstrapTlsPin} onChange={(e) => setBootstrapTlsPin(e.target.value)} />
              </div>
              <button className="btn btn-primary" disabled={bootstrapMutation.isPending} onClick={() => bootstrapMutation.mutate()}>
                {bootstrapMutation.isPending ? '部署中...' : '执行 SSH Bootstrap'}
              </button>
            </div>
          </div>
        </div>
      )}

      {showEdit && (
        <Suspense fallback={null}>
          <MachineFormModal machine={data} onClose={() => setShowEdit(false)} />
        </Suspense>
      )}

      {ocModalOpen && (
        <Suspense fallback={null}>
          <OCEditorModal
          title={ocFocusGpu ? `单卡超频 · ${data.name} / ${ocFocusGpu.label}` : `超频配置 · ${data.name}`}
          subtitle="保存后可立即通过 oasis-agent 应用到 Ubuntu 硬件"
          initial={(data.oc_profile ?? { enabled: true }) as OCProfile}
          focusGpu={ocFocusGpu}
          showApplyNow
          saving={saveOCMutation.isPending}
          onClose={() => {
            setOcModalOpen(false);
            setOcFocusGpu(undefined);
          }}
          onSave={(profile, applyNow) => {
            saveOCMutation.mutate({ profile, applyNow });
          }}
        />
        </Suspense>
      )}

      {showApplyModal && (
        <div className="modal-overlay" onClick={() => setShowApplyModal(false)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>应用飞行表 · {data.name}</h2>
              <button className="btn" onClick={() => setShowApplyModal(false)}>关闭</button>
            </div>
            <div className="form-field">
              <label className="form-label">选择飞行表</label>
              <select className="input" value={applySheetId} onChange={(e) => setApplySheetId(e.target.value)}>
                <option value="">请选择飞行表...</option>
                {(sheetsData?.flight_sheets ?? []).map((sh) => (
                  <option key={sh.id} value={sh.id}>{sh.name} (v{sh.version})</option>
                ))}
              </select>
            </div>
            <div className="modal-footer">
              <button className="btn" onClick={() => setShowApplyModal(false)}>取消</button>
              <button className="btn btn-primary" disabled={!applySheetId || dispatchJob.isPending} onClick={() => dispatchJob.mutate({ kind: 'apply', action: { sheet_id: applySheetId } })}>
                下发部署
              </button>
            </div>
          </div>
        </div>
      )}

      {showCmdModal && (
        <div className="modal-overlay" onClick={() => setShowCmdModal(false)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>执行命令 · {data.name}</h2>
              <button className="btn" onClick={() => setShowCmdModal(false)}>关闭</button>
            </div>
            <textarea className="textarea" value={cmdText} onChange={(e) => setCmdText(e.target.value)} />
            <div className="modal-footer">
              <button className="btn" onClick={() => setShowCmdModal(false)}>取消</button>
              <button className="btn btn-primary" disabled={!cmdText.trim() || dispatchJob.isPending} onClick={() => dispatchJob.mutate({ kind: 'command', action: { cmd: cmdText.trim() } })}>
                下发命令
              </button>
            </div>
          </div>
        </div>
      )}

      {logModalOpen && (
        <div className="modal-overlay" onClick={() => setLogModalOpen(false)}>
          <div className="modal-dialog wide" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>实时日志 · {logInst}</h2>
              <div className="toolbar" style={{ marginBottom: 0 }}>
                <label className="checkbox-row">
                  <input type="checkbox" checked={logAutoPoll} onChange={(e) => setLogAutoPoll(e.target.checked)} /> 自动刷新
                </label>
                <button className="btn" onClick={() => void fetchLog(logInst)}>刷新</button>
                <button className="btn" onClick={() => setLogModalOpen(false)}>关闭</button>
              </div>
            </div>
            <pre className="log-viewer">{logText || '加载中...'}</pre>
          </div>
        </div>
      )}

      {adopting && (
        <div className="modal-overlay" onClick={() => setAdopting(null)}>
          <form
            className="modal-dialog"
            onClick={(e) => e.stopPropagation()}
            onSubmit={(e) => {
              e.preventDefault();
              dispatchJob.mutate({
                kind: 'adopt',
                action: {
                  name: adoptName.trim(),
                  pid: adopting.pid,
                  start_identity: adopting.start_identity || '',
                  stop_script: adoptStop,
                  start_script: adoptStart,
                  pid_script: adoptPidScript,
                },
              });
            }}
          >
            <div className="modal-header">
              <h2>纳管已有矿工 · PID {adopting.pid}</h2>
              <button type="button" className="btn" onClick={() => setAdopting(null)}>关闭</button>
            </div>
            <div className="form-field"><label className="form-label">绑定名称 *</label><input className="input mono" required value={adoptName} onChange={(e) => setAdoptName(e.target.value)} /></div>
            <div className="form-field"><label className="form-label">精确停止命令 *</label><textarea className="textarea" required value={adoptStop} onChange={(e) => setAdoptStop(e.target.value)} /></div>
            <div className="form-field"><label className="form-label">启动命令 *</label><textarea className="textarea" required value={adoptStart} onChange={(e) => setAdoptStart(e.target.value)} /></div>
            <div className="form-field"><label className="form-label">PID 查询命令 *</label><textarea className="textarea" required value={adoptPidScript} onChange={(e) => setAdoptPidScript(e.target.value)} /></div>
            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setAdopting(null)}>取消</button>
              <button type="submit" className="btn btn-primary" disabled={dispatchJob.isPending}>提交纳管</button>
            </div>
          </form>
        </div>
      )}

      {resolvingTarget && (
        <div className="modal-overlay" onClick={() => setResolvingTarget(null)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>处理结果不明的操作</h2>
              <button className="btn" onClick={() => setResolvingTarget(null)}>关闭</button>
            </div>
            <div className="form-field">
              <label className="form-label">裁决动作</label>
              <select className="input" value={resolveStatus} onChange={(e) => setResolveStatus(e.target.value as typeof resolveStatus)}>
                <option value="reconcile">重新对账 (保持锁定)</option>
                <option value="succeeded">人工标记成功 (解除锁定)</option>
                <option value="failed">人工标记失败 (解除锁定)</option>
                <option value="cancelled">人工标记取消 (解除锁定)</option>
              </select>
            </div>
            <div className="form-field">
              <label className="form-label">核实说明</label>
              <textarea className="textarea" value={resolveNote} onChange={(e) => setResolveNote(e.target.value)} placeholder="请填写核实依据..." />
            </div>
            <div className="modal-footer">
              <button className="btn" onClick={() => setResolvingTarget(null)}>取消</button>
              <button className="btn btn-primary" disabled={resolveMutation.isPending} onClick={() => resolveMutation.mutate()}>提交处理</button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
