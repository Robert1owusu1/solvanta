import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/models/user.dart';
import 'package:solvanta/core/scope/teacher_scope.dart';
import 'package:solvanta/core/storage/local_store.dart';
import 'package:solvanta/features/students/students_repository.dart';

/// IT-3 — a teacher follows the main class plus every staff allocation.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  const classes = [
    ClassRoom(id: 'JHS1A', name: 'JHS1', stream: 'A'),
    ClassRoom(id: 'JHS2B', name: 'JHS2', stream: 'B'),
    ClassRoom(id: 'JHS1C', name: 'JHS1', stream: 'C'),
  ];

  Student pupil(String id, String classId) => Student(
        id: id,
        firstName: 'Pupil',
        lastName: id,
        gender: 'F',
        dateOfBirth: '2013-01-01',
        admissionDate: '2024-09-01',
        admissionNo: id,
        classId: classId,
        schoolId: 'WS-1',
        status: 'Active',
      );

  User teacher({String? classId = 'JHS1A'}) => User(
        id: 'USR-T',
        name: 'Scoped Teacher',
        email: 'scoped@teach.gh',
        phone: '',
        password: '',
        role: AppRole.teacher,
        schoolId: 'WS-1',
        classId: classId,
      );

  final owner = User(
    id: 'USR-O',
    name: 'Owner',
    email: 'owner@teach.gh',
    phone: '',
    password: '',
    role: AppRole.schoolAdmin,
    schoolId: 'WS-1',
  );

  Future<void> seed({List<String>? cachedClasses}) async {
    SharedPreferences.setMockInitialValues({
      'solvanta.teacher_classes.USR-T': ?cachedClasses,
    });
    final store = LocalStore();
    await store.saveClasses(classes);
    await store.saveStudents([
      pupil('STU-1', 'JHS1A'),
      pupil('STU-2', 'JHS2B'),
      pupil('STU-3', 'JHS1C'),
    ]);
  }

  test('main class plus an allocation, and nothing else', () async {
    await seed(cachedClasses: ['JHS1A', 'JHS2B']);
    final visible =
        await StudentsRepository().visibleToUser(teacher());
    expect(visible.map((s) => s.classId).toSet(), {'JHS1A', 'JHS2B'});
  });

  test('allocation-only class is visible too', () async {
    await seed(cachedClasses: ['JHS2B']);
    final visible =
        await StudentsRepository().visibleToUser(teacher(classId: null));
    expect(visible.map((s) => s.classId).toSet(), {'JHS2B'});
  });

  test('no allocation falls back to the main class', () async {
    await seed();
    final visible =
        await StudentsRepository().visibleToUser(teacher());
    expect(visible.map((s) => s.classId).toSet(), {'JHS1A'});
  });

  test('the class list is narrowed for a teacher, kept for the owner',
      () async {
    await seed(cachedClasses: ['JHS1A', 'JHS2B']);
    final scoped = await TeacherScope.classesFor(teacher(), classes);
    expect(scoped.map((c) => c.id).toSet(), {'JHS1A', 'JHS2B'});

    final all = await TeacherScope.classesFor(owner, classes);
    expect(all.map((c) => c.id).toSet(), {'JHS1A', 'JHS2B', 'JHS1C'});
  });

  test('a teacher with no class and no allocation sees no class', () async {
    await seed();
    final scoped =
        await TeacherScope.classesFor(teacher(classId: null), classes);
    expect(scoped, isEmpty);
  });
}
