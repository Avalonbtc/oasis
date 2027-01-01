import { useEffect, useId, useMemo, useRef, useState } from 'react';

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
const DEFAULT_VB_W = 640;
const PAD_L = 56;
const PAD_R = 16;
const PAD_B = 24;

function stripTrailingZeros(s: string): string {
  return s.replace(/\.0+$/, '').replace(/(\.\d*[1-9])0+$/, '$1');
}

function formatAxisTick(v: number): string {
  const abs = Math.abs(v);
  if (abs >= 1_000_000) return `${stripTrailingZeros((v / 1_000_000).toFixed(abs >= 10_000_000 ? 1 : 2))}M`;
  if (abs >= 1_000) return `${stripTrailingZeros((v / 1_000).toFixed(abs >= 10_000 ? 1 : 2))}k`;
  if (Number.isInteger(v)) return String(v);
  return stripTrailingZeros(v.toFixed(1));
}

function formatTooltipVal(v: number): string {
  const abs = Math.abs(v);
  if (abs >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (abs >= 1_000) return `${(v / 1_000).toFixed(2)}k`;
  if (Number.isInteger(v)) return String(v);
  return v.toFixed(1);
}

function niceStep(rawStep: number): number {
  if (!Number.isFinite(rawStep) || rawStep <= 0) return 1;
  const exp = Math.floor(Math.log10(rawStep));
  const pow = Math.pow(10, exp);
  const f = rawStep / pow;
  let nice = 10;
  if (f <= 1) nice = 1;
  else if (f <= 2) nice = 2;
  else if (f <= 2.5) nice = 2.5;
  else if (f <= 5) nice = 5;
  return nice * pow;
}

/**
 * Lightweight zero-dependency interactive SVG line/area chart (~4 KB).
 * Renders at 1:1 CSS pixel aspect ratio via ResizeObserver with nice ticks,
 * hover crosshair, and tooltip.
 */
export function Chart({ option, height = 220 }: ChartProps) {
  const gradPrefix = useId().replace(/:/g, '');
  const containerRef = useRef<HTMLDivElement | null>(null);
  const svgRef = useRef<SVGSVGElement | null>(null);
  const [containerW, setContainerW] = useState<number>(DEFAULT_VB_W);
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => {
      const w = el.clientWidth;
      if (w > 0) setContainerW(w);
    };
    update();
    if (typeof ResizeObserver !== 'undefined') {
      const ro = new ResizeObserver((entries) => {
        for (const entry of entries) {
          const w = entry.contentRect.width;
          if (w > 0) setContainerW(w);
        }
      });
      ro.observe(el);
      return () => ro.disconnect();
    }
    window.addEventListener('resize', update);
    return () => window.removeEventListener('resize', update);
  }, []);

  const labels = option.xAxis?.data ?? [];
  const series = option.series ?? [];
  const hasLegend = series.length > 1 || (option.legend?.data?.length ?? 0) > 1;
  const padT = hasLegend ? 26 : 12;
  const vbW = Math.max(240, Math.round(containerW));
  const vbH = Math.max(120, height);
  const plotW = Math.max(40, vbW - PAD_L - PAD_R);
  const plotH = Math.max(40, vbH - padT - PAD_B);

  const { minY, maxY, ticks, n } = useMemo(() => {
    let origMin = Infinity;
    let origMax = -Infinity;
    let len = labels.length;
    for (const s of series) {
      const arr = s.data ?? [];
      if (arr.length > len) len = arr.length;
      for (const v of arr) {
        if (typeof v === 'number' && Number.isFinite(v)) {
          if (v < origMin) origMin = v;
          if (v > origMax) origMax = v;
        }
      }
    }
    if (!Number.isFinite(origMin) || !Number.isFinite(origMax)) {
      return { minY: 0, maxY: 100, ticks: [0, 50, 100], n: len };
    }

    let lo = origMin;
    let hi = origMax;
    if (origMin === 0 && origMax === 0) {
      lo = 0;
      hi = 10;
    } else if (origMax > 0 && origMax - origMin < origMax * 0.03) {
      const mid = (origMin + origMax) / 2;
      const half = origMax * 0.015;
      lo = origMin >= 0 ? Math.max(0, mid - half) : mid - half;
      hi = mid + half;
    } else if (origMin === origMax) {
      const pad = Math.abs(origMin) * 0.1;
      lo = origMin >= 0 ? Math.max(0, origMin - pad) : origMin - pad;
      hi = origMax + pad;
    } else {
      const span = origMax - origMin;
      lo = origMin >= 0 ? Math.max(0, origMin - span * 0.08) : origMin - span * 0.08;
      hi = origMax + span * 0.08;
    }

    const step = niceStep((hi - lo) / 4);
    let yMin = Math.floor(lo / step) * step;
    if (origMin >= 0 && yMin < 0) yMin = 0;
    const yMax = Math.ceil(hi / step) * step;
    const nextTicks: number[] = [];
    for (let t = yMin; t <= yMax + step * 1e-6; t += step) {
      nextTicks.push(Math.abs(t) < step * 1e-9 ? 0 : Number(t.toPrecision(12)));
    }
    return {
      minY: yMin,
      maxY: Math.max(yMin + step, yMax),
      ticks: nextTicks,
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
    [series, minY, maxY, n, padT, plotH, vbW],
  );

  const handleMove = (e: React.MouseEvent<SVGSVGElement>) => {
    if (n === 0 || !svgRef.current) return;
    const rect = svgRef.current.getBoundingClientRect();
    const relX = ((e.clientX - rect.left) / Math.max(1, rect.width)) * vbW;
    const clamped = Math.max(PAD_L, Math.min(PAD_L + plotW, relX));
    const idx = n <= 1 ? 0 : Math.round(((clamped - PAD_L) / plotW) * (n - 1));
    setHoverIdx(Math.max(0, Math.min(n - 1, idx)));
  };

  const xTickIndices =
    n <= 1
      ? n === 1
        ? [0]
        : []
      : n === 2
        ? [0, 1]
        : vbW >= 860 && n >= 5
          ? [0, Math.round((n - 1) * 0.25), Math.round((n - 1) * 0.5), Math.round((n - 1) * 0.75), n - 1]
          : [0, Math.floor((n - 1) / 2), n - 1];
  const hoverX = hoverIdx != null ? xAt(hoverIdx) : 0;
  const hoverPctLeft = hoverIdx != null ? (hoverX / vbW) * 100 : 0;

  return (
    <div ref={containerRef} style={{ position: 'relative', width: '100%', height, userSelect: 'none' }}>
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
          viewBox={`0 0 ${vbW} ${vbH}`}
          width={vbW}
          height={vbH}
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
                  x2={vbW - PAD_R}
                  y2={y}
                  stroke="#2c3440"
                  strokeDasharray="3 3"
                  strokeWidth="1"
                />
                <text
                  x={PAD_L - 8}
                  y={y + 3.5}
                  textAnchor="end"
                  fill="#8b949e"
                  fontSize="11"
                  fontFamily="var(--font-mono)"
                >
                  {formatAxisTick(tv)}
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
              fontSize="11"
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
                <strong className="mono">{typeof v === 'number' && Number.isFinite(v) ? formatTooltipVal(v) : '—'}</strong>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
