import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school_term.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/reports/independent_report_screen.dart';
import 'package:solvanta/features/reports/records_models.dart';
import 'package:solvanta/features/reports/records_repository.dart';
import 'package:solvanta/features/reports/report_card_publish_screen.dart';
import 'package:solvanta/features/reports/report_card_setup_screen.dart';
import 'package:solvanta/features/reports/transcripts_screen.dart';

/// Phase 3 client parity: every records screen must render its dense content at
/// a phone width (390 px), not just its offline note. The fake repository keeps
/// the test local — no live server is involved.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  // Built inside the test zone: constructing an ApiClient creates an
  // HttpClient, which the test binding only allows once the zone is running.
  late _FakeRecordsRepository fake;
  setUp(() => fake = _FakeRecordsRepository());

  Future<void> show(WidgetTester tester, Widget screen) async {
    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: AppTheme.light(), home: screen));
    // Resolve the data future, then let the tab body lay out.
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 50));
    expect(tester.takeException(), isNull);
  }

  testWidgets('transcripts render, batch and verify tabs at 390 px', (
    tester,
  ) async {
    await show(
      tester,
      TranscriptsScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('Akosua Boaduwaa'), findsOneWidget);
    expect(find.text('Issued transcripts'), findsOneWidget);

    await tester.tap(find.text('Batches'));
    await tester.pumpAndSettle();
    expect(find.text('Generate a class batch'), findsOneWidget);
    expect(find.textContaining('Batch history'), findsOneWidget);
    expect(tester.takeException(), isNull);

    await tester.tap(find.text('Verify'));
    await tester.pumpAndSettle();
    expect(find.text('Verify a transcript number'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('report card publishing renders both tabs at 390 px', (
    tester,
  ) async {
    await show(
      tester,
      ReportCardPublishScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('Publish a report card'), findsOneWidget);
    expect(find.textContaining('Release checklist'), findsOneWidget);

    await tester.tap(find.text('Published'));
    await tester.pumpAndSettle();
    expect(find.text('Akosua Boaduwaa'), findsOneWidget);
    expect(find.text('v1'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('report card setup renders templates and remarks at 390 px', (
    tester,
  ) async {
    await show(
      tester,
      ReportCardSetupScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('Terminal report'), findsOneWidget);

    await tester.tap(find.text('Remarks'));
    await tester.pumpAndSettle();
    expect(find.text('Steady progress in fractions.'), findsOneWidget);
    expect(find.textContaining('leaders may edit any'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('independent CSV generator renders its editor at 390 px', (
    tester,
  ) async {
    await show(
      tester,
      IndependentReportScreen(repository: fake, role: AppRole.schoolAdmin),
    );
    expect(find.text('Paste a marks sheet'), findsOneWidget);
    expect(find.text('Use a sample sheet'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}

class _FakeRecordsRepository extends RecordsRepository {
  _FakeRecordsRepository()
    : super(client: ApiClient(baseUrl: 'http://127.0.0.1:1'));

  static const _term = SchoolTerm(
    year: '2026/2027',
    name: 'Term 1',
    start: '2026-09-07',
    end: '2026-12-18',
  );

  static const _student = Student(
    id: 'STU-002',
    firstName: 'Akosua',
    lastName: 'Boaduwaa',
    gender: 'F',
    dateOfBirth: '2010-06-03',
    admissionDate: '2023-09-04',
    admissionNo: 'S-2023-002',
    classId: 'JHS2A',
    schoolId: 'SCH-001',
  );

  static const _transcript = Transcript(
    id: 'TRN-0123456789ABCDEF0123456789ABCDEF',
    studentId: 'STU-002',
    studentName: 'Akosua Boaduwaa',
    classId: 'JHS2A',
    year: '2026/2027',
    status: Transcript.activeStatus,
    snapshot: TranscriptSnapshot(
      schoolName: 'Accra Junior High School',
      studentId: 'STU-002',
      studentName: 'Akosua Boaduwaa',
      classId: 'JHS2A',
      year: '2026/2027',
      terms: [
        TranscriptTerm(
          year: '2026/2027',
          name: 'Term 1',
          subjects: [
            TranscriptSubject(
              subjectId: 'MATH',
              subjectName: 'Mathematics',
              average: 88.9,
              grade: 'A',
              assessments: 2,
            ),
          ],
          average: 88.9,
          grade: 'A',
          attendancePercent: 80,
          totalDays: 5,
        ),
      ],
    ),
    generatedBy: 'Ms. Efua Mensah',
    generatedAt: '2026-11-15 09:00',
  );

  static const _template = ReportCardTemplate(
    id: 'TPL-TERMINAL',
    name: 'Terminal report',
    layout: ReportCardTemplate.layoutTerminal,
    config: {'showAttendance': true},
  );

  static const _card = PublishedReportCard(
    id: 'RPT-1',
    studentId: 'STU-002',
    studentName: 'Akosua Boaduwaa',
    classId: 'JHS2A',
    term: 'Term 1',
    year: '2026/2027',
    version: 1,
    snapshot: ReportCardSnapshot(
      schoolName: 'Accra Junior High School',
      studentId: 'STU-002',
      studentName: 'Akosua Boaduwaa',
      classId: 'JHS2A',
      term: 'Term 1',
      year: '2026/2027',
      subjects: [
        ReportCardSubject(
          subjectId: 'MATH',
          subjectName: 'Mathematics',
          average: 88.9,
          grade: 'A',
          assessments: 2,
        ),
      ],
      overallAverage: 88.9,
      overallGrade: 'A',
      attendance: ReportCardAttendance(
        present: 4,
        absent: 1,
        totalDays: 5,
        percentage: 80,
      ),
      publishedAt: '2026-11-15 09:00',
    ),
    publishedBy: 'School Admin',
    publishedAt: '2026-11-15 09:00',
  );

  @override
  Future<List<ClassRoom>> classes() async => const [
    ClassRoom(id: 'JHS2A', name: 'JHS 2', stream: 'A'),
  ];

  @override
  Future<List<Student>> students() async => const [_student];

  @override
  Future<SchoolTerm> term() async => _term;

  @override
  Future<List<Transcript>> transcripts({
    String studentId = '',
    String status = '',
  }) async => const [_transcript];

  @override
  Future<List<TranscriptBatch>> batches() async => const [
    TranscriptBatch(
      id: 'BATCH-1',
      classId: 'JHS2A',
      term: 'Term 1 · 2026/2027',
      transcriptIds: ['TRN-0123456789ABCDEF0123456789ABCDEF'],
      count: 1,
      createdBy: 'School Admin',
      createdAt: '2026-11-15 09:00',
    ),
  ];

  @override
  Future<List<ReportCardTemplate>> templates() async => const [_template];

  @override
  Future<List<PublishedReportCard>> publishedCards({
    String studentId = '',
    String classId = '',
    String term = '',
  }) async => const [_card];

  @override
  Future<List<StaleReportCard>> staleCards() async => const [];

  @override
  Future<List<ReportCardRemark>> remarks({
    String subjectId = '',
    String term = '',
    String level = '',
    String q = '',
  }) async => const [
    ReportCardRemark(
      id: 'REM-1',
      text: 'Steady progress in fractions.',
      subjectId: 'MATH',
      term: 'Term 1',
      level: 'JHS',
      tags: ['fractions'],
      authorId: 'USR-TCH-001',
      authorName: 'Ms. Efua Mensah',
    ),
  ];
}
