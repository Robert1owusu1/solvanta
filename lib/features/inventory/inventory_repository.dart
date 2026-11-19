import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';

/// Server-only access to the school shop (EduMetrics parity, Phase 6b).
///
/// Every write passes `offlineQueue: false`: stock and money are shared school
/// records, and replaying a stale sale or receipt from a queue could take the
/// goods twice. The screens say "connect to the school server" instead.
///
/// A sale sends products and quantities only. The API prices each line from
/// the catalogue and applies the best active discount, so this client never
/// invents a price.
class InventoryRepository {
  InventoryRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  Map<String, dynamic> _map(Object? value) =>
      (value as Map).cast<String, dynamic>();

  List<Map<String, dynamic>> _rows(Object? value) => [
        for (final r in (value as List? ?? const []))
          (r as Map).cast<String, dynamic>(),
      ];

  String _query(Map<String, String> parts) {
    final q = [
      for (final e in parts.entries)
        if (e.value.isNotEmpty)
          '${e.key}=${Uri.encodeQueryComponent(e.value)}',
    ];
    return q.isEmpty ? '' : '?${q.join('&')}';
  }

  // --- Categories ---------------------------------------------------------

  Future<List<InventoryCategory>> categories({String active = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/inventory/categories${_query({'active': active})}')))
          InventoryCategory.fromJson(r),
      ];

  Future<InventoryCategory> saveCategory({
    String id = '',
    required String name,
    String description = '',
    bool? active,
  }) async =>
      InventoryCategory.fromJson(_map(await _write(
        id.isEmpty ? 'POST' : 'PUT',
        id.isEmpty ? '/api/inventory/categories' : '/api/inventory/categories/$id',
        {
          if (id.isNotEmpty) 'id': id,
          'name': name,
          'description': description,
          'active': ?active,
        },
      )));

  Future<void> deleteCategory(String id) =>
      _write('DELETE', '/api/inventory/categories/$id');

  // --- Products -----------------------------------------------------------

  Future<List<InventoryProduct>> products({
    String categoryId = '',
    String q = '',
    String status = '',
    String active = '',
  }) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/inventory/products${_query({'categoryId': categoryId, 'q': q, 'status': status, 'active': active})}')))
          InventoryProduct.fromJson(r),
      ];

  Future<InventoryProduct> product(String id) async =>
      InventoryProduct.fromJson(_map(await _api.get('/api/inventory/products/$id')));

  Future<InventoryProduct> saveProduct({
    String id = '',
    required String name,
    String sku = '',
    String categoryId = '',
    String unit = '',
    int costPrice = 0,
    int salePrice = 0,
    int reorderLevel = 0,
    bool? active,
  }) async =>
      InventoryProduct.fromJson(_map(await _write(
        id.isEmpty ? 'POST' : 'PUT',
        id.isEmpty ? '/api/inventory/products' : '/api/inventory/products/$id',
        {
          if (id.isNotEmpty) 'id': id,
          'name': name,
          if (sku.isNotEmpty) 'sku': sku,
          if (categoryId.isNotEmpty) 'categoryId': categoryId,
          if (unit.isNotEmpty) 'unit': unit,
          'costPrice': costPrice,
          'salePrice': salePrice,
          'reorderLevel': reorderLevel,
          'active': ?active,
        },
      )));

  Future<void> deleteProduct(String id) =>
      _write('DELETE', '/api/inventory/products/$id');

  // --- Batches & movements ------------------------------------------------

  Future<List<InventoryBatch>> batches({String productId = ''}) async => [
        for (final r in _rows(await _api.get(
            '/api/inventory/batches${_query({'productId': productId})}')))
          InventoryBatch.fromJson(r),
      ];

  /// Receives a lot: the batch and its opening stock-in are one server write.
  Future<InventoryBatch> receive({
    required String productId,
    required int quantity,
    int unitCost = 0,
    String batchNo = '',
    String receivedAt = '',
    String expiryDate = '',
    String note = '',
  }) async =>
      InventoryBatch.fromJson(_map(await _write('POST', '/api/inventory/batches', {
        'productId': productId,
        'quantity': quantity,
        'unitCost': unitCost,
        if (batchNo.isNotEmpty) 'batchNo': batchNo,
        if (receivedAt.isNotEmpty) 'receivedAt': receivedAt,
        if (expiryDate.isNotEmpty) 'expiryDate': expiryDate,
        if (note.isNotEmpty) 'note': note,
      })));

