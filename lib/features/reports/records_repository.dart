import 'dart:typed_data';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/school_term.dart';
import '../../core/models/student.dart';
import 'records_models.dart';

/// Server-only access to the Phase 3 records endpoints: transcripts, published
/// report cards, server-managed templates, the remarks bank and the independent
/// CSV generator.
///
/// Every write passes `offlineQueue: false`. A transcript number is an official
/// document, publishing a card is a release decision, and a template is shared
/// school configuration — queueing any of them offline would let two devices
/// issue conflicting documents for the same pupil. Reads and writes fail loudly
/// instead, so the screens can say "connect to the school server".
class RecordsRepository {
  RecordsRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  List<Map<String, dynamic>> _rows(Object? value) => [
    for (final r in (value as List? ?? const []))
      (r as Map).cast<String, dynamic>(),
  ];

  String _query(Map<String, String> params) {
    final parts = <String>[
      for (final e in params.entries)
        if (e.value.isNotEmpty) '${e.key}=${Uri.encodeQueryComponent(e.value)}',
    ];
    return parts.isEmpty ? '' : '?${parts.join('&')}';
  }

  // --- Shared school/roster reads ---

  Future<List<Student>> students() async => [
    for (final r in _rows(await _api.get('/api/students'))) Student.fromJson(r),
  ];

  Future<List<ClassRoom>> classes() async => [
    for (final r in _rows(await _api.get('/api/school/classes')))
      ClassRoom.fromJson(r),
  ];

  Future<SchoolTerm> term() async =>
      SchoolTerm.fromJson(_map(await _api.get('/api/school/term')));

  // --- Transcripts ---

  Future<List<Transcript>> transcripts({
    String studentId = '',
    String status = '',
  }) async => [
    for (final r in _rows(
      await _api.get(
        '/api/transcripts${_query({'studentId': studentId, 'status': status})}',
      ),
    ))
      Transcript.fromJson(r),
  ];

  /// What a transcript would contain, without issuing one.
  Future<TranscriptSnapshot> previewTranscript(String studentId) async =>
      TranscriptSnapshot.fromJson(
        _map(
          await _api.get(
            '/api/transcripts/preview${_query({'studentId': studentId})}',
          ),
        ),
      );

  Future<Transcript> generateTranscript(String studentId) async =>
      Transcript.fromJson(
        _map(
          await _write('POST', '/api/transcripts', {'studentId': studentId}),
        ),
      );

  Future<Transcript> revokeTranscript(
    String id, {
    required String reason,
  }) async => Transcript.fromJson(
    _map(
      await _write('POST', '/api/transcripts/$id/revoke', {'reason': reason}),
    ),
  );

  Future<Uint8List> transcriptPdf(String id) =>
      _api.getBytes('/api/transcripts/$id/pdf');

  Future<List<TranscriptBatch>> batches() async => [
    for (final r in _rows(await _api.get('/api/transcripts/batches')))
      TranscriptBatch.fromJson(r),
  ];

  Future<TranscriptBatchResult> generateBatch({
    required String classId,
    String term = '',
  }) async {
    final body = _map(
      await _write('POST', '/api/transcripts/batches', {
        'classId': classId,
        if (term.isNotEmpty) 'term': term,
      }),
    );
    return TranscriptBatchResult(
      batch: TranscriptBatch.fromJson(_map(body['batch'])),
      skipped: [
        for (final name in (body['skipped'] as List? ?? const []))
          name as String,
      ],
    );
  }

  Future<Uint8List> batchZip(String id) =>
      _api.getBytes('/api/transcripts/batches/$id/zip');

  /// Public verification: no account needed, and only the school/pupil/year
  /// and validity are returned — never marks.
  Future<VerifiedTranscript> verifyTranscript(String id) async =>
      VerifiedTranscript.fromJson(
        _map(await _api.get('/api/public/transcripts/verify/$id')),
      );

  // --- Published report cards ---

  Future<List<PublishedReportCard>> publishedCards({
    String studentId = '',
    String classId = '',
    String term = '',
  }) async => [
    for (final r in _rows(
      await _api.get(
        '/api/report-cards${_query({'studentId': studentId, 'classId': classId, 'term': term})}',
      ),
    ))
      PublishedReportCard.fromJson(r),
  ];

