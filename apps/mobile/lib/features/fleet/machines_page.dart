import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show ScrollCacheExtent;
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../core/providers.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../machine/machine_detail_page.dart';
import 'batch_sheet.dart';
import 'fleet_model.dart';

enum _MachineFilter { all, online, offline, problem }

const _filterLabels = {
  _MachineFilter.all: '全部',
  _MachineFilter.online: '在线',
  _MachineFilter.offline: '掉线',
  _MachineFilter.problem: '有问题',
};

const double _rowExtent = 72.0;

class MachinesPage extends ConsumerStatefulWidget {
  const MachinesPage({super.key});

  @override
  ConsumerState<MachinesPage> createState() => _MachinesPageState();
}

class _MachinesPageState extends ConsumerState<MachinesPage> {
  final _searchCtrl = TextEditingController();
  _MachineFilter _filter = _MachineFilter.all;
  String _query = '';
  final Set<String> _selected = {};
  bool _selecting = false;

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  bool _matches(DerivedMachine r) {
    switch (_filter) {
      case _MachineFilter.online:
        if (!r.online) return false;
      case _MachineFilter.offline:
        if (r.online) return false;
      case _MachineFilter.problem:
        if (!r.hasIssue) return false;
      case _MachineFilter.all:
        break;
    }
    if (_query.isEmpty) return true;
    final q = _query;
    return r.name.toLowerCase().contains(q) ||
        r.host.toLowerCase().contains(q) ||
        r.groupName.toLowerCase().contains(q) ||
        r.localIps.any((ip) => ip.contains(q)) ||
        r.gpus.any((g) => g.model.toLowerCase().contains(q));
  }

  void _toggle(String id) => setState(() {
        if (!_selected.remove(id)) _selected.add(id);
        _selecting = _selected.isNotEmpty;
      });

  void _endSelection() => setState(() {
        _selected.clear();
        _selecting = false;
      });

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    ref.listen<List<DerivedMachine>>(scopedFleetProvider, (_, next) {
      if (_selected.isEmpty) return;
      final ids = {for (final r in next) r.id};
      if (_selected.any((id) => !ids.contains(id))) {
        setState(() {
          _selected.removeWhere((id) => !ids.contains(id));
          _selecting = _selected.isNotEmpty;
        });
      }
    });
    final fleetState = ref.watch(fleetProvider.select(
      (a) => (isLoading: a.isLoading && !a.hasValue, error: a.hasValue ? null : a.error),
    ));
    final allRows = ref.watch(scopedFleetProvider);
    final readOnly = ref.watch(isReadOnlyProvider);

    if (fleetState.isLoading) {
      return Scaffold(
        appBar: AppBar(title: const Text('矿机')),
        body: const Center(child: CircularProgressIndicator()),
      );
    }
    if (fleetState.error != null) {
      return Scaffold(
        appBar: AppBar(title: const Text('矿机')),
        body: EmptyHint('连接主控失败：${fleetState.error}',
            icon: Icons.cloud_off_outlined),
      );
    }
    final rows = allRows.where(_matches).toList(growable: false);
    final onlineCount = allRows.where((r) => r.online).length;
    final offlineCount = allRows.length - onlineCount;
    final problemCount = allRows.where((r) => r.hasIssue).length;

    int countFor(_MachineFilter f) => switch (f) {
          _MachineFilter.all => allRows.length,
          _MachineFilter.online => onlineCount,
          _MachineFilter.offline => offlineCount,
          _MachineFilter.problem => problemCount,
        };

