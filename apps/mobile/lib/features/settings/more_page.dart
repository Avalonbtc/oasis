import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/native_nav_bridge.dart';
import '../../core/providers.dart';
import '../../core/push/background_monitor.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../core/updater/app_updater.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../../widgets/update_sheet.dart';
import '../fleet/batch_sheet.dart';

class MorePage extends ConsumerWidget {
  const MorePage({super.key, required this.onSwitchServer});
  final VoidCallback onSwitchServer;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final server = ref.watch(activeServerProvider);
    final themeMode = ref.watch(themeModeProvider);
    final readOnly = ref.watch(isReadOnlyProvider);

    Widget item(
      IconData icon,
      String label,
      VoidCallback onTap, {
      String? note,
      Color? color,
    }) =>
        ListTile(
          leading: DecoratedBox(
            decoration: BoxDecoration(
              color: c.surface2,
              borderRadius: BorderRadius.circular(8),
            ),
            child: SizedBox.square(
              dimension: 32,
              child: Icon(icon, size: 18, color: color ?? c.rate),
            ),
          ),
          title: Text(label, style: TextStyle(color: color)),
          trailing: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (note != null)
                Text(note, style: TextStyle(fontSize: 12, color: c.muted)),
              Icon(Icons.chevron_right, color: c.faint),
            ],
          ),
          onTap: onTap,
        );

    Widget group(List<Widget> children) => OasisPanel(
          padding: EdgeInsets.zero,
          child: Column(children: children),
        );

    void push(Widget page) => pushOasisPage(context, page);

    return Scaffold(
      appBar: AppBar(title: const Text('更多')),
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: ListView(
          physics: OasisMotion.scrollPhysics,
          padding: EdgeInsets.fromLTRB(
            16,
            16,
            16,
            OasisResponsive.bottomScrollPadding(context),
          ),
          children: [
          OasisPanel(
            child: Row(
              children: [
                const OasisBrandMark(size: 38),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Flexible(
                            child: Text(
                              server?.name ?? 'Oasis 主控',
                              overflow: TextOverflow.ellipsis,
                              style:
                                  const TextStyle(fontWeight: FontWeight.w600),
                            ),
                          ),
                          if (readOnly) ...[
                            const SizedBox(width: 8),
                            StatusTag('只读账号', fg: c.blueText, bg: c.blueBg),
                          ],
                        ],
                      ),
                      const SizedBox(height: 2),
                      Text(
                        server?.baseUrl ?? '未连接',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: OasisTheme.monoStyle
                            .copyWith(fontSize: 12, color: c.muted),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          const SectionLabel('矿场'),
          group([
            item(Icons.task_alt_rounded, '任务队列', () => push(const JobsPage())),
            const Divider(height: 1),
            item(Icons.schedule_rounded, '日程调度',
                () => push(const SchedulesPage())),
            const Divider(height: 1),
            item(Icons.account_balance_wallet_outlined, '钱包',
                () => push(const WalletsPage())),
            const Divider(height: 1),
            item(Icons.speed_rounded, '超频模板',
                () => push(const OcTemplatesPage())),
            if (!readOnly) ...[
              const Divider(height: 1),
              item(Icons.playlist_add_rounded, '切换矿场 / Ubuntu 接入',
                  () => showFarmEnrollSheet(context, ref)),
            ],
          ]),
          const SectionLabel('设置'),
          group([
            if (!readOnly) ...[
              item(Icons.notifications_outlined, '告警规则与静默时段',
                  () => push(const AlertRulesPage())),
              const Divider(height: 1),
            ],
            if (OasisBackgroundMonitor.supported) ...[
              const _BackgroundMonitorTile(),
              const Divider(height: 1),
            ],
            item(Icons.devices_outlined, '已登录设备会话',
                () => push(const DevicesPage())),
            const Divider(height: 1),
            item(
              Icons.brightness_6_outlined,
              '外观主题',
              () {
                final next = switch (themeMode) {
                  ThemeMode.system => ThemeMode.light,
                  ThemeMode.light => ThemeMode.dark,
                  ThemeMode.dark => ThemeMode.system,
                };
                ref.read(themeModeProvider.notifier).setMode(next);
              },
              note: switch (themeMode) {
                ThemeMode.system => '跟随系统',
                ThemeMode.light => '浅色',
                ThemeMode.dark => '深色',
              },
            ),
            const Divider(height: 1),
            item(Icons.swap_horiz_rounded, '切换服务器', onSwitchServer),
            if (AppUpdater.instance.supported) ...[
              const Divider(height: 1),
              const _CheckUpdateTile(),
            ],
            const Divider(height: 1),
            item(Icons.privacy_tip_outlined, '隐私政策与关于',
                () => push(const AboutPrivacyPage())),
          ]),
          const SectionLabel('账户'),
          group([
            item(
              Icons.logout_rounded,
              '退出登录',
              () async {
                final ok = await showOasisConfirm(
                  context,
                  '退出登录？',
                  '退出后将清除本机保存的会话令牌，需要重新登录。',
                  action: '退出',
                  danger: true,
                );
                if (!ok || server == null) return;
                try {
                  await ref.read(oasisApiProvider)?.deviceLogout();
                } catch (_) {}
                await OasisBackgroundMonitor.stop();
                await ref
                    .read(serverListProvider.notifier)
                    .clearTokens(server.id);
                onSwitchServer();
              },
              color: c.badText,
            ),
          ]),
        ],
      ),
      ),
    );
  }
}

