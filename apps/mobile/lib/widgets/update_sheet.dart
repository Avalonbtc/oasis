import 'package:dio/dio.dart';
import 'package:flutter/material.dart';

import '../core/theme.dart';
import '../core/updater/app_updater.dart';
import 'oasis_glass_motion.dart';

String _formatBytes(int bytes) {
  if (bytes <= 0) return '';
  if (bytes >= 1024 * 1024) {
    return '${(bytes / (1024 * 1024)).toStringAsFixed(1)} MB';
  }
  return '${(bytes / 1024).toStringAsFixed(0)} KB';
}

Future<void> showAppUpdateSheet(
  BuildContext context, {
  required AppUpdateInfo info,
  required AppVersionInfo localVersion,
}) {
  return showOasisBottomSheet<void>(
    context: context,
    isDismissible: false,
    enableDrag: false,
    builder: (_) => _AppUpdateSheet(
      info: info,
      localVersion: localVersion,
    ),
  );
}

enum _UpdatePhase { idle, downloading, verifying, needsPermission, ready, error }

class _AppUpdateSheet extends StatefulWidget {
  const _AppUpdateSheet({
    required this.info,
    required this.localVersion,
  });

  final AppUpdateInfo info;
  final AppVersionInfo localVersion;

  @override
  State<_AppUpdateSheet> createState() => _AppUpdateSheetState();
}

class _AppUpdateSheetState extends State<_AppUpdateSheet> {
  _UpdatePhase _phase = _UpdatePhase.idle;
  int _received = 0;
  int _total = 0;
  String? _downloadedPath;
  String? _errorText;
  CancelToken? _cancelToken;

  @override
  void dispose() {
    _cancelToken?.cancel();
    super.dispose();
  }

  Future<void> _startDownloadAndInstall() async {
    final existing = _downloadedPath;
    if (existing != null && _phase == _UpdatePhase.needsPermission) {
      await _attemptInstall(existing);
      return;
    }

    final token = CancelToken();
    _cancelToken = token;
    setState(() {
      _phase = _UpdatePhase.downloading;
      _received = 0;
      _total = widget.info.sizeBytes;
      _errorText = null;
    });

    try {
      final path = await AppUpdater.instance.downloadAndVerify(
        widget.info,
        cancelToken: token,
        onProgress: (received, total) {
          if (!mounted) return;
          setState(() {
            _received = received;
            if (total > 0) _total = total;
            if (total > 0 && received >= total) {
              _phase = _UpdatePhase.verifying;
            }
          });
        },
      );
      if (!mounted) return;
      _downloadedPath = path;
      await _attemptInstall(path);
    } on DioException catch (e) {
      if (CancelToken.isCancel(e)) {
        if (mounted) {
          setState(() => _phase = _UpdatePhase.idle);
        }
        return;
      }
      if (mounted) {
        setState(() {
          _phase = _UpdatePhase.error;
          _errorText = e.message ?? '下载失败';
        });
      }
    } catch (e) {
      if (mounted) {
        setState(() {
          _phase = _UpdatePhase.error;
          _errorText = e.toString();
        });
      }
    } finally {
      _cancelToken = null;
    }
  }

