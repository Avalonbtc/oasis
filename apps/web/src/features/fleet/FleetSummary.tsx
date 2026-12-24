import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Zap } from 'lucide-react';
import { api } from '../../api/client';
import { CoinIcon } from '../../components/CoinIcon';
import { useNow } from '../../hooks/useNow';
import { computeFarmSummary, deriveMachineRow, formatHashrate, type MachineInput } from './model';

interface FleetSummaryProps {
  farmId?: string;
  ratePerKwh?: number;
  currency?: string;
}

export function FleetSummary({ farmId = '', ratePerKwh = 0.56, currency = 'CNY' }: FleetSummaryProps) {
  const now = useNow(15_000);
  const { data } = useQuery({
    queryKey: ['telemetry'],
    queryFn: async () => {
      const res = await api.GET('/api/v1/telemetry');
      if (res.error) throw new Error('telemetry fetch failed');
      return res.data;
    },
    staleTime: 10_000,
  });

  const stats = useMemo(() => {
    const machines = ((data?.machines ?? []) as unknown as MachineInput[]).filter(
      (m) => !farmId || m.farm_id === farmId,
    );
    const rows = machines.map((m) => deriveMachineRow(m, now));
    return computeFarmSummary(rows, ratePerKwh);
  }, [data, now, farmId, ratePerKwh]);

  const curSym = currency === 'USD' ? '$' : '¥';
  const topRate = stats.rateCards[0];

  return (
    <section className="hive-summary-strip" aria-label="矿场统计">
      <div className="hive-summary-inner">
        <div className="hive-stat">
          <div className="hive-stat-top">
            <span>{stats.onlineRigs}</span>
            {stats.offlineRigs > 0 && (
              <span className="sub bad">/ {stats.totalRigs}</span>
            )}
          </div>
          <div className="hive-stat-label">矿机</div>
        </div>

        <div className="hive-stat">
          <div className="hive-stat-top">
            <span>{stats.totalGpus > 0 ? stats.totalGpus : stats.totalThreads}</span>
            {stats.hotGpus > 0 && <span className="sub bad">{stats.hotGpus} 热</span>}
          </div>
          <div className="hive-stat-label">
            {stats.totalGpus > 0 ? 'GPU' : 'CPU 线程'}
          </div>
        </div>

        <div className="hive-stat">
          <div className="hive-stat-top">
            <Zap size={16} style={{ color: 'var(--blue-bolt)' }} />
            <span>{stats.hasPower ? `${stats.totalPowerW.toFixed(0)}W` : 'n/a'}</span>
          </div>
          <div className="hive-stat-label">功耗</div>
        </div>

        <div className="hive-stat">
          <div className="hive-stat-top" style={{ gap: 6 }}>
            {topRate && <CoinIcon symbol={topRate.coin} size={17} />}
            <span>{topRate ? formatHashrate(topRate.hs) : '0'}</span>
          </div>
          <div className="hive-stat-label">
            {topRate ? `${topRate.coin} 算力` : '算力'}
          </div>
        </div>

        <div className="hive-stat">
          <div className="hive-stat-top">
            <span>
              {stats.dailyCostCny != null && stats.dailyCostCny > 0
                ? `${curSym}${stats.dailyCostCny.toFixed(2)}`
                : '免费'}
            </span>
          </div>
          <div className="hive-stat-label">每日支出</div>
        </div>

        <div className="hive-stat">
          <div className="hive-stat-top green">
            <span>{stats.bmcOnlineCount} / {stats.runningInstances}</span>
          </div>
          <div className="hive-stat-label">BMC / 运行实例</div>
        </div>
      </div>
    </section>
  );
}
