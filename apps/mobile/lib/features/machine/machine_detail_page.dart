import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollCacheExtent;
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/clock/server_clock_provider.dart';
import '../../core/native_nav_bridge.dart';
import '../../core/providers.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../fleet/batch_sheet.dart';
import '../fleet/fleet_model.dart';
import '../logs_terminal/terminal_page.dart';

class MachineDetailPage extends ConsumerStatefulWidget {
  const MachineDetailPage({super.key, required this.machineId});
  final String machineId;

  @override
  ConsumerState<MachineDetailPage> createState() => _MachineDetailPageState();
}

class _MachineDetailPageState extends ConsumerState<MachineDetailPage>
    with SingleTickerProviderStateMixin {
  late final TabController _tabs = TabController(length: 6, vsync: this);

  @override
  void dispose() {
    _tabs.dispose();
    super.dispose();
  }

  void _openTerminal(DerivedMachine row) {
    final server = ref.read(activeServerProvider);
    if (server == null || server.accessToken == null) {
      showOasisSnack(context, '未连接主控', isError: true);
      return;
    }
    final wsBase = server.baseUrl
        .replaceFirst(RegExp(r'^https://'), 'wss://')
        .replaceFirst(RegExp(r'^http://'), 'ws://');
    pushOasisPage(
      context,
      TerminalPage(
        wsUrl: '$wsBase/api/v1/machines/${row.id}/terminal',
        accessToken: server.accessToken!,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final offset = ref.read(serverClockOffsetProvider);
    final now = DateTime.now().toUtc().add(offset);
    final machineAsync = ref.watch(machineDetailProvider(widget.machineId));
    // Only subscribe to fleet-wide cache while the dedicated detail request hasn't resolved yet.
    final m = machineAsync.valueOrNull ??
        ref.watch(cachedMachineProvider(widget.machineId));

    if (m == null) {
      return machineAsync.when(
        loading: () => const OasisSubPageScaffold(
          title: Text('矿机详情'),
          body: Center(child: CircularProgressIndicator()),
        ),
        error: (e, _) => OasisSubPageScaffold(
          title: const Text('矿机详情'),
          body: EmptyHint('加载失败：$e', icon: Icons.cloud_off_outlined),
        ),
        data: (_) => const OasisSubPageScaffold(
          body: EmptyHint('未找到这台矿机'),
        ),
      );
    }

    final row = deriveMachine(m, now);
    final look = machineLook(c, row);
    final readOnly = ref.watch(isReadOnlyProvider);
    void refreshAll() {
      ref.invalidate(machineDetailProvider(widget.machineId));
      ref.invalidate(machineMessagesProvider(widget.machineId));
      ref.invalidate(bmcSensorsProvider(widget.machineId));
      ref.invalidate(biosSnapshotProvider(widget.machineId));
    }

    final actionButtons = <Widget>[
      if (!readOnly) ...[
        IconButton(
          tooltip: '终端',
          onPressed: () => _openTerminal(row),
          icon: const Icon(Icons.terminal_rounded),
        ),
        IconButton(
          tooltip: '操作',
          onPressed: () => showBatchActionSheet(context, ref, [row]),
          icon: Icon(Icons.bolt_rounded, color: c.accent),
        ),
      ],
      IconButton(
        tooltip: '刷新',
        onPressed: refreshAll,
        icon: const Icon(Icons.refresh_rounded),
      ),
    ];

    return OasisSubPageScaffold(
      title: Row(
        children: [
          Flexible(
            child: Text(row.name, overflow: TextOverflow.ellipsis),
          ),
          const SizedBox(width: 8),
          StatusTag(look.label, fg: look.fg, bg: look.bg),
        ],
      ),
      actions: (OasisResponsive.usesVerticalNavigation(context) &&
              !NativeNavBridge.instance.enabled)
          ? null
          : actionButtons,
      railActions: actionButtons,
      bottom: TabBar(
        controller: _tabs,
        isScrollable: true,
        tabs: const [
          Tab(text: '概述'),
          Tab(text: '矿工'),
          Tab(text: '超频'),
          Tab(text: '统计'),
          Tab(text: '活动'),
          Tab(text: 'BMC'),
        ],
      ),
      body: TabBarView(
        controller: _tabs,
        physics: const BouncingScrollPhysics(),
        children: [
          _OverviewTab(
            row: row,
            onJumpToOc: () => _tabs.animateTo(2),
          ),
          _MinersTab(row: row, onOpenTerminal: () => _openTerminal(row)),
          _OverclockTab(row: row),
          _StatsTab(machineId: row.id),
          _ActivityTab(machineId: row.id),
          _BmcTab(row: row),
        ],
      ),
    );
  }
}

class _OverviewTab extends ConsumerWidget {
  const _OverviewTab({required this.row, required this.onJumpToOc});
  final DerivedMachine row;
  final VoidCallback onJumpToOc;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final r = row;
    final ip = r.localIps.isNotEmpty ? r.localIps.join(' · ') : r.host;

    return RefreshIndicator(
      onRefresh: () async => ref.invalidate(machineDetailProvider(r.id)),
      child: AdaptiveWidthFrame(
        child: LayoutBuilder(
          builder: (_, constraints) {
            final twoColGpus =
                OasisResponsive.cardColumns(constraints.maxWidth) == 2;
            return ListView(
              physics: OasisMotion.scrollPhysics,
              scrollCacheExtent: const ScrollCacheExtent.pixels(600),
              padding: const EdgeInsets.all(16),
              children: [
          if (!r.online) ...[
            NoticeBox(
              r.offlineDurationSec != null
                  ? '矿机已离线 ${formatDuration(r.offlineDurationSec)}（${r.raw.offlineReason}）'
                  : '尚未收到这台矿机的实时数据',
              fg: c.badText,
              bg: c.badBg,
              border: c.isDark ? const Color(0xFF5A2A2E) : c.bad,
              icon: Icons.cloud_off_outlined,
            ),
            const SizedBox(height: 12),
          ] else if (r.hasIssue) ...[
            NoticeBox(r.issues.join('\n')),
            const SizedBox(height: 12),
          ],
          Row(
            children: [
              Expanded(
                child: _MiniStat(
                  '本机算力',
                  r.totalHashrateHS != null && r.totalHashrateHS! > 0
                      ? formatHashrate(r.totalHashrateHS)
                      : '—',
                  r.coinRates.isNotEmpty ? r.coinRates.first.coin : '无活跃算力',
                  color: c.rate,
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: _MiniStat(
                  '最高温度',
                  r.maxTempC != null ? '${r.maxTempC!.round()}°C' : '—',
                  r.gpus.isNotEmpty ? '${r.gpus.length} 张显卡' : 'CPU',
                  color: r.tempLevel == TempLevel.crit
                      ? c.badText
                      : (r.tempLevel == TempLevel.warn ? c.amberText : null),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: _MiniStat(
                  '总功耗',
                  r.powerW != null ? '${r.powerW!.round()} W' : '—',
                  r.bmcOnline ? 'BMC 读数' : '软件估算',
                ),
              ),
            ],
          ),
          if (r.gpus.isNotEmpty) ...[
            SectionLabel(
              'GPUs (${r.gpus.length})',
              trailing: TextButton(
                onPressed: onJumpToOc,
                child: Text(
                  '超频',
                  style: TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w500,
                    color: c.accent,
                  ),
                ),
              ),
            ),
            OasisPanel(
              padding: EdgeInsets.zero,
              radius: 18,
              child: Column(
                children: [
                  Padding(
                    padding: const EdgeInsets.fromLTRB(14, 10, 14, 8),
                    child: Row(
                      children: [
                        Expanded(
                          flex: 24,
                          child: Text('GPU',
                              style: TextStyle(fontSize: 11, color: c.faint, fontWeight: FontWeight.w500)),
                        ),
                        Expanded(
                          flex: 19,
                          child: Text('HASH',
                              textAlign: TextAlign.right,
                              style: TextStyle(fontSize: 11, color: c.faint, fontWeight: FontWeight.w500)),
                        ),
                        Expanded(
                          flex: 13,
                          child: Text('TEMP',
                              textAlign: TextAlign.right,
                              style: TextStyle(fontSize: 11, color: c.faint, fontWeight: FontWeight.w500)),
                        ),
                        Expanded(
                          flex: 12,
                          child: Text('FAN',
                              textAlign: TextAlign.right,
                              style: TextStyle(fontSize: 11, color: c.faint, fontWeight: FontWeight.w500)),
                        ),
                        Expanded(
                          flex: 15,
                          child: Text('PWR',
                              textAlign: TextAlign.right,
                              style: TextStyle(fontSize: 11, color: c.faint, fontWeight: FontWeight.w500)),
                        ),
                      ],
                    ),
                  ),
                  Divider(height: 1, color: c.divider),
                  for (int i = 0; i < r.gpus.length; i++)
                    _GpuTableRow(
                      index: i,
                      gpu: r.gpus[i],
                      showDivider: i < r.gpus.length - 1 || r.gpus.length == 1,
                      showModel: r.gpus.length <= 2,
                      onTap: onJumpToOc,
                    ),
                  if (r.gpus.length == 1)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(14, 9, 14, 11),
                      child: Align(
                        alignment: Alignment.centerLeft,
                        child: Text(
                          [
                            if (r.gpus.first.vramMB != null)
                              '${r.gpus.first.vramMB} MB',
                            if (r.gpus.first.vendorBadge.isNotEmpty)
                              r.gpus.first.vendorBadge,
                            if (r.gpus.first.subLabel.isNotEmpty)
                              r.gpus.first.subLabel,
                          ].join(' · '),
                          style: OasisTheme.tabularStyle.copyWith(
                            fontSize: 11,
                            color: c.muted,
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
            if (twoColGpus) const SizedBox(height: 4),
          ],
          const SectionLabel('硬件与系统'),
          OasisPanel(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
            child: Column(
              children: [
                if (r.gpuDrivers.isNotEmpty)
                  KeyValueRow(
                    '显卡驱动',
                    r.gpuDrivers
                        .map((d) => '${d.prefix} ${d.version}')
                        .join(' · '),
                    valueStyle: OasisTheme.monoStyle
                        .copyWith(fontSize: 13, color: c.okText),
                  ),
                KeyValueRow(
                  'CPU',
                  '${r.logicalCpus ?? '—'} × ${r.cpuModel}',
                  trailing: r.cpuAes
                      ? StatusTag('AES加密', fg: c.okText, bg: c.okBg)
                      : null,
                ),
                KeyValueRow('主板', r.board),
                KeyValueRow('BIOS', r.bios),
                KeyValueRow('内存', r.memSummary),
                KeyValueRow('磁盘', r.diskSummary),
                KeyValueRow('系统', r.osName),
                KeyValueRow(
                  '内核',
                  r.kernel,
                  valueStyle: OasisTheme.monoStyle.copyWith(fontSize: 12),
                ),
                KeyValueRow('Agent', r.agentVersion),
                if (r.loadSummary != '—')
                  KeyValueRow(
                    '负载',
                    r.loadSummary,
                    valueStyle: OasisTheme.monoStyle.copyWith(fontSize: 13),
                  ),
              ],
            ),
          ),
          const SectionLabel('网络与分组'),
          OasisPanel(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
            child: Column(
              children: [
                KeyValueRow(
                  'IP 地址',
                  ip,
                  valueStyle: OasisTheme.monoStyle
                      .copyWith(fontSize: 13, color: c.blueText),
                  onTap: () {
                    Clipboard.setData(ClipboardData(text: ip));
                    showOasisSnack(context, '已复制 IP：$ip');
                  },
                ),
                if (r.macAddrs.isNotEmpty)
                  KeyValueRow(
                    'MAC',
                    r.macAddrs.join(' · '),
                    valueStyle: OasisTheme.monoStyle.copyWith(fontSize: 12),
                  ),
                KeyValueRow('分组', r.groupName),
                KeyValueRow('BMC', r.hasBmc ? (r.bmcOnline ? '在线' : '已配置') : '未配置'),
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

class _MiniStat extends StatelessWidget {
  const _MiniStat(this.label, this.value, this.sub, {this.color});
  final String label;
  final String value;
  final String sub;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisPanel(
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: TextStyle(fontSize: 12, color: c.muted)),
          const SizedBox(height: 4),
          FittedBox(
            fit: BoxFit.scaleDown,
            alignment: Alignment.centerLeft,
            child: Text(
              value,
              style: OasisTheme.monoStyle.copyWith(
                fontSize: 17,
                fontWeight: FontWeight.w600,
                color: color ?? c.text,
              ),
            ),
          ),
          const SizedBox(height: 2),
          Text(
            sub,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(fontSize: 12, color: c.muted),
          ),
        ],
      ),
    );
  }
}

class _GpuTableRow extends StatelessWidget {
  const _GpuTableRow({
    required this.index,
    required this.gpu,
    required this.showDivider,
    required this.showModel,
    required this.onTap,
  });

  final int index;
  final DerivedGpu gpu;
  final bool showDivider;
  final bool showModel;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final tempColor = gpu.level == TempLevel.crit
        ? c.badText
        : (gpu.level == TempLevel.warn ? c.amberText : c.text);
    final hashText = (gpu.hashrateHS != null && gpu.hashrateHS! > 0)
        ? formatHashrate(gpu.hashrateHS)
        : '—';

    return InkWell(
      onTap: onTap,
      child: DecoratedBox(
        decoration: BoxDecoration(
          border: showDivider
              ? Border(bottom: BorderSide(color: c.divider, width: 0.6))
              : null,
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
          child: Row(
            children: [
              Expanded(
                flex: 24,
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      'GPU $index',
                      style: OasisTheme.tabularStyle.copyWith(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                        color: c.text,
                      ),
                    ),
                    if (showModel) ...[
                      Text(
                        gpu.model,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(fontSize: 11, color: c.muted),
                      ),
                      if (gpu.busId.isNotEmpty)
                        Text(
                          gpu.busId,
                          style: OasisTheme.tabularStyle
                              .copyWith(fontSize: 10.5, color: c.faint),
                        ),
                    ],
                  ],
                ),
              ),
              Expanded(
                flex: 19,
                child: Text(
                  hashText,
                  textAlign: TextAlign.right,
                  style: OasisTheme.tabularStyle.copyWith(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                    color: (gpu.hashrateHS != null && gpu.hashrateHS! > 0)
                        ? c.rate
                        : c.muted,
                  ),
                ),
              ),
              Expanded(
                flex: 13,
                child: Text(
                  gpu.tempC != null ? '${gpu.tempC!.round()}°' : '—',
                  textAlign: TextAlign.right,
                  style: OasisTheme.tabularStyle.copyWith(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w500,
                    color: tempColor,
                  ),
                ),
              ),
              Expanded(
                flex: 12,
                child: Text(
                  gpu.fanPct != null ? '${gpu.fanPct!.round()}%' : '—',
                  textAlign: TextAlign.right,
                  style: OasisTheme.tabularStyle.copyWith(
                    fontSize: 12.5,
                    color: c.text2,
                  ),
                ),
              ),
              Expanded(
                flex: 15,
                child: Text(
                  gpu.powerW != null ? '${gpu.powerW!.round()}W' : '—',
                  textAlign: TextAlign.right,
                  style: OasisTheme.tabularStyle.copyWith(
                    fontSize: 12.5,
                    color: c.text2,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MetricCell extends StatelessWidget {
  const _MetricCell(this.label, this.value, {this.color});
  final String label;
  final String value;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: TextStyle(fontSize: 10, color: c.faint)),
        const SizedBox(height: 2),
        FittedBox(
          fit: BoxFit.scaleDown,
          alignment: Alignment.centerLeft,
          child: Text(
            value,
            style: OasisTheme.monoStyle.copyWith(
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
              color: color ?? c.text,
            ),
          ),
        ),
      ],
    );
  }
}

class _MinersTab extends ConsumerStatefulWidget {
  const _MinersTab({required this.row, required this.onOpenTerminal});
  final DerivedMachine row;
  final VoidCallback onOpenTerminal;

  @override
  ConsumerState<_MinersTab> createState() => _MinersTabState();
}

class _MinersTabState extends ConsumerState<_MinersTab>
    with AutomaticKeepAliveClientMixin {
  String? _logInst;
  String? _log;
  bool _loadingLog = false;
  int _logReqId = 0;

  @override
  bool get wantKeepAlive => true;

  Future<void> _loadLog(String instance) async {
    final reqId = ++_logReqId;
    setState(() {
      _logInst = instance;
      _loadingLog = true;
    });
    try {
      final api = ref.read(oasisApiProvider);
      if (api == null) return;
      final text = await api.getInstanceLog(widget.row.id, instance);
      if (mounted && reqId == _logReqId) setState(() => _log = text);
    } catch (e) {
      if (mounted && reqId == _logReqId) setState(() => _log = '读取日志失败：$e');
    } finally {
      if (mounted && reqId == _logReqId) setState(() => _loadingLog = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    super.build(context);
    final c = context.c;
    final readOnly = ref.watch(isReadOnlyProvider);
    final list = (widget.row.raw.mining ?? const [])
        .whereType<Map<String, dynamic>>()
        .toList();
    if (list.isEmpty) {
      return EmptyHint(
        widget.row.online ? '这台矿机还没有托管矿工，请先应用飞行表' : '矿机离线，暂无矿工状态',
      );
    }

    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        for (final inst in list) ...[
          Builder(builder: (_) {
            final name = (inst['instance'] as String?) ?? 'default';
            final miner = (inst['miner_name'] as String?) ?? name;
            final phase = (inst['phase'] as String?) ?? '';
            final alive = inst['process_alive'] == true || phase == 'running';
            final stats = inst['stats'] as Map<String, dynamic>?;
            final hs = (stats?['hashrate_hs'] as num?)?.toDouble();
            final coin = ((stats?['coin'] as String?) ??
                    (inst['configured_coin'] as String?) ??
                    '?')
                .toUpperCase();
            final accepted = stats?['accepted'];
            final rejected = stats?['rejected'];
            final connected = stats?['connected'] as bool?;
            final pool = (inst['pool'] as String?) ??
                (inst['sheet_name'] as String?) ??
                '';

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
                          dimension: 36,
                          child: Center(
                            child: Text(
                              coin,
                              style: OasisTheme.monoStyle.copyWith(
                                color: c.rate,
                                fontWeight: FontWeight.w700,
                                fontSize: 11,
                              ),
                            ),
                          ),
                        ),
                      ),
                      const SizedBox(width: 10),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text('$name · $miner',
                                style: const TextStyle(
                                    fontWeight: FontWeight.w600)),
                            if (pool.isNotEmpty)
                              Text(
                                pool,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(fontSize: 12, color: c.muted),
                              ),
                          ],
                        ),
                      ),
                      StatusTag(
                        alive ? '运行中' : '已停止',
                        fg: alive ? c.okText : c.text2,
                        bg: alive ? c.okBg : c.greyBg,
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Row(
                    children: [
                      Expanded(
                        child: _MetricCell(
                          '算力',
                          hs != null ? formatHashrate(hs) : '—',
                          color: c.rate,
                        ),
                      ),
                      Expanded(
                        child: _MetricCell(
                          '接受 / 拒绝',
                          accepted == null ? '—' : '$accepted / ${rejected ?? 0}',
                        ),
                      ),
                      Expanded(
                        child: _MetricCell(
                          '矿池连接',
                          connected == null
                              ? '—'
                              : (connected ? '已连接' : '断开'),
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 12),
                  Row(
                    children: [
                      if (!readOnly) ...[
                        Expanded(
                          child: OutlinedButton(
                            onPressed: () => dispatchOasisJob(
                              context,
                              ref,
                              kind: 'miner',
                              action: {
                                'action': alive ? 'stop' : 'start',
                                'instance': name,
                              },
                              targets: [widget.row],
                              successLabel:
                                  '已提交：${alive ? '停止' : '启动'} $name',
                            ),
                            child: Text(alive ? '停止' : '启动'),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: OutlinedButton(
                            onPressed: () => dispatchOasisJob(
                              context,
                              ref,
                              kind: 'miner',
                              action: {
                                'action': 'restart',
                                'instance': name,
                              },
                              targets: [widget.row],
                              successLabel: '已提交：重启 $name',
                            ),
                            child: const Text('重启'),
                          ),
                        ),
                        const SizedBox(width: 8),
                      ],
                      Expanded(
                        child: OutlinedButton(
                          onPressed: () => _loadLog(name),
                          child: const Text('日志'),
                        ),
                      ),
                    ],
                  ),
                  if (!readOnly)
                    Align(
                      alignment: Alignment.centerRight,
                      child: TextButton.icon(
                        onPressed: widget.onOpenTerminal,
                        icon: const Icon(Icons.terminal_rounded, size: 18),
                        label: const Text('交互终端'),
                      ),
                    ),
                ],
              ),
            );
          }),
          const SizedBox(height: 12),
        ],
        if (_logInst != null) ...[
          SectionLabel(
            '矿工日志 · $_logInst',
            trailing: IconButton(
              icon: const Icon(Icons.refresh_rounded, size: 18),
              onPressed: _loadingLog ? null : () => _loadLog(_logInst!),
            ),
          ),
          DecoratedBox(
            decoration: BoxDecoration(
              color: const Color(0xFF0B0D10),
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: c.divider),
            ),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: _loadingLog && _log == null
                  ? const Center(child: CircularProgressIndicator())
                  : SelectableText(
                      (_log ?? '').isEmpty ? '(暂无日志输出)' : _log!,
                      style: OasisTheme.monoStyle.copyWith(
                        fontSize: 11,
                        height: 1.6,
                        color: const Color(0xFFB9C3CC),
                      ),
                    ),
            ),
          ),
        ],
      ],
    );
  }
}

class _OverclockTab extends ConsumerStatefulWidget {
  const _OverclockTab({required this.row});
  final DerivedMachine row;

  @override
  ConsumerState<_OverclockTab> createState() => _OverclockTabState();
}

class _OverclockTabState extends ConsumerState<_OverclockTab>
    with AutomaticKeepAliveClientMixin {
  final _coreCtrl = TextEditingController();
  final _memCtrl = TextEditingController();
  final _plCtrl = TextEditingController();
  final _fanCtrl = TextEditingController();
  final _targetTempCtrl = TextEditingController();
  final _minFanCtrl = TextEditingController();
  final _maxFanCtrl = TextEditingController();
  bool _afEnabled = false;
  bool _savingOc = false;
  bool _savingAf = false;
  bool _initialized = false;
  bool _dirty = false;

  @override
  bool get wantKeepAlive => true;

  @override
  void didUpdateWidget(covariant _OverclockTab oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!_dirty &&
        (oldWidget.row.raw.ocProfile != widget.row.raw.ocProfile ||
            oldWidget.row.raw.autofan != widget.row.raw.autofan)) {
      _initialized = false;
      _initFields();
    }
  }

  @override
  void dispose() {
    _coreCtrl.dispose();
    _memCtrl.dispose();
    _plCtrl.dispose();
    _fanCtrl.dispose();
    _targetTempCtrl.dispose();
    _minFanCtrl.dispose();
    _maxFanCtrl.dispose();
    super.dispose();
  }

  void _initFields() {
    if (_initialized) return;
    _initialized = true;
    final oc = widget.row.raw.ocProfile ?? const {};
    final nv = (oc['nvidia'] as Map<String, dynamic>?) ?? oc;
    _coreCtrl.text =
        '${nv['core_offset_mhz'] ?? nv['core_clock_offset'] ?? nv['core_offset'] ?? ''}';
    _memCtrl.text =
        '${nv['mem_offset_mhz'] ?? nv['mem_clock_offset'] ?? nv['mem_offset'] ?? ''}';
    _plCtrl.text = '${nv['power_limit_w'] ?? nv['pl'] ?? ''}';
    _fanCtrl.text = '${nv['fan_pct'] ?? nv['fan'] ?? ''}';

    final af = widget.row.raw.autofan ?? const {};
    _afEnabled = af['enabled'] == true;
    _targetTempCtrl.text = '${af['target_core_temp_c'] ?? 65}';
    _minFanCtrl.text = '${af['min_fan_pct'] ?? 30}';
    _maxFanCtrl.text = '${af['max_fan_pct'] ?? 95}';
  }

  @override
  void initState() {
    super.initState();
    for (final ctrl in [
      _coreCtrl,
      _memCtrl,
      _plCtrl,
      _fanCtrl,
      _targetTempCtrl,
      _minFanCtrl,
      _maxFanCtrl,
    ]) {
      ctrl.addListener(() {
        if (_initialized) _dirty = true;
      });
    }
  }

  List<int> _parseIntList(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return const [];
    final out = <int>[];
    for (final part in trimmed.split(RegExp(r'[\s,]+'))) {
      final v = int.tryParse(part);
      if (v != null) out.add(v);
    }
    return out;
  }

  Future<void> _applyOc({String? templateId, Map<String, dynamic>? cfg}) async {
    final api = ref.read(oasisApiProvider);
    if (api == null) return;
    setState(() => _savingOc = true);
    try {
      Map<String, dynamic> profile;
      if (cfg != null) {
        profile = cfg;
      } else {
        final existing =
            Map<String, dynamic>.from(widget.row.raw.ocProfile ?? const {});
        final existingNv = existing['nvidia'] is Map<String, dynamic>
            ? Map<String, dynamic>.from(
                existing['nvidia'] as Map<String, dynamic>)
            : <String, dynamic>{};
        final existingPerGpu = existingNv['per_gpu'] is Map<String, dynamic>
            ? Map<String, dynamic>.from(
                existingNv['per_gpu'] as Map<String, dynamic>)
            : <String, dynamic>{};

        void applyField(String key, String raw) {
          final vals = _parseIntList(raw);
          if (vals.isEmpty) {
            existingNv.remove(key);
          } else if (vals.length == 1) {
            existingNv[key] = vals.first;
          } else {
            existingNv.remove(key);
            for (var i = 0; i < vals.length; i++) {
              final gKey = '$i';
              final gMap = existingPerGpu[gKey] is Map<String, dynamic>
                  ? Map<String, dynamic>.from(
                      existingPerGpu[gKey] as Map<String, dynamic>)
                  : <String, dynamic>{};
              gMap[key] = vals[i];
              existingPerGpu[gKey] = gMap;
            }
          }
        }

        applyField('core_offset_mhz', _coreCtrl.text);
        applyField('mem_offset_mhz', _memCtrl.text);
        applyField('power_limit_w', _plCtrl.text);
        applyField('fan_pct', _fanCtrl.text);
        if (existingPerGpu.isNotEmpty) {
          existingNv['per_gpu'] = existingPerGpu;
        }
        profile = {
          ...existing,
          'enabled': true,
          'nvidia': existingNv,
        };
      }
      await api.updateMachineOC(
        widget.row.id,
        templateId: templateId,
        profile: profile,
        applyNow: true,
      );
      _dirty = false;
      if (mounted) {
        showOasisSnack(context, '已保存并下发超频参数');
        ref.invalidate(machineDetailProvider(widget.row.id));
      }
    } catch (e) {
      if (mounted) showOasisSnack(context, '超频应用失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _savingOc = false);
    }
  }

  Future<void> _saveAutofan() async {
    final api = ref.read(oasisApiProvider);
    if (api == null) return;
    setState(() => _savingAf = true);
    try {
      final existing =
          Map<String, dynamic>.from(widget.row.raw.autofan ?? const {});
      await api.updateMachineAutofan(widget.row.id, {
        ...existing,
        'enabled': _afEnabled,
        'target_core_temp_c': int.tryParse(_targetTempCtrl.text.trim()) ?? 65,
        'min_fan_pct': int.tryParse(_minFanCtrl.text.trim()) ?? 30,
        'max_fan_pct': int.tryParse(_maxFanCtrl.text.trim()) ?? 95,
      });
      _dirty = false;
      if (mounted) {
        showOasisSnack(context, 'AutoFan 温控设置已保存');
        ref.invalidate(machineDetailProvider(widget.row.id));
      }
    } catch (e) {
      if (mounted) showOasisSnack(context, '保存 AutoFan 失败：$e', isError: true);
    } finally {
      if (mounted) setState(() => _savingAf = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    super.build(context);
    _initFields();
    final c = context.c;
    final readOnly = ref.watch(isReadOnlyProvider);
    final tplAsync = ref.watch(ocTemplatesProvider(widget.row.farmId));

    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        if (readOnly) ...[
          NoticeBox(
            '当前为只读账号，仅支持查看超频与温控配置，不支持修改或下发。',
            fg: c.blueText,
            bg: c.blueBg,
            border: c.isDark ? const Color(0xFF26405C) : c.blue,
            icon: Icons.visibility_outlined,
          ),
          const SizedBox(height: 8),
        ],
        const SectionLabel('超频模板快捷应用'),
        tplAsync.when(
          loading: () => const OasisPanel(
            child: Center(child: CircularProgressIndicator()),
          ),
          error: (e, _) => NoticeBox('读取模板失败：$e'),
          data: (templates) => templates.isEmpty
              ? OasisPanel(
                  child: Text('暂无超频模板，可在下方手动填写参数',
                      style: TextStyle(color: c.muted, fontSize: 13)),
                )
              : OasisPanel(
                  padding: EdgeInsets.zero,
                  child: Column(
                    children: [
                      for (int i = 0; i < templates.length; i++) ...[
                        if (i > 0) const Divider(height: 1),
                        ListTile(
                          title: Text(templates[i].name),
                          subtitle: templates[i].description.isNotEmpty
                              ? Text(templates[i].description,
                                  style: TextStyle(fontSize: 12, color: c.muted))
                              : null,
                          trailing: TextButton(
                            onPressed: (readOnly || _savingOc)
                                ? null
                                : () => _applyOc(
                                      templateId: templates[i].id,
                                      cfg: templates[i].config,
                                    ),
                            child: Text(readOnly ? '只读' : '应用'),
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
        ),
        const SectionLabel('GPU 超频参数（空格分隔多卡，单值全局）'),
        OasisPanel(
          child: Column(
            children: [
              TextField(
                controller: _coreCtrl,
                style: OasisTheme.monoStyle,
                decoration: const InputDecoration(
                  labelText: '核心频率偏移 (MHz)',
                  hintText: '例如：150 或 0 150 200',
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _memCtrl,
                style: OasisTheme.monoStyle,
                decoration: const InputDecoration(
                  labelText: '显存频率偏移 (MHz)',
                  hintText: '例如：2000',
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _plCtrl,
                style: OasisTheme.monoStyle,
                decoration: const InputDecoration(
                  labelText: '功耗上限 PL (W)',
                  hintText: '例如：180',
                ),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _fanCtrl,
                style: OasisTheme.monoStyle,
                decoration: const InputDecoration(
                  labelText: '固定风扇转速 (%)',
                  hintText: '留空交由 AutoFan 控制',
                ),
              ),
              const SizedBox(height: 14),
              SizedBox(
                width: double.infinity,
                child: FilledButton(
                  onPressed: (readOnly || _savingOc) ? null : _applyOc,
                  child: Text(readOnly ? '只读账号无法修改超频' : '应用超频'),
                ),
              ),
            ],
          ),
        ),
        const SectionLabel('AutoFan 智能温控'),
        OasisPanel(
          child: Column(
            children: [
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                title: const Text('启用 AutoFan'),
                subtitle: Text('按目标核心温度自动调整风扇转速',
                    style: TextStyle(fontSize: 12, color: c.muted)),
                value: _afEnabled,
                onChanged: readOnly
                    ? null
                    : (v) => setState(() {
                          _afEnabled = v;
                          _dirty = true;
                        }),
              ),
              const SizedBox(height: 8),
              Row(
                children: [
                  Expanded(
                    child: TextField(
                      controller: _targetTempCtrl,
                      keyboardType: TextInputType.number,
                      style: OasisTheme.monoStyle,
                      decoration: const InputDecoration(labelText: '目标温度 °C'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _minFanCtrl,
                      keyboardType: TextInputType.number,
                      style: OasisTheme.monoStyle,
                      decoration: const InputDecoration(labelText: '最低风扇 %'),
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: TextField(
                      controller: _maxFanCtrl,
                      keyboardType: TextInputType.number,
                      style: OasisTheme.monoStyle,
                      decoration: const InputDecoration(labelText: '最高风扇 %'),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 14),
              SizedBox(
                width: double.infinity,
                child: OutlinedButton(
                  onPressed: (readOnly || _savingAf) ? null : _saveAutofan,
                  child: Text(readOnly ? '只读账号无法修改温控' : '保存 AutoFan 设置'),
                ),
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _StatsTab extends ConsumerStatefulWidget {
  const _StatsTab({required this.machineId});
  final String machineId;

  @override
  ConsumerState<_StatsTab> createState() => _StatsTabState();
}

class _StatsTabState extends ConsumerState<_StatsTab>
    with AutomaticKeepAliveClientMixin {
  int _hours = 1;

  @override
  bool get wantKeepAlive => true;

  @override
  Widget build(BuildContext context) {
    super.build(context);
    final c = context.c;
    final histAsync = ref.watch(
      machineHistoryProvider((machineId: widget.machineId, hours: _hours)),
    );

    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        SegmentedButton<int>(
          showSelectedIcon: false,
          segments: const [
            ButtonSegment(value: 1, label: Text('1 小时')),
            ButtonSegment(value: 6, label: Text('6 小时')),
            ButtonSegment(value: 24, label: Text('24 小时')),
            ButtonSegment(value: 168, label: Text('7 天')),
          ],
          selected: {_hours},
          onSelectionChanged: (v) => setState(() => _hours = v.first),
        ),
        const SizedBox(height: 12),
        histAsync.when(
          loading: () => const Padding(
            padding: EdgeInsets.all(40),
            child: Center(child: CircularProgressIndicator()),
          ),
          error: (e, _) => NoticeBox('读取历史数据失败：$e'),
          data: (hist) {
            final rates = <double>[];
            for (final s in hist.mining) {
              if (s.data is List) {
                double sum = 0;
                for (final inst in s.data as List) {
                  if (inst is Map<String, dynamic>) {
                    final hs = (inst['stats'] as Map?)?['hashrate_hs'];
                    if (hs is num && hs.isFinite) sum += hs.toDouble();
                  }
                }
                rates.add(sum);
              }
            }
            final temps = <double>[];
            final powers = <double>[];
            for (final s in hist.system) {
              if (s.data is Map<String, dynamic>) {
                final m = s.data as Map<String, dynamic>;
                double? maxT = (m['cpu_temp_c'] as num?)?.toDouble();
                double pw = (m['cpu_power_w'] as num?)?.toDouble() ?? 0;
                var hasPw = m['cpu_power_w'] is num;
                final gpus = m['gpus'];
                if (gpus is List) {
                  for (final g in gpus) {
                    if (g is! Map<String, dynamic>) continue;
                    final t = (g['temp_c'] as num?)?.toDouble();
                    if (t != null && (maxT == null || t > maxT)) maxT = t;
                    final gp = (g['power_w'] as num?)?.toDouble();
                    if (gp != null) {
                      pw += gp;
                      hasPw = true;
                    }
                  }
                }
                if (maxT != null) temps.add(maxT);
                if (hasPw) powers.add(pw);
              }
            }

            return Column(
              children: [
                _ChartCard('算力', rates, c.accent, formatHashrate),
                const SizedBox(height: 12),
                _ChartCard('最高温度', temps, c.chartTemp,
                    (v) => v == null ? '—' : '${v.round()}°C'),
                const SizedBox(height: 12),
                _ChartCard('总功耗', powers, c.blue,
                    (v) => v == null ? '—' : '${v.round()} W'),
              ],
            );
          },
        ),
      ],
    );
  }
}

class _ChartCard extends StatelessWidget {
  const _ChartCard(this.title, this.ys, this.color, this.fmt);
  final String title;
  final List<double> ys;
  final Color color;
  final String Function(double?) fmt;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final last = ys.isEmpty ? null : ys.last;
    final minV = ys.isEmpty ? null : ys.reduce((a, b) => a < b ? a : b);
    final maxV = ys.isEmpty ? null : ys.reduce((a, b) => a > b ? a : b);

    return OasisPanel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(title,
                    style: const TextStyle(fontWeight: FontWeight.w600)),
              ),
              Text(
                fmt(last),
                style: OasisTheme.monoStyle.copyWith(fontSize: 13, color: color),
              ),
            ],
          ),
          const SizedBox(height: 8),
          ys.length < 2
              ? SizedBox(
                  height: 104,
                  child: Center(
                    child: Text('这段时间数据不足',
                        style: TextStyle(color: c.muted, fontSize: 12)),
                  ),
                )
              : OasisLineChart(ys: ys, color: color),
          if (ys.isNotEmpty) ...[
            const SizedBox(height: 6),
            Row(
              children: [
                Expanded(
                  child: Text(
                    '最低 ${fmt(minV)}',
                    style: OasisTheme.monoStyle
                        .copyWith(fontSize: 11, color: c.muted),
                  ),
                ),
                Text(
                  '最高 ${fmt(maxV)}',
                  style: OasisTheme.monoStyle
                      .copyWith(fontSize: 11, color: c.muted),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}

class _ActivityTab extends ConsumerStatefulWidget {
  const _ActivityTab({required this.machineId});
  final String machineId;

  @override
  ConsumerState<_ActivityTab> createState() => _ActivityTabState();
}

class _ActivityTabState extends ConsumerState<_ActivityTab>
    with AutomaticKeepAliveClientMixin {
  String _filter = 'all';

  @override
  bool get wantKeepAlive => true;

  @override
  Widget build(BuildContext context) {
    super.build(context);
    final c = context.c;
    final msgAsync = ref.watch(machineMessagesProvider(widget.machineId));

    return msgAsync.when(
      loading: () => const Center(child: CircularProgressIndicator()),
      error: (e, _) => EmptyHint('读取事件失败：$e'),
      data: (items) {
        final shown = items.where((m) => switch (_filter) {
              'warn' => m.level == 'warning' || m.level == 'error',
              'job' => m.source == 'job',
              'audit' => m.source == 'audit',
              _ => true,
            }).toList();

        return RefreshIndicator(
          onRefresh: () async =>
              ref.invalidate(machineMessagesProvider(widget.machineId)),
          child: ListView.builder(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
            itemCount: shown.length + 1,
            itemBuilder: (_, index) {
              if (index == 0) {
                return SizedBox(
                  height: 44,
                  child: ListView(
                    scrollDirection: Axis.horizontal,
                    children: [
                      for (final f in const [
                        ('all', '全部'),
                        ('warn', '告警与错误'),
                        ('job', '任务'),
                        ('audit', '审计'),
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
                );
              }
              final m = shown[index - 1];
              final dotColor = switch (m.level) {
                'error' => c.bad,
                'warning' => c.amber,
                'success' => c.ok,
                _ => c.blue,
              };
              return Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Padding(
                      padding: const EdgeInsets.only(top: 5, right: 12),
                      child: StatusDot(dotColor, size: 10),
                    ),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(m.message,
                              style: const TextStyle(fontSize: 13, height: 1.45)),
                          const SizedBox(height: 3),
                          Text(
                            '${formatAgo(m.at)} · ${m.source}${m.instance == null ? '' : ' · ${m.instance}'}',
                            style: TextStyle(fontSize: 12, color: c.muted),
                          ),
                        ],
                      ),
                    ),
                  ],
                ),
              );
            },
          ),
        );
      },
    );
  }
}

class _BmcTab extends ConsumerWidget {
  const _BmcTab({required this.row});
  final DerivedMachine row;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final c = context.c;
    final readOnly = ref.watch(isReadOnlyProvider);
    if (!row.hasBmc) {
      return const EmptyHint(
        '这台矿机尚未配置 BMC（IPMI / Redfish）。\n在 Web 管理端的矿机设置中添加带外管理参数后可查看传感器、BIOS 与远程开关机。',
        icon: Icons.power_off_outlined,
      );
    }

    final sensorsAsync = ref.watch(bmcSensorsProvider(row.id));
    final biosAsync = ref.watch(biosSnapshotProvider(row.id));
    final powerState = (row.powerState ?? '—').toLowerCase();
    final isOn = powerState == 'on';

    return RefreshIndicator(
      onRefresh: () async {
        ref.invalidate(bmcSensorsProvider(row.id));
        ref.invalidate(biosSnapshotProvider(row.id));
      },
      child: ListView(
        physics: OasisMotion.scrollPhysics,
        scrollCacheExtent: const ScrollCacheExtent.pixels(600),
        padding: const EdgeInsets.all(16),
        children: [
          OasisPanel(
            child: Row(
              children: [
                Icon(Icons.power_settings_new_rounded,
                    color: isOn ? c.okText : c.muted, size: 30),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        isOn
                            ? '已开机'
                            : (powerState == 'off' ? '已关机' : powerState),
                        style: const TextStyle(
                            fontSize: 16, fontWeight: FontWeight.w600),
                      ),
                      Text(
                        row.bmcOnline ? 'BMC 在线' : 'BMC 已配置',
                        style: TextStyle(fontSize: 12, color: c.muted),
                      ),
                    ],
                  ),
                ),
                Text(
                  row.powerW != null ? '${row.powerW!.round()} W' : '—',
                  style: OasisTheme.monoStyle
                      .copyWith(fontSize: 18, fontWeight: FontWeight.w600),
                ),
              ],
            ),
          ),
          if (!readOnly) ...[
            const SizedBox(height: 12),
            OutlinedButton.icon(
              onPressed: () => showBatchActionSheet(context, ref, [row]),
              icon: Icon(Icons.bolt_rounded, color: c.accent),
              label: const Text('开机 / 关机 / 强制重启…'),
            ),
          ],
          const SectionLabel('BMC 传感器'),
          sensorsAsync.when(
            loading: () => const OasisPanel(
              child: Center(child: CircularProgressIndicator()),
            ),
            error: (e, _) => NoticeBox('读取传感器失败：$e'),
            data: (sensors) => sensors.isEmpty
                ? OasisPanel(
                    child: Text('暂无传感器读数',
                        style: TextStyle(color: c.muted, fontSize: 13)),
                  )
                : OasisPanel(
                    padding:
                        const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
                    child: Column(
                      children: [
                        for (final s in sensors)
                          KeyValueRow(
                            s.name,
                            '${s.reading} ${s.unit}',
                            valueStyle: OasisTheme.monoStyle.copyWith(
                              fontSize: 13,
                              color: s.health == 'OK' ? c.text : c.amberText,
                            ),
                          ),
                      ],
                    ),
                  ),
          ),
          const SectionLabel('BIOS 快照'),
          biosAsync.when(
            loading: () => const OasisPanel(
              child: Center(child: CircularProgressIndicator()),
            ),
            error: (e, _) => NoticeBox('读取 BIOS 失败：$e'),
            data: (snap) {
              if (snap == null) {
                return OasisPanel(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text('尚未采集 BIOS 快照',
                          style: TextStyle(color: c.muted, fontSize: 13)),
                      if (!readOnly) ...[
                        const SizedBox(height: 8),
                        OutlinedButton(
                          onPressed: () => dispatchOasisJob(
                            context,
                            ref,
                            kind: 'bios_read',
                            action: const {},
                            targets: [row],
                            successLabel: '已提交读取 BIOS 任务',
                          ),
                          child: const Text('读取 BIOS'),
                        ),
                      ],
                    ],
                  ),
                );
              }
              final settings = (snap['settings'] as List<dynamic>? ?? const [])
                  .whereType<Map<String, dynamic>>()
                  .take(20)
                  .toList();
              return OasisPanel(
                padding:
                    const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
                child: Column(
                  children: [
                    for (final s in settings)
                      KeyValueRow(
                        '${s['name'] ?? s['id'] ?? ''}',
                        '${s['value'] ?? ''}',
                        valueStyle: OasisTheme.monoStyle.copyWith(fontSize: 12),
                      ),
                  ],
                ),
              );
            },
          ),
        ],
      ),
    );
  }
}
