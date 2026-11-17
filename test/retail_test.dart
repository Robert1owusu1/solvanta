import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/retail.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/retail/retail_discounts_screen.dart';
import 'package:solvanta/features/retail/retail_pos_screen.dart';
import 'package:solvanta/features/retail/retail_till_screen.dart';

/// Retail POS parity (Phase 6c), client side. A sale sends products and
/// quantities only; the receipt, the basket offer and the till balance are the
/// server's figures.

const _products = [
  {
    'id': 'IPRD-1',
    'sku': 'EXB-1',
    'name': 'Exercise book',
    'categoryName': 'Stationery',
    'unit': 'book',
    'costPrice': 3,
    'salePrice': 5,
    'reorderLevel': 2,
    'active': true,
    'stock': 8,
    'stockValue': 24,
    'status': 'ok',
  },
];

const _sale = {
  'id': 'RTLS-1',
  'reference': 'T-1',
  'lines': [
    {
      'productId': 'IPRD-1',
      'productName': 'Exercise book',
      'quantity': 1,
      'unitPrice': 5,
      'discountPct': 0,
      'discount': 0,
      'total': 5,
      'stockAfterSale': 7,
    },
  ],
  'subtotal': 5,
  'lineDiscount': 0,
  'basketDiscount': 1,
  'discount': 1,
  'total': 4,
  'method': 'cash',
  'amountPaid': 5,
  'change': 1,
  'status': 'completed',
  'tillMovementId': 'RTIL-1',
  'soldBy': 'Head Teacher',
  'at': '2026-11-17 10:00',
};

const _promo = {
  'id': 'RDSC-1',
  'name': 'Launch week',
  'kind': 'percent',
  'value': 10,
  'minSubtotal': 0,
  'active': true,
  'startsAt': '',
  'endsAt': '',
};

