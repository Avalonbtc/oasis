import { useId, useMemo, useRef, useState } from 'react';

export interface ChartSeries {
  name?: string;
  data?: Array<number | null>;
  lineStyle?: { color?: string; width?: number };
  areaStyle?: { color?: string };
}

export interface ChartOption {
  legend?: { data?: string[] };
  xAxis?: { data?: string[] };
  series?: ChartSeries[];
}

interface ChartProps {
  option: ChartOption;
  height?: number;
}

const DEFAULT_COLORS = ['#2ecc71', '#f59e0b', '#3b82f6', '#a855f7'];
const VB_W = 640;
const PAD_L = 48;
const PAD_R = 14;
const PAD_B = 22;

function formatCompact(v: number): string {
  const abs = Math.abs(v);
  if (abs >= 1_000_000) return `${(v / 1_000_000).toFixed(abs >= 10_000_000 ? 1 : 2)}M`;
  if (abs >= 1_000) return `${(v / 1_000).toFixed(abs >= 10_000 ? 1 : 2)}k`;
  if (Number.isInteger(v)) return String(v);
  return v.toFixed(1);
}

/**
 * Lightweight zero-dependency interactive SVG line/area chart (~4 KB).
 * Renders synchronously in <1 ms with hover crosshair and tooltip.
 */
