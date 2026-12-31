import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Clock, Pencil, Play, Plus, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import type { components } from '../../api/schema.d.ts';

type ScheduleView = components['schemas']['ScheduleView'];

const CRON_PRESETS: Array<[string, string]> = [
  ['0 22 * * *', '每天 22:00（谷电切换）'],
  ['0 8 * * *', '每天 08:00（峰电切换）'],
  ['0 */6 * * *', '每 6 小时'],
  ['0 4 * * 0', '每周日 04:00'],
];

interface SchedulesPageProps {
  farmId?: string;
}

export function SchedulesPage({ farmId }: SchedulesPageProps) {
  const qc = useQueryClient();
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<ScheduleView | null>(null);
  const [name, setName] = useState('');
  const [enabled, setEnabled] = useState(true);
  const [cronExpr, setCronExpr] = useState('0 22 * * *');
  const [actionKind, setActionKind] = useState<'apply' | 'oc' | 'miner' | 'power' | 'command'>('miner');
  const [sheetId, setSheetId] = useState('');
  const [ocTplId, setOcTplId] = useState('');
  const [minerAct, setMinerAct] = useState<'start' | 'restart' | 'stop'>('restart');
  const [powerAct, setPowerAct] = useState<'on' | 'soft' | 'reset' | 'cycle' | 'off'>('reset');
  const [cmdText, setCmdText] = useState('uptime');
  const [targetIds, setTargetIds] = useState<Set<string>>(new Set());
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const { data, isLoading } = useQuery({
    queryKey: ['schedules', farmId ?? ''],
    queryFn: async () => {
      const res = await api.GET('/api/v1/schedules', {
        params: { query: farmId ? { farm_id: farmId } : {} },
      });
      if (res.error) throw new Error('failed to load schedules');
      return res.data;
    },
  });

  const { data: telData } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('failed to load machines');
      return res.data;
    },
  });

  const { data: sheetsData } = useQuery({
    queryKey: ['flight-sheets'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/flight-sheets');
      if (res.error) return null;
      return res.data;
    },
    enabled: modalOpen && actionKind === 'apply',
  });

  const { data: ocData } = useQuery({
    queryKey: ['oc-templates', farmId ?? ''],
    queryFn: async () => {
      const res = await api.GET('/api/v1/oc-templates', {
        params: { query: farmId ? { farm_id: farmId } : {} },
      });
      if (res.error) return null;
      return res.data;
    },
    enabled: modalOpen && actionKind === 'oc',
  });

  const schedules = data?.schedules ?? [];
  const machines = (telData?.machines ?? []).filter((m) => !farmId || m.farm_id === farmId);

  const openCreate = () => {
    setEditing(null);
    setName('');
    setEnabled(true);
    setCronExpr('0 22 * * *');
    setActionKind('miner');
    setMinerAct('restart');
    setSheetId('');
    setOcTplId('');
    setPowerAct('reset');
    setCmdText('uptime');
    setTargetIds(new Set());
    setModalOpen(true);
  };

  const openEdit = (s: ScheduleView) => {
    setEditing(s);
    setName(s.name);
    setEnabled(s.enabled);
    setCronExpr(s.cron_expr);
    const kind = s.action_kind as typeof actionKind;
    setActionKind(kind);
    const act = (s.action ?? {}) as Record<string, unknown>;
    setSheetId(typeof act.sheet_id === 'string' ? act.sheet_id : '');
    setOcTplId('');
    setMinerAct((typeof act.action === 'string' ? act.action : 'restart') as typeof minerAct);
    setPowerAct((typeof act.action === 'string' ? act.action : 'reset') as typeof powerAct);
    setCmdText(typeof act.cmd === 'string' ? act.cmd : 'uptime');
    setTargetIds(new Set(s.target_machine_ids ?? []));
    setModalOpen(true);
  };

  const buildAction = (): Record<string, unknown> => {
    switch (actionKind) {
      case 'apply':
        return { sheet_id: sheetId };
      case 'oc': {
        const hit = (ocData?.templates ?? []).find((t) => t.id === ocTplId);
        if (hit?.config) return hit.config as Record<string, unknown>;
        if (editing && editing.action_kind === 'oc' && editing.action) {
          return editing.action as Record<string, unknown>;
        }
        return { enabled: true };
      }
      case 'miner':
        return { action: minerAct };
      case 'power':
        return { action: powerAct, allow_controller: false };
      case 'command':
        return { cmd: cmdText.trim() };
    }
  };

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (!name.trim()) throw new Error('请填写任务名称');
      if (targetIds.size === 0) throw new Error('请至少选择一台目标矿机');
      if (actionKind === 'apply' && !sheetId) throw new Error('请选择要应用的飞行表');
      if (actionKind === 'command' && !cmdText.trim()) throw new Error('请填写要执行的命令');
      if (actionKind === 'oc' && !ocTplId && editing?.action_kind !== 'oc') {
        throw new Error('请选择超频模板');
      }
      const body = {
        ...(farmId ? { farm_id: farmId } : {}),
        name: name.trim(),
        enabled,
        cron_expr: cronExpr.trim(),
        action_kind: actionKind,
        action: buildAction(),
        target_machine_ids: Array.from(targetIds),
      };
      if (editing) {
        const res = await api.PUT('/api/v1/schedules/{id}', {
          params: { path: { id: editing.id } },
          body,
        });
        if (res.error || !res.data) throw new Error('更新定时任务失败');
        return res.data;
      }
      const res = await api.POST('/api/v1/schedules', { body });
      if (res.error || !res.data) throw new Error('创建定时任务失败（请检查 5 字段 Cron 表达式）');
      return res.data;
    },
    onSuccess: (saved) => {
      setModalOpen(false);
      void qc.invalidateQueries({ queryKey: ['schedules'] });
      setFeedback({ kind: 'ok', text: `定时任务「${saved.name}」已保存` });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const toggleMutation = useMutation({
    mutationFn: async (s: ScheduleView) => {
      const res = await api.PUT('/api/v1/schedules/{id}', {
        params: { path: { id: s.id } },
        body: {
          farm_id: s.farm_id,
          name: s.name,
          enabled: !s.enabled,
          cron_expr: s.cron_expr,
          action_kind: s.action_kind,
          action: s.action,
          target_machine_ids: s.target_machine_ids ?? [],
        },
      });
      if (res.error) throw new Error('切换状态失败');
    },
    onSuccess: () => void qc.invalidateQueries({ queryKey: ['schedules'] }),
  });

  const runNowMutation = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.POST('/api/v1/schedules/{id}/run', { params: { path: { id } } });
      if (res.error || !res.data) throw new Error('立即执行失败');
      return res.data;
    },
    onSuccess: (res) => {
      void qc.invalidateQueries({ queryKey: ['schedules'] });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
      setFeedback({ kind: 'ok', text: `已触发定时任务，任务 ID: ${res.job_id.slice(0, 8)}` });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/api/v1/schedules/{id}', { params: { path: { id } } });
      if (res.error) throw new Error('删除失败');
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['schedules'] });
      setFeedback({ kind: 'ok', text: '定时任务已删除' });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>定时任务 (Schedules)</h1>
          <span className="muted" style={{ fontSize: 12 }}>
            按分时电价 / Cron 自动切换飞行表、超频配置、重启矿工或触发 BMC 电源动作（Asia/Shanghai）
          </span>
        </div>
        <button className="btn btn-sm btn-primary" onClick={openCreate}>
          <Plus size={13} /> 新建定时任务
        </button>
      </div>

      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 10, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn btn-sm btn-ghost" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      <div className="card" style={{ padding: 0 }}>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>名称</th>
                <th>状态</th>
                <th>Cron 表达式</th>
                <th>动作类型</th>
                <th>目标数</th>
                <th>上次执行</th>
                <th style={{ textAlign: 'right' }}>操作</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={7} className="muted">加载中...</td></tr>}
              {!isLoading && schedules.length === 0 && (
                <tr><td colSpan={7} className="muted">暂无定时任务</td></tr>
              )}
              {schedules.map((s) => (
                <tr key={s.id}>
                  <td><strong>{s.name}</strong></td>
                  <td>
                    <button
                      className={`badge ${s.enabled ? 'badge-online' : 'badge-offline'}`}
                      style={{ border: 'none', cursor: 'pointer' }}
                      onClick={() => toggleMutation.mutate(s)}
                    >
                      {s.enabled ? '已启用' : '已暂停'}
                    </button>
                  </td>
                  <td className="mono"><Clock size={11} style={{ verticalAlign: 'middle', marginRight: 4 }} />{s.cron_expr}</td>
                  <td><span className="chip-badge blue">{s.action_kind}</span></td>
                  <td className="mono">{(s.target_machine_ids ?? []).length} 台</td>
                  <td className="mono muted">
                    {s.last_run_at ? (
                      <span title={s.last_error || ''}>
                        {Number.isNaN(Date.parse(s.last_run_at))
                          ? s.last_run_at
                          : new Date(s.last_run_at).toLocaleString('zh-CN', { hour12: false })} · {s.last_status || '—'}
                      </span>
                    ) : '从未执行'}
                  </td>
                  <td style={{ textAlign: 'right' }}>
                    <div className="row-actions">
                      <button className="btn btn-sm" disabled={runNowMutation.isPending} onClick={() => runNowMutation.mutate(s.id)}>
                        <Play size={12} /> 立即执行
                      </button>
                      <button className="btn btn-sm" onClick={() => openEdit(s)}>
                        <Pencil size={12} />
                      </button>
                      <button
                        className="btn btn-sm btn-danger"
                        onClick={() => {
                          if (window.confirm(`确认删除定时任务「${s.name}」？`)) deleteMutation.mutate(s.id);
                        }}
                      >
                        <Trash2 size={12} />
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      {modalOpen && (
        <div className="modal-overlay" onClick={() => setModalOpen(false)}>
          <form
            className="modal-dialog wide"
            onClick={(e) => e.stopPropagation()}
            onSubmit={(e: FormEvent) => {
              e.preventDefault();
              saveMutation.mutate();
            }}
          >
            <div className="modal-header">
              <h2>{editing ? `编辑定时任务 · ${editing.name}` : '新建定时任务'}</h2>
              <button type="button" className="btn btn-sm" onClick={() => setModalOpen(false)}>关闭</button>
            </div>

            <div className="form-grid">
              <div className="form-field">
                <label className="form-label">任务名称 *</label>
                <input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="例如：夜间谷电切换超频" />
              </div>
              <div className="form-field">
                <label className="form-label">Cron 表达式 (分 时 日 月 周) *</label>
                <input className="input mono" required value={cronExpr} onChange={(e) => setCronExpr(e.target.value)} />
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4, marginTop: 4 }}>
                  {CRON_PRESETS.map(([expr, lbl]) => (
                    <button key={expr} type="button" className="stage-link-btn" onClick={() => setCronExpr(expr)}>
                      {lbl}
                    </button>
                  ))}
                </div>
              </div>
              <div className="form-field">
                <label className="form-label">动作类型</label>
                <select className="input" value={actionKind} onChange={(e) => setActionKind(e.target.value as typeof actionKind)}>
                  <option value="miner">矿工启停/重启</option>
                  <option value="apply">切换飞行表</option>
                  <option value="oc">应用超频模板</option>
                  <option value="power">BMC 电源动作</option>
                  <option value="command">执行 Shell 命令</option>
                </select>
              </div>
              <div className="form-field">
                <label className="form-label">动作参数</label>
                {actionKind === 'miner' && (
                  <select className="input" value={minerAct} onChange={(e) => setMinerAct(e.target.value as typeof minerAct)}>
                    <option value="restart">重启全部矿工</option>
                    <option value="start">启动全部矿工</option>
                    <option value="stop">停止全部矿工</option>
                  </select>
                )}
                {actionKind === 'apply' && (
                  <select className="input" value={sheetId} onChange={(e) => setSheetId(e.target.value)}>
                    <option value="">选择飞行表...</option>
                    {(sheetsData?.flight_sheets ?? []).map((sh) => (
                      <option key={sh.id} value={sh.id}>{sh.name} (v{sh.version})</option>
                    ))}
                  </select>
                )}
                {actionKind === 'oc' && (
                  <select className="input" value={ocTplId} onChange={(e) => setOcTplId(e.target.value)}>
                    <option value="">选择超频模板...</option>
                    {(ocData?.templates ?? []).map((t) => (
                      <option key={t.id} value={t.id}>{t.name}</option>
                    ))}
                  </select>
                )}
                {actionKind === 'power' && (
                  <select className="input" value={powerAct} onChange={(e) => setPowerAct(e.target.value as typeof powerAct)}>
                    <option value="on">开机 (ON)</option>
                    <option value="soft">优雅关机 (SOFT)</option>
                    <option value="reset">强制重启 (RESET)</option>
                    <option value="cycle">电源循环 (CYCLE)</option>
                    <option value="off">强制断电 (OFF)</option>
                  </select>
                )}
                {actionKind === 'command' && (
                  <input className="input mono" value={cmdText} onChange={(e) => setCmdText(e.target.value)} />
                )}
              </div>
              <div className="form-field full">
                <label className="checkbox-row">
                  <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
                  启用此定时任务
                </label>
              </div>
            </div>

            <div className="form-field">
              <label className="form-label">选择目标矿机（已选 {targetIds.size} 台）</label>
              <div style={{ maxHeight: 200, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 5 }}>
                {machines.map((m) => (
                  <label key={m.id} className="checkbox-row" style={{ padding: '5px 8px', background: 'var(--bg-input)', borderRadius: 4 }}>
                    <input
                      type="checkbox"
                      checked={targetIds.has(m.id)}
                      onChange={(e) => {
                        const next = new Set(targetIds);
                        if (e.target.checked) next.add(m.id);
                        else next.delete(m.id);
                        setTargetIds(next);
                      }}
                    />
                    <strong>{m.name}</strong>
                    <span className="muted mono" style={{ fontSize: 11 }}>{m.host}</span>
                  </label>
                ))}
              </div>
            </div>

            <div className="modal-footer">
              <button type="button" className="btn" onClick={() => setModalOpen(false)}>取消</button>
              <button type="submit" className="btn btn-primary" disabled={saveMutation.isPending}>
                {saveMutation.isPending ? '保存中...' : '保存定时任务'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