class _CheckUpdateTile extends StatefulWidget {
  const _CheckUpdateTile();

  @override
  State<_CheckUpdateTile> createState() => _CheckUpdateTileState();
}

class _CheckUpdateTileState extends State<_CheckUpdateTile> {
  bool _checking = false;
  AppVersionInfo? _local;

  @override
  void initState() {
    super.initState();
    AppUpdater.instance.getLocalVersion().then((v) {
      if (mounted) setState(() => _local = v);
    });
  }

  Future<void> _onTap() async {
    if (_checking) return;
    setState(() => _checking = true);
    try {
      final res = await AppUpdater.instance.checkForUpdate(
        respectIgnored: false,
        throttle: false,
      );
      if (!mounted) return;
      _local = res.localVersion;
      if (res.hasUpdate) {
        await showAppUpdateSheet(
          context,
          info: res.update!,
          localVersion: res.localVersion,
        );
      } else if (res.status == UpdateCheckStatus.failed) {
        showOasisSnack(context, '检查更新失败：${res.error ?? '网络异常'}', isError: true);
      } else {
        showOasisSnack(context, '当前已是最新版本 ${res.localVersion.displayLabel}');
      }
    } finally {
      if (mounted) setState(() => _checking = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return ListTile(
      leading: DecoratedBox(
        decoration: BoxDecoration(
          color: c.surface2,
          borderRadius: BorderRadius.circular(8),
        ),
        child: SizedBox.square(
          dimension: 32,
          child: _checking
              ? Padding(
                  padding: const EdgeInsets.all(7),
                  child: CircularProgressIndicator(strokeWidth: 2, color: c.rate),
                )
              : Icon(Icons.system_update_rounded, size: 18, color: c.rate),
        ),
      ),
      title: const Text('检查更新'),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (_local != null)
            Text(
              _local!.displayLabel,
              style: TextStyle(fontSize: 12, color: c.muted),
            ),
          Icon(Icons.chevron_right, color: c.faint),
        ],
      ),
      onTap: _onTap,
    );
  }
}

(String, Color, Color) _jobStatusLook(OasisColors c, String s) => switch (s) {
      'succeeded' => ('成功', c.okText, c.okBg),
      'queued' => ('排队', c.text2, c.greyBg),
      'running' => ('执行中', c.rate, c.accent.withValues(alpha: 0.14)),
      'cancelled' => ('已取消', c.text2, c.greyBg),
      'unknown' => ('结果不明', c.blueText, c.blueBg),
      'failed' => ('失败', c.badText, c.badBg),
      'reconciling' => ('对账中', c.blueText, c.blueBg),
      'blocked' => ('被阻止', c.badText, c.badBg),
      _ => (s, c.text2, c.greyBg),
    };

const _jobKinds = {
  'apply': '应用飞行表',
  'miner': '矿工操作',
  'power': '电源操作',
  'command': '执行命令',
  'bootstrap': '部署运行层',
  'bios_read': '读取 BIOS',
  'bios_write': '写入 BIOS',
  'gpu_oc': '应用超频',
  'gpu_oc_reset': '恢复默认频率',
  'adopt': '接管矿工',
};

