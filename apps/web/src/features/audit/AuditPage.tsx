import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';

const PAGE_SIZE = 30;

export function AuditPage() {
  const [page, setPage] = useState(0);

  const { data, isLoading, refetch } = useQuery({
    queryKey: ['audit', page],
    queryFn: async () => {
      const res = await api.GET('/api/v1/audit', {
        params: { query: { limit: PAGE_SIZE, offset: page * PAGE_SIZE } },
      });
      if (res.error) throw new Error('failed to load audit');
      return res.data;
    },
  });

  const events = data?.events ?? [];

  return (
    <div>
      <div className="page-header">
        <h1>审计日志</h1>
        <button className="btn" onClick={() => void refetch()}>刷新</button>
      </div>

      <div className="card">
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>操作者</th>
                <th>动作</th>
                <th>目标</th>
                <th>详情</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={5} className="muted">加载中...</td></tr>}
              {!isLoading && events.length === 0 && <tr><td colSpan={5} className="muted">暂无审计记录</td></tr>}
              {events.map((ev) => (
                <tr key={ev.id}>
                  <td className="mono muted">{ev.created_at}</td>
                  <td>{ev.actor}</td>
                  <td className="mono" style={{ fontWeight: 600 }}>{ev.action}</td>
                  <td className="mono">{ev.target}</td>
                  <td className="mono muted" style={{ whiteSpace: 'normal', maxWidth: 420 }}>
                    {ev.detail ? JSON.stringify(ev.detail) : '—'}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="toolbar" style={{ marginTop: 12, marginBottom: 0, justifyContent: 'flex-end' }}>
          <button className="btn" disabled={page === 0} onClick={() => setPage((p) => Math.max(0, p - 1))}>上一页</button>
          <span className="muted mono">第 {page + 1} 页</span>
          <button className="btn" disabled={events.length < PAGE_SIZE} onClick={() => setPage((p) => p + 1)}>下一页</button>
        </div>
      </div>
    </div>
  );
}
