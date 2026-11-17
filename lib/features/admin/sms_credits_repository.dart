import '../../core/api/api_client.dart';
import '../../core/models/sms_credits.dart';

/// Server-only access to the platform's SMS credit ledger. Super-admin only on
/// the API; a school user never sees another tenant's texts.
class SmsCreditsRepository {
  SmsCreditsRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  SmsCreditAccount _account(Object? value) => SmsCreditAccount.fromJson(
        _map(_map(value)['account'] ?? const {}),
      );

  /// Balance, lifetime totals and the most recent ledger rows.
  Future<SmsCreditAccount> account() async =>
      _account(await _api.get('/api/platform/sms/credits'));

  /// Adds credits (a purchase). Returns the refreshed account.
  Future<SmsCreditAccount> topUp(int credits, {String note = ''}) async =>
      _account(await _write('PUT', '/api/platform/sms/credits', {
        'topUp': credits,
        if (note.isNotEmpty) 'note': note,
      }));

  /// Records the difference between the current balance and [balance] as one
  /// adjustment, so the ledger still adds up. An unchanged balance is rejected
  /// by the API rather than written as a zero row.
  Future<SmsCreditAccount> setBalance(int balance, {String note = ''}) async =>
      _account(await _write('PUT', '/api/platform/sms/credits', {
        'balance': balance,
        if (note.isNotEmpty) 'note': note,
      }));

  /// The ledger alone, newest first.
  Future<SmsCreditAccount> activity({int limit = 100}) async {
    final res = _map(
      await _api.get('/api/platform/sms/activity?limit=$limit'),
    );
    return SmsCreditAccount.fromJson({
      'balance': res['balance'] ?? 0,
      'purchased': 0,
      'spent': 0,
      'sentThisMonth': 0,
      'activity': res['activity'] ?? const [],
    });
  }
}
