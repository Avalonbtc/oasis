import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

const String kAndroidUpdateCheckUrl = String.fromEnvironment(
  'OASIS_UPDATE_URL',
  defaultValue:
      'https://oasis-push-relay.oasis-relay.workers.dev/api/v1/app/android/latest',
);

const bool kSelfUpdateEnabled = bool.fromEnvironment(
  'OASIS_SELF_UPDATE',
  defaultValue: true,
);

const String _kLastCheckKey = 'oasis_update_last_check_ms';
const String _kIgnoredTagKey = 'oasis_update_ignored_tag';
const Duration _kAutoCheckInterval = Duration(hours: 6);

class AppVersionInfo {
  const AppVersionInfo({
    required this.versionName,
    required this.buildNumber,
  });

  final String versionName;
  final int buildNumber;

  String get displayLabel => 'v$versionName ($buildNumber)';
}

class AppUpdateInfo {
  const AppUpdateInfo({
    required this.tag,
    required this.version,
    required this.buildNumber,
    required this.sha256,
    required this.sizeBytes,
    required this.assetName,
    required this.changelog,
    required this.publishedAt,
    required this.downloadUrl,
    required this.directUrl,
  });

  final String tag;
  final String version;
  final int buildNumber;
  final String sha256;
  final int sizeBytes;
  final String assetName;
  final String changelog;
  final String publishedAt;
  final String downloadUrl;
  final String directUrl;

  String get displayLabel => 'v$version ($buildNumber)';

  factory AppUpdateInfo.fromJson(Map<String, dynamic> json) {
    final rawBuild = json['build_number'];
    final buildNum = rawBuild is num ? rawBuild.toInt() : 1;
    final rawSize = json['size_bytes'];
    final size = rawSize is num ? rawSize.toInt() : 0;
    return AppUpdateInfo(
      tag: (json['tag'] as String? ?? '').trim(),
      version: (json['version'] as String? ?? '').trim(),
      buildNumber: buildNum > 0 ? buildNum : 1,
      sha256: (json['sha256'] as String? ?? '').trim().toLowerCase(),
      sizeBytes: size > 0 ? size : 0,
      assetName: (json['asset_name'] as String? ?? '').trim(),
      changelog: (json['changelog'] as String? ?? '').trim(),
      publishedAt: (json['published_at'] as String? ?? '').trim(),
      downloadUrl: (json['download_url'] as String? ?? '').trim(),
      directUrl: (json['direct_url'] as String? ?? '').trim(),
    );
  }
}

enum UpdateCheckStatus { available, upToDate, ignored, throttled, unsupported, failed }

class UpdateCheckResult {
  const UpdateCheckResult({
    required this.status,
    required this.localVersion,
    this.update,
    this.error,
  });

  final UpdateCheckStatus status;
  final AppVersionInfo localVersion;
  final AppUpdateInfo? update;
  final String? error;

  bool get hasUpdate =>
      status == UpdateCheckStatus.available && update != null;
}

/// Compares semantic versions (`major.minor.patch`) first, breaking ties with [remoteBuild].
bool isRemoteNewer({
  required String localVersion,
  required int localBuild,
  required String remoteVersion,
  required int remoteBuild,
}) {
  List<int> parseParts(String raw) {
    final cleaned = raw.trim().replaceFirst(RegExp(r'^(mobile-v|android-v|v)', caseSensitive: false), '');
    final core = cleaned.split(RegExp(r'[-+]')).first;
    final segs = core.split('.');
    final out = <int>[];
    for (var i = 0; i < 3; i++) {
      final v = i < segs.length ? int.tryParse(segs[i]) ?? 0 : 0;
      out.add(v);
    }
    return out;
  }

  final lp = parseParts(localVersion);
  final rp = parseParts(remoteVersion);
  for (var i = 0; i < 3; i++) {
    if (rp[i] > lp[i]) return true;
    if (rp[i] < lp[i]) return false;
  }
  return remoteBuild > localBuild;
}

/// Android self-hosted online updater backed by GitHub Releases + Cloudflare Worker edge cache.
class AppUpdater {
  AppUpdater._();
  static final AppUpdater instance = AppUpdater._();

  static const MethodChannel _channel =
      MethodChannel('ops.oasis.oasis_mobile/updater');

  bool get supported => !kIsWeb && Platform.isAndroid && kSelfUpdateEnabled;

  Future<AppVersionInfo> getLocalVersion() async {
    if (!supported) {
      return const AppVersionInfo(versionName: '2.0.0', buildNumber: 1);
    }
    try {
      final res =
          await _channel.invokeMapMethod<String, dynamic>('getAppVersion');
      final name = (res?['versionName'] as String?)?.trim();
      final code = (res?['versionCode'] as num?)?.toInt();
      return AppVersionInfo(
        versionName: (name != null && name.isNotEmpty) ? name : '2.0.0',
        buildNumber: (code != null && code > 0) ? code : 1,
      );
    } catch (_) {
      return const AppVersionInfo(versionName: '2.0.0', buildNumber: 1);
    }
  }

