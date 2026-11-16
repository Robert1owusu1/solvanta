import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/analytics/activity_feed_screen.dart';
import 'package:solvanta/features/analytics/analytics_models.dart';
import 'package:solvanta/features/analytics/analytics_repository.dart';
import 'package:solvanta/features/analytics/assessment_reports_screen.dart';
import 'package:solvanta/features/analytics/class_analysis_screen.dart';
import 'package:solvanta/features/analytics/scoring_profiles_screen.dart';
import 'package:solvanta/features/analytics/student_analysis_screen.dart';
import 'package:solvanta/features/analytics/teacher_reports_screen.dart';

/// Phase 4 client parity: every analytics screen must render its dense content
/// at a phone width (390 px), not just its offline note. A fake repository
/// keeps the test local — no live server is involved.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  late _FakeAnalyticsRepository fake;
  setUp(() => fake = _FakeAnalyticsRepository());

  Future<void> show(WidgetTester tester, Widget screen) async {
    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: AppTheme.light(), home: screen));
    // Resolve each future, then let the body lay out.
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(tester.takeException(), isNull);
  }

  testWidgets('scoring profiles render weights at 390 px', (tester) async {
    await show(
      tester,
      ScoringProfilesScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('GES 30/70'), findsOneWidget);
    expect(find.text('Mock weighted'), findsOneWidget);
    expect(find.textContaining('Weights total 100%'), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('class analysis renders each tab at 390 px', (tester) async {
    await show(
      tester,
      ClassAnalysisScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('Class average'), findsOneWidget);
    expect(find.text('Papers this term'), findsOneWidget);

    for (final tab in ['Papers', 'Attendance', 'Trends', 'Rankings', 'Mocks']) {
      await tester.tap(find.text(tab));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull, reason: tab);
    }
    expect(find.text('BECE Mathematics Mock'), findsOneWidget);
  });

  testWidgets('student analysis renders terms at 390 px', (tester) async {
    await show(
      tester,
      StudentAnalysisScreen(repository: fake, initialStudentId: 'STU-001'),
    );
    expect(find.text('Kojo Owusu · JHS2A'), findsOneWidget);
    expect(find.text('Overall average'), findsOneWidget);
    expect(find.text('Term 1 · 2026/2027'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('teacher reports render the workload table at 390 px', (
    tester,
  ) async {
    await show(
      tester,
      TeacherReportsScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('Ms. Efua Mensah'), findsOneWidget);
    expect(find.text('Teachers'), findsWidgets);
    expect(
      find.textContaining('Attribution is by the account'),
      findsOneWidget,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('activity feed renders the audit projection at 390 px', (
    tester,
  ) async {
    await show(tester, ActivityFeedScreen(repository: fake));
    expect(find.text('Saved attendance for JHS2A'), findsOneWidget);
    expect(find.textContaining('1 event in this filter'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('assessment reports render frequency and progress at 390 px', (
    tester,
  ) async {
    await show(
      tester,
      AssessmentReportsScreen(
        repository: fake,
        role: AppRole.schoolAdmin,
        initialClassId: 'JHS2A',
      ),
    );
    expect(find.text('How often'), findsOneWidget);
    expect(find.text('Score progress'), findsOneWidget);
    expect(find.text('One paper in depth'), findsOneWidget);
    expect(find.text('Mathematics'), findsWidgets);
    expect(tester.takeException(), isNull);
  });
}

class _FakeAnalyticsRepository extends AnalyticsRepository {
  _FakeAnalyticsRepository()
    : super(client: ApiClient(baseUrl: 'http://127.0.0.1:1'));

  static const _class = ClassRoom(id: 'JHS2A', name: 'JHS 2', stream: 'A');

  static const _student = Student(
    id: 'STU-001',
    firstName: 'Kojo',
    lastName: 'Owusu',
    gender: 'M',
    dateOfBirth: '2010-04-12',
    admissionDate: '2023-09-04',
    admissionNo: 'S-2023-001',
    classId: 'JHS2A',
    schoolId: 'SCH-001',
  );

  static const _profile = ScoringProfile(
    id: 'SP-GES-3070',
    name: 'GES 30/70',
    description: 'Continuous assessment and examinations.',
    classNames: ['JHS2'],
    components: [
      ScoringComponent(
        key: 'classScore',
        label: 'Continuous assessment',
        source: 'classScore',
        weight: 30,
      ),
      ScoringComponent(
        key: 'exam',
        label: 'Examinations',
        source: 'exam',
        weight: 70,
      ),
    ],
    lastEditedBy: 'Admin',
  );

  static const _mockProfile = ScoringProfile(
    id: 'SP-MOCK-206020',
    name: 'Mock weighted',
    classNames: ['JHS3'],
    components: [
      ScoringComponent(
        key: 'mock',
        label: 'Mock examinations',
        source: 'mock',
        weight: 60,
      ),
      ScoringComponent(
        key: 'exam',
        label: 'Examinations',
        source: 'exam',
        weight: 40,
      ),
    ],
  );

  static const _paper = AssessmentStat(
    id: 'ASSMT-MOCK-BECE-MATH',
    title: 'BECE Mathematics Mock',
    type: 'mock',
    subjectName: 'Mathematics',
    date: '2026-09-14',
    entries: 1,
    average: 60,
    highest: 60,
    lowest: 60,
    passRate: 100,
  );

  @override
  Future<List<Student>> students() async => const [_student];

  @override
  Future<List<ClassRoom>> classes() async => const [_class];

  @override
  Future<List<ScoringProfile>> profiles() async => const [
    _profile,
    _mockProfile,
  ];

  @override
  Future<ClassAnalysisOverview> classOverview({
    String classId = '',
    String term = '',
    String year = '',
  }) async => const ClassAnalysisOverview(
    className: 'JHS 2 A',
    term: 'Term 1',
    students: 6,
    scoredStudents: 2,
    assessments: 4,
    average: 71.4,
    grade: 'B',
    attendancePercentage: 92,
    atRisk: 1,
    topSubject: 'English Language',
    weakestSubject: 'Mathematics',
  );

  @override
  Future<List<AssessmentStat>> assessmentStatistics({
    String classId = '',
    String term = '',
    String year = '',
  }) async => const [_paper];

  @override
  Future<List<RankingRow>> rankings({
    String classId = '',
    String term = '',
    String year = '',
  }) async => const [
    RankingRow(
      studentId: 'STU-001',
      studentName: 'Kojo Owusu',
      average: 71.4,
      grade: 'B',
      assessments: 2,
      attendance: 92,
      rank: 1,
    ),
    RankingRow(
      studentId: 'STU-002',
      studentName: 'Akosua Boaduwaa',
      average: 0,
      assessments: 0,
    ),
  ];

  @override
  Future<List<Map<String, dynamic>>> attendanceBreakdown({
    String classId = '',
  }) async => [
    {
      'studentId': 'STU-001',
      'studentName': 'Kojo Owusu',
      'present': 9,
      'late': 1,
      'absent': 0,
      'excused': 0,
      'percentage': 90,
    },
  ];

  @override
  Future<List<Map<String, dynamic>>> attendanceTrends({
    String classId = '',
  }) async => [
    {
      'date': '2026-09-10',
      'present': 6,
      'late': 0,
      'absent': 0,
      'percentage': 100,
    },
  ];

  @override
  Future<(List<Map<String, dynamic>>, List<Map<String, dynamic>>)>
  performanceTrends({String classId = ''}) async => (
    [
      {
        'title': 'BECE Mathematics Mock',
        'date': '2026-09-14',
        'average': 60,
        'entries': 1,
      },
    ],
    [
      {
        'term': 'Term 1',
        'year': '2026/2027',
        'average': 71.4,
        'scoredStudents': 2,
        'assessments': 4,
      },
    ],
  );

  @override
  Future<List<AssessmentStat>> mockClass(String classId) async => const [
    _paper,
  ];

  @override
  Future<StudentAnalysisPage> studentAnalysis(String studentId) async =>
      const StudentAnalysisPage(
        studentName: 'Kojo Owusu',
        overallAverage: 71.4,
        overallGrade: 'B',
        terms: [
          StudentAnalysisTerm(
            label: 'Term 1 · 2026/2027',
            average: 71.4,
            grade: 'B',
            position: 1,
            classSize: 6,
            assessments: 2,
            attendance: 92,
            subjects: ['Mathematics 60', 'English Language 82'],
          ),
        ],
      );

  @override
  Future<Map<String, dynamic>> teacherOverview({String term = ''}) async => {
    'teachers': 1,
    'teachersWithAssessments': 1,
    'assessments': 4,
    'marked': 3,
    'average': 71.4,
    'passRate': 66.7,
    'unattributed': 0,
  };

  @override
  Future<List<TeacherReportRow>> teachers({String term = ''}) async => const [
    TeacherReportRow(
      name: 'Ms. Efua Mensah',
      userId: 'USR-TCH-001',
      email: 'efua.mensah@school.gh',
      classNames: ['JHS 2 A'],
      subjectNames: ['Mathematics'],
      assessments: 4,
      marked: 3,
      average: 71.4,
      passRate: 66.7,
      lastPaper: '2026-09-16',
    ),
  ];

  @override
  Future<List<ActivityEntry>> activity({
    int limit = 100,
    String category = '',
    String actor = '',
    String search = '',
  }) async => const [
    ActivityEntry(
      id: 'AUD-1',
      action: 'attendance.save',
      category: 'attendance',
      actor: 'Ms. Efua Mensah',
      target: 'JHS2A',
      detail: 'Saved attendance for JHS2A',
      timestamp: '2026-09-10 08:00',
    ),
  ];

  @override
  Future<Map<String, dynamic>> activityAnalytics({
    String category = '',
  }) async => {
    'total': 1,
    'categories': [
      {'key': 'attendance', 'label': 'attendance', 'count': 1},
    ],
    'actors': [
      {'key': 'Ms. Efua Mensah', 'label': 'Ms. Efua Mensah', 'count': 1},
    ],
    'days': [
      {'date': '2026-09-10', 'count': 1},
    ],
  };

  @override
  Future<AssessmentFrequency> frequency({
    String classId = '',
    String term = '',
  }) async => const AssessmentFrequency(
    total: 4,
    byType: [FrequencyRow('mock', 2), FrequencyRow('classTest', 2)],
    byMonth: [FrequencyRow('2026-09', 4)],
    bySubject: [
      FrequencyRow('Mathematics', 2),
      FrequencyRow('English Language', 2),
    ],
  );

  @override
  Future<List<ProgressSubject>> scoreProgress({
    String classId = '',
    String term = '',
  }) async => const [
    ProgressSubject(
      subjectName: 'Mathematics',
      students: [
        ProgressStudent(
          studentName: 'Kojo Owusu',
          first: 50,
          latest: 60,
          delta: 10,
          trend: 'improving',
        ),
        ProgressStudent(
          studentName: 'Akosua Boaduwaa',
          first: 70,
          latest: 70,
          delta: 0,
          trend: 'steady',
        ),
      ],
    ),
  ];

  @override
  Future<List<Map<String, dynamic>>> assessments() async => [
    {
      'id': 'ASSMT-MOCK-BECE-MATH',
      'title': 'BECE Mathematics Mock',
      'type': 'mock',
      'classId': 'JHS2A',
      'subjectId': 'MATH',
      'date': '2026-09-14',
    },
  ];

  @override
  Future<(AssessmentStat, List<TermAnalysisRow>)> assessmentTermAnalysis(
    String id,
  ) async => (
    _paper,
    const [
      TermAnalysisRow(
        term: 'Term 1 · 2026/2027',
        average: 60,
        entries: 1,
        assessments: 1,
      ),
    ],
  );

  @override
  Future<Map<String, dynamic>> assessmentStudent(
    String id,
    String studentId,
  ) async => {
    'studentName': 'Kojo Owusu',
    'percentage': 60,
    'earned': 6,
    'total': 10,
    'grade': 'B',
    'classAverage': 60,
    'classEntries': 1,
    'questions': [
      {
        'questionId': 'Q1',
        'topic': 'Fractions',
        'score': 6,
        'marks': 10,
        'classAverage': 60,
      },
    ],
  };
}
