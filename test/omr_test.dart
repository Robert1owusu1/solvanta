import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/omr.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/omr/omr_assessment_screen.dart';
import 'package:solvanta/features/omr/omr_repository.dart';
import 'package:solvanta/features/omr/omr_screen.dart';
import 'package:solvanta/features/omr/omr_templates_screen.dart';

/// OMR bubble sheets parity (Phase 6d), client side.
///
/// A scan carries answers, never a total: the server grades the reading against
/// the key. These tests pin that payload and the role gates the API enforces.

const _grid = {
  'rows': 5,
  'cols': 4,
  'bubble_radius_px': 10,
  'start_x': 200,
  'start_y': 400,
  'step_x': 60,
  'step_y': 60,
  'options': ['A', 'B', 'C', 'D'],
};

const _template = {
  'id': 'OMRT-1',
  'name': 'Weekly quiz',
  'description': '40 minutes',
  'gridConfig': _grid,
  'idRoiConfig': {'x': 100, 'y': 100, 'width': 300, 'height': 60},
  'active': true,
};

const _paper = {
  'id': 'OMRA-1',
  'name': 'Week 6 quiz',
  'subjectId': 'MATH',
  'classId': 'JHS2A',
  'assessmentType': 'TEST',
  'maxScore': 10,
  'assessmentDate': '2026-11-17',
};

const _key = {
  'id': 'OMRK-1',
  'omrAssessmentId': 'OMRA-1',
  'templateId': 'OMRT-1',
  'answers': {'1': 'A', '2': 'B', '3': 'C', '4': 'D', '5': 'A'},
};

const _job = {
  'id': 'OMRJ-1',
  'omrAssessmentId': 'OMRA-1',
  'answerKeyId': 'OMRK-1',
  'status': 'COMPLETED',
  'extractedData': {
    'answers': {'1': 'A', '2': 'B', '3': 'C', '4': 'D', '5': 'A'},
    'read': 5,
    'confidence': 96,
  },
  'grade': {
    'correct': 5,
    'incorrect': 0,
    'blank': 0,
    'total': 5,
    'score': 10,
    'maxScore': 10,
    'percent': 100,
  },
  'studentId': 'STU-001',
  'attempts': 1,
  'at': '2026-11-17 10:00',
};

const _roster = [
  {
    'studentId': 'STU-001',
    'studentName': 'Kojo Owusu',
    'indexNumber': 'S-2023-001',
    'classId': 'JHS2A',
    'score': 10,
    'scored': true,
    'source': 'omr',
    'jobId': 'OMRJ-1',
  },
  {
    'studentId': 'STU-002',
    'studentName': 'Akosua Boaduwaa',
    'indexNumber': 'S-2023-002',
    'classId': 'JHS2A',
    'score': 0,
    'scored': false,
  },
];

const _analytics = {
  'summary': {
    'studentsScored': 1,
    'avgPct': 100,
    'highest': 10,
    'lowest': 10,
    'completed': 1,
    'totalJobs': 1,
  },
  'distribution': [
    {'label': '90-100', 'from': 90, 'to': 100, 'count': 1},
  ],
};

ApiClient _server({List<Map<String, dynamic>>? writes}) {
  final log = writes ?? <Map<String, dynamic>>[];
  http.Response json(Object? body, [int status = 200]) => http.Response.bytes(
    utf8.encode(jsonEncode(body)),
    status,
    headers: const {'content-type': 'application/json; charset=utf-8'},
  );
  return ApiClient(
    baseUrl: 'http://api.test',
    client: MockClient((req) async {
      final path = req.url.path;
      if (req.method != 'GET') {
        log.add({
          'method': req.method,
          'path': path,
          'body': req.body.isEmpty ? null : jsonDecode(req.body),
        });
        if (path == '/api/omr/assessments') return json(_paper);
        if (path == '/api/omr/answer-keys') return json(_key);
        if (path == '/api/omr/jobs') return json(_job, 201);
        if (path.endsWith('/review')) {
          return json({
            'job': _job,
            'scored': true,
            'score': 10,
            'unresolved': 0,
          });
        }
        return json(const {'status': 'deleted'});
      }
      switch (path) {
        case '/api/omr/assessments':
          return json(const [_paper]);
        case '/api/omr/assessments/OMRA-1/roster':
          return json(_roster);
        case '/api/omr/assessments/OMRA-1/analytics':
          return json(_analytics);
        case '/api/omr/templates':
          return json(const [_template]);
        case '/api/omr/answer-keys':
          return json(const [_key]);
        case '/api/omr/jobs':
          return json(const {
            'data': [_job],
            'total': 1,
            'page': 1,
            'limit': 50,
          });
        case '/api/omr/results/OMRJ-1':
          return json(const {
            'job': _job,
            'assessment': _paper,
            'answers': {'1': 'A', '2': 'B', '3': 'C', '4': 'D', '5': 'A'},
            'grade': {'score': 10, 'maxScore': 10, 'correct': 5, 'total': 5},
          });
        default:
          return json(const {'error': 'not found'}, 404);
      }
    }),
  );
}

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 6; i++) {
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 30)),
    );
    await tester.pump(const Duration(milliseconds: 100));
  }
}

