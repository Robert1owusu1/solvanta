import 'dart:typed_data';

import '../../core/api/api_client.dart';
import '../../core/models/compliance.dart';

/// Server-only access to compliance reports (EduMetrics parity, Phase 6e).
///
/// Generating a report is a filing on the school's behalf, so every write goes
/// straight to the server (`offlineQueue: false`) — a queued return replayed
/// later would file a snapshot nobody is looking at. Downloads fetch the stored
/// snapshot's CSV from the same endpoint; there is no second export path.
class ComplianceRepository {
  ComplianceRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  /// The filings, newest first. Pages of 100 are plenty for a school's history
  /// in this module; the list endpoint is paginated on the server.
  Future<List<ComplianceReport>> reports({String type = ''}) async {
    final query = type.isEmpty
        ? ''
        : '?type=${Uri.encodeQueryComponent(type)}&limit=100';
    final result = _map(await _api.get('/api/compliance/reports$query'));
    return [
      for (final r in (result['data'] as List? ?? const []))
        ComplianceReport.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<ComplianceReport> report(String id) async => ComplianceReport.fromJson(
    _map(await _api.get('/api/compliance/reports/$id')),
  );

  /// Builds and stores a snapshot. The server refuses a report with nothing to
  /// report, so a 400 here is the honest answer, not a client bug.
  Future<ComplianceReport> generate({
    required String reportType,
    ComplianceParameters parameters = const ComplianceParameters(),
  }) async {
    final result = await _write('POST', '/api/compliance/reports', {
      'reportType': reportType,
      'parameters': parameters.toJson(),
    });
    return ComplianceReport.fromJson(_map(result));
  }

  /// The CSV for a stored report, formatted by the server from the snapshot
  /// itself. Same path for every report type, including the EMIS return.
  Future<Uint8List> download(String id) =>
      _api.getBytes('/api/compliance/reports/$id/download');
}
