import { FormEvent, useEffect, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Check, Copy, Eye, EyeOff, Plus, RefreshCw, Terminal, Trash2 } from 'lucide-react';
import { api } from '../../api/client';
import type { components } from '../../api/schema.d.ts';

export type FarmView = components['schemas']['FarmView'];

const DEFAULT_FARM_ID = '00000000-0000-0000-0000-000000000001';

interface FarmModalProps {
  farms: FarmView[];
  activeFarmId: string;
  initialTab?: 'install' | 'manage';
  onSelectFarm: (id: string) => void;
  onClose: () => void;
}

export function FarmModal({
  farms,
  activeFarmId,
  initialTab = 'install',
  onSelectFarm,
  onClose,
}: FarmModalProps) {
  const qc = useQueryClient();
  const [tab, setTab] = useState<'install' | 'manage'>(initialTab);
  const [targetFarmId, setTargetFarmId] = useState(
    activeFarmId || farms[0]?.id || DEFAULT_FARM_ID,
  );
  const [serverUrl, setServerUrl] = useState(() => window.location.origin);
  const [showHash, setShowHash] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  // Create/Edit form state
  const [editing, setEditing] = useState<FarmView | null>(null);
  const [name, setName] = useState('');
  const [timezone, setTimezone] = useState('Asia/Shanghai');
  const [price, setPrice] = useState('0.56');
  const [currency, setCurrency] = useState('CNY');

  useEffect(() => {
    if (!farms.some((f) => f.id === targetFarmId) && farms.length > 0) {
      setTargetFarmId(farms[0].id);
    }
  }, [farms, targetFarmId]);

  const activeFarm = farms.find((f) => f.id === targetFarmId) ?? farms[0];
  const installCmd = activeFarm
    ? `curl -fsSL ${serverUrl.replace(/\/+$/, '')}/install.sh | sudo FARM_HASH=${activeFarm.farm_hash} OASIS_SERVER=${serverUrl.replace(/\/+$/, '')} bash`
    : '';

  const copyText = async (key: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedKey(key);
      window.setTimeout(() => setCopiedKey(null), 1800);
    } catch {
      setFeedback({ kind: 'error', text: '复制失败，请手动选中复制' });
    }
  };

  const rotateMutation = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.POST('/api/v1/farms/{id}/rotate-hash', {
        params: { path: { id } },
      });
      if (res.error || !res.data) throw new Error('重置 FARM_HASH 失败');
      return res.data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['farms'] });
      setFeedback({ kind: 'ok', text: '已生成新的 FARM_HASH，旧安装命令立即失效' });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const saveFarm = useMutation({
    mutationFn: async () => {
      const parsedPrice = Number(price);
      if (!Number.isFinite(parsedPrice) || parsedPrice < 0) {
        throw new Error('电价必须为非负数字');
      }
      if (editing) {
        const res = await api.PUT('/api/v1/farms/{id}', {
          params: { path: { id: editing.id } },
          body: {
            name: name.trim(),
            timezone: timezone.trim() || 'Asia/Shanghai',
            electricity_price_kwh: parsedPrice,
            currency: currency.trim().toUpperCase() || 'CNY',
          },
        });
        if (res.error || !res.data) throw new Error('更新矿场失败');
        return res.data;
      }
      const res = await api.POST('/api/v1/farms', {
        body: {
          name: name.trim(),
          timezone: timezone.trim() || 'Asia/Shanghai',
          electricity_price_kwh: parsedPrice,
          currency: currency.trim().toUpperCase() || 'CNY',
        },
      });
      if (res.error || !res.data) throw new Error('创建矿场失败');
      return res.data;
    },
    onSuccess: (saved) => {
      setEditing(null);
      setName('');
      setPrice('0.56');
      setCurrency('CNY');
      setTimezone('Asia/Shanghai');
      void qc.invalidateQueries({ queryKey: ['farms'] });
      setTargetFarmId(saved.id);
      setFeedback({ kind: 'ok', text: `矿场「${saved.name}」已保存` });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const deleteFarm = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/api/v1/farms/{id}', { params: { path: { id } } });
      if (res.error) throw new Error('删除矿场失败（默认矿场不可删除）');
      return id;
    },
    onSuccess: (id) => {
      if (activeFarmId === id) onSelectFarm('');
      void qc.invalidateQueries({ queryKey: ['farms'] });
      setFeedback({ kind: 'ok', text: '矿场已删除' });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const startEdit = (f: FarmView) => {
    setEditing(f);
    setName(f.name);
    setTimezone(f.timezone);
    setPrice(String(f.electricity_price_kwh));
    setCurrency(f.currency);
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <div className="modal-dialog wide" onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <h2>矿场与 Ubuntu 零接触接入</h2>
          <button type="button" className="btn btn-sm" onClick={onClose}>关闭</button>
        </div>

        <div className="tab-bar" style={{ marginBottom: 4 }}>
          <button
            type="button"
            className={`tab-btn ${tab === 'install' ? 'active' : ''}`}
            onClick={() => setTab('install')}
          >
            <Terminal size={13} /> Ubuntu 一键接入
          </button>
          <button
            type="button"
            className={`tab-btn ${tab === 'manage' ? 'active' : ''}`}
            onClick={() => setTab('manage')}
          >
            <Plus size={13} /> 矿场与电价设置 ({farms.length})
          </button>
        </div>

        {feedback && (
          <div className={`alert-banner ${feedback.kind}`} style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span>{feedback.text}</span>
            <button type="button" className="btn btn-sm btn-ghost" onClick={() => setFeedback(null)}>关闭</button>
          </div>
        )}

        {tab === 'install' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="alert-banner">
              在任意 <strong>Ubuntu 20.04 / 22.04 / 24.04</strong> 主机上执行下方一行命令，即可将 <code>oasis-agent</code> 作为 <code>systemd</code> 服务零接触注册接入——无需制作镜像，也无需配置 SSH 密码或指纹。
            </div>

            <div className="form-grid">
              <div className="form-field">
                <label className="form-label">目标矿场</label>
                <select
                  className="input"
                  value={activeFarm?.id ?? ''}
                  onChange={(e) => setTargetFarmId(e.target.value)}
                >
                  {farms.map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.name} ({f.currency} {f.electricity_price_kwh}/kWh)
                    </option>
                  ))}
                </select>
              </div>
              <div className="form-field">
                <label className="form-label">主控服务地址 (OASIS_SERVER)</label>
                <input
                  className="input mono"
                  value={serverUrl}
                  onChange={(e) => setServerUrl(e.target.value)}
                  placeholder="http://192.168.1.10:8080"
                />
              </div>
            </div>

            {activeFarm && (
              <>
                <div className="form-field">
                  <label className="form-label">矿场接入密钥 (FARM_HASH)</label>
                  <div style={{ display: 'flex', gap: 6, alignItems: 'center' }}>
                    <input
                      className="input mono"
                      readOnly
                      type={showHash ? 'text' : 'password'}
                      value={activeFarm.farm_hash}
                    />
                    <button
                      type="button"
                      className="btn btn-sm"
                      title={showHash ? '隐藏' : '显示'}
                      onClick={() => setShowHash((v) => !v)}
                    >
                      {showHash ? <EyeOff size={13} /> : <Eye size={13} />}
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => void copyText('hash', activeFarm.farm_hash)}
                    >
                      {copiedKey === 'hash' ? <Check size={13} /> : <Copy size={13} />} 复制
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm btn-danger"
                      disabled={rotateMutation.isPending}
                      onClick={() => {
                        if (window.confirm(`确认重置矿场「${activeFarm.name}」的 FARM_HASH？已接入机器不受影响，但旧安装命令将失效。`)) {
                          rotateMutation.mutate(activeFarm.id);
                        }
                      }}
                    >
                      <RefreshCw size={12} /> 重置密钥
                    </button>
                  </div>
                </div>

                <div className="form-field">
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                    <label className="form-label">Ubuntu 一键安装命令</label>
                    <button
                      type="button"
                      className="btn btn-sm btn-primary"
                      onClick={() => void copyText('cmd', installCmd)}
                    >
                      {copiedKey === 'cmd' ? <Check size={13} /> : <Copy size={13} />} 复制命令
                    </button>
                  </div>
                  <pre className="log-viewer" style={{ maxHeight: 110, userSelect: 'all' }}>{installCmd}</pre>
                </div>

                <div className="muted" style={{ fontSize: 11.5, lineHeight: 1.6 }}>
                  • 脚本会自动识别 <code>x86_64/amd64</code> 或 <code>aarch64/arm64</code> 架构并拉取 <code>/downloads/agent/oasis-agent-linux-*</code>（也可通过 <code>OASIS_AGENT_BIN=/path/to/oasis-agent</code> 指定本地二进制）。<br />
                  • 注册成功后自动写入 <code>/etc/oasis/agent.json</code>（权限 0600）并启动 <code>oasis-agent.service</code>，矿机将秒级出现在列表中。
                </div>
              </>
            )}
          </div>
        )}

        {tab === 'manage' && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div className="table-wrap">
              <table className="data-table dense-table">
                <thead>
                  <tr>
                    <th>矿场名称</th>
                    <th>时区</th>
                    <th>电价</th>
                    <th>币种</th>
                    <th style={{ textAlign: 'right' }}>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {farms.map((f) => (
                    <tr key={f.id}>
                      <td>
                        <strong>{f.name}</strong>
                        {f.id === DEFAULT_FARM_ID && (
                          <span className="chip-badge ctrl" style={{ marginLeft: 6 }}>默认</span>
                        )}
                      </td>
                      <td className="mono muted">{f.timezone}</td>
                      <td className="mono">{f.electricity_price_kwh.toFixed(3)} / kWh</td>
                      <td className="mono">{f.currency}</td>
                      <td style={{ textAlign: 'right' }}>
                        <div className="row-actions">
                          <button type="button" className="btn btn-sm" onClick={() => { setTargetFarmId(f.id); setTab('install'); }}>
                            接入命令
                          </button>
                          <button type="button" className="btn btn-sm" onClick={() => startEdit(f)}>
                            编辑
                          </button>
                          {f.id !== DEFAULT_FARM_ID && (
                            <button
                              type="button"
                              className="btn btn-sm btn-danger"
                              disabled={deleteFarm.isPending}
                              onClick={() => {
                                if (window.confirm(`确认删除矿场「${f.name}」？`)) deleteFarm.mutate(f.id);
                              }}
                            >
                              <Trash2 size={12} />
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <form
              className="card"
              style={{ background: 'var(--bg-input)', padding: 12 }}
              onSubmit={(e: FormEvent) => {
                e.preventDefault();
                if (!name.trim() || saveFarm.isPending) return;
                saveFarm.mutate();
              }}
            >
              <div className="kpi-label" style={{ marginBottom: 8 }}>
                <span>{editing ? `编辑矿场 · ${editing.name}` : '新建矿场'}</span>
                {editing && (
                  <button
                    type="button"
                    className="btn btn-sm btn-ghost"
                    onClick={() => {
                      setEditing(null);
                      setName('');
                      setPrice('0.56');
                      setCurrency('CNY');
                      setTimezone('Asia/Shanghai');
                    }}
                  >
                    取消编辑
                  </button>
                )}
              </div>
              <div className="form-grid">
                <div className="form-field">
                  <label className="form-label">矿场名称 *</label>
                  <input className="input" required value={name} onChange={(e) => setName(e.target.value)} placeholder="例如：GPU 机柜 B" />
                </div>
                <div className="form-field">
                  <label className="form-label">时区</label>
                  <input className="input mono" value={timezone} onChange={(e) => setTimezone(e.target.value)} placeholder="Asia/Shanghai" />
                </div>
                <div className="form-field">
                  <label className="form-label">电价 (每 kWh)</label>
                  <input className="input mono" type="number" step="0.001" min="0" value={price} onChange={(e) => setPrice(e.target.value)} />
                </div>
                <div className="form-field">
                  <label className="form-label">结算币种</label>
                  <input className="input mono" value={currency} onChange={(e) => setCurrency(e.target.value)} placeholder="CNY" />
                </div>
              </div>
              <div style={{ marginTop: 10, display: 'flex', justifyContent: 'flex-end' }}>
                <button type="submit" className="btn btn-sm btn-primary" disabled={saveFarm.isPending}>
                  {saveFarm.isPending ? '保存中...' : editing ? '保存修改' : '创建矿场'}
                </button>
              </div>
            </form>
          </div>
        )}
      </div>
    </div>
  );
}