  Future<List<InventoryMovement>> movements({
    String productId = '',
    String batchId = '',
    String reason = '',
    String from = '',
    String to = '',
  }) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/inventory/movements${_query({'productId': productId, 'batchId': batchId, 'reason': reason, 'from': from, 'to': to})}')))
          InventoryMovement.fromJson(r),
      ];

  Future<InventoryMovement> recordMovement({
    required String productId,
    required String reason,
    required int quantity,
    String direction = '',
    String batchId = '',
    String reference = '',
    String note = '',
  }) async =>
      InventoryMovement.fromJson(_map(await _write('POST', '/api/inventory/movements', {
        'productId': productId,
        'reason': reason,
        'quantity': quantity,
        if (direction.isNotEmpty) 'direction': direction,
        if (batchId.isNotEmpty) 'batchId': batchId,
        if (reference.isNotEmpty) 'reference': reference,
        if (note.isNotEmpty) 'note': note,
      })));

  // --- Groups & discounts -------------------------------------------------

  Future<List<InventoryGroup>> groups() async => [
        for (final r in _rows(await _api.get('/api/inventory/groups')))
          InventoryGroup.fromJson(r),
      ];

  Future<InventoryGroup> saveGroup({
    String id = '',
    required String name,
    List<String> productIds = const [],
    int discountPct = 0,
    bool? active,
  }) async =>
      InventoryGroup.fromJson(_map(await _write(
        id.isEmpty ? 'POST' : 'PUT',
        id.isEmpty ? '/api/inventory/groups' : '/api/inventory/groups/$id',
        {
          if (id.isNotEmpty) 'id': id,
          'name': name,
          'productIds': productIds,
          'discountPct': discountPct,
          'active': ?active,
        },
      )));

  Future<void> deleteGroup(String id) =>
      _write('DELETE', '/api/inventory/groups/$id');

  Future<List<InventoryDiscount>> discounts({String active = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/inventory/discounts${_query({'active': active})}')))
          InventoryDiscount.fromJson(r),
      ];

  Future<InventoryDiscount> saveDiscount({
    String id = '',
    required String name,
    required String scope,
    required String targetId,
    required int percent,
    bool? active,
    String startsAt = '',
    String endsAt = '',
  }) async =>
      InventoryDiscount.fromJson(_map(await _write(
        id.isEmpty ? 'POST' : 'PUT',
        id.isEmpty ? '/api/inventory/discounts' : '/api/inventory/discounts/$id',
        {
          if (id.isNotEmpty) 'id': id,
          'name': name,
          'scope': scope,
          'targetId': targetId,
          'percent': percent,
          'active': ?active,
          if (startsAt.isNotEmpty) 'startsAt': startsAt,
          if (endsAt.isNotEmpty) 'endsAt': endsAt,
        },
      )));

  Future<void> deleteDiscount(String id) =>
      _write('DELETE', '/api/inventory/discounts/$id');

  // --- Sales --------------------------------------------------------------

  Future<List<InventorySale>> sales({
    String studentId = '',
    String from = '',
    String to = '',
  }) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/inventory/sales${_query({'studentId': studentId, 'from': from, 'to': to})}')))
          InventorySale.fromJson(r),
      ];

  Future<InventorySale> sale(String id) async =>
      InventorySale.fromJson(_map(await _api.get('/api/inventory/sales/$id')));

  /// Posts one counter sale. [lines] carry a product and a quantity only; the
  /// server computes the price and discount.
  Future<InventorySale> sell({
    String? id,
    String reference = '',
    String customer = '',
    String studentId = '',
    String method = 'cash',
    int amountPaid = 0,
    required List<({String productId, int quantity})> lines,
  }) async =>
      InventorySale.fromJson(_map(await _write('POST', '/api/inventory/sales', {
        if (id != null && id.isNotEmpty) 'id': id,
        if (reference.isNotEmpty) 'reference': reference,
        if (customer.isNotEmpty) 'customer': customer,
        if (studentId.isNotEmpty) 'studentId': studentId,
        'method': method,
        'amountPaid': amountPaid,
        'lines': [
          for (final line in lines)
            {
              'productId': line.productId,
              'quantity': line.quantity,
            },
        ],
      })));

  // --- Reports & analytics ------------------------------------------------

  Future<List<InventoryStockRow>> stockReport() async => [
        for (final r in _rows(await _api.get('/api/inventory/reports/stock')))
          InventoryStockRow.fromJson(r),
      ];

  Future<List<InventoryStockRow>> lowStockReport() async => [
        for (final r in _rows(await _api.get('/api/inventory/reports/low-stock')))
          InventoryStockRow.fromJson(r),
      ];

  Future<InventoryOverview> overview({String from = '', String to = ''}) async =>
      InventoryOverview.fromJson(_map(await _api.get(
          '/api/inventory-analytics/overview${_query({'from': from, 'to': to})}')));

  Future<List<InventoryCategoryRow>> byCategory(
          {String from = '', String to = ''}) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/inventory-analytics/by-category${_query({'from': from, 'to': to})}')))
          InventoryCategoryRow.fromJson(r),
      ];

  Future<List<InventoryTrendPoint>> salesTrends(
          {String from = '', String to = ''}) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/inventory-analytics/sales-trends${_query({'from': from, 'to': to})}')))
          InventoryTrendPoint.fromJson(r),
      ];

  Future<List<InventoryProductRow>> topProducts(
          {String from = '', String to = ''}) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/inventory-analytics/top-products${_query({'from': from, 'to': to})}')))
          InventoryProductRow.fromJson(r),
      ];
}
