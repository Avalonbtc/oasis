import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  LayoutGrid,
  List,
  Pickaxe,
  Play,
  Plus,
  Power,
  Rocket,
  RotateCw,
  Rows3,
  Square,
  Star,
  Terminal,
  Upload,
  Wifi,
  WifiOff,
  Zap,
} from 'lucide-react';
import { api, safeRandomUUID } from '../../api/client';
import { CoinIcon } from '../../components/CoinIcon';
import { useNow } from '../../hooks/useNow';
import { ActionMenu } from '../../components/ActionMenu';
import {
  classifyTemp,
  deriveMachineRow,
  formatDuration,
  formatHashrate,
  type DerivedMachineRow,
  type MachineInput,
} from './model';
import { FleetHistoryPanel } from './FleetHistoryPanel';
const MachineFormModal = lazy(() => import('./MachineFormModal').then((m) => ({ default: m.MachineFormModal })));
const BatchImportModal = lazy(() => import('./BatchImportModal').then((m) => ({ default: m.BatchImportModal })));

type FilterMode = 'all' | 'online' | 'offline' | 'problems' | 'favorites';
type ViewMode = 'dense' | 'comfort' | 'grid';
type SortMode = 'name' | 'uptime' | 'hashrate' | 'load';
type PowerAct = 'on' | 'soft' | 'reset' | 'cycle' | 'off';

const FAV_KEY = 'oasis_favorite_machines';

function loadFavorites(): Set<string> {
  try {
    const raw = localStorage.getItem(FAV_KEY);
    if (!raw) return new Set();
    const arr = JSON.parse(raw);
    return Array.isArray(arr) ? new Set(arr.filter((x) => typeof x === 'string')) : new Set();
  } catch {
    return new Set();
  }
}

interface FleetPageProps {
  farmId?: string;
  onSelectMachine: (id: string) => void;
  onPrefetchMachine?: () => void;
  onOpenEnroll?: () => void;
  onOpenJobs?: () => void;
  onOpenTerminals?: (ids: string[]) => void;
}

function vendorLabel(row: DerivedMachineRow): { cls: string; text: string } {
  if (row.gpus.length > 0) {
    const hasNV = row.gpus.some((g) => g.vendor.toLowerCase().includes('nvidia'));
    const hasAMD = row.gpus.some((g) => g.vendor.toLowerCase().includes('amd'));
    if (hasNV && hasAMD) return { cls: 'nvidia', text: `N+A` };
    if (hasNV) return { cls: 'nvidia', text: `N` };
    if (hasAMD) return { cls: 'amd', text: `A` };
    return { cls: 'nvidia', text: `G×${row.gpus.length}` };
  }
  return { cls: 'cpu', text: row.logicalCpus ? `C ${row.logicalCpus}T` : 'C' };
}

