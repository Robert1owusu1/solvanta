import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:http/http.dart' as http;

import '../sync/sync_queue.dart';

/// Raised for any non-2xx response or transport failure. `statusCode` is 0 for
/// network errors so callers can distinguish "unreachable" from "rejected".
class ApiException implements Exception {
  ApiException(this.statusCode, this.message, [this.body]);

  final int statusCode;
  final String message;
  final Map<String, dynamic>? body;

  bool get isNetwork => statusCode == 0;

  @override
  String toString() => 'ApiException($statusCode): $message';
}

/// Thin JSON-over-HTTP client for the SOLVANTA backend.
///
/// The default base URL is `http://127.0.0.1:8080`, which works for the host,
/// an emulator, and a physical device after `adb reverse tcp:8080 tcp:8080`.
/// Override with `--dart-define=SOLVANTA_API=<url>` (or the environment
/// variable `SOLVANTA_API_URL`, useful for tests).
///
/// Offline behaviour: when a **mutating** request (POST/PUT/PATCH/DELETE)
/// fails with a network error it is automatically captured in
/// `SyncQueue.instance` so nothing is silently lost — kind/payload default
/// to `api.<verb> <path>` and `{method, path, body}` (enough to re-issue the
/// request verbatim), and can be customised or disabled per call via
/// [request]. Reads and `/auth/*` payloads are never queued implicitly.
class ApiClient {
  ApiClient({String? baseUrl, http.Client? client, String? token})
    : baseUrl = (baseUrl ?? defaultApiBaseUrl()).replaceFirst(
        RegExp(r'/+$'),
        '',
      ),
      _client = client ?? http.Client() {
    // A release build must never send a bearer token over plain HTTP. The
    // loopback default is the offline/demo path; every real school endpoint
    // has to be HTTPS. Failing here is deliberate: silently leaking a live
    // session token to a LAN observer is worse than a clear startup error.
    final parsed = Uri.tryParse(this.baseUrl);
    final loopback =
        parsed != null &&
        (parsed.host == '127.0.0.1' ||
            parsed.host == 'localhost' ||
            parsed.host == '::1');
    if (kReleaseMode &&
        parsed != null &&
        parsed.scheme == 'http' &&
        !loopback) {
      throw StateError(
        'The SOLVANTA API must use HTTPS in a release build (got ${this.baseUrl}).',
      );
    }
    // A token from a previous login in this process is shared with every
    // later client, so independently constructed data sources (auth, safety,
    // …) can authenticate without re-logging-in.
    _token = token ?? sharedToken;
    // First client to exist becomes the outbox replayer, so items persisted
    // by a previous offline session are replayed without startup wiring.
    // The lead can still take over with SyncQueue.instance.setHandler(...).
    SyncQueue.instance.registerHandler(_replaySyncItem);
  }

  final String baseUrl;
  final http.Client _client;

  /// Session bearer token shared process-wide once `login()` succeeds. New
  /// [ApiClient]s (e.g. a fresh [RemoteDataSource] in a repository) adopt it,
  /// so API-mode features work beyond auth without re-authentication.
  static String? sharedToken;

  /// Called when a request that carried a bearer token is answered 401: the
  /// session is dead (expired, revoked, signed with another secret, or its
  /// school/user no longer exists), not just this one call. The app wires this
  /// to a sign-out and return to the sign-in screen, so a stale token cannot
  /// keep every pull and screen retrying forever.
  ///
  /// Credential checks are excluded — a wrong password on `DELETE /api/me` or
  /// `PATCH /api/users/:id/password`, and every `/auth/*` call — because those
  /// answer 401 too but the session itself is fine.
  static Future<void> Function()? onSessionExpired;

  /// Latched once a 401 has expired the session; a successful login clears it.
  static bool _sessionExpired = false;

  /// Test hook: forget the latch and any wired handler.
  @visibleForTesting
  static void resetSessionExpiryForTests() {
    _sessionExpired = false;
    onSessionExpired = null;
    sharedToken = null;
  }

  String? _token;

  /// Bearer token attached to every request once `login()` succeeds. Setting
  /// it also publishes it to [sharedToken] for other clients in this process;
  /// clearing it (logout) clears the shared session token as well.
  String? get token => _token;
  set token(String? value) {
    _token = value;
    if (value != null && value.isNotEmpty) {
      sharedToken = value;
      _sessionExpired = false;
    } else {
      sharedToken = null;
    }
  }

  static const _defineKey = String.fromEnvironment('SOLVANTA_API');

  /// The web app's API address from `config.json` beside the app, read once
  /// at startup by [loadRuntimeConfig] — so one build serves any host.
  static String? _runtimeApi;

