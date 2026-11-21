import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:solvanta/core/models/capabilities.dart';
import 'package:solvanta/core/models/billing.dart';
import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/storage/local_store.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/home/dashboards.dart';
import 'package:solvanta/features/independent/my_classes_screen.dart';

/// IT-1 — the independent teacher's class and stream structure.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<void> seed({
    List<ClassRoom> classes = const [],
    List<Student> students = const [],
  }) async {
    SharedPreferences.setMockInitialValues({});
    final store = LocalStore();
    await store.saveSchool(const School(
      id: 'WS-1',
      name: 'Ama Maths Studio',
      kind: SchoolKind.independent,
      ownerUserId: 'USR-1',
    ));
    await store.saveClasses(classes);
    await store.saveStudents(students);
  }

  Future<void> open(WidgetTester tester) async {
    tester.view.physicalSize = const Size(430, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: const MyClassesScreen(),
    ));
    await tester.pumpAndSettle();
  }

  group('class helpers', () {
    test('parseStreams splits, upper-cases and de-duplicates', () {
      expect(parseStreams('A, b  C'), ['A', 'B', 'C']);
      expect(parseStreams('A, a, A'), ['A']);
      expect(parseStreams('  '), ['']);
    });

    test('class codes stay URL-safe', () {
      expect(classCodeFor('JHS 1', 'A'), 'JHS1A');
      expect(classCodeFor('J.H.S.1', 'Blue'), 'JHS1BLUE');
      expect(classStreamKey(' jhs1 ', 'a'), classStreamKey('JHS1', 'A'));
    });
  });

  testWidgets('adds a class with several streams in one save', (tester) async {
    await seed();
    await open(tester);

    expect(find.text('No classes yet'), findsOneWidget);
    await tester.tap(find.text('Add class'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField).at(0), 'JHS2');
    await tester.enterText(find.byType(TextField).at(1), 'A, B');
    await tester.tap(find.widgetWithText(FilledButton, 'Save'));
    await tester.pumpAndSettle();

    final saved = await LocalStore().loadClasses();
    expect(saved.map((c) => c.id), containsAll(['JHS2A', 'JHS2B']));
    expect(saved.every((c) => c.name == 'JHS2'), isTrue);
    expect(find.text('JHS2'), findsOneWidget);
    expect(find.text('Stream A'), findsOneWidget);
    expect(find.text('Stream B'), findsOneWidget);
  });

  testWidgets('a plan at its class limit prompts an upgrade', (tester) async {
    await seed(classes: const [
      ClassRoom(id: 'JHS1A', name: 'JHS1', stream: 'A'),
    ]);
    Capabilities.currentBilling = MyBilling(
      billingMode: 'testing',
      liveOn: false,
      liveStartDate: '',
      plan: const Plan(
        id: 'plan-small',
        name: 'Small',
        limits: {'max_classes': 1},
      ),
      peakStudents: 0,
      previewMonthPesewas: 0,
      previewTermPesewas: 0,
    );
    addTearDown(() => Capabilities.applyBilling(null));
    await open(tester);

    expect(find.text('Class limit reached'), findsOneWidget);
    await tester.tap(find.text('Add class'));
    await tester.pumpAndSettle();
    expect(find.text('See plans'), findsOneWidget);

    // Nothing was added behind the prompt.
    expect((await LocalStore().loadClasses()).length, 1);
  });

  testWidgets('refuses a stream that already exists', (tester) async {    await seed(classes: const [
      ClassRoom(id: 'JHS1A', name: 'JHS1', stream: 'A'),
    ]);
    await open(tester);

    await tester.tap(find.text('Add class'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).at(0), 'JHS1');
    await tester.enterText(find.byType(TextField).at(1), 'B, A');
    await tester.tap(find.widgetWithText(FilledButton, 'Save'));
    await tester.pumpAndSettle();

    expect(find.textContaining('already exists'), findsOneWidget);
    // The whole add is refused, not just the duplicate stream.
    final saved = await LocalStore().loadClasses();
    expect(saved.length, 1);
  });

  testWidgets('edits a stream without changing the class code',
      (tester) async {
    await seed(classes: const [
      ClassRoom(id: 'JHS1A', name: 'JHS1', stream: 'A'),
    ]);
    await open(tester);

    await tester.tap(find.byTooltip('Stream actions'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Edit'));
    await tester.pumpAndSettle();

    await tester.enterText(find.byType(TextField).at(1), 'Blue');
    await tester.tap(find.widgetWithText(FilledButton, 'Save'));
    await tester.pumpAndSettle();

    final saved = await LocalStore().loadClasses();
    expect(saved.single.id, 'JHS1A');
    expect(saved.single.stream, 'BLUE');
    expect(find.text('Stream BLUE'), findsOneWidget);
  });

  testWidgets('does not offer Delete for a class with students',
      (tester) async {
    await seed(
      classes: const [ClassRoom(id: 'JHS1A', name: 'JHS1', stream: 'A')],
      students: const [
        Student(
          id: 'STU-1',
          firstName: 'Ama',
          lastName: 'Mensah',
          gender: 'F',
          dateOfBirth: '2012-01-01',
          admissionDate: '2024-09-01',
          admissionNo: '001',
          classId: 'JHS1A',
          schoolId: 'WS-1',
        ),
      ],
    );
    await open(tester);

    await tester.tap(find.byTooltip('Stream actions'));
    await tester.pumpAndSettle();

    expect(find.text('Edit'), findsOneWidget);
    expect(find.text('Delete'), findsNothing);
    expect(find.textContaining('1 active student'), findsOneWidget);
  });

  test('the independent owner gets My Classes, not School & Classes', () {
    Capabilities.currentKind = SchoolKind.independent;
    addTearDown(() => Capabilities.currentKind = SchoolKind.school);

    final owner = modulesFor(AppRole.schoolAdmin).map((m) => m.label).toList();
    expect(owner, contains('My Classes'));
    expect(owner, isNot(contains('School & Classes')));

    // A teammate is a teacher and must not set up structure.
    final teacher = modulesFor(AppRole.teacher).map((m) => m.label).toList();
    expect(teacher, isNot(contains('My Classes')));
  });
}