function DeviceHeatStrip({ row }: { row: DerivedMachineRow }) {
  if (row.gpus.length === 0) {
    const cpuLevel = classifyTemp(row.cpuTempC, row.gpuTempLimit);
    return (
      <div className="gpu-strip">
        <span
          className={`gpu-pill ${cpuLevel}`}
          title={`CPU · ${row.hardwareSummary}${row.cpuPct != null ? ` · 占用 ${row.cpuPct.toFixed(0)}%` : ''}`}
        >
          <span className="gp-id">CPU</span>
          <span className="gp-temp">{row.cpuTempC != null ? `${row.cpuTempC.toFixed(0)}°` : '—'}</span>
          <span className="gp-pwr">{row.cpuPct != null ? `${row.cpuPct.toFixed(0)}%` : '—'}</span>
        </span>
      </div>
    );
  }
  return (
    <div className="gpu-strip">
      {row.gpus.map((g, idx) => {
        const busLabel = g.busId || (g.bus != null ? `0x${g.bus.toString(16).padStart(2, '0')}` : '');
        const memDesc = [g.memVendor, g.memType].filter(Boolean).join(' ');
        const tip = [
          `GPU${idx} (${[busLabel, g.model].filter(Boolean).join(' · ')})`,
          g.hashrateHS != null ? `算力 ${formatHashrate(g.hashrateHS)}` : null,
          memDesc || null,
          g.vbios ? `VBIOS ${g.vbios}` : null,
          g.tempC != null ? `核心 ${g.tempC.toFixed(0)}°C` : null,
          g.memTempC != null ? `显存 ${g.memTempC.toFixed(0)}°C` : null,
          g.fanPct != null ? `风扇 ${g.fanPct.toFixed(0)}%` : null,
          g.powerW != null ? `功耗 ${g.powerW.toFixed(0)}W` : null,
          g.coreMHz != null || g.memMHz != null ? `频率 ${g.coreMHz ?? '—'}/${g.memMHz ?? '—'} MHz` : null,
        ]
          .filter(Boolean)
          .join(' | ');
        return (
          <span key={g.id} className={`gpu-pill ${g.level}`} title={tip}>
            <span className="gp-id">G{idx}</span>
            <span className="gp-temp">{g.tempC != null ? `${g.tempC.toFixed(0)}°` : '—'}</span>
            {g.fanPct != null && <span className="gp-fan">{g.fanPct.toFixed(0)}%</span>}
            {g.powerW != null && <span className="gp-pwr">{g.powerW.toFixed(0)}W</span>}
          </span>
        );
      })}
    </div>
  );
}

