import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/providers.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import 'fleet_model.dart';

Future<void> dispatchOasisJob(
  BuildContext context,
  WidgetRef ref, {
  required String kind,
  required Map<String, dynamic> action,
  required List<DerivedMachine> targets,
  required String successLabel,
  VoidCallback? onDone,
}) async {
  final api = ref.read(oasisApiProvider);
  if (api == null) return;
  try {
    await api.createJob(
      kind: kind,
      action: action,
      targets: [
        for (final r in targets) {'machine_id': r.id, 'machine_name': r.name},
      ],
      idempotencyKey: 'mob-${DateTime.now().microsecondsSinceEpoch}',
    );
    if (!context.mounted) return;
    onDone?.call();
    showOasisSnack(context, successLabel);
    ref.invalidate(jobsProvider);
  } catch (e) {
    if (context.mounted) {
      showOasisSnack(context, '提交失败：$e', isError: true);
    }
  }
}

/// V1-style 4-column batch action bottom sheet.
Future<void> showBatchActionSheet(
  BuildContext context,
  WidgetRef ref,
  List<DerivedMachine> rows, {
  VoidCallback? onDone,
}) {
  if (rows.isEmpty) return Future.value();

  Future<void> miners(String op, String label) async {
    final ok = await showOasisConfirm(
      context,
      '$label（${rows.length} 台）？',
      '将在所选矿机上提交「$label」任务。',
      action: label,
    );
    if (!ok || !context.mounted) return;
    await dispatchOasisJob(
      context,
      ref,
      kind: 'miner',
      action: {'action': op},
      targets: rows,
      successLabel: '已提交：$label · ${rows.length} 台',
      onDone: onDone,
    );
  }

  Future<void> power(String op, String label, {bool danger = false}) async {
    final bmcRows = rows.where((r) => r.hasBmc).toList();
    if (bmcRows.isEmpty) {
      showOasisSnack(context, '所选矿机均未配置 BMC', isError: true);
      return;
    }
    final skipped = rows.length - bmcRows.length;
    final ok = await showOasisConfirm(
      context,
      '$label ${bmcRows.length} 台矿机？',
      '${skipped > 0 ? '$skipped 台未配置 BMC 将跳过。' : ''}BMC 请求中断时不会自动重发。',
      action: label,
      danger: danger,
    );
    if (!ok || !context.mounted) return;
    await dispatchOasisJob(
      context,
      ref,
      kind: 'power',
      action: {'action': op},
      targets: bmcRows,
      successLabel: '已提交：$label · ${bmcRows.length} 台',
      onDone: onDone,
    );
  }

  Future<void> applySheet() async {
    final api = ref.read(oasisApiProvider);
    if (api == null) return;
    List<FlightSheetModel> sheets;
    try {
      sheets = await api.listFlightSheets();
    } catch (e) {
      if (context.mounted) showOasisSnack(context, '读取飞行表失败：$e', isError: true);
      return;
    }
    if (!context.mounted) return;
    final sheet = await pickFlightSheet(context, sheets);
    if (sheet == null || !context.mounted) return;
    final ok = await showOasisConfirm(
      context,
      '应用「${sheet.name}」？',
      '${rows.length} 台矿机会切换到此飞行表（v${sheet.version}），矿工将重启。',
      action: '应用',
    );
    if (!ok || !context.mounted) return;
    await dispatchOasisJob(
      context,
      ref,
      kind: 'apply',
      action: {'sheet_id': sheet.id},
      targets: rows,
      successLabel: '已提交：应用「${sheet.name}」· ${rows.length} 台',
      onDone: onDone,
    );
  }

  Future<void> runCommand() async {
    final cmd = await showDialog<String>(
      context: context,
      builder: (_) => const _CommandInputDialog(),
    );
    if (cmd == null || cmd.trim().isEmpty || !context.mounted) return;
    await dispatchOasisJob(
      context,
      ref,
      kind: 'command',
      action: {'cmd': cmd.trim()},
      targets: rows,
      successLabel: '已下发命令到 ${rows.length} 台矿机',
      onDone: onDone,
    );
  }

  Future<void> applyOcTemplate() async {
    final api = ref.read(oasisApiProvider);
    if (api == null) return;
    List<OCTemplateModel> templates;
    try {
      templates = await api.listOCTemplates();
    } catch (e) {
      if (context.mounted) showOasisSnack(context, '读取超频模板失败：$e', isError: true);
      return;
    }
    if (!context.mounted) return;
    if (templates.isEmpty) {
      showOasisSnack(context, '暂无超频模板');
      return;
    }
    final picked = await showOasisBottomSheet<OCTemplateModel>(
      context: context,
      builder: (ctx) => GlassBottomSheetShell(
        child: ListView(
          shrinkWrap: true,
          children: [
            const Padding(
              padding: EdgeInsets.fromLTRB(4, 0, 4, 8),
              child: Text('选择超频模板',
                  style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600)),
            ),
            for (final t in templates)
              ListTile(
                title: Text(t.name),
                subtitle: t.description.isNotEmpty ? Text(t.description) : null,
                trailing: Text('v${t.version}',
                    style: TextStyle(color: ctx.c.muted, fontSize: 12)),
                onTap: () => Navigator.pop(ctx, t),
              ),
          ],
        ),
      ),
    );
    if (picked == null || !context.mounted) return;
    var okCount = 0;
    Object? lastErr;
    const chunkSize = 6;
    for (var i = 0; i < rows.length; i += chunkSize) {
      final chunk = rows.skip(i).take(chunkSize).toList();
      final results = await Future.wait(
        chunk.map((r) async {
          try {
            await api.updateMachineOC(
              r.id,
              templateId: picked.id,
              profile: picked.config,
              applyNow: true,
            );
            return null;
          } catch (e) {
            return e;
          }
        }),
      );
      for (final err in results) {
        if (err == null) {
          okCount++;
        } else {
          lastErr = err;
        }
      }
    }
    if (context.mounted) {
      onDone?.call();
      final failed = rows.length - okCount;
      showOasisSnack(
        context,
        failed == 0
            ? '已应用超频模板「${picked.name}」到 $okCount/${rows.length} 台'
            : '超频模板「${picked.name}」成功 $okCount 台，失败 $failed 台：$lastErr',
        isError: okCount == 0,
      );
      unawaited(ref.read(fleetProvider.notifier).refresh());
    }
  }

  return showOasisBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    builder: (sheetCtx) {
      final c = sheetCtx.c;
      Widget action(IconData icon, String label, Future<void> Function() onTap,
              {bool danger = false}) =>
          _BatchActionTile(
            icon: icon,
            label: label,
            danger: danger,
            onTap: () {
              Navigator.pop(sheetCtx);
              onTap();
            },
          );
      return GlassBottomSheetShell(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
              Text(
                rows.length == 1 ? rows.first.name : '对 ${rows.length} 台矿机',
                style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w600),
              ),
              const SizedBox(height: 4),
              Text(
                rows.take(4).map((r) => r.name).join('、') +
                    (rows.length > 4 ? ' 等' : ''),
                style: TextStyle(fontSize: 12, color: c.muted),
              ),
              const SectionLabel('挖矿'),
              _BatchGrid([
                action(Icons.rocket_launch_outlined, '应用飞行表', applySheet),
                action(Icons.play_arrow_rounded, '启动矿工',
                    () => miners('start', '启动矿工')),
                action(Icons.stop_rounded, '停止矿工',
                    () => miners('stop', '停止矿工')),
                action(Icons.restart_alt_rounded, '重启矿工',
                    () => miners('restart', '重启矿工')),
              ]),
              const SectionLabel('电源（BMC）'),
              _BatchGrid([
                action(Icons.power_settings_new_rounded, '开机',
                    () => power('on', '开机')),
                action(Icons.power_off_outlined, '优雅关机',
                    () => power('soft', '优雅关机')),
                action(Icons.flash_on_rounded, '强制重启',
                    () => power('reset', '强制重启', danger: true),
                    danger: true),
                action(Icons.block_rounded, '强制断电',
                    () => power('off', '强制断电', danger: true),
                    danger: true),
              ]),
              const SectionLabel('维护'),
              _BatchGrid([
                action(Icons.terminal_rounded, '执行命令', runCommand),
                action(Icons.speed_rounded, '超频模板', applyOcTemplate),
                const SizedBox.shrink(),
                const SizedBox.shrink(),
              ]),
          ],
        ),
      );
    },
  );
}

