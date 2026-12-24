import { FormEvent, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';

export function SettingsPage() {
  const qc = useQueryClient();
  const [name, setName] = useState('');
  const [newToken, setNewToken] = useState('');

  const { data: tokens } = useQuery({
    queryKey: ['tokens'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/tokens');
      if (res.error) throw new Error('failed to load tokens');
      return res.data;
    },
  });

  const { data: devices } = useQuery({
    queryKey: ['devices'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/auth/devices');
      if (res.error) throw new Error('failed to load devices');
      return res.data;
    },
  });

  const createToken = useMutation({
    mutationFn: async (tokenName: string) => {
      const res = await api.POST('/api/v1/tokens', { body: { name: tokenName } });
      if (res.error || !res.data) throw new Error('create failed');
      return res.data;
    },
    onSuccess: (data) => {
      setNewToken(data.token_value);
      setName('');
      void qc.invalidateQueries({ queryKey: ['tokens'] });
    },
  });

  const revokeDevice = useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/api/v1/auth/devices/{id}', { params: { path: { id } } });
      if (res.error) throw new Error('revoke failed');
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['devices'] });
    },
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || createToken.isPending) return;
    createToken.mutate(name.trim());
  };

  return (
    <div>
      <div className="page-header">
        <h1>设置与设备会话</h1>
      </div>

      <div className="card" style={{ marginBottom: 16 }}>
        <div className="kpi-label" style={{ marginBottom: 10 }}>API Token（MCP / 脚本）</div>
        <form className="toolbar" onSubmit={handleSubmit}>
          <input
            className="input"
            style={{ maxWidth: 260 }}
            placeholder="令牌名称（例如 claude-mcp）"
            value={name}
            onChange={(e) => setName(e.target.value)}
            required
          />
          <button className="btn btn-primary" type="submit" disabled={createToken.isPending}>
            {createToken.isPending ? '创建中...' : '创建令牌'}
          </button>
        </form>
        {newToken && (
          <div className="card" style={{ marginBottom: 12, borderColor: 'var(--accent)' }}>
            <div className="kpi-label">请立即复制（仅显示一次）：</div>
            <code className="mono">{newToken}</code>
          </div>
        )}
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr><th>名称</th><th>创建时间</th></tr>
            </thead>
            <tbody>
              {(tokens?.tokens ?? []).map((t) => (
                <tr key={t.id}>
                  <td>{t.name}</td>
                  <td className="mono muted">{t.created_at}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <div className="card">
        <div className="kpi-label" style={{ marginBottom: 10 }}>已登录移动设备（支持单设备踢下线）</div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr><th>设备名</th><th>平台</th><th>最后活跃</th><th /></tr>
            </thead>
            <tbody>
              {(devices?.devices ?? []).length === 0 && (
                <tr><td colSpan={4} className="muted">暂无在线移动设备</td></tr>
              )}
              {(devices?.devices ?? []).map((d) => (
                <tr key={d.id}>
                  <td>{d.device_name}</td>
                  <td className="mono">{d.platform}</td>
                  <td className="mono muted">{d.last_seen_at}</td>
                  <td>
                    <button
                      className="btn btn-danger"
                      disabled={revokeDevice.isPending}
                      onClick={() => revokeDevice.mutate(d.id)}
                    >
                      踢下线
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
