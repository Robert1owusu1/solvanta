import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/canteen.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/canteen/canteen_account_screen.dart';
import 'package:solvanta/features/canteen/canteen_analytics_screen.dart';
import 'package:solvanta/features/canteen/canteen_screen.dart';

/// Canteen parity (Phase 6a), client side. A purse is the sum of an
/// append-only ledger, so these tests pin that the screens render the server's
/// derived balance and never invent one of their own.

const _term = {
  'year': '2026/2027',
  'name': 'Term 1',
  'start': '2026-09-07',
  'end': '2026-12-18',
  'nextStart': '',
};

const _classes = [
  {'id': 'JHS2A', 'name': 'JHS 2', 'stream': 'A'},
];

const _accounts = [
  {
    'id': 'CAN-1',
    'studentId': 'STU-001',
    'studentName': 'Kojo Owusu',
    'classId': 'JHS2A',
    'className': 'JHS 2 A',
    'term': 'Term 1 · 2026/2027',
    'termFee': 30,
    'status': 'active',
    'balance': 20,
    'charged': 30,
    'topUps': 50,
    'spent': 0,
    'transactions': 2,
    'lastTransactionAt': '2026-11-15 10:00',
  },
  {
    'id': 'CAN-2',
    'studentId': 'STU-002',
    'studentName': 'Akosua Boaduwaa',
    'classId': 'JHS2A',
    'className': 'JHS 2 A',
    'term': 'Term 1 · 2026/2027',
    'termFee': 30,
    'status': 'active',
    'balance': -30,
    'charged': 30,
    'topUps': 0,
    'spent': 0,
    'transactions': 1,
    'lastTransactionAt': '2026-09-07 08:00',
  },
];

const _transactions = [
  {
    'id': 'CTX-1',
    'accountId': 'CAN-1',
    'studentId': 'STU-001',
    'term': 'Term 1 · 2026/2027',
    'kind': 'topup',
    'direction': 'credit',
    'amount': 50,
    'method': 'momo',
    'reference': 'MOMO-1',
    'note': '',
    'recordedBy': 'USR-BUR-001',
    'at': '2026-09-08 09:30',
  },
  {
    'id': 'CTX-2',
    'accountId': 'CAN-1',
    'studentId': 'STU-001',
    'term': 'Term 1 · 2026/2027',
    'kind': 'charge',
    'direction': 'debit',
    'amount': 30,
    'method': '',
    'reference': '',
    'note': 'Term 1 canteen fee',
    'recordedBy': 'USR-BUR-001',
    'at': '2026-09-07 08:00',
  },
];

const _overview = {
  'term': 'Term 1 · 2026/2027',
  'accounts': 6,
  'active': 6,
  'credits': 60,
  'debits': 100,
  'balance': -40,
  'charged': 60,
  'topUps': 60,
  'spent': 40,
  'transactions': 10,
  'owingStudents': 4,
  'owing': 40,
  'fundedStudents': 2,
  'averageBalance': -7,
  'studentsWithTopUp': 2,
};

const _byClass = [
  {
    'classId': 'JHS2A',
    'className': 'JHS 2 A',
    'accounts': 6,
    'credits': 60,
    'debits': 100,
    'balance': -40,
    'owingStudents': 4,
    'owing': 40,
    'fundedStudents': 2,
  },
];

const _methods = [
  {'method': 'momo', 'count': 1, 'amount': 40, 'share': 67},
  {'method': 'cash', 'count': 1, 'amount': 20, 'share': 33},
];

const _owing = [
  {
    'accountId': 'CAN-2',
    'studentId': 'STU-002',
    'studentName': 'Akosua Boaduwaa',
    'classId': 'JHS2A',
    'className': 'JHS 2 A',
    'balance': -30,
    'owed': 30,
    'termFee': 30,
    'topUps': 0,
    'spent': 0,
    'charged': 30,
    'lastActivity': '2026-09-07 08:00',
    'guardianName': 'Akua Boaduwaa',
    'guardianPhone': '0246300003',
    'guardianPhones': ['0246300003'],
  },
];

const _trends = [
  {'period': '2026-09-07', 'credits': 20, 'debits': 40, 'net': -20, 'count': 4},
  {'period': '2026-09-08', 'credits': 40, 'debits': 0, 'net': 40, 'count': 2},
];