class JobsPage extends ConsumerWidget {
  const JobsPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final jobsAsync = ref.watch(jobsProvider);
    final refreshAction = IconButton(
      tooltip: '刷新',
      onPressed: () => ref.invalidate(jobsProvider),
      icon: const Icon(Icons.refresh_rounded),
    );
    return OasisSubPageScaffold(
      title: const Text('任务队列'),
      actions: (OasisResponsive.usesVerticalNavigation(context) &&
              !NativeNavBridge.instance.enabled)
          ? null
          : [refreshAction],
      railActions: [refreshAction],
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: jobsAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('读取任务失败：$e'),
        data: (jobs) {
          if (jobs.isEmpty) return const EmptyHint('还没有任务');
          return RefreshIndicator(
            onRefresh: () async {
              ref.invalidate(jobsProvider);
              await ref.read(jobsProvider.future);
            },
            child: ListView.separated(
              padding: const EdgeInsets.all(16),
              itemCount: jobs.length,
              separatorBuilder: (_, __) => const SizedBox(height: 10),
              itemBuilder: (_, i) {
                final job = jobs[i];
                final (label, fg, bg) = _jobStatusLook(c, job.status);
                final active =
                    job.status == 'queued' || job.status == 'running';
                return OasisPanel(
                  onTap: () => showOasisBottomSheet<void>(
                    context: context,
                    isScrollControlled: true,
                    builder: (_) => _JobDetailSheet(jobId: job.id),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              _jobKinds[job.kind] ?? job.kind,
                              style:
                                  const TextStyle(fontWeight: FontWeight.w600),
                            ),
                          ),
                          StatusTag(label, fg: fg, bg: bg),
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(
                        '${job.actorName} · ${formatAgo(job.createdAt)}',
                        style: TextStyle(fontSize: 12, color: c.muted),
                      ),
                      if (active) ...[
                        const SizedBox(height: 8),
                        LinearProgressIndicator(
                          minHeight: 4,
                          backgroundColor: c.divider,
                        ),
                        Align(
                          alignment: Alignment.centerRight,
                          child: TextButton(
                            onPressed: () async {
                              final ok = await showOasisConfirm(
                                context,
                                '取消任务？',
                                '将尽量停止尚未完成的矿机操作。',
                                action: '取消任务',
                                danger: true,
                              );
                              if (!ok) return;
                              final api = ref.read(oasisApiProvider);
                              if (api == null) return;
                              try {
                                await api.cancelJob(job.id);
                                if (!context.mounted) return;
                                ref.invalidate(jobsProvider);
                              } catch (e) {
                                if (context.mounted) {
                                  showOasisSnack(context, '取消失败：$e',
                                      isError: true);
                                }
                              }
                            },
                            child: Text('取消',
                                style: TextStyle(color: c.badText)),
                          ),
                        ),
                      ],
                    ],
                  ),
                );
              },
            ),
          );
        },
      ),
      ),
    );
  }
}

class _JobDetailSheet extends ConsumerWidget {
  const _JobDetailSheet({required this.jobId});
  final String jobId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final jobAsync = ref.watch(jobDetailProvider(jobId));
    return GlassBottomSheetShell(
      maxHeightFraction: 0.65,
      child: jobAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('加载失败：$e'),
        data: (job) {
          if (job == null) return const EmptyHint('任务不存在');
          return ListView(
              padding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
              children: [
                Text(
                  _jobKinds[job.kind] ?? job.kind,
                  style: const TextStyle(
                      fontSize: 16, fontWeight: FontWeight.w600),
                ),
                const SizedBox(height: 8),
                for (final t in job.targets)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Expanded(
                              child: Text(t.machineName,
                                  style: const TextStyle(
                                      fontWeight: FontWeight.w600)),
                            ),
                            Builder(builder: (_) {
                              final (l, fg, bg) = _jobStatusLook(c, t.status);
                              return StatusTag(l, fg: fg, bg: bg);
                            }),
                          ],
                        ),
                        if (t.error.isNotEmpty || t.output.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(top: 4),
                            child: Text(
                              t.error.isNotEmpty ? t.error : t.output,
                              maxLines: 8,
                              overflow: TextOverflow.ellipsis,
                              style: OasisTheme.monoStyle.copyWith(
                                fontSize: 11,
                                color: t.error.isNotEmpty
                                    ? c.badText
                                    : c.muted,
                                height: 1.5,
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
              ],
            );
        },
      ),
    );
  }
}

const String kPrivacyPolicyUrl =
    'https://github.com/Avalonbtc/oasis/blob/main/docs/privacy-policy.md';

/// Opens a Swiss-styled modal bottom sheet to create or edit a wallet.
/// Returns the saved [WalletModel] on success, or `null` if cancelled.
Future<WalletModel?> showWalletEditorSheet(
  BuildContext context,
  WidgetRef ref, {
  WalletModel? existing,
}) {
  return showOasisBottomSheet<WalletModel>(
    context: context,
    builder: (_) => _WalletEditorSheet(existing: existing),
  );
}

class _WalletEditorSheet extends ConsumerStatefulWidget {
  const _WalletEditorSheet({this.existing});
  final WalletModel? existing;

  @override
  ConsumerState<_WalletEditorSheet> createState() => _WalletEditorSheetState();
}

class _WalletEditorSheetState extends ConsumerState<_WalletEditorSheet> {
  late final _nameCtrl =
      TextEditingController(text: widget.existing?.name ?? '');
  late final _coinCtrl =
      TextEditingController(text: widget.existing?.coinSymbol ?? '');
  late final _addrCtrl =
      TextEditingController(text: widget.existing?.address ?? '');
  late final _noteCtrl =
      TextEditingController(text: widget.existing?.note ?? '');
  bool _saving = false;