OmrAssessment _assessment() =>
    OmrAssessment.fromJson((_paper as Map).cast<String, dynamic>());

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('omr models read the server shapes', () {
    final template = OmrTemplate.fromJson(
      (_template as Map).cast<String, dynamic>(),
    );
    expect(template.grid.rows, 5);
    expect(template.grid.columns, ['A', 'B', 'C', 'D']);
    expect(template.grid.summary, '5 questions · A B C D');
    expect(template.idBox.width, 300);

    // A template that names no options falls back to the A–E ladder.
    final bare = OmrTemplate.fromJson({
      'id': 'T',
      'gridConfig': {'rows': 3, 'cols': 3},
    });
    expect(bare.grid.columns, ['A', 'B', 'C']);

    final job = OmrJob.fromJson((_job as Map).cast<String, dynamic>());
    expect(job.status, OmrStatus.completed);
    expect(job.needsReview, isFalse);
    expect(job.reading.read, 5);
    expect(job.reading.confidence, 96);
    expect(job.grade.label, '10 / 10');
    expect(omrSourceLabel(OmrSource.review), 'Reviewed');

    final row = OmrRosterRow.fromJson(
      (_roster.first as Map).cast<String, dynamic>(),
    );
    expect(row.scored, isTrue);
    expect(row.score, 10);
    expect(row.source, OmrSource.detected);

    final analytics = OmrAnalytics.fromJson(
      (_analytics as Map).cast<String, dynamic>(),
    );
    expect(analytics.studentsScored, 1);
    expect(analytics.avgPct, 100);
    expect(analytics.distribution.single.label, '90-100');
  });

  test('omr capabilities mirror the server allow-lists', () {
    for (final role in [
      AppRole.superAdmin,
      AppRole.schoolAdmin,
      AppRole.headteacher,
    ]) {
      expect(role.canManageOmrTemplates, isTrue, reason: role.label);
      expect(role.canWriteOmr, isTrue, reason: role.label);
      expect(role.canReadOmr, isTrue, reason: role.label);
    }
    expect(AppRole.teacher.canManageOmrTemplates, isFalse);
    expect(AppRole.teacher.canWriteOmr, isTrue);
    expect(AppRole.teacher.canReadOmr, isTrue);
    expect(AppRole.staff.canManageOmrTemplates, isFalse);
    expect(AppRole.staff.canWriteOmr, isFalse);
    expect(AppRole.staff.canReadOmr, isTrue);
    expect(AppRole.educationAuthority.canReadOmr, isTrue);
    expect(AppRole.educationAuthority.canWriteOmr, isFalse);
    for (final role in [
      AppRole.parent,
      AppRole.student,
      AppRole.contentEditor,
      AppRole.accountant,
    ]) {
      expect(role.canReadOmr, isFalse, reason: role.label);
      expect(role.canWriteOmr, isFalse, reason: role.label);
      expect(role.canManageOmrTemplates, isFalse, reason: role.label);
    }
  });

  test('the repository sends answers and corrections, never a total', () async {
    final writes = <Map<String, dynamic>>[];
    final repo = OmrRepository(client: _server(writes: writes));

    final key = await repo.saveAnswerKey(
      assessmentId: 'OMRA-1',
      templateId: 'OMRT-1',
      answers: const {'1': 'A', '2': 'B'},
    );
    expect(key.keyed, 5);
    final keyBody = writes.last['body'] as Map<String, dynamic>;
    expect(keyBody['answers'], {'1': 'A', '2': 'B'});
    expect(keyBody.containsKey('score'), isFalse);

    await repo.review(
      'OMRJ-1',
      studentId: 'STU-001',
      corrections: const {'1': 'B'},
    );
    final reviewBody = writes.last['body'] as Map<String, dynamic>;
    expect(writes.last['path'], '/api/omr/results/OMRJ-1/review');
    expect(reviewBody['corrections'], {'1': 'B'});
    expect(reviewBody['studentId'], 'STU-001');
    expect(reviewBody.containsKey('score'), isFalse);

    // A scan uploads the page as bytes; a URL is never sent.
    await repo.scan(
      assessmentId: 'OMRA-1',
      imageBase64: 'AAAA',
      studentId: 'STU-001',
    );
    final scanBody = writes.last['body'] as Map<String, dynamic>;
    expect(scanBody['imageBase64'], 'AAAA');
    expect(scanBody.containsKey('imageUrl'), isFalse);

    expect(await repo.analytics('OMRA-1'), isA<OmrAnalytics>());
    expect(await repo.roster('OMRA-1'), hasLength(2));
    expect(await repo.jobs(assessmentId: 'OMRA-1'), hasLength(1));
    expect(await repo.result('OMRJ-1'), isA<OmrJob>());
  });

  testWidgets(
    'the module lists papers for readers and hides the action for staff',
    (tester) async {
      tester.view.physicalSize = const Size(390, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);

      await tester.pumpWidget(
        MaterialApp(
          theme: AppTheme.light(),
          home: OmrScreen(client: _server(), role: AppRole.staff),
        ),
      );
      await _settle(tester);

      expect(find.text('OMR Sheets'), findsOneWidget);
      expect(find.text('Week 6 quiz'), findsOneWidget);
      expect(find.text('New paper'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('a teacher can start a paper', (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: OmrScreen(client: _server(), role: AppRole.teacher),
      ),
    );
    await _settle(tester);

    expect(find.text('New paper'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('a mark, the key and the readings are all on the paper', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(800, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: OmrAssessmentScreen(
          assessment: _assessment(),
          client: _server(),
          role: AppRole.teacher,
        ),
      ),
    );
    await _settle(tester);

    expect(find.text('Week 6 quiz'), findsOneWidget);
    expect(find.text('Marks'), findsOneWidget);
    expect(find.text('Kojo Owusu'), findsOneWidget);
    expect(find.text('10'), findsWidgets);
    expect(find.textContaining('Scanned sheet'), findsOneWidget);
    expect(find.textContaining('Not marked'), findsOneWidget);

    await tester.tap(find.text('Answer key'));
    await tester.pumpAndSettle();
    expect(find.text('Question 1'), findsWidgets);
    expect(find.text('Update the key'), findsOneWidget);

    await tester.tap(find.text('Results'));
    await tester.pumpAndSettle();
    expect(find.text('Scanned pages'), findsOneWidget);
    expect(find.text('Read'), findsWidgets);
    expect(find.textContaining('10 / 10'), findsOneWidget);
    expect(find.text('100%'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('templates are a leader surface', (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: OmrTemplatesScreen(client: _server(), role: AppRole.headteacher),
      ),
    );
    await _settle(tester);

    expect(find.text('Sheet templates'), findsOneWidget);
    expect(find.text('Weekly quiz'), findsOneWidget);
    expect(find.textContaining('5 questions'), findsOneWidget);
    expect(find.byIcon(Icons.add), findsOneWidget);
    expect(tester.takeException(), isNull);

    // Support staff may print a sheet but cannot change or retire a layout.
    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: OmrTemplatesScreen(client: _server(), role: AppRole.staff),
      ),
    );
    await _settle(tester);
    expect(find.byIcon(Icons.add), findsNothing);
    expect(find.byIcon(Icons.print_outlined), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
