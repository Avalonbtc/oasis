import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Plus,
  RefreshCw,
  Terminal,
  Thermometer,
  Timer,
} from 'lucide-react';
import { api, calibrateServerClock, setCSRFToken } from './api/client';
import type { components } from './api/schema.d.ts';
import { useOasisStream } from './hooks/useOasisStream';
import { LoginPage } from './features/auth/LoginPage';
import { FleetPage } from './features/fleet/FleetPage';
import { FleetSummary } from './features/fleet/FleetSummary';
import { deriveMachineRow, type MachineInput } from './features/fleet/model';

const loadMachineDetail = () => import('./features/fleet/MachineDetailPage');
const loadFlights = () => import('./features/flights/FlightSheetsPage');
const loadBmc = () => import('./features/bmc/BmcPage');
const loadWallets = () => import('./features/wallets/WalletsPage');
const loadJobs = () => import('./features/jobs/JobsPage');

const MachineDetailPage = lazy(() => loadMachineDetail().then((m) => ({ default: m.MachineDetailPage })));
const WalletsPage = lazy(() => loadWallets().then((m) => ({ default: m.WalletsPage })));
const FlightSheetsPage = lazy(() => loadFlights().then((m) => ({ default: m.FlightSheetsPage })));
const OverclockingPage = lazy(() => import('./features/overclock/OverclockingPage').then((m) => ({ default: m.OverclockingPage })));
const SchedulesPage = lazy(() => import('./features/schedules/SchedulesPage').then((m) => ({ default: m.SchedulesPage })));
const FarmModal = lazy(() => import('./features/farms/FarmModal').then((m) => ({ default: m.FarmModal })));
const BmcPage = lazy(() => loadBmc().then((m) => ({ default: m.BmcPage })));
const BiosPage = lazy(() => import('./features/bios/BiosPage').then((m) => ({ default: m.BiosPage })));
const TerminalsPage = lazy(() => import('./features/terminal/TerminalsPage').then((m) => ({ default: m.TerminalsPage })));
const JobsPage = lazy(() => loadJobs().then((m) => ({ default: m.JobsPage })));
const AlertsPage = lazy(() => import('./features/alerts/AlertsPage').then((m) => ({ default: m.AlertsPage })));
const AuditPage = lazy(() => import('./features/audit/AuditPage').then((m) => ({ default: m.AuditPage })));
const SettingsPage = lazy(() => import('./features/settings/SettingsPage').then((m) => ({ default: m.SettingsPage })));

type FarmDTO = components['schemas']['FarmView'];
type MachineView = components['schemas']['MachineView'];
interface TelemetrySnapshot {
  machines: MachineView[];
  online_count: number;
  total_count: number;
}
interface BootCache {
  username: string;
  farms?: { farms: FarmDTO[] };
  telemetry?: TelemetrySnapshot;
  savedAt: number;
}

const BOOT_CACHE_KEY = 'oasis_boot_cache_v1';
const BOOT_CACHE_TTL_MS = 24 * 60 * 60 * 1000;

