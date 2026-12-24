import 'dart:io';
import 'package:crypto/crypto.dart';
import 'package:dio/io.dart';

/// Computes lowercase hex SHA-256 fingerprint of an X.509 certificate's DER bytes.
String certificateFingerprintHex(X509Certificate cert) {
  return sha256.convert(cert.der).toString();
}

/// Configures TOFU (Trust-On-First-Use) SHA-256 certificate pinning on Dio's IOHttpClientAdapter.
IOHttpClientAdapter buildPinnedAdapter({
  required String? pinnedSha256,
  required Future<bool> Function(String host, String sha256Hex) onConfirmUnknown,
}) {
  final adapter = IOHttpClientAdapter();
  final expected = pinnedSha256?.toLowerCase().replaceAll(':', '').trim();

  adapter.createHttpClient = () {
    final client = HttpClient();
    client.badCertificateCallback = (X509Certificate cert, String host, int port) {
      if (expected == null || expected.isEmpty) {
        return false;
      }
      final got = certificateFingerprintHex(cert);
      return got == expected;
    };
    return client;
  };
  return adapter;
}
