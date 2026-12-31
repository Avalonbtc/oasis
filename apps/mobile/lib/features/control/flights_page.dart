import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollCacheExtent;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/providers.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../fleet/batch_sheet.dart';
import '../settings/more_page.dart';

class FlightsPage extends ConsumerWidget {
  const FlightsPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final sheetsAsync = ref.watch(flightSheetsProvider);
    final wallets =
        ref.watch(walletsProvider).valueOrNull ?? const <WalletModel>[];
    final walletById = {for (final w in wallets) w.id: w};
    final inUse = ref.watch(flightSheetUsageProvider);
    final readOnly = ref.watch(isReadOnlyProvider);

    return Scaffold(
      appBar: AppBar(
        title: const Text('飞行表'),
        actions: [
          IconButton(
            tooltip: '钱包',
            onPressed: () => pushOasisPage(context, const WalletsPage()),
            icon: const Icon(Icons.account_balance_wallet_outlined),
          ),
          IconButton(
            tooltip: '刷新',
            onPressed: () {
              ref.invalidate(flightSheetsProvider);
              ref.invalidate(walletsProvider);
            },
            icon: const Icon(Icons.refresh_rounded),
          ),
        ],
      ),
      body: sheetsAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) =>
            EmptyHint('读取飞行表失败：$e', icon: Icons.cloud_off_outlined),
        data: (sheets) {
          if (sheets.isEmpty) {
            return const EmptyHint(
              '还没有飞行表\n请在 Web 管理端创建飞行表后下拉刷新。',
              icon: Icons.rocket_launch_outlined,
            );
          }
          final bottomPad = OasisResponsive.bottomScrollPadding(context);
          Widget buildSheetCard(FlightSheetModel s) {
            final firstWallet =
                s.tasks.isEmpty ? null : walletById[s.tasks.first.walletId];
            final badge = firstWallet?.coinSymbol.isNotEmpty == true
                ? firstWallet!.coinSymbol
                : (s.tasks.isNotEmpty && s.tasks.first.algorithm.isNotEmpty
                    ? s.tasks.first.algorithm.substring(
                        0, s.tasks.first.algorithm.length.clamp(1, 3))
                    : 'FS');
            final count = inUse[s.id] ?? 0;

            return OasisPanel(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      DecoratedBox(
                        decoration: BoxDecoration(
                          color: c.accent.withValues(alpha: 0.14),
                          borderRadius: BorderRadius.circular(10),
                        ),
                        child: SizedBox.square(
                          dimension: 38,
                          child: Center(
                            child: Text(
                              badge.toUpperCase(),
                              maxLines: 1,
                              overflow: TextOverflow.clip,
                              style: OasisTheme.monoStyle.copyWith(
                                color: c.rate,
                                fontWeight: FontWeight.w700,
                                fontSize: 11,
                              ),
                            ),
                          ),
                        ),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              s.name,
                              style: const TextStyle(
                                fontSize: 15,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                            const SizedBox(height: 2),
                            Text(
                              'v${s.version} · ${count == 0 ? '未使用' : '$count 台在用'}',
                              style: TextStyle(fontSize: 12, color: c.muted),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  for (final t in s.tasks) ...[
                    _SheetLine('实例', t.instance),
                    _SheetLine(
                      '钱包',
                      walletById[t.walletId]?.name ?? '—',
                    ),
                    _SheetLine(
                      '矿池',
                      t.poolUrls.isEmpty ? '—' : t.poolUrls.join('\n'),
                      mono: true,
                    ),
                    _SheetLine(
                      '软件',
                      '${t.minerName}${t.algorithm.isEmpty ? '' : ' · ${t.algorithm}'}',
                    ),
                  ],
                  const SizedBox(height: 12),
                  SizedBox(
                    width: double.infinity,
                    child: FilledButton(
                      onPressed: readOnly
                          ? null
                          : () async {
                              final rows = ref.read(derivedFleetProvider);
                              final picked = await pickMachinesSheet(
                                context,
                                rows,
                                title: '应用「${s.name}」到',
                                actionLabel: (n) => '应用到 $n 台（矿工会重启）',
                              );
                              if (picked == null ||
                                  picked.isEmpty ||
                                  !context.mounted) {
                                return;
                              }
                              await dispatchOasisJob(
                                context,
                                ref,
                                kind: 'apply',
                                action: {'sheet_id': s.id},
                                targets: picked,
                                successLabel:
                                    '已提交：应用「${s.name}」· ${picked.length} 台',
                              );
                            },
                      child: Text(readOnly ? '只读账号无法下发飞行表' : '应用到矿机'),
                    ),
                  ),
                ],
              ),
            );
          }

          return RefreshIndicator(
            onRefresh: () async {
              ref.invalidate(flightSheetsProvider);
              await ref.read(flightSheetsProvider.future);
            },
            child: AdaptiveWidthFrame(
              child: LayoutBuilder(
                builder: (_, constraints) {
                  final twoCol =
                      OasisResponsive.cardColumns(constraints.maxWidth) == 2;
                  if (twoCol) {
                    return ListView.separated(
                      physics: OasisMotion.scrollPhysics,
                      scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                      padding: EdgeInsets.fromLTRB(16, 16, 16, bottomPad),
                      itemCount: (sheets.length + 1) ~/ 2,
                      separatorBuilder: (_, __) => const SizedBox(height: 12),
                      itemBuilder: (_, rowIdx) {
                        final i = rowIdx * 2;
                        return Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Expanded(child: buildSheetCard(sheets[i])),
                            const SizedBox(width: 12),
                            Expanded(
                              child: i + 1 < sheets.length
                                  ? buildSheetCard(sheets[i + 1])
                                  : const SizedBox.shrink(),
                            ),
                          ],
                        );
                      },
                    );
                  }
                  return ListView.separated(
                    physics: OasisMotion.scrollPhysics,
                    scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                    padding: EdgeInsets.fromLTRB(16, 16, 16, bottomPad),
                    itemCount: sheets.length,
                    separatorBuilder: (_, __) => const SizedBox(height: 12),
                    itemBuilder: (_, i) => buildSheetCard(sheets[i]),
                  );
                },
              ),
            ),
          );
        },
      ),
    );
  }
}

class _SheetLine extends StatelessWidget {
  const _SheetLine(this.label, this.value, {this.mono = false});
  final String label;
  final String value;
  final bool mono;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 2),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 48,
            child: Text(
              label,
              style: TextStyle(fontSize: 12, color: c.muted, height: 1.6),
            ),
          ),
          Expanded(
            child: Text(
              value,
              style: (mono ? OasisTheme.monoStyle : const TextStyle()).copyWith(
                fontSize: 12,
                color: c.text2,
                height: 1.6,
              ),
            ),
          ),
        ],
      ),
    );
  }
}
