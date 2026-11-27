import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/models/marking_workspace.dart';
import 'package:solvanta/features/assessment/marking_workspace_screen.dart';

Map<String, dynamic> workspaceJson() => {
      'assessment': {
        'id': 'ASSMT-MAT-HALF',
        'title': 'Fractions Quick Diagnostic',
        'type': 'diagnostic',
        'subjectId': 'MATH',
        'classId': 'JHS2A',
        'date': '2026-09-10',
        'createdBy': 'Ms. Efua Mensah',
        'questions': [
          {
            'id': 'Q-MATH-001',
            'type': 'mcq',
            'subjectId': 'MATH',
            'classId': 'JHS2A',
            'topic': 'Fractions',
            'difficulty': 1,
            'cognitiveLevel': 'Knowledge',
            'marks': 2,
            'stem': 'Which is one half?',
            'options': ['2/4', '2/3'],
            'correctAnswer': '2/4',
          },
        ],
      },
      'students': [
        {
          'student': {
            'id': 'STU-003',
            'firstName': 'Kwame',
            'lastName': 'Mensah',
            'gender': 'M',
            'dateOfBirth': '2013-01-01',
            'admissionDate': '2026-09-07',
            'admissionNo': 'M1-3',
            'classId': 'JHS2A',
            'schoolId': 'SCH-001',
          },
          'status': 'uploaded',
          'scanCount': 2,
          'earned': 0,
          'total': 2,
          'submitted': false,
          'finalized': false,
        },
      ],
      'progress': {
        'total': 1,
        'notStarted': 0,
        'uploaded': 1,
        'processing': 0,
        'awaitingReview': 0,
        'requiresAttention': 0,
        'completed': 0,
      },
    };

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('the workspace model reads the roster and progress', () {
    final ws = MarkingWorkspace.fromJson(workspaceJson());
    expect(ws.assessment.id, 'ASSMT-MAT-HALF');
    expect(ws.students.single.student.fullName, 'Kwame Mensah');
    expect(ws.students.single.status, 'uploaded');
    expect(ws.students.single.scanCount, 2);
    expect(ws.progress.uploaded, 1);
    expect(ws.progress.total, 1);
  });

  test('status labels cover every state the server returns', () {
    expect(statusInfo('notStarted').label, 'Not started');
    expect(statusInfo('uploaded').label, 'Uploaded');
    expect(statusInfo('processing').label, 'Processing');
    expect(statusInfo('awaitingReview').label, 'Review');
    expect(statusInfo('requiresAttention').label, 'Needs attention');
    expect(statusInfo('completed').label, 'Completed');
  });

  testWidgets('a student paper fits a phone and starts with no pages', (tester) async {
    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final ws = MarkingWorkspace.fromJson(workspaceJson());
    await tester.pumpWidget(MaterialApp(
      home: StudentPaperScreen(
        assessment: ws.assessment,
        students: ws.students,
        index: 0,
      ),
    ));
    await tester.pumpAndSettle();
    expect(find.text('No pages yet. Photograph the student’s answer sheet, crop and rotate it, then add the next page.'),
        findsOneWidget);
    expect(find.text('Process whole paper'), findsOneWidget);
    expect(find.text('Kwame Mensah'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