  @override
  void dispose() {
    _nameCtrl.dispose();
    _coinCtrl.dispose();
    _addrCtrl.dispose();
    _noteCtrl.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final name = _nameCtrl.text.trim();
    final coin = _coinCtrl.text.trim().toUpperCase();
    final addr = _addrCtrl.text.trim();
    final note = _noteCtrl.text.trim();
    if (name.isEmpty || coin.isEmpty || addr.isEmpty) {
      showOasisSnack(context, '请填写名称、币种代码与钱包地址', isError: true);
      return;
    }
    final api = ref.read(oasisApiProvider);
    if (api == null) return;

    setState(() => _saving = true);
    try {
      final existing = widget.existing;
      final WalletModel saved;
      if (existing != null) {
        final nextExtra = Map<String, dynamic>.from(existing.extra);
        if (note.isNotEmpty) {
          nextExtra['notes'] = note;
        } else {
          nextExtra.remove('notes');
        }
        saved = await api.updateWallet(
          existing.id,
          revision: existing.revision,
          name: name,
          coinId: existing.coinId,
          coinSymbol: coin,
          address: addr,
          extra: nextExtra,
        );
      } else {
        saved = await api.createWallet(
          name: name,
          coinSymbol: coin,
          address: addr,
          note: note,
        );
      }
      ref.invalidate(walletsProvider);
      ref.invalidate(flightSheetsProvider);
      if (mounted) {
        showOasisSnack(context, existing != null ? '钱包已更新' : '钱包已创建');
        Navigator.pop(context, saved);
      }
    } catch (e) {
      if (mounted) showOasisSnack(context, '保存失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final existing = widget.existing;
    final viewInsets = MediaQuery.viewInsetsOf(context);
    return Padding(
      padding: EdgeInsets.fromLTRB(20, 12, 20, 20 + viewInsets.bottom),
      child: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              existing != null ? '编辑钱包' : '新建钱包',
              style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600),
            ),
            const SizedBox(height: 14),
            TextField(
              controller: _nameCtrl,
              decoration: const InputDecoration(
                labelText: '钱包名称',
                hintText: '例如：XMR-主力地址',
              ),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _coinCtrl,
              textCapitalization: TextCapitalization.characters,
              style: OasisTheme.monoStyle,
              decoration: const InputDecoration(
                labelText: '币种代码',
                hintText: 'XMR / PRL / RVN',
              ),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _addrCtrl,
              maxLines: 2,
              minLines: 1,
              style: OasisTheme.monoStyle.copyWith(fontSize: 12),
              decoration: const InputDecoration(
                labelText: '矿池收款地址（仅公开地址字符串）',
              ),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: _noteCtrl,
              decoration: const InputDecoration(
                labelText: '备注（可选）',
              ),
            ),
            const SizedBox(height: 18),
            FilledButton(
              onPressed: _saving ? null : _save,
              child: _saving
                  ? const SizedBox.square(
                      dimension: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : Text(existing != null ? '保存修改' : '创建钱包'),
            ),
          ],
        ),
      ),
    );
  }
}

