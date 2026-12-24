import 'dart:convert';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';

class ServerProfile {
  final String id;
  final String name;
  final String baseUrl;
  final String? tlsPinSha256;
  final String? accessToken;
  final String? refreshToken;

  const ServerProfile({
    required this.id,
    required this.name,
    required this.baseUrl,
    this.tlsPinSha256,
    this.accessToken,
    this.refreshToken,
  });

  ServerProfile copyWith({
    String? name,
    String? baseUrl,
    String? tlsPinSha256,
    String? accessToken,
    String? refreshToken,
  }) =>
      ServerProfile(
        id: id,
        name: name ?? this.name,
        baseUrl: baseUrl ?? this.baseUrl,
        tlsPinSha256: tlsPinSha256 ?? this.tlsPinSha256,
        accessToken: accessToken ?? this.accessToken,
        refreshToken: refreshToken ?? this.refreshToken,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'base_url': baseUrl,
        'tls_pin_sha256': tlsPinSha256,
        'access_token': accessToken,
        'refresh_token': refreshToken,
      };

  factory ServerProfile.fromJson(Map<String, dynamic> json) => ServerProfile(
        id: json['id'] as String,
        name: json['name'] as String,
        baseUrl: json['base_url'] as String,
        tlsPinSha256: json['tls_pin_sha256'] as String?,
        accessToken: json['access_token'] as String?,
        refreshToken: json['refresh_token'] as String?,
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
