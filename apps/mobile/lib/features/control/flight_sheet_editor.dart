import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/providers.dart';
import '../../core/responsive.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_glass_motion.dart';
import '../../widgets/oasis_ui.dart';
import '../settings/more_page.dart';

class _TaskDraft {
  _TaskDraft({
    required this.instanceCtrl,
    required this.algorithmCtrl,
    required this.poolsCtrl,
    required this.minerNameCtrl,
    required this.minerVersionCtrl,
    required this.minerUrlCtrl,
    required this.minerShaCtrl,
    required this.minerExecCtrl,
    required this.walletTemplateCtrl,
    required this.passwordCtrl,
    required this.threadsCtrl,
    required this.cpusCtrl,
    required this.apiPortCtrl,
    required this.customConfigCtrl,
    required this.adapter,
    required this.walletId,
    this.extraArgs = const [],
    this.rawMiner = const {},
    this.rawConfig = const {},
    this.showAdvanced = false,
  });

  final TextEditingController instanceCtrl;
  final TextEditingController algorithmCtrl;
  final TextEditingController poolsCtrl;
  final TextEditingController minerNameCtrl;
  final TextEditingController minerVersionCtrl;
  final TextEditingController minerUrlCtrl;
  final TextEditingController minerShaCtrl;
  final TextEditingController minerExecCtrl;
  final TextEditingController walletTemplateCtrl;
  final TextEditingController passwordCtrl;
  final TextEditingController threadsCtrl;
  final TextEditingController cpusCtrl;
  final TextEditingController apiPortCtrl;
  final TextEditingController customConfigCtrl;
  String adapter;
  String walletId;
  final List<String> extraArgs;
  final Map<String, dynamic> rawMiner;
  final Map<String, dynamic> rawConfig;
  bool showAdvanced;

  void dispose() {
    instanceCtrl.dispose();
    algorithmCtrl.dispose();
    poolsCtrl.dispose();
    minerNameCtrl.dispose();
    minerVersionCtrl.dispose();
    minerUrlCtrl.dispose();
    minerShaCtrl.dispose();
    minerExecCtrl.dispose();
    walletTemplateCtrl.dispose();
    passwordCtrl.dispose();
    threadsCtrl.dispose();
    cpusCtrl.dispose();
    apiPortCtrl.dispose();
    customConfigCtrl.dispose();
  }

  Map<String, dynamic> toTaskJson(int ordinal) {
    final threads = int.tryParse(threadsCtrl.text.trim());
    final apiPort = int.tryParse(apiPortCtrl.text.trim());
    final pools = poolsCtrl.text
        .split(RegExp(r'\r?\n'))
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();

    final model = FlightTaskModel(
      instance: instanceCtrl.text.trim(),
      ordinal: ordinal,
      walletId: walletId,
      adapter: adapter,
      minerName: minerNameCtrl.text.trim().isNotEmpty
          ? minerNameCtrl.text.trim()
          : adapter,
      minerVersion: minerVersionCtrl.text.trim(),
      minerUrl: minerUrlCtrl.text.trim(),
      minerSha256: minerShaCtrl.text.trim(),
      minerExecutable: minerExecCtrl.text.trim(),
      algorithm: algorithmCtrl.text.trim(),
      walletTemplate: walletTemplateCtrl.text.trim(),
      password: passwordCtrl.text.trim(),
      threads: (threads != null && threads > 0) ? threads : null,
      cpus: cpusCtrl.text.trim(),
      apiPort: (apiPort != null && apiPort > 0) ? apiPort : null,
      extraArgs: extraArgs,
      poolUrls: pools,
      customUserConfig: customConfigCtrl.text,
      rawMiner: rawMiner,
      rawConfig: rawConfig,
    );
    return model.toJson(ordinalOverride: ordinal);
  }

