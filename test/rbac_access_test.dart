import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'package:solvanta/core/models/assessment.dart';
import 'package:solvanta/core/models/capabilities.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/core/models/user.dart';
import 'package:solvanta/features/auth/register_screen.dart';
import 'package:solvanta/features/home/dashboards.dart';

/// Golden RBAC matrix for the client.
///
/// This locks in the "who may reach which module / capability" contract that
/// mirror the backend's per-route role gates in
/// `backend/internal/httpapi/rbac_test.go`. If the module grid, role routing
/// or a capability flag drifts, this test fails on purpose.
void main() {
  User userWith(AppRole role) => User(
    id: 'USR-${role.name}',
    name: role.label,
    email: 'x@school.gh',
    phone: '',
    password: 'x',
    role: role,
  );

  group('modulesFor(role) — module grids', () {
    List<String> labels(AppRole role) =>
        modulesFor(role).map((m) => m.label).toList();

    test('admin sees the full school-management grid', () {
      // The platform owner also onboards schools and sets platform pricing;
      // school leaders don't.
      expect(labels(AppRole.superAdmin), [
        'Schools',
        'Plans & Pricing',
        'Usage',
        'SMS Credits',
        ...labels(AppRole.schoolAdmin),
      ]);
      expect(labels(AppRole.schoolAdmin), isNot(contains('Schools')));
      expect(labels(AppRole.schoolAdmin), isNot(contains('Plans & Pricing')));
      expect(labels(AppRole.schoolAdmin), isNot(contains('Usage')));
      expect(labels(AppRole.schoolAdmin), isNot(contains('SMS Credits')));
      expect(labels(AppRole.schoolAdmin), labels(AppRole.headteacher));
      expect(
        labels(AppRole.schoolAdmin),
        containsAll(<String>[
          'Students',
          'Staff & Teachers',
          'Parent Linking',
          'Safety Training',
          'Mark Work',
          'Analytics',
          'Interventions',
          'Reports & Export',
          'Report Card Designer',
          'Transcripts',
          'Report Card Publishing',
          'Report Card Setup',
          'CSV Report Cards',
          'Audit Log',
          'Academic Calendar',
          'Announcements',
          'Fees & Payments',
          'Fee Types & Structures',
          'Bulk Invoices',
          'Fee Analytics',
          'Canteen',
          'Canteen Analytics',
          'Inventory',
          'Inventory Analytics',
          'Retail POS',
          'OMR Sheets',
          'Class Analysis',
          'Student Analysis',
          'Assessment Reports',
          'Scoring Profiles',
          'Teacher Reports',
          'Activity Feed',
          'Compliance',
          'Bulk Assessments',
          'Notification Settings',
        ]),
      );
      // Admin-only surfaces that no lower role may reach.
      expect(
        labels(AppRole.schoolAdmin),
        containsAll(<String>[
          'Audit Log',
          'Staff & Teachers',
          'Parent Linking',
          'Safety Training',
          'Reports & Export',
          'Academic Years',
          'School Structure',
          'Staff Allocations',
          'Guardian Registry',
          'Accounts & Access',
        ]),
      );
    });

    test('teacher sees classroom modules but no admin surfaces', () {
      final teacher = labels(AppRole.teacher);
      expect(
        teacher,
        containsAll(<String>[
          'My Students',
          'Take Attendance',
          'Assessments',
          'Bulk Assessments',
          'Question Bank',
          'AI Question Generator',
          'Mark Work',
          'OMR Sheets',
          'Learning Gaps',
          'Interventions',
          'Assignments',
          'Parent Messages',
          'Announcements',
          'Academic Calendar',
          'Transcripts',
          'Remarks Bank',
          'CSV Report Cards',
          'Class Analysis',
          'Student Analysis',
          'Assessment Reports',
          'Notification Settings',
        ]),
      );
      expect(teacher, isNot(contains('Audit Log')));
      expect(teacher, isNot(contains('Scoring Profiles')));
      expect(teacher, isNot(contains('Teacher Reports')));
      expect(teacher, isNot(contains('Activity Feed')));
      expect(teacher, isNot(contains('Compliance')));
      expect(teacher, isNot(contains('Staff & Teachers')));
      expect(teacher, isNot(contains('Parent Linking')));
      expect(teacher, isNot(contains('Reports & Export')));
      expect(teacher, isNot(contains('Safety Training')));
      expect(teacher, isNot(contains('Enroll')));
    });

    test('parent only sees their children surfaces', () {
      final parent = labels(AppRole.parent);
      expect(parent, [
        'Arrival / Departure',
        'Results & Reports',
        'Attendance',
        'Link a Child',
        'Teacher Feedback',
        'Announcements',
        'Events & RSVPs',
        'My Fees',
        'Canteen',
        'Notification Settings',
      ]);
      expect(parent, isNot(contains('Audit Log')));
      expect(parent, isNot(contains('Question Bank')));
      expect(parent, isNot(contains('Assignments')));
      expect(parent, isNot(contains('Assessments')));
    });

    test('student only sees their own learning surfaces', () {
      final student = labels(AppRole.student);
      expect(student, [
        'My Profile',
        'My Results',
        'Announcements',
        'Events & RSVPs',
        'Academic Calendar',
        'Assignments',
        'Study Hub',
        if (kBecePrepEnabled) 'BECE / WASSCE',
        'My Fees',
        'Canteen',
        'My ID',
        'Notification Settings',
      ]);
      expect(student, isNot(contains('Audit Log')));
      expect(student, isNot(contains('Question Bank')));
      expect(student, isNot(contains('Fees & Payments')));
      expect(student, isNot(contains('Teacher Feedback')));
    });

    test('staff sees supporting duties only — no marking/admin', () {
      final staff = labels(AppRole.staff);
      expect(
        staff,
        containsAll(<String>[
          'Attendance',
          'Check-in',
          'Safety Gate',
          'Assessments',
          'Question Bank',
          'Announcements',
          'Transcripts',
          'Remarks Bank',
          'CSV Report Cards',
          'Class Analysis',
          'Student Analysis',
          'Assessment Reports',
          'Activity Feed',
          'Canteen',
          'Compliance',
          'Inventory',
          'Retail POS',
          'OMR Sheets',
          'Notification Settings',
        ]),
      );
      expect(staff, isNot(contains('Mark Work')));
      expect(staff, isNot(contains('Audit Log')));
      expect(staff, isNot(contains('My Students')));
      expect(staff, isNot(contains('Scoring Profiles')));
      expect(staff, isNot(contains('Teacher Reports')));
    });

    test('education authority routes like staff', () {
      expect(labels(AppRole.educationAuthority), labels(AppRole.staff));
    });

    test('SMS credits are platform-owner only', () {
      expect(labels(AppRole.superAdmin), contains('SMS Credits'));
      for (final role in AppRole.values) {
        if (role == AppRole.superAdmin) continue;
        expect(labels(role), isNot(contains('SMS Credits')), reason: role.name);
      }
    });

    test('content editor sees curriculum surfaces only', () {
      final editor = labels(AppRole.contentEditor);
      expect(editor, ['Question Bank', 'Resources', 'Notification Settings']);
      expect(editor, isNot(contains('Students')));
      expect(editor, isNot(contains('Staff & Teachers')));
      expect(editor, isNot(contains('Audit Log')));
      expect(editor, isNot(contains('Fees & Payments')));
      expect(editor, isNot(contains('Assessments')));
      expect(editor, isNot(contains('Mark Work')));
    });

    test('accountant is a finance-only seat', () {
      final bursar = labels(AppRole.accountant);
      expect(bursar, [
        'Fees & Payments',
        'Fee Types & Structures',
        'Bulk Invoices',
        'Fee Analytics',
        'Canteen',
        'Canteen Analytics',
        'Inventory',
        'Inventory Analytics',
        'Retail POS',
        'Notification Settings',
        // The bursar may buy AI/expert credit top-ups for the school, but
        // still sees no academic or announcements modules.
        'Credits & Billing',
      ]);
      for (final academic in <String>[
        'Students',
        'My Students',
        'Staff & Teachers',
        'Assessments',
        'OMR Sheets',
        'Compliance',
        'Mark Work',
        'Analytics',
        'Audit Log',
        'School Structure',
        'Announcements',
        'Safety Gate',
      ]) {
        expect(bursar, isNot(contains(academic)), reason: academic);
      }
    });
  });

  group('independent workspace — module grid', () {
    tearDown(() => Capabilities.currentKind = SchoolKind.school);

    test('hides the school-only modules, keeps the classroom ones', () {
      Capabilities.currentKind = SchoolKind.independent;
      final grid = modulesFor(AppRole.schoolAdmin).map((m) => m.label).toList();
      // School-only modules are gone.
      expect(grid, isNot(contains('Staff & Teachers')));
      expect(grid, isNot(contains('Parent Linking')));
      expect(grid, isNot(contains('Safety Gate')));
      expect(grid, isNot(contains('SMS to Parents')));
      expect(grid, isNot(contains('Audit Log')));
      expect(grid, isNot(contains('Announcements')));
      expect(grid, isNot(contains('Fees & Payments')));
      expect(grid, isNot(contains('Fee Types & Structures')));
      expect(grid, isNot(contains('Bulk Invoices')));
      expect(grid, isNot(contains('Fee Analytics')));
      // Structure/people configuration is bought with structure.manage (IT-3),
      // not the school-only staff module, so the owner keeps it.
      expect(grid, contains('Academic Years'));
      expect(grid, contains('School Structure'));
      expect(grid, contains('Staff Allocations'));
      expect(grid, isNot(contains('Guardian Registry')));
      expect(grid, isNot(contains('Accounts & Access')));
      // Official records are school-scoped too; the CSV sheet generator is
      // not, because it never reads or writes a pupil record.
      expect(grid, isNot(contains('Transcripts')));
      expect(grid, isNot(contains('Report Card Publishing')));
      expect(grid, isNot(contains('Report Card Setup')));
      expect(grid, contains('CSV Report Cards'));
      // Phase 4 analytics read school-wide server projections.
      expect(grid, isNot(contains('Class Analysis')));
      expect(grid, isNot(contains('Student Analysis')));
      expect(grid, isNot(contains('Assessment Reports')));
      expect(grid, isNot(contains('Scoring Profiles')));
      expect(grid, isNot(contains('Teacher Reports')));
      expect(grid, isNot(contains('Activity Feed')));
      expect(grid, isNot(contains('Compliance')));
      // Classroom modules stay.
      expect(
        grid,
        containsAll(<String>[
          'Students',
          'Assessments',
          'Mark Work',
          'OMR Sheets',
        ]),
      );
    });

    test('a normal school keeps the full grid', () {
      Capabilities.currentKind = SchoolKind.school;
      final grid = modulesFor(AppRole.schoolAdmin).map((m) => m.label).toList();
      expect(
        grid,
        containsAll(<String>['Fees & Payments', 'Audit Log', 'SMS to Parents']),
      );
    });
  });

  group('dashboardFor(user) — role routing', () {
    test('leaders route to the admin dashboard', () {
      expect(dashboardFor(userWith(AppRole.superAdmin)), isA<AdminDashboard>());
      expect(
        dashboardFor(userWith(AppRole.schoolAdmin)),
        isA<AdminDashboard>(),
      );
      expect(
        dashboardFor(userWith(AppRole.headteacher)),
        isA<AdminDashboard>(),
      );
    });
    test(
      'teacher / parent / student / staff route to their own dashboards',
      () {
        expect(
          dashboardFor(userWith(AppRole.teacher)),
          isA<TeacherDashboard>(),
        );
        expect(dashboardFor(userWith(AppRole.parent)), isA<ParentDashboard>());
        expect(
          dashboardFor(userWith(AppRole.student)),
          isA<StudentDashboard>(),
        );
        expect(dashboardFor(userWith(AppRole.staff)), isA<StaffDashboard>());
        expect(
          dashboardFor(userWith(AppRole.educationAuthority)),
          isA<StaffDashboard>(),
        );
        expect(
          dashboardFor(userWith(AppRole.contentEditor)),
          isA<ContentEditorDashboard>(),
        );
        expect(
          dashboardFor(userWith(AppRole.accountant)),
          isA<AccountantDashboard>(),
        );
      },
    );
  });

  group('role capabilities', () {
    test('student lifecycle is admin-only', () {
      for (final r in AppRole.values) {
        final expected =
            r == AppRole.superAdmin ||
            r == AppRole.schoolAdmin ||
            r == AppRole.headteacher;
        expect(r.canAdministerStudents, expected, reason: '$r');
      }
    });

    test('assessment/assignment/question creation is teacher+', () {
      for (final r in AppRole.values) {
        final expected =
            r == AppRole.superAdmin ||
            r == AppRole.schoolAdmin ||
            r == AppRole.headteacher ||
            r == AppRole.teacher;
        expect(r.canCreateAssessments, expected, reason: '$r');
        // A curriculum editor may write the question bank without being able
        // to create assessments.
        expect(
          r.canManageQuestionBank,
          expected || r.isContentEditor,
          reason: '$r',
        );
        expect(r.canCreateAssignments, expected, reason: '$r');
        expect(
          r.canManageResources,
          r.isSchoolStaff || r.isContentEditor,
          reason: '$r',
        );
      }
    });

    test('exam-type assessment creation is school leaders only', () {
      for (final r in AppRole.values) {
        final leader =
            r == AppRole.superAdmin ||
            r == AppRole.schoolAdmin ||
            r == AppRole.headteacher;
        expect(r.canCreateExams, leader, reason: '$r');
        // Mid-Term / End-of-Term / Mock / Diagnostic / Remedial: leaders only.
        for (final t in AppRole.examRestrictedTypes) {
          expect(r.canCreateAssessmentOf(t), leader, reason: '$r x $t');
        }
        // Classroom work stays teacher+.
        const teacherWork = {
          AssessmentType.exercise,
          AssessmentType.homework,
          AssessmentType.quiz,
          AssessmentType.classTest,
          AssessmentType.vacation,
        };
        for (final t in teacherWork) {
          expect(
            r.canCreateAssessmentOf(t),
            r.canCreateAssessments,
            reason: '$r x $t',
          );
        }
      }
    });

    test('attendance saving and announcements are staff+', () {
      for (final r in AppRole.values) {
        expect(r.canSaveAttendance, r.isSchoolStaff, reason: '$r');
        expect(r.canPostAnnouncements, r.isSchoolStaff, reason: '$r');
      }
      expect(AppRole.staff.isSchoolStaff, isTrue);
      expect(AppRole.teacher.isSchoolStaff, isTrue);
    });

    test('audit visibility is leaders only', () {
      for (final r in AppRole.values) {
        final expected =
            r == AppRole.superAdmin ||
            r == AppRole.schoolAdmin ||
            r == AppRole.headteacher;
        expect(r.canViewAudit, expected, reason: '$r');
      }
    });

    test('content editor never becomes school staff', () {
      expect(AppRole.contentEditor.isSchoolStaff, isFalse);
      expect(AppRole.contentEditor.canViewAllStudents, isFalse);
      expect(AppRole.contentEditor.canAdministerStudents, isFalse);
      expect(AppRole.contentEditor.canSaveAttendance, isFalse);
      expect(AppRole.contentEditor.canPostAnnouncements, isFalse);
      expect(AppRole.contentEditor.canViewAudit, isFalse);
      expect(AppRole.contentEditor.canCreateExams, isFalse);
      expect(AppRole.contentEditor.canManageQuestionBank, isTrue);
      expect(AppRole.contentEditor.canManageResources, isTrue);
      expect(AppRole.contentEditor.canManageFees, isFalse);
    });

    test('finance capabilities follow the server allow-lists', () {
      for (final r in AppRole.values) {
        final manager =
            r == AppRole.superAdmin ||
            r == AppRole.schoolAdmin ||
            r == AppRole.headteacher ||
            r == AppRole.accountant;
        expect(r.canManageFees, manager, reason: '$r canManageFees');
        expect(r.canViewFeeAnalytics, manager, reason: '$r analytics');
        expect(
          r.canRecordPayments,
          r.isSchoolStaff || manager,
          reason: '$r canRecordPayments',
        );
      }
      // The bursar sees money but not pupils, marks or the audit trail.
      expect(AppRole.accountant.isFinanceStaff, isTrue);
      expect(AppRole.accountant.isSchoolStaff, isFalse);
      expect(AppRole.accountant.canViewAllStudents, isFalse);
      expect(AppRole.accountant.canAdministerStudents, isFalse);
      expect(AppRole.accountant.canCreateAssessments, isFalse);
      expect(AppRole.accountant.canSaveAttendance, isFalse);
      expect(AppRole.accountant.canViewAudit, isFalse);
      expect(AppRole.accountant.canManageGrading, isFalse);
      // Teachers may take a payment at the office but not configure fees.
      expect(AppRole.teacher.canRecordPayments, isTrue);
      expect(AppRole.teacher.canManageFees, isFalse);
      expect(AppRole.teacher.canViewFeeAnalytics, isFalse);
      expect(AppRole.staff.canRecordPayments, isTrue);
      expect(AppRole.staff.canManageFees, isFalse);
      // Families never reach the money configuration.
      expect(AppRole.parent.canRecordPayments, isFalse);
      expect(AppRole.parent.isFinanceStaff, isFalse);
      expect(AppRole.student.isFinanceStaff, isFalse);
    });

    test('records capabilities mirror the transcript/report allow-lists', () {
      for (final r in AppRole.values) {
        final leader = r.isSchoolLeader;
        final teacherPlus = leader || r == AppRole.teacher;
        expect(r.canReadRecords, r.isSchoolStaff, reason: '$r read');
        expect(r.canGenerateTranscript, teacherPlus, reason: '$r generate');
        expect(r.canManageTranscripts, leader, reason: '$r manage transcripts');
        expect(r.canPublishReportCards, leader, reason: '$r publish');
        expect(r.canManageReportTemplates, leader, reason: '$r templates');
        expect(r.canWriteRemarks, teacherPlus, reason: '$r remarks');
        expect(
          r.canUseIndependentReports,
          r.isSchoolStaff,
          reason: '$r independent',
        );
      }
      expect(AppRole.superAdmin.isSchoolLeader, isTrue);
      expect(AppRole.schoolAdmin.isSchoolLeader, isTrue);
      expect(AppRole.headteacher.isSchoolLeader, isTrue);
      expect(AppRole.teacher.isSchoolLeader, isFalse);
      expect(AppRole.staff.isSchoolLeader, isFalse);
      expect(AppRole.accountant.canReadRecords, isFalse);
      expect(AppRole.contentEditor.canReadRecords, isFalse);
      expect(AppRole.parent.canUseIndependentReports, isFalse);
      expect(AppRole.student.canGenerateTranscript, isFalse);
    });

    test('analytics capabilities mirror the Phase 4 allow-lists', () {
      for (final r in AppRole.values) {
        final leader = r.isSchoolLeader;
        final academic = r.isSchoolStaff;
        final teacherPlus = leader || r == AppRole.teacher;
        expect(
          r.canReadAssessmentAnalytics,
          academic,
          reason: '$r read analytics',
        );
        expect(
          r.canManageScoringProfiles,
          leader,
          reason: '$r scoring profiles',
        );
        expect(r.canReadTeacherReports, leader, reason: '$r teacher reports');
        expect(
          r.canReadActivity,
          leader || r == AppRole.staff,
          reason: '$r activity',
        );
        expect(
          r.canNotifyGuardians,
          teacherPlus,
          reason: '$r notify guardians',
        );
      }
      // The bursar and curriculum editor never see marks or the audit feed.
      expect(AppRole.accountant.canReadAssessmentAnalytics, isFalse);
      expect(AppRole.accountant.canReadActivity, isFalse);
      expect(AppRole.contentEditor.canReadAssessmentAnalytics, isFalse);
      expect(AppRole.contentEditor.canReadActivity, isFalse);
      // A teacher reads analytics for their class but does not audit others.
      expect(AppRole.teacher.canReadAssessmentAnalytics, isTrue);
      expect(AppRole.teacher.canReadActivity, isFalse);
      expect(AppRole.teacher.canManageScoringProfiles, isFalse);
      expect(AppRole.teacher.canNotifyGuardians, isTrue);
      // Support staff may read the feed but not release results.
      expect(AppRole.staff.canReadActivity, isTrue);
      expect(AppRole.staff.canNotifyGuardians, isFalse);
    });
  });

  group('registration', () {
    testWidgets('lets a user self-register only as teacher/parent/student', (
      tester,
    ) async {
      await tester.pumpWidget(const MaterialApp(home: RegisterScreen()));
      await tester.pumpAndSettle();

      expect(find.text('Teacher'), findsOneWidget);
      expect(find.text('Parent'), findsOneWidget);
      expect(find.text('Student'), findsOneWidget);

      // Roles that must never be self-served (segments render the first word
      // of the role label: Super Admin → "Super", Headteacher / Principal →
      // "Headteacher", Authorized Staff → "Authorized", Education Authority →
      // "Education", School Admin → "School").
      expect(find.text('School'), findsNothing);
      expect(find.text('Headteacher'), findsNothing);
      expect(find.text('Super'), findsNothing);
      expect(find.text('Authorized'), findsNothing);
      expect(find.text('Education'), findsNothing);
      expect(find.text('Content'), findsNothing);
    });
  });
}
