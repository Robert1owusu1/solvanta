import 'dart:typed_data';

import '../../core/api/api_client.dart';
import '../../core/models/omr.dart';

/// Server-only access to OMR bubble sheets (EduMetrics parity, Phase 6d).
///
/// Every write passes `offlineQueue: false`. A scan is an image upload, and
/// replaying a queued page later would file a mark nobody is looking at; a
/// reviewed score replaces a pupil's current row, so a replay could overwrite a
/// newer review. The screens ask for a connection instead, exactly as the
/// counter does with money.
///
/// The client sends answers and corrections, never a total: the server grades
/// the reading against the key so the score cannot disagree with the paper.
class OmrRepository {
  OmrRepository({ApiClient? client}) : _api = client ?? ApiClient();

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
        if (e.value.isNotEmpty) '${e.key}=${Uri.encodeQueryComponent(e.value)}',
    ];
    return q.isEmpty ? '' : '?${q.join('&')}';
  }

  // --- Templates ----------------------------------------------------------

  Future<List<OmrTemplate>> templates({String active = ''}) async => [
    for (final r in _rows(
      await _api.get('/api/omr/templates${_query({'active': active})}'),
    ))
      OmrTemplate.fromJson(r),
  ];

  Future<OmrTemplate> saveTemplate({
    String id = '',
    required String name,
    String description = '',
    required OmrGrid grid,
    required OmrIDBox idBox,
  }) async {
    final body = {
      'name': name,
      'description': description,
      'gridConfig': grid.toJson(),
      'idRoiConfig': idBox.toJson(),
    };
    final path = id.isEmpty ? '/api/omr/templates' : '/api/omr/templates/$id';
    final result = await _write(id.isEmpty ? 'POST' : 'PUT', path, body);
    return OmrTemplate.fromJson(_map(result));
  }

  /// Retires a layout without deleting the sheets it already printed.
  Future<void> deactivateTemplate(String id) =>
      _write('DELETE', '/api/omr/templates/$id');

  /// The printable A4 sheet, drawn by the server so the bubbles sit exactly
  /// where the detector samples them.
  Future<Uint8List> sheetBytes(
    String id, {
    String assessmentName = '',
    int indexDigits = 10,
  }) => _api.getBytes(
    '/api/omr/templates/$id/sheet'
    '${_query({'assessmentName': assessmentName, 'indexDigits': '$indexDigits'})}',
  );

  // --- Assessments --------------------------------------------------------

  Future<List<OmrAssessment>> assessments({
    String classId = '',
    String subjectId = '',
    String termId = '',
  }) async => [
    for (final r in _rows(
      await _api.get(
        '/api/omr/assessments${_query({'classId': classId, 'subjectId': subjectId, 'termId': termId})}',
      ),
    ))
      OmrAssessment.fromJson(r),
  ];

  Future<OmrAssessment> saveAssessment({
    String id = '',
    required String name,
    required String subjectId,
    required String classId,
    required int maxScore,
    String assessmentType = 'EXAM',
    String assessmentDate = '',
    String academicYearId = '',
    String academicTermId = '',
  }) async {
    final body = {
      'name': name,
      'subjectId': subjectId,
      'classId': classId,
      'maxScore': maxScore,
      'assessmentType': assessmentType,
      'assessmentDate': assessmentDate,
      'academicYearId': academicYearId,
      'academicTermId': academicTermId,
    };
    final path = id.isEmpty
        ? '/api/omr/assessments'
        : '/api/omr/assessments/$id';
    final result = await _write(id.isEmpty ? 'POST' : 'PUT', path, body);
    return OmrAssessment.fromJson(_map(result));
  }

  Future<void> deleteAssessment(String id) =>
      _write('DELETE', '/api/omr/assessments/$id');

  // --- Answer keys --------------------------------------------------------

  Future<OmrAnswerKey?> answerKey(String assessmentId) async {
    final rows = _rows(
      await _api.get(
        '/api/omr/answer-keys${_query({'omrAssessmentId': assessmentId})}',
      ),
    );
    for (final row in rows) {
      if (row['omrAssessmentId'] == assessmentId) {
        return OmrAnswerKey.fromJson(row);
      }
    }
    return rows.isEmpty ? null : OmrAnswerKey.fromJson(rows.first);
  }

  Future<OmrAnswerKey> saveAnswerKey({
    String id = '',
    required String assessmentId,
    required String templateId,
    required Map<String, String> answers,
  }) async {
    final body = {
      'omrAssessmentId': assessmentId,
      'templateId': templateId,
      'answers': answers,
    };
    final path = id.isEmpty
        ? '/api/omr/answer-keys'
        : '/api/omr/answer-keys/$id';
    final result = await _write(id.isEmpty ? 'POST' : 'PUT', path, body);
    return OmrAnswerKey.fromJson(_map(result));
  }

  Future<void> deleteAnswerKey(String id) =>
      _write('DELETE', '/api/omr/answer-keys/$id');

  // --- Roster & marks -----------------------------------------------------

  Future<List<OmrRosterRow>> roster(String assessmentId) async => [
    for (final r in _rows(
      await _api.get('/api/omr/assessments/$assessmentId/roster'),
    ))
      OmrRosterRow.fromJson(r),
  ];

  /// A mark entered from the roster, with no sheet involved. It is recorded as
  /// `manual`, so a mark always says how it was produced.
  Future<void> saveScore(String assessmentId, String studentId, int score) =>
      _write('POST', '/api/omr/assessments/$assessmentId/scores', {
        'studentId': studentId,
        'score': score,
      });

  /// Saves a whole roster's manual marks. The server validates the batch
  /// before writing any of it, so a half-saved class is impossible.
  Future<int> saveScoresBulk(
    String assessmentId,
    Map<String, int> scores,
  ) async {
    final result = await _write(
      'POST',
      '/api/omr/assessments/$assessmentId/scores/bulk',
      {
        'scores': [
          for (final e in scores.entries)
            {'studentId': e.key, 'score': e.value},
        ],
      },
    );
    return (_map(result)['saved'] ?? 0) as int;
  }

  Future<OmrAnalytics> analytics(String assessmentId) async =>
      OmrAnalytics.fromJson(
        _map(await _api.get('/api/omr/assessments/$assessmentId/analytics')),
      );

  // --- Jobs (scans) -------------------------------------------------------

  Future<List<OmrJob>> jobs({
    String assessmentId = '',
    String status = '',
    int page = 1,
    int limit = 50,
  }) async {
    final result = _map(
      await _api.get(
        '/api/omr/jobs'
        '${_query({'omrAssessmentId': assessmentId, 'status': status, 'page': '$page', 'limit': '$limit'})}',
      ),
    );
    return [
      for (final r in (result['data'] as List? ?? const []))
        OmrJob.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  /// Uploads one photographed or scanned page and returns the reading. The
  /// page is sent as bytes; the API does not fetch remote URLs.
  Future<OmrJob> scan({
    required String assessmentId,
    required String imageBase64,
    String answerKeyId = '',
    String studentId = '',
  }) async {
    final result = await _write('POST', '/api/omr/jobs', {
      'omrAssessmentId': assessmentId,
      'answerKeyId': answerKeyId,
      'imageBase64': imageBase64,
      'studentId': studentId,
    });
    return OmrJob.fromJson(_map(result));
  }

  /// Retries a failed page with a fresh upload. The old reading is discarded:
  /// a reviewer's corrections could not apply to bubbles nobody saw.
  Future<OmrJob> retry(String jobId, String imageBase64) async {
    final result = await _write('POST', '/api/omr/jobs/$jobId/retry', {
      'imageBase64': imageBase64,
    });
    return OmrJob.fromJson(_map(result));
  }

  /// One scanned sheet: the reading, the corrections and the derived grade.
  Future<OmrJob> result(String jobId) async {
    final result = _map(await _api.get('/api/omr/results/$jobId'));
    return OmrJob.fromJson(
      (result['job'] as Map?)?.cast<String, dynamic>() ?? result,
    );
  }

  /// Lays a person's corrections over the reading and regrades. Returns the
  /// job, whether a mark was recorded and how many rows still need a decision.
  Future<OmrReviewResult> review(
    String jobId, {
    String studentId = '',
    String studentIndex = '',
    Map<String, String> corrections = const {},
  }) async {
    final result = await _write('POST', '/api/omr/results/$jobId/review', {
      if (studentId.isNotEmpty) 'studentId': studentId,
      if (studentIndex.isNotEmpty) 'studentIndex': studentIndex,
      'corrections': corrections,
    });
    final map = _map(result);
    return OmrReviewResult(
      job: OmrJob.fromJson((map['job'] as Map).cast<String, dynamic>()),
      scored: (map['scored'] ?? false) as bool,
      score: (map['score'] ?? 0) as int,
      unresolved: (map['unresolved'] ?? 0) as int,
    );
  }
}

/// The outcome of a review: the regraded job, whether a mark was written, and
/// the questions still waiting for a person.
class OmrReviewResult {
  const OmrReviewResult({
    required this.job,
    required this.scored,
    required this.score,
    required this.unresolved,
  });

  final OmrJob job;
  final bool scored;
  final int score;
  final int unresolved;
}