class WalletsPage extends ConsumerWidget {
  const WalletsPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final walletsAsync = ref.watch(walletsProvider);
    final readOnly = ref.watch(isReadOnlyProvider);
    final addAction = IconButton(
      tooltip: '新建钱包',
      onPressed: () => showWalletEditorSheet(context, ref),
      icon: const Icon(Icons.add_rounded),
    );
    final refreshAction = IconButton(
      tooltip: '刷新',
      onPressed: () => ref.invalidate(walletsProvider),
      icon: const Icon(Icons.refresh_rounded),
    );
    final actionList = [
      if (!readOnly) addAction,
      refreshAction,
    ];
    return OasisSubPageScaffold(
      title: const Text('钱包'),
      actions: (OasisResponsive.usesVerticalNavigation(context) &&
              !NativeNavBridge.instance.enabled &&
              Navigator.canPop(context))
          ? null
          : actionList,
      railActions: actionList,
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: walletsAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('读取钱包失败：$e'),
        data: (wallets) {
          if (wallets.isEmpty) {
            return Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const EmptyHint('还没有钱包'),
                  if (!readOnly) ...[
                    const SizedBox(height: 12),
                    FilledButton.icon(
                      onPressed: () => showWalletEditorSheet(context, ref),
                      icon: const Icon(Icons.add_rounded),
                      label: const Text('新建钱包'),
                    ),
                  ],
                ],
              ),
            );
          }
          return ListView.separated(
            padding: const EdgeInsets.all(16),
            itemCount: wallets.length,
            separatorBuilder: (_, __) => const SizedBox(height: 10),
            itemBuilder: (_, i) {
              final w = wallets[i];
              return OasisPanel(
                child: Row(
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
                            w.coinSymbol,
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
                          Text(w.name,
                              style:
                                  const TextStyle(fontWeight: FontWeight.w600)),
                          const SizedBox(height: 2),
                          Text(
                            w.address,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: OasisTheme.monoStyle
                                .copyWith(fontSize: 12, color: c.muted),
                          ),
                          if (w.note.isNotEmpty)
                            Text(
                              w.note,
                              style: TextStyle(fontSize: 12, color: c.muted),
                            ),
                        ],
                      ),
                    ),
                    if (!readOnly)
                      PopupMenuButton<String>(
                        tooltip: '操作',
                        icon: Icon(Icons.more_horiz_rounded, color: c.muted),
                        onSelected: (action) async {
                          if (action == 'edit') {
                            await showWalletEditorSheet(
                              context,
                              ref,
                              existing: w,
                            );
                          } else if (action == 'delete') {
                            final ok = await showOasisConfirm(
                              context,
                              '删除钱包？',
                              '确定删除「${w.name}」吗？若仍有飞行表引用该钱包，服务端将拒绝删除。',
                              action: '删除',
                              danger: true,
                            );
                            if (!ok) return;
                            try {
                              await ref
                                  .read(oasisApiProvider)
                                  ?.deleteWallet(w.id);
                              ref.invalidate(walletsProvider);
                              ref.invalidate(flightSheetsProvider);
                              if (context.mounted) {
                                showOasisSnack(context, '钱包已删除');
                              }
                            } catch (e) {
                              if (context.mounted) {
                                showOasisSnack(
                                  context,
                                  '删除失败：$e',
                                  isError: true,
                                );
                              }
                            }
                          }
                        },
                        itemBuilder: (_) => [
                          const PopupMenuItem(
                            value: 'edit',
                            child: Text('编辑'),
                          ),
                          PopupMenuItem(
                            value: 'delete',
                            child: Text(
                              '删除',
                              style: TextStyle(color: c.badText),
                            ),
                          ),
                        ],
                      ),
                  ],
                ),
              );
            },
          );
        },
      ),
      ),
    );
  }
}

class SchedulesPage extends ConsumerWidget {
  const SchedulesPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final schedAsync = ref.watch(schedulesProvider);
    final refreshAction = IconButton(
      tooltip: '刷新',
      onPressed: () => ref.invalidate(schedulesProvider),
      icon: const Icon(Icons.refresh_rounded),
    );
    return OasisSubPageScaffold(
      title: const Text('日程调度'),
      actions: (OasisResponsive.usesVerticalNavigation(context) &&
              !NativeNavBridge.instance.enabled)
          ? null
          : [refreshAction],
      railActions: [refreshAction],
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: schedAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('读取日程失败：$e'),
        data: (list) {
          if (list.isEmpty) return const EmptyHint('暂无日程任务');
          return ListView.separated(
            padding: const EdgeInsets.all(16),
            itemCount: list.length,
            separatorBuilder: (_, __) => const SizedBox(height: 10),
            itemBuilder: (_, i) {
              final s = list[i];
              return OasisPanel(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(s.name,
                              style:
                                  const TextStyle(fontWeight: FontWeight.w600)),
                        ),
                        StatusTag(
                          s.enabled ? '启用' : '暂停',
                          fg: s.enabled ? c.okText : c.text2,
                          bg: s.enabled ? c.okBg : c.greyBg,
                        ),
                      ],
                    ),
                    const SizedBox(height: 4),
                    Text(
                      '${s.cronExpr} · ${s.actionKind} · ${s.targetMachineIds.length} 台矿机',
                      style: OasisTheme.monoStyle
                          .copyWith(fontSize: 12, color: c.muted),
                    ),
                    const SizedBox(height: 8),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        TextButton(
                          onPressed: () async {
                            final api = ref.read(oasisApiProvider);
                            if (api == null) return;
                            try {
                              await api.runScheduleNow(s.id);
                              if (context.mounted) {
                                showOasisSnack(context, '已立即触发「${s.name}」');
                                ref.invalidate(jobsProvider);
                              }
                            } catch (e) {
                              if (context.mounted) {
                                showOasisSnack(context, '触发失败：$e',
                                    isError: true);
                              }
                            }
                          },
                          child: const Text('立即执行'),
                        ),
                        TextButton(
                          onPressed: () async {
                            final api = ref.read(oasisApiProvider);
                            if (api == null) return;
                            try {
                              await api.updateSchedule(
                                s.id,
                                farmId: s.farmId,
                                name: s.name,
                                enabled: !s.enabled,
                                cronExpr: s.cronExpr,
                                actionKind: s.actionKind,
                                action: s.action,
                                targetMachineIds: s.targetMachineIds,
                              );
                              if (!context.mounted) return;
                              ref.invalidate(schedulesProvider);
                            } catch (e) {
                              if (context.mounted) {
                                showOasisSnack(context, '更新失败：$e',
                                    isError: true);
                              }
                            }
                          },
                          child: Text(s.enabled ? '暂停' : '启用'),
                        ),
                      ],
                    ),
                  ],
                ),
              );
            },
          );
        },
      ),
      ),
    );
  }
}

