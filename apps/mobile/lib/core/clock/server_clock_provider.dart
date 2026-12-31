import 'dart:async';
import 'package:flutter_riverpod/flutter_riverpod.dart';

/// Holds the measured offset (serverUtc - deviceUtc) derived from X-Oasis-Time headers.
class ServerClockOffsetNotifier extends StateNotifier<Duration> {
  ServerClockOffsetNotifier() : super(Duration.zero);

  void calibrate(String? oasisTimeHeader) {
    if (oasisTimeHeader == null || oasisTimeHeader.isEmpty) return;
    final serverTime = DateTime.tryParse(oasisTimeHeader);
    if (serverTime == null) return;
    final next = serverTime.toUtc().difference(DateTime.now().toUtc());
    // Ignore sub-2s network jitter so listeners don't rebuild on every HTTP response.
    if ((next - state).abs() >= const Duration(seconds: 2)) {
      state = next;
    }
  }
}

final serverClockOffsetProvider =
    StateNotifierProvider<ServerClockOffsetNotifier, Duration>(
  (ref) => ServerClockOffsetNotifier(),
);

/// Emits a server-calibrated UTC DateTime every second so offline durations never freeze.
final serverClockProvider = StreamProvider<DateTime>((ref) async* {
  final offset = ref.watch(serverClockOffsetProvider);
  yield DateTime.now().toUtc().add(offset);
  yield* Stream.periodic(
    const Duration(seconds: 1),
    (_) => DateTime.now().toUtc().add(offset),
  );
});

String formatOfflineDuration(DateTime nowUtc, DateTime? offlineSinceUtc) {
  if (offlineSinceUtc == null) return '从未连接';
  final diff = nowUtc.difference(offlineSinceUtc.toUtc());
  if (diff.isNegative) return '已离线 0s';
  final h = diff.inHours;
  final m = diff.inMinutes.remainder(60);
  final s = diff.inSeconds.remainder(60);
  if (h > 0) return '已离线 ${h}h ${m}m ${s}s';
  if (m > 0) return '已离线 ${m}m ${s}s';
  return '已离线 ${s}s';
}
