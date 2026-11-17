import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/inventory.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/inventory/inventory_analytics_screen.dart';
import 'package:solvanta/features/inventory/inventory_product_screen.dart';
import 'package:solvanta/features/inventory/inventory_sale_screen.dart';
import 'package:solvanta/features/inventory/inventory_screen.dart';

/// Inventory parity (Phase 6b), client side. The shelf figure and a sale's
/// price are the server's; these tests pin that the screens render them and
/// never send a price of their own.

const _products = [
  {
    'id': 'IPRD-1',
    'sku': 'EXB-1',
    'name': 'Exercise book',
    'categoryId': 'ICAT-1',
    'categoryName': 'Stationery',
    'unit': 'book',
    'costPrice': 3,
    'salePrice': 5,
    'reorderLevel': 2,
    'active': true,
    'stock': 8,
    'stockValue': 24,
    'status': 'ok',
    'lastMoved': '2026-11-15 10:00',
  },
  {
    'id': 'IPRD-2',
    'sku': 'PEN-1',
    'name': 'Pen',
    'categoryId': 'ICAT-1',
    'categoryName': 'Stationery',
    'unit': 'pen',
    'costPrice': 1,
    'salePrice': 2,
    'reorderLevel': 0,
    'active': true,
    'stock': 0,
    'stockValue': 0,
    'status': 'out',
  },
];

const _categories = [
  {'id': 'ICAT-1', 'name': 'Stationery', 'description': '', 'active': true},
];

const _batches = [
  {
    'id': 'IBT-1',
    'productId': 'IPRD-1',
    'productName': 'Exercise book',
    'batchNo': 'B-1',
    'unitCost': 3,
    'receivedAt': '2026-11-01',
    'expiryDate': '',
    'note': '',
    'quantity': 8,
  },
];

const _movements = [
  {
    'id': 'IMV-1',
    'productId': 'IPRD-1',
    'direction': 'in',
    'quantity': 10,
    'reason': 'receipt',
    'reference': 'B-1',
    'note': 'Opening receipt',
    'recordedBy': 'Head Teacher',
    'at': '2026-11-01 09:00',
  },
  {
    'id': 'IMV-2',
    'productId': 'IPRD-1',
    'direction': 'out',
    'quantity': 2,
    'reason': 'sale',
    'reference': 'SAL-1',
    'note': '',
    'recordedBy': 'Head Teacher',
    'at': '2026-11-15 10:00',
  },
];

const _sale = {
  'id': 'SAL-1',
  'reference': '',
  'customer': '',
  'studentId': '',
  'lines': [
    {
      'productId': 'IPRD-1',
      'productName': 'Exercise book',
      'quantity': 2,
      'unitPrice': 5,
      'discountPct': 20,
      'discount': 2,
      'total': 8,
      'stockAfterSale': 6,
    },
  ],
  'subtotal': 10,
  'discount': 2,
  'total': 8,
  'method': 'cash',
  'amountPaid': 20,
  'change': 12,
  'status': 'completed',
  'soldBy': 'Head Teacher',
  'at': '2026-11-15 10:00',
};

const _overview = {
  'products': 2,
  'activeProducts': 2,
  'stockUnits': 8,
  'stockValue': 24,
  'lowStock': 0,
  'outOfStock': 1,
  'movements': 3,
  'sales': 1,
  'revenue': 8,
  'discounts': 2,
  'unitsSold': 2,
  'from': '2026-11-01',
  'to': '2026-11-17',
};

const _byCategory = [
  {
    'categoryId': 'ICAT-1',
    'categoryName': 'Stationery',
    'products': 2,
    'units': 8,
    'value': 24,
    'lowStock': 1,
  },
];

const _trends = [
  {'period': '2026-11-15', 'sales': 1, 'units': 2, 'revenue': 8, 'discount': 2},
];

const _top = [
  {
    'productId': 'IPRD-1',
    'productName': 'Exercise book',
    'units': 2,
    'revenue': 8,
    'discount': 2,
    'sales': 1,
    'stock': 8,
  },
];

