import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../../api/client';
import { TerminalPanel } from '../../components/TerminalPanel';

interface TerminalsPageProps {
  initialIds?: string[];
}

export function TerminalsPage({ initialIds = [] }: TerminalsPageProps) {
  const [ids, setIds] = useState<string[]>(initialIds);
  const [broadcast, setBroadcast] = useState(false);
  const [targets, setTargets] = useState<string[]>(initialIds);
  const [pickId, setPickId] = useState('');
  const sendersRef = useRef<Map<string, (text: string) => void>>(new Map());

  useEffect(() => {
    if (initialIds.length > 0) {
      setIds(initialIds);
      setTargets(initialIds);
    }
  }, [initialIds]);

  const { data } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('failed to load machines');
      return res.data;
    },
  });

  const machines = data?.machines ?? [];
  const nameOf = (id: string) => machines.find((m) => m.id === id)?.name ?? id.slice(0, 8);

  const addMachine = (id: string) => {
    if (!id || ids.includes(id)) return;
    setIds((prev) => [...prev, id]);
    setTargets((prev) => (prev.includes(id) ? prev : [...prev, id]));
    setPickId('');
  };

  const removeMachine = (id: string) => {
    setIds((prev) => prev.filter((x) => x !== id));
    setTargets((prev) => prev.filter((x) => x !== id));
    sendersRef.current.delete(id);
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <h1>多机终端</h1>
          <span className="muted" style={{ fontSize: 12 }}>
            断线后不缓存、不补发键盘输入；支持多机同步广播输入
          </span>
        </div>
      </div>

      <div className="card" style={{ marginBottom: 14 }}>
        <div className="toolbar" style={{ marginBottom: ids.length > 0 ? 10 : 0 }}>
          <select
            className="input"
            style={{ maxWidth: 260 }}
            value={pickId}
            onChange={(e) => addMachine(e.target.value)}
          >
            <option value="">添加矿机到终端网格...</option>
            {machines
              .filter((m) => !ids.includes(m.id))
              .map((m) => (
                <option key={m.id} value={m.id}>
                  {m.name} ({m.host})
                </option>
              ))}
          </select>

          <label className="checkbox-row">
            <input
              type="checkbox"
              checked={broadcast}
              onChange={(e) => setBroadcast(e.target.checked)}
            />
            开启同步输入
          </label>

          {ids.length > 0 && (
            <button
              className="btn"
              onClick={() => {
                setIds([]);
                setTargets([]);
                setBroadcast(false);
                sendersRef.current.clear();
              }}
            >
              清空全部
            </button>
          )}
        </div>

        {broadcast && (
          <div className="alert-banner warn" style={{ marginTop: 8 }}>
            同步输入已开启：在任意勾选「接收同步输入」的终端中输入按键，会同时发送到其他勾选且在线的终端。
          </div>
        )}
      </div>

      {ids.length === 0 ? (
        <div className="card">
          <p className="muted" style={{ margin: 0 }}>请在上方选择矿机，或在「矿机」列表勾选多台后点击「多机终端」。</p>
        </div>
      ) : (
        <div className="terminal-grid">
          {ids.map((id) => (
            <div key={id} className="card" style={{ padding: 12 }}>
              <div className="toolbar" style={{ justifyContent: 'space-between', marginBottom: 8 }}>
                <strong>{nameOf(id)}</strong>
                <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                  <label className="checkbox-row" style={{ fontSize: 12 }}>
                    <input
                      type="checkbox"
                      disabled={!broadcast}
                      checked={targets.includes(id)}
                      onChange={(e) =>
                        setTargets((prev) =>
                          e.target.checked ? [...prev, id] : prev.filter((x) => x !== id),
                        )
                      }
                    />
                    接收同步输入
                  </label>
                  <button className="btn" style={{ padding: '3px 8px', fontSize: 12 }} onClick={() => removeMachine(id)}>
                    移除
                  </button>
                </div>
              </div>
              <TerminalPanel
                machineId={id}
                height={320}
                onSender={(fn) => {
                  if (fn) sendersRef.current.set(id, fn);
                  else sendersRef.current.delete(id);
                }}
                onInput={(text) => {
                  if (!broadcast || !targets.includes(id)) return;
                  for (const tid of targets) {
                    if (tid !== id) sendersRef.current.get(tid)?.(text);
                  }
                }}
              />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
