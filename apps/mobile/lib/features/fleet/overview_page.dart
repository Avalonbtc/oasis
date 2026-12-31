import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/providers.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../settings/more_page.dart';
import 'batch_sheet.dart';
import 'fleet_model.dart';

/// Pure Swiss-editorial fleet overview dashboard (zero individual machine rows).
/// Displays real farm-aggregated historical hashrate curves (1H/6H/24H/7D) backed
/// by `metric_blocks`, automatic multi-coin switching (e.g. XMR CPU / PRL GPU),
/// and a single hairline-divided health & infrastructure summary card.
class OverviewPage extends ConsumerStatefulWidget {
  const OverviewPage({super.key, required this.onOpenTab});
  final void Function(int tab) onOpenTab;

  @override
  ConsumerState<OverviewPage> createState() => _OverviewPageState();
}

class _OverviewPageState extends ConsumerState<OverviewPage> {
  int _hours = 24;
  String? _selectedCoin;
  int? _scrubIdx;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final fleetState = ref.watch(fleetProvider.select(
      (a) => (
        isLoading: a.isLoading && !a.hasValue,
        error: a.hasValue ? null : a.error,
      ),
    ));
    final summaryData = ref.watch(farmSummaryProvider);
    final activeFarm = summaryData.activeFarm;
    final price = summaryData.price;
    final readOnly = ref.watch(isReadOnlyProvider);
    final s = summaryData.summary;
    final attention = summaryData.attention;

    final coins = s.rateCards;
    final activeCoin = coins.isEmpty
        ? null
        : coins.firstWhere(
            (r) => r.coin == _selectedCoin,
            orElse: () => coins.first,
          );

    final histAsync = ref.watch(
      fleetHistoryProvider((
        farmId: activeFarm?.id,
        coin: activeCoin?.coin,
        hours: _hours,
      )),
    );
    final hist = histAsync.valueOrNull;

    final isHealthy = s.offlineRigs == 0 && s.issueRigs == 0;
    final statusDot = s.offlineRigs > 0
        ? c.bad
        : (s.issueRigs > 0 ? c.amber : c.ok);
    final statusText = s.totalRigs == 0
        ? '0/0'
        : '${s.onlineRigs}/${s.totalRigs}';

