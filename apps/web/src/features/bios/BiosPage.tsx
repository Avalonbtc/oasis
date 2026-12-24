import { useEffect, useMemo, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, safeRandomUUID } from '../../api/client';

interface BIOSSettingItem {
  id: string;
  name: string;
  group?: string;
  kind?: string;
  value: string;
  options?: string[];
  minimum?: number | null;
  maximum?: number | null;
  help?: string;
  condition?: string;
  license?: string;
}

interface BIOSSnapshot {
  revision?: string | null;
  licenses?: string[];
  observed_at?: string | null;
  settings?: BIOSSettingItem[];
  pending?: Record<string, string>;
}

const TERMINAL = new Set(['succeeded', 'failed', 'cancelled', 'unknown', 'blocked']);

export interface BiosPanelProps {
  machineId: string;
  machineName: string;
  hasBmc: boolean;
}

export function BiosPanel({ machineId, machineName, hasBmc }: BiosPanelProps) {
  const qc = useQueryClient();
  const [search, setSearch] = useState('');
  const [groupFilter, setGroupFilter] = useState('');
  const [edits, setEdits] = useState<Record<string, string>>({});
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [activeJobId, setActiveJobId] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  useEffect(() => {
    setEdits({});
    setActiveJobId(null);
    setConfirmOpen(false);
    setFeedback(null);
    setSearch('');
    setGroupFilter('');
  }, [machineId]);

  const { data: biosRes, refetch: refetchBios, isFetching: biosLoading } = useQuery({
    queryKey: ['bios', machineId],
    queryFn: async () => {
      const res = await api.GET('/api/v1/machines/{id}/bios', {
        params: { path: { id: machineId } },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: Boolean(machineId) && hasBmc,
  });

  const { data: jobData } = useQuery({
    queryKey: ['jobs', 'detail', activeJobId],
    queryFn: async () => {
      if (!activeJobId) return null;
      const res = await api.GET('/api/v1/jobs/{id}', {
        params: { path: { id: activeJobId } },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: Boolean(activeJobId),
    refetchInterval: (q) => {
      const st = q.state.data?.status;
      return st && TERMINAL.has(st) ? false : 2000;
    },
  });

  const handledJobIdRef = useRef<string | null>(null);
  useEffect(() => {
    if (!jobData || !TERMINAL.has(jobData.status)) return;
    if (handledJobIdRef.current === jobData.id) return;
    handledJobIdRef.current = jobData.id;
    setActiveJobId(null);
    void refetchBios();
    void qc.invalidateQueries({ queryKey: ['jobs'], exact: true });
    if (jobData.status === 'succeeded') {
      setEdits({});
      setFeedback({ kind: 'ok', text: `BIOS 任务已完成 (${jobData.id.slice(0, 8)})` });
    } else {
      setFeedback({ kind: 'error', text: `BIOS 任务结束状态：${jobData.status}` });
    }
  }, [jobData, refetchBios, qc]);

  const snap = (biosRes?.snapshot ?? null) as BIOSSnapshot | null;
  const settings = snap?.settings ?? [];
  const pending = snap?.pending ?? {};
  const licenses = snap?.licenses ?? [];
  const jobRunning = Boolean(activeJobId && jobData && !TERMINAL.has(jobData.status));
  const hasPending = Object.keys(pending).length > 0;

  const groups = useMemo(
    () => Array.from(new Set(settings.map((s) => s.group || '未分组'))).sort(),
    [settings],
  );

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return settings.filter((f) => {
      const grp = f.group || '未分组';
      if (groupFilter && grp !== groupFilter) return false;
      if (q && !`${f.name} ${grp} ${f.help ?? ''}`.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [settings, groupFilter, search]);

  const changes = settings.filter((f) => edits[f.id] !== undefined && edits[f.id] !== f.value);
  const locked = jobRunning || hasPending;

  const submitBiosJob = useMutation({
    mutationFn: async (input: { kind: 'bios_read' | 'bios_write'; action: Record<string, unknown> }) => {
      const res = await api.POST('/api/v1/jobs', {
        body: {
          kind: input.kind,
          action: input.action,
          canary: false,
          concurrency: 1,
          idempotency_key: safeRandomUUID(),
          targets: [{ machine_id: machineId, machine_name: machineName }],
        },
      });
      if (res.error || !res.data) throw new Error('提交 BIOS 任务失败');
      return res.data;
    },
    onSuccess: (job) => {
      setConfirmOpen(false);
      setActiveJobId(job.id);
      setFeedback({ kind: 'ok', text: `已提交 ${job.kind} 任务 (${job.id.slice(0, 8)})` });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  if (!hasBmc) {
    return (
      <div className="card">
        <div className="alert-banner warn">
          当前矿机尚未配置 BMC（Redfish / IPMI）。请先在「设定 → 编辑矿机信息」或「BMC 设备」中配置 BMC 地址与凭据后管理 BIOS。
        </div>
      </div>
    );
  }

  return (
    <div>
      {feedback && (
        <div
          className={`alert-banner ${feedback.kind}`}
          style={{ marginBottom: 10, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}
        >
          <span>{feedback.text}</span>
          <button className="btn btn-sm btn-ghost" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      <div className="card">
        <div className="bios-toolbar">
          <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
            <strong>{machineName}</strong>
            {licenses.map((l) => <span key={l} className="badge badge-online">{l}</span>)}
            <span className="muted mono" style={{ fontSize: 11.5 }}>
              {snap?.observed_at ? `读取于 ${snap.observed_at}` : '尚未读取快照'}
            </span>
            {snap?.revision && <span className="chip-badge">rev: {snap.revision}</span>}
          </div>

          <div className="toolbar" style={{ marginBottom: 0 }}>
            <button
              className="btn btn-sm"
              disabled={submitBiosJob.isPending || jobRunning || changes.length > 0}
              onClick={() => submitBiosJob.mutate({ kind: 'bios_read', action: { discard_pending: false } })}
            >
              {jobRunning ? '操作进行中...' : '读取 BIOS'}
            </button>
            <button className="btn btn-sm" disabled={changes.length === 0 || locked} onClick={() => setEdits({})}>
              放弃编辑
            </button>
            <button className="btn btn-sm btn-primary" disabled={changes.length === 0 || locked} onClick={() => setConfirmOpen(true)}>
              检查并保存 ({changes.length})
            </button>
          </div>
        </div>

        <div className="alert-banner warn" style={{ marginBottom: 10 }}>
          保存仅写入修改项并自动保留回滚 XML。不会自动重启；NPS / NUMA / 功耗上限等设置需安排重启后回读确认。
        </div>

        {hasPending && (
          <div className="alert-banner warn" style={{ marginBottom: 10 }}>
            <div style={{ fontWeight: 600, marginBottom: 4 }}>存在待生效或待核实的修改：</div>
            {Object.entries(pending).map(([k, v]) => (
              <div key={k} className="mono" style={{ fontSize: 11.5 }}>
                {settings.find((f) => f.id === k)?.name ?? k} → <strong>{v}</strong>
              </div>
            ))}
            <div style={{ marginTop: 8 }}>
              <button
                className="btn btn-sm"
                disabled={submitBiosJob.isPending || jobRunning}
                onClick={() => {
                  if (window.confirm('确认机器已重启并清除待生效标记，重新读取 BIOS？')) {
                    submitBiosJob.mutate({ kind: 'bios_read', action: { discard_pending: true } });
                  }
                }}
              >
                已重启，清除标记
              </button>
            </div>
          </div>
        )}

        {biosLoading ? (
          <p className="muted">加载 BIOS 快照...</p>
        ) : settings.length === 0 ? (
          <p className="muted">暂无缓存快照，请点击「读取 BIOS」获取配置。</p>
        ) : (
          <>
            <div className="toolbar">
              <input
                className="input"
                style={{ maxWidth: 280 }}
                placeholder="搜索 NPS、NUMA、cTDP、Power..."
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              <select className="input" style={{ maxWidth: 260 }} value={groupFilter} onChange={(e) => setGroupFilter(e.target.value)}>
                <option value="">全部菜单分组 ({groups.length})</option>
                {groups.map((g) => <option key={g} value={g}>{g}</option>)}
              </select>
            </div>

            <div className="table-wrap">
              <table className="data-table dense-table">
                <thead>
                  <tr>
                    <th>设置项</th>
                    <th>当前回读值</th>
                    <th>修改值</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((f) => {
                    const val = edits[f.id] ?? f.value;
                    return (
                      <tr key={f.id}>
                        <td style={{ whiteSpace: 'normal', maxWidth: 420 }}>
                          <div style={{ fontWeight: 600 }}>{f.name}</div>
                          <div className="muted" style={{ fontSize: 11 }}>{f.group || '—'}</div>
                          {f.help && (
                            <details style={{ marginTop: 3 }}>
                              <summary className="muted" style={{ cursor: 'pointer', fontSize: 11 }}>说明与条件</summary>
                              <div className="muted" style={{ fontSize: 11 }}>{f.help}</div>
                              {f.condition && <div className="muted" style={{ fontSize: 11 }}>生效条件：{f.condition}</div>}
                              {f.license && <div className="muted" style={{ fontSize: 11 }}>授权：{f.license}</div>}
                            </details>
                          )}
                        </td>
                        <td className="mono">{f.value}</td>
                        <td>
                          <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                            {f.kind === 'Option' && Array.isArray(f.options) && f.options.length > 0 ? (
                              <select
                                className="input mono"
                                style={{ minWidth: 180 }}
                                disabled={locked}
                                value={val}
                                onChange={(e) => setEdits((prev) => ({ ...prev, [f.id]: e.target.value }))}
                              >
                                {f.options.map((opt) => <option key={opt} value={opt}>{opt}</option>)}
                              </select>
                            ) : (
                              <input
                                className="input mono"
                                style={{ minWidth: 180 }}
                                disabled={locked}
                                value={val}
                                onChange={(e) => setEdits((prev) => ({ ...prev, [f.id]: e.target.value }))}
                              />
                            )}
                            {f.kind === 'Numeric' && (
                              <span className="muted mono" style={{ fontSize: 11 }}>
                                范围：{f.minimum ?? '—'} ～ {f.maximum ?? '—'}
                              </span>
                            )}
                            {pending[f.id] !== undefined && (
                              <span className="badge badge-warn">待验证：{pending[f.id]}</span>
                            )}
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </>
        )}
      </div>

      {confirmOpen && (
        <div className="modal-overlay" onClick={() => setConfirmOpen(false)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>确认修改 {machineName} 的 BIOS</h2>
              <button className="btn btn-sm" onClick={() => setConfirmOpen(false)}>关闭</button>
            </div>
            <p className="muted" style={{ margin: 0 }}>将仅提交以下修改项（不重启主机）：</p>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {changes.map((f) => (
                <div key={f.id} className="card" style={{ padding: 10, background: 'var(--bg-input)' }}>
                  <div style={{ fontWeight: 600 }}>{f.name}</div>
                  <div className="muted" style={{ fontSize: 11 }}>{f.group}</div>
                  <div className="mono" style={{ marginTop: 4 }}>
                    {f.value} → <strong style={{ color: 'var(--accent)' }}>{edits[f.id]}</strong>
                  </div>
                </div>
              ))}
            </div>
            <div className="modal-footer">
              <button className="btn" onClick={() => setConfirmOpen(false)}>取消</button>
              <button
                className="btn btn-primary"
                disabled={submitBiosJob.isPending || locked}
                onClick={() => {
                  const map = Object.fromEntries(changes.map((f) => [f.id, edits[f.id]]));
                  submitBiosJob.mutate({
                    kind: 'bios_write',
                    action: {
                      ...(snap?.revision ? { revision: snap.revision } : {}),
                      changes: map,
                    },
                  });
                }}
              >
                保存（不重启）
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

interface BiosPageProps {
  onSelectMachine: (id: string) => void;
}

export function BiosPage({ onSelectMachine }: BiosPageProps) {
  const [machineId, setMachineId] = useState('');

  const { data: telData } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('failed to load machines');
      return res.data;
    },
  });

  const machines = telData?.machines ?? [];
  const selectedMachine = machines.find((m) => m.id === machineId);
  const selectedBmcCfg = selectedMachine?.bmc_config as Record<string, unknown> | undefined;
  const selectedHasBmc = Boolean(selectedBmcCfg && selectedBmcCfg.provider);

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>BIOS 管理</h1>
          <span className="muted" style={{ fontSize: 12 }}>
            通过 BMC / Supermicro SUM 读取与最小化修改配置（不自动重启）
          </span>
        </div>
      </div>

      <div className="toolbar" style={{ marginBottom: 12 }}>
        <select
          className="input"
          style={{ maxWidth: 320 }}
          value={machineId}
          onChange={(e) => setMachineId(e.target.value)}
        >
          <option value="">选择配置了 BMC 的矿机...</option>
          {machines.map((m) => {
            const bmcCfg = m.bmc_config as Record<string, unknown> | undefined;
            const hasBmc = Boolean(bmcCfg && bmcCfg.provider);
            return (
              <option key={m.id} value={m.id} disabled={!hasBmc}>
                {m.name} · {hasBmc ? String(bmcCfg?.host ?? bmcCfg?.url ?? bmcCfg?.provider) : '未配置 BMC'}
              </option>
            );
          })}
        </select>
        {selectedMachine && (
          <button className="btn btn-sm" onClick={() => onSelectMachine(selectedMachine.id)}>
            查看矿机详情
          </button>
        )}
      </div>

      {!machineId || !selectedMachine ? (
        <div className="card">
          <p className="muted" style={{ margin: 0 }}>请在上方选择一台已配置 BMC 的矿机以管理 BIOS。</p>
        </div>
      ) : (
        <BiosPanel
          machineId={selectedMachine.id}
          machineName={selectedMachine.name}
          hasBmc={selectedHasBmc}
        />
      )}
    </div>
  );
}
