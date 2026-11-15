import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/fees/bulk_invoices_screen.dart';
import 'package:solvanta/features/fees/fee_admin_repository.dart';
import 'package:solvanta/features/fees/fee_analytics_screen.dart';
import 'package:solvanta/features/fees/fee_models.dart';
import 'package:solvanta/features/fees/fee_types_screen.dart';

/// Finance parity (Phase 2), client side: the fee catalogue, bulk invoices,
/// bulk structures and the analytics screens all talk to the school server and
/// never queue a money write. These tests pin the JSON contract each screen
/// reads and the payload each write sends.

const _term = {
  'year': '2026/2027',
  'name': 'Term 1',
  'start': '2026-09-07',
  'end': '2026-12-18',
  'nextStart': '',
};

const _classes = [
  {'id': 'JHS2A', 'name': 'JHS 2', 'stream': 'A'},
  {'id': 'JHS1A', 'name': 'JHS 1', 'stream': 'A'},
];

const _types = [
  {
    'id': 'FEE-TUITION',
    'name': 'Tuition',
    'defaultAmount': 1550,
    'appliesTo': 'class',
    'classId': 'JHS2A',
    'active': true,
  },
  {
    'id': 'FEE-PTA',
    'name': 'PTA levy',
    'defaultAmount': 200,
    'appliesTo': 'all',
    'active': true,
  },
];

const _structures = [
  {
    'id': 'FS-TUITION-JHS2A',
    'name': 'Tuition — JHS2A',
    'classId': 'JHS2A',
    'amount': 1550,
    'term': 'Term 1 · 2026/2027',
    'dueDate': '2026-10-07',
    'feeTypeId': 'FEE-TUITION',
    'active': true,
  },
];

const _invoices = [
  {
    'id': 'INV-1',
    'studentId': 'STU-001',
    'issueDate': '2026-09-07',
    'dueDate': '2026-10-07',
    'term': 'Term 1 · 2026/2027',
    'lineItems': [
      {'feeTypeId': 'FEE-TUITION', 'name': 'Tuition', 'amount': 1550},
      {'feeTypeId': 'FEE-PTA', 'name': 'PTA levy', 'amount': 200},
    ],
    'amountPaid': 500,
    'status': 'partial',
  },
  {
    'id': 'INV-2',
    'studentId': 'STU-002',
    'issueDate': '2026-09-07',
    'dueDate': '2026-10-07',
    'term': 'Term 1 · 2026/2027',
    'lineItems': [
      {'feeTypeId': 'FEE-TUITION', 'name': 'Tuition', 'amount': 1550},
    ],
    'amountPaid': 0,
    'status': 'due',
  },
];

const _overview = {
  'billed': 2000,
  'collected': 500,
  'outstanding': 1500,
  'overdueCount': 0,
  'overdueAmount': 0,
  'invoiceCount': 2,
  'studentCount': 2,
  'paidCount': 0,
  'partialCount': 1,
  'dueCount': 1,
  'collectionRate': 25,
  'term': 'Term 1 · 2026/2027',
  'generatedAt': '2026-11-15 10:00',
};

const _byClass = [
  {
    'classId': 'JHS2A',
    'className': 'JHS 2 A',
    'stream': 'A',
    'students': 2,
    'invoices': 2,
    'billed': 2000,
    'collected': 500,
    'outstanding': 1500,
    'overdueCount': 0,
  },
];

const _byType = [
  {
    'feeTypeId': 'FEE-TUITION',
    'name': 'Tuition',
    'lineCount': 2,
    'billed': 1550,
    'collected': 388,
    'outstanding': 1162,
  },
];

const _debtors = [
  {
    'studentId': 'STU-001',
    'studentName': 'Kojo Owusu',
    'classId': 'JHS2A',
    'className': 'JHS 2 A',
    'invoices': 1,
    'billed': 2000,
    'collected': 500,
    'outstanding': 1500,
    'oldestDueDate': '2026-10-07',
    'daysOverdue': 10,
    'ageing': '1-30',
  },
];

const _trends = {
  'months': [
    {'month': '2026-09', 'collected': 500, 'payments': 1},
  ],
  'methods': [
    {'method': 'cash', 'collected': 500, 'payments': 1},
  ],
  'total': 500,
  'term': 'Term 1 · 2026/2027',
};