  /// Reads `config.json` (web only, when no `SOLVANTA_API` was compiled in):
  /// `{"api": "https://api.school.com"}`, or `{"api": ":8080"}` for the API
  /// on the page's own host at that port. A missing or unreadable file
  /// leaves the app in offline-demo mode, as before.
  static Future<void> loadRuntimeConfig({http.Client? client}) async {
    if (!kIsWeb || _defineKey.isNotEmpty) return;
    final c = client ?? http.Client();
    try {
      final res = await c
          .get(Uri.base.resolve('config.json'))
          .timeout(const Duration(seconds: 3));
      if (res.statusCode == 200) {
        final api = (jsonDecode(res.body) as Map)['api'];
        _runtimeApi = api is String ? resolveRuntimeApi(api, Uri.base) : null;
      }
    } catch (_) {
      // No config: offline demo.
    } finally {
      if (client == null) c.close();
    }
  }

  /// Points the app at [api] as if `config.json` named it (null: none).
  @visibleForTesting
  static set debugRuntimeApi(String? api) => _runtimeApi = api;

  /// [api] from `config.json` as a full base URL: `:8080` means [page]'s own
  /// host on that port; blank means none.
  @visibleForTesting
  static String? resolveRuntimeApi(String api, Uri page) {
    final a = api.trim();
    if (a.isEmpty) return null;
    if (RegExp(r'^:\d{1,5}$').hasMatch(a)) {
      return '${page.scheme}://${page.host}$a';
    }
    return a;
  }

  /// Whether an API endpoint was configured (the `SOLVANTA_API` dart-define,
  /// the web app's `config.json`, or the `SOLVANTA_API_URL` environment
  /// variable), as opposed to the offline-demo localhost fallback.
  static bool get isConfigured =>
      _defineKey.isNotEmpty ||
      _runtimeApi != null ||
      (!kIsWeb &&
          (Platform.environment['SOLVANTA_API_URL']?.trim().isNotEmpty ??
              false));

  static String defaultApiBaseUrl() {
    if (_defineKey.isNotEmpty) return _defineKey;
    final runtime = _runtimeApi;
    if (runtime != null) return runtime;
    // Platform.environment is unsupported in the browser; web builds take
    // the endpoint from --dart-define=SOLVANTA_API only.
    final env = kIsWeb ? null : Platform.environment['SOLVANTA_API_URL'];
    if (env != null && env.trim().isNotEmpty) return env.trim();
    return 'http://127.0.0.1:8080';
  }

  Future<dynamic> get(String path) => _send('GET', path, null);
  Future<dynamic> post(String path, [Object? body]) =>
      _send('POST', path, body);
  Future<dynamic> put(String path, [Object? body]) => _send('PUT', path, body);
  Future<dynamic> patch(String path, [Object? body]) =>
      _send('PATCH', path, body);
  Future<dynamic> delete(String path) => _send('DELETE', path, null);

  /// Sends an arbitrary request with explicit outbox control. This is the
  /// escape hatch for callers that need to customise what a network failure
  /// queues: Dart doesn't allow named parameters alongside post/put/patch/
  /// delete's optional positional `body`, so those keep their exact public
  /// signatures (with the sensible auto-queue default) and this method
  /// carries the optional named parameters:
  ///
  /// * [syncKind] — outbox category (default `api.<verb> <path>`), e.g.
  ///   pass `'message.send'` so your replay handler can dispatch on it.
  /// * [syncPayload] — merged *over* the built-in `method`/`path`/`body`
  ///   replay fields (your keys win on clashes).
  /// * [offlineQueue] — force queueing on or off; null (default) applies
  ///   the policy: mutating, non-`/auth` requests queue, reads never do.
  Future<dynamic> request(
    String method,
    String path, {
    Object? body,
    String? syncKind,
    Map<String, dynamic>? syncPayload,
    bool? offlineQueue,
  }) => _send(
    method,
    path,
    body,
    syncKind: syncKind,
    syncPayload: syncPayload,
    offlineQueue: offlineQueue,
  );

