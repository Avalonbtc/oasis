import 'dart:async';
import 'dart:convert';
import 'package:dio/dio.dart';

/// Auto-reconnecting foreground SSE client subscribed to `/api/v1/stream`.
/// Buffers partial UTF-8 chunks across TCP packets so event/data lines never split.
class OasisSseClient {
  final Dio dio;
  CancelToken? _cancelToken;
  bool _closed = false;

  OasisSseClient(this.dio);

  static const _backoffSteps = [
    Duration(seconds: 1),
    Duration(seconds: 2),
    Duration(seconds: 5),
    Duration(seconds: 15),
  ];

  Stream<Map<String, dynamic>> connect({
    void Function(bool connected)? onConnectionState,
  }) async* {
    var attempt = 0;
    while (!_closed) {
      final token = CancelToken();
      _cancelToken = token;
      try {
        final resp = await dio.get<ResponseBody>(
          '/api/v1/stream',
          cancelToken: token,
          options: Options(
            responseType: ResponseType.stream,
            receiveTimeout: Duration.zero,
            headers: const {'Accept': 'text/event-stream'},
          ),
        );
        final stream = resp.data?.stream;
        if (stream == null) {
          throw StateError('empty SSE response stream');
        }
        attempt = 0;
        onConnectionState?.call(true);

        String? currentEvent;
        final lineBuffer = StringBuffer();
        await for (final chunk in utf8.decoder.bind(stream)) {
          if (_closed) break;
          lineBuffer.write(chunk);
          var buffered = lineBuffer.toString();
          var nlIdx = buffered.indexOf('\n');
          while (nlIdx >= 0) {
            final line = buffered.substring(0, nlIdx).replaceAll('\r', '');
            buffered = buffered.substring(nlIdx + 1);
            if (line.isEmpty) {
              currentEvent = null;
            } else if (line.startsWith('event:')) {
              currentEvent = line.substring(6).trim();
            } else if (line.startsWith('data:') && currentEvent != null) {
              final dataStr = line.substring(5).trim();
              try {
                yield {
                  'event': currentEvent,
                  'data': jsonDecode(dataStr),
                };
              } catch (_) {
                // Ignore malformed keepalive frames.
              }
            }
            nlIdx = buffered.indexOf('\n');
          }
          lineBuffer
            ..clear()
            ..write(buffered);
        }
      } catch (_) {
        // Reconnect below unless explicitly closed.
      } finally {
        if (!_closed) onConnectionState?.call(false);
      }

      if (_closed) break;
      final wait = _backoffSteps[attempt.clamp(0, _backoffSteps.length - 1)];
      attempt++;
      await Future<void>.delayed(wait);
    }
  }

  void close() {
    _closed = true;
    _cancelToken?.cancel('sse closed');
    _cancelToken = null;
  }
}