    final bottomPad = OasisResponsive.bottomScrollPadding(context);
    return Builder(
      builder: (_) {
        return PopScope(
          canPop: !_selecting,
          onPopInvokedWithResult: (didPop, _) {
            if (!didPop) _endSelection();
          },
          child: Scaffold(
            appBar: _selecting
                ? AppBar(
                    leading: OasisBackButton(
                      onBack: _endSelection,
                      tooltip: '退出多选',
                    ),
                    title: Text('已选 ${_selected.length} 台'),
                    actions: [
                      TextButton(
                        onPressed: () => setState(
                          () => _selected.addAll(rows.map((r) => r.id)),
                        ),
                        child: const Text('全选'),
                      ),
                      IconButton(
                        tooltip: '批量操作',
                        onPressed: _selected.isEmpty
                            ? null
                            : () => showBatchActionSheet(
                                  context,
                                  ref,
                                  allRows
                                      .where((r) => _selected.contains(r.id))
                                      .toList(),
                                  onDone: _endSelection,
                                ),
                        icon: Icon(Icons.bolt_rounded, color: c.accent),
                      ),
                    ],
                  )
                : AppBar(
                    title: Text.rich(
                      TextSpan(
                        children: [
                          const TextSpan(text: '矿机 '),
                          TextSpan(
                            text: '${allRows.length}',
                            style: OasisTheme.monoStyle.copyWith(
                              fontSize: 14,
                              color: c.muted,
                              fontWeight: FontWeight.w400,
                            ),
                          ),
                        ],
                      ),
                    ),
                    actions: readOnly
                        ? null
                        : [
                            IconButton(
                              tooltip: '接入矿机',
                              onPressed: () => showFarmEnrollSheet(context, ref),
                              icon: const Icon(Icons.add),
                            ),
                            IconButton(
                              tooltip: '多选',
                              onPressed: () => setState(() => _selecting = true),
                              icon: const Icon(Icons.checklist_rounded),
                            ),
                          ],
                  ),
            body: AdaptiveWidthFrame(
              child: Column(
                children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
                  child: TextField(
                    controller: _searchCtrl,
                    onChanged: (v) =>
                        setState(() => _query = v.trim().toLowerCase()),
                    decoration: InputDecoration(
                      hintText: '搜索名称、IP、分组、显卡',
                      prefixIcon: Icon(Icons.search, color: c.muted, size: 20),
                      suffixIcon: _query.isEmpty
                          ? null
                          : IconButton(
                              tooltip: '清除',
                              onPressed: () => setState(() {
                                _searchCtrl.clear();
                                _query = '';
                              }),
                              icon: const Icon(Icons.close, size: 18),
                            ),
                    ),
                  ),
                ),
                SizedBox(
                  height: 36,
                  child: ListView(
                    scrollDirection: Axis.horizontal,
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    children: [
                      for (final f in _MachineFilter.values)
                        GestureDetector(
                          behavior: HitTestBehavior.opaque,
                          onTap: () => setState(() => _filter = f),
                          child: Padding(
                            padding: const EdgeInsets.only(right: 20),
                            child: Column(
                              mainAxisAlignment: MainAxisAlignment.center,
                              children: [
                                Text(
                                  '${_filterLabels[f]} ${countFor(f)}',
                                  style: OasisTheme.tabularStyle.copyWith(
                                    fontSize: 13.5,
                                    fontWeight: _filter == f
                                        ? FontWeight.w600
                                        : FontWeight.w400,
                                    color: _filter == f ? c.text : c.muted,
                                  ),
                                ),
                                const SizedBox(height: 5),
                                Container(
                                  width: 22,
                                  height: 2,
                                  decoration: BoxDecoration(
                                    color: _filter == f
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
                const SizedBox(height: 8),
                Expanded(
                  child: rows.isEmpty
                      ? EmptyHint(
                          allRows.isEmpty
                              ? '还没有矿机，点右上角 ＋ 复制 Ubuntu 接入命令'
                              : '没有符合条件的矿机',
                        )
                      : RefreshIndicator(
                          onRefresh: () =>
                              ref.read(fleetProvider.notifier).refresh(),
                          child: ListView.builder(
                            physics: OasisMotion.scrollPhysics,
                            scrollCacheExtent: const ScrollCacheExtent.pixels(600),
                            padding: EdgeInsets.only(bottom: bottomPad),
                            itemExtent: _rowExtent,
                            itemCount: rows.length,
                            itemBuilder: (_, i) {
                              final r = rows[i];
                              return _MachineTile(
                                key: ValueKey(r.id),
                                row: r,
                                selecting: _selecting,
                                selected: _selected.contains(r.id),
                                onTap: () => _selecting
                                    ? _toggle(r.id)
                                    : pushOasisPage(
                                        context,
                                        MachineDetailPage(machineId: r.id),
                                      ),
                                onLongPress:
                                    readOnly ? null : () => _toggle(r.id),
                              );
                            },
                          ),
                        ),
                ),
              ],
            ),
            ),
          ),
        );
      },
    );
  }
}

class _MachineTile extends StatelessWidget {
  const _MachineTile({
    super.key,
    required this.row,
    required this.selecting,
    required this.selected,
    required this.onTap,
    required this.onLongPress,
  });

  final DerivedMachine row;
  final bool selecting;
  final bool selected;
  final VoidCallback onTap;
  final VoidCallback? onLongPress;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final r = row;
    final look = machineLook(c, r);
    final gpuSummary = r.gpus.isNotEmpty
        ? '${r.gpus.length}×${r.gpus.first.model.replaceFirst('NVIDIA GeForce ', '')}'
        : (r.logicalCpus != null ? '${r.logicalCpus}T CPU' : '');
    final activeCoins = <String>[];
    if (r.online) {
      for (final cr in r.coinRates) {
        final sym = cr.coin.trim().toUpperCase();
        if (sym.isNotEmpty && sym != '?' && !activeCoins.contains(sym)) {
          activeCoins.add(sym);
        }
      }
    }
    final sub = !r.online
        ? (r.offlineDurationSec != null
            ? '离线 ${formatDuration(r.offlineDurationSec)}'
            : '离线')
        : r.runningInstances > 0
            ? '${activeCoins.isNotEmpty ? activeCoins.join('/') : r.minersSummary} · 运行 ${formatDuration(r.minerUptimeSec)}'
            : (gpuSummary.isNotEmpty ? gpuSummary : '未运行矿工');
    final rateText = !r.online
        ? '—'
        : r.totalHashrateHS != null && r.totalHashrateHS! > 0
            ? formatHashrate(r.totalHashrateHS)
            : (r.gpus.isNotEmpty ? '${r.gpus.length} GPU' : '—');
    final tempText = r.maxTempC != null ? '${r.maxTempC!.round()}°C' : '—';
    final powerText = r.powerW != null ? '${r.powerW!.round()} W' : '—';
    final ip = r.localIps.isNotEmpty ? r.localIps.first : r.host;

    return Material(
      color: selected ? c.accent.withValues(alpha: 0.10) : Colors.transparent,
      child: InkWell(
        onTap: onTap,
        onLongPress: onLongPress,
        child: DecoratedBox(
          decoration: BoxDecoration(
            border: Border(bottom: BorderSide(color: c.divider)),
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: Row(
              children: [
                if (selecting)
                  Padding(
                    padding: const EdgeInsets.only(right: 10),
                    child: Icon(
                      selected
                          ? Icons.check_box_rounded
                          : Icons.check_box_outline_blank_rounded,
                      color: selected ? c.accent : c.faint,
                    ),
                  )
                else
                  Padding(
                    padding: const EdgeInsets.only(right: 12),
                    child: StatusDot(look.dot),
                  ),
                Expanded(
                  child: Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Flexible(
                            child: Text(
                              r.name,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontSize: 15,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                          if (look.label != '在线') ...[
                            const SizedBox(width: 6),
                            Flexible(
                              child: FittedBox(
                                fit: BoxFit.scaleDown,
                                child: StatusTag(
                                  look.label,
                                  fg: look.fg,
                                  bg: look.bg,
                                ),
                              ),
                            ),
                          ],
                        ],
                      ),
                      const SizedBox(height: 3),
                      if (r.online && activeCoins.isNotEmpty)
                        Row(
                          children: [
                            Flexible(
                              child: Text(
                                ip,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(fontSize: 12, color: c.muted),
                              ),
                            ),
                            Text(
                              ' · ',
                              style: TextStyle(fontSize: 12, color: c.muted),
                            ),
                            for (int i = 0; i < activeCoins.length && i < 2; i++) ...[
                              if (i > 0) const SizedBox(width: 4),
                              OasisCoinIcon(symbol: activeCoins[i], size: 14),
                              const SizedBox(width: 3),
                              Text(
                                activeCoins[i],
                                style: TextStyle(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w500,
                                  color: c.text2,
                                ),
                              ),
                            ],
                            if (r.runningInstances > 0)
                              Flexible(
                                child: Text(
                                  ' · 运行 ${formatDuration(r.minerUptimeSec)}',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style:
                                      TextStyle(fontSize: 12, color: c.muted),
                                ),
                              ),
                          ],
                        )
                      else
                        Text(
                          '$ip · $sub',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 12, color: c.muted),
                        ),
                    ],
                  ),
                ),
                const SizedBox(width: 10),
                ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 116),
                  child: FittedBox(
                    fit: BoxFit.scaleDown,
                    alignment: Alignment.centerRight,
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      crossAxisAlignment: CrossAxisAlignment.end,
                      children: [
                        Text(
                          rateText,
                          style: OasisTheme.tabularStyle.copyWith(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                            color: r.online ? c.text : c.faint,
                          ),
                        ),
                        const SizedBox(height: 3),
                        Text(
                          r.online ? '$tempText · $powerText' : '—',
                          style: OasisTheme.tabularStyle.copyWith(
                            fontSize: 12,
                            color: r.tempLevel == TempLevel.crit
                                ? c.badText
                                : (r.tempLevel == TempLevel.warn
                                    ? c.amberText
                                    : c.muted),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