  Future<dynamic> _send(
    String method,
    String path,
    Object? body, {
    String? syncKind,
    Map<String, dynamic>? syncPayload,
    bool? offlineQueue,
  }) async {
    final uri = Uri.parse('$baseUrl$path');
    // The token this request actually carries: after a re-login an older
    // client may still hold the previous session's token, and its 401 must
    // not tear down the fresh session (see [_expireSessionIfDead]).
    final bearer = token;
    final headers = <String, String>{
      if (body != null) 'Content-Type': 'application/json',
      if (bearer != null && bearer.isNotEmpty)
        'Authorization': 'Bearer $bearer',
    };

    // --- Offline outbox decision ---------------------------------------
    final mutating = method != 'GET' && method != 'HEAD';
    // An explicit offlineQueue always wins; otherwise queue only mutating,
    // non-auth requests. Auth payloads (passwords!) must never be persisted
    // implicitly, and reads are re-fetchable — neither queues by default.
    final shouldQueue = offlineQueue ?? (mutating && !path.startsWith('/auth'));
    final kind = syncKind ?? 'api.${method.toLowerCase()} $path';
    final payload = <String, dynamic>{
      'method': method,
      'path': path,
      'body': body,
      ...?syncPayload,
    };

    // Network failures are queued best-effort; the original error is still
    // what callers see (the outbox must never mask it).
    ApiException networkFailure(String message) {
      if (shouldQueue) _queueOff(kind, payload);
      return ApiException(0, message);
    }

    final start = DateTime.now();
    try {
      final res = switch (method) {
        'GET' => await _client.get(uri, headers: headers),
        'POST' => await _client.post(uri, headers: headers, body: _enc(body)),
        'PUT' => await _client.put(uri, headers: headers, body: _enc(body)),
        'PATCH' => await _client.patch(uri, headers: headers, body: _enc(body)),
        'DELETE' => await _client.delete(uri, headers: headers),
        _ => throw ArgumentError('unsupported method $method'),
      };
      return _decode(res);
    } on ApiException catch (e) {
      if (e.statusCode == 401) _expireSessionIfDead(method, path, bearer);
      // A 401/403 on a mutating request means the *session* is wrong, not the
      // payload: the record is valid and only the credential is stale. Capture
      // it in the outbox exactly as an outage would, so it is retried after a
      // sign-in and stays visible as a pending change. Previously only
      // transport failures queued, so callers that caught this error left
      // nothing behind — the write was never retried and never happened.
      // `/auth/*` is already excluded by [shouldQueue], so a password can
      // never be persisted this way.
      if (shouldQueue && (e.statusCode == 401 || e.statusCode == 403)) {
        await _queueOff(kind, payload);
      }
      rethrow;
    } on SocketException {
      throw networkFailure('Cannot reach $baseUrl');
    } on HttpException catch (e) {
      throw networkFailure(e.message);
    } on TimeoutException {
      throw networkFailure(
        'Timed out after ${DateTime.now().difference(start)}',
      );
    } on http.ClientException catch (e) {
      throw networkFailure(e.message);
    }
  }

  /// Whether [path] answers 401 for a *wrong password* while the session is
  /// still valid, rather than for an expired or revoked token.
  static bool _isCredentialCheck(String method, String path) {
    if (path.startsWith('/auth')) return true;
    if (method == 'DELETE' && path == '/api/me') return true;
    return method == 'PATCH' &&
        RegExp(r'^/api/users/[^/]+/password$').hasMatch(path);
  }

  /// A token-bearing request was answered 401: drop the token and tell the app
  /// once, so it signs out instead of retrying a session nothing accepts.
  ///
  /// [carried] is the token the failed request sent. It must still be the
  /// live one: a client built before a re-login keeps the old token, and its
  /// 401 says nothing about the session the app is using now.
  void _expireSessionIfDead(String method, String path, String? carried) {
    if (carried == null || carried.isEmpty || _sessionExpired) return;
    if (_isCredentialCheck(method, path)) return;
    if (carried != (sharedToken ?? _token)) {
      if (_token == carried) _token = null;
      return;
    }
    _sessionExpired = true;
    _token = null;
    sharedToken = null;
    final handler = onSessionExpired;
    if (handler != null) unawaited(handler());
  }

  /// Best-effort enqueue — never throws or rejects, because the caller is
  /// already throwing the real [ApiException].
  Future<void> _queueOff(String kind, Map<String, dynamic> payload) async {
    try {
      await SyncQueue.instance.enqueue(kind, payload);
    } catch (e) {
      debugPrint('[ApiClient] outbox enqueue failed: $e');
    }
  }

