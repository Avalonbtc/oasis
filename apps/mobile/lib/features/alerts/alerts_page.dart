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

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final deliveriesAsync = ref.watch(alertDeliveriesProvider);
    final channels = ref.watch(alertChannelsProvider).valueOrNull;
    final sseOnline = ref.watch(sseConnectedProvider);
    final monitorOn = OasisBackgroundMonitor.running;
    final readOnly = ref.watch(isReadOnlyProvider);

    return Scaffold(
      appBar: AppBar(
        title: const Text('通知'),
        actions: readOnly
            ? null
            : [
                IconButton(
                  tooltip: '测试推送',
                  onPressed: _sendingServerTest ? null : _sendServerTest,
                  icon: const Icon(Icons.notifications_active_outlined),
                ),
                IconButton(
                  tooltip: '告警规则',
                  onPressed: () =>
                      pushOasisPage(context, const AlertRulesPage()),
                  icon: const Icon(Icons.tune_rounded),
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

          final entries = <Object>[];
          String? day;
          for (final a in shown) {
            final d = formatDayLabel(a.createdAt);
            if (d != day) {
              entries.add(d);
              day = d;
            }
            entries.add(a);
          }

          final bottomPad = OasisResponsive.bottomScrollPadding(context);
          return AdaptiveWidthFrame(
            child: Column(
              children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
                child: OasisPanel(
                  padding: const EdgeInsets.all(12),
                  child: Column(
                    children: [
                      Wrap(
                        spacing: 6,
                        runSpacing: 6,
                        children: [
                          _ChannelPill(
                            label: sseOnline ? 'SSE 实时' : 'SSE 重连中',
                            ok: sseOnline,
                          ),
                          ValueListenableBuilder<bool>(
                            valueListenable:
                                PushService.instance.permissionNotifier,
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
                              label: channels.fcmConfigured
                                  ? 'FCM 已配'
                                  : 'FCM 未配',
                              ok: channels.fcmConfigured,
                            ),
                            _ChannelPill(
                              label: channels.apnsConfigured
                                  ? 'APNs 已配'
                                  : 'APNs 未配',
                              ok: channels.apnsConfigured,
                            ),
                            _ChannelPill(
                              label:
                                  '云设备 ${channels.registeredDevices.length}',
                              ok: channels.registeredDevices.isNotEmpty,
                            ),
                          ],
                        ],
                      ),
                      const SizedBox(height: 10),
                      Row(
                        children: [
                          if (!readOnly) ...[
                            Expanded(
                              child: OutlinedButton.icon(
                                onPressed: _sendingServerTest
                                    ? null
                                    : _sendServerTest,
                                icon: const Icon(Icons.bolt_rounded, size: 16),
                                label: const Text('服务端测试'),
                              ),
                            ),
                            const SizedBox(width: 8),
                          ],
                          Expanded(
                            child: OutlinedButton.icon(
                              onPressed: _sendSystemShadeTest,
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
              SizedBox(
                height: 44,
                child: ListView(
                  scrollDirection: Axis.horizontal,
                  padding: const EdgeInsets.fromLTRB(16, 2, 16, 2),
                  children: [
                    for (final f in const [
                      ('all', '全部'),
                      ('offline', '离线'),
                      ('overheat', '高温'),
                      ('fault', '故障'),
                      ('recovered', '恢复'),
                    ])
                      Padding(
                        padding: const EdgeInsets.only(right: 8),
                        child: ChoiceChip(
                          label: Text(f.$2),
                          selected: _filter == f.$1,
                          onSelected: (_) => setState(() => _filter = f.$1),
                        ),
                      ),
                  ],
                ),
              ),
              Expanded(
                child: entries.isEmpty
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
                              '没有通知。\n点上方「服务端测试」或「通知栏测试」体验推送链路。',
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
                          padding: EdgeInsets.fromLTRB(16, 0, 16, bottomPad),
                          itemCount: entries.length,
                          itemBuilder: (_, i) {
                            final e = entries[i];
                            if (e is String) {
                              return Padding(
                                padding:
                                    const EdgeInsets.only(top: 14, bottom: 4),
                                child: Text(
                                  e,
                                  style:
                                      TextStyle(fontSize: 12, color: c.muted),
                                ),
                              );
                            }
                            return _DeliveryTile(e as AlertDeliveryModel);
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
        borderRadius: BorderRadius.circular(999),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            StatusDot(fg, size: 6),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                color: fg,
                fontSize: 11,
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
  const _DeliveryTile(this.a);
  final AlertDeliveryModel a;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final (fg, bg, icon) = switch (a.eventKind) {
      'recovered' => (c.okText, c.okBg, Icons.check_rounded),
      'overheat' => (c.amberText, c.amberBg, Icons.thermostat_rounded),
      'fault' => (c.badText, c.badBg, Icons.warning_amber_rounded),
      'offline' => (c.badText, c.badBg, Icons.cloud_off_rounded),
      _ => (c.blueText, c.blueBg, Icons.notifications_outlined),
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
          border: Border(bottom: BorderSide(color: c.divider)),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 12),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              DecoratedBox(
                decoration: BoxDecoration(
                  color: bg,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: SizedBox.square(
                  dimension: 36,
                  child: Icon(icon, color: fg, size: 19),
                ),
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
                            style: const TextStyle(fontWeight: FontWeight.w600),
                          ),
                        ),
                        Text(
                          formatClock(a.createdAt),
                          style: OasisTheme.monoStyle
                              .copyWith(fontSize: 12, color: c.muted),
                        ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Text(
                      a.body,
                      style: TextStyle(fontSize: 13, color: c.text2, height: 1.4),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '${a.platform.toUpperCase()} · ${a.status}${machineId.isNotEmpty ? ' · 点击查看矿机' : ''}',
                      style: TextStyle(fontSize: 11.5, color: c.muted),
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
