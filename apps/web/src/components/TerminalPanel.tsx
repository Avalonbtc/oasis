import { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';

interface TerminalPanelProps {
  machineId: string;
  mode?: 'agent' | 'ssh';
  instance?: string;
  height?: number;
  onSender?: (sender: ((text: string) => void) | null) => void;
  onInput?: (text: string) => void;
}

export function TerminalPanel({
  machineId,
  mode = 'agent',
  instance,
  height = 460,
  onSender,
  onInput,
}: TerminalPanelProps) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [status, setStatus] = useState<'connecting' | 'connected' | 'closed' | 'error'>('connecting');
  const [generation, setGeneration] = useState(0);

  const onSenderRef = useRef(onSender);
  onSenderRef.current = onSender;
  const onInputRef = useRef(onInput);
  onInputRef.current = onInput;

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;

    const term = new Terminal({
      cursorBlink: true,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 13,
      scrollback: 5000,
      theme: {
        background: '#0a0a0a',
        foreground: '#ffffff',
        cursor: '#10b981',
        selectionBackground: 'rgba(16, 185, 129, 0.35)',
      },
    });
    const fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
    term.open(el);
    fitAddon.fit();

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const params = new URLSearchParams();
    if (mode === 'ssh') {
      params.set('mode', 'ssh');
    } else if (instance) {
      params.set('instance', instance);
    }
    const qs = params.toString() ? `?${params.toString()}` : '';
    // Never pass CSRF tokens or secrets in WebSocket URL query parameters.
    const url = `${proto}//${window.location.host}/api/v1/machines/${encodeURIComponent(machineId)}/terminal${qs}`;

    setStatus('connecting');
    const ws = new WebSocket(url);
    ws.binaryType = 'arraybuffer';
    const encoder = new TextEncoder();

    const sendRaw = (text: string) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(encoder.encode(text));
      }
    };

    const sendResize = () => {
      try {
        fitAddon.fit();
      } catch {
        return;
      }
      if (ws.readyState === WebSocket.OPEN && term.cols > 0 && term.rows > 0) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };

    ws.onopen = () => {
      setStatus('connected');
      onSenderRef.current?.(sendRaw);
      sendResize();
    };

    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        term.write(ev.data);
      } else if (ev.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(ev.data));
      }
    };

    ws.onerror = () => {
      setStatus('error');
      term.write('\r\n[Oasis] 终端连接出错\r\n');
    };

    ws.onclose = () => {
      setStatus('closed');
      onSenderRef.current?.(null);
      term.write('\r\n[Oasis] 会话已关闭\r\n');
    };

    const dataSub = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        sendRaw(data);
        onInputRef.current?.(data);
      }
    });

    const observer = new ResizeObserver(() => sendResize());
    observer.observe(el);

    return () => {
      onSenderRef.current?.(null);
      observer.disconnect();
      dataSub.dispose();
      ws.onopen = null;
      ws.onmessage = null;
      ws.onerror = null;
      ws.onclose = null;
      ws.close();
      term.dispose();
    };
  }, [machineId, mode, instance, generation]);

  const badgeClass =
    status === 'connected' ? 'badge-online' : status === 'error' ? 'badge-offline' : 'badge-warn';
  const statusLabel =
    status === 'connected'
      ? '已连接'
      : status === 'connecting'
        ? '连接中...'
        : status === 'error'
          ? '连接错误'
          : '已断开';

  const channelLabel =
    mode === 'ssh'
      ? '紧急 SSH PTY (?mode=ssh)'
      : instance
        ? `矿工控制台 (${instance})`
        : 'AgentHub WSS 复用';

  return (
    <div>
      <div className="toolbar" style={{ justifyContent: 'space-between', marginBottom: 8 }}>
        <span className="muted mono" style={{ fontSize: 12 }}>通道：{channelLabel}</span>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
          <span className={`badge ${badgeClass}`}>
            <span className="dot" />
            {statusLabel}
          </span>
          <button
            type="button"
            className="btn"
            style={{ padding: '3px 8px', fontSize: 12 }}
            disabled={status === 'connected'}
            onClick={() => setGeneration((g) => g + 1)}
          >
            重连
          </button>
        </div>
      </div>
      <div ref={containerRef} className="terminal-shell" style={{ height }} />
    </div>
  );
}