  static _TaskDraft fromModel(FlightTaskModel t) => _TaskDraft(
        instanceCtrl: TextEditingController(text: t.instance),
        algorithmCtrl: TextEditingController(text: t.algorithm),
        poolsCtrl: TextEditingController(text: t.poolUrls.join('\n')),
        minerNameCtrl: TextEditingController(text: t.minerName),
        minerVersionCtrl: TextEditingController(text: t.minerVersion),
        minerUrlCtrl: TextEditingController(text: t.minerUrl),
        minerShaCtrl: TextEditingController(text: t.minerSha256),
        minerExecCtrl: TextEditingController(text: t.minerExecutable),
        walletTemplateCtrl: TextEditingController(text: t.walletTemplate),
        passwordCtrl: TextEditingController(text: t.password),
        threadsCtrl:
            TextEditingController(text: t.threads != null ? '${t.threads}' : ''),
        cpusCtrl: TextEditingController(text: t.cpus),
        apiPortCtrl:
            TextEditingController(text: t.apiPort != null ? '${t.apiPort}' : ''),
        customConfigCtrl: TextEditingController(text: t.customUserConfig),
        adapter: t.adapter.isNotEmpty ? t.adapter : 'xmrig',
        walletId: t.walletId,
        extraArgs: List<String>.from(t.extraArgs),
        rawMiner: Map<String, dynamic>.from(t.rawMiner),
        rawConfig: Map<String, dynamic>.from(t.rawConfig),
        showAdvanced: t.adapter == 'hive_custom' ||
            t.customUserConfig.trim().isNotEmpty,
      );

  static _TaskDraft createDefault({
    required int index,
    required List<AdapterInfoModel> adapters,
    required List<WalletModel> wallets,
  }) {
    final chosen = adapters.firstWhere(
      (a) => a.id == 'xmrig',
      orElse: () => adapters.isNotEmpty
          ? adapters.first
          : const AdapterInfoModel(id: 'xmrig', name: 'XMRig'),
    );
    final rel = chosen.releases.isNotEmpty ? chosen.releases.first : null;
    final wallet = wallets.isNotEmpty ? wallets.first : null;
    final isCpu = chosen.id == 'xmrig' || chosen.id == 'xmrig_proxy';
    return _TaskDraft(
      instanceCtrl: TextEditingController(text: isCpu ? 'cpu-$index' : 'gpu-$index'),
      algorithmCtrl: TextEditingController(text: chosen.id == 'xmrig' ? 'rx/0' : ''),
      poolsCtrl: TextEditingController(),
      minerNameCtrl: TextEditingController(text: chosen.name),
      minerVersionCtrl: TextEditingController(text: rel?.version ?? ''),
      minerUrlCtrl: TextEditingController(text: rel?.url ?? ''),
      minerShaCtrl: TextEditingController(text: rel?.sha256 ?? ''),
      minerExecCtrl: TextEditingController(text: rel?.executable ?? ''),
      walletTemplateCtrl: TextEditingController(text: '%WAL%.%WORKER_NAME%'),
      passwordCtrl: TextEditingController(text: 'x'),
      threadsCtrl: TextEditingController(),
      cpusCtrl: TextEditingController(),
      apiPortCtrl: TextEditingController(),
      customConfigCtrl: TextEditingController(),
      adapter: chosen.id,
      walletId: wallet?.id ?? '',
      showAdvanced: chosen.id == 'hive_custom',
    );
  }
}

class FlightSheetEditorPage extends ConsumerStatefulWidget {
  const FlightSheetEditorPage({
    super.key,
    this.existing,
    this.duplicate = false,
  });

  final FlightSheetModel? existing;
  final bool duplicate;

  bool get isEditing => existing != null && !duplicate;

  @override
  ConsumerState<FlightSheetEditorPage> createState() =>
      _FlightSheetEditorPageState();
}

class _FlightSheetEditorPageState extends ConsumerState<FlightSheetEditorPage> {
  final _nameCtrl = TextEditingController();
  final List<_TaskDraft> _tasks = [];
  bool _saving = false;
  bool _initialized = false;

  @override
  void initState() {
    super.initState();
    final existing = widget.existing;
    if (existing != null) {
      _nameCtrl.text =
          widget.duplicate ? '${existing.name} 副本' : existing.name;
      for (final t in existing.tasks) {
        _tasks.add(_TaskDraft.fromModel(t));
      }
      _initialized = true;
    }
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    for (final t in _tasks) {
      t.dispose();
    }
    super.dispose();
  }

  void _ensureDefaultTask(
    List<AdapterInfoModel> adapters,
    List<WalletModel> wallets,
  ) {
    if (_initialized) return;
    _initialized = true;
    _tasks.add(_TaskDraft.createDefault(
      index: 1,
      adapters: adapters,
      wallets: wallets,
    ));
  }

