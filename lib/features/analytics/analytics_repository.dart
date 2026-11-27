import 'dart:typed_data';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/grading.dart';
import '../../core/models/school_term.dart';
import '../../core/models/student.dart';
import 'analytics_models.dart';

/// Server-only access to the Phase 4 analytics endpoints.
///
/// Like the records repository, writes pass `offlineQueue: false`: a scoring
/// profile is shared school configuration and a guardian notification is an
/// outward-facing release. Both fail loudly rather than queueing offline.
class AnalyticsRepository {
  AnalyticsRepository({ApiClient? client}) : _api = client ?? ApiClient();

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

  // --- Shared roster reads ---

  Future<List<Student>> students() async => [
    for (final r in _rows(await _api.get('/api/students'))) Student.fromJson(r),
  ];

  Future<List<ClassRoom>> classes() async => [
    for (final r in _rows(await _api.get('/api/school/classes')))
      ClassRoom.fromJson(r),
  ];

  Future<SchoolTerm> term() async =>
      SchoolTerm.fromJson(_map(await _api.get('/api/school/term')));

  /// The current term first, then the terms the school has finished. Used by
  /// the class-analysis term picker; the server resolves the term by name and
  /// year so an old report and a live mark never mix.
  Future<List<SchoolTerm>> terms() async {
    final current = await term();
    final raw = await _api.get('/api/school/terms');
    final finished = <SchoolTerm>[];
    for (final r in _rows(raw)) {
      finished.add(FinishedTerm.fromJson(r).term);
    }
    final out = <SchoolTerm>[current];
    for (final t in finished) {
      if (!out.any((x) => x.name == t.name && x.year == t.year)) {
        out.add(t);
      }
    }
    return out;
  }

  Future<List<Map<String, dynamic>>> assessments() async =>
      _rows(await _api.get('/api/assessments'));

  /// The classes a teacher is explicitly allocated to (the class-teacher
  /// assignment plus subject allocations). The server enforces the same set.
  Future<List<Map<String, dynamic>>> staffAssignments({
    String userId = '',
  }) async => _rows(
    await _api.get('/api/staff/assignments${_query({'userId': userId})}'),
  );

  // --- Scoring profiles ---

  Future<List<ScoringProfile>> profiles() async => [
    for (final r in _rows(await _api.get('/api/scoring-profiles')))
      ScoringProfile.fromJson(r),
  ];

  Future<ScoringProfile> saveProfile(ScoringProfile profile) async =>
      ScoringProfile.fromJson(
        _map(
          await _write(
            profile.id.isEmpty ? 'POST' : 'PUT',
            profile.id.isEmpty
                ? '/api/scoring-profiles'
                : '/api/scoring-profiles/${profile.id}',
            {
              'name': profile.name,
              'description': profile.description,
              'classNames': profile.classNames,
              'components': [for (final c in profile.components) c.toJson()],
              'active': profile.active,
            },
          ),
        ),
      );

  Future<void> deleteProfile(String id) =>
      _write('DELETE', '/api/scoring-profiles/$id');

  Future<ScoringProfile> updateWeights(
    String id,
    List<ScoringComponent> components,
  ) async => ScoringProfile.fromJson(
    _map(
      await _write('PUT', '/api/scoring-profiles/$id/weights', {
        'components': [for (final c in components) c.toJson()],
      }),
    ),
  );

  Future<ScoringResult> compute({
    required String profileId,
    required String studentId,
    String term = '',
    String year = '',
  }) async => ScoringResult.fromJson(
    _map(
      await _write('POST', '/api/scoring-profiles/compute', {
        'profileId': profileId,
        'studentId': studentId,
        if (term.isNotEmpty) 'term': term,
        if (year.isNotEmpty) 'year': year,
      }),
    ),
  );

  Future<List<Map<String, dynamic>>> departmentLinks() async =>
      _rows(await _api.get('/api/scoring-profiles/department-links'));

  Future<void> saveDepartmentLink({
    required String profileId,
    required String departmentId,
  }) => _write('POST', '/api/scoring-profiles/department-links', {
    'profileId': profileId,
    'departmentId': departmentId,
  });

  Future<void> deleteDepartmentLink(String id) =>
      _write('DELETE', '/api/scoring-profiles/department-links/$id');

  // --- Class analysis suite ---