class _BatchGrid extends StatelessWidget {
  const _BatchGrid(this.children);
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Row(
        children: [
          for (var i = 0; i < children.length; i++) ...[
            if (i > 0) const SizedBox(width: 8),
            Expanded(child: children[i]),
          ],
        ],
      );
}

class _BatchActionTile extends StatelessWidget {
  const _BatchActionTile({
    required this.icon,
    required this.label,
    required this.onTap,
    this.danger = false,
  });

  final IconData icon;
  final String label;
  final VoidCallback onTap;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return OasisPanel(
      color: danger
          ? (c.isDark ? const Color(0xFF241719) : c.badBg)
          : c.surface2,
      borderColor: danger
          ? (c.isDark ? const Color(0xFF5A2A2E) : c.bad)
          : c.border,
      padding: const EdgeInsets.symmetric(vertical: 14, horizontal: 4),
      onTap: onTap,
      child: Column(
        children: [
          Icon(icon, color: danger ? c.badText : c.rate, size: 22),
          const SizedBox(height: 6),
          Text(
            label,
            textAlign: TextAlign.center,
            style: TextStyle(fontSize: 12, color: danger ? c.badText : c.text),
          ),
        ],
      ),
    );
  }
}

class _CommandInputDialog extends StatefulWidget {
  const _CommandInputDialog();