  /// Replays an outbox item created by [_send] by re-issuing the exact
  /// request with queueing disabled (so a replay can never enqueue itself).
  /// Registered with `SyncQueue` from the constructor.
  ///
  /// Result mapping: success → true (item removed); network error or 5xx →
  /// false (kept, `lastError` + backoff); 401/403 → rethrown (kept, real
  /// reason in `lastError`, retried after a sign-in); other HTTP rejections
  /// (4xx) → dropped with a loud log, since replaying a permanently rejected
  /// operation would poison the outbox forever.
  Future<bool> _replaySyncItem(SyncItem item) async {
    final method = item.payload['method'];
    final path = item.payload['path'];
    if (method is! String || path is! String) {
      debugPrint(
        '[ApiClient] cannot replay ${item.id} (${item.kind}): '
        'missing method/path — register a custom handler',
      );
      return false;
    }
    try {
      await _send(method, path, item.payload['body'], offlineQueue: false);
      return true;
    } on ApiException catch (e) {
      if (e.isNetwork || e.statusCode >= 500) return false;
      // Stale session or insufficient role: the payload itself would be
      // accepted once the user signs in again, so rethrow rather than drop —
      // SyncQueue then keeps the item, records the real reason in
      // `lastError` and applies its backoff. Dropping these lost school
      // records outright, silently, while the UI reported success.
      if (e.statusCode == 401 || e.statusCode == 403) rethrow;
      debugPrint(
        '[ApiClient] dropping rejected outbox item '
        '${item.id} (${item.kind}): $e',
      );
      return true;
    } catch (e) {
      debugPrint('[ApiClient] replay of ${item.id} failed: $e');
      return false;
    }
  }

  /// Uploads raw bytes (a scan photo). Never queued: the outbox only holds
  /// JSON, so callers keep the bytes and retry themselves.
  Future<void> putBytes(
    String path,
    Uint8List bytes,
    String contentType,
  ) async {
    try {
      final res = await _client.put(
        Uri.parse('$baseUrl$path'),
        headers: {
          'Content-Type': contentType,
          if (token != null && token!.isNotEmpty)
            'Authorization': 'Bearer $token',
        },
        body: bytes,
      );
      _decode(res);
    } on SocketException {
      throw ApiException(0, 'Cannot reach $baseUrl');
    } on http.ClientException catch (e) {
      throw ApiException(0, e.message);
    }
  }

  /// Posts raw bytes with a custom [contentType] and decodes the JSON
  /// response. Used for question-paper uploads: the server OCRs the file and
  /// returns candidate questions. Never queued.
  Future<dynamic> postRaw(
    String path,
    Uint8List bytes,
    String contentType,
  ) async {
    try {
      final res = await _client.post(
        Uri.parse('$baseUrl$path'),
        headers: {
          'Content-Type': contentType,
          if (token != null && token!.isNotEmpty)
            'Authorization': 'Bearer $token',
        },
        body: bytes,
      );
      return _decode(res);
    } on SocketException {
      throw ApiException(0, 'Cannot reach $baseUrl');
    } on http.ClientException catch (e) {
      throw ApiException(0, e.message);
    }
  }

  /// Downloads raw bytes with a JSON body (a generated report PDF or ZIP).
  ///
  /// Like [getBytes] this is never queued: the document is produced from
  /// server-held records, so retrying offline would either fail or duplicate a
  /// release decision. Callers show "connect to the school server" instead.
  Future<Uint8List> postBytes(String path, [Object? body]) async {
    try {
      final res = await _client.post(
        Uri.parse('$baseUrl$path'),
        headers: {
          if (body != null) 'Content-Type': 'application/json',
          if (token != null && token!.isNotEmpty)
            'Authorization': 'Bearer $token',
        },
        body: _enc(body),
      );
      if (res.statusCode >= 200 && res.statusCode < 300) return res.bodyBytes;
      _decode(res);
      throw ApiException(res.statusCode, 'Request failed (${res.statusCode})');
    } on SocketException {
      throw ApiException(0, 'Cannot reach $baseUrl');
    } on http.ClientException catch (e) {
      throw ApiException(0, e.message);
    }
  }

  /// Downloads raw bytes (a scan photo).
  Future<Uint8List> getBytes(String path) async {
    try {
      final res = await _client.get(
        Uri.parse('$baseUrl$path'),
        headers: {
          if (token != null && token!.isNotEmpty)
            'Authorization': 'Bearer $token',
        },
      );
      if (res.statusCode >= 200 && res.statusCode < 300) return res.bodyBytes;
      _decode(res);
      throw ApiException(res.statusCode, 'Request failed (${res.statusCode})');
    } on SocketException {
      throw ApiException(0, 'Cannot reach $baseUrl');
    } on http.ClientException catch (e) {
      throw ApiException(0, e.message);
    }
  }

  Object? _enc(Object? body) => body == null ? null : jsonEncode(body);

  dynamic _decode(http.Response res) {
    dynamic data;
    try {
      data = res.body.isEmpty ? null : jsonDecode(res.body);
    } on FormatException {
      data = null;
    }
    if (res.statusCode >= 200 && res.statusCode < 300) return data;

    var message = 'Request failed (${res.statusCode})';
    Map<String, dynamic>? map = data is Map
        ? Map<String, dynamic>.from(data)
        : null;
    if (map != null && map['error'] is String) message = map['error'] as String;
    throw ApiException(res.statusCode, message, map);
  }

  void close() => _client.close();
}
