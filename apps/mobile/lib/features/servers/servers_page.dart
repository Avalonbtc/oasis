import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../api/generated/oasis_api.dart';
import '../../core/cert_pinning/tofu_pinning.dart';
import '../../core/providers.dart';
import '../../core/storage/secure_store.dart';
import '../../core/theme.dart';
import '../../widgets/oasis_ui.dart';

class ServersPage extends ConsumerStatefulWidget {
  final VoidCallback onSignedIn;
  const ServersPage({super.key, required this.onSignedIn});

  @override
  ConsumerState<ServersPage> createState() => _ServersPageState();
}

class _ServersPageState extends ConsumerState<ServersPage> {
  final _urlCtrl = TextEditingController();
  final _nameCtrl = TextEditingController();
  final _pinCtrl = TextEditingController();
  final _userCtrl = TextEditingController(text: 'admin');
  final _passCtrl = TextEditingController();
  bool _submitting = false;
  bool _showAdvanced = false;
  String? _error;

  @override
  void dispose() {
    _urlCtrl.dispose();
    _nameCtrl.dispose();
    _pinCtrl.dispose();
    _userCtrl.dispose();
    _passCtrl.dispose();
    super.dispose();
  }

  Future<void> _signIn() async {
    final baseUrl = _urlCtrl.text.trim().replaceAll(RegExp(r'/$'), '');
    final username = _userCtrl.text.trim();
    final password = _passCtrl.text;
    if (baseUrl.isEmpty || username.isEmpty || password.isEmpty) {
      setState(() => _error = '请填写主控地址、用户名与密码');
      return;
    }

    setState(() {
      _submitting = true;
      _error = null;
    });

    final pin = _pinCtrl.text.trim();
    Dio? dio;
    try {
      dio = Dio(BaseOptions(
        baseUrl: baseUrl,
        connectTimeout: const Duration(seconds: 10),
        receiveTimeout: const Duration(seconds: 15),
        headers: const {'Accept': 'application/json'},
      ));
      if (pin.isNotEmpty) {
        dio.httpClientAdapter = buildPinnedAdapter(
          pinnedSha256: pin,
          onConfirmUnknown: (_, __) async => false,
        );
      }
      final client = OasisApiClient(dio);
      final platform = Platform.isIOS ? 'ios' : 'android';
      final tokens = await client.deviceLogin(
        username: username,
        password: password,
        deviceName: Platform.localHostname,
        platform: platform,
      );

      final profile = ServerProfile(
        id: baseUrl,
        name: _nameCtrl.text.trim().isEmpty ? baseUrl : _nameCtrl.text.trim(),
        baseUrl: baseUrl,
        tlsPinSha256: pin.isNotEmpty ? pin : null,
        accessToken: tokens.accessToken,
        refreshToken: tokens.refreshToken,
        role: tokens.role,
      );
      await ref.read(serverListProvider.notifier).upsertAndActivate(profile);
      if (mounted) {
        showOasisSnack(context, '已连接 ${profile.name}');
        widget.onSignedIn();
      }
    } catch (e) {
      if (mounted) setState(() => _error = '登录失败：$e');
    } finally {
      dio?.close(force: true);
      if (mounted) setState(() => _submitting = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final servers =
        ref.watch(serverListProvider).valueOrNull ?? const <ServerProfile>[];

    return Scaffold(
      body: SafeArea(
        child: Center(
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 440),
            child: ListView(
              padding: const EdgeInsets.fromLTRB(24, 36, 24, 24),
              children: [
                const Align(
                  alignment: Alignment.centerLeft,
                  child: OasisBrandMark(size: 40),
                ),
                const SizedBox(height: 14),
                const Text(
                  'Oasis',
                  style: TextStyle(fontSize: 30, fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 8),
                Text(
                  '连接你的矿场主控，随时查看矿机算力、多卡超频、BMC 与离线通知。',
                  style: TextStyle(color: c.muted, fontSize: 15, height: 1.6),
                ),
                if (servers.isNotEmpty) ...[
                  const SizedBox(height: 24),
                  const SectionLabel('已保存的主控'),
                  const SizedBox(height: 4),
                  OasisPanel(
                    padding: EdgeInsets.zero,
                    child: Column(
                      children: [
                        for (int i = 0; i < servers.length; i++) ...[
                          if (i > 0) const Divider(height: 1),
                          ListTile(
                            leading: Icon(
                              Icons.dns_outlined,
                              color: servers[i].accessToken?.isNotEmpty == true
                                  ? c.accent
                                  : c.muted,
                            ),
                            title: Text(
                              servers[i].name,
                              style: const TextStyle(fontWeight: FontWeight.w600),
                            ),
                            subtitle: Text(
                              servers[i].baseUrl,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: OasisTheme.monoStyle.copyWith(
                                fontSize: 12,
                                color: c.muted,
                              ),
                            ),
                            trailing: IconButton(
                              tooltip: '移除',
                              icon: Icon(Icons.close, size: 18, color: c.muted),
                              onPressed: () => ref
                                  .read(serverListProvider.notifier)
                                  .removeServer(servers[i].id),
                            ),
                            onTap: () async {
                              if (servers[i].accessToken?.isNotEmpty == true) {
                                await ref
                                    .read(serverListProvider.notifier)
                                    .selectServer(servers[i].id);
                                if (mounted) widget.onSignedIn();
                              } else {
                                _urlCtrl.text = servers[i].baseUrl;
                                _nameCtrl.text = servers[i].name;
                                _pinCtrl.text = servers[i].tlsPinSha256 ?? '';
                              }
                            },
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
                const SizedBox(height: 24),
                if (servers.isNotEmpty) ...[
                  const SectionLabel('登录新主控'),
                  const SizedBox(height: 4),
                ],
                TextField(
                  controller: _urlCtrl,
                  keyboardType: TextInputType.url,
                  autocorrect: false,
                  style: OasisTheme.monoStyle,
                  decoration: const InputDecoration(
                    labelText: '主控地址',
                    hintText: 'https://oasis.example.com 或 http://192.168.1.10:18082',
                    helperText: '填写自托管主控地址（支持公网 HTTPS、局域网或 VPN 地址）',
                    helperMaxLines: 2,
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _userCtrl,
                  autocorrect: false,
                  decoration: const InputDecoration(labelText: '用户名'),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _passCtrl,
                  obscureText: true,
                  onSubmitted: (_) => _signIn(),
                  decoration: const InputDecoration(
                    labelText: '密码',
                    helperText: '独立设备会话，可在「更多 → 已登录设备」随时撤销',
                  ),
                ),
                const SizedBox(height: 6),
                Align(
                  alignment: Alignment.centerLeft,
                  child: TextButton.icon(
                    onPressed: () =>
                        setState(() => _showAdvanced = !_showAdvanced),
                    icon: Icon(
                      _showAdvanced
                          ? Icons.keyboard_arrow_up
                          : Icons.keyboard_arrow_down,
                      size: 18,
                    ),
                    label: const Text('高级选项（名称 / TLS 指纹）'),
                  ),
                ),
                if (_showAdvanced) ...[
                  TextField(
                    controller: _nameCtrl,
                    decoration: const InputDecoration(
                      labelText: '服务器名称（可选）',
                      hintText: '例如：主控服务器',
                    ),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: _pinCtrl,
                    autocorrect: false,
                    style: OasisTheme.monoStyle.copyWith(fontSize: 12),
                    decoration: const InputDecoration(
                      labelText: 'TLS SHA-256 指纹（可选）',
                      hintText: '留空使用系统信任链',
                    ),
                  ),
                  const SizedBox(height: 8),
                ],
                if (_error != null) ...[
                  const SizedBox(height: 10),
                  NoticeBox(
                    _error!,
                    fg: c.badText,
                    bg: c.badBg,
                    border: c.isDark ? const Color(0xFF5A2A2E) : c.bad,
                    icon: Icons.error_outline,
                  ),
                ],
                const SizedBox(height: 18),
                FilledButton(
                  onPressed: _submitting ? null : _signIn,
                  child: _submitting
                      ? SizedBox.square(
                          dimension: 20,
                          child: CircularProgressIndicator(
                            strokeWidth: 2.4,
                            color: c.onAccent,
                          ),
                        )
                      : const Text('登录'),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
