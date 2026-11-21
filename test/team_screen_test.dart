import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/api/remote_data_source.dart';
import 'package:solvanta/core/models/billing.dart';
import 'package:solvanta/core/models/capabilities.dart';
import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/core/models/user.dart';
import 'package:solvanta/core/storage/local_store.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/home/dashboards.dart';
import 'package:solvanta/features/independent/team_screen.dart';

/// IT-2 — the independent owner's teaching team.
class _FakeRemote extends RemoteDataSource {
  _FakeRemote(this.teamMembers) : super(client: ApiClient());

  List<User> teamMembers;
  final List<String> created = [];
  final List<String> resets = [];
  final List<String> appointed = [];
  final List<String> handedOver = [];

  @override
  Future<List<User>> team() async => List.of(teamMembers);

  @override
  Future<MyBilling> myBilling() async =>
      throw ApiException(0, 'billing not needed in this test');

  @override
  Future<User> createTeamTeacher({
    required String name,
    required String email,
    required String phone,
    required String password,
    String classId = '',
  }) async {
    created.add('$name|$email|$classId');
    final u = User(
      id: 'USR-NEW',
      name: name,
      email: email,
      phone: phone,
      password: '',
      role: AppRole.teacher,
      schoolId: 'WS-1',
      classId: classId,
    );
    teamMembers = [...teamMembers, u];
    return u;
  }

  @override
  Future<void> resetTeamTeacherPassword(String id, String password) async {
    resets.add('$id|$password');
  }

  @override
  Future<User> appointCoAdmin(String id) async {
    appointed.add(id);
    teamMembers = [
      for (final u in teamMembers)
        if (u.id == id)
          User(
            id: u.id,
            name: u.name,
            email: u.email,
            phone: u.phone,
            password: '',
            role: AppRole.schoolAdmin,
            schoolId: u.schoolId,
            classId: u.classId,
          )
        else
          u,
    ];
    return teamMembers.firstWhere((u) => u.id == id);
  }

  @override
  Future<User> transferWorkspaceOwnership(String id) async {
    handedOver.add(id);
    return teamMembers.firstWhere((u) => u.id == id);
  }
}

