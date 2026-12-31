import 'dart:convert';
import 'dart:io';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

/// Process-local & cross-isolate mutex using atomic directory creation.
/// Unlike POSIX `fcntl` file locks (which are per-process on Android),
/// `mkdir` is strictly atomic across sibling Dart isolates in the same process.
Future<T> withCrossIsolateRefreshLock<T>(Future<T> Function() action) async {
  final lockDir =
      Directory('${Directory.systemTemp.path}/oasis_token_refresh.lockdir');
  final deadline = DateTime.now().add(const Duration(seconds: 15));
  var acquired = false;
  while (DateTime.now().isBefore(deadline)) {
    try {
      await lockDir.create(recursive: false);
      acquired = true;
      break;
    } on FileSystemException {
      try {
        final stat = await lockDir.stat();
        if (stat.type == FileSystemEntityType.directory &&
            DateTime.now().difference(stat.modified) >
                const Duration(seconds: 30)) {
          await lockDir.delete(recursive: true);
          continue;
        }
      } catch (_) {}
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
  }
  try {
    return await action();
  } finally {
    if (acquired) {
      try {
        await lockDir.delete(recursive: true);
      } catch (_) {}
    }
  }
}

class ServerProfile {
  final String id;
  final String name;
  final String baseUrl;
  final String? tlsPinSha256;
  final String? accessToken;
  final String? refreshToken;
  final String role;

  const ServerProfile({
    required this.id,
    required this.name,
    required this.baseUrl,
    this.tlsPinSha256,
    this.accessToken,
    this.refreshToken,
    this.role = 'admin',
  });

  bool get isReadOnly => role.toLowerCase() == 'viewer';

  ServerProfile copyWith({
    String? name,
    String? baseUrl,
    String? tlsPinSha256,
    String? accessToken,
    String? refreshToken,
    String? role,
  }) =>
      ServerProfile(
        id: id,
        name: name ?? this.name,
        baseUrl: baseUrl ?? this.baseUrl,
        tlsPinSha256: tlsPinSha256 ?? this.tlsPinSha256,
        accessToken: accessToken ?? this.accessToken,
        refreshToken: refreshToken ?? this.refreshToken,
        role: role ?? this.role,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'base_url': baseUrl,
        'tls_pin_sha256': tlsPinSha256,
        'access_token': accessToken,
        'refresh_token': refreshToken,
        'role': role,
      };

  factory ServerProfile.fromJson(Map<String, dynamic> json) => ServerProfile(
        id: json['id'] as String,
        name: json['name'] as String,
        baseUrl: json['base_url'] as String,
        tlsPinSha256: json['tls_pin_sha256'] as String?,
        accessToken: json['access_token'] as String?,
        refreshToken: json['refresh_token'] as String?,
        role: (json['role'] as String?)?.trim().isNotEmpty == true
            ? (json['role'] as String).trim().toLowerCase()
            : 'admin',
      );
}

class SecureStore {
  static const _serversKey = 'oasis_servers_v2';
  static const _activeIdKey = 'oasis_active_server_id';
  final FlutterSecureStorage _storage = const FlutterSecureStorage(
    iOptions: IOSOptions(accessibility: KeychainAccessibility.first_unlock),
  );

  Future<List<ServerProfile>> loadServers() async {
    final raw = await _storage.read(key: _serversKey);
    if (raw == null || raw.isEmpty) return const [];
    final list = jsonDecode(raw) as List<dynamic>;
    return list.map((e) => ServerProfile.fromJson(e as Map<String, dynamic>)).toList();
  }

  Future<void> saveServers(List<ServerProfile> servers) async {
    final raw = jsonEncode(servers.map((e) => e.toJson()).toList());
    await _storage.write(key: _serversKey, value: raw);
  }

  Future<String?> getActiveServerId() => _storage.read(key: _activeIdKey);
  Future<void> setActiveServerId(String id) => _storage.write(key: _activeIdKey, value: id);
}