  @override
  State<_CommandInputDialog> createState() => _CommandInputDialogState();
}

class _CommandInputDialogState extends State<_CommandInputDialog> {
  final _ctrl = TextEditingController();

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
        title: const Text('执行远程命令'),
        content: TextField(
          controller: _ctrl,
          autofocus: true,
          maxLines: 3,
          style: OasisTheme.monoStyle.copyWith(fontSize: 13),
          decoration: const InputDecoration(
            hintText: '例如：nvidia-smi 或 uptime',
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context),
            child: Text('取消', style: TextStyle(color: context.c.text2)),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, _ctrl.text),
            child: const Text('下发'),
          ),
        ],
      );
}

Future<FlightSheetModel?> pickFlightSheet(
  BuildContext context,
  List<FlightSheetModel> sheets,
) =>
    showOasisBottomSheet<FlightSheetModel>(
      context: context,
      builder: (ctx) => GlassBottomSheetShell(
        child: sheets.isEmpty
            ? const EmptyHint('还没有飞行表，请先在 Web 端创建')
            : ListView(
                shrinkWrap: true,
                padding: const EdgeInsets.only(bottom: 8),
                children: [
                  const Padding(
                    padding: EdgeInsets.fromLTRB(4, 0, 4, 8),
                    child: Text('选择飞行表',
                        style: TextStyle(
                            fontSize: 16, fontWeight: FontWeight.w600)),
                  ),
                  for (final s in sheets)
                    ListTile(
                      title: Text(s.name),
                      subtitle: Text(
                        s.tasks
                            .map((t) =>
                                '${t.minerName} · ${t.poolUrls.isEmpty ? '—' : t.poolUrls.first}')
                            .join('\n'),
                        style: TextStyle(color: ctx.c.muted, fontSize: 12),
                      ),
                      trailing: Text('v${s.version}',
                          style: TextStyle(color: ctx.c.muted)),
                      onTap: () => Navigator.pop(ctx, s),
                    ),
                ],
              ),
      ),
    );

Future<List<DerivedMachine>?> pickMachinesSheet(
  BuildContext context,
  List<DerivedMachine> rows, {
  required String title,
  required String Function(int count) actionLabel,
}) =>
    showOasisBottomSheet<List<DerivedMachine>>(
      context: context,
      isScrollControlled: true,
      builder: (_) => _MachinePickerSheet(
        rows: rows,
        title: title,
        actionLabel: actionLabel,
      ),
    );

class _MachinePickerSheet extends StatefulWidget {
  const _MachinePickerSheet({
    required this.rows,
    required this.title,
    required this.actionLabel,
  });

  final List<DerivedMachine> rows;
  final String title;
  final String Function(int count) actionLabel;

  @override
  State<_MachinePickerSheet> createState() => _MachinePickerSheetState();
}