  Future<ClassAnalysisOverview> classOverview({
    String classId = '',
    String term = '',
    String year = '',
  }) async => ClassAnalysisOverview.fromJson(
    _map(
      await _api.get(
        '/api/class-analysis/overview${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    ),
  );

  Future<SubjectPerformanceReport> subjectPerformance({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/subjects${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return SubjectPerformanceReport(
      subjects: [
        for (final r in (body['subjects'] as List? ?? const []))
          SubjectPerformance.fromJson((r as Map).cast<String, dynamic>()),
      ],
      thresholds: body['thresholds'] is Map
          ? PerformanceThresholds.fromJson(
              (body['thresholds'] as Map).cast<String, dynamic>(),
            )
          : const PerformanceThresholds(),
    );
  }

  Future<AssessmentTypeReport> assessmentTypes({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/assessment-types${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return AssessmentTypeReport(
      types: [
        for (final r in (body['types'] as List? ?? const []))
          AssessmentTypePerformance.fromJson(
            (r as Map).cast<String, dynamic>(),
          ),
      ],
      homework: body['homework'] is Map
          ? HomeworkSummary.fromJson(
              (body['homework'] as Map).cast<String, dynamic>(),
            )
          : null,
      thresholds: body['thresholds'] is Map
          ? PerformanceThresholds.fromJson(
              (body['thresholds'] as Map).cast<String, dynamic>(),
            )
          : const PerformanceThresholds(),
    );
  }

  Future<List<AssessmentStat>> assessmentStatistics({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/assessment-statistics${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return [
      for (final r in (body['items'] as List? ?? const []))
        AssessmentStat.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<List<RankingRow>> rankings({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/student-rankings${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return [
      for (final r in (body['rows'] as List? ?? const []))
        RankingRow.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<List<Map<String, dynamic>>> attendanceBreakdown({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/attendance-breakdown${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return [
      for (final r in (body['students'] as List? ?? const []))
        (r as Map).cast<String, dynamic>(),
    ];
  }

  Future<List<Map<String, dynamic>>> attendanceTrends({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/attendance-trends${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return [
      for (final r in (body['points'] as List? ?? const []))
        (r as Map).cast<String, dynamic>(),
    ];
  }

  Future<(List<Map<String, dynamic>>, List<Map<String, dynamic>>)>
  performanceTrends({
    String classId = '',
    String term = '',
    String year = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/class-analysis/performance-trends${_query({'classId': classId, 'term': term, 'year': year})}',
      ),
    );
    return (
      [
        for (final r in (body['assessments'] as List? ?? const []))
          (r as Map).cast<String, dynamic>(),
      ],
      [
        for (final r in (body['terms'] as List? ?? const []))
          (r as Map).cast<String, dynamic>(),
      ],
    );
  }

  // --- Mock analysis ---

  Future<List<AssessmentStat>> mockSchool() async {
    final body = _map(await _api.get('/api/mock-analysis/school'));
    return [
      for (final r in (body['mocks'] as List? ?? const []))
        AssessmentStat.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<List<AssessmentStat>> mockClass(String classId) async {
    final body = _map(await _api.get('/api/mock-analysis/classes/$classId'));
    return [
      for (final r in (body['mocks'] as List? ?? const []))
        AssessmentStat.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  // --- Student analysis ---

  Future<StudentAnalysisPage> studentAnalysis(String studentId) async =>
      StudentAnalysisPage.fromJson(
        _map(
          await _api.get(
            '/api/student-analysis${_query({'studentId': studentId})}',
          ),
        ),
      );

  // --- Teacher reports ---

  Future<Map<String, dynamic>> teacherOverview({String term = ''}) async =>
      _map(
        await _api.get('/api/teacher-report/overview${_query({'term': term})}'),
      );

  Future<List<TeacherReportRow>> teachers({String term = ''}) async {
    final body = _map(
      await _api.get('/api/teacher-report/teachers${_query({'term': term})}'),
    );
    return [
      for (final r in (body['teachers'] as List? ?? const []))
        TeacherReportRow.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<Map<String, dynamic>> teacherDetail({
    required String teacherId,
    String term = '',
  }) async => _map(
    await _api.get(
      '/api/teacher-report/by-teacher${_query({'teacherId': teacherId, 'term': term})}',
    ),
  );

  Future<Uint8List> teacherExport(String teacherId) => _api.getBytes(
    '/api/teacher-report/by-teacher/export${_query({'teacherId': teacherId})}',
  );

  // --- Activity ---

  Future<List<ActivityEntry>> activity({
    int limit = 100,
    String category = '',
    String actor = '',
    String search = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/activity${_query({'limit': '$limit', 'category': category, 'actor': actor, 'q': search})}',
      ),
    );
    return [
      for (final r in (body['entries'] as List? ?? const []))
        ActivityEntry.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<Map<String, dynamic>> activityAnalytics({String category = ''}) => _api
      .get('/api/activity/analytics${_query({'category': category})}')
      .then(_map);

  // --- Assessment analytics ---

  Future<AssessmentFrequency> frequency({
    String classId = '',
    String term = '',
  }) async => AssessmentFrequency.fromJson(
    _map(
      await _api.get(
        '/api/assessments/analytics/frequency${_query({'classId': classId, 'term': term})}',
      ),
    ),
  );

  Future<List<ProgressSubject>> scoreProgress({
    String classId = '',
    String term = '',
  }) async {
    final body = _map(
      await _api.get(
        '/api/assessments/score-progress/grouped${_query({'classId': classId, 'term': term})}',
      ),
    );
    return [
      for (final r in (body['subjects'] as List? ?? const []))
        ProgressSubject.fromJson((r as Map).cast<String, dynamic>()),
    ];
  }

  Future<(AssessmentStat, List<TermAnalysisRow>)> assessmentTermAnalysis(
    String id,
  ) async {
    final body = _map(await _api.get('/api/assessments/$id/term-analysis'));
    final assessment = (body['assessment'] as Map? ?? const {})
        .cast<String, dynamic>();
    final stats = (body['statistics'] as Map? ?? const {})
        .cast<String, dynamic>();
    return (
      AssessmentStat.fromJson({...assessment, ...stats}),
      [
        for (final r in (body['byTerm'] as List? ?? const []))
          TermAnalysisRow.fromJson((r as Map).cast<String, dynamic>()),
      ],
    );
  }

  Future<Map<String, dynamic>> assessmentStudent(String id, String studentId) =>
      _api.get('/api/assessments/$id/student/$studentId').then(_map);

  Future<Map<String, dynamic>> notifyGuardians({
    required String assessmentId,
    List<String> studentIds = const [],
    String note = '',
  }) => _write('POST', '/api/assessments/notify', {
    'assessmentId': assessmentId,
    'studentIds': studentIds,
    'note': note,
    'confirm': true,
  }).then(_map);
}
