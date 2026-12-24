import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Plus, Zap } from 'lucide-react';
import { api, safeRandomUUID } from '../../api/client';
import type { components } from '../../api/schema.d.ts';
import { MachineFormModal } from '../fleet/MachineFormModal';
import { deriveMachineRow, type MachineInput } from '../fleet/model';
import { useNow } from '../../hooks/useNow';

type MachineView = components['schemas']['MachineView'];

interface BmcPageProps {
  onSelectMachine: (id: string) => void;
}

export function BmcPage({ onSelectMachine }: BmcPageProps) {
  const qc = useQueryClient();
  const now = useNow(15_000);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [bindTargetId, setBindTargetId] = useState('');
  const [editingMachine, setEditingMachine] = useState<MachineView | null | 'new'>(null);
  const [powerModalOpen, setPowerModalOpen] = useState(false);
  const [powerAction, setPowerAction] = useState<'on' | 'soft' | 'reset' | 'cycle' | 'off'>('reset');
  const [allowController, setAllowController] = useState(false);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const { data, isLoading } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('failed to load telemetry');
      return res.data;
    },
  });

  const machines = data?.machines ?? [];
  const hasBmcConfig = (m: MachineView) =>
    Boolean(m.bmc_config && typeof m.bmc_config === 'object' && (m.bmc_config as Record<string, unknown>).provider);

  const configured = machines.filter(hasBmcConfig);
  const unconfigured = machines.filter((m) => !hasBmcConfig(m));

  const powerMutation = useMutation({
    mutationFn: async () => {
      const targets = configured
        .filter((m) => selected.has(m.id))
        .map((m) => ({ machine_id: m.id, machine_name: m.name }));
      if (targets.length === 0) throw new Error('请先选择 BMC 设备');
      const res = await api.POST('/api/v1/jobs', {
        body: {
          kind: 'power',
          action: { action: powerAction, allow_controller: allowController },
          canary: false,
          concurrency: Math.min(8, targets.length),
          idempotency_key: safeRandomUUID(),
          targets,
        },
      });
      if (res.error || !res.data) throw new Error('下发电源任务失败');
      return res.data;
    },
    onSuccess: (job) => {
      setPowerModalOpen(false);
      setFeedback({ kind: 'ok', text: `已下发批量电源任务 (${job.id.slice(0, 8)})` });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>BMC 设备</h1>
          <span className="muted" style={{ fontSize: 12 }}>
            带外 Redfish / IPMI 绑定、传感器与电源控制
          </span>
        </div>
        <div className="toolbar" style={{ marginBottom: 0 }}>
          <button className="btn btn-primary" onClick={() => setEditingMachine('new')}>
            <Plus size={14} /> 添加矿机并配置 BMC
          </button>
          <button className="btn btn-danger" disabled={selected.size === 0} onClick={() => setPowerModalOpen(true)}>
            <Zap size={14} /> 批量电源操作 ({selected.size})
          </button>
        </div>
      </div>

      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      {unconfigured.length > 0 && (
        <div className="bmc-connect-card">
          <div>
            <strong>为已有矿机快速绑定 BMC</strong>
            <div className="muted" style={{ fontSize: 12 }}>选择矿机并填写 Redfish / IPMI 地址与凭据</div>
          </div>
          <div className="toolbar" style={{ marginBottom: 0 }}>
            <select className="input" style={{ minWidth: 220 }} value={bindTargetId} onChange={(e) => setBindTargetId(e.target.value)}>
              <option value="">选择未配置矿机...</option>
              {unconfigured.map((m) => (
                <option key={m.id} value={m.id}>{m.name} · {m.host}</option>
              ))}
            </select>
            <button
              className="btn btn-primary"
              disabled={!bindTargetId}
              onClick={() => {
                const hit = unconfigured.find((m) => m.id === bindTargetId);
                if (hit) setEditingMachine(hit);
              }}
            >
              配置所选矿机
            </button>
          </div>
        </div>
      )}

      <div className="card">
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>
                  <input
                    type="checkbox"
                    checked={configured.length > 0 && configured.every((m) => selected.has(m.id))}
                    onChange={(e) => setSelected(e.target.checked ? new Set(configured.map((m) => m.id)) : new Set())}
                  />
                </th>
                <th>矿机</th>
                <th>BMC 地址</th>
                <th>协议</th>
                <th>电源</th>
                <th>整机功耗</th>
                <th>传感器</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={8} className="muted">加载中...</td></tr>}
              {!isLoading && configured.length === 0 && (
                <tr><td colSpan={8} className="muted">尚未配置 BMC 设备</td></tr>
              )}
              {configured.map((m) => {
                const row = deriveMachineRow(m as unknown as MachineInput, now);
                const cfg = (m.bmc_config ?? {}) as Record<string, unknown>;
                const addr = String(cfg.host ?? cfg.url ?? '—');
                return (
                  <tr key={m.id}>
                    <td>
                      <input
                        type="checkbox"
                        checked={selected.has(m.id)}
                        onChange={(e) => {
                          const next = new Set(selected);
                          if (e.target.checked) next.add(m.id);
                          else next.delete(m.id);
                          setSelected(next);
                        }}
                      />
                    </td>
                    <td>
                      <button className="stage-link-btn" style={{ fontWeight: 600 }} onClick={() => onSelectMachine(m.id)}>
                        {m.name}
                      </button>
                    </td>
                    <td className="mono">{addr}</td>
                    <td><span className="chip-badge">{String(cfg.provider ?? 'bmc')}</span></td>
                    <td>
                      <span className={`badge ${row.bmcOnline ? 'badge-online' : 'badge-warn'}`}>
                        {row.powerState || (row.bmcOnline ? '在线' : '待采集')}
                      </span>
                    </td>
                    <td className="mono">{row.powerW != null ? `${row.powerW.toFixed(0)} W` : '—'}</td>
                    <td className="mono">{row.sensorCount} 项</td>
                    <td>
                      <button className="btn" onClick={() => setEditingMachine(m)}>编辑 BMC</button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>

      {editingMachine && (
        <MachineFormModal
          machine={editingMachine === 'new' ? null : editingMachine}
          onClose={() => {
            setEditingMachine(null);
            setBindTargetId('');
          }}
        />
      )}

      {powerModalOpen && (
        <div className="modal-overlay" onClick={() => setPowerModalOpen(false)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>批量 BMC 电源操作（{selected.size} 台）</h2>
              <button className="btn" onClick={() => setPowerModalOpen(false)}>关闭</button>
            </div>
            <div className="form-field">
              <label className="form-label">动作</label>
              <select className="input" value={powerAction} onChange={(e) => setPowerAction(e.target.value as typeof powerAction)}>
                <option value="on">开机 (ON)</option>
                <option value="soft">优雅关机 (SOFT)</option>
                <option value="reset">强制重启 (RESET)</option>
                <option value="cycle">电源循环 (CYCLE)</option>
                <option value="off">强制断电 (OFF)</option>
              </select>
            </div>
            <label className="checkbox-row">
              <input type="checkbox" checked={allowController} onChange={(e) => setAllowController(e.target.checked)} />
              允许对主控节点执行危险电源操作 (allow_controller)
            </label>
            <div className="modal-footer">
              <button className="btn" onClick={() => setPowerModalOpen(false)}>取消</button>
              <button className="btn btn-danger" disabled={powerMutation.isPending} onClick={() => powerMutation.mutate()}>
                确认下发
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