  Future<UpdateCheckResult> checkForUpdate({
    bool respectIgnored = false,
    bool throttle = false,
  }) async {
    final local = await getLocalVersion();
    if (!supported) {
      return UpdateCheckResult(
        status: UpdateCheckStatus.unsupported,
        localVersion: local,
      );
    }

    final prefs = await SharedPreferences.getInstance();
    if (throttle) {
      final lastMs = prefs.getInt(_kLastCheckKey) ?? 0;
      if (lastMs > 0 &&
          DateTime.now().millisecondsSinceEpoch - lastMs <
              _kAutoCheckInterval.inMilliseconds) {
        return UpdateCheckResult(
          status: UpdateCheckStatus.throttled,
          localVersion: local,
        );
      }
    }

    try {
      final dio = Dio(
        BaseOptions(
          connectTimeout: const Duration(seconds: 10),
          receiveTimeout: const Duration(seconds: 10),
        ),
      );
      final resp = await dio.get<Map<String, dynamic>>(kAndroidUpdateCheckUrl);
      await prefs.setInt(_kLastCheckKey, DateTime.now().millisecondsSinceEpoch);

      final data = resp.data;
      if (data == null) {
        return UpdateCheckResult(
          status: UpdateCheckStatus.upToDate,
          localVersion: local,
        );
      }
      final info = AppUpdateInfo.fromJson(data);
      if (info.tag.isEmpty || info.downloadUrl.isEmpty) {
        return UpdateCheckResult(
          status: UpdateCheckStatus.upToDate,
          localVersion: local,
        );
      }
      final newer = isRemoteNewer(
        localVersion: local.versionName,
        localBuild: local.buildNumber,
        remoteVersion: info.version,
        remoteBuild: info.buildNumber,
      );
      if (!newer) {
        return UpdateCheckResult(
          status: UpdateCheckStatus.upToDate,
          localVersion: local,
          update: info,
        );
      }
      if (respectIgnored && prefs.getString(_kIgnoredTagKey) == info.tag) {
        return UpdateCheckResult(
          status: UpdateCheckStatus.ignored,
          localVersion: local,
          update: info,
        );
      }
      return UpdateCheckResult(
        status: UpdateCheckStatus.available,
        localVersion: local,
        update: info,
      );
    } on DioException catch (e) {
      if (e.response?.statusCode == 404) {
        await prefs.setInt(_kLastCheckKey, DateTime.now().millisecondsSinceEpoch);
        return UpdateCheckResult(
          status: UpdateCheckStatus.upToDate,
          localVersion: local,
        );
      }
      return UpdateCheckResult(
        status: UpdateCheckStatus.failed,
        localVersion: local,
        error: e.message ?? '网络请求失败',
      );
    } catch (e) {
      return UpdateCheckResult(
        status: UpdateCheckStatus.failed,
        localVersion: local,
        error: e.toString(),
      );
    }
  }

  Future<void> ignoreVersion(String tag) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kIgnoredTagKey, tag);
  }

  Future<String> _updatesDir() async {
    final dir = await _channel.invokeMethod<String>('getUpdateCacheDir');
    if (dir == null || dir.isEmpty) {
      throw StateError('无法获取更新缓存目录');
    }
    return dir;
  }

  Future<String> downloadAndVerify(
    AppUpdateInfo info, {
    void Function(int received, int total)? onProgress,
    CancelToken? cancelToken,
  }) async {
    final dirPath = await _updatesDir();
    final dir = Directory(dirPath);
    if (!await dir.exists()) {
      await dir.create(recursive: true);
    }
    // Clean stale APK/part files before downloading a new build.
    await for (final entity in dir.list()) {
      if (entity is File &&
          (entity.path.endsWith('.apk') || entity.path.endsWith('.part'))) {
        try {
          await entity.delete();
        } catch (_) {}
      }
    }

    final safeTag = info.tag.replaceAll(RegExp(r'[^A-Za-z0-9._-]'), '_');
    final partFile = File('$dirPath/Oasis-$safeTag.apk.part');
    final finalFile = File('$dirPath/Oasis-$safeTag.apk');

    final candidates = <String>[
      if (info.downloadUrl.isNotEmpty) info.downloadUrl,
      if (info.directUrl.isNotEmpty && info.directUrl != info.downloadUrl)
        info.directUrl,
    ];
    if (candidates.isEmpty) {
      throw StateError('更新信息缺少下载地址');
    }

    final dio = Dio(
      BaseOptions(
        connectTimeout: const Duration(seconds: 15),
        receiveTimeout: const Duration(minutes: 5),
        followRedirects: true,
      ),
    );

    Object? lastErr;
    var downloaded = false;
    for (final url in candidates) {
      try {
        if (await partFile.exists()) await partFile.delete();
        await dio.download(
          url,
          partFile.path,
          cancelToken: cancelToken,
          onReceiveProgress: onProgress,
        );
        downloaded = true;
        break;
      } on DioException catch (e) {
        if (CancelToken.isCancel(e)) {
          if (await partFile.exists()) await partFile.delete();
          rethrow;
        }
        lastErr = e;
      } catch (e) {
        lastErr = e;
      }
    }
    if (!downloaded) {
      if (await partFile.exists()) await partFile.delete();
      throw StateError('下载失败：$lastErr');
    }

    if (info.sha256.isNotEmpty) {
      final digest = await sha256.bind(partFile.openRead()).first;
      final actual = digest.toString().toLowerCase();
      if (actual != info.sha256.toLowerCase()) {
        await partFile.delete();
        throw StateError('安装包 SHA-256 校验失败，已自动丢弃');
      }
    }

    if (await finalFile.exists()) await finalFile.delete();
    await partFile.rename(finalFile.path);
    return finalFile.path;
  }

  Future<bool> canInstallPackages() async {
    if (!supported) return false;
    try {
      return await _channel.invokeMethod<bool>('canInstallPackages') ?? false;
    } catch (_) {
      return false;
    }
  }

  Future<void> openInstallPermissionSettings() async {
    if (!supported) return;
    await _channel.invokeMethod<void>('openInstallPermissionSettings');
  }

  Future<void> installApk(String apkPath) async {
    if (!supported) return;
    await _channel.invokeMethod<void>('installApk', apkPath);
  }
}