  void _applyAdapterDefaults(
    _TaskDraft draft,
    AdapterInfoModel? adapter,
  ) {
    if (adapter == null) return;
    draft.adapter = adapter.id;
    draft.minerNameCtrl.text = adapter.name;
    if (adapter.releases.isNotEmpty) {
      final rel = adapter.releases.first;
      draft.minerVersionCtrl.text = rel.version;
      draft.minerUrlCtrl.text = rel.url;
      draft.minerShaCtrl.text = rel.sha256;
      draft.minerExecCtrl.text = rel.executable;
    } else {
      draft.minerVersionCtrl.clear();
      draft.minerUrlCtrl.clear();
      draft.minerShaCtrl.clear();
      draft.minerExecCtrl.clear();
    }
    if (adapter.id == 'hive_custom') {
      draft.showAdvanced = true;
    }
    if (adapter.id == 'xmrig' && draft.algorithmCtrl.text.trim().isEmpty) {
      draft.algorithmCtrl.text = 'rx/0';
    }
  }

  void _appendPoolUrl(_TaskDraft draft, String url) {
    final lines = draft.poolsCtrl.text
        .split(RegExp(r'\r?\n'))
        .map((s) => s.trim())
        .where((s) => s.isNotEmpty)
        .toList();
    if (!lines.contains(url)) {
      lines.add(url);
      draft.poolsCtrl.text = lines.join('\n');
    }
  }