  Future<void> _attemptInstall(String path) async {
    final canInstall = await AppUpdater.instance.canInstallPackages();
    if (!mounted) return;
    if (!canInstall) {
      setState(() => _phase = _UpdatePhase.needsPermission);
      return;
    }
    try {
      setState(() => _phase = _UpdatePhase.ready);
      await AppUpdater.instance.installApk(path);
    } catch (e) {
      if (mounted) {
        setState(() {
          _phase = _UpdatePhase.error;
          _errorText = '唤起安装器失败：$e';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final info = widget.info;
    final sizeText = _formatBytes(info.sizeBytes);
    final progress = _total > 0 ? (_received / _total).clamp(0.0, 1.0) : null;

    return GlassBottomSheetShell(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              DecoratedBox(
                decoration: BoxDecoration(
                  color: c.accent.withValues(alpha: 0.14),
                  borderRadius: BorderRadius.circular(12),
                ),
                child: SizedBox.square(
                  dimension: 42,
                  child: Icon(Icons.system_update_rounded, color: c.rate, size: 22),
                ),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Text(
                      '发现新版本',
                      style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700),
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '${widget.localVersion.displayLabel} → ${info.displayLabel}${sizeText.isNotEmpty ? ' · $sizeText' : ''}',
                      style: OasisTheme.monoStyle.copyWith(fontSize: 12, color: c.muted),
                    ),
                  ],
                ),
              ),
            ],
          ),
          if (info.changelog.isNotEmpty) ...[
            const SizedBox(height: 14),
            ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 160),
              child: DecoratedBox(
                decoration: BoxDecoration(
                  color: c.surface2,
                  borderRadius: BorderRadius.circular(12),
                ),
                child: SingleChildScrollView(
                  padding: const EdgeInsets.all(12),
                  child: Text(
                    info.changelog,
                    style: TextStyle(fontSize: 13, color: c.text2, height: 1.45),
                  ),
                ),
              ),
            ),
          ],
          if (_phase == _UpdatePhase.downloading || _phase == _UpdatePhase.verifying) ...[
            const SizedBox(height: 16),
            ClipRRect(
              borderRadius: BorderRadius.circular(999),
              child: LinearProgressIndicator(
                value: _phase == _UpdatePhase.verifying ? null : progress,
                minHeight: 7,
                backgroundColor: c.surface2,
                color: c.accent,
              ),
            ),
            const SizedBox(height: 8),
            Text(
              _phase == _UpdatePhase.verifying
                  ? '正在校验安装包 SHA-256…'
                  : '正在下载 ${_formatBytes(_received)}${_total > 0 ? ' / ${_formatBytes(_total)} (${((_received / _total) * 100).clamp(0, 100).toStringAsFixed(0)}%)' : ''}',
              style: OasisTheme.monoStyle.copyWith(fontSize: 12, color: c.muted),
            ),
          ],
          if (_phase == _UpdatePhase.needsPermission) ...[
            const SizedBox(height: 14),
            DecoratedBox(
              decoration: BoxDecoration(
                color: c.amberBg,
                borderRadius: BorderRadius.circular(12),
              ),
              child: Padding(
                padding: const EdgeInsets.all(12),
                child: Text(
                  '安装包已下载并通过 SHA-256 校验。请在系统设置中允许 Oasis 安装未知应用，返回后点击「立即安装」。',
                  style: TextStyle(fontSize: 12.5, color: c.amberText, height: 1.4),
                ),
              ),
            ),
          ],
          if (_phase == _UpdatePhase.error && _errorText != null) ...[
            const SizedBox(height: 14),
            DecoratedBox(
              decoration: BoxDecoration(
                color: c.badBg,
                borderRadius: BorderRadius.circular(12),
              ),
              child: Padding(
                padding: const EdgeInsets.all(12),
                child: Text(
                  _errorText!,
                  style: TextStyle(fontSize: 12.5, color: c.badText, height: 1.4),
                ),
              ),
            ),
          ],
          const SizedBox(height: 16),
          if (_phase == _UpdatePhase.downloading || _phase == _UpdatePhase.verifying)
            OutlinedButton(
              onPressed: () {
                _cancelToken?.cancel();
                Navigator.of(context).pop();
              },
              child: const Text('取消下载'),
            )
          else if (_phase == _UpdatePhase.needsPermission)
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () => AppUpdater.instance.openInstallPermissionSettings(),
                    child: const Text('去授权'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: FilledButton(
                    onPressed: () => _attemptInstall(_downloadedPath!),
                    child: const Text('立即安装'),
                  ),
                ),
              ],
            )
          else ...[
            FilledButton.icon(
              onPressed: _startDownloadAndInstall,
              icon: const Icon(Icons.download_rounded, size: 18),
              label: Text(
                _phase == _UpdatePhase.ready
                    ? '重新拉起安装器'
                    : (_phase == _UpdatePhase.error ? '重试下载' : '立即更新'),
              ),
            ),
            const SizedBox(height: 8),
            Row(
              children: [
                Expanded(
                  child: TextButton(
                    onPressed: () async {
                      await AppUpdater.instance.ignoreVersion(info.tag);
                      if (context.mounted) Navigator.of(context).pop();
                    },
                    child: Text('暂不提示此版本', style: TextStyle(color: c.muted)),
                  ),
                ),
                Expanded(
                  child: TextButton(
                    onPressed: () => Navigator.of(context).pop(),
                    child: const Text('稍后再说'),
                  ),
                ),
              ],
            ),
          ],
        ],
      ),
    );
  }
}