const _till = {
  'balance': 4,
  'in': 4,
  'out': 0,
  'sales': 1,
  'revenue': 4,
  'byMethod': [
    {'method': 'cash', 'in': 4, 'out': 0, 'balance': 4},
  ],
  'entries': [
    {
      'id': 'RTIL-1',
      'saleId': 'RTLS-1',
      'direction': 'in',
      'method': 'cash',
      'amount': 4,
      'reference': 'RTLS-1',
      'recordedBy': 'Head Teacher',
      'at': '2026-11-17 10:00',
    },
  ],
};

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
        if (path == '/api/retail/sales') return json(_sale, 201);
        if (path == '/api/retail/discounts') return json(_promo);
        return json(const {'status': 'deleted'});
      }
      switch (path) {
        case '/api/inventory/products':
          return json(_products);
        case '/api/retail/sales':
          return json([_sale]);
        case '/api/retail/discounts':
          return json([_promo]);
        case '/api/retail/till':
          return json(_till);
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

  test('retail models carry the server totals and drawer fold', () {
    final sale = RetailSale.fromJson((_sale as Map).cast<String, dynamic>());
    expect(sale.subtotal, 5);
    expect(sale.basketDiscount, 1);
    expect(sale.discount, sale.lineDiscount + sale.basketDiscount);
    expect(sale.total, sale.subtotal - sale.discount);
    expect(sale.units, 1);
    expect(sale.methodLabel, 'Cash');
    expect(sale.tillMovementId, 'RTIL-1');

    final promo = RetailDiscount.fromJson((_promo as Map).cast<String, dynamic>());
    expect(promo.isPercent, isTrue);
    expect(promo.valueLabel, '10%');
    expect(promo.requirementLabel, 'Any basket');

    final till = RetailTill.fromJson((_till as Map).cast<String, dynamic>());
    expect(till.balance, till.totalIn - till.totalOut);
    expect(till.sales, 1);
    expect(till.byMethod.single.balance, 4);
    expect(till.entries.single.isIn, isTrue);
    expect(till.entries.single.signed, 4);
  });

  test('retail capabilities mirror the server allow-lists', () {
    for (final role in [
      AppRole.superAdmin,
      AppRole.schoolAdmin,
      AppRole.headteacher,
      AppRole.accountant,
    ]) {
      expect(role.canManageRetail, isTrue, reason: role.label);
      expect(role.canWriteRetail, isTrue, reason: role.label);
      expect(role.canViewRetailTill, isTrue, reason: role.label);
    }
    expect(AppRole.staff.canManageRetail, isFalse);
    expect(AppRole.staff.canWriteRetail, isTrue);
    expect(AppRole.staff.canViewRetailTill, isFalse);
    for (final role in [
      AppRole.teacher,
      AppRole.parent,
      AppRole.student,
      AppRole.contentEditor,
    ]) {
      expect(role.canManageRetail, isFalse, reason: role.label);
      expect(role.canWriteRetail, isFalse, reason: role.label);
      expect(role.canViewRetailTill, isFalse, reason: role.label);
    }
  });

  testWidgets('the counter sends products and quantities, not prices',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: RetailPosScreen(client: _server(writes: writes), role: AppRole.staff),
    ));
    await _settle(tester);

    expect(find.text('Retail POS'), findsOneWidget);
    expect(find.text('Exercise book'), findsOneWidget);
    expect(find.text('Take a shop payment'), findsOneWidget);

    await tester.tap(find.byIcon(Icons.add_circle_outline).first);
    await tester.pump();
    expect(find.textContaining('1 item(s)'), findsOneWidget);
    expect(find.textContaining('5 GHS before discounts'), findsWidgets);

    await tester.tap(find.text('Take payment'));
    await _settle(tester);
    await tester.pumpAndSettle();

    expect(find.text('Sale complete'), findsOneWidget);
    expect(find.text('Basket offer -1 GHS'), findsOneWidget);
    expect(find.text('Total 4 GHS'), findsOneWidget);
    expect(find.textContaining('Till entry RTIL-1'), findsOneWidget);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/retail/sales');
    final body = writes.single['body'] as Map<String, dynamic>;
    final lines = (body['lines'] as List).cast<Map<String, dynamic>>();
    expect(lines, hasLength(1));
    expect(lines.single, {'productId': 'IPRD-1', 'quantity': 1});
    expect(lines.single.containsKey('unitPrice'), isFalse);
    expect(tester.takeException(), isNull);
  });

  testWidgets('promotions list and save a basket offer', (tester) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: RetailDiscountsScreen(
        client: _server(writes: writes),
        role: AppRole.accountant,
      ),
    ));
    await _settle(tester);

    expect(find.text('Promotions'), findsOneWidget);
    expect(find.text('Launch week · 10%'), findsOneWidget);
    expect(find.textContaining('Any basket'), findsOneWidget);

    await tester.tap(find.text('Add promotion'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).at(0), 'Weekend offer');
    await tester.enterText(find.byType(TextField).at(1), '15');
    await tester.enterText(find.byType(TextField).at(2), '20');
    await tester.tap(find.text('Save'));
    await _settle(tester);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/retail/discounts');
    expect(writes.single['body'], {
      'name': 'Weekend offer',
      'kind': 'percent',
      'value': 15,
      'minSubtotal': 20,
    });
    expect(tester.takeException(), isNull);
  });

  testWidgets('the drawer shows the derived balance and its entries',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: RetailTillScreen(client: _server(), role: AppRole.accountant),
    ));
    await _settle(tester);

    expect(find.text('Till & Drawer'), findsOneWidget);
    expect(find.text('Balance in the drawer'), findsOneWidget);
    expect(find.text('4 GHS'), findsWidgets);
    expect(find.text('Cash'), findsWidgets);
    expect(find.textContaining('in 4 · out 0'), findsOneWidget);
    expect(find.textContaining('sale RTLS-1'), findsOneWidget);
    expect(find.text('+4'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