  Future<List<StaleReportCard>> staleCards() async {
    try {
      return [
        for (final r in _rows(await _api.get('/api/report-cards/stale')))
          StaleReportCard.fromJson(r),
      ];
    } catch (_) {
      // The stale list is a leadership convenience. A role without access (or
      // a connection hiccup) must not stop the publish screen from loading.
      return const [];
    }
  }

  Future<PublishedReportCard> publishCard({
    required String studentId,
    String term = '',
    String year = '',
    String templateId = '',
  }) async => PublishedReportCard.fromJson(
    _map(
      await _write('POST', '/api/report-cards/publish', {
        'studentId': studentId,
        if (term.isNotEmpty) 'term': term,
        if (year.isNotEmpty) 'year': year,
        if (templateId.isNotEmpty) 'templateId': templateId,
      }),
    ),
  );

  Future<Uint8List> cardPdf(String id) =>
      _api.getBytes('/api/report-cards/$id/pdf');

  Future<Uint8List> previewCardPdf({
    required String studentId,
    String term = '',
    String year = '',
    String templateId = '',
  }) => _api.getBytes(
    '/api/report-cards/preview/pdf${_query({'studentId': studentId, 'term': term, 'year': year, 'templateId': templateId})}',
  );

  /// A ZIP of the latest published card per pupil in [classId].
  Future<Uint8List> batchCardZip({
    required String classId,
    String term = '',
    String year = '',
    String templateId = '',
  }) => _api.postBytes('/api/report-cards/batch-pdf', {
    'classId': classId,
    if (term.isNotEmpty) 'term': term,
    if (year.isNotEmpty) 'year': year,
    if (templateId.isNotEmpty) 'templateId': templateId,
  });

  // --- Templates ---

  Future<List<ReportCardTemplate>> templates() async => [
    for (final r in _rows(await _api.get('/api/report-card-templates')))
      ReportCardTemplate.fromJson(r),
  ];

  Future<ReportCardTemplate> saveTemplate(
    ReportCardTemplate template, {
    String id = '',
  }) async => ReportCardTemplate.fromJson(
    _map(
      id.isEmpty
          ? await _write(
              'POST',
              '/api/report-card-templates',
              template.toJson(),
            )
          : await _write(
              'PUT',
              '/api/report-card-templates/$id',
              template.toJson(),
            ),
    ),
  );

  Future<void> deleteTemplate(String id) =>
      _write('DELETE', '/api/report-card-templates/$id');

  // --- Remarks bank ---

  Future<List<ReportCardRemark>> remarks({
    String subjectId = '',
    String term = '',
    String level = '',
    String q = '',
  }) async => [
    for (final r in _rows(
      await _api.get(
        '/api/report-card-remarks${_query({'subjectId': subjectId, 'term': term, 'level': level, 'q': q})}',
      ),
    ))
      ReportCardRemark.fromJson(r),
  ];

  Future<ReportCardRemark> saveRemark(
    Map<String, dynamic> body, {
    String id = '',
  }) async => ReportCardRemark.fromJson(
    _map(
      id.isEmpty
          ? await _write('POST', '/api/report-card-remarks', body)
          : await _write('PUT', '/api/report-card-remarks/$id', body),
    ),
  );

  Future<void> deleteRemark(String id) =>
      _write('DELETE', '/api/report-card-remarks/$id');

  // --- Independent CSV report cards ---

  Future<IndependentReportPreview> independentPreview(
    String csv, {
    String templateId = '',
  }) async => IndependentReportPreview.fromJson(
    _map(
      await _write('POST', '/api/report-cards/independent/preview', {
        'csv': csv,
        if (templateId.isNotEmpty) 'templateId': templateId,
      }),
    ),
  );

  Future<Uint8List> independentPdf(String csv, {String templateId = ''}) =>
      _api.postBytes('/api/report-cards/independent/pdf', {
        'csv': csv,
        if (templateId.isNotEmpty) 'templateId': templateId,
      });
}