  Future<void> _save() async {
    final name = _nameCtrl.text.trim();
    if (name.isEmpty) {
      showOasisSnack(context, '请输入飞行表名称', isError: true);
      return;
    }
    if (_tasks.isEmpty) {
      showOasisSnack(context, '至少需要一个矿工任务', isError: true);
      return;
    }

    final payloadTasks = <Map<String, dynamic>>[];
    for (var i = 0; i < _tasks.length; i++) {
      final t = _tasks[i];
      if (t.instanceCtrl.text.trim().isEmpty) {
        showOasisSnack(context, '任务 ${i + 1}：请填写实例名', isError: true);
        return;
      }
      if (t.walletId.isEmpty) {
        showOasisSnack(context, '任务 ${i + 1}：请选择或新建钱包', isError: true);
        return;
      }
      final pools = t.poolsCtrl.text
          .split(RegExp(r'\r?\n'))
          .map((s) => s.trim())
          .where((s) => s.isNotEmpty)
          .toList();
      if (pools.isEmpty) {
        showOasisSnack(context, '任务 ${i + 1}：请至少填写一个矿池地址', isError: true);
        return;
      }
      payloadTasks.add(t.toTaskJson(i));
    }

    final api = ref.read(oasisApiProvider);
    if (api == null) return;

    setState(() => _saving = true);
    try {
      if (widget.isEditing) {
        await api.updateFlightSheet(
          widget.existing!.id,
          version: widget.existing!.version,
          name: name,
          tasks: payloadTasks,
        );
      } else {
        await api.createFlightSheet(
          name: name,
          tasks: payloadTasks,
        );
      }
      ref.invalidate(flightSheetsProvider);
      if (mounted) {
        showOasisSnack(context, widget.isEditing ? '飞行表已更新' : '飞行表已创建');
        Navigator.pop(context, true);
      }
    } catch (e) {
      if (mounted) {
        showOasisSnack(context, '保存失败：$e', isError: true);
      }
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final wallets =
        ref.watch(walletsProvider).valueOrNull ?? const <WalletModel>[];
    final adapters =
        ref.watch(adaptersProvider).valueOrNull ?? const <AdapterInfoModel>[];
    final pools =
        ref.watch(poolsProvider).valueOrNull ?? const <PoolPresetModel>[];

    _ensureDefaultTask(adapters, wallets);

    final walletById = {for (final w in wallets) w.id: w};
    final adapterById = {for (final a in adapters) a.id: a};

    return OasisSubPageScaffold(
      title: Text(
        widget.isEditing
            ? '编辑飞行表'
            : (widget.duplicate ? '复制新建飞行表' : '新建飞行表'),
      ),
      actions: [
        Padding(
          padding: const EdgeInsets.only(right: 8),
          child: FilledButton(
            onPressed: _saving ? null : _save,
            child: _saving
                ? const SizedBox.square(
                    dimension: 16,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  )
                : const Text('保存'),
          ),
        ),
      ],
      body: AdaptiveWidthFrame(
        maxWidth: OasisResponsive.maxReadingWidth,
        child: ListView(
          padding: EdgeInsets.fromLTRB(
            16,
            16,
            16,
            OasisResponsive.bottomScrollPadding(context) + 32,
          ),
          children: [
            OasisPanel(
              child: TextField(
                controller: _nameCtrl,
                decoration: const InputDecoration(
                  labelText: '飞行表名称',
                  hintText: '例如：XMR-主力池 / CPU+GPU双挖',
                ),
              ),
            ),
            const SizedBox(height: 16),
            for (var i = 0; i < _tasks.length; i++) ...[
              _buildTaskCard(
                context,
                index: i,
                draft: _tasks[i],
                wallets: wallets,
                walletById: walletById,
                adapters: adapters,
                adapterById: adapterById,
                pools: pools,
                c: c,
              ),
              const SizedBox(height: 12),
            ],
            OutlinedButton.icon(
              onPressed: () {
                setState(() {
                  _tasks.add(_TaskDraft.createDefault(
                    index: _tasks.length + 1,
                    adapters: adapters,
                    wallets: wallets,
                  ));
                });
              },
              icon: const Icon(Icons.add_rounded),
              label: const Text('添加矿工任务'),
            ),
          ],
        ),
      ),
    );
  }

  Widget _buildTaskCard(
    BuildContext context, {
    required int index,
    required _TaskDraft draft,
    required List<WalletModel> wallets,
    required Map<String, WalletModel> walletById,
    required List<AdapterInfoModel> adapters,
    required Map<String, AdapterInfoModel> adapterById,
    required List<PoolPresetModel> pools,
    required OasisColors c,
  }) {
    final selectedWallet = walletById[draft.walletId];
    final coinSymbol = selectedWallet?.coinSymbol.toUpperCase() ?? '';
    final selectedAdapter = adapterById[draft.adapter];
    final releases = selectedAdapter?.releases ?? const <MinerReleaseModel>[];
    final matchingPools = coinSymbol.isEmpty
        ? pools
        : pools.where((p) => p.coin.toUpperCase() == coinSymbol).toList();
    final dropdownAdapters = adapters.isNotEmpty
        ? adapters
        : [
            AdapterInfoModel(
              id: draft.adapter.isNotEmpty ? draft.adapter : 'xmrig',
              name: draft.minerNameCtrl.text.isNotEmpty
                  ? draft.minerNameCtrl.text
                  : 'XMRig',
            ),
          ];

    return OasisPanel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Text(
                '任务 ${index + 1}',
                style: const TextStyle(
                  fontSize: 15,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const Spacer(),
              if (_tasks.length > 1)
                IconButton(
                  tooltip: '移除任务',
                  icon: Icon(Icons.delete_outline_rounded,
                      size: 20, color: c.badText),
                  onPressed: () {
                    final removed = _tasks.removeAt(index);
                    setState(() {});
                    removed.dispose();
                  },
                ),
            ],
          ),
          const SizedBox(height: 8),
          TextField(
            controller: draft.instanceCtrl,
            style: OasisTheme.monoStyle,
            decoration: const InputDecoration(
              labelText: '实例名',
              hintText: 'cpu-1 / gpu-1',
            ),
          ),
          const SizedBox(height: 12),
          Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: DropdownButtonFormField<String>(
                  initialValue: walletById.containsKey(draft.walletId)
                      ? draft.walletId
                      : null,
                  isExpanded: true,
                  decoration: const InputDecoration(labelText: '钱包'),
                  items: [
                    for (final w in wallets)
                      DropdownMenuItem(
                        value: w.id,
                        child: Text(
                          '${w.coinSymbol} · ${w.name}',
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                  ],
                  onChanged: (v) {
                    if (v != null) setState(() => draft.walletId = v);
                  },
                ),
              ),
              const SizedBox(width: 8),
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: IconButton.outlined(
                  tooltip: '新建钱包',
                  onPressed: () async {
                    final created = await showWalletEditorSheet(context, ref);
                    if (created != null && mounted) {
                      setState(() => draft.walletId = created.id);
                    }
                  },
                  icon: const Icon(Icons.add_rounded),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          DropdownButtonFormField<String>(
            initialValue: dropdownAdapters.any((a) => a.id == draft.adapter)
                ? draft.adapter
                : dropdownAdapters.first.id,
            isExpanded: true,
            decoration: const InputDecoration(labelText: '矿工软件 (Adapter)'),
            items: [
              for (final a in dropdownAdapters)
                DropdownMenuItem(
                  value: a.id,
                  child: Text(
                    '${a.name} (${a.id})',
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
            ],
            onChanged: (v) {
              if (v == null) return;
              setState(() {
                _applyAdapterDefaults(draft, adapterById[v]);
              });
            },
          ),
          if (releases.isNotEmpty) ...[
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              initialValue: releases
                      .any((r) => r.version == draft.minerVersionCtrl.text.trim())
                  ? draft.minerVersionCtrl.text.trim()
                  : null,
              isExpanded: true,
              decoration: const InputDecoration(labelText: '预置版本（自动填充下载地址）'),
              items: [
                for (final r in releases)
                  DropdownMenuItem(
                    value: r.version,
                    child: Text(r.version, overflow: TextOverflow.ellipsis),
                  ),
              ],
              onChanged: (v) {
                if (v == null) return;
                final rel = releases.firstWhere((r) => r.version == v);
                setState(() {
                  draft.minerVersionCtrl.text = rel.version;
                  draft.minerUrlCtrl.text = rel.url;
                  draft.minerShaCtrl.text = rel.sha256;
                  draft.minerExecCtrl.text = rel.executable;
                });
              },
            ),
          ],
          const SizedBox(height: 12),
          TextField(
            controller: draft.algorithmCtrl,
            style: OasisTheme.monoStyle,
            decoration: const InputDecoration(
              labelText: '算法（可选）',
              hintText: 'rx/0, kawpow, ...',
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: draft.poolsCtrl,
            maxLines: 3,
            minLines: 2,
            style: OasisTheme.monoStyle.copyWith(fontSize: 12),
            decoration: const InputDecoration(
              labelText: '矿池地址（每行一个，按顺序故障转移）',
              hintText: 'pool.supportxmr.com:443',
            ),
          ),
          if (matchingPools.isNotEmpty) ...[
            const SizedBox(height: 8),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final p in matchingPools.take(4))
                  for (final srv in p.servers.take(1))
                    ActionChip(
                      label: Text(
                        '${p.name} · ${srv.region}',
                        style: const TextStyle(fontSize: 11),
                      ),
                      onPressed: () {
                        setState(() {
                          _appendPoolUrl(draft, srv.url);
                          if (draft.algorithmCtrl.text.trim().isEmpty &&
                              p.algorithm.isNotEmpty) {
                            draft.algorithmCtrl.text = p.algorithm;
                          }
                        });
                      },
                    ),
              ],
            ),
          ],
          const SizedBox(height: 6),
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: () =>
                  setState(() => draft.showAdvanced = !draft.showAdvanced),
              icon: Icon(
                draft.showAdvanced
                    ? Icons.keyboard_arrow_up_rounded
                    : Icons.keyboard_arrow_down_rounded,
                size: 18,
              ),
              label: const Text('高级矿工参数'),
            ),
          ),
          if (draft.showAdvanced) ...[
            const SizedBox(height: 6),
            TextField(
              controller: draft.minerNameCtrl,
              decoration: const InputDecoration(labelText: '矿工名称'),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: draft.minerVersionCtrl,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(labelText: '版本号'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: draft.apiPortCtrl,
                    keyboardType: TextInputType.number,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(labelText: '本地 API 端口'),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            TextField(
              controller: draft.minerUrlCtrl,
              style: OasisTheme.monoStyle.copyWith(fontSize: 12),
              decoration: const InputDecoration(
                labelText: '安装包 URL',
                hintText: 'https://...',
              ),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: draft.minerShaCtrl,
              style: OasisTheme.monoStyle.copyWith(fontSize: 12),
              decoration: const InputDecoration(labelText: 'SHA-256 校验值（可选）'),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: draft.minerExecCtrl,
              style: OasisTheme.monoStyle.copyWith(fontSize: 12),
              decoration: const InputDecoration(labelText: '可执行文件相对路径（可选）'),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: draft.walletTemplateCtrl,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(
                      labelText: '钱包模板',
                      hintText: '%WAL%.%WORKER_NAME%',
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: draft.passwordCtrl,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(labelText: '矿池密码'),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: draft.threadsCtrl,
                    keyboardType: TextInputType.number,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(labelText: '线程数（CPU）'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: draft.cpusCtrl,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(labelText: '绑核 CPUs'),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            TextField(
              controller: draft.customConfigCtrl,
              maxLines: 4,
              minLines: 2,
              style: OasisTheme.monoStyle.copyWith(fontSize: 12),
              decoration: const InputDecoration(
                labelText: '自定义配置 / Extra Config（可选）',
              ),
            ),
          ],
        ],
      ),
    );
  }
}