    return Scaffold(
      appBar: AppBar(
        titleSpacing: 16,
        title: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: readOnly ? null : () => showFarmEnrollSheet(context, ref),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              const OasisBrandMark(size: 22),
              const SizedBox(width: 8),
              Flexible(
                child: Text(
                  activeFarm?.name ?? 'Oasis',
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 17,
                    fontWeight: FontWeight.w600,
                    letterSpacing: -0.3,
                  ),
                ),
              ),
              if (readOnly) ...[
                const SizedBox(width: 7),
                StatusTag('只读', fg: c.blueText, bg: c.blueBg),
              ] else
                Padding(
                  padding: const EdgeInsets.only(left: 2),
                  child: Icon(
                    Icons.keyboard_arrow_down_rounded,
                    size: 18,
                    color: c.muted,
                  ),
                ),
            ],
          ),
        ),
        actions: [
          Padding(
            padding: const EdgeInsets.only(right: 4),
            child: Center(
              child: DecoratedBox(
                decoration: BoxDecoration(
                  color: isHealthy
                      ? c.okBg
                      : (s.offlineRigs > 0 ? c.badBg : c.amberBg),
                  borderRadius: BorderRadius.circular(999),
                ),
                child: Padding(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      StatusDot(statusDot, size: 6),
                      const SizedBox(width: 5),
                      Text(
                        statusText,
                        style: OasisTheme.tabularStyle.copyWith(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                          color: isHealthy
                              ? c.okText
                              : (s.offlineRigs > 0 ? c.badText : c.amberText),
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ),
          IconButton(
            tooltip: '刷新',
            onPressed: () {
              ref.read(fleetProvider.notifier).refresh();
              ref.invalidate(farmsProvider);
              ref.invalidate(fleetHistoryProvider((
                farmId: activeFarm?.id,
                coin: activeCoin?.coin,
                hours: _hours,
              )));
            },
            icon: Icon(Icons.refresh_rounded, size: 20, color: c.text2),
          ),
        ],
      ),
      body: fleetState.isLoading
          ? const Center(child: CircularProgressIndicator())
          : fleetState.error != null
              ? EmptyHint(
                  '连接主控失败：${fleetState.error}',
                  icon: Icons.cloud_off_outlined,
                )
              : RefreshIndicator(
                  onRefresh: () async {
                    await ref.read(fleetProvider.notifier).refresh();
                    ref.invalidate(fleetHistoryProvider((
                      farmId: activeFarm?.id,
                      coin: activeCoin?.coin,
                      hours: _hours,
                    )));
                  },
                  child: AdaptiveWidthFrame(
                    child: ListView(
                      physics: OasisMotion.scrollPhysics,
                      padding: EdgeInsets.fromLTRB(
                        16,
                        8,
                        16,
                        OasisResponsive.bottomScrollPadding(context),
                      ),
                      children: [
                        _HeroCard(
                          summary: s,
                          price: price,
                          coins: coins,
                          activeCoin: activeCoin,
                          hours: _hours,
                          hist: hist,
                          histLoading: histAsync.isLoading && hist == null,
                          scrubIdx: _scrubIdx,
                          onSelectCoin: (coin) => setState(() {
                            _selectedCoin = coin;
                            _scrubIdx = null;
                          }),
                          onSelectHours: (h) => setState(() {
                            _hours = h;
                            _scrubIdx = null;
                          }),
                          onScrub: (idx) => setState(() => _scrubIdx = idx),
                          onTapOnline: () => widget.onOpenTab(1),
                          onTapCost: readOnly
                              ? null
                              : () => showFarmEnrollSheet(context, ref),
                        ),
                        if (attention.isNotEmpty) ...[
                          const SizedBox(height: 12),
                          _AlertBanner(
                            offlineCount: s.offlineRigs,
                            issueCount: s.issueRigs,
                            onTap: () => widget.onOpenTab(1),
                          ),
                        ],
                        const SizedBox(height: 14),
                        _ClusterHealthCard(
                          summary: s,
                          price: price,
                          hist: hist,
                          hours: _hours,
                          activeCoin: activeCoin,
                          onSelectCoin: (coin) => setState(() {
                            _selectedCoin = coin;
                            _scrubIdx = null;
                          }),
                        ),
                        const SizedBox(height: 14),
                        if (readOnly)
                          NoticeBox(
                            '当前为只读账号，仅支持查看实时监控与历史状态，远程控制与配置已隐藏。',
                            fg: c.blueText,
                            bg: c.blueBg,
                            border: c.border,
                            icon: Icons.visibility_outlined,
                          )
                        else
                          Row(
                            children: [
                              Expanded(
                                child: _QuietActionTile(
                                  label: '批量操作',
                                  onTap: () => widget.onOpenTab(1),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: _QuietActionTile(
                                  label: '应用飞行表',
                                  onTap: () => widget.onOpenTab(2),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: _QuietActionTile(
                                  label: '任务进度',
                                  onTap: () =>
                                      pushOasisPage(context, const JobsPage()),
                                ),
                              ),
                            ],
                          ),
                      ],
                    ),
                  ),
                ),
    );
  }
}

class _HeroCard extends StatelessWidget {
  const _HeroCard({
    required this.summary,
    required this.price,
    required this.coins,
    required this.activeCoin,
    required this.hours,
    required this.hist,
    required this.histLoading,
    required this.scrubIdx,
    required this.onSelectCoin,
    required this.onSelectHours,
    required this.onScrub,
    required this.onTapOnline,
    this.onTapCost,
  });

  final FarmSummary summary;
  final double price;
  final List<FarmRateCard> coins;
  final FarmRateCard? activeCoin;
  final int hours;
  final FleetHistoryModel? hist;
  final bool histLoading;
  final int? scrubIdx;
  final ValueChanged<String> onSelectCoin;
  final ValueChanged<int> onSelectHours;
  final ValueChanged<int?> onScrub;
  final VoidCallback onTapOnline;
  final VoidCallback? onTapCost;

  static (String, String) _splitRate(double hs) {
    if (hs >= 1e12) return ((hs / 1e12).toStringAsFixed(2), 'TH/s');
    if (hs >= 1e9) return ((hs / 1e9).toStringAsFixed(2), 'GH/s');
    if (hs >= 1e6) return ((hs / 1e6).toStringAsFixed(2), 'MH/s');
    if (hs >= 1e3) return ((hs / 1e3).toStringAsFixed(2), 'KH/s');
    return (hs.toStringAsFixed(1), 'H/s');
  }

  String _rangeLabel(int h) => switch (h) {
        1 => '1H',
        6 => '6H',
        24 => '24H',
        168 => '7D',
        _ => '${h}H',
      };

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final pts = hist?.points ?? const <FleetHistoryPoint>[];
    final ys = pts.map((p) => p.hs).toList(growable: false);

    final activePt = (scrubIdx != null && scrubIdx! < pts.length)
        ? pts[scrubIdx!]
        : null;
    final displayHS = activePt?.hs ?? activeCoin?.hs ?? hist?.currentHs;
    final parts = displayHS != null && displayHS > 0
        ? _splitRate(displayHS)
        : (summary.totalGpus > 0
            ? ('${summary.totalGpus}', 'GPU')
            : ('—', 'KH/s'));

    final delta = hist?.deltaPct ?? 0;
    final hasDelta = pts.length >= 2 && pts.first.hs > 0;
    final isUp = delta >= 0;

    return OasisPanel(
      padding: EdgeInsets.zero,
      radius: 20,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(18, 16, 18, 8),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                if (coins.length > 1) ...[
                  DecoratedBox(
                    decoration: BoxDecoration(
                      color: c.surface2,
                      borderRadius: BorderRadius.circular(999),
                    ),
                    child: Padding(
                      padding: const EdgeInsets.all(3),
                      child: Row(
                        children: [
                          for (final card in coins.take(3))
                            Expanded(
                              child: GestureDetector(
                                onTap: () => onSelectCoin(card.coin),
                                child: AnimatedContainer(
                                  duration: const Duration(milliseconds: 160),
                                  padding:
                                      const EdgeInsets.symmetric(vertical: 6),
                                  decoration: BoxDecoration(
                                    color: activeCoin?.coin == card.coin
                                        ? c.text
                                        : Colors.transparent,
                                    borderRadius: BorderRadius.circular(999),
                                  ),
                                  child: Row(
                                    mainAxisAlignment: MainAxisAlignment.center,
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      OasisCoinIcon(
                                        symbol: card.coin,
                                        size: 13,
                                      ),
                                      const SizedBox(width: 5),
                                      Text(
                                        card.coin,
                                        textAlign: TextAlign.center,
                                        style: TextStyle(
                                          fontSize: 12,
                                          fontWeight: FontWeight.w600,
                                          color: activeCoin?.coin == card.coin
                                              ? c.bg
                                              : c.muted,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 14),
                ] else ...[
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (activeCoin != null) ...[
                        OasisCoinIcon(symbol: activeCoin!.coin, size: 15),
                        const SizedBox(width: 6),
                      ],
                      Flexible(
                        child: Text(
                          activeCoin == null
                              ? '全矿场总算力'
                              : '总算力 · ${activeCoin!.coin}${activeCoin!.algorithm.isEmpty ? '' : ' (${activeCoin!.algorithm})'}',
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w500,
                            letterSpacing: 0.2,
                            color: c.muted,
                          ),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 6),
                ],
                Row(
                  crossAxisAlignment: CrossAxisAlignment.baseline,
                  textBaseline: TextBaseline.alphabetic,
                  children: [
                    Flexible(
                      child: FittedBox(
                        fit: BoxFit.scaleDown,
                        alignment: Alignment.centerLeft,
                        child: Text(
                          parts.$1,
                          style: OasisTheme.tabularStyle.copyWith(
                            fontSize: 38,
                            fontWeight: FontWeight.w600,
                            letterSpacing: -1.4,
                            height: 1.05,
                            color: c.text,
                          ),
                        ),
                      ),
                    ),
                    const SizedBox(width: 6),
                    Text(
                      parts.$2,
                      style: TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w500,
                        color: c.muted,
                      ),
                    ),
                    const Spacer(),
                    if (activePt != null)
                      Text(
                        '${formatClock(activePt.at.toIso8601String())} · ${activePt.rigs}台',
                        style: OasisTheme.tabularStyle.copyWith(
                          fontSize: 12,
                          color: c.muted,
                        ),
                      )
                    else if (hasDelta)
                      StatusTag(
                        '${isUp ? '+' : ''}${delta.toStringAsFixed(1)}% ${_rangeLabel(hours)}',
                        fg: isUp ? c.okText : c.badText,
                        bg: isUp ? c.okBg : c.badBg,
                      ),
                  ],
                ),
                const SizedBox(height: 14),
                SizedBox(
                  height: 112,
                  child: ys.length >= 2
                      ? OasisLineChart(
                          ys: ys,
                          color: c.accent,
                          height: 112,
                          activeIndex: scrubIdx,
                          onScrubIndexChanged: onScrub,
                        )
                      : Center(
                          child: Text(
                            histLoading ? '正在加载历史曲线…' : '暂无足够历史采样，后台持续聚合中',
                            style: TextStyle(fontSize: 12, color: c.muted),
                          ),
                        ),
                ),
                const SizedBox(height: 10),
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceAround,
                  children: [
                    for (final h in const [1, 6, 24, 168])
                      GestureDetector(
                        behavior: HitTestBehavior.opaque,
                        onTap: () => onSelectHours(h),
                        child: Padding(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 10,
                            vertical: 4,
                          ),
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Text(
                                _rangeLabel(h),
                                style: OasisTheme.tabularStyle.copyWith(
                                  fontSize: 12,
                                  fontWeight: hours == h
                                      ? FontWeight.w700
                                      : FontWeight.w500,
                                  color: hours == h ? c.text : c.muted,
                                ),
                              ),
                              const SizedBox(height: 4),
                              Container(
                                width: 18,
                                height: 2,
                                decoration: BoxDecoration(
                                  color: hours == h
                                      ? c.text
                                      : Colors.transparent,
                                  borderRadius: BorderRadius.circular(1),
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                  ],
                ),
              ],
            ),
          ),
          Divider(height: 1, color: c.divider),
          IntrinsicHeight(
            child: Row(
              children: [
                Expanded(
                  child: InkWell(
                    onTap: onTapOnline,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        vertical: 13,
                        horizontal: 8,
                      ),
                      child: Column(
                        children: [
                          Text(
                            '${summary.onlineRigs}/${summary.totalRigs} 在线',
                            style: OasisTheme.tabularStyle.copyWith(
                              fontSize: 13.5,
                              fontWeight: FontWeight.w600,
                              color: summary.offlineRigs > 0
                                  ? c.badText
                                  : c.text,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                VerticalDivider(width: 1, thickness: 0.6, color: c.divider),
                Expanded(
                  child: Padding(
                    padding: const EdgeInsets.symmetric(
                      vertical: 13,
                      horizontal: 8,
                    ),
                    child: Column(
                      children: [
                        Text(
                          summary.hasPower
                              ? '${(summary.totalPowerW / 1000).toStringAsFixed(2)} kW'
                              : '—',
                          style: OasisTheme.tabularStyle.copyWith(
                            fontSize: 13.5,
                            fontWeight: FontWeight.w600,
                            color: c.text,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
                VerticalDivider(width: 1, thickness: 0.6, color: c.divider),
                Expanded(
                  child: InkWell(
                    onTap: onTapCost,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        vertical: 13,
                        horizontal: 8,
                      ),
                      child: Column(
                        children: [
                          Text(
                            summary.dailyCostCny == null
                                ? '—'
                                : '¥${summary.dailyCostCny!.toStringAsFixed(1)}/日',
                            style: OasisTheme.tabularStyle.copyWith(
                              fontSize: 13.5,
                              fontWeight: FontWeight.w600,
                              color: c.text,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _AlertBanner extends StatelessWidget {
  const _AlertBanner({
    required this.offlineCount,
    required this.issueCount,
    required this.onTap,
  });

  final int offlineCount;
  final int issueCount;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final severe = offlineCount > 0;
    final fg = severe ? c.badText : c.amberText;
    final bg = severe ? c.badBg : c.amberBg;
    final text = offlineCount > 0
        ? '$offlineCount 台离线 · 共 $issueCount 台需要处理'
        : '$issueCount 台矿机存在异常告警';

    return OasisPanel(
      onTap: onTap,
      color: bg,
      borderColor: (severe ? c.bad : c.amber).withValues(alpha: 0.28),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      child: Row(
        children: [
          StatusDot(severe ? c.bad : c.amber, size: 7),
          const SizedBox(width: 10),
          Expanded(
            child: Text(
              text,
              style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w600,
                color: fg,
              ),
            ),
          ),
          Text(
            '查看',
            style: TextStyle(fontSize: 12.5, color: fg, fontWeight: FontWeight.w500),
          ),
          Icon(Icons.chevron_right_rounded, size: 17, color: fg),
        ],
      ),
    );
  }
}

class _ClusterHealthCard extends StatelessWidget {
  const _ClusterHealthCard({
    required this.summary,
    required this.price,
    required this.hist,
    required this.hours,
    required this.activeCoin,
    required this.onSelectCoin,
  });

  final FarmSummary summary;
  final double price;
  final FleetHistoryModel? hist;
  final int hours;
  final FarmRateCard? activeCoin;
  final ValueChanged<String> onSelectCoin;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final s = summary;
    final hasMultiCoins = s.rateCards.length > 1;
    final hasGpu = s.totalGpus > 0;

    final tempText = (hasGpu && s.minCpuTempC != null && s.maxGpuTempC != null)
        ? '${s.avgCpuTempC!.round()}° / ${s.maxGpuTempC!.round()}°C'
        : (s.minTempC != null && s.maxTempC != null
            ? '${s.minTempC!.round()}° – ${s.maxTempC!.round()}°C'
            : '—');
    final maxTemp = s.maxTempC ?? 0;
    final tempProgress = (maxTemp / 95.0).clamp(0.0, 1.0);
    final tempBarColor =
        maxTemp >= 85 ? c.bad : (maxTemp >= 75 ? c.amber : c.accent);

    final monthlyCost = s.dailyCostCny == null ? null : s.dailyCostCny! * 30.0;
    final peakAvgText = (hist != null && hist!.maxHs > 0)
        ? '${formatHashrate(hist!.maxHs)} / ${formatHashrate(hist!.avgHs)}'
        : '—';

    return OasisPanel(
      padding: EdgeInsets.zero,
      radius: 18,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 14, 16, 10),
            child: Text(
              hasMultiCoins ? '算法与健康' : '集群健康',
              style: TextStyle(
                fontSize: 15,
                fontWeight: FontWeight.w600,
                color: c.text,
              ),
            ),
          ),
          if (hasMultiCoins)
            for (final r in s.rateCards)
              _SummaryRow(
                label: '${r.coin}${r.algorithm.isEmpty ? '' : ' · ${r.algorithm}'} (${r.rigs} 台)',
                value: formatHashrate(r.hs),
                valueColor: activeCoin?.coin == r.coin ? c.rate : c.text,
                onTap: () => onSelectCoin(r.coin),
              )
          else
            _SummaryRow(
              label: '${hours == 168 ? '7D' : '${hours}H'} 峰值 / 均值',
              value: peakAvgText,
            ),
          _SummaryRow(
            label: hasGpu ? '温度（CPU 均 / GPU 峰）' : '温度区间',
            value: tempText,
            trailingBar: maxTemp > 0
                ? SizedBox(
                    width: 36,
                    height: 4,
                    child: ClipRRect(
                      borderRadius: BorderRadius.circular(2),
                      child: LinearProgressIndicator(
                        value: tempProgress,
                        backgroundColor: c.surface2,
                        color: tempBarColor,
                      ),
                    ),
                  )
                : null,
          ),
          _SummaryRow(
            label: '月度电费估算',
            value: monthlyCost == null
                ? '—'
                : '¥${monthlyCost.toStringAsFixed(0)} · ${price.toStringAsFixed(2)}/度',
          ),
          _SummaryRow(
            label: '基础设施',
            value: hasGpu
                ? 'BMC ${s.bmcOnlineCount}/${s.totalRigs} · ${s.totalGpus} GPU'
                : 'BMC ${s.bmcOnlineCount}/${s.totalRigs} · ${s.runningInstances} 实例',
            showDivider: false,
          ),
        ],
      ),
    );
  }
}

class _SummaryRow extends StatelessWidget {
  const _SummaryRow({
    required this.label,
    required this.value,
    this.valueColor,
    this.trailingBar,
    this.showDivider = true,
    this.onTap,
  });

  final String label;
  final String value;
  final Color? valueColor;
  final Widget? trailingBar;
  final bool showDivider;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final content = Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
      child: Row(
        children: [
          Flexible(
            flex: 5,
            fit: FlexFit.tight,
            child: Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 13.5, color: c.muted),
            ),
          ),
          const SizedBox(width: 8),
          Flexible(
            flex: 5,
            child: Row(
              mainAxisSize: MainAxisSize.min,
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                Flexible(
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    alignment: Alignment.centerRight,
                    child: Text(
                      value,
                      style: OasisTheme.tabularStyle.copyWith(
                        fontSize: 13.5,
                        fontWeight: FontWeight.w600,
                        color: valueColor ?? c.text,
                      ),
                    ),
                  ),
                ),
                if (trailingBar != null) ...[
                  const SizedBox(width: 8),
                  trailingBar!,
                ],
              ],
            ),
          ),
        ],
      ),
    );

    return DecoratedBox(
      decoration: BoxDecoration(
        border: showDivider
            ? Border(bottom: BorderSide(color: c.divider, width: 0.6))
            : null,
      ),
      child: onTap == null
          ? content
          : InkWell(onTap: onTap, child: content),
    );
  }
}

class _QuietActionTile extends StatelessWidget {
  const _QuietActionTile({
    required this.label,
    required this.onTap,
  });

  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisPanel(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 11),
      radius: 12,
      onTap: onTap,
      child: SizedBox(
        width: double.infinity,
        child: Text(
          label,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          textAlign: TextAlign.center,
          style: TextStyle(
            fontSize: 13,
            fontWeight: FontWeight.w500,
            color: c.text2,
          ),
        ),
      ),
    );
  }
}