class OcTemplatesPage extends ConsumerWidget {
  const OcTemplatesPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final farmId = ref.watch(selectedFarmIdProvider);
    final tplAsync = ref.watch(ocTemplatesProvider(farmId));
    return OasisSubPageScaffold(
      title: const Text('超频模板'),
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: tplAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('读取超频模板失败：$e'),
        data: (list) {
          if (list.isEmpty) return const EmptyHint('暂无超频模板');
          return ListView.separated(
            padding: const EdgeInsets.all(16),
            itemCount: list.length,
            separatorBuilder: (_, __) => const SizedBox(height: 10),
            itemBuilder: (_, i) {
              final t = list[i];
              return OasisPanel(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(t.name,
                              style:
                                  const TextStyle(fontWeight: FontWeight.w600)),
                        ),
                        Text('v${t.version}',
                            style: OasisTheme.monoStyle
                                .copyWith(fontSize: 12, color: c.muted)),
                      ],
                    ),
                    if (t.description.isNotEmpty) ...[
                      const SizedBox(height: 4),
                      Text(t.description,
                          style: TextStyle(fontSize: 12, color: c.muted)),
                    ],
                  ],
                ),
              );
            },
          );
        },
      ),
      ),
    );
  }
}

class DevicesPage extends ConsumerWidget {
  const DevicesPage({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final devAsync = ref.watch(devicesProvider);
    return OasisSubPageScaffold(
      title: const Text('已登录设备会话'),
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: devAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('读取设备列表失败：$e'),
        data: (list) {
          if (list.isEmpty) return const EmptyHint('暂无设备会话');
          return ListView.separated(
            padding: const EdgeInsets.all(16),
            itemCount: list.length,
            separatorBuilder: (_, __) => const SizedBox(height: 10),
            itemBuilder: (_, i) {
              final d = list[i];
              return OasisPanel(
                child: Row(
                  children: [
                    Icon(
                      d.platform == 'ios'
                          ? Icons.phone_iphone_rounded
                          : Icons.phone_android_rounded,
                      color: c.rate,
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(d.deviceName,
                              style:
                                  const TextStyle(fontWeight: FontWeight.w600)),
                          Text(
                            '${d.platform.toUpperCase()} · 最近活跃 ${formatAgo(d.lastSeenAt)}',
                            style: TextStyle(fontSize: 12, color: c.muted),
                          ),
                        ],
                      ),
                    ),
                    TextButton(
                      onPressed: () async {
                        final ok = await showOasisConfirm(
                          context,
                          '撤销设备「${d.deviceName}」？',
                          '该设备的会话令牌将立即失效。',
                          action: '撤销',
                          danger: true,
                        );
                        if (!ok) return;
                        final api = ref.read(oasisApiProvider);
                        if (api == null) return;
                        try {
                          await api.revokeDevice(d.id);
                          if (!context.mounted) return;
                          ref.invalidate(devicesProvider);
                          showOasisSnack(context, '已撤销设备「${d.deviceName}」');
                        } catch (e) {
                          if (context.mounted) {
                            showOasisSnack(context, '撤销失败：$e', isError: true);
                          }
                        }
                      },
                      child: Text('撤销', style: TextStyle(color: c.badText)),
                    ),
                  ],
                ),
              );
            },
          );
        },
      ),
      ),
    );
  }
}

class _BackgroundMonitorTile extends StatefulWidget {
  const _BackgroundMonitorTile();

  @override
  State<_BackgroundMonitorTile> createState() => _BackgroundMonitorTileState();
}