User _user(String id, String name, String email,
        {AppRole role = AppRole.teacher, String classId = ''}) =>
    User(
      id: id,
      name: name,
      email: email,
      phone: '',
      password: '',
      role: role,
      schoolId: 'WS-1',
      classId: classId.isEmpty ? null : classId,
    );

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  Future<void> seed({
    required User me,
    required List<User> team,
  }) async {
    SharedPreferences.setMockInitialValues({});
    final store = LocalStore();
    await store.saveSchool(const School(
      id: 'WS-1',
      name: 'Ama Maths Studio',
      kind: SchoolKind.independent,
      ownerUserId: 'USR-1',
    ));
    await store.saveClasses(const [
      ClassRoom(id: 'JHS1A', name: 'JHS1', stream: 'A'),
      ClassRoom(id: 'JHS1B', name: 'JHS1', stream: 'B'),
    ]);
    await store.saveUsers(team);
    await store.setSessionUser(me.id);
  }

  Future<_FakeRemote> open(
    WidgetTester tester, {
    required User me,
    required List<User> team,
  }) async {
    await seed(me: me, team: team);
    final remote = _FakeRemote(team);
    tester.view.physicalSize = const Size(430, 1400);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: TeamScreen(remote: remote),
    ));
    await tester.pumpAndSettle();
    return remote;
  }

  testWidgets('owner sees the team, seats and the owner card', (tester) async {
    final owner = _user('USR-1', 'Ama Owner', 'ama@teach.gh',
        role: AppRole.schoolAdmin);
    final teacher = _user('USR-2', 'Efua Teacher', 'efua@teach.gh',
        classId: 'JHS1A');
    await open(tester, me: owner, team: [owner, teacher]);

    expect(find.text('Ama Owner'), findsOneWidget);
    expect(find.text('Efua Teacher'), findsOneWidget);
    expect(find.text('Owner'), findsOneWidget);
    expect(find.text('Main class: JHS1A'), findsOneWidget);
    // Two teaching accounts, and the copy says the owner is one of them.
    expect(find.textContaining('of'), findsWidgets);
    expect(tester.widget<Text>(find.textContaining('seats used')).data,
        contains('2 of'));
    expect(find.text('Seats include you, the owner.'), findsOneWidget);
    expect(find.text('Add teacher'), findsOneWidget);
  });

  testWidgets('owner adds a teacher with a main class', (tester) async {
    final owner = _user('USR-1', 'Ama Owner', 'ama@teach.gh',
        role: AppRole.schoolAdmin);
    final remote = await open(tester, me: owner, team: [owner]);

    await tester.tap(find.text('Add teacher'));
    await tester.pumpAndSettle();
    expect(find.text('Add a teacher'), findsOneWidget);

    await tester.enterText(find.byType(TextField).at(0), 'Kofi New');
    await tester.enterText(find.byType(TextField).at(1), 'kofi@teach.gh');
    await tester.enterText(find.byType(TextField).at(3), 'Temp#12345');

    // Pick the second class (JHS1B) as the main class.
    await tester.tap(find.text('Main class (optional)'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('JHS1B').last);
    await tester.pumpAndSettle();

    await tester.tap(find.widgetWithText(FilledButton, 'Add teacher'));
    await tester.pumpAndSettle();

    expect(remote.created, ['Kofi New|kofi@teach.gh|JHS1B']);
    expect(find.text('Kofi New'), findsOneWidget);
  });

  testWidgets('owner resets a teacher password', (tester) async {
    final owner = _user('USR-1', 'Ama Owner', 'ama@teach.gh',
        role: AppRole.schoolAdmin);
    final teacher = _user('USR-2', 'Efua Teacher', 'efua@teach.gh');
    final remote = await open(tester, me: owner, team: [owner, teacher]);

    await tester.tap(find.byIcon(Icons.more_vert).last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Reset password'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, 'Fresh#12345');
    await tester.tap(find.widgetWithText(FilledButton, 'Reset'));
    await tester.pumpAndSettle();

    expect(remote.resets, ['USR-2|Fresh#12345']);
  });

  testWidgets('owner appoints one co-admin and the badge shows', (tester) async {
    final owner = _user('USR-1', 'Ama Owner', 'ama@teach.gh',
        role: AppRole.schoolAdmin);
    final teacher = _user('USR-2', 'Efua Teacher', 'efua@teach.gh');
    final remote = await open(tester, me: owner, team: [owner, teacher]);

    await tester.tap(find.byIcon(Icons.more_vert).last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Make co-admin'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Make co-admin'));
    await tester.pumpAndSettle();

    expect(remote.appointed, ['USR-2']);
    expect(find.text('Co-admin'), findsOneWidget);
  });

  testWidgets('owner can hand the workspace to a teacher', (tester) async {
    final owner = _user('USR-1', 'Ama Owner', 'ama@teach.gh',
        role: AppRole.schoolAdmin);
    final teacher = _user('USR-2', 'Efua Teacher', 'efua@teach.gh');
    final remote = await open(tester, me: owner, team: [owner, teacher]);

    await tester.tap(find.byIcon(Icons.more_vert).last);
    await tester.pumpAndSettle();
    expect(find.text('Make workspace owner'), findsOneWidget);
    await tester.tap(find.text('Make workspace owner'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Hand over'));
    await tester.pumpAndSettle();

    expect(remote.handedOver, ['USR-2']);
  });

  testWidgets('a teammate never gets team management', (tester) async {
    final teacher = _user('USR-2', 'Efua Teacher', 'efua@teach.gh');
    await open(tester, me: teacher, team: [teacher]);

    expect(find.text('Only the owner manages the team'), findsOneWidget);
    expect(find.text('Add teacher'), findsNothing);
    expect(modulesFor(AppRole.teacher).map((m) => m.label),
        isNot(contains('My Team')));
  });

  test('the independent owner gets My Team; a teammate does not', () {
    Capabilities.currentKind = SchoolKind.independent;
    addTearDown(() => Capabilities.currentKind = SchoolKind.school);

    final owner = modulesFor(AppRole.schoolAdmin).map((m) => m.label).toList();
    expect(owner, contains('My Team'));
    expect(owner, contains('My Classes'));

    // A teammate is a teacher and must not manage the team.
    final teacher = modulesFor(AppRole.teacher).map((m) => m.label).toList();
    expect(teacher, isNot(contains('My Team')));
    expect(teacher, isNot(contains('My Classes')));
  });
}