/// A mock school server for the shop endpoints. Writes are captured verbatim
/// so a test can assert exactly what the client sent — in particular that a
/// sale carries no price.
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
        if (path == '/api/inventory/sales') return json(_sale, 201);
        if (path == '/api/inventory/batches') {
          return json({
            ...(_batches.first as Map<String, dynamic>),
            'quantity': 13,
          }, 201);
        }
        return json(_movements.first, 201);
      }
      switch (path) {
        case '/api/inventory/products':
          return json(_products);
        case '/api/inventory/products/IPRD-1':
          return json(_products.first);
        case '/api/inventory/categories':
          return json(_categories);
        case '/api/inventory/batches':
          return json(_batches);
        case '/api/inventory/movements':
          return json(_movements);
        case '/api/inventory/groups':
          return json(const []);
        case '/api/inventory/discounts':
          return json(const []);
        case '/api/inventory/sales':
          return json([_sale]);
        case '/api/inventory/reports/stock':
          return json(_products);
        case '/api/inventory/reports/low-stock':
          return json([_products.last]);
        case '/api/inventory-analytics/overview':
          return json(_overview);
        case '/api/inventory-analytics/by-category':
          return json(_byCategory);
        case '/api/inventory-analytics/sales-trends':
          return json(_trends);
        case '/api/inventory-analytics/top-products':
          return json(_top);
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

  test('inventory models carry the server-derived stock position', () {
    final book =
        InventoryProduct.fromJson((_products.first as Map).cast<String, dynamic>());
    expect(book.stock, 8);
    expect(book.stockValue, 24);
    expect(book.status, 'ok');
    expect(book.needsRestock, isFalse);

    final pen =
        InventoryProduct.fromJson((_products.last as Map).cast<String, dynamic>());
    expect(pen.outOfStock, isTrue);
    expect(pen.statusLabel, 'Out of stock');

    final receipt =
        InventoryMovement.fromJson((_movements.first as Map).cast<String, dynamic>());
    expect(receipt.signed, 10);
    expect(receipt.reasonLabel, 'Received');
    final saleOut =
        InventoryMovement.fromJson((_movements.last as Map).cast<String, dynamic>());
    expect(saleOut.signed, -2);

    final sale = InventorySale.fromJson((_sale as Map).cast<String, dynamic>());
    expect(sale.total, sale.subtotal - sale.discount);
    expect(sale.units, 2);
    expect(sale.lines.single.unitPrice, 5);
  });

  test('inventory capabilities mirror the server allow-lists', () {
    for (final role in [
      AppRole.superAdmin,
      AppRole.schoolAdmin,
      AppRole.headteacher,
      AppRole.accountant,
    ]) {
      expect(role.canManageInventory, isTrue, reason: role.label);
      expect(role.canWriteInventory, isTrue, reason: role.label);
      expect(role.canViewInventoryAnalytics, isTrue, reason: role.label);
    }
    expect(AppRole.staff.canManageInventory, isFalse);
    expect(AppRole.staff.canWriteInventory, isTrue);
    expect(AppRole.staff.canViewInventoryAnalytics, isFalse);
    for (final role in [
      AppRole.teacher,
      AppRole.parent,
      AppRole.student,
      AppRole.contentEditor,
    ]) {
      expect(role.canManageInventory, isFalse, reason: role.label);
      expect(role.canWriteInventory, isFalse, reason: role.label);
    }
  });

  testWidgets('catalogue shows the derived shelf value at 390px',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: InventoryScreen(client: _server(), role: AppRole.schoolAdmin),
    ));
    await _settle(tester);

    expect(find.text('Stock on the shelf'), findsOneWidget);
    expect(find.text('24 GHS'), findsOneWidget);
    expect(find.text('Exercise book'), findsOneWidget);
    expect(find.text('Pen'), findsOneWidget);
    expect(find.textContaining('8 in stock'), findsWidgets);
    expect(find.text('Out of stock'), findsOneWidget);
    expect(find.text('Add product'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('receiving stock posts one batch and reloads the shelf',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: InventoryProductScreen(
        productId: 'IPRD-1',
        client: _server(writes: writes),
        role: AppRole.staff,
      ),
    ));
    await _settle(tester);

    expect(find.text('8 book on hand'), findsOneWidget);
    expect(find.text('Received'), findsOneWidget);
    expect(find.text('Sold'), findsOneWidget);
    expect(find.text('B-1'), findsWidgets);

    await tester.tap(find.text('Receive stock'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).first, '5');
    await tester.tap(find.text('Receive'));
    await _settle(tester);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/inventory/batches');
    final sent = writes.single['body'] as Map<String, dynamic>;
    expect(sent['productId'], 'IPRD-1');
    expect(sent['quantity'], 5);
    expect(sent['unitCost'], 3);
    expect(tester.takeException(), isNull);
  });

  testWidgets('the counter sends products and quantities, not prices',
      (tester) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: InventorySaleScreen(
        client: _server(writes: writes),
        role: AppRole.staff,
      ),
    ));
    await _settle(tester);

    expect(find.text('New sale'), findsOneWidget);
    expect(find.textContaining('subtotal before discounts'), findsOneWidget);

    await tester.tap(find.byIcon(Icons.add_circle_outline).first);
    await tester.pump();
    expect(find.textContaining('1 item(s)'), findsOneWidget);
    expect(find.textContaining('5 GHS subtotal before discounts'),
        findsOneWidget);

    await tester.tap(find.text('Complete sale'));
    await _settle(tester);
    await tester.pumpAndSettle();

    expect(find.text('Sale complete'), findsOneWidget);
    // The receipt is the server's, including the discount the client did not
    // calculate.
    expect(find.text('Total 8 GHS'), findsOneWidget);
    expect(find.text('Discount -2 GHS'), findsOneWidget);

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/inventory/sales');
    final body = writes.single['body'] as Map<String, dynamic>;
    expect(body['method'], 'cash');
    final lines = (body['lines'] as List).cast<Map<String, dynamic>>();
    expect(lines, hasLength(1));
    expect(lines.single, {'productId': 'IPRD-1', 'quantity': 1});
    expect(lines.single.containsKey('unitPrice'), isFalse);
    expect(tester.takeException(), isNull);
  });

  testWidgets('analytics shows stock value, categories and best sellers',
      (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(MaterialApp(
      theme: AppTheme.light(),
      home: InventoryAnalyticsScreen(
        client: _server(),
        role: AppRole.accountant,
      ),
    ));
    await _settle(tester);

    expect(find.text('Stock on the shelf'), findsOneWidget);
    expect(find.text('24 GHS'), findsWidgets);
    expect(find.text('Revenue'), findsOneWidget);
    expect(find.text('Best sellers'), findsOneWidget);
    expect(find.text('Stationery'), findsOneWidget);
    expect(find.text('2026-11-15'), findsOneWidget);
    expect(find.text('Exercise book'), findsWidgets);
    expect(tester.takeException(), isNull);
  });
}
