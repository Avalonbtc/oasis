import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/providers.dart';
import '../../core/push/background_monitor.dart';
import '../../core/push/push_service.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_push_banner.dart';
import '../../widgets/oasis_ui.dart';
import '../machine/machine_detail_page.dart';
import '../settings/more_page.dart';

class AlertsPage extends ConsumerStatefulWidget {
  const AlertsPage({super.key});

  @override
  ConsumerState<AlertsPage> createState() => _AlertsPageState();
}

class _AlertsPageState extends ConsumerState<AlertsPage> {
  String _filter = 'all';
  bool _sendingServerTest = false;

  Future<void> _sendServerTest() async {
    final api = ref.read(oasisApiProvider);
    if (api == null) return;
    setState(() => _sendingServerTest = true);
    try {
      await api.sendTestAlert();
      if (mounted) {
        showOasisSnack(context, '已下发服务端 APNs/FCM 测试推送，稍后顶部会弹出系统通知');
        ref.invalidate(alertDeliveriesProvider);
        ref.invalidate(alertChannelsProvider);
      }
    } catch (e) {
      if (mounted) showOasisSnack(context, '发送失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _sendingServerTest = false);
    }
  }

  Future<void> _sendSystemShadeTest() async {
    final granted = await PushService.instance.requestPermission();
    await PushService.instance.showLocalNotification(
      const OasisPushPayload(
        event: 'offline',
        title: 'Oasis 系统通知栏测试',
        body: '锁屏 / 后台强提醒通道已就绪，点击可跳转通知中心。',
        route: '/alerts',
      ),
    );
    if (mounted) {
      showOasisSnack(
        context,
        granted ? '已触发系统通知栏测试，查看顶部横幅或下拉通知中心' : '请先在系统设置中允许 Oasis 通知权限',
        isError: !granted,
      );
    }
  }

  Future<void> _openDiagnosticsSheet({
    required AlertChannelsModel? channels,
    required bool sseOnline,
    required bool readOnly,
  }) async {
    final c = context.c;
    final monitorOn = OasisBackgroundMonitor.running;
    await showModalBottomSheet<void>(
      context: context,
      backgroundColor: Colors.transparent,
      builder: (ctx) => DecoratedBox(
        decoration: BoxDecoration(
          color: c.surface,
          borderRadius: const BorderRadius.vertical(top: Radius.circular(22)),
          border: Border(top: BorderSide(color: c.border, width: 0.6)),
        ),
        child: SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(20, 14, 20, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Center(
                  child: Container(
                    width: 36,
                    height: 4,
                    decoration: BoxDecoration(
                      color: c.border,
                      borderRadius: BorderRadius.circular(2),
                    ),
                  ),
                ),
                const SizedBox(height: 16),
                Row(
                  children: [
                    const Expanded(
                      child: Text(
                        '通道诊断与测试',
                        style: TextStyle(
                          fontSize: 16,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    TextButton(
                      onPressed: () => Navigator.pop(ctx),
                      child: const Text('完成'),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                Wrap(
                  spacing: 6,
                  runSpacing: 6,
                  children: [
                    _ChannelPill(
                      label: sseOnline ? 'SSE 实时' : 'SSE 重连中',
                      ok: sseOnline,
                    ),
                    ValueListenableBuilder<bool>(
                      valueListenable: PushService.instance.permissionNotifier,
                      builder: (_, permOk, __) => _ChannelPill(
                        label: permOk ? '系统通知' : '未授权通知',
                        ok: permOk,
                      ),
                    ),
                    if (OasisBackgroundMonitor.supported)
                      _ChannelPill(
                        label: monitorOn ? '后台守护' : '后台关闭',
                        ok: monitorOn,
                      ),
                    if (channels != null) ...[
                      _ChannelPill(
                        label: channels.fcmConfigured ? 'FCM 已配' : 'FCM 未配',
                        ok: channels.fcmConfigured,
                      ),
                      _ChannelPill(
                        label: channels.apnsConfigured ? 'APNs 已配' : 'APNs 未配',
                        ok: channels.apnsConfigured,
                      ),
                      _ChannelPill(
                        label: '云设备 ${channels.registeredDevices.length}',
                        ok: channels.registeredDevices.isNotEmpty,
                      ),
                    ],
                  ],
                ),
                const SizedBox(height: 16),
                Row(
                  children: [
                    if (!readOnly) ...[
                      Expanded(
                        child: OutlinedButton.icon(
                          onPressed: _sendingServerTest
                              ? null
                              : () {
                                  Navigator.pop(ctx);
                                  _sendServerTest();
                                },
                          icon: const Icon(Icons.bolt_rounded, size: 16),
                          label: const Text('服务端测试'),
                        ),
                      ),
                      const SizedBox(width: 10),
                    ],
                    Expanded(
                      child: OutlinedButton.icon(
                        onPressed: () {
                          Navigator.pop(ctx);
                          _sendSystemShadeTest();
                        },
                        icon: const Icon(
                          Icons.notifications_active_outlined,
                          size: 16,
                        ),
                        label: const Text('通知栏测试'),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final deliveriesAsync = ref.watch(alertDeliveriesProvider);
    final channels = ref.watch(alertChannelsProvider).valueOrNull;
    final sseOnline = ref.watch(sseConnectedProvider);
    final readOnly = ref.watch(isReadOnlyProvider);
    final channelsOk = sseOnline &&
        (channels == null ||
            channels.apnsConfigured ||
            channels.fcmConfigured);

    return Scaffold(
      appBar: AppBar(
        titleSpacing: 16,
        title: const Text(
          '通知',
          style: TextStyle(fontSize: 22, fontWeight: FontWeight.w700),
        ),
        actions: [
          Padding(
            padding: const EdgeInsets.only(right: 4),
            child: Center(
              child: InkWell(
                borderRadius: BorderRadius.circular(999),
                onTap: () => _openDiagnosticsSheet(
                  channels: channels,
                  sseOnline: sseOnline,
                  readOnly: readOnly,
                ),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: channelsOk ? c.okBg : c.amberBg,
                    borderRadius: BorderRadius.circular(999),
                  ),
                  child: Padding(
                    padding:
                        const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        StatusDot(channelsOk ? c.ok : c.amber, size: 6),
                        const SizedBox(width: 5),
                        Text(
                          channelsOk ? '通道正常' : '通道异常',
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                            color: channelsOk ? c.okText : c.amberText,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
          if (!readOnly)
            IconButton(
              tooltip: '告警规则',
              onPressed: () => pushOasisPage(context, const AlertRulesPage()),
              icon: Icon(Icons.tune_rounded, size: 20, color: c.text2),
            ),
        ],
      ),
      body: deliveriesAsync.when(
        loading: () => const Center(child: CircularProgressIndicator()),
        error: (e, _) =>
            EmptyHint('读取通知失败：$e', icon: Icons.notifications_off_outlined),
        data: (items) {
          final shown = items.where((a) {
            return switch (_filter) {
              'offline' => a.eventKind == 'offline',
              'overheat' => a.eventKind == 'overheat',
              'fault' => a.eventKind == 'fault',
              'recovered' => a.eventKind == 'recovered',
              _ => true,
            };
          }).toList();

          // Group alerts by day label into Swiss hairline cards.
          final groups = <({String day, List<AlertDeliveryModel> items})>[];
          for (final a in shown) {
            final d = formatDayLabel(a.createdAt);
            if (groups.isEmpty || groups.last.day != d) {
              groups.add((day: d, items: [a]));
            } else {
              groups.last.items.add(a);
            }
          }

          final bottomPad = OasisResponsive.bottomScrollPadding(context);
          return AdaptiveWidthFrame(
            child: Column(
              children: [
                SizedBox(
                  height: 38,
                  child: ListView(
                    scrollDirection: Axis.horizontal,
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    children: [
                      for (final f in const [
                        ('all', '全部'),
                        ('offline', '离线'),
                        ('overheat', '高温'),
                        ('fault', '故障'),
                        ('recovered', '恢复'),
                      ])
                        GestureDetector(
                          behavior: HitTestBehavior.opaque,
                          onTap: () => setState(() => _filter = f.$1),
                          child: Padding(
                            padding: const EdgeInsets.only(right: 20),
                            child: Column(
                              mainAxisAlignment: MainAxisAlignment.center,
                              children: [
                                Text(
                                  f.$2,
                                  style: TextStyle(
                                    fontSize: 13.5,
                                    fontWeight: _filter == f.$1
                                        ? FontWeight.w600
                                        : FontWeight.w400,
                                    color:
                                        _filter == f.$1 ? c.text : c.muted,
                                  ),
                                ),
                                const SizedBox(height: 5),
                                Container(
                                  width: 22,
                                  height: 2,
                                  decoration: BoxDecoration(
                                    color: _filter == f.$1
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
                ),
                Divider(height: 1, color: c.divider),
                Expanded(
                  child: groups.isEmpty
                      ? RefreshIndicator(
                          onRefresh: () async {
                            ref.invalidate(alertDeliveriesProvider);
                            await ref.read(alertDeliveriesProvider.future);
                          },
                          child: ListView(
                            physics: OasisMotion.scrollPhysics,
                            padding: EdgeInsets.only(bottom: bottomPad),
                            children: const [
                              EmptyHint(
                                '没有通知。\n点右上角「通道正常」可进行推送诊断与测试。',
                                icon: Icons.notifications_none_rounded,
                              ),
                            ],
                          ),
                        )
                      : RefreshIndicator(
                          onRefresh: () async {
                            ref.invalidate(alertDeliveriesProvider);
                            await ref.read(alertDeliveriesProvider.future);
                          },
                          child: ListView.builder(
                            physics: OasisMotion.scrollPhysics,
                            padding: EdgeInsets.fromLTRB(16, 12, 16, bottomPad),
                            itemCount: groups.length,
                            itemBuilder: (_, gi) {
                              final g = groups[gi];
                              return Padding(
                                padding: const EdgeInsets.only(bottom: 16),
                                child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Padding(
                                      padding: const EdgeInsets.only(
                                        left: 4,
                                        bottom: 8,
                                      ),
                                      child: Text(
                                        g.day,
                                        style: TextStyle(
                                          fontSize: 12,
                                          fontWeight: FontWeight.w500,
                                          color: c.muted,
                                        ),
                                      ),
                                    ),
                                    OasisPanel(
                                      padding: EdgeInsets.zero,
                                      radius: 18,
                                      child: Column(
                                        children: [
                                          for (int i = 0;
                                              i < g.items.length;
                                              i++)
                                            _DeliveryTile(
                                              g.items[i],
                                              showDivider:
                                                  i < g.items.length - 1,
                                            ),
                                        ],
                                      ),
                                    ),
                                  ],
                                ),
                              );
                            },
                          ),
                        ),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}

class _ChannelPill extends StatelessWidget {
  const _ChannelPill({required this.label, required this.ok});
  final String label;
  final bool ok;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final fg = ok ? c.okText : c.amberText;
    final bg = ok ? c.okBg : c.amberBg;
    return DecoratedBox(
      decoration: BoxDecoration(
        color: bg,
        borderRadius: BorderRadius.circular(6),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            StatusDot(fg, size: 6),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                color: fg,
                fontSize: 11.5,
                fontWeight: FontWeight.w600,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _DeliveryTile extends StatelessWidget {
  const _DeliveryTile(this.a, {this.showDivider = true});
  final AlertDeliveryModel a;
  final bool showDivider;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final dotColor = switch (a.eventKind) {
      'recovered' => c.ok,
      'overheat' => c.amber,
      'fault' => c.bad,
      'offline' => c.bad,
      _ => c.muted,
    };

    final machineId = a.route.startsWith('/machines/')
        ? a.route.replaceFirst('/machines/', '').split('/').first
        : '';

    return InkWell(
      onTap: machineId.isEmpty
          ? null
          : () => pushOasisPage(
                context,
                MachineDetailPage(machineId: machineId),
              ),
      child: DecoratedBox(
        decoration: BoxDecoration(
          border: showDivider
              ? Border(bottom: BorderSide(color: c.divider, width: 0.6))
              : null,
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 13),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: StatusDot(dotColor, size: 7),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            a.title,
                            style: const TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Text(
                          formatClock(a.createdAt),
                          style: OasisTheme.tabularStyle
                              .copyWith(fontSize: 12, color: c.muted),
                        ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Text(
                      a.body,
                      style:
                          TextStyle(fontSize: 13, color: c.text2, height: 1.4),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
