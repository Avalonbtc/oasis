import { FormEvent, useState } from 'react';
import { api, setCSRFToken } from '../../api/client';

interface LoginPageProps {
  onSuccess: (username: string) => void;
}

export function LoginPage({ onSuccess }: LoginPageProps) {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    setLoading(true);
    try {
      const { data, error: apiErr } = await api.POST('/api/v1/auth/login', {
        body: { username, password },
      });
      if (apiErr || !data) {
        setError('用户名或密码错误');
        return;
      }
      setCSRFToken(data.csrf_token);
      onSuccess(data.user.username);
    } catch {
      setError('无法连接主控服务器');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="login-shell">
      <form className="card login-card" onSubmit={handleSubmit}>
        <img src="/oasis-logo-horizontal-dark.svg" alt="Oasis" height={34} style={{ alignSelf: 'flex-start' }} />
        <p className="muted" style={{ margin: 0 }}>自托管矿场与算力集群控制平台</p>
        <div>
          <label className="kpi-label" htmlFor="username">管理员账号</label>
          <input
            id="username"
            className="input"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="username"
            required
          />
        </div>
        <div>
          <label className="kpi-label" htmlFor="password">密码</label>
          <input
            id="password"
            className="input"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="current-password"
            required
          />
        </div>
        {error && <div className="badge badge-offline">{error}</div>}
        <button className="btn btn-primary" type="submit" disabled={loading}>
          {loading ? '正在登录...' : '登录控制台'}
        </button>
      </form>
    </div>
  );
}
