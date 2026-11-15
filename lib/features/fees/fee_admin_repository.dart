import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/school_term.dart';
import 'fee_models.dart';

/// Server-only access to the Phase 2 finance endpoints: the fee type
/// catalogue, published fee structures, bulk invoice generation/voiding and
/// the money analytics.
///
/// Every write passes `offlineQueue: false`. A fee structure or a whole class's
/// invoices is shared school configuration; queuing it would let two devices
/// publish competing versions of the same term's bill. Reads and writes fail
/// loudly instead, so the screens can say "connect to the school server".
class FeeAdminRepository {
  FeeAdminRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  List<Map<String, dynamic>> _rows(Object? value) => [
        for (final r in (value as List? ?? const []))
          (r as Map).cast<String, dynamic>(),
      ];

  // --- Fee type catalogue ---

  Future<List<FeeType>> feeTypes() async => [
        for (final r in _rows(await _api.get('/api/fees/types')))
          FeeType.fromJson(r),
      ];

  Future<FeeType> saveFeeType(FeeType type, {String id = ''}) async =>
      FeeType.fromJson(_map(id.isEmpty
          ? await _write('POST', '/api/fees/types', type.toJson())
          : await _write('PUT', '/api/fees/types/$id', type.toJson())));

  Future<void> deleteFeeType(String id) =>
      _write('DELETE', '/api/fees/types/$id');

  // --- Published fee structures ---

  Future<List<FeeStructure>> structures({String term = '', String classId = ''}) async {
    final query = <String>[
      if (term.isNotEmpty) 'term=${Uri.encodeQueryComponent(term)}',
      if (classId.isNotEmpty) 'classId=${Uri.encodeQueryComponent(classId)}',
    ].join('&');
    final rows = _rows(await _api.get(
        '/api/fees/structures${query.isEmpty ? '' : '?$query'}'));
    return [for (final r in rows) FeeStructure.fromJson(r)];
  }

  Future<FeeStructure> saveStructure(FeeStructure s) async {
    final body = s.toJson()
      ..remove('id');
    return FeeStructure.fromJson(_map(s.id.isEmpty
        ? await _write('POST', '/api/fees/structures', body)
        : await _write('PUT', '/api/fees/structures/${s.id}', body)));
  }

  Future<BulkReport> bulkStructures(List<FeeStructure> rows) async {
    final body = {
      'structures': [
        for (final s in rows) s.toJson()..remove('id'),
      ],
    };
    return BulkReport.fromJson(
        _map(await _write('POST', '/api/fees/structures/bulk', body)));
  }

  Future<void> deleteStructure(String id) =>
      _write('DELETE', '/api/fees/structures/$id');

  // --- Bulk invoices ---

  /// Generates one invoice per pupil in [classId] for the chosen charges.
  ///
  /// [dryRun] returns the same shape without writing, which is what the
  /// preview step shows. The server is idempotent per pupil + term + fee type,
  /// so pressing the button twice bills nobody twice.
  Future<BulkReport> generateInvoices({
    required String classId,
    required String term,
    required String issueDate,
    required String dueDate,
    List<String> feeTypeIds = const [],
    List<String> structureIds = const [],
    List<Map<String, dynamic>> items = const [],
    List<String> studentIds = const [],
    bool dryRun = false,
  }) async =>
      BulkReport.fromJson(_map(await _write(
        'POST',
        '/api/fees/invoices/bulk-generate',
        {
          'classId': classId,
          'term': term,
          'issueDate': issueDate,
          'dueDate': dueDate,
          if (feeTypeIds.isNotEmpty) 'feeTypeIds': feeTypeIds,
          if (structureIds.isNotEmpty) 'structureIds': structureIds,
          if (items.isNotEmpty) 'items': items,
          if (studentIds.isNotEmpty) 'studentIds': studentIds,
          'dryRun': dryRun,
        },
      )));

  // --- Invoices (server ledger, for voiding) ---

  /// Every invoice the server holds for this school, voided ones included —
  /// a bursar needs to see the history they cancelled.
  Future<List<Invoice>> invoices() async => [
        for (final r in _rows(await _api.get('/api/invoices')))
          Invoice.fromJson(r),
      ];

  /// Voids the chosen invoices. A void is refused when money has been
  /// recorded, and a reason is mandatory.
  Future<BulkReport> voidInvoices(List<String> invoiceIds,
          {required String reason}) async =>
      BulkReport.fromJson(_map(await _write(
        'POST',
        '/api/fees/invoices/bulk-void',
        {'invoiceIds': invoiceIds, 'reason': reason},
      )));

  // --- Analytics ---

  String _termQuery(String term, String classId) {
    final parts = <String>[
      if (term.isNotEmpty) 'term=${Uri.encodeQueryComponent(term)}',
      if (classId.isNotEmpty) 'classId=${Uri.encodeQueryComponent(classId)}',
    ];
    return parts.isEmpty ? '' : '?${parts.join('&')}';
  }

  Future<FeesOverview> overview({String term = '', String classId = ''}) async =>
      FeesOverview.fromJson(_map(await _api.get(
          '/api/fees-analytics/overview${_termQuery(term, classId)}')));

  Future<List<FeeClassRow>> byClass({String term = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/fees-analytics/by-class${_termQuery(term, '')}')))
          FeeClassRow.fromJson(r),
      ];

  Future<List<FeeTypeRow>> byFeeType({String term = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/fees-analytics/by-fee-type${_termQuery(term, '')}')))
          FeeTypeRow.fromJson(r),
      ];

  Future<List<OutstandingBalance>> outstandingBalances({String term = ''}) async => [
        for (final r in _rows(await _api.get(
            '/api/fees-analytics/outstanding-balances${_termQuery(term, '')}')))
          OutstandingBalance.fromJson(r),
      ];

  Future<FeePaymentTrends> paymentTrends({String term = ''}) async =>
      FeePaymentTrends.fromJson(_map(await _api.get(
          '/api/fees-analytics/payment-trends${_termQuery(term, '')}')));

  // --- Read-only support data ---

  /// Classes the bursar may bill. `/api/school/classes` is open to every
  /// signed-in user; the accountant scope explicitly permits `/api/school`.
  Future<List<ClassRoom>> classes() async => [
        for (final r in _rows(await _api.get('/api/school/classes')))
          ClassRoom.fromJson(r),
      ];

  Future<SchoolTerm> term() async =>
      SchoolTerm.fromJson(_map(await _api.get('/api/school/term')));
}