/// A mock school server for the canteen endpoints. Reads answer with real
/// UTF-8 because term labels contain “·”; writes are captured verbatim.
ApiClient _server({List<Map<String, dynamic>>? writes}) {
  final log = writes ?? <Map<String, dynamic>>[];
  http.Response json(Object? body, [int status = 200]) =>
      http.Response.bytes(utf8.encode(jsonEncode(body)), status,
          headers: const {'content-type': 'application/json; charset=utf-8'});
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
        return json({'ok': true, 'account': _accounts.first});
      }
      switch (path) {
        case '/api/school/term':
          return json(_term);
        case '/api/school/classes':
          return json(_classes);
        case '/api/canteen/accounts':
          return json(_accounts);
        case '/api/canteen/accounts/CAN-1':
          return json(_accounts.first);
        case '/api/canteen/transactions':
          return json(_transactions);
        case '/api/canteen-analytics/overview':
          return json(_overview);
        case '/api/canteen-analytics/by-class':
          return json(_byClass);
        case '/api/canteen-analytics/by-payment-method':
          return json(_methods);
        case '/api/canteen-analytics/owing-students':
          return json(_owing);
        case '/api/canteen-analytics/transaction-trends':
          return json(_trends);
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

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('canteen models derive owing from the signed ledger balance', () {
    final funded =
        CanteenAccount.fromJson((_accounts.first as Map).cast<String, dynamic>());
    expect(funded.balance, 20);
    expect(funded.owes, isFalse);
    expect(funded.owed, 0);
    expect(funded.topUps, 50);

    final debtor =
        CanteenAccount.fromJson((_accounts.last as Map).cast<String, dynamic>());
    expect(debtor.owes, isTrue);
    expect(debtor.owed, 30);

    final topUp =
        CanteenTransaction.fromJson((_transactions.first as Map).cast<String, dynamic>());
    expect(topUp.isCredit, isTrue);
    expect(topUp.signed, 50);
    final fee =
        CanteenTransaction.fromJson((_transactions.last as Map).cast<String, dynamic>());
    expect(fee.isCredit, isFalse);
    expect(fee.signed, -30);

    final overview = CanteenOverview.fromJson(
        (_overview as Map).cast<String, dynamic>());
    expect(overview.owing, 40);
    expect(overview.fundedStudents, 2);

    final row =
        CanteenStudentRow.fromJson((_owing.first as Map).cast<String, dynamic>());
    expect(row.owed, -row.balance);
    expect(row.guardianPhone, '0246300003');
  });

  testWidgets('canteen register shows every purse and its derived balance',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: CanteenScreen(client: _server(), role: AppRole.schoolAdmin),
    ));
    await _settle(tester);

    expect(find.text('Kojo Owusu'), findsOneWidget);
    expect(find.text('Akosua Boaduwaa'), findsOneWidget);
    expect(find.text('20 GHS'), findsOneWidget);
    expect(find.text('-30 GHS'), findsOneWidget);
    // An untouched purse owes the term fee; the register says so explicitly.
    expect(find.text('owing 30'), findsOneWidget);
    expect(find.text('Open a class'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('one purse shows the ledger and posts money to the server',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: CanteenAccountScreen(
        accountId: 'CAN-1',
        client: _server(writes: writes),
        role: AppRole.schoolAdmin,
      ),
    ));
    await _settle(tester);

    expect(find.text('20 GHS'), findsOneWidget);
    expect(find.text('Top-up'), findsOneWidget);
    expect(find.text('Term fee'), findsOneWidget);
    expect(find.text('+50'), findsOneWidget);
    expect(find.text('-30'), findsOneWidget);
    expect(tester.takeException(), isNull);

    await tester.tap(find.text('Top up'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).first, '25');
    await tester.tap(find.text('Top up').last);
    await _settle(tester);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/canteen/top-ups');
    final sent = writes.single['body'] as Map<String, dynamic>;
    expect(sent['accountId'], 'CAN-1');
    expect(sent['amount'], 25);
    expect(sent['method'], 'cash');
  });

  testWidgets('canteen analytics show collected, owing and the payment mix',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: CanteenAnalyticsScreen(
        client: _server(),
        role: AppRole.accountant,
      ),
    ));
    await _settle(tester);

    expect(find.text('Owing across the canteen'), findsOneWidget);
    expect(find.text('40 GHS'), findsWidgets);
    expect(find.text('JHS 2 A'), findsWidgets);
    expect(find.text('Mobile money'), findsOneWidget);
    expect(find.text('Cash'), findsOneWidget);
    expect(find.text('Akosua Boaduwaa'), findsOneWidget);
    expect(find.text('30 GHS'), findsWidgets);
    expect(tester.takeException(), isNull);
  });
}
