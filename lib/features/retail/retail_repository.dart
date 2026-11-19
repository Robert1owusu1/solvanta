import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/retail.dart';

/// Server-only access to the shop counter (EduMetrics parity, Phase 6c).
///
/// Every write passes `offlineQueue: false`: a retail sale moves stock and
/// money together, and replaying a queued sale could take the goods and the
/// cash twice. The screens say "connect to the school server" instead.
///
/// A sale sends products and quantities only. The API prices each line from
/// the catalogue, applies the best live basket promotion and returns the
/// receipt it wrote.
class RetailRepository {
  RetailRepository({ApiClient? client}) : _api = client ?? ApiClient();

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

  /// The shared catalogue the counter sells from. Prices and stock are the
  /// server's Phase 6b figures; the counter only needs name, price and shelf.
  Future<List<InventoryProduct>> products({String active = 'true'}) async => [
        for (final r in _rows(await _api.get(
            '/api/inventory/products${_query({'active': active})}')))
          InventoryProduct.fromJson(r),
      ];

  // --- Promotions ---------------------------------------------------------

  Future<List<RetailDiscount>> discounts({String active = ''}) async => [
        for (final r in _rows(await _api
            .get('/api/retail/discounts${_query({'active': active})}')))
          RetailDiscount.fromJson(r),
      ];

  Future<RetailDiscount> saveDiscount({
    String id = '',
    required String name,
    required String kind,
    required int value,
    int minSubtotal = 0,
    bool? active,
    String startsAt = '',
    String endsAt = '',
  }) async =>
      RetailDiscount.fromJson(_map(await _write(
        id.isEmpty ? 'POST' : 'PUT',
        id.isEmpty ? '/api/retail/discounts' : '/api/retail/discounts/$id',
        {
          if (id.isNotEmpty) 'id': id,
          'name': name,
          'kind': kind,
          'value': value,
          'minSubtotal': minSubtotal,
          'active': ?active,
          if (startsAt.isNotEmpty) 'startsAt': startsAt,
          if (endsAt.isNotEmpty) 'endsAt': endsAt,
        },
      )));

  Future<void> deleteDiscount(String id) =>
      _write('DELETE', '/api/retail/discounts/$id');

  // --- Sales --------------------------------------------------------------

  Future<List<RetailSale>> sales({
    String studentId = '',
    String method = '',
    String from = '',
    String to = '',
  }) async =>
      [
        for (final r in _rows(await _api.get(
            '/api/retail/sales${_query({'studentId': studentId, 'method': method, 'from': from, 'to': to})}')))
          RetailSale.fromJson(r),
      ];

  Future<RetailSale> sale(String id) async =>
      RetailSale.fromJson(_map(await _api.get('/api/retail/sales/$id')));

  /// Posts one counter sale. [lines] carry a product and a quantity only; the
  /// server computes the price, the line discount and the basket promotion.
  Future<RetailSale> sell({
    String? id,
    String reference = '',
    String note = '',
    String customer = '',
    String studentId = '',
    String method = 'cash',
    int amountPaid = 0,
    required List<({String productId, int quantity})> lines,
  }) async =>
      RetailSale.fromJson(_map(await _write('POST', '/api/retail/sales', {
        if (id != null && id.isNotEmpty) 'id': id,
        if (reference.isNotEmpty) 'reference': reference,
        if (note.isNotEmpty) 'note': note,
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

  // --- Drawer -------------------------------------------------------------

  Future<RetailTill> till() async =>
      RetailTill.fromJson(_map(await _api.get('/api/retail/till')));
}
