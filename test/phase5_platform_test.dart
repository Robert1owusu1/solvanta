import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/assessment.dart';
import 'package:solvanta/core/models/bulk_assessment.dart';
import 'package:solvanta/core/models/notification_preferences.dart';
import 'package:solvanta/core/models/sms_credits.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/admin/sms_credits_screen.dart';
import 'package:solvanta/features/assessment/bulk_assessments_screen.dart';
import 'package:solvanta/features/assessment/bulk_assessments_repository.dart';
import 'package:solvanta/features/assessment/draft_preview_screen.dart';
import 'package:solvanta/features/notifications/notification_settings_screen.dart';

/// Platform parity (Phase 5), client side: notification preferences and web
/// push, the platform SMS credit ledger, bulk papers-with-marks and the
/// signed draft-preview link. The write contracts are pinned here because a
/// replayed or invented value on any of them would be visible to a family.

const _prefs = {
  'userId': 'USR-PRN-001',
  'inApp': true,
  'push': true,
  'email': true,
  'sms': false,
  'kinds': {'feeReminder': false},
  'updatedAt': '2026-11-15 10:00',
};

const _pushStatus = {
  'enabled': true,
  'publicKey': 'BPublicKey',
  'subscribed': true,
  'count': 1,
  'subscriptions': [
    {
      'id': 'PUSH-1',
      'platform': 'web',
      'userAgent': 'Firefox on Linux',
      'createdAt': '2026-11-15 09:00',
      'updatedAt': '2026-11-15 09:30',
    },
  ],
};

const _credits = {
  'account': {
    'balance': 42,
    'purchased': 100,
    'spent': 58,
    'sentThisMonth': 12,
    'activity': [
      {
        'id': 'SMS-1',
        'delta': -1,
        'reason': 'send',
        'actor': '',
        'ref': 'LOG-9',
        'at': '2026-11-15 10:00',
        'balanceAfter': 42,
      },
      {
        'id': 'SMS-2',
        'delta': 100,
        'reason': 'purchase',
        'actor': 'Solvanta Platform',
        'ref': 'Initial bundle',
        'at': '2026-11-01 09:00',
        'balanceAfter': 100,
      },
    ],
  },
};

const _draftPreview = {
  'schoolName': 'Solvanta Demo School',
  'expiresAt': '2026-11-20 10:00',
  'assessment': {
    'id': 'ASSMT-1',
    'title': 'Algebra Quiz',
    'type': 'quiz',
    'subjectId': 'MATH',
    'classId': 'JHS2A',
    'date': '2026-10-01',
    'createdBy': 'Ms. Efua Mensah',
    'maxScore': 10,
    'questions': [
      {
        'id': 'Q1',
        'type': 'mcq',
        'subjectId': 'MATH',
        'classId': 'JHS2A',
        'topic': 'Algebra',
        'difficulty': 2,
        'cognitiveLevel': 'Knowledge',
        'marks': 5,
        'stem': 'Solve x + 2 = 5',
        'options': ['1', '2', '3'],
        'correctAnswer': 'SECRET-42',
      },
    ],
  },
};

ApiClient _server({
  List<Map<String, dynamic>>? writes,
  Object? bulkReport,
}) {
  final log = writes ?? <Map<String, dynamic>>[];
  http.Response json(Object? body, [int status = 200]) =>
      http.Response.bytes(utf8.encode(jsonEncode(body)), status,
          headers: const {'content-type': 'application/json; charset=utf-8'});
  return ApiClient(
    baseUrl: 'http://api.test',
    client: MockClient((req) async {
      final path = req.url.path;
      if (req.method == 'PUT' && path == '/api/notifications/preferences') {
        final sent = req.body.isEmpty
            ? <String, dynamic>{}
            : (jsonDecode(req.body) as Map).cast<String, dynamic>();
        log.add({'method': 'PUT', 'path': path, 'body': sent});
        return json({
          'preferences': {..._prefs, ...sent},
        });
      }
      if (req.method != 'GET') {
        log.add({
          'method': req.method,
          'path': path,
          'body': req.body.isEmpty ? null : jsonDecode(req.body),
        });
        return json(bulkReport ?? const {'ok': true});
      }
      switch (path) {
        case '/api/notifications/preferences':
          return json({'preferences': _prefs});
        case '/api/notifications/push/status':
          return json(_pushStatus);
        case '/api/platform/sms/credits':
          return json(_credits);
        case '/api/platform/sms/activity':
          return json({
            'balance': 42,
            'activity': (_credits['account'] as Map)['activity'],
          });
        case '/api/public/assessments/drafts/preview':
          return json(_draftPreview);
        default:
          return json(const {'error': 'not found'}, 404);
      }
    }),
  );
}

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 6; i++) {
    await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 30)));
    await tester.pump(const Duration(milliseconds: 100));
  }
}

