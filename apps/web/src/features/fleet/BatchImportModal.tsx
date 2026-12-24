import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';
import { parseBatchMachinesCSV, type BatchMachineRow } from './model';

interface BatchImportModalProps {
  onClose: () => void;
}

const SAMPLE_CSV = `name,host,port,username,group_name,tags,ssh_password
rig-01,10.0.0.11,22,root,A区,epyc;cpu,
rig-02,10.0.0.12,22,root,A区,epyc;gpu,`;

export function BatchImportModal({ onClose }: BatchImportModalProps) {
  const qc = useQueryClient();
  const [text, setText] = useState(SAMPLE_CSV);
  const [rows, setRows] = useState<BatchMachineRow[]>([]);
  const [parseErrors, setParseErrors] = useState<string[]>([]);
  const [resultMsg, setResultMsg] = useState('');
  const [errMsg, setErrMsg] = useState('');

  const handleParse = () => {
    setResultMsg('');
    setErrMsg('');
    const parsed = parseBatchMachinesCSV(text);
    setRows(parsed.rows);
    setParseErrors(parsed.errors);
  };

  const probeMutation = useMutation({
    mutationFn: async () => {
      const targets = rows.slice(0, 256).map((r) => ({ host: r.host, port: r.port }));
      const res = await api.POST('/api/v1/ssh/host-keys', { body: { targets } });
      if (res.error) throw new Error('批量探测 SSH 指纹失败');
      return res.data?.results ?? [];
    },
    onSuccess: (results) => {
      const byKey = new Map(results.map((r) => [`${r.host}:${r.port}`, r]));
      setRows((prev) =>
        prev.map((row) => {
          const hit = byKey.get(`${row.host}:${row.port}`);
          if (!hit) return row;
          return {
            ...row,
            host_key: hit.host_key || row.host_key,
            fingerprint: hit.fingerprint,
            probeError: hit.error,
          };
        }),
      );
      setResultMsg(`已完成 ${results.length} 台 SSH 指纹探测`);
    },
    onError: (e: Error) => setErrMsg(e.message),
  });

  const importMutation = useMutation({
    mutationFn: async () => {
      setErrMsg('');
      const res = await api.POST('/api/v1/machines/batch', {
        body: {
          machines: rows.map((r) => ({
            name: r.name,
            host: r.host,
            port: r.port,
            username: r.username,
            group_name: r.group_name,
            tags: r.tags,
            host_key: r.host_key ?? '',
            is_controller: false,
            ...(r.ssh_password ? { ssh_password: r.ssh_password } : {}),
          })),
        },
      });
      if (res.error) throw new Error('批量导入失败，请检查重名或地址冲突');
      return res.data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['telemetry'] });
      void qc.invalidateQueries({ queryKey: ['machines'] });
      onClose();
    },
    onError: (e: Error) => setErrMsg(e.message),
  });

  return (
    <div className="modal-overlay" onClick={onClose}>
      <div className="modal-dialog wide" onClick={(e) => e.stopPropagation()}>
        <div className="modal-header">
          <h2>批量导入矿机（最多 512 台）</h2>
          <button type="button" className="btn" onClick={onClose}>关闭</button>
        </div>

        <div className="form-field">
          <label className="form-label">CSV 格式：`name,host,port,username,group_name,tags(分号分隔),ssh_password`</label>
          <textarea className="textarea" style={{ minHeight: 140 }} value={text} onChange={(e) => setText(e.target.value)} />
        </div>

        <div className="toolbar" style={{ marginBottom: 0 }}>
          <button type="button" className="btn" onClick={handleParse}>解析预览</button>
          <button
            type="button"
            className="btn"
            disabled={rows.length === 0 || probeMutation.isPending}
            onClick={() => probeMutation.mutate()}
          >
            {probeMutation.isPending ? '探测中...' : `批量探测 SSH 指纹 (${Math.min(rows.length, 256)})`}
          </button>
        </div>

        {errMsg && <div className="alert-banner error">{errMsg}</div>}
        {resultMsg && <div className="alert-banner ok">{resultMsg}</div>}
        {parseErrors.length > 0 && (
          <div className="alert-banner warn">
            {parseErrors.map((e, i) => <div key={i}>{e}</div>)}
          </div>
        )}

        {rows.length > 0 && (
          <div className="table-wrap" style={{ maxHeight: 260, overflowY: 'auto' }}>
            <table className="data-table">
              <thead>
                <tr>
                  <th>名称</th>
                  <th>地址</th>
                  <th>端口</th>
                  <th>用户</th>
                  <th>分组</th>
                  <th>标签</th>
                  <th>SSH 指纹</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r, i) => (
                  <tr key={`${r.name}-${r.host}-${i}`}>
                    <td style={{ fontWeight: 600 }}>{r.name}</td>
                    <td className="mono">{r.host}</td>
                    <td className="mono">{r.port}</td>
                    <td className="mono">{r.username}</td>
                    <td>{r.group_name || '—'}</td>
                    <td className="muted">{r.tags.join(', ') || '—'}</td>
                    <td className="mono" style={{ fontSize: 12 }}>
                      {r.probeError ? (
                        <span style={{ color: 'var(--danger)' }}>{r.probeError}</span>
                      ) : r.fingerprint ? (
                        <span style={{ color: 'var(--accent)' }}>{r.fingerprint}</span>
                      ) : (
                        <span className="muted">待探测</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        <div className="modal-footer">
          <button type="button" className="btn" onClick={onClose}>取消</button>
          <button
            type="button"
            className="btn btn-primary"
            disabled={rows.length === 0 || importMutation.isPending}
            onClick={() => importMutation.mutate()}
          >
            {importMutation.isPending ? '导入中...' : `确认导入 ${rows.length} 台`}
          </button>
        </div>
      </div>
    </div>
  );
}