function readBootCache(): BootCache | null {
  try {
    const raw = localStorage.getItem(BOOT_CACHE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as BootCache;
    if (!parsed || typeof parsed.username !== 'string' || !parsed.username) return null;
    if (typeof parsed.savedAt !== 'number' || Date.now() - parsed.savedAt > BOOT_CACHE_TTL_MS) return null;
    return parsed;
  } catch {
    return null;
  }
}

function writeBootCache(data: BootCache): void {
  try {
    localStorage.setItem(BOOT_CACHE_KEY, JSON.stringify(data));
  } catch {
    // ignore storage quota errors
  }
}

function clearBootCache(): void {
  try {
    localStorage.removeItem(BOOT_CACHE_KEY);
  } catch {
    // ignore storage errors
  }
}

type Tab =
  | 'fleet'
  | 'wallets'
  | 'flights'
  | 'schedules'
  | 'overclock'
  | 'bmc'
  | 'bios'
  | 'terminals'
  | 'jobs'
  | 'alerts'
  | 'audit'
  | 'settings';

const FARM_TABS: Array<[Tab, string]> = [
  ['fleet', '矿机'],
  ['wallets', '钱包'],
  ['flights', '飞行表'],
  ['schedules', '日程'],
  ['overclock', '超频模版'],
  ['bmc', 'BMC'],
  ['bios', 'BIOS'],
  ['terminals', '终端'],
  ['jobs', '任务'],
  ['alerts', '告警'],
  ['audit', '活动'],
  ['settings', '设定'],
];

const VALID_FARM_TABS = new Set<string>(FARM_TABS.map(([id]) => id));

function parseRouteFromLocation(): { tab: Tab; machineId: string | null; farmId: string } {
  const params = new URLSearchParams(window.location.search);
  const farmId = params.get('farm') || '';
  const path = window.location.pathname.replace(/\/+$/, '') || '/';
  const machineMatch = path.match(/^\/machines\/([^/]+)$/);
  if (machineMatch && machineMatch[1]) {
    try {
      return { tab: 'fleet', machineId: decodeURIComponent(machineMatch[1]), farmId };
    } catch {
      return { tab: 'fleet', machineId: machineMatch[1], farmId };
    }
  }
  const seg = path.slice(1).split('/')[0];
  if (seg && VALID_FARM_TABS.has(seg)) {
    return { tab: seg as Tab, machineId: null, farmId };
  }
  return { tab: 'fleet', machineId: null, farmId };
}

function buildRouteUrl(tab: Tab, machineId: string | null, farmId: string, detailTab?: string): string {
  const path =
    tab === 'fleet' && machineId
      ? `/machines/${encodeURIComponent(machineId)}`
      : tab === 'fleet'
        ? '/'
        : `/${tab}`;
  const params = new URLSearchParams();
  if (farmId) params.set('farm', farmId);
  if (tab === 'fleet' && machineId && detailTab && detailTab !== 'overview') {
    params.set('tab', detailTab);
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}

export function App() {
  const qc = useQueryClient();
  const [initialRoute] = useState(parseRouteFromLocation);
  const isPopStateRef = useRef(false);
  const lastBootCacheWriteRef = useRef(0);
  const [initialCache] = useState<BootCache | null>(() => {
    const cached = readBootCache();
    if (cached) {
      if (cached.farms && !qc.getQueryData(['farms'])) {
        qc.setQueryData(['farms'], cached.farms);
      }
      if (cached.telemetry && !qc.getQueryData(['telemetry'])) {
        qc.setQueryData(['telemetry'], cached.telemetry);
      }
    }
    return cached;
  });
  const [checked, setChecked] = useState(Boolean(initialCache));
  const [username, setUsername] = useState<string | null>(initialCache?.username ?? null);
  const [bootstrapFailed, setBootstrapFailed] = useState(false);
  const [tab, setTab] = useState<Tab>(initialRoute.tab);
  const [selectedFarmId, setSelectedFarmId] = useState(initialRoute.farmId);
  const [farmModalTab, setFarmModalTab] = useState<null | 'install' | 'manage'>(null);
  const [selectedMachineId, setSelectedMachineId] = useState<string | null>(initialRoute.machineId);
  const [terminalIds, setTerminalIds] = useState<string[]>([]);
  const [editSheetId, setEditSheetId] = useState<string | null>(null);

  // Sync URL with active tab, machine, and farm (preserving ?tab= when staying on the same machine).
  const isFirstRouteSyncRef = useRef(true);
  useEffect(() => {
    if (isFirstRouteSyncRef.current) {
      isFirstRouteSyncRef.current = false;
      return;
    }
    if (isPopStateRef.current) {
      isPopStateRef.current = false;
      return;
    }
    const curDetailTab =
      tab === 'fleet' && selectedMachineId && window.location.pathname === `/machines/${encodeURIComponent(selectedMachineId)}`
        ? new URLSearchParams(window.location.search).get('tab') || undefined
        : undefined;
    const nextUrl = buildRouteUrl(tab, selectedMachineId, selectedFarmId, curDetailTab);
    const curUrl = window.location.pathname + window.location.search;
    if (nextUrl !== curUrl) {
      window.history.pushState(null, '', nextUrl);
    }
  }, [tab, selectedMachineId, selectedFarmId]);

  useEffect(() => {
    const onPopState = () => {
      const r = parseRouteFromLocation();
      isPopStateRef.current = true;
      setTab(r.tab);
      setSelectedMachineId(r.machineId);
      setSelectedFarmId(r.farmId);
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  const streamStatus = useOasisStream(username !== null);

  const { data: farmsData } = useQuery({
    queryKey: ['farms'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/farms');
      if (res.error) throw new Error('farms fetch failed');
      return res.data;
    },
    enabled: username !== null,
    staleTime: 60_000,
  });

  const { data: machinesData, isError: telemetryError } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('telemetry fetch failed');
      setBootstrapFailed(false);
      return res.data;
    },
    enabled: username !== null,
    staleTime: 30_000,
    refetchInterval: () => (document.hidden ? false : 30_000),
  });

  // Single-RTT bootstrap: session + CSRF + farms + telemetry in one call.
  useEffect(() => {
    let alive = true;
    void fetch('/api/v1/bootstrap', { credentials: 'include' })
      .then(async (res) => {
        calibrateServerClock(res.headers.get('X-Oasis-Time'));
        if (!alive) return;
        if (res.status === 401) {
          clearBootCache();
          qc.clear();
          setCSRFToken('');
          setBootstrapFailed(false);
          setUsername(null);
          return;
        }
        if (!res.ok) {
          setBootstrapFailed(true);
          return;
        }
        const body = (await res.json()) as {
          user: { user_id: string; username: string; csrf_token?: string };
          farms: FarmDTO[];
          machines: MachineView[];
          online_count: number;
          total_count: number;
        };
        if (!alive) return;
        setBootstrapFailed(false);
        if (body.user?.csrf_token) setCSRFToken(body.user.csrf_token);
        const farmsPayload = { farms: body.farms ?? [] };
        const telPayload: TelemetrySnapshot = {
          machines: body.machines ?? [],
          online_count: body.online_count ?? 0,
          total_count: body.total_count ?? 0,
        };
        qc.setQueryData(['farms'], farmsPayload);
        qc.setQueryData(['telemetry'], telPayload);
        setUsername(body.user.username);
        writeBootCache({
          username: body.user.username,
          farms: farmsPayload,
          telemetry: telPayload,
          savedAt: Date.now(),
        });
      })
      .catch(() => {
        if (alive) setBootstrapFailed(true);
      })
      .finally(() => {
        if (alive) setChecked(true);
      });
    return () => {
      alive = false;
    };
  }, [qc]);

  // Keep boot cache telemetry fresh and merge live status into any cached machine detail entry.
  useEffect(() => {
    if (!username || !machinesData) return;
    const list = machinesData.machines ?? [];
    for (const m of list) {
      const existing = qc.getQueryData<MachineView>(['machines', m.id]);
      if (existing) {
        const mergedStatus = {
          ...(existing.status ?? {}),
          ...(m.status ?? {}),
          sensors: existing.status?.sensors ?? m.status?.sensors,
        };
        qc.setQueryData<MachineView>(['machines', m.id], {
          ...existing,
          ...m,
          status: mergedStatus,
        });
      }
    }
    const nowMs = Date.now();
    if (nowMs - lastBootCacheWriteRef.current >= 60_000) {
      lastBootCacheWriteRef.current = nowMs;
      writeBootCache({
        username,
        farms: farmsData ? { farms: farmsData.farms ?? [] } : undefined,
        telemetry: {
          machines: list,
          online_count: machinesData.online_count ?? 0,
          total_count: machinesData.total_count ?? 0,
        },
        savedAt: nowMs,
      });
    }
  }, [username, farmsData, machinesData, qc]);

  // Preload the most-used lazy route chunks during browser idle time.
  useEffect(() => {
    if (!username) return;
    const warm = () => {
      void loadMachineDetail();
      void loadFlights();
      void loadBmc();
      void loadWallets();
      void loadJobs();
    };
    const w = window as Window & {
      requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number;
      cancelIdleCallback?: (id: number) => void;
    };
    if (typeof w.requestIdleCallback === 'function') {
      const id = w.requestIdleCallback(warm, { timeout: 2000 });
      return () => w.cancelIdleCallback?.(id);
    }
    const tid = window.setTimeout(warm, 500);
    return () => window.clearTimeout(tid);
  }, [username]);

  const farms = farmsData?.farms ?? [];
  const activeFarm =
    farms.find((f) => f.id === selectedFarmId) ??
    (selectedFarmId === '' ? farms[0] : undefined);
  const allMachines = machinesData?.machines;
  const machines = useMemo(() => {
    const list = allMachines ?? [];
    return selectedFarmId ? list.filter((m) => m.farm_id === selectedFarmId) : list;
  }, [allMachines, selectedFarmId]);

  const sortedMachines = useMemo(
    () =>
      machines
        .slice()
        .sort((a, b) => a.name.localeCompare(b.name, 'zh-CN', { numeric: true })),
    [machines],
  );

  const { maxTempC, problemCount } = useMemo(() => {
    const now = Date.now();
    let problems = 0;
    let maxT: number | null = null;
    for (const raw of machines as unknown as MachineInput[]) {
      const r = deriveMachineRow(raw, now);
      if (r.hasIssue) problems++;
      if (r.maxTempC != null && (maxT == null || r.maxTempC > maxT)) maxT = r.maxTempC;
    }
    return { maxTempC: maxT, problemCount: problems };
  }, [machines]);

  if (!checked) {
    return (
      <div className="hive-shell">
        <header className="oasis-topbar">
          <div className="oasis-topbar-inner">
            <img src="/oasis-logo-horizontal-dark.svg" alt="Oasis" height={20} />
          </div>
        </header>
        <main className="main-content">
          <div className="muted" style={{ padding: 18 }}>正在加载矿场数据...</div>
        </main>
      </div>
    );
  }
  if (!username) {
    return (
      <LoginPage
        onSuccess={(u) => {
          writeBootCache({ username: u, savedAt: Date.now() });
          setUsername(u);
        }}
      />
    );
  }

  const handleLogout = async () => {
    try {
      await api.POST('/api/v1/auth/logout');
    } catch {
      // Clear local session state even if network/logout fails.
    } finally {
      qc.clear();
      setCSRFToken('');
      clearBootCache();
      setUsername(null);
      setTab('fleet');
      setSelectedFarmId('');
      setSelectedMachineId(null);
      window.history.replaceState(null, '', '/');
      setTerminalIds([]);
      setFarmModalTab(null);
      setEditSheetId(null);
    }
  };

  const goTab = (next: Tab) => {
    setTab(next);
    if (next !== 'fleet') setSelectedMachineId(null);
  };

  const openMachine = (id: string) => {
    setTab('fleet');
    setSelectedMachineId(id);
  };

  const inWorkerView = tab === 'fleet' && selectedMachineId !== null;
  const controllerDisconnected = !streamStatus.connected || bootstrapFailed || telemetryError;

  return (
    <div className="hive-shell">
      <header className="oasis-topbar">
        <div className="oasis-topbar-inner">
          <div className="oasis-crumb">
            <button
              className="oasis-brand-btn"
              onClick={() => {
                setTab('fleet');
                setSelectedMachineId(null);
              }}
            >
              <img src="/oasis-logo-horizontal-dark.svg" alt="Oasis" height={20} />
            </button>
            <span className="oasis-crumb-sep hide-sm">·</span>
            <select
              className="hive-crumb-select"
              aria-label="选择矿场"
              value={selectedFarmId}
              onChange={(e) => {
                setSelectedFarmId(e.target.value);
                setSelectedMachineId(null);
              }}
            >
              <option value="">{farms[0]?.name ? `全部矿场` : '默认矿场'}</option>
              {farms.map((f) => (
                <option key={f.id} value={f.id}>{f.name}</option>
              ))}
            </select>
            <span className="oasis-crumb-sep">·</span>
            <select
              className="hive-crumb-select"
              aria-label="选择矿机"
              value={selectedMachineId ?? ''}
              onChange={(e) => {
                const id = e.target.value;
                if (!id) {
                  setTab('fleet');
                  setSelectedMachineId(null);
                  return;
                }
                openMachine(id);
              }}
            >
              <option value="">选择矿机</option>
              {sortedMachines.map((m) => (
                <option key={m.id} value={m.id}>{m.name}</option>
              ))}
            </select>
          </div>

          <div className="oasis-top-actions">
            {inWorkerView ? (
              <div id="oasis-topbar-worker-slot" className="oasis-top-actions" />
            ) : (
              <>
                <button
                  className="topbar-add-btn"
                  title="矿场管理与新建"
                  onClick={() => setFarmModalTab('manage')}
                >
                  <Plus size={14} strokeWidth={2.5} />
                </button>
                <button
                  className="topbar-icon-btn"
                  title="Ubuntu 零接触一键接入"
                  onClick={() => setFarmModalTab('install')}
                >
                  <Terminal size={15} />
                </button>
                <button
                  className={`topbar-temp-btn ${problemCount > 0 ? 'bad' : ''}`}
                  title={problemCount > 0 ? `最高温 / ${problemCount} 台有问题` : '最高温度阈值'}
                  onClick={() => goTab('alerts')}
                >
                  <Thermometer size={14} />
                  <span>{maxTempC != null ? `${maxTempC.toFixed(0)}°C` : '85°C'}</span>
                </button>
                <button
                  className="topbar-icon-btn"
                  title="任务队列"
                  onClick={() => goTab('jobs')}
                >
                  <Timer size={15} />
                </button>
                <button
                  className="topbar-icon-btn"
                  title="刷新数据"
                  onClick={() => void qc.invalidateQueries()}
                >
                  <RefreshCw size={14} />
                </button>
              </>
            )}

            <button className="oasis-user-btn" title="点击退出登录" onClick={handleLogout}>
              <span>{username}</span>
            </button>
          </div>
        </div>
      </header>

      {!inWorkerView && (
        <>
          <FleetSummary
            farmId={selectedFarmId}
            ratePerKwh={activeFarm?.electricity_price_kwh}
            currency={activeFarm?.currency}
          />

          <nav className="oasis-farm-tabs" aria-label="矿场导航">
            <div className="oasis-farm-tabs-inner">
              {FARM_TABS.map(([id, label]) => (
                <button
                  key={id}
                  className={`farm-tab ${tab === id ? 'active' : ''}`}
                  onClick={() => {
                    setTab(id);
                    setSelectedMachineId(null);
                  }}
                >
                  <span>{label}</span>
                </button>
              ))}
            </div>
          </nav>
        </>
      )}

      {controllerDisconnected && (
        <div
          role="alert"
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            padding: '8px 16px',
            background: 'rgba(240, 85, 95, 0.14)',
            borderBottom: '1px solid rgba(240, 85, 95, 0.35)',
            color: '#ffb4b9',
            fontSize: 13,
          }}
        >
          <span>与主控连接已断开，正在重连… 当前页面展示的可能是断线前的缓存状态</span>
          <button
            className="btn"
            style={{ padding: '4px 10px', fontSize: 12, flexShrink: 0 }}
            onClick={() => {
              void qc.invalidateQueries({ queryKey: ['telemetry'] });
              void qc.invalidateQueries({ queryKey: ['farms'] });
            }}
          >
            立即重试
          </button>
        </div>
      )}

      {controllerDisconnected && (
        <div
          role="alert"
          style={{
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 12,
            padding: '8px 16px',
            background: 'rgba(240, 85, 95, 0.14)',
            borderBottom: '1px solid rgba(240, 85, 95, 0.35)',
            color: '#ffb4b9',
            fontSize: 13,
          }}
        >
          <span>与主控连接已断开，正在重连… 当前页面展示的可能是断线前的缓存状态</span>
          <button
            className="btn"
            style={{ padding: '4px 10px', fontSize: 12, flexShrink: 0 }}
            onClick={() => {
              void qc.invalidateQueries({ queryKey: ['telemetry'] });
              void qc.invalidateQueries({ queryKey: ['farms'] });
            }}
          >
            立即重试
          </button>
        </div>
      )}

      <main className="main-content">
        <Suspense fallback={<div className="muted" style={{ padding: 18 }}>加载中...</div>}>
          {tab === 'fleet' &&
            (selectedMachineId ? (
              <MachineDetailPage
                key={selectedMachineId}
                machineId={selectedMachineId}
                onBack={() => setSelectedMachineId(null)}
                onEditSheet={(sid) => {
                  setEditSheetId(sid);
                  setSelectedMachineId(null);
                  setTab('flights');
                }}
              />
            ) : (
              <FleetPage
                farmId={selectedFarmId}
                onOpenEnroll={() => setFarmModalTab('install')}
                onSelectMachine={openMachine}
                onPrefetchMachine={() => void loadMachineDetail()}
                onOpenJobs={() => goTab('jobs')}
                onOpenTerminals={(ids) => {
                  setTerminalIds(ids);
                  goTab('terminals');
                }}
              />
            ))}

          {tab === 'wallets' && <WalletsPage />}
          {tab === 'flights' && (
            <FlightSheetsPage
              editSheetId={editSheetId}
              onClearEditSheet={() => setEditSheetId(null)}
            />
          )}
          {tab === 'overclock' && <OverclockingPage farmId={selectedFarmId || undefined} />}
          {tab === 'schedules' && <SchedulesPage farmId={selectedFarmId || undefined} />}
          {tab === 'bmc' && <BmcPage onSelectMachine={openMachine} />}
          {tab === 'bios' && <BiosPage onSelectMachine={openMachine} />}
          {tab === 'terminals' && <TerminalsPage initialIds={terminalIds} />}
          {tab === 'jobs' && <JobsPage />}
          {tab === 'alerts' && <AlertsPage />}
          {tab === 'audit' && <AuditPage />}
          {tab === 'settings' && <SettingsPage />}
        </Suspense>
      </main>

      {farmModalTab && (
        <Suspense fallback={null}>
          <FarmModal
            farms={farms}
            activeFarmId={selectedFarmId}
            initialTab={farmModalTab}
            onSelectFarm={setSelectedFarmId}
            onClose={() => setFarmModalTab(null)}
          />
        </Suspense>
      )}
    </div>
  );
}