Assessment _assessment() => const Assessment(
      id: '',
      title: 'Algebra Quiz',
      type: AssessmentType.quiz,
      subjectId: 'MATH',
      classId: 'JHS2A',
      date: '2026-10-01',
      createdBy: '',
      questions: [],
      maxScore: 10,
    );

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('Phase 5 models parse the server contract', () {
    final prefs = NotificationPreferences.fromJson(
        (_prefs as Map).cast<String, dynamic>());
    expect(prefs.channelEnabled(NotificationChannel.sms), isFalse);
    expect(prefs.allows('feeReminder', NotificationChannel.sms), isFalse);
    expect(prefs.allows('announcement', NotificationChannel.email), isTrue);
    // An older payload with no flags must not look like "everything off".
    final defaults = NotificationPreferences.fromJson({'userId': 'U'});
    expect(defaults.channelEnabled(NotificationChannel.push), isTrue);

    final push =
        WebPushStatus.fromJson((_pushStatus as Map).cast<String, dynamic>());
    expect(push.count, 1);
    expect(push.devices.single.description, 'Firefox on Linux');

    final credits = SmsCreditAccount.fromJson(
        ((_credits['account'] as Map)).cast<String, dynamic>());
    expect(credits.balance, 42);
    expect(credits.activity.first.entry.isSend, isTrue);
    expect(credits.activity.last.entry.label, 'Purchase');

    final report = BulkReport.fromJson({
      'results': [
        {
          'index': 0,
          'title': 'Algebra Quiz',
          'assessmentId': 'ASSMT-1',
          'status': 'created',
          'marks': 2,
        },
        {
          'index': 1,
          'title': 'Bad row',
          'status': 'error',
          'errors': ['A mark is above the maximum'],
        },
      ],
      'created': 1,
      'failed': 1,
      'saved': true,
    });
    expect(report.created, 1);
    expect(report.failed, 1);
    expect(report.results.last.errors.single, contains('maximum'));

    final preview = DraftPreview.fromJson(
        (_draftPreview as Map).cast<String, dynamic>());
    expect(preview.assessment.title, 'Algebra Quiz');
    expect(preview.assessment.effectiveTotal, 10);
    expect(preview.schoolName, 'Solvanta Demo School');
  });

  testWidgets('notification settings save a channel choice at 390px',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: NotificationSettingsScreen(client: _server(writes: writes)),
    ));
    await _settle(tester);

    expect(find.text('In-app'), findsOneWidget);
    expect(find.text('Push'), findsOneWidget);
    expect(find.text('Email'), findsOneWidget);
    expect(find.text('SMS'), findsOneWidget);
    expect(find.text('Firefox on Linux'), findsOneWidget);
    expect(tester.takeException(), isNull);

    // SMS starts off; turning it on sends the whole current set, so the server
    // stores exactly what the screen shows.
    await tester.tap(find.text('SMS'));
    await _settle(tester);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/notifications/preferences');
    final sent = writes.single['body'] as Map<String, dynamic>;
    expect(sent['sms'], isTrue);
    expect(sent['email'], isTrue);
    expect(sent['kinds'], {'feeReminder': false});
  });

  testWidgets('SMS credit ledger shows the derived balance at 390px',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: SmsCreditsScreen(client: _server()),
    ));
    await _settle(tester);

    expect(find.text('Available credits'), findsOneWidget);
    expect(find.text('42'), findsWidgets);
    expect(find.text('Text sent'), findsOneWidget);
    expect(find.text('Purchase'), findsOneWidget);
    expect(find.text('balance 100'), findsOneWidget);
    expect(find.text('Add credits'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('draft preview hides the answer key at 390px', (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: DraftPreviewScreen(token: 'tok-1', client: _server()),
    ));
    await _settle(tester);

    expect(find.text('Algebra Quiz'), findsOneWidget);
    expect(find.text('Solve x + 2 = 5'), findsOneWidget);
    expect(find.text('• 3'), findsOneWidget);
    expect(find.text('SECRET-42'), findsNothing);
    expect(find.textContaining('Answers are hidden'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('bulk assessments say they need the school server offline',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: const BulkAssessmentsScreen(),
    ));
    await tester.pump();

    expect(find.text('Bulk upload needs the school server'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  test('bulk upload and draft-link writes are server-only contracts',
      () async {
    final writes = <Map<String, dynamic>>[];
    final repo = BulkAssessmentRepository(client: _server(writes: writes));

    final report = await repo.createWithMarks([
      BulkAssessmentRow(
        assessment: _assessment(),
        scores: const [
          BulkScoreInput(studentId: 'STU-001', score: 7),
          BulkScoreInput(studentId: 'STU-002', absent: true),
        ],
      ),
    ]);
    expect(report.created, 0);
    expect(writes.single['path'], '/api/assessments/bulk-create-with-marks');
    final rows = (writes.single['body'] as Map)['rows'] as List;
    expect(rows, hasLength(1));
    expect((rows.single as Map)['assessment'], containsPair('title', 'Algebra Quiz'));
    final marks = (rows.single as Map)['scores'] as List;
    expect(marks, hasLength(2));
    expect((marks.last as Map), {'studentId': 'STU-002', 'absent': true});

    writes.clear();
    await repo.draftLink('ASSMT-1', hours: 48);
    expect(writes.single['path'], '/api/assessments/ASSMT-1/draft-link');
    expect(writes.single['body'], {'expiresInHours': 48});
  });
}
