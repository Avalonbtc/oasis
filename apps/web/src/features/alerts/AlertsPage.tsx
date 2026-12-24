import { FormEvent, useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../api/client';

export function AlertsPage() {
  const qc = useQueryClient();
  const [feedback, setFeedback] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null);

  const [enabled, setEnabled] = useState(true);
  const [offlineSec, setOfflineSec] = useState(20);
  const [gpuTempLimit, setGpuTempLimit] = useState(85);
  const [cooldownSec, setCooldownSec] = useState(300);
  const [minerFaultEnabled, setMinerFaultEnabled] = useState(true);
  const [notifyOnlineRecover, setNotifyOnlineRecover] = useState(true);
  const [quietStart, setQuietStart] = useState('');
  const [quietEnd, setQuietEnd] = useState('');
  const [timezone, setTimezone] = useState('Asia/Shanghai');

  const { data: rule } = useQuery({
    queryKey: ['alert-rules'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/alerts/rules');
      if (res.error) throw new Error('failed to load alert rules');
      return res.data;
    },
  });

  useEffect(() => {
    if (!rule) return;
    setEnabled(rule.enabled ?? true);
    setOfflineSec(rule.machine_offline_sec ?? 20);
    setGpuTempLimit(rule.gpu_temp_limit_c ?? 85);
    setCooldownSec(rule.cooldown_sec ?? 300);
    setMinerFaultEnabled(rule.miner_fault_enabled ?? true);
    setNotifyOnlineRecover(rule.notify_online_recover ?? true);
    setQuietStart(rule.quiet_hours_start ?? '');
    setQuietEnd(rule.quiet_hours_end ?? '');
    setTimezone(rule.timezone || 'Asia/Shanghai');
  }, [rule]);

  const { data: deliveries } = useQuery({
    queryKey: ['alert-deliveries'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/alerts/deliveries');
      if (res.error) throw new Error('failed to load deliveries');
      return res.data;
    },
  });

  const saveRuleMutation = useMutation({
    mutationFn: async () => {
      const res = await api.PUT('/api/v1/alerts/rules', {
        body: {
          id: rule?.id ?? '',
          user_id: rule?.user_id ?? '',
          enabled,
          machine_offline_sec: Number(offlineSec) || 20,
          gpu_temp_limit_c: Number(gpuTempLimit) || 85,
          cooldown_sec: Number(cooldownSec) || 300,
          miner_fault_enabled: minerFaultEnabled,
          notify_online_recover: notifyOnlineRecover,
          quiet_hours_start: quietStart.trim(),
          quiet_hours_end: quietEnd.trim(),
          timezone: timezone.trim() || 'Asia/Shanghai',
        },
      });
      if (res.error) throw new Error('保存告警规则失败');
      return res.data;
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '告警规则已保存' });
      void qc.invalidateQueries({ queryKey: ['alert-rules'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const testMutation = useMutation({
    mutationFn: async () => {
      const res = await api.POST('/api/v1/alerts/test');
      if (res.error) throw new Error('测试推送发送失败');
      return res.data;
    },
    onSuccess: () => {
      setFeedback({ kind: 'ok', text: '已触发测试推送' });
      void qc.invalidateQueries({ queryKey: ['alert-deliveries'] });
    },
    onError: (e: Error) => setFeedback({ kind: 'error', text: e.message }),
  });

  const handleSave = (e: FormEvent) => {
    e.preventDefault();
    saveRuleMutation.mutate();
  };

  return (
    <div>
      <div className="page-header">
        <h1>告警与推送</h1>
        <button className="btn btn-primary" disabled={testMutation.isPending} onClick={() => testMutation.mutate()}>
          {testMutation.isPending ? '发送中...' : '发送测试推送'}
        </button>
      </div>

      {feedback && (
        <div className={`alert-banner ${feedback.kind}`} style={{ marginBottom: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
          <span>{feedback.text}</span>
          <button className="btn" onClick={() => setFeedback(null)}>关闭</button>
        </div>
      )}

      <form className="card" style={{ marginBottom: 16 }} onSubmit={handleSave}>
        <div className="kpi-label" style={{ marginBottom: 12 }}>推送规则配置</div>
        <div className="form-grid">
          <div className="form-field">
            <label className="form-label">离线防抖阈值（秒）</label>
            <input className="input mono" type="number" min={5} value={offlineSec} onChange={(e) => setOfflineSec(Number(e.target.value))} />
          </div>
          <div className="form-field">
            <label className="form-label">GPU 温度上限（°C）</label>
            <input className="input mono" type="number" min={40} max={120} value={gpuTempLimit} onChange={(e) => setGpuTempLimit(Number(e.target.value))} />
          </div>
          <div className="form-field">
            <label className="form-label">同类告警冷却时间（秒）</label>
            <input className="input mono" type="number" min={0} value={cooldownSec} onChange={(e) => setCooldownSec(Number(e.target.value))} />
          </div>
          <div className="form-field">
            <label className="form-label">时区</label>
            <input className="input mono" value={timezone} onChange={(e) => setTimezone(e.target.value)} placeholder="Asia/Shanghai" />
          </div>
          <div className="form-field">
            <label className="form-label">免打扰开始时间 (HH:MM，可跨夜)</label>
            <input className="input mono" value={quietStart} onChange={(e) => setQuietStart(e.target.value)} placeholder="23:00" />
          </div>
          <div className="form-field">
            <label className="form-label">免打扰结束时间 (HH:MM)</label>
            <input className="input mono" value={quietEnd} onChange={(e) => setQuietEnd(e.target.value)} placeholder="07:00" />
          </div>
          <div className="form-field full" style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 18 }}>
            <label className="checkbox-row">
              <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
              启用告警推送总开关
            </label>
            <label className="checkbox-row">
              <input type="checkbox" checked={minerFaultEnabled} onChange={(e) => setMinerFaultEnabled(e.target.checked)} />
              矿工故障告警
            </label>
            <label className="checkbox-row">
              <input type="checkbox" checked={notifyOnlineRecover} onChange={(e) => setNotifyOnlineRecover(e.target.checked)} />
              上线恢复通知
            </label>
          </div>
        </div>
        <div style={{ marginTop: 14, display: 'flex', justifyContent: 'flex-end' }}>
          <button type="submit" className="btn btn-primary" disabled={saveRuleMutation.isPending}>
            {saveRuleMutation.isPending ? '保存中...' : '保存告警规则'}
          </button>
        </div>
      </form>

      <div className="card">
        <div className="kpi-label" style={{ marginBottom: 10 }}>最近推送审计</div>
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>事件</th>
                <th>平台</th>
                <th>机器数</th>
                <th>状态</th>
              </tr>
            </thead>
            <tbody>
              {(deliveries?.deliveries ?? []).length === 0 && (
                <tr><td colSpan={5} className="muted">暂无推送记录</td></tr>
              )}
              {(deliveries?.deliveries ?? []).map((d) => (
                <tr key={d.id}>
                  <td className="mono muted">{d.created_at}</td>
                  <td className="mono">{d.code}</td>
                  <td>{d.platform}</td>
                  <td className="mono">{(d.machine_ids ?? []).length}</td>
                  <td>
                    <span className={`badge ${d.status === 'sent' ? 'badge-online' : d.status === 'failed' ? 'badge-offline' : 'badge-warn'}`}>
                      {d.status}
                    </span>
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
