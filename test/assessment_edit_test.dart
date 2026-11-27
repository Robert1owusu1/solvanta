import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/models/assessment.dart';
import 'package:solvanta/core/models/capabilities.dart';
import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/core/models/structure.dart';
import 'package:solvanta/core/models/user.dart';
import 'package:solvanta/core/scope/teacher_scope.dart';
import 'package:solvanta/core/storage/local_store.dart';
import 'package:solvanta/features/assessment/assessment_builder_screen.dart';
import 'package:solvanta/features/assessment/assessment_permissions.dart';
import 'package:solvanta/features/assessment/assessments_screen.dart';

/// IT-4 — assessments stay visible to everyone, only the uploader may edit
/// them, and a teacher is restricted to the subjects they teach.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    Capabilities.currentKind = SchoolKind.school;
  });

  User user({
    String id = 'USR-T',
    String name = 'Teacher',
    AppRole role = AppRole.teacher,
    String? classId = 'JHS2A',
  }) =>
      User(
        id: id,
        name: name,
        email: '$id@school.gh',
        phone: '',
        password: '',
        role: role,
        schoolId: 'SCH-1',
        classId: classId,
      );

  Assessment paper({
    String id = 'ASSMT-1',
    String title = 'Class Test',
    String createdBy = 'Teacher',
    String createdById = '',
  }) =>
      Assessment(
        id: id,
        title: title,
        type: AssessmentType.classTest,
        subjectId: 'MATH',
        classId: 'JHS2A',
        date: '2026-10-01',
        createdBy: createdBy,
        createdById: createdById,
        questions: const [],
        maxScore: 20,
      );

  Future<void> seedSession(User u) async {
    final store = LocalStore();
    await store.saveUsers([u]);
    await store.setSessionUser(u.id);
  }

  group('canEditAssessment', () {
    test('the uploader may edit; another teacher may not', () {
      final t = user();
      final mine = paper(createdById: 'USR-T');
      final theirs = paper(createdById: 'USR-OTHER', createdBy: 'Other');

      expect(AssessmentPermissions.canEdit(t, mine), isTrue);
      expect(AssessmentPermissions.canEdit(t, theirs), isFalse);
    });

    test('legacy papers fall back to the author name, case-insensitively', () {
      expect(
        AssessmentPermissions.canEdit(
            user(name: 'Ms. Efua Mensah'), paper(createdBy: '  ms. efua mensah ')),
        isTrue,
      );
      expect(
        AssessmentPermissions.canEdit(
            user(name: 'Ms. Efua Mensah'), paper(createdBy: 'Someone Else')),
        isFalse,
      );
    });

    test('a normal-school leader keeps the exam-integrity override', () {
      final head = user(id: 'USR-H', role: AppRole.headteacher);
      expect(
        AssessmentPermissions.canEdit(
            head, paper(createdById: 'USR-T', createdBy: 'Teacher')),
        isTrue,
      );
    });

    test('the independent owner and co-admin cannot edit a teammate paper', () {
      Capabilities.currentKind = SchoolKind.independent;
      final owner = user(id: 'USR-O', role: AppRole.schoolAdmin);
      final coAdmin = user(id: 'USR-C', role: AppRole.schoolAdmin);
      final theirs = paper(createdById: 'USR-T', createdBy: 'Teacher');

      expect(AssessmentPermissions.canEdit(owner, theirs), isFalse);
      expect(AssessmentPermissions.canEdit(coAdmin, theirs), isFalse);
      expect(
        AssessmentPermissions.canEdit(
            owner, paper(createdById: 'USR-O', createdBy: 'Owner')),
        isTrue,
      );
    });
  });

  group('teacher subject scope', () {
    final teacher = user();
    final allocation = const StaffAssignment(
      id: 'SAS-1',
      userId: 'USR-T',
      classId: 'JHS1A',
      subjectId: 'MATH',
    );
    const configured = ClassSubject(classId: 'JHS1B', subjectId: 'SCI');

    test('allocations restrict a teacher to the allocated subjects', () {
      expect(
        TeacherScope.allowedSubjects(
          user: teacher,
          classId: 'JHS1A',
          allocations: [allocation],
          classSubjects: const [],
        ),
        {'MATH'},
      );
      // A subject of a paper they already own stays available (legacy).
      expect(
        TeacherScope.allowedSubjects(
          user: teacher,
          classId: 'JHS1A',
          allocations: [allocation],
          classSubjects: const [],
          owned: {'SCI'},
        ),
        {'MATH', 'SCI'},
      );
    });

    test('with no allocation the class configuration decides', () {
      expect(
        TeacherScope.allowedSubjects(
          user: teacher,
          classId: 'JHS1B',
          allocations: const [],
          classSubjects: const [configured],
        ),
        {'SCI'},
      );
      // Nothing configured for the class: no client-side restriction.
      expect(
        TeacherScope.allowedSubjects(
          user: teacher,
          classId: 'JHS1A',
          allocations: const [],
          classSubjects: const [configured],
        ),
        isNull,
      );
    });

    test('leaders are never restricted', () {
      expect(
        TeacherScope.allowedSubjects(
          user: user(role: AppRole.schoolAdmin),
          classId: 'JHS1A',
          allocations: [allocation],
          classSubjects: const [configured],
        ),
        isNull,
      );
    });
  });

  testWidgets('the builder prefills a paper and saves it under the same id',
      (tester) async {
    final t = user();
    await seedSession(t);
    final store = LocalStore();
    await store.saveClasses(
        const [ClassRoom(id: 'JHS2A', name: 'JHS2', stream: 'A')]);
    await store.saveAssessments(
        [paper(createdById: 'USR-T', title: 'Original paper')]);

    final results = <bool?>[];
    await tester.pumpWidget(MaterialApp(
      home: Builder(
        builder: (context) => Scaffold(
          body: Center(
            child: ElevatedButton(
              onPressed: () async {
                final existing = (await store.loadAssessments())
                    .firstWhere((a) => a.id == 'ASSMT-1');
                final ok = await Navigator.of(context).push<bool>(
                  MaterialPageRoute(
                    builder: (_) =>
                        AssessmentBuilderScreen(existing: existing),
                  ),
                );
                results.add(ok);
              },
              child: const Text('open'),
            ),
          ),
        ),
      ),
    ));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();

    expect(find.text('Edit assessment'), findsOneWidget);
    expect(find.text('Original paper'), findsOneWidget);

    await tester.enterText(find.byType(TextField).first, 'Edited paper');
    await tester.tap(find.text('Save assessment'));
    await tester.pumpAndSettle();

    final saved = (await store.loadAssessments())
        .firstWhere((a) => a.id == 'ASSMT-1');
    expect(saved.title, 'Edited paper');
    expect(saved.createdById, 'USR-T');
    expect(saved.date, '2026-10-01');
    expect(results, [true]);
  });

  Future<void> pumpAssessmentsScreen(
      WidgetTester tester, User signedIn) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final store = LocalStore();
    await store.saveAssessments([
      paper(id: 'ASSMT-MINE', title: 'Mine', createdById: 'USR-T'),
      paper(
        id: 'ASSMT-THEIRS',
        title: 'Theirs',
        createdById: 'USR-OTHER',
        createdBy: 'Other',
      ),
    ]);
    await seedSession(signedIn);
    await tester.pumpWidget(const MaterialApp(home: AssessmentsScreen()));
    await tester.pumpAndSettle();
  }

  testWidgets('the uploader sees Edit, a teammate does not', (tester) async {
    await pumpAssessmentsScreen(tester, user());

    // Both papers are listed; only the uploader's row offers Edit.
    expect(find.text('Mine'), findsOneWidget);
    expect(find.text('Theirs'), findsOneWidget);
    expect(find.byTooltip('Edit paper'), findsOneWidget);
  });

  testWidgets('a teammate sees every paper but no Edit affordance',
      (tester) async {
    await pumpAssessmentsScreen(
        tester, user(id: 'USR-X', name: 'Someone Else'));

    expect(find.text('Mine'), findsOneWidget);
    expect(find.text('Theirs'), findsOneWidget);
    expect(find.byTooltip('Edit paper'), findsNothing);
  });

  testWidgets('a normal-school leader sees Edit on a teacher paper',
      (tester) async {
    await pumpAssessmentsScreen(
        tester, user(id: 'USR-H', role: AppRole.headteacher));

    expect(find.byTooltip('Edit paper'), findsAtLeastNWidgets(2));
  });
}
