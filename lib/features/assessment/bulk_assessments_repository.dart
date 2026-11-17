import '../../core/api/api_client.dart';
import '../../core/models/bulk_assessment.dart';

/// Server-only access to the Phase 5 assessment helpers: one upload that
/// creates several papers with their marks, and the signed draft-preview link.
///
/// The write never queues offline. A bulk upload is shared school data and the
/// server answers with a per-row report the caller must see; replaying it later
/// would hide which rows were rejected. The preview read is public, so it
/// works signed out and is never queued either.
class BulkAssessmentRepository {
  BulkAssessmentRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  /// Creates every row in [rows], one transaction each. Returns the per-row
  /// report. A 422 still carries a report (every row failed), so it is
  /// re-thrown only when the body is not a report.
  Future<BulkReport> createWithMarks(List<BulkAssessmentRow> rows) async {
    try {
      return BulkReport.fromJson(_map(await _api.request(
        'POST',
        '/api/assessments/bulk-create-with-marks',
        body: {
          'rows': [for (final r in rows) r.toJson()],
        },
        offlineQueue: false,
      )));
    } on ApiException catch (e) {
      final body = e.body;
      if (body != null && body['results'] != null) {
        return BulkReport.fromJson(body);
      }
      rethrow;
    }
  }

  /// Mints a signed preview link for [assessmentId], valid for [hours]
  /// (the server caps it at 7 days and defaults to 72h).
  Future<DraftLink> draftLink(String assessmentId, {int hours = 72}) async =>
      DraftLink.fromJson(_map(await _api.request(
        'POST',
        '/api/assessments/$assessmentId/draft-link',
        body: {'expiresInHours': hours},
        offlineQueue: false,
      )));

  /// Reads a preview with no account: the token in the query is the whole
  /// credential, so this works from a signed-out browser too.
  Future<DraftPreview> preview(String token) async =>
      DraftPreview.fromJson(_map(await _api.request(
        'GET',
        '/api/public/assessments/drafts/preview'
            '?token=${Uri.encodeQueryComponent(token)}',
        offlineQueue: false,
      )));

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  /// The absolute address of a preview link, for copying or sharing. The
  /// server returns a path; the client knows its own base URL.
  String publicUrl(DraftLink link) => '${_api.baseUrl}${link.path}';
}