/// A mock school server for the finance endpoints. Captures writes so a test
/// can assert exactly what the client sent.
ApiClient _server({
  List<Map<String, dynamic>>? writes,
  Map<String, dynamic>? report,
}) {
  final log = writes ?? <Map<String, dynamic>>[];
  // Term labels contain “·” and fee names an em dash: answer with real UTF-8
  // so the client decodes exactly what the Go server would send.
  http.Response json(Object? body, [int status = 200]) =>
      http.Response.bytes(utf8.encode(jsonEncode(body)), status,
          headers: const {'content-type': 'application/json; charset=utf-8'});
  return ApiClient(
    baseUrl: 'http://api.test',
    client: MockClient((req) async {
      Object? body;
      final path = req.url.path;
      if (req.method != 'GET') {
        log.add({
          'method': req.method,
          'path': path,
          'body': req.body.isEmpty ? null : jsonDecode(req.body),
        });
        return json(report ?? const {'ok': true});
      }
      switch (path) {
        case '/api/school/term':
          body = _term;
        case '/api/school/classes':
          body = _classes;
        case '/api/fees/types':
          body = _types;
        case '/api/fees/structures':
          body = _structures;
        case '/api/invoices':
          body = _invoices;
        case '/api/fees-analytics/overview':
          body = _overview;
        case '/api/fees-analytics/by-class':
          body = _byClass;
        case '/api/fees-analytics/by-fee-type':
          body = _byType;
        case '/api/fees-analytics/outstanding-balances':
          body = _debtors;
        case '/api/fees-analytics/payment-trends':
          body = _trends;
        default:
          return json(const {'error': 'not found'}, 404);
      }
      return json(body);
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

  test('fee models round-trip the Phase 2 JSON contract', () {
    final type = FeeType.fromJson(
        (_types.first as Map).cast<String, dynamic>());
    expect(type.name, 'Tuition');
    expect(type.defaultAmount, 1550);
    expect(type.appliesTo, FeeType.appliesClass);
    expect(type.scopeLabel, 'Class JHS2A');
    expect(type.active, isTrue);

    final structure = FeeStructure.fromJson(
        (_structures.first as Map).cast<String, dynamic>());
    expect(structure.feeTypeId, 'FEE-TUITION');
    expect(structure.active, isTrue);
    expect(structure.toJson()['feeTypeId'], 'FEE-TUITION');

    final invoice =
        Invoice.fromJson((_invoices.first as Map).cast<String, dynamic>());
    expect(invoice.total, 1750);
    expect(invoice.balance, 1250);
    expect(invoice.voided, isFalse);

    final voided = Invoice.fromJson({
      ...(_invoices.first as Map).cast<String, dynamic>(),
      'voided': true,
      'voidReason': 'Duplicate term run',
      'voidedAt': '2026-11-15 10:00',
    });
    expect(voided.voided, isTrue);
    expect(voided.balance, 0);
    expect(voided.voidReason, 'Duplicate term run');
    expect(voided.toJson()['voided'], isTrue);

    final report = BulkReport.fromJson({
      'results': [
        {'studentId': 'STU-001', 'status': 'created', 'amount': 1750},
        {'studentId': 'STU-002', 'status': 'skipped', 'message': 'Already billed'},
      ],
      'created': 1,
      'skipped': 1,
      'failed': 0,
      'dryRun': true,
    });
    expect(report.created, 1);
    expect(report.skipped, 1);
    expect(report.dryRun, isTrue);
    expect(report.results.last.message, 'Already billed');

    final trends = FeePaymentTrends.fromJson(
        (_trends as Map).cast<String, dynamic>());
    expect(trends.total, 500);
    expect(trends.months.single.month, '2026-09');
    expect(trends.methods.single.label, 'Cash');
  });

  test('bulk structures and bulk voids send the server contract', () async {
    final writes = <Map<String, dynamic>>[];
    final repo = FeeAdminRepository(
      client: _server(
        writes: writes,
        report: const {
          'results': [],
          'created': 2,
          'skipped': 0,
          'failed': 0,
          'dryRun': false,
        },
      ),
    );

    final rows = [
      const FeeStructure(
        id: '',
        name: 'Tuition',
        classId: FeeStructure.allClasses,
        amount: 1550,
        term: 'Term 1 · 2026/2027',
        dueDate: '2026-10-07',
        feeTypeId: 'FEE-TUITION',
      ),
      const FeeStructure(
        id: '',
        name: 'PTA levy',
        classId: FeeStructure.allClasses,
        amount: 200,
        term: 'Term 1 · 2026/2027',
        dueDate: '2026-10-07',
        feeTypeId: 'FEE-PTA',
      ),
    ];
    final structureReport = await repo.bulkStructures(rows);
    expect(structureReport.created, 2);
    final structureWrite = writes.single;
    expect(structureWrite['path'], '/api/fees/structures/bulk');
    final sent = structureWrite['body'] as Map<String, dynamic>;
    expect((sent['structures'] as List), hasLength(2));
    expect((sent['structures'] as List).first, isNot(contains('id')));

    writes.clear();
    final voidReport =
        await repo.voidInvoices(['INV-1', 'INV-2'], reason: 'Duplicate run');
    expect(voidReport.created, 2);
    final voidWrite = writes.single;
    expect(voidWrite['path'], '/api/fees/invoices/bulk-void');
    expect(voidWrite['body'], {
      'invoiceIds': ['INV-1', 'INV-2'],
      'reason': 'Duplicate run',
    });
  });

  testWidgets('fee catalogue lists types and creates one at 390px',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    final api = _server(writes: writes);
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
        MaterialApp(theme: AppTheme.light(), home: FeeTypesScreen(client: api)));
    await _settle(tester);

    expect(find.text('Tuition'), findsWidgets);
    expect(find.textContaining('GHS 1,550'), findsWidgets);
    expect(tester.takeException(), isNull);

    await tester.tap(find.text('Add fee type'));
    await tester.pumpAndSettle();
    final fields = find.byType(TextField);
    expect(fields, findsAtLeastNWidgets(2));
    await tester.enterText(fields.at(0), 'Boarding fee');
    await tester.enterText(fields.at(1), '900');
    await tester.tap(find.text('Add'));
    await _settle(tester);

    expect(writes, hasLength(1));
    final sent = writes.single['body'] as Map<String, dynamic>;
    expect(writes.single['path'], '/api/fees/types');
    expect(sent['name'], 'Boarding fee');
    expect(sent['defaultAmount'], 900);
    expect(sent['active'], isTrue);
    expect(sent['appliesTo'], FeeType.appliesAll);

    // Rules tab shows the published term structures too.
    await tester.tap(find.text('Structures'));
    await _settle(tester);
    expect(find.text('Tuition — JHS2A'), findsOneWidget);
    expect(find.text('Bulk publish'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('bulk invoice generation previews the class run at 390px',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    final api = _server(
      writes: writes,
      report: const {
        'results': [
          {'studentId': 'STU-001', 'classId': 'JHS2A', 'status': 'created', 'amount': 1750},
          {'studentId': 'STU-002', 'classId': 'JHS2A', 'status': 'created', 'amount': 1750},
        ],
        'created': 2,
        'skipped': 0,
        'failed': 0,
        'dryRun': true,
      },
    );
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
        theme: AppTheme.light(), home: BulkInvoicesScreen(client: api)));
    await _settle(tester);
    expect(tester.takeException(), isNull);

    await tester.tap(find.byType(DropdownButtonFormField<String>));
    await tester.pumpAndSettle();
    await tester.tap(find.text('JHS 2A · JHS2A').last);
    await _settle(tester);

    await tester.tap(find.textContaining('Tuition · GHS 1,550'));
    await _settle(tester);
    await tester.tap(find.text('Preview'));
    await _settle(tester);

    expect(writes, hasLength(1));
    final sent = writes.single['body'] as Map<String, dynamic>;
    expect(writes.single['path'], '/api/fees/invoices/bulk-generate');
    expect(sent['classId'], 'JHS2A');
    expect(sent['feeTypeIds'], ['FEE-TUITION']);
    expect(sent['dryRun'], isTrue);
    expect(sent['term'], 'Term 1 · 2026/2027');
    expect(find.text('2 created · 0 skipped · 0 failed'), findsOneWidget);
    await tester.drag(find.byType(ListView).first, const Offset(0, -600));
    await tester.pump();
    expect(find.textContaining('STU-001'), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('voiding asks for a reason and posts the selection',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    final api = _server(
      writes: writes,
      report: const {
        'results': [
          {'invoiceId': 'INV-2', 'studentId': 'STU-002', 'status': 'voided', 'amount': 1550},
        ],
        'created': 0,
        'skipped': 1,
        'failed': 0,
        'dryRun': false,
      },
    );
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
        theme: AppTheme.light(), home: BulkInvoicesScreen(client: api)));
    await _settle(tester);
    await tester.tap(find.text('Void'));
    await _settle(tester);

    // INV-1 has money recorded, so only INV-2 can be chosen.
    final boxes = find.byType(CheckboxListTile);
    expect(boxes, findsNWidgets(2));
    expect(tester.widget<CheckboxListTile>(boxes.first).onChanged, isNull);
    await tester.tap(boxes.last);
    await _settle(tester);

    await tester.enterText(
        find.widgetWithText(TextField, 'Reason (required)'), 'Duplicate run');
    await tester.tap(find.text('Void selected (1)'));
    await _settle(tester);
    await tester.tap(find.widgetWithText(FilledButton, 'Void'));
    await _settle(tester);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/fees/invoices/bulk-void');
    expect(writes.single['body'], {
      'invoiceIds': ['INV-2'],
      'reason': 'Duplicate run',
    });
    expect(tester.takeException(), isNull);
  });

  testWidgets('analytics shows collected, class, type, debtor and trend',
      (tester) async {
    final api = _server();
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
        theme: AppTheme.light(), home: FeeAnalyticsScreen(client: api)));
    await _settle(tester);
    expect(tester.takeException(), isNull);

    expect(find.byType(DropdownButtonFormField<String>), findsOneWidget);
    expect(find.text('Term 1 · 2026/2027'), findsOneWidget);
    expect(find.text('GHS 2,000'), findsWidgets); // billed
    expect(find.text('GHS 500'), findsWidgets); // collected
    expect(find.text('GHS 1,500'), findsWidgets); // outstanding
    expect(find.text('25% of billed'), findsOneWidget);
    expect(find.text('JHS 2 A'), findsWidgets);
    expect(find.text('Tuition'), findsWidgets);

    // Debtors and the trend chart sit below the overview on a phone.
    await tester.drag(find.byType(ListView).first, const Offset(0, -900));
    await tester.pump();
    expect(find.textContaining('Kojo Owusu'), findsOneWidget);
    expect(find.text('1-30'), findsOneWidget);
    expect(find.text('2026-09'), findsOneWidget);
    expect(find.text('Cash'), findsOneWidget);
  });
}
