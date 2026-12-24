import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, Rocket, Trash2, Zap } from 'lucide-react';
import { api } from '../../api/client';
import type { components } from '../../api/schema.d.ts';
import { OCEditorModal, summarizeOCProfile, type OCProfile } from './OCEditorModal';

type OCTemplateView = components['schemas']['OCTemplateView'];

interface OverclockingPageProps {
  farmId?: string;
}

export function OverclockingPage({ farmId }: OverclockingPageProps) {
  const qc = useQueryClient();
  const [editing, setEditing] = useState<OCTemplateView | 'new' | null>(null);
  const [tplName, setTplName] = useState('');
  const [tplDesc, setTplDesc] = useState('');
  const [profileOpen, setProfileOpen] = useState(false);
  const [applyingTpl, setApplyingTpl] = useState<OCTemplateView | null>(null);
  const [selectedMachines, setSelectedMachines] = useState<Set<string>>(new Set());
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const { data, isLoading } = useQuery({
    queryKey: ['oc-templates', farmId ?? ''],
    queryFn: async () => {
      const res = await api.GET('/api/v1/oc-templates', {
        params: { query: farmId ? { farm_id: farmId } : {} },
      });
      if (res.error) throw new Error('failed to load oc templates');
      return res.data;
    },
  });

  const { data: telemetryData } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('failed to load machines');
      return res.data;
    },
    enabled: Boolean(applyingTpl),
  });

  const templates = data?.templates ?? [];
  const machines = (telemetryData?.machines ?? []).filter((m) => !farmId || m.farm_id === farmId);

  const saveMutation = useMutation({
    mutationFn: async ({ profile, nameOverride }: { profile: OCProfile; nameOverride?: string }) => {
      const cleanName = (nameOverride ?? tplName).trim();
      if (!cleanName) throw new Error('请填写模板名称');
      if (editing && editing !== 'new') {
        const res = await api.PUT('/api/v1/oc-templates/{id}', {
          params: { path: { id: editing.id } },
          body: {
            version: editing.version,
            name: cleanName,
            description: tplDesc.trim(),
            config: profile,
          },
        });
        if (res.error || !res.data) throw new Error(res.response.status === 409 ? '版本冲突，请刷新重试' : '更新超频模板失败');
        return res.data;
      }
      const res = await api.POST('/api/v1/oc-templates', {
        body: {
          ...(farmId ? { farm_id: farmId } : {}),
          name: cleanName,
          description: tplDesc.trim(),
          config: profile,
        },
      });
      if (res.error || !res.data) throw new Error('创建超频模板失败');
      return res.data;
    },
    onSuccess: (saved) => {
      setProfileOpen(false);
      setEditing(null);
      setTplName('');
      setTplDesc('');
      void qc.invalidateQueries({ queryKey: ['oc-templates'] });
      setFeedback({ kind: 'ok', text: `超频模板「${saved.name}」已保存` });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/api/v1/oc-templates/{id}', { params: { path: { id } } });
      if (res.error) throw new Error('删除超频模板失败');
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['oc-templates'] });
      setFeedback({ kind: 'ok', text: '超频模板已删除' });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const applyMutation = useMutation({
    mutationFn: async () => {
      if (!applyingTpl) throw new Error('未选择模板');
      const ids = Array.from(selectedMachines);
      if (ids.length === 0) throw new Error('请选择目标矿机');
      let ok = 0;
      const chunkSize = 6;
      for (let i = 0; i < ids.length; i += chunkSize) {
        const chunk = ids.slice(i, i + chunkSize);
        const results = await Promise.allSettled(
          chunk.map((id) =>
            api.PUT('/api/v1/machines/{id}/oc', {
              params: { path: { id } },
              body: {
                oc_template_id: applyingTpl.id,
                profile: (applyingTpl.config ?? { enabled: true }) as OCProfile,
                apply_now: true,
              },
            }),
          ),
        );
        for (const r of results) {
          if (r.status === 'fulfilled' && !r.value.error) ok++;
        }
      }
      return { ok, total: ids.length };
    },
    onSuccess: ({ ok, total }) => {
      setApplyingTpl(null);
      setSelectedMachines(new Set());
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
      setFeedback({
        kind: ok === total ? 'ok' : 'error',
        text: `已向 ${ok}/${total} 台矿机应用超频模板并下发任务`,
      });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const openNew = () => {
    setEditing('new');
    setTplName('');
    setTplDesc('');
    setProfileOpen(true);
  };

  const openEdit = (tpl: OCTemplateView) => {
    setEditing(tpl);
    setTplName(tpl.name);
    setTplDesc(tpl.description);
    setProfileOpen(true);
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>超频模板 (Overclocking)</h1>
          <span className="muted" style={{ fontSize: 12 }}>
            复用 NVIDIA / AMD / Ubuntu CPU 超频配置并一键批量下发
          </span>
        </div>
        <button className="btn btn-primary btn-sm" onClick={openNew}>
          <Plus size={13} /> 新建超频模板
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
                <th>模板名称</th>
                <th>参数摘要</th>
                <th>说明</th>
                <th>版本</th>
                <th style={{ textAlign: 'right' }}>操作</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={5} className="muted">加载中...</td></tr>}
              {!isLoading && templates.length === 0 && (
                <tr><td colSpan={5} className="muted">暂无超频模板，点击右上角创建</td></tr>
              )}
              {templates.map((tpl) => (
                <tr key={tpl.id}>
                  <td>
                    <strong style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                      <Zap size={13} style={{ color: 'var(--warn)' }} />
                      {tpl.name}
                    </strong>
                  </td>
                  <td className="mono muted">{summarizeOCProfile(tpl.config)}</td>
                  <td className="muted">{tpl.description || '—'}</td>
                  <td className="mono">v{tpl.version}</td>
                  <td style={{ textAlign: 'right' }}>
                    <div className="row-actions">
                      <button
                        className="btn btn-sm btn-primary"
                        onClick={() => {
                          setApplyingTpl(tpl);
                          setSelectedMachines(new Set());
                        }}
                      >
                        <Rocket size={12} /> 应用到矿机
                      </button>
                      <button className="btn btn-sm" onClick={() => openEdit(tpl)}>
                        <Pencil size={12} /> 编辑
                      </button>
                      <button
                        className="btn btn-sm btn-danger"
                        disabled={deleteMutation.isPending}
                        onClick={() => {
                          if (window.confirm(`确认删除超频模板「${tpl.name}」？`)) deleteMutation.mutate(tpl.id);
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

      {profileOpen && (
        <div>
          <OCEditorModal
            title={editing && editing !== 'new' ? `编辑超频模板 · ${editing.name}` : '新建超频模板'}
            subtitle="先确认模板名称，再配置 NVIDIA / AMD / CPU 参数"
            initial={editing && editing !== 'new' ? (editing.config as OCProfile) : { enabled: true }}
            saving={saveMutation.isPending}
            onClose={() => { setProfileOpen(false); setEditing(null); }}
            onSave={(profile) => {
              if (!tplName.trim()) {
                const asked = window.prompt('请输入超频模板名称：', editing && editing !== 'new' ? editing.name : '高效节能模板');
                if (!asked || !asked.trim()) return;
                const name = asked.trim();
                setTplName(name);
                saveMutation.mutateAsync({ profile, nameOverride: name }).catch(() => undefined);
                return;
              }
              saveMutation.mutate({ profile });
            }}
          />
          <div style={{ position: 'fixed', top: 14, left: '50%', transform: 'translateX(-50%)', zIndex: 80, display: 'flex', gap: 8, background: 'var(--bg-elevated)', padding: '8px 12px', borderRadius: 6, border: '1px solid var(--border)' }}>
            <input
              className="input"
              style={{ width: 200 }}
              placeholder="模板名称（必填）"
              value={tplName}
              onChange={(e) => setTplName(e.target.value)}
            />
            <input
              className="input"
              style={{ width: 220 }}
              placeholder="说明（可选）"
              value={tplDesc}
              onChange={(e) => setTplDesc(e.target.value)}
            />
          </div>
        </div>
      )}

      {applyingTpl && (
        <div className="modal-overlay" onClick={() => setApplyingTpl(null)}>
          <div className="modal-dialog" onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>批量应用超频模板 · {applyingTpl.name}</h2>
              <button className="btn btn-sm" onClick={() => setApplyingTpl(null)}>关闭</button>
            </div>
            <div className="muted mono" style={{ fontSize: 12 }}>{summarizeOCProfile(applyingTpl.config)}</div>
            <div style={{ maxHeight: 280, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 6 }}>
              {machines.length === 0 && <div className="muted">当前矿场暂无矿机</div>}
              {machines.map((m) => (
                <label key={m.id} className="checkbox-row" style={{ padding: '6px 8px', background: 'var(--bg-input)', borderRadius: 4 }}>
                  <input
                    type="checkbox"
                    checked={selectedMachines.has(m.id)}
                    onChange={(e) => {
                      const next = new Set(selectedMachines);
                      if (e.target.checked) next.add(m.id);
                      else next.delete(m.id);
                      setSelectedMachines(next);
                    }}
                  />
                  <strong>{m.name}</strong>
                  <span className="muted mono" style={{ fontSize: 11 }}>{m.host}</span>
                  <span className={`badge ${m.status?.online ? 'badge-online' : 'badge-offline'}`} style={{ marginLeft: 'auto' }}>
                    {m.status?.online ? '在线' : '离线'}
                  </span>
                </label>
              ))}
            </div>
            <div className="modal-footer">
              <button className="btn" onClick={() => setApplyingTpl(null)}>取消</button>
              <button
                className="btn btn-primary"
                disabled={selectedMachines.size === 0 || applyMutation.isPending}
                onClick={() => applyMutation.mutate()}
              >
                {applyMutation.isPending ? '下发中...' : `应用到 ${selectedMachines.size} 台矿机`}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
