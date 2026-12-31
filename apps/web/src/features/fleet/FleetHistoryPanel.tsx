import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown, ChevronUp } from 'lucide-react';
import { api } from '../../api/client';
import { Chart } from '../../components/Chart';
import { CoinIcon } from '../../components/CoinIcon';
import { formatHashrate } from './model';

const RANGE_OPTIONS = [
  { label: '1H', hours: 1 },
  { label: '6H', hours: 6 },
  { label: '24H', hours: 24 },
  { label: '7D', hours: 168 },
] as const;

const COLLAPSE_KEY = 'oasis_fleet_history_collapsed';

function loadCollapsed(): boolean {
  try {
    return localStorage.getItem(COLLAPSE_KEY) === '1';
  } catch {
    return false;
  }
}

function formatAxisLabel(iso: string, hours: number): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  if (hours > 24) {
    return `${d.getMonth() + 1}/${d.getDate()} ${String(d.getHours()).padStart(2, '0')}:00`;
  }
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

interface FleetHistoryPanelProps {
  farmId?: string;
}

export function FleetHistoryPanel({ farmId = '' }: FleetHistoryPanelProps) {
  const [hours, setHours] = useState<number>(24);
  const [selectedCoin, setSelectedCoin] = useState<string>('');
  const [collapsed, setCollapsed] = useState<boolean>(loadCollapsed);

  const { data, isLoading } = useQuery({
    queryKey: ['fleet-history', farmId, selectedCoin, hours],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry/history', {
        params: {
          query: {
            ...(farmId ? { farm_id: farmId } : {}),
            ...(selectedCoin ? { coin: selectedCoin } : {}),
            hours,
            limit: 96,
          },
        },
      });
      if (res.error) throw new Error('history fetch failed');
      return res.data;
    },
    staleTime: 25_000,
    refetchInterval: 60_000,
  });

  const coins = data?.coins ?? [];
  const activeCoin = data?.coin || selectedCoin || coins[0]?.coin || '';
  const points = data?.points ?? [];

  const toggleCollapsed = () => {
    setCollapsed((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(COLLAPSE_KEY, next ? '1' : '0');
      } catch {
        // ignore storage errors
      }
      return next;
    });
  };

  const chartOption = useMemo(() => {
    return {
      xAxis: { data: points.map((p) => formatAxisLabel(p.at, hours)) },
      series: [
        {
          name: activeCoin ? `${activeCoin} 算力` : '算力',
          data: points.map((p) => p.hs),
          lineStyle: { color: '#2ecc71', width: 2 },
          areaStyle: { color: 'rgba(46, 204, 113, 0.16)' },
        },
      ],
    };
  }, [points, hours, activeCoin]);

  if (!isLoading && coins.length === 0 && points.length === 0) {
    return null;
  }

  const delta = data?.delta_pct ?? 0;
  const deltaClass = delta > 0.05 ? 'up' : delta < -0.05 ? 'down' : 'flat';
  const deltaLabel = `${delta > 0 ? '+' : ''}${delta.toFixed(1)}%`;

  return (
    <section className="fleet-history-card" aria-label="全矿场历史算力趋势">
      <div className="fleet-history-head">
        <div className="fleet-history-title-group">
          <button
            type="button"
            className="fleet-history-toggle"
            onClick={toggleCollapsed}
            title={collapsed ? '展开曲线' : '收起曲线'}
          >
            {collapsed ? <ChevronDown size={14} /> : <ChevronUp size={14} />}
            <span>算力趋势</span>
          </button>

          {coins.length > 1 ? (
            <div className="fleet-coin-tabs" role="tablist" aria-label="切换币种">
              {coins.map((coinItem) => {
                const isActive = coinItem.coin === activeCoin;
                return (
                  <button
                    key={coinItem.coin}
                    type="button"
                    role="tab"
                    aria-selected={isActive}
                    className={`fleet-coin-pill ${isActive ? 'active' : ''}`}
                    onClick={() => setSelectedCoin(coinItem.coin)}
                  >
                    <CoinIcon symbol={coinItem.coin} size={13} />
                    <span>{coinItem.coin}</span>
                    {coinItem.is_gpu && <span className="tag-gpu">GPU</span>}
                  </button>
                );
              })}
            </div>
          ) : activeCoin ? (
            <span className="fleet-coin-badge">
              <CoinIcon symbol={activeCoin} size={13} />
              <span>{activeCoin}</span>
              {data?.algorithm && <span className="muted">· {data.algorithm}</span>}
            </span>
          ) : null}

          {data && (
            <div className="fleet-history-stats">
              <strong className="mono">{formatHashrate(data.current_hs)}</strong>
              <span className={`fleet-delta ${deltaClass}`}>{deltaLabel}</span>
              <span className="muted mono">
                均值 {formatHashrate(data.avg_hs)} · 峰值 {formatHashrate(data.max_hs)}
              </span>
            </div>
          )}
        </div>

        <div className="fleet-range-tabs" role="group" aria-label="时间范围">
          {RANGE_OPTIONS.map((opt) => (
            <button
              key={opt.hours}
              type="button"
              className={`fleet-range-btn ${hours === opt.hours ? 'active' : ''}`}
              onClick={() => setHours(opt.hours)}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      {!collapsed && (
        <div className="fleet-history-body">
          {isLoading && points.length === 0 ? (
            <div className="fleet-history-empty">加载历史算力曲线中…</div>
          ) : points.length < 2 ? (
            <div className="fleet-history-empty">当前时间窗口采样不足，请稍后再看</div>
          ) : (
            <Chart option={chartOption} height={156} />
          )}
        </div>
      )}
    </section>
  );
}
