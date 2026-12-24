import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';

const PAGE_SIZE = 20;

export function JobsPage() {
  const qc = useQueryClient();
  const [page, setPage] = useState(0);
  const [selectedJobId, setSelectedJobId] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const { data: listData, isLoading } = useQuery({
    queryKey: ['jobs', page],
    queryFn: async () => {
      const res = await api.GET('/api/v1/jobs', {
        params: { query: { limit: PAGE_SIZE, offset: page * PAGE_SIZE } },
      });
      if (res.error) throw new Error('failed to load jobs');
      return res.data;
    },
  });

  const { data: detailData } = useQuery({
    queryKey: ['jobs', 'detail', selectedJobId],
    queryFn: async () => {
      if (!selectedJobId) return null;
      const res = await api.GET('/api/v1/jobs/{id}', {
        params: { path: { id: selectedJobId } },
      });
      if (res.error) throw new Error('failed to load job detail');
      return res.data;
    },
    enabled: Boolean(selectedJobId),
  });

  const cancelMutation = useMutation({
    mutationFn: async (jobId: string) => {
      const res = await api.POST('/api/v1/jobs/{id}/cancel', {
        params: { path: { id: jobId } },
      });
      if (res.error) throw new Error('取消任务失败');
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '已发送取消请求 (202)' });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const resolveMutation = useMutation({
    mutationFn: async (input: { targetId: string; status: 'succeeded' | 'failed' | 'cancelled' }) => {
      const res = await api.POST('/api/v1/job-targets/{id}/resolve', {
        params: { path: { id: input.targetId } },
        body: { status: input.status, note: 'manual resolution from web console' },
      });
      if (res.error) throw new Error('人工裁决失败');
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '已完成目标状态裁决 (204)' });
      void qc.invalidateQueries({ queryKey: ['jobs'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const jobs = listData?.jobs ?? [];

  const statusBadge = (st: string) => {
    if (st === 'succeeded') return 'badge-online';
    if (st === 'failed' || st === 'cancelled') return 'badge-offline';
    return 'badge-warn';
  };

  return (
    <div>
      <div className="page-header">
        <h1>任务编排</h1>
        <button className="btn" onClick={() => void qc.invalidateQueries({ queryKey: ['jobs'] })}>刷新</button>
      </div>

      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      <div className="card" style={{ marginBottom: 16 }}>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>任务 ID</th>
                <th>类型</th>
                <th>状态</th>
                <th>金丝雀</th>
                <th>发起人</th>
                <th>创建时间</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              {isLoading && <tr><td colSpan={7} className="muted">加载中...</td></tr>}
              {!isLoading && jobs.length === 0 && <tr><td colSpan={7} className="muted">暂无任务记录</td></tr>}
              {jobs.map((job) => (
                <tr key={job.id} style={{ cursor: 'pointer' }} onClick={() => setSelectedJobId(job.id)}>
                  <td className="mono">{job.id.slice(0, 8)}</td>
                  <td className="mono" style={{ fontWeight: 600 }}>{job.kind}</td>
                  <td><span className={`badge ${statusBadge(job.status)}`}>{job.status}</span></td>
                  <td>{job.canary ? '是' : '否'}</td>
                  <td>{job.actor_name || '—'}</td>
                  <td className="mono muted">{job.created_at}</td>
                  <td onClick={(e) => e.stopPropagation()}>
                    <div className="toolbar" style={{ marginBottom: 0 }}>
                      <button className="btn" onClick={() => setSelectedJobId(job.id)}>详情</button>
                      {(job.status === 'queued' || job.status === 'running') && (
                        <button
                          className="btn btn-danger"
                          disabled={cancelMutation.isPending || job.cancel_requested}
                          onClick={() => cancelMutation.mutate(job.id)}
                        >
                          {job.cancel_requested ? '取消中' : '取消'}
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="toolbar" style={{ marginTop: 12, marginBottom: 0, justifyContent: 'flex-end' }}>
          <button className="btn" disabled={page === 0} onClick={() => setPage((p) => Math.max(0, p - 1))}>上一页</button>
          <span className="muted mono">第 {page + 1} 页</span>
          <button className="btn" disabled={jobs.length < PAGE_SIZE} onClick={() => setPage((p) => p + 1)}>下一页</button>
        </div>
      </div>

      {detailData && (
        <div className="card">
          <div className="modal-header" style={{ marginBottom: 12 }}>
            <h2>任务目标明细 · {detailData.kind} ({detailData.id.slice(0, 8)})</h2>
            <button className="btn" onClick={() => setSelectedJobId(null)}>收起</button>
          </div>
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>序号</th>
                  <th>矿机</th>
                  <th>状态</th>
                  <th>错误 / 输出</th>
                  <th>人工裁决</th>
                </tr>
              </thead>
              <tbody>
                {(detailData.targets ?? []).map((t) => (
                  <tr key={t.id}>
                    <td className="mono">{t.ordinal}</td>
                    <td style={{ fontWeight: 600 }}>{t.machine_name}</td>
                    <td><span className={`badge ${statusBadge(t.status)}`}>{t.status}</span></td>
                    <td className="mono muted" style={{ whiteSpace: 'normal', maxWidth: 420 }}>
                      {t.error || t.output || '—'}
                    </td>
                    <td>
                      {t.status === 'unknown' || t.status === 'reconciling' ? (
                        <div className="toolbar" style={{ marginBottom: 0 }}>
                          <button className="btn btn-primary" disabled={resolveMutation.isPending} onClick={() => resolveMutation.mutate({ targetId: t.id, status: 'succeeded' })}>判定成功</button>
                          <button className="btn btn-danger" disabled={resolveMutation.isPending} onClick={() => resolveMutation.mutate({ targetId: t.id, status: 'failed' })}>判定失败</button>
                        </div>
                      ) : (
                        <span className="muted">—</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
