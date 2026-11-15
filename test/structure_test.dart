import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:solvanta/core/models/structure.dart';
import 'package:solvanta/core/models/user.dart';
import 'package:solvanta/features/admin/academic_years_screen.dart';
import 'package:solvanta/features/admin/accounts_access_screen.dart';
import 'package:solvanta/features/admin/guardian_registry_screen.dart';
import 'package:solvanta/features/admin/school_structure_screen.dart';
import 'package:solvanta/features/admin/staff_allocations_screen.dart';
import 'package:solvanta/features/students/guardian_link_screen.dart';

/// Phase 1 structure & people: model contracts and the offline behaviour of
/// every new screen (these surfaces are server-only and must say so rather
/// than pretend the last local copy is authoritative).
void main() {
  group('structure models', () {
    test('academic year round-trips its terms', () {
      final year = AcademicYear.fromJson({
        'id': 'AY-1',
        'name': '2027/2028',
        'startDate': '2027-09-01',
        'endDate': '2028-07-31',
        'current': true,
        'terms': [
          {
            'year': '2027/2028',
            'name': 'Term 1',
            'start': '2027-09-01',
            'end': '2027-12-15',
          },
        ],
      });
      expect(year.id, 'AY-1');
      expect(year.current, isTrue);
      expect(year.terms.single.name, 'Term 1');
      expect(year.toJson()['terms'], hasLength(1));
    });

    test('class subject and department keep their identifiers', () {
      final cs = ClassSubject.fromJson({
        'classId': 'JHS2A',
        'subjectId': 'MATH',
        'academicYearId': 'AY-1',
      });
      expect(cs.toJson(), {
        'classId': 'JHS2A',
        'subjectId': 'MATH',
        'academicYearId': 'AY-1',
      });

      final dep = Department.fromJson({
        'id': 'DEP-1',
        'name': 'Sciences',
        'headUserId': 'USR-TCH-001',
        'subjectIds': ['SCI', 'MATH'],
        'notes': 'STEM',
      });
      expect(dep.subjectIds, ['SCI', 'MATH']);
      expect(dep.toJson()['headUserId'], 'USR-TCH-001');
    });

    test('staff assignment carries the class-teacher flag', () {
      final a = StaffAssignment.fromJson({
        'id': 'SAS-1',
        'userId': 'USR-TCH-001',
        'classId': 'JHS2A',
        'subjectId': 'MATH',
        'academicYearId': 'AY-1',
        'term': 'Term 1',
        'isMainTeacher': true,
      });
      expect(a.isMainTeacher, isTrue);
      expect(a.toJson()['term'], 'Term 1');
    });

    test('guardian link request hides studentFound when absent', () {
      final r = GuardianLinkRequest.fromJson({
        'id': 'GLR-1',
        'studentId': 'STU-999',
        'status': 'pending',
      });
      expect(r.isPending, isTrue);
      expect(r.studentFound, isFalse);
    });

    test('guardian decodes its children', () {
      final g = Guardian.fromJson({
        'userId': 'USR-PRN-001',
        'name': 'Ama Owusu',
        'email': 'ama@school.gh',
        'studentIds': ['STU-001'],
        'students': [
          {
            'id': 'STU-001',
            'firstName': 'Kojo',
            'lastName': 'Owusu',
            'gender': 'M',
            'dateOfBirth': '2014-01-01',
            'admissionDate': '2020-09-01',
            'admissionNo': 'A-1',
            'classId': 'JHS2A',
            'schoolId': 'SCH-001',
            'status': 'active',
            'guardians': [],
            'emergencyContacts': [],
            'authorizedPickup': [],
          },
        ],
      });
      expect(g.studentIds, ['STU-001']);
      expect(g.students.single.fullName, 'Kojo Owusu');
    });
  });

  group('account bans', () {
    User user({bool banned = false, String expires = ''}) => User.fromJson({
      'id': 'USR-1',
      'name': 'A',
      'email': 'a@school.gh',
      'role': 'teacher',
      'banned': banned,
      'banReason': banned ? 'reason' : '',
      'banExpires': expires,
    });

    test('parses the ban fields and serialises them only when set', () {
      final u = user(banned: true, expires: '2999-01-01');
      expect(u.banned, isTrue);
      expect(u.banReason, 'reason');
      expect(u.banActive, isTrue);
      expect(u.toJson()['banExpires'], '2999-01-01');
      expect(user().toJson().containsKey('banned'), isFalse);
    });

    test('an expired ban no longer applies', () {
      expect(user(banned: true, expires: '2000-01-01').banActive, isFalse);
      expect(user(banned: true).banActive, isTrue);
    });
  });

  group('server-only screens show their offline state', () {
    Future<void> pumpAndExpect(
      WidgetTester tester,
      Widget screen,
      String title,
      String note,
    ) async {
      await tester.pumpWidget(MaterialApp(home: screen));
      await tester.pumpAndSettle();
      expect(find.text(title), findsOneWidget);
      expect(find.text(note), findsOneWidget);
    }

    testWidgets('academic years', (tester) async {
      await pumpAndExpect(
        tester,
        const AcademicYearsScreen(),
        'Academic Years',
        'Academic years needs the school server',
      );
    });

    testWidgets('school structure', (tester) async {
      await pumpAndExpect(
        tester,
        const SchoolStructureScreen(),
        'School Structure',
        'School structure needs the school server',
      );
    });

    testWidgets('staff allocations', (tester) async {
      await pumpAndExpect(
        tester,
        const StaffAllocationsScreen(),
        'Staff Allocations',
        'Staff allocations needs the school server',
      );
    });

    testWidgets('guardian registry', (tester) async {
      await pumpAndExpect(
        tester,
        const GuardianRegistryScreen(),
        'Guardian Registry',
        'Guardian links needs the school server',
      );
    });

    testWidgets('accounts & access', (tester) async {
      await pumpAndExpect(
        tester,
        const AccountsAccessScreen(),
        'Accounts & Access',
        'Accounts & access needs the school server',
      );
    });

    testWidgets('parent link a child', (tester) async {
      await pumpAndExpect(
        tester,
        const GuardianLinkScreen(),
        'Link a Child',
        'Guardian links needs the school server',
      );
    });
  });
}