class _BackgroundMonitorTileState extends State<_BackgroundMonitorTile> {
  bool? _enabled;
  bool _batteryExempt = true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    final on = await OasisBackgroundMonitor.enabled;
    final exempt = await OasisBackgroundMonitor.isIgnoringBatteryOptimizations();
    if (!mounted) return;
    setState(() {
      _enabled = on;
      _batteryExempt = exempt;
    });
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final on = _enabled ?? false;
    return Column(
      children: [
        SwitchListTile(
          secondary: DecoratedBox(
            decoration: BoxDecoration(
              color: c.surface2,
              borderRadius: BorderRadius.circular(8),
            ),
            child: SizedBox.square(
              dimension: 32,
              child: Icon(
                Icons.notifications_active_outlined,
                size: 18,
                color: c.rate,
              ),
            ),
          ),
          title: const Text('后台常驻监控'),
          subtitle: Text(
            'FCM 云推送可用时自动关闭以避免重复通知；无谷歌网络时可手动开启每 20 秒轮询备用',
            style: TextStyle(fontSize: 12, color: c.muted, height: 1.4),
          ),
          value: on,
          onChanged: _enabled == null
              ? null
              : (v) async {
                  setState(() => _enabled = v);
                  await OasisBackgroundMonitor.setEnabled(v);
                },
        ),
        if (on && !_batteryExempt)
          ListTile(
            contentPadding: const EdgeInsets.fromLTRB(68, 0, 16, 6),
            title: Text(
              '允许忽略电池优化',
              style: TextStyle(fontSize: 13.5, color: c.accent),
            ),
            subtitle: Text(
              '避免系统省电时终止后台监控服务',
              style: TextStyle(fontSize: 12, color: c.muted),
            ),
            onTap: () async {
              await OasisBackgroundMonitor.requestIgnoreBatteryOptimization();
              await _load();
            },
          ),
      ],
    );
  }
}

class AlertRulesPage extends ConsumerStatefulWidget {
  const AlertRulesPage({super.key});

  @override
  ConsumerState<AlertRulesPage> createState() => _AlertRulesPageState();
}

class _AlertRulesPageState extends ConsumerState<AlertRulesPage> {
  AlertRuleModel? _draft;
  final _quietStartCtrl = TextEditingController();
  final _quietEndCtrl = TextEditingController();
  bool _quietInit = false;
  bool _saving = false;

