import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollCacheExtent;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../machine/machine_detail_page.dart';
import '../settings/more_page.dart';
import 'batch_sheet.dart';
import 'fleet_model.dart';

class OverviewPage extends ConsumerWidget {
  const OverviewPage({super.key, required this.onOpenTab});
  final void Function(int tab) onOpenTab;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final fleetState = ref.watch(fleetProvider.select(
      (a) => (isLoading: a.isLoading && !a.hasValue, error: a.hasValue ? null : a.error),
    ));
    final summaryData = ref.watch(farmSummaryProvider);
    final activeFarm = summaryData.activeFarm;
    final price = summaryData.price;
    final readOnly = ref.watch(isReadOnlyProvider);

    return Scaffold(
      appBar: AppBar(
        title: GlassPill(
          onTap: readOnly ? null : () => showFarmEnrollSheet(context, ref),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              const OasisBrandMark(size: 20),
              const SizedBox(width: 7),
              Flexible(
                child: Text(
                  activeFarm?.name ?? '矿场总览',
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 15,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
              if (readOnly) ...[
                const SizedBox(width: 6),
                StatusTag('只读', fg: c.blueText, bg: c.blueBg),
              ] else
                Icon(Icons.arrow_drop_down_rounded, size: 19, color: c.muted),
            ],
          ),
        ),
        actions: [
          IconButton(
            tooltip: '刷新',
            onPressed: () {
              ref.read(fleetProvider.notifier).refresh();
              ref.invalidate(farmsProvider);
            },
            icon: const Icon(Icons.refresh_rounded),
          ),
          if (!readOnly)
            IconButton(
              tooltip: '切换矿场 / 接入',
              onPressed: () => showFarmEnrollSheet(context, ref),
              icon: const Icon(Icons.add_box_outlined),
            ),
        ],
      ),
      body: fleetState.isLoading
          ? const Center(child: CircularProgressIndicator())
          : fleetState.error != null
              ? EmptyHint('连接主控失败：${fleetState.error}',
                  icon: Icons.cloud_off_outlined)
              : Builder(builder: (_) {
                  final s = summaryData.summary;
                  final attention = summaryData.attention;
                  final mainRate =
                      s.rateCards.isEmpty ? null : s.rateCards.first;
                  final mainParts =
                      mainRate == null ? null : _splitRate(mainRate.hs);

                  return RefreshIndicator(
            onRefresh: () => ref.read(fleetProvider.notifier).refresh(),
            child: LayoutBuilder(
              builder: (_, constraints) {
                final wide = OasisResponsive.kpiColumns(constraints.maxWidth) == 4;
                final bottomPad = OasisResponsive.bottomScrollPadding(context);
                final tileMachines = _StatTile(
                  label: '矿机',
                  value: '${s.totalRigs}',
                  unit: '台',
                  onTap: () => onOpenTab(1),
                  footer: Text.rich(
                    TextSpan(
                      children: [
                        TextSpan(
                            text: '在线 ${s.onlineRigs}  ',
                            style: TextStyle(color: c.okText)),
                        TextSpan(
                            text: '离线 ${s.offlineRigs}  ',
                            style: TextStyle(color: c.badText)),
                        if (s.issueRigs > 0)
                          TextSpan(
                              text: '问题 ${s.issueRigs}',
                              style: TextStyle(color: c.amberText)),
                      ],
                    ),
                    style: const TextStyle(fontSize: 12),
                  ),
                );
                final tileRate = _StatTile(
                  label: mainRate == null
                      ? '显卡 / 算力'
                      : '${mainRate.coin}${mainRate.algorithm.isEmpty ? '' : ' · ${mainRate.algorithm}'}',
                  value: mainParts != null ? mainParts.$1 : '${s.totalGpus}',
                  unit: mainParts != null ? mainParts.$2 : 'GPU',
                  valueColor: mainParts != null ? c.rate : null,
                  footer: Text(
                    mainRate == null
                        ? (s.totalThreads > 0
                            ? '共 ${s.totalThreads} 线程 · 暂无算力'
                            : '没有矿工在出算力')
                        : '${mainRate.rigs} 台出算力 · ${s.totalGpus} 卡',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: c.muted),
                  ),
                );
                final tilePower = _StatTile(
                  label: '总功耗',
                  value: s.hasPower
                      ? (s.totalPowerW / 1000).toStringAsFixed(2)
                      : '—',
                  unit: 'kW',
                  footer: Text(
                    s.bmcOnlineCount > 0
                        ? 'BMC 在线 ${s.bmcOnlineCount} 台'
                        : '${s.totalPowerW.round()} W 实时估算',
                    style: TextStyle(fontSize: 12, color: c.muted),
                  ),
                );
                final tileCost = _StatTile(
                  label: '预估电费',
                  value: s.dailyCostCny == null
                      ? '—'
                      : '¥${s.dailyCostCny!.toStringAsFixed(1)}',
                  unit: '/日',
                  onTap: readOnly ? null : () => showFarmEnrollSheet(context, ref),
                  footer: Text(
                    '${price.toStringAsFixed(2)} 元/度',
                    style: TextStyle(fontSize: 12, color: c.muted),
                  ),
                );

                return AdaptiveWidthFrame(
                  child: ListView(
                    physics: OasisMotion.scrollPhysics,
                    scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                    padding: EdgeInsets.fromLTRB(16, 4, 16, bottomPad),
                    children: [
                      if (wide)
                        Row(
                          children: [
                            Expanded(child: tileMachines),
                            const SizedBox(width: 10),
                            Expanded(child: tileRate),
                            const SizedBox(width: 10),
                            Expanded(child: tilePower),
                            const SizedBox(width: 10),
                            Expanded(child: tileCost),
                          ],
                        )
                      else ...[
                        Row(
                          children: [
                            Expanded(child: tileMachines),
                            const SizedBox(width: 10),
                            Expanded(child: tileRate),
                          ],
                        ),
                        const SizedBox(height: 10),
                        Row(
                          children: [
                            Expanded(child: tilePower),
                            const SizedBox(width: 10),
                            Expanded(child: tileCost),
                          ],
                        ),
                      ],
                if (s.rateCards.length > 1) ...[
                  const SizedBox(height: 10),
                  OasisPanel(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 6,
                    ),
                    child: Column(
                      children: [
                        for (final r in s.rateCards.skip(1))
                          KeyValueRow(
                            '${r.coin} ${r.algorithm}',
                            '${formatHashrate(r.hs)} · ${r.rigs} 台',
                            valueStyle: OasisTheme.monoStyle
                                .copyWith(fontSize: 13, color: c.rate),
                          ),
                      ],
                    ),
                  ),
                ],
                const SizedBox(height: 10),
                OasisPanel(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          const Expanded(
                            child: Text(
                              '实时算力',
                              style: TextStyle(fontWeight: FontWeight.w600),
                            ),
                          ),
                          Text(
                            '本次打开以来 · SSE 实时',
                            style: TextStyle(fontSize: 12, color: c.muted),
                          ),
                        ],
                      ),
                      const SizedBox(height: 10),
                      Consumer(
                        builder: (_, chartRef, __) {
                          final recent = chartRef.watch(recentHashrateProvider);
                          if (recent.length < 2) {
                            return SizedBox(
                              height: 64,
                              child: Center(
                                child: Text(
                                  recent.isEmpty || recent.last == 0
                                      ? '等待矿工上报算力…'
                                      : '收集中…',
                                  style:
                                      TextStyle(color: c.muted, fontSize: 12),
                                ),
                              ),
                            );
                          }
                          return OasisLineChart(
                            ys: recent,
                            color: c.accent,
                            height: 64,
                          );
                        },
                      ),
                    ],
                  ),
                ),
                SectionLabel(
                  '需要处理',
                  trailing: TextButton(
                    onPressed: () => onOpenTab(3),
                    child: const Text('全部通知'),
                  ),
                ),
                if (attention.isEmpty)
                  OasisPanel(
                    child: Row(
                      children: [
                        Icon(Icons.check_circle_outline,
                            color: c.okText, size: 20),
                        const SizedBox(width: 10),
                        const Text('没有需要处理的矿机'),
                      ],
                    ),
                  )
                else
                  OasisPanel(
                    padding: const EdgeInsets.symmetric(horizontal: 4),
                    child: Column(
                      children: [
                        for (final r in attention.take(6)) _IssueTile(r),
                      ],
                    ),
                  ),
                const SizedBox(height: 14),
                if (readOnly)
                  NoticeBox(
                    '当前为只读账号，仅支持查看实时监控与历史状态，远程控制与配置已隐藏。',
                    fg: c.blueText,
                    bg: c.blueBg,
                    border: c.isDark ? const Color(0xFF26405C) : c.blue,
                    icon: Icons.visibility_outlined,
                  )
                else
                  Row(
                    children: [
                      Expanded(
                        child: _QuickTile(
                          icon: Icons.checklist_rounded,
                          label: '批量操作',
                          onTap: () => onOpenTab(1),
                        ),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: _QuickTile(
                          icon: Icons.rocket_launch_outlined,
                          label: '应用飞行表',
                          onTap: () => onOpenTab(2),
                        ),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: _QuickTile(
                          icon: Icons.task_alt_rounded,
                          label: '任务进度',
                          onTap: () => pushOasisPage(context, const JobsPage()),
                        ),
                      ),
                    ],
                  ),
                ],
                  ),
                );
              },
            ),
          );
        },
      ),
    );
  }

  static (String, String) _splitRate(double hs) {
    if (hs >= 1e12) return ((hs / 1e12).toStringAsFixed(2), 'TH/s');
    if (hs >= 1e9) return ((hs / 1e9).toStringAsFixed(2), 'GH/s');
    if (hs >= 1e6) return ((hs / 1e6).toStringAsFixed(2), 'MH/s');
    if (hs >= 1e3) return ((hs / 1e3).toStringAsFixed(2), 'KH/s');
    return (hs.toStringAsFixed(1), 'H/s');
  }
}

