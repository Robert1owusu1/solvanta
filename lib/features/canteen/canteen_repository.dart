import '../../core/api/api_client.dart';
import '../../core/models/canteen.dart';
import '../../core/models/class_room.dart';
import '../../core/models/school_term.dart';

/// Server-only access to the canteen (EduMetrics parity, Phase 6a).
///
/// Every write passes `offlineQueue: false`: a purse and its ledger are shared
/// school money, and replaying a stale top-up or purchase from a queue could
/// move cash twice. The screens say "connect to the school server" instead.
class CanteenRepository {
  CanteenRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  List<Map<String, dynamic>> _rows(Object? value) => [
        for (final r in (value as List? ?? const []))
          (r as Map).cast<String, dynamic>(),
      ];

  String _query(Map<String, String> parts) {
    final q = [
      for (final e in parts.entries)
        if (e.value.isNotEmpty)
          '${e.key}=${Uri.encodeQueryComponent(e.value)}',
    ];
    return q.isEmpty ? '' : '?${q.join('&')}';
  }

  // --- Purses -------------------------------------------------------------

  Future<List<CanteenAccount>> accounts({
    String term = '',
    String classId = '',
    String studentId = '',
    String q = '',
  }) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/canteen/accounts${_query({'term': term, 'classId': classId, 'studentId': studentId, 'q': q})}')))
          CanteenAccount.fromJson(r),
      ];

  Future<CanteenAccount> account(String id) async =>
      CanteenAccount.fromJson(_map(await _api.get('/api/canteen/accounts/$id')));

  /// Opens one pupil's purse. Idempotent per pupil + term on the server.
  Future<CanteenAccount> openAccount({
    required String studentId,
    String term = '',
    int termFee = 0,
  }) async =>
      CanteenAccount.fromJson(_map(await _write('POST', '/api/canteen/accounts', {
        'studentId': studentId,
        if (term.isNotEmpty) 'term': term,
        'termFee': termFee,
      })));

  /// Opens a purse for every active pupil in a class. Returns the server's
  /// per-row report so the screen can say how many were new.
  Future<Map<String, dynamic>> initialize({
    required String classId,
    String term = '',
    int termFee = 0,
  }) async =>
      _map(await _write('POST', '/api/canteen/accounts/initialize', {
        'classId': classId,
        if (term.isNotEmpty) 'term': term,
        'termFee': termFee,
      }));

  // --- Term fees ----------------------------------------------------------

  Future<List<CanteenTermFee>> termFees({String term = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/canteen/term-fees${_query({'term': term})}')))
          CanteenTermFee.fromJson(r),
      ];

  Future<CanteenTermFee> saveTermFee({
    required String classId,
    required int amount,
    String term = '',
  }) async =>
      CanteenTermFee.fromJson(_map(await _write('POST', '/api/canteen/term-fees', {
        'classId': classId,
        'amount': amount,
        if (term.isNotEmpty) 'term': term,
      })));

  Future<void> deleteTermFee(String id) =>
      _write('DELETE', '/api/canteen/term-fees/$id');

  // --- Money --------------------------------------------------------------

  Future<CanteenAccount> topUp({
    required String accountId,
    required int amount,
    String method = 'cash',
    String reference = '',
    String? id,
  }) async {
    final body = _map(await _write('POST', '/api/canteen/top-ups', {
      if (id != null && id.isNotEmpty) 'id': id,
      'accountId': accountId,
      'amount': amount,
      'method': method,
      if (reference.isNotEmpty) 'reference': reference,
    }));
    return CanteenAccount.fromJson((body['account'] as Map).cast<String, dynamic>());
  }

  Future<CanteenAccount> postTransaction({
    required String accountId,
    required String kind,
    required int amount,
    String direction = '',
    String method = '',
    String note = '',
  }) async {
    final body = _map(await _write('POST', '/api/canteen/transactions', {
      'accountId': accountId,
      'kind': kind,
      'amount': amount,
      if (direction.isNotEmpty) 'direction': direction,
      if (method.isNotEmpty) 'method': method,
      if (note.isNotEmpty) 'note': note,
    }));
    return CanteenAccount.fromJson((body['account'] as Map).cast<String, dynamic>());
  }

  Future<List<CanteenTransaction>> transactions({
    String accountId = '',
    String studentId = '',
    String term = '',
    String kind = '',
    String from = '',
    String to = '',
  }) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/canteen/transactions${_query({'accountId': accountId, 'studentId': studentId, 'term': term, 'kind': kind, 'from': from, 'to': to})}')))
          CanteenTransaction.fromJson(r),
      ];

  Future<CanteenStudentReport> studentReport({
    required String studentId,
    String term = '',
  }) async =>
      CanteenStudentReport.fromJson(_map(await _api.get(
          '/api/canteen-analytics/student-term-report${_query({'studentId': studentId, 'term': term})}')));

  // --- Analytics ----------------------------------------------------------

  Future<CanteenOverview> overview({String term = '', String classId = ''}) async =>
      CanteenOverview.fromJson(_map(await _api.get(
          '/api/canteen-analytics/overview${_query({'term': term, 'classId': classId})}')));

  Future<List<CanteenClassRow>> byClass({String term = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/canteen-analytics/by-class${_query({'term': term})}')))
          CanteenClassRow.fromJson(r),
      ];

  Future<List<CanteenMethodRow>> byPaymentMethod({String term = ''}) async => [
        for (final r in _rows(await _api.get(
            '/api/canteen-analytics/by-payment-method${_query({'term': term})}')))
          CanteenMethodRow.fromJson(r),
      ];

  Future<List<CanteenStudentRow>> owingStudents({String term = '', String classId = ''}) async => [
        for (final r in _rows(await _api.get(
            '/api/canteen-analytics/owing-students${_query({'term': term, 'classId': classId})}')))
          CanteenStudentRow.fromJson(r),
      ];

  Future<List<CanteenStudentRow>> topFundedStudents({String term = ''}) async => [
        for (final r in _rows(await _api.get(
            '/api/canteen-analytics/top-funded-students${_query({'term': term})}')))
          CanteenStudentRow.fromJson(r),
      ];

  Future<List<CanteenTrendPoint>> trends({String term = '', String period = 'day'}) async => [
        for (final r in _rows(await _api.get(
            '/api/canteen-analytics/transaction-trends${_query({'term': term, 'period': period})}')))
          CanteenTrendPoint.fromJson(r),
      ];

  // --- Read-only support data --------------------------------------------

  Future<List<ClassRoom>> classes() async => [
        for (final r in _rows(await _api.get('/api/school/classes')))
          ClassRoom.fromJson(r),
      ];

  Future<SchoolTerm> term() async =>
      SchoolTerm.fromJson(_map(await _api.get('/api/school/term')));
}