class _MachinePickerSheetState extends State<_MachinePickerSheet> {
  final Set<String> _picked = {};

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final rows = widget.rows;
    return GlassBottomSheetShell(
      maxHeightFraction: 0.72,
      child: Column(
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(4, 0, 0, 4),
              child: Row(
                children: [
                  Expanded(
                    child: Text(widget.title,
                        style: const TextStyle(
                            fontSize: 16, fontWeight: FontWeight.w600)),
                  ),
                  TextButton(
                    onPressed: () => setState(() =>
                        _picked.length == rows.length
                            ? _picked.clear()
                            : _picked.addAll(rows.map((r) => r.id))),
                    child: Text(_picked.length == rows.length ? '全不选' : '全选'),
                  ),
                ],
              ),
            ),
            Expanded(
              child: ListView.builder(
                itemExtent: 56,
                itemCount: rows.length,
                itemBuilder: (_, i) {
                  final r = rows[i];
                  final on = _picked.contains(r.id);
                  final look = machineLook(c, r);
                  return CheckboxListTile(
                    value: on,
                    onChanged: (_) => setState(() =>
                        on ? _picked.remove(r.id) : _picked.add(r.id)),
                    title: Text(r.name),
                    subtitle: Text(
                      '${look.label} · ${r.host}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(fontSize: 12, color: c.muted),
                    ),
                    activeColor: c.accent,
                    checkColor: c.onAccent,
                    controlAffinity: ListTileControlAffinity.leading,
                    dense: true,
                  );
                },
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(0, 8, 0, 4),
              child: SizedBox(
                width: double.infinity,
                child: FilledButton(
                  onPressed: _picked.isEmpty
                      ? null
                      : () => Navigator.pop(
                            context,
                            rows.where((r) => _picked.contains(r.id)).toList(),
                          ),
                  child: Text(_picked.isEmpty
                      ? '请选择矿机'
                      : widget.actionLabel(_picked.length)),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

void showFarmEnrollSheet(BuildContext context, WidgetRef ref) {
  final farms = ref.read(farmsProvider).valueOrNull ?? const <FarmModel>[];
  final activeId = ref.read(selectedFarmIdProvider);
  final server = ref.read(activeServerProvider);

  showOasisBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    builder: (ctx) {
      final c = ctx.c;
      final currentFarm = farms.cast<FarmModel?>().firstWhere(
            (f) => f?.id == activeId,
            orElse: () => farms.isNotEmpty ? farms.first : null,
          );
      final cmd = (currentFarm != null &&
              currentFarm.farmHash.isNotEmpty &&
              server != null)
          ? 'curl -fsSL ${server.baseUrl}/install.sh | sudo FARM_HASH=${currentFarm.farmHash} bash'
          : '';
      return GlassBottomSheetShell(
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text('切换矿场与 Ubuntu 接入',
                  style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600)),
              const SizedBox(height: 10),
              OasisPanel(
                padding: EdgeInsets.zero,
                child: Column(
                  children: [
                    ListTile(
                      leading: Icon(
                        activeId == null
                            ? Icons.check_circle_rounded
                            : Icons.layers_outlined,
                        color: activeId == null ? c.accent : c.muted,
                      ),
                      title: const Text('全部矿场'),
                      onTap: () {
                        ref.read(selectedFarmIdProvider.notifier).state = null;
                        Navigator.pop(ctx);
                      },
                    ),
                    for (final f in farms) ...[
                      const Divider(height: 1),
                      ListTile(
                        leading: Icon(
                          activeId == f.id
                              ? Icons.check_circle_rounded
                              : Icons.layers_outlined,
                          color: activeId == f.id ? c.accent : c.muted,
                        ),
                        title: Text(f.name),
                        subtitle: Text(
                          '电价 ¥${f.electricityPrice.toStringAsFixed(2)}/kWh · ${f.timezone}',
                          style: TextStyle(fontSize: 12, color: c.muted),
                        ),
                        onTap: () {
                          ref.read(selectedFarmIdProvider.notifier).state = f.id;
                          Navigator.pop(ctx);
                        },
                      ),
                    ],
                  ],
                ),
              ),
              if (cmd.isNotEmpty) ...[
                const SectionLabel('Ubuntu 一键接入命令'),
                const SizedBox(height: 4),
                OasisPanel(
                  color: c.field,
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      SelectableText(
                        cmd,
                        style: OasisTheme.monoStyle
                            .copyWith(fontSize: 11.5, color: c.rate),
                      ),
                      const SizedBox(height: 10),
                      SizedBox(
                        width: double.infinity,
                        child: FilledButton.icon(
                          icon: const Icon(Icons.copy_rounded, size: 16),
                          label: const Text('复制接入命令'),
                          onPressed: () {
                            Clipboard.setData(ClipboardData(text: cmd));
                            Navigator.pop(ctx);
                            showOasisSnack(context, '已复制 Ubuntu 一键接入命令');
                          },
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ],
          ),
        ),
      );
    },
  );
}