export function Chart({ option, height = 220 }: ChartProps) {
  const gradPrefix = useId().replace(/:/g, '');
  const svgRef = useRef<SVGSVGElement | null>(null);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  const labels = option.xAxis?.data ?? [];
  const series = option.series ?? [];
  const hasLegend = series.length > 1 || (option.legend?.data?.length ?? 0) > 1;
  const padT = hasLegend ? 26 : 12;
  const vbH = Math.max(120, height);
  const plotW = VB_W - PAD_L - PAD_R;
  const plotH = Math.max(40, vbH - padT - PAD_B);

  const { minY, maxY, ticks, n } = useMemo(() => {
    let min = Infinity;
    let max = -Infinity;
    let len = labels.length;
    for (const s of series) {
      const arr = s.data ?? [];
      if (arr.length > len) len = arr.length;
      for (const v of arr) {
        if (typeof v === 'number' && Number.isFinite(v)) {
          if (v < min) min = v;
          if (v > max) max = v;
        }
      }
    }
    if (!Number.isFinite(min) || !Number.isFinite(max)) {
      return { minY: 0, maxY: 100, ticks: [0, 50, 100], n: len };
    }
    if (min === max) {
      const pad = min === 0 ? 10 : Math.abs(min) * 0.1;
      min -= pad;
      max += pad;
    } else {
      const span = max - min;
      min = Math.max(0, min - span * 0.08);
      max = max + span * 0.08;
    }
    const step = (max - min) / 3;
    return {
      minY: min,
      maxY: max,
      ticks: [min, min + step, min + step * 2, max],
      n: len,
    };
  }, [labels.length, series]);

  const xAt = (i: number) => (n <= 1 ? PAD_L + plotW / 2 : PAD_L + (i / (n - 1)) * plotW);
  const yAt = (v: number) => {
    const ratio = (v - minY) / Math.max(1e-9, maxY - minY);
    return padT + plotH - Math.max(0, Math.min(1, ratio)) * plotH;
  };

  const paths = useMemo(
    () =>
      series.map((s, si) => {
        const arr = s.data ?? [];
        const color = s.lineStyle?.color || DEFAULT_COLORS[si % DEFAULT_COLORS.length];
        const width = s.lineStyle?.width ?? 2;
        const segments: string[] = [];
        const areas: string[] = [];
        let curPts: Array<[number, number]> = [];
        const flush = () => {
          if (curPts.length === 0) return;
          const d = curPts.map(([x, y], idx) => `${idx === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`).join(' ');
          segments.push(d);
          if (s.areaStyle && curPts.length > 1) {
            const baseY = (padT + plotH).toFixed(1);
            areas.push(`${d} L${curPts[curPts.length - 1][0].toFixed(1)},${baseY} L${curPts[0][0].toFixed(1)},${baseY} Z`);
          }
          curPts = [];
        };
        for (let i = 0; i < arr.length; i++) {
          const v = arr[i];
          if (typeof v === 'number' && Number.isFinite(v)) {
            curPts.push([xAt(i), yAt(v)]);
          } else {
            flush();
          }
        }
        flush();
        return { name: s.name || `Series ${si + 1}`, color, width, segments, areas, hasArea: Boolean(s.areaStyle), data: arr };
      }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [series, minY, maxY, n, padT, plotH],
  );

  const handleMove = (e: React.MouseEvent<SVGSVGElement>) => {
    if (n === 0 || !svgRef.current) return;
    const rect = svgRef.current.getBoundingClientRect();
    const relX = ((e.clientX - rect.left) / Math.max(1, rect.width)) * VB_W;
    const clamped = Math.max(PAD_L, Math.min(PAD_L + plotW, relX));
    const idx = n <= 1 ? 0 : Math.round(((clamped - PAD_L) / plotW) * (n - 1));
    setHoverIdx(Math.max(0, Math.min(n - 1, idx)));
  };

  const xTickIndices = n <= 1 ? (n === 1 ? [0] : []) : n === 2 ? [0, 1] : [0, Math.floor((n - 1) / 2), n - 1];
  const hoverX = hoverIdx != null ? xAt(hoverIdx) : 0;
  const hoverPctLeft = hoverIdx != null ? (hoverX / VB_W) * 100 : 0;

  return (
    <div style={{ position: 'relative', width: '100%', height, userSelect: 'none' }}>
      {hasLegend && (
        <div
          style={{
            position: 'absolute',
            top: 0,
            left: PAD_L,
            right: PAD_R,
            display: 'flex',
            gap: 14,
            fontSize: 11,
            color: '#8b949e',
            pointerEvents: 'none',
          }}
        >
          {paths.map((p) => (
            <span key={p.name} style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
              <span style={{ width: 10, height: 2, background: p.color, display: 'inline-block' }} />
              {p.name}
            </span>
          ))}
        </div>
      )}

      {n === 0 ? (
        <div
          className="muted"
          style={{ height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 12 }}
        >
          暂无曲线数据
        </div>
      ) : (
        <svg
          ref={svgRef}
          viewBox={`0 0 ${VB_W} ${vbH}`}
          preserveAspectRatio="none"
          style={{ width: '100%', height: '100%', display: 'block' }}
          onMouseMove={handleMove}
          onMouseLeave={() => setHoverIdx(null)}
        >
          <defs>
            {paths.map(
              (p, i) =>
                p.hasArea && (
                  <linearGradient key={p.name} id={`${gradPrefix}-g${i}`} x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor={p.color} stopOpacity="0.24" />
                    <stop offset="100%" stopColor={p.color} stopOpacity="0.01" />
                  </linearGradient>
                ),
            )}
          </defs>

          {ticks.map((tv, i) => {
            const y = yAt(tv);
            return (
              <g key={i}>
                <line
                  x1={PAD_L}
                  y1={y}
                  x2={VB_W - PAD_R}
                  y2={y}
                  stroke="#2c3440"
                  strokeDasharray="3 3"
                  strokeWidth="1"
                />
                <text
                  x={PAD_L - 6}
                  y={y + 3}
                  textAnchor="end"
                  fill="#8b949e"
                  fontSize="10"
                  fontFamily="var(--font-mono)"
                >
                  {formatCompact(tv)}
                </text>
              </g>
            );
          })}

          {paths.map((p, i) => (
            <g key={p.name}>
              {p.areas.map((d, j) => (
                <path key={`a${j}`} d={d} fill={`url(#${gradPrefix}-g${i})`} />
              ))}
              {p.segments.map((d, j) => (
                <path key={`l${j}`} d={d} fill="none" stroke={p.color} strokeWidth={p.width} strokeLinejoin="round" strokeLinecap="round" />
              ))}
            </g>
          ))}

          {xTickIndices.map((idx) => (
            <text
              key={idx}
              x={xAt(idx)}
              y={vbH - 6}
              textAnchor={idx === 0 ? 'start' : idx === n - 1 ? 'end' : 'middle'}
              fill="#8b949e"
              fontSize="10"
              fontFamily="var(--font-mono)"
            >
              {labels[idx] || ''}
            </text>
          ))}

          {hoverIdx != null && (
            <g>
              <line x1={hoverX} y1={padT} x2={hoverX} y2={padT + plotH} stroke="#6b7480" strokeWidth="1" strokeDasharray="2 2" />
              {paths.map((p) => {
                const v = p.data[hoverIdx];
                if (typeof v !== 'number' || !Number.isFinite(v)) return null;
                return <circle key={p.name} cx={hoverX} cy={yAt(v)} r="3.5" fill={p.color} stroke="#1d222a" strokeWidth="1.5" />;
              })}
            </g>
          )}
        </svg>
      )}

      {hoverIdx != null && n > 0 && (
        <div
          style={{
            position: 'absolute',
            top: padT + 4,
            left: hoverPctLeft > 65 ? undefined : `calc(${hoverPctLeft}% + 10px)`,
            right: hoverPctLeft > 65 ? `calc(${100 - hoverPctLeft}% + 10px)` : undefined,
            background: 'rgba(29, 34, 42, 0.96)',
            border: '1px solid #2c3440',
            borderRadius: 4,
            padding: '6px 8px',
            fontSize: 11,
            color: '#e6edf3',
            pointerEvents: 'none',
            whiteSpace: 'nowrap',
            zIndex: 5,
            boxShadow: '0 4px 12px rgba(0,0,0,0.35)',
          }}
        >
          <div className="mono muted" style={{ marginBottom: 3, fontSize: 10.5 }}>
            {labels[hoverIdx] || '—'}
          </div>
          {paths.map((p) => {
            const v = p.data[hoverIdx];
            return (
              <div key={p.name} style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                <span style={{ width: 6, height: 6, borderRadius: '50%', background: p.color }} />
                <span style={{ color: '#adb7c4' }}>{p.name}:</span>
                <strong className="mono">{typeof v === 'number' && Number.isFinite(v) ? formatCompact(v) : '—'}</strong>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