export function FleetPage({
  farmId = '',
  onSelectMachine,
  onPrefetchMachine,
  onOpenEnroll,
  onOpenJobs,
  onOpenTerminals,
}: FleetPageProps) {
  const now = useNow(15_000);
  const qc = useQueryClient();
  const [filter, setFilter] = useState<FilterMode>('all');
  const [showFilters, setShowFilters] = useState(false);
  const [view, setView] = useState<ViewMode>('dense');
  const [sort, setSort] = useState<SortMode>('name');
  const [sortAsc, setSortAsc] = useState(true);
  const [pageSize, setPageSize] = useState(50);
  const [search, setSearch] = useState('');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [favorites, setFavorites] = useState<Set<string>>(loadFavorites);
  const [page, setPage] = useState(1);

  const [showCreate, setShowCreate] = useState(false);
  const [showImport, setShowImport] = useState(false);
  const [batchModal, setBatchModal] = useState<null | 'command' | 'apply' | 'power'>(null);
  const [batchCanary, setBatchCanary] = useState(true);
  const [batchCommand, setBatchCommand] = useState('uptime');
  const [batchSheetId, setBatchSheetId] = useState('');
  const [batchPowerAction, setBatchPowerAction] = useState<PowerAct>('reset');
  const [batchAllowController, setBatchAllowController] = useState(false);
  const [jobFeedback, setJobFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const { data, isLoading } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('telemetry fetch failed');
      return res.data;
    },
    staleTime: 10_000,
  });

  const { data: sheetsData } = useQuery({
    queryKey: ['flight-sheets'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/flight-sheets');
      if (res.error) throw new Error('flight sheets fetch failed');
      return res.data;
    },
    enabled: batchModal === 'apply',
  });

  const rows = useMemo(() => {
    const machines = ((data?.machines ?? []) as unknown as MachineInput[]).filter(
      (m) => !farmId || m.farm_id === farmId,
    );
    return machines.map((m) => deriveMachineRow(m, now));
  }, [data, now, farmId]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = rows.filter((r) => {
      if (filter === 'online' && !r.online) return false;
      if (filter === 'offline' && r.online) return false;
      if (filter === 'problems' && !r.hasIssue) return false;
      if (filter === 'favorites' && !favorites.has(r.id)) return false;
      if (
        q &&
        !r.name.toLowerCase().includes(q) &&
        !r.host.toLowerCase().includes(q) &&
        !r.groupName.toLowerCase().includes(q) &&
        !r.minersSummary.toLowerCase().includes(q) &&
        !r.sheetSummary.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });

    const sorted = [...list];
    sorted.sort((a, b) => {
      let cmp = 0;
      switch (sort) {
        case 'uptime':
          cmp = (b.minerUptimeSec ?? -1) - (a.minerUptimeSec ?? -1);
          break;
        case 'hashrate':
          cmp = (b.totalHashrateHS ?? -1) - (a.totalHashrateHS ?? -1);
          break;
        case 'load':
          cmp = (b.load1 ?? -1) - (a.load1 ?? -1);
          break;
        default:
          cmp = a.name.localeCompare(b.name, 'zh-CN', { numeric: true });
      }
      return sortAsc ? cmp : -cmp;
    });
    return sorted;
  }, [rows, filter, search, sort, sortAsc, favorites]);

  const maxPage = Math.max(1, Math.ceil(filtered.length / pageSize));

  useEffect(() => {
    setSelected(new Set());
    setPage(1);
  }, [farmId, filter, search]);

  useEffect(() => {
    setPage((p) => Math.min(p, maxPage));
  }, [maxPage, pageSize]);

  const pageRows = filtered.slice((page - 1) * pageSize, page * pageSize);
  const allPageSelected = pageRows.length > 0 && pageRows.every((r) => selected.has(r.id));

  const toggleFavorite = (id: string) => {
    setFavorites((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      try {
        localStorage.setItem(FAV_KEY, JSON.stringify(Array.from(next)));
      } catch {
        // ignore storage errors
      }
      return next;
    });
  };

  const dispatchBatchJob = useMutation({
    mutationFn: async (payload: {
      kind: string;
      action: Record<string, unknown>;
      targetsOverride?: Array<{ machine_id: string; machine_name: string }>;
    }) => {
      const targets =
        payload.targetsOverride ??
        rows
          .filter((r) => selected.has(r.id))
          .map((r) => ({ machine_id: r.id, machine_name: r.name }));
      if (targets.length === 0) throw new Error('请先选择矿机');
      const res = await api.POST('/api/v1/jobs', {
        body: {
          kind: payload.kind,
          action: payload.action,
          canary: payload.targetsOverride ? false : batchCanary,
          concurrency: Math.min(8, targets.length),
          idempotency_key: safeRandomUUID(),
          targets,
        },
      });
      if (res.error || !res.data) throw new Error('任务下发失败');
      return res.data;
    },
    onSuccess: (job) => {
      setBatchModal(null);
      setJobFeedback({ kind: 'ok', text: `已创建任务 ${job.kind}（ID: ${job.id.slice(0, 8)}）` });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (e: Error) => setJobFeedback({ kind: 'error', text: e.message }),
  });

  const openPowerModal = (act: PowerAct) => {
    setBatchPowerAction(act);
    setBatchModal('power');
  };

  const toggleSelectAllPage = (checked: boolean) => {
    const next = new Set(selected);
    for (const r of pageRows) {
      if (checked) next.add(r.id);
      else next.delete(r.id);
    }
    setSelected(next);
  };

  return (
    <div>
      {jobFeedback && (
        <div
          className={`alert-banner ${jobFeedback.kind}`}
          style={{ marginBottom: 10, display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}
        >
          <span>{jobFeedback.text}</span>
          <div style={{ display: 'flex', gap: 6 }}>
            {jobFeedback.kind === 'ok' && onOpenJobs && (
              <button className="btn btn-sm" onClick={onOpenJobs}>查看任务</button>
            )}
            <button className="btn btn-sm btn-ghost" onClick={() => setJobFeedback(null)}>关闭</button>
          </div>
        </div>
      )}

      <FleetHistoryPanel farmId={farmId} />

      {/* Exact HiveOS Floating Workers Toolbar (Screenshot 1) */}
      <div className="workers-toolbar">
        <div className="workers-toolbar-left">
          <input
            type="checkbox"
            checked={allPageSelected}
            onChange={(e) => toggleSelectAllPage(e.target.checked)}
            aria-label="全选当前页"
          />
          <button className={`hive-filter-btn ${filter === 'all' ? 'active' : ''}`} onClick={() => setFilter('all')}>所有</button>
          <button className={`hive-filter-btn ${filter === 'online' ? 'active' : ''}`} onClick={() => setFilter('online')}>在线</button>
          <button className={`hive-filter-btn ${filter === 'offline' ? 'active' : ''}`} onClick={() => setFilter('offline')}>掉线</button>
          <button className={`hive-filter-btn ${filter === 'problems' ? 'active' : ''}`} onClick={() => setFilter('problems')}>有问题</button>
          <button className={`hive-filter-btn ${filter === 'favorites' ? 'active' : ''}`} onClick={() => setFilter('favorites')}>Favorites</button>
          <button
            className="btn btn-sm btn-outline"
            onClick={() => setShowFilters((v) => !v)}
          >
            {showFilters ? '隐藏筛选' : '显示筛选'}
          </button>
        </div>

        <div className="workers-toolbar-right">
          <button
            className="icon-btn"
            title="切换排序方向"
            onClick={() => setSortAsc((v) => !v)}
          >
            <ArrowUpDown size={14} />
          </button>
          <select
            className="hive-sort-select"
            value={sort}
            onChange={(e) => setSort(e.target.value as SortMode)}
          >
            <option value="name">名称</option>
            <option value="uptime">运行时间</option>
            <option value="hashrate">算力</option>
            <option value="load">负载</option>
          </select>
          <button className="icon-btn" title="批量导入" onClick={() => setShowImport(true)}>
            <Upload size={14} />
          </button>
          <button className="icon-btn" title="添加矿机" onClick={() => setShowCreate(true)}>
            <Plus size={15} />
          </button>
          <div className="view-seg" role="group" aria-label="视图切换">
            <button type="button" className={view === 'dense' ? 'active' : ''} title="紧凑行" onClick={() => setView('dense')}>
              <Rows3 size={14} />
            </button>
            <button type="button" className={view === 'comfort' ? 'active' : ''} title="舒适行" onClick={() => setView('comfort')}>
              <List size={14} />
            </button>
            <button type="button" className={view === 'grid' ? 'active' : ''} title="网格卡片" onClick={() => setView('grid')}>
              <LayoutGrid size={14} />
            </button>
          </div>
          {onOpenEnroll && (
            <button className="btn btn-sm btn-outline" onClick={onOpenEnroll}>
              Ubuntu 接入
            </button>
          )}
        </div>
      </div>

      {/* Expandable Filter Drawer */}
      {showFilters && (
        <div className="hive-filter-drawer">
          <input
            className="input"
            style={{ maxWidth: 260 }}
            placeholder="搜索矿机名 / IP / 分组 / 矿工..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <select
            className="input"
            style={{ width: 'auto' }}
            value={pageSize}
            onChange={(e) => setPageSize(Number(e.target.value))}
          >
            <option value={20}>20 / 页</option>
            <option value={50}>50 / 页</option>
            <option value={100}>100 / 页</option>
          </select>
          <button
            className="icon-btn"
            title={sortAsc ? '升序' : '降序'}
            onClick={() => setSortAsc((v) => !v)}
          >
            {sortAsc ? <ArrowUp size={13} /> : <ArrowDown size={13} />}
            <span>{sortAsc ? '升序' : '降序'}</span>
          </button>
          {search && (
            <button className="btn btn-sm btn-ghost" onClick={() => setSearch('')}>清空搜索</button>
          )}
        </div>
      )}

      {/* Contextual Batch Action Bar */}
      {selected.size > 0 && (
        <div className="hive-batch-bar">
          <div className="hive-batch-left">
            <strong>已选 {selected.size} 台矿机</strong>
            <label className="checkbox-row muted">
              <input type="checkbox" checked={batchCanary} onChange={(e) => setBatchCanary(e.target.checked)} />
              金丝雀灰度 (canary)
            </label>
          </div>
          <div className="hive-batch-actions">
            <button className="btn btn-sm btn-primary" onClick={() => setBatchModal('apply')}>
              <Rocket size={12} /> 飞行表
            </button>
            <ActionMenu
              label="矿工"
              icon={<Pickaxe size={12} />}
              disabled={dispatchBatchJob.isPending}
              items={[
                {
                  id: 'start',
                  label: '启动全部矿工',
                  icon: <Play size={12} />,
                  onSelect: () => dispatchBatchJob.mutate({ kind: 'miner', action: { action: 'start' } }),
                },
                {
                  id: 'restart',
                  label: '重启全部矿工',
                  icon: <RotateCw size={12} />,
                  onSelect: () => dispatchBatchJob.mutate({ kind: 'miner', action: { action: 'restart' } }),
                },
                { id: 'sep1', label: '', separator: true },
                {
                  id: 'stop',
                  label: '停止全部矿工',
                  icon: <Square size={12} />,
                  danger: true,
                  onSelect: () => dispatchBatchJob.mutate({ kind: 'miner', action: { action: 'stop' } }),
                },
              ]}
            />
            <ActionMenu
              label="BMC 电源"
              icon={<Power size={12} />}
              items={[
                { id: 'on', label: '开机 (ON)', icon: <Zap size={12} />, onSelect: () => openPowerModal('on') },
                { id: 'soft', label: '优雅关机 (SOFT)', onSelect: () => openPowerModal('soft') },
                { id: 'reset', label: '强制重启 (RESET)', danger: true, onSelect: () => openPowerModal('reset') },
                { id: 'cycle', label: '电源循环 (CYCLE)', danger: true, onSelect: () => openPowerModal('cycle') },
                { id: 'sep2', label: '', separator: true },
                { id: 'off', label: '强制断电 (OFF)', danger: true, onSelect: () => openPowerModal('off') },
              ]}
            />
            <button className="btn btn-sm" onClick={() => setBatchModal('command')}>
              <Terminal size={12} /> 命令
            </button>
            {onOpenTerminals && (
              <button className="btn btn-sm" onClick={() => onOpenTerminals(Array.from(selected))}>
                <Terminal size={12} /> 多机终端
              </button>
            )}
            <button className="btn btn-sm btn-ghost" onClick={() => setSelected(new Set())}>清空</button>
          </div>
        </div>
      )}

      {/* Grid View */}
      {view === 'grid' ? (
        <div className="fleet-grid">
          {isLoading && <div className="muted">加载中...</div>}
          {!isLoading && pageRows.length === 0 && <div className="muted">暂无匹配矿机</div>}
          {pageRows.map((row) => {
            const v = vendorLabel(row);
            return (
              <div
                key={row.id}
                className={`rig-card ${row.online ? '' : 'offline'}`}
                onMouseEnter={onPrefetchMachine}
                onClick={() => onSelectMachine(row.id)}
              >
                <div className="rig-card-head">
                  <div style={{ display: 'flex', alignItems: 'center', gap: 7, minWidth: 0 }}>
                    <input
                      type="checkbox"
                      checked={selected.has(row.id)}
                      onClick={(e) => e.stopPropagation()}
                      onChange={(e) => {
                        const next = new Set(selected);
                        if (e.target.checked) next.add(row.id);
                        else next.delete(row.id);
                        setSelected(next);
                      }}
                    />
                    <button
                      type="button"
                      className={`star-btn ${favorites.has(row.id) ? 'active' : ''}`}
                      onClick={(e) => { e.stopPropagation(); toggleFavorite(row.id); }}
                    >
                      <Star size={13} fill={favorites.has(row.id) ? 'currentColor' : 'none'} />
                    </button>
                    <strong style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{row.name}</strong>
                    {row.hasBmc && <span className={`bmc-dot ${row.bmcOnline ? '' : 'off'}`}>BMC</span>}
                  </div>
                  {row.online ? (
                    <Wifi size={13} style={{ color: 'var(--accent)', flexShrink: 0 }} />
                  ) : (
                    <WifiOff size={13} style={{ color: '#6b7480', flexShrink: 0 }} />
                  )}
                </div>

                <div className="ws-meta mono" style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span>
                    {row.online
                      ? formatDuration(row.minerUptimeSec)
                      : row.offlineDurationSec != null
                        ? formatDuration(row.offlineDurationSec)
                        : '从未连接'}
                  </span>
                  <span className={`ws-vendor ${v.cls}`}>{v.text}</span>
                </div>

                {row.coinRates.length > 0 ? (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 3, minWidth: 0 }}>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, alignItems: 'center' }}>
                      {row.coinRates.map((cr, idx) => (
                        <span
                          key={idx}
                          className="mono"
                          style={{
                            fontSize: 12,
                            color: 'var(--accent)',
                            fontWeight: 600,
                            display: 'inline-flex',
                            alignItems: 'center',
                            gap: 4,
                          }}
                        >
                          <CoinIcon symbol={cr.coin} size={14} />
                          {cr.coin} {formatHashrate(cr.hs)}
                        </span>
                      ))}
                    </div>
                    {row.sheetSummary && (
                      <div
                        className="ws-meta"
                        title={row.sheetSummary}
                        style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: 11 }}
                      >
                        {row.sheetSummary}
                      </div>
                    )}
                  </div>
                ) : (
                  <div className="ws-meta">{row.sheetSummary || row.minersSummary || '无飞行表'}</div>
                )}

                <DeviceHeatStrip row={row} />

                <div className="ws-meta mono" style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span>LA {row.load1 != null ? row.load1.toFixed(2) : '—'}</span>
                  <span>{row.powerW != null ? `${row.powerW.toFixed(0)}W` : '—'}</span>
                </div>
              </div>
            );
          })}
        </div>
      ) : (
        /* Native HiveOS Flat Worker Strips (Screenshot 1) */
        <div className="worker-list">
          {isLoading && <div className="muted" style={{ padding: 12 }}>加载中...</div>}
          {!isLoading && pageRows.length === 0 && (
            <div className="muted" style={{ padding: 18, background: 'var(--bg-surface)', borderRadius: 3 }}>
              暂无匹配矿机
            </div>
          )}
          {pageRows.map((row) => {
            const v = vendorLabel(row);
            return (
              <div
                key={row.id}
                className={`worker-strip ${view === 'comfort' ? 'comfort' : ''} ${row.online ? '' : 'offline'}`}
                onMouseEnter={onPrefetchMachine}
                onClick={() => onSelectMachine(row.id)}
              >
                <div onClick={(e) => e.stopPropagation()}>
                  <input
                    type="checkbox"
                    checked={selected.has(row.id)}
                    onChange={(e) => {
                      const next = new Set(selected);
                      if (e.target.checked) next.add(row.id);
                      else next.delete(row.id);
                      setSelected(next);
                    }}
                  />
                </div>
                <div onClick={(e) => e.stopPropagation()}>
                  <button
                    type="button"
                    className={`star-btn ${favorites.has(row.id) ? 'active' : ''}`}
                    onClick={() => toggleFavorite(row.id)}
                    title="收藏矿机"
                  >
                    <Star size={13} fill={favorites.has(row.id) ? 'currentColor' : 'none'} />
                  </button>
                </div>

                <div className="ws-name">
                  <span>{row.name}</span>
                  {row.isController && <span className="chip-badge ctrl">主控</span>}
                  {row.hasBmc && (
                    <span className={`bmc-dot ${row.bmcOnline ? '' : 'off'}`} title="已配置 BMC">
                      BMC
                    </span>
                  )}
                  {row.hasIssue && row.online && (
                    <span title={row.issues.join('\n')} style={{ color: 'var(--warn)', display: 'inline-flex' }}>
                      <AlertTriangle size={12} />
                    </span>
                  )}
                </div>

                <div title={row.online ? '在线' : '离线'}>
                  {row.online ? (
                    <Wifi size={14} style={{ color: 'var(--accent)' }} />
                  ) : (
                    <WifiOff size={14} style={{ color: '#cfd6df', opacity: 0.72 }} />
                  )}
                </div>

                <div className="ws-meta mono">
                  {row.online
                    ? formatDuration(row.minerUptimeSec)
                    : row.offlineDurationSec != null
                      ? formatDuration(row.offlineDurationSec)
                      : '从未连接'}
                </div>

                <div style={{ display: 'flex', alignItems: 'center', gap: 10, minWidth: 0 }}>
                  <span className={`ws-vendor ${v.cls}`}>{v.text}</span>
                  {row.coinRates.length > 0 ? (
                    <span
                      style={{
                        display: 'inline-flex',
                        alignItems: 'center',
                        gap: 8,
                        minWidth: 0,
                        overflow: 'hidden',
                        whiteSpace: 'nowrap',
                      }}
                    >
                      <span
                        className="mono"
                        style={{
                          fontSize: 12,
                          color: '#e6ebf1',
                          flexShrink: 0,
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 5,
                        }}
                      >
                        <CoinIcon symbol={row.coinRates[0].coin} size={15} />
                        <span style={{ color: 'var(--warn)' }}>{row.coinRates[0].coin}</span>
                        {formatHashrate(row.coinRates[0].hs)}
                      </span>
                      {row.sheetSummary && (
                        <span
                          className="ws-meta"
                          title={row.sheetSummary}
                          style={{ overflow: 'hidden', textOverflow: 'ellipsis', fontSize: 11.5 }}
                        >
                          {row.sheetSummary}
                        </span>
                      )}
                    </span>
                  ) : (
                    <span className="ws-meta">{row.sheetSummary || row.minersSummary || '无飞行表'}</span>
                  )}
                </div>

                <div className="wk-hide-md">
                  <DeviceHeatStrip row={row} />
                </div>

                <div className="ws-meta mono wk-hide-md" title="负载 LA">
                  {row.load1 != null ? `LA ${row.load1.toFixed(2)}` : '—'}
                </div>

                <div className="ws-meta mono wk-hide-md" title="功耗">
                  {row.powerW != null ? `${row.powerW.toFixed(0)} W` : '—'}
                </div>

                <div className="row-actions" onClick={(e) => e.stopPropagation()}>
                  {onOpenTerminals && (
                    <button
                      type="button"
                      className="icon-btn"
                      title="打开终端"
                      onClick={() => onOpenTerminals([row.id])}
                    >
                      <Terminal size={13} />
                    </button>
                  )}
                  <button
                    type="button"
                    className="icon-btn"
                    title="重启矿工"
                    disabled={dispatchBatchJob.isPending}
                    onClick={() =>
                      dispatchBatchJob.mutate({
                        kind: 'miner',
                        action: { action: 'restart' },
                        targetsOverride: [{ machine_id: row.id, machine_name: row.name }],
                      })
                    }
                  >
                    <RotateCw size={12} />
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}

      <div className="workers-footer">
        <span className="mono">
          匹配 {filtered.length} / {rows.length} 台
        </span>
        {maxPage > 1 && (
          <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}>
            <button className="btn btn-sm btn-outline" disabled={page <= 1} onClick={() => setPage((p) => p - 1)}>上一页</button>
            <span className="mono">{page} / {maxPage}</span>
            <button className="btn btn-sm btn-outline" disabled={page >= maxPage} onClick={() => setPage((p) => p + 1)}>下一页</button>
          </div>
        )}
      </div>

      {showCreate && (
        <Suspense fallback={null}>
          <MachineFormModal onClose={() => setShowCreate(false)} />
        </Suspense>
      )}
      {showImport && (
        <Suspense fallback={null}>
          <BatchImportModal onClose={() => setShowImport(false)} />
        </Suspense>
      )}

      {batchModal === 'command' && (
        <div className="modal-overlay" onClick={() => setBatchModal(null)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>批量执行命令（{selected.size} 台）</h2>
              <button className="btn btn-sm" onClick={() => setBatchModal(null)}>关闭</button>
            </div>
            <div className="form-field">
              <label className="form-label">Shell 命令</label>
              <textarea className="textarea" value={batchCommand} onChange={(e) => setBatchCommand(e.target.value)} />
            </div>
            <label className="checkbox-row">
              <input type="checkbox" checked={batchCanary} onChange={(e) => setBatchCanary(e.target.checked)} />
              启用金丝雀首台灰度验证
            </label>
            <div className="modal-footer">
              <button className="btn" onClick={() => setBatchModal(null)}>取消</button>
              <button
                className="btn btn-primary"
                disabled={!batchCommand.trim() || dispatchBatchJob.isPending}
                onClick={() => dispatchBatchJob.mutate({ kind: 'command', action: { cmd: batchCommand.trim() } })}
              >
                {dispatchBatchJob.isPending ? '下发中...' : '下发任务'}
              </button>
            </div>
          </div>
        </div>
      )}

      {batchModal === 'apply' && (
        <div className="modal-overlay" onClick={() => setBatchModal(null)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>批量应用飞行表（{selected.size} 台）</h2>
              <button className="btn btn-sm" onClick={() => setBatchModal(null)}>关闭</button>
            </div>
            <div className="form-field">
              <label className="form-label">选择飞行表</label>
              <select className="input" value={batchSheetId} onChange={(e) => setBatchSheetId(e.target.value)}>
                <option value="">请选择飞行表...</option>
                {(sheetsData?.flight_sheets ?? []).map((sh) => (
                  <option key={sh.id} value={sh.id}>
                    {sh.name} (v{sh.version} · {(sh.tasks ?? []).length} 任务)
                  </option>
                ))}
              </select>
            </div>
            <label className="checkbox-row">
              <input type="checkbox" checked={batchCanary} onChange={(e) => setBatchCanary(e.target.checked)} />
              启用金丝雀首台灰度验证
            </label>
            <div className="modal-footer">
              <button className="btn" onClick={() => setBatchModal(null)}>取消</button>
              <button
                className="btn btn-primary"
                disabled={!batchSheetId || dispatchBatchJob.isPending}
                onClick={() => dispatchBatchJob.mutate({ kind: 'apply', action: { sheet_id: batchSheetId } })}
              >
                {dispatchBatchJob.isPending ? '下发中...' : '下发部署任务'}
              </button>
            </div>
          </div>
        </div>
      )}

      {batchModal === 'power' && (
        <div className="modal-overlay" onClick={() => setBatchModal(null)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>批量 BMC 电源操作（{selected.size} 台）</h2>
              <button className="btn btn-sm" onClick={() => setBatchModal(null)}>关闭</button>
            </div>
            <div className="form-field">
              <label className="form-label">电源动作</label>
              <select className="input" value={batchPowerAction} onChange={(e) => setBatchPowerAction(e.target.value as PowerAct)}>
                <option value="on">开机 (ON)</option>
                <option value="soft">优雅关机 (SOFT)</option>
                <option value="reset">强制重启 (RESET)</option>
                <option value="cycle">电源循环 (CYCLE)</option>
                <option value="off">强制断电 (OFF)</option>
              </select>
            </div>
            <label className="checkbox-row">
              <input type="checkbox" checked={batchAllowController} onChange={(e) => setBatchAllowController(e.target.checked)} />
              允许对主控节点执行危险电源操作 (allow_controller)
            </label>
            <div className="modal-footer">
              <button className="btn" onClick={() => setBatchModal(null)}>取消</button>
              <button
                className="btn btn-danger"
                disabled={dispatchBatchJob.isPending}
                onClick={() =>
                  dispatchBatchJob.mutate({
                    kind: 'power',
                    action: { action: batchPowerAction, allow_controller: batchAllowController },
                  })
                }
              >
                {dispatchBatchJob.isPending ? '下发中...' : '确认下发电源任务'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