  @override
  void dispose() {
    _quietStartCtrl.dispose();
    _quietEndCtrl.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final d = _draft;
    if (d == null) return;
    final payload = d.copyWith(
      quietHoursStart: _quietStartCtrl.text.trim(),
      quietHoursEnd: _quietEndCtrl.text.trim(),
    );
    setState(() => _saving = true);
    try {
      await ref.read(alertRuleProvider.notifier).save(payload);
      if (mounted) showOasisSnack(context, '告警规则已保存');
    } catch (e) {
      if (mounted) showOasisSnack(context, '保存失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final ruleAsync = ref.watch(alertRuleProvider);
    final saveBtn = TextButton(
      onPressed: _draft == null || _saving ? null : _save,
      child: const Text('保存', style: TextStyle(fontWeight: FontWeight.w700)),
    );
    return OasisSubPageScaffold(
      title: const Text('告警规则'),
      actions: [saveBtn],
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: ruleAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) => EmptyHint('读取告警规则失败：$e'),
        data: (rule) {
          if (rule == null) return const EmptyHint('暂无告警规则');
          _draft ??= rule;
          if (!_quietInit) {
            _quietInit = true;
            _quietStartCtrl.text = rule.quietHoursStart;
            _quietEndCtrl.text = rule.quietHoursEnd;
          }
          final d = _draft!;
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              OasisPanel(
                child: Column(
                  children: [
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      title: const Text('启用告警推送'),
                      value: d.enabled,
                      onChanged: (v) =>
                          setState(() => _draft = d.copyWith(enabled: v)),
                    ),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      title: const Text('矿工故障告警'),
                      value: d.minerFaultEnabled,
                      onChanged: (v) => setState(
                          () => _draft = d.copyWith(minerFaultEnabled: v)),
                    ),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      title: const Text('恢复上线通知'),
                      value: d.notifyOnlineRecover,
                      onChanged: (v) => setState(
                          () => _draft = d.copyWith(notifyOnlineRecover: v)),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 12),
              OasisPanel(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('离线触发阈值：${d.machineOfflineSec} 秒'),
                    Slider(
                      value: d.machineOfflineSec.toDouble().clamp(5, 300),
                      min: 5,
                      max: 300,
                      divisions: 59,
                      onChanged: (v) => setState(() =>
                          _draft = d.copyWith(machineOfflineSec: v.round())),
                    ),
                    const SizedBox(height: 8),
                    Text('GPU 温度告警阈值：${d.gpuTempLimitC}°C'),
                    Slider(
                      value: d.gpuTempLimitC.toDouble().clamp(50, 100),
                      min: 50,
                      max: 100,
                      divisions: 50,
                      onChanged: (v) => setState(
                          () => _draft = d.copyWith(gpuTempLimitC: v.round())),
                    ),
                    const SizedBox(height: 8),
                    Text('告警冷却时间：${d.cooldownSec} 秒'),
                    Slider(
                      value: d.cooldownSec.toDouble().clamp(30, 1800),
                      min: 30,
                      max: 1800,
                      divisions: 59,
                      onChanged: (v) => setState(
                          () => _draft = d.copyWith(cooldownSec: v.round())),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 12),
              OasisPanel(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Text(
                      '静默时段（可选，HH:MM）',
                      style: TextStyle(fontWeight: FontWeight.w600),
                    ),
                    const SizedBox(height: 10),
                    Row(
                      children: [
                        Expanded(
                          child: TextField(
                            controller: _quietStartCtrl,
                            style: OasisTheme.monoStyle,
                            decoration: const InputDecoration(
                              labelText: '开始',
                              hintText: '23:00',
                            ),
                          ),
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: TextField(
                            controller: _quietEndCtrl,
                            style: OasisTheme.monoStyle,
                            decoration: const InputDecoration(
                              labelText: '结束',
                              hintText: '08:00',
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ],
          );
        },
      ),
      ),
    );
  }
}

class AboutPrivacyPage extends StatefulWidget {
  const AboutPrivacyPage({super.key});

  @override
  State<AboutPrivacyPage> createState() => _AboutPrivacyPageState();
}

class _AboutPrivacyPageState extends State<AboutPrivacyPage> {
  String _versionLabel = 'v2.0.0 (Build 1)';

  @override
  void initState() {
    super.initState();
    _loadVersion();
  }

  Future<void> _loadVersion() async {
    try {
      if (Platform.isAndroid) {
        final v = await AppUpdater.instance.getLocalVersion();
        if (mounted) {
          setState(() =>
              _versionLabel = 'v${v.versionName} (Build ${v.buildNumber})');
        }
      } else if (Platform.isIOS) {
        final v = await NativeNavBridge.instance.getAppVersion();
        if (mounted && v != null) {
          setState(() =>
              _versionLabel = 'v${v.versionName} (Build ${v.buildNumber})');
        }
      }
    } catch (_) {}
  }

  Future<void> _copyPrivacyUrl() async {
    await Clipboard.setData(const ClipboardData(text: kPrivacyPolicyUrl));
    if (mounted) showOasisSnack(context, '已复制隐私政策链接');
  }

  Future<void> _openPrivacyUrl() async {
    final opened = await NativeNavBridge.instance.openUrl(kPrivacyPolicyUrl);
    if (!opened) {
      await _copyPrivacyUrl();
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisSubPageScaffold(
      title: const Text('隐私政策与关于'),
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            OasisPanel(
              child: Row(
                children: [
                  const OasisBrandMark(size: 40),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        const Text(
                          'Oasis 绿洲集群监控',
                          style: TextStyle(
                            fontSize: 16,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        const SizedBox(height: 2),
                        Text(
                          '版本 $_versionLabel · 远程服务器与 GPU 集群运维客户端',
                          style: TextStyle(fontSize: 12, color: c.muted),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            const SectionLabel('功能声明'),
            OasisPanel(
              child: Text(
                '• 本应用仅作为用户自托管主控服务器的远程监控与告警客户端，绝不在本机执行任何算力计算或挖矿任务。\n'
                '• 「钱包」页面仅保存矿池配置所需的公开地址字符串，不生成私钥、不托管资产、不提供转账或交易服务。\n'
                '• 本应用不开放公开注册；账号由用户自建主控服务器管理员签发与管理。',
                style: TextStyle(fontSize: 13, color: c.text2, height: 1.6),
              ),
            ),
            const SectionLabel('隐私说明'),
            OasisPanel(
              padding: EdgeInsets.zero,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Padding(
                    padding: const EdgeInsets.all(16),
                    child: Text(
                      '• 会话凭据与服务器地址仅加密存储于设备系统钥匙串（Keychain / Keystore）中，仅发送至你主动配置的主控服务器。\n'
                      '• 系统推送令牌（APNs / FCM）仅用于投递矿机离线、高温与故障告警，不用于广告或跨应用追踪。',
                      style:
                          TextStyle(fontSize: 13, color: c.text2, height: 1.6),
                    ),
                  ),
                  const Divider(height: 1),
                  ListTile(
                    leading: Icon(Icons.open_in_new_rounded,
                        size: 18, color: c.accent),
                    title: const Text(
                      '完整隐私政策',
                      style:
                          TextStyle(fontSize: 13, fontWeight: FontWeight.w600),
                    ),
                    subtitle: Text(
                      kPrivacyPolicyUrl,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: OasisTheme.monoStyle
                          .copyWith(fontSize: 11, color: c.muted),
                    ),
                    trailing: IconButton(
                      tooltip: '复制链接',
                      icon: Icon(Icons.copy_rounded, size: 18, color: c.muted),
                      onPressed: _copyPrivacyUrl,
                    ),
                    onTap: _openPrivacyUrl,
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}
