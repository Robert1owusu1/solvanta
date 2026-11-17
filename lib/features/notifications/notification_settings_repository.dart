import '../../core/api/api_client.dart';
import '../../core/models/notification_preferences.dart';

/// Server-only access to the Phase 5 notification settings: per-account
/// channel choices and VAPID web-push subscriptions.
///
/// Every write passes `offlineQueue: false`. A channel choice is a setting the
/// user expects to be saved immediately, and a push subscription is a browser
/// capability that cannot be registered later by replaying a queued request.
/// Failing loudly lets the screen say what went wrong.
class NotificationSettingsRepository {
  NotificationSettingsRepository({ApiClient? client})
      : _api = client ?? ApiClient();

  final ApiClient _api;

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  /// The signed-in user's saved choices, or the defaults when nothing has been
  /// saved yet (every channel on).
  Future<NotificationPreferences> preferences() async {
    final res = _map(await _api.get('/api/notifications/preferences'));
    return NotificationPreferences.fromJson(
      _map(res['preferences'] ?? const {}),
    );
  }

  /// Saves the choices. The API accepts a partial body, so the whole current
  /// set is sent — a switch toggled twice ends up exactly as shown.
  Future<NotificationPreferences> save(NotificationPreferences prefs) async {
    final res = _map(await _write(
      'PUT',
      '/api/notifications/preferences',
      {
        'inApp': prefs.inApp,
        'push': prefs.push,
        'email': prefs.email,
        'sms': prefs.sms,
        if (prefs.kinds.isNotEmpty) 'kinds': prefs.kinds,
      },
    ));
    return NotificationPreferences.fromJson(
      _map(res['preferences'] ?? const {}),
    );
  }

  Future<WebPushStatus> pushStatus() async =>
      WebPushStatus.fromJson(_map(await _api.get('/api/notifications/push/status')));

  /// The browser's application server key. Empty when this deployment has no
  /// VAPID key configured (web push is off, not broken).
  Future<String> vapidKey() async {
    final res = _map(await _api.get('/api/notifications/push/vapid-key'));
    return (res['publicKey'] ?? '') as String;
  }

  /// Registers one browser endpoint. Re-subscribing the same endpoint is an
  /// upsert, because browsers rotate their keys.
  Future<String> subscribe({
    required String endpoint,
    required String p256dh,
    required String auth,
    String userAgent = '',
    String platform = 'web',
  }) async {
    final res = _map(await _write('POST', '/api/notifications/push/subscribe', {
      'endpoint': endpoint,
      'keys': {'p256dh': p256dh, 'auth': auth},
      'userAgent': userAgent,
      'platform': platform,
    }));
    return (res['id'] ?? '') as String;
  }

  /// Removes one of the caller's own endpoints.
  Future<void> unsubscribe(String id) =>
      _write('POST', '/api/notifications/push/unsubscribe', {'id': id});
}