class _StatTile extends StatelessWidget {
  const _StatTile({
    required this.label,
    required this.value,
    required this.unit,
    required this.footer,
    this.onTap,
    this.valueColor,
  });

  final String label;
  final String value;
  final String unit;
  final Widget footer;
  final VoidCallback? onTap;
  final Color? valueColor;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisPanel(
      onTap: onTap,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(fontSize: 12, color: c.muted),
          ),
          const SizedBox(height: 6),
          FittedBox(
            fit: BoxFit.scaleDown,
            alignment: Alignment.centerLeft,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.baseline,
              textBaseline: TextBaseline.alphabetic,
              children: [
                Text(
                  value,
                  style: OasisTheme.monoStyle.copyWith(
                    fontSize: 26,
                    fontWeight: FontWeight.w600,
                    color: valueColor ?? c.text,
                  ),
                ),
                const SizedBox(width: 5),
                Text(unit, style: TextStyle(color: c.muted)),
              ],
            ),
          ),
          const SizedBox(height: 6),
          footer,
        ],
      ),
    );
  }
}

class _IssueTile extends StatelessWidget {
  const _IssueTile(this.r);
  final DerivedMachine r;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final look = machineLook(c, r);
    return InkWell(
      borderRadius: BorderRadius.circular(10),
      onTap: () => pushOasisPage(context, MachineDetailPage(machineId: r.id)),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 10),
        child: Row(
          children: [
            StatusTag(look.label, fg: look.fg, bg: look.bg),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(r.name,
                      style: const TextStyle(fontWeight: FontWeight.w600)),
                  const SizedBox(height: 2),
                  Text(
                    r.issues.isEmpty ? '需要检查' : r.issues.first,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12, color: c.muted),
                  ),
                ],
              ),
            ),
            Icon(Icons.chevron_right, color: c.faint),
          ],
        ),
      ),
    );
  }
}

class _QuickTile extends StatelessWidget {
  const _QuickTile({
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisPanel(
      padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 14),
      onTap: onTap,
      child: SizedBox(
        width: double.infinity,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            Icon(icon, color: c.rate, size: 22),
            const SizedBox(height: 6),
            Text(
              label,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w500),
            ),
          ],
        ),
      ),
    );
  }
}
