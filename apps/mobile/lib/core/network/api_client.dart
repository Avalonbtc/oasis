import 'package:dio/dio.dart';

/// Builds a Dio client with:
/// - X-Oasis-Time clock calibration on every response
/// - QueuedInterceptorsWrapper guaranteeing concurrent 401s trigger ONLY ONE refresh call
/// - Cross-isolate token reload before refreshing (so background monitor rotations aren't treated as reuse)
/// - Session preserved on network/timeout/5xx errors; cleared ONLY on explicit HTTP 401/403 from refresh
Dio buildOasisDio({
  required String baseUrl,
  required String? Function() getAccessToken,
  required String? Function() getRefreshToken,
  required Future<void> Function(String access, String refresh) onTokensUpdated,
  required void Function(String? oasisTimeHeader) onServerTime,
  required Future<void> Function() onSessionExpired,
  Future<void> Function()? reloadTokensFromStore,
  Future<T> Function<T>(Future<T> Function() action)? withRefreshLock,
  HttpClientAdapter? httpClientAdapter,
  HttpClientAdapter? refreshHttpClientAdapter,
  void Function(void Function())? registerDispose,
}) {
  final dio = Dio(BaseOptions(
    baseUrl: baseUrl,
    connectTimeout: const Duration(seconds: 10),
    receiveTimeout: const Duration(seconds: 20),
    headers: const {'Accept': 'application/json'},
  ));
  if (httpClientAdapter != null) {
    dio.httpClientAdapter = httpClientAdapter;
  }

  final refreshDio = Dio(BaseOptions(
    baseUrl: baseUrl,
    connectTimeout: const Duration(seconds: 10),
    receiveTimeout: const Duration(seconds: 10),
    headers: const {'Accept': 'application/json'},
  ));
  if (refreshHttpClientAdapter != null) {
    refreshDio.httpClientAdapter = refreshHttpClientAdapter;
  }

  // Separate client without QueuedInterceptorsWrapper so failed replayed requests
  // never re-enter dio's onError queue and deadlock.
  final replayDio = Dio(BaseOptions(
    baseUrl: baseUrl,
    connectTimeout: const Duration(seconds: 10),
    receiveTimeout: const Duration(seconds: 20),
    headers: const {'Accept': 'application/json'},
  ));
  if (httpClientAdapter != null) {
    replayDio.httpClientAdapter = httpClientAdapter;
  }

  registerDispose?.call(() {
    refreshDio.close(force: true);
    replayDio.close(force: true);
  });

  Future<Response<dynamic>> replayWith(RequestOptions opts, String token) async {
    opts.extra['_oasis_retried'] = true;
    opts.headers['Authorization'] = 'Bearer $token';
    final resp = await replayDio.fetch(opts);
    onServerTime(resp.headers.value('x-oasis-time'));
    return resp;
  }

  dio.interceptors.add(
    QueuedInterceptorsWrapper(
      onRequest: (options, handler) {
        final token = getAccessToken();
        if (token != null && token.isNotEmpty) {
          options.headers['Authorization'] = 'Bearer $token';
        }
        handler.next(options);
      },
      onResponse: (response, handler) {
        onServerTime(response.headers.value('x-oasis-time'));
        handler.next(response);
      },
      onError: (err, handler) async {
        final status = err.response?.statusCode;
        final path = err.requestOptions.path;
        final skipAuthRefresh = path.contains('/auth/device/refresh') ||
            path.contains('/auth/device/login') ||
            path.contains('/auth/device/logout');
        final alreadyRetried = err.requestOptions.extra['_oasis_retried'] == true;
        if (status != 401 || skipAuthRefresh || alreadyRetried) {
          return handler.next(err);
        }

        final sentAuth = '${err.requestOptions.headers['Authorization'] ?? ''}';
        final sentToken = sentAuth.startsWith('Bearer ')
            ? sentAuth.substring(7).trim()
            : '';

        // 1. Another queued request already rotated the token -> replay without refreshing.
        final memToken = getAccessToken() ?? '';
        if (memToken.isNotEmpty && memToken != sentToken) {
          try {
            return handler.resolve(await replayWith(err.requestOptions, memToken));
          } on DioException catch (retryErr) {
            return handler.next(retryErr);
          }
        }

        // 2. Background monitor isolate may have rotated tokens on disk -> reload & replay.
        if (reloadTokensFromStore != null) {
          try {
            await reloadTokensFromStore();
          } catch (_) {}
          final diskToken = getAccessToken() ?? '';
          if (diskToken.isNotEmpty && diskToken != sentToken) {
            try {
              return handler.resolve(await replayWith(err.requestOptions, diskToken));
            } on DioException catch (retryErr) {
              return handler.next(retryErr);
            }
          }
        }

        final refresh = getRefreshToken();
        if (refresh == null || refresh.isEmpty) {
          await onSessionExpired();
          return handler.next(err);
        }

        try {
          Future<void> runRefresh() async {
            if (reloadTokensFromStore != null) {
              try {
                await reloadTokensFromStore();
              } catch (_) {}
              final diskToken = getAccessToken() ?? '';
              if (diskToken.isNotEmpty && diskToken != sentToken) {
                return;
              }
            }
            final curRefresh = getRefreshToken();
            if (curRefresh == null || curRefresh.isEmpty) {
              await onSessionExpired();
              return;
            }
            final resp = await refreshDio.post(
              '/api/v1/auth/device/refresh',
              data: {'refresh_token': curRefresh},
            );
            final body = resp.data as Map<String, dynamic>;
            await onTokensUpdated(
              body['access_token'] as String,
              body['refresh_token'] as String,
            );
          }

          if (withRefreshLock != null) {
            await withRefreshLock(runRefresh);
          } else {
            await runRefresh();
          }

          final nextToken = getAccessToken() ?? '';
          if (nextToken.isEmpty) {
            return handler.next(err);
          }
          return handler.resolve(await replayWith(err.requestOptions, nextToken));
        } on DioException catch (refreshErr) {
          final refreshStatus = refreshErr.response?.statusCode;
          // Preserve session on network blips, timeouts, DNS errors, or 5xx.
          // Only log out when the server explicitly rejects/revokes the refresh token.
          if (refreshStatus == 401 || refreshStatus == 403) {
            await onSessionExpired();
          }
          return handler.next(err);
        } catch (_) {
          // Unexpected local/parsing error: keep session alive.
          return handler.next(err);
        }
      },
    ),
  );

  return dio;
}
