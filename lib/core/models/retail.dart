/// Retail POS (EduMetrics parity, Phase 6c).
///
/// The counter sells from the same catalogue and stock ledger as the school
/// shop, but posts money as well: one sale moves the shelf and the till in a
/// single server write. A line's price and line discount come from the
/// catalogue; a basket promotion reduces the whole sale; the client sends
/// products and quantities only.
///
/// Money is whole GHS integers, matching fees, the canteen and inventory.
library;

import 'inventory.dart';

export 'inventory.dart' show InventorySaleLine;

/// A basket-level promotion (percent of the sale, or a flat cedi amount) that
/// applies once the subtotal reaches [minSubtotal].
class RetailDiscount {
  const RetailDiscount({
    required this.id,
    required this.name,
    required this.kind,
    required this.value,
    this.minSubtotal = 0,
    this.active = true,
    this.startsAt = '',
    this.endsAt = '',
  });

  final String id;
  final String name;
  final String kind; // percent | amount
  final int value;
  final int minSubtotal;
  final bool active;
  final String startsAt;
  final String endsAt;

  bool get isPercent => kind == 'percent';

  String get valueLabel => isPercent ? '$value%' : '$value GHS';

  String get requirementLabel => minSubtotal > 0
      ? 'Baskets of $minSubtotal GHS or more'
      : 'Any basket';

  String get windowLabel {
    if (startsAt.isEmpty && endsAt.isEmpty) return 'Always on';
    final from = startsAt.isEmpty ? 'now' : startsAt;
    final to = endsAt.isEmpty ? 'open' : endsAt;
    return '$from → $to';
  }

  factory RetailDiscount.fromJson(Map<String, dynamic> json) => RetailDiscount(
        id: (json['id'] ?? '') as String,
        name: (json['name'] ?? '') as String,
        kind: (json['kind'] ?? 'percent') as String,
        value: (json['value'] ?? 0) as int,
        minSubtotal: (json['minSubtotal'] ?? 0) as int,
        active: (json['active'] ?? true) as bool,
        startsAt: (json['startsAt'] ?? '') as String,
        endsAt: (json['endsAt'] ?? '') as String,
      );
}

class RetailSale {
  const RetailSale({
    required this.id,
    this.reference = '',
    this.note = '',
    this.customer = '',
    this.studentId = '',
    this.lines = const [],
    this.subtotal = 0,
    this.lineDiscount = 0,
    this.basketDiscount = 0,
    this.discount = 0,
    this.total = 0,
    this.method = 'cash',
    this.amountPaid = 0,
    this.change = 0,
    this.status = 'completed',
    this.tillMovementId = '',
    this.soldBy = '',
    this.at = '',
  });

  final String id;
  final String reference;
  final String note;
  final String customer;
  final String studentId;
  final List<InventorySaleLine> lines;
  final int subtotal;
  final int lineDiscount;
  final int basketDiscount;
  final int discount;
  final int total;
  final String method;
  final int amountPaid;
  final int change;
  final String status;
  final String tillMovementId;
  final String soldBy;
  final String at;

  int get units => lines.fold(0, (sum, line) => sum + line.quantity);

  String get methodLabel => switch (method) {
        'cash' => 'Cash',
        'momo' => 'Mobile money',
        'bank' => 'Bank transfer',
        _ => 'Other',
      };

  factory RetailSale.fromJson(Map<String, dynamic> json) => RetailSale(
        id: (json['id'] ?? '') as String,
        reference: (json['reference'] ?? '') as String,
        note: (json['note'] ?? '') as String,
        customer: (json['customer'] ?? '') as String,
        studentId: (json['studentId'] ?? '') as String,
        lines: ((json['lines'] ?? const []) as List)
            .map((v) =>
                InventorySaleLine.fromJson((v as Map).cast<String, dynamic>()))
            .toList(),
        subtotal: (json['subtotal'] ?? 0) as int,
        lineDiscount: (json['lineDiscount'] ?? 0) as int,
        basketDiscount: (json['basketDiscount'] ?? 0) as int,
        discount: (json['discount'] ?? 0) as int,
        total: (json['total'] ?? 0) as int,
        method: (json['method'] ?? 'cash') as String,
        amountPaid: (json['amountPaid'] ?? 0) as int,
        change: (json['change'] ?? 0) as int,
        status: (json['status'] ?? 'completed') as String,
        tillMovementId: (json['tillMovementId'] ?? '') as String,
        soldBy: (json['soldBy'] ?? '') as String,
        at: (json['at'] ?? '') as String,
      );
}

/// One append-only money movement in the shop's drawer.
class RetailTillMovement {
  const RetailTillMovement({
    required this.id,
    this.saleId = '',
    required this.direction,
    required this.method,
    required this.amount,
    this.reference = '',
    this.recordedBy = '',
    this.at = '',
  });

  final String id;
  final String saleId;
  final String direction; // in | out
  final String method;
  final int amount;
  final String reference;
  final String recordedBy;
  final String at;

  bool get isIn => direction == 'in';

  int get signed => isIn ? amount : -amount;

  String get methodLabel => switch (method) {
        'cash' => 'Cash',
        'momo' => 'Mobile money',
        'bank' => 'Bank transfer',
        _ => 'Other',
      };

  factory RetailTillMovement.fromJson(Map<String, dynamic> json) =>
      RetailTillMovement(
        id: (json['id'] ?? '') as String,
        saleId: (json['saleId'] ?? '') as String,
        direction: (json['direction'] ?? 'out') as String,
        method: (json['method'] ?? 'other') as String,
        amount: (json['amount'] ?? 0) as int,
        reference: (json['reference'] ?? '') as String,
        recordedBy: (json['recordedBy'] ?? '') as String,
        at: (json['at'] ?? '') as String,
      );
}

class RetailMethodTotal {
  const RetailMethodTotal({
    required this.method,
    this.totalIn = 0,
    this.totalOut = 0,
    this.balance = 0,
  });

  final String method;
  final int totalIn;
  final int totalOut;
  final int balance;

  // `in` is a Dart keyword, so the wire name is read explicitly.
  factory RetailMethodTotal.fromJson(Map<String, dynamic> json) =>
      RetailMethodTotal(
        method: (json['method'] ?? '') as String,
        totalIn: (json['in'] ?? 0) as int,
        totalOut: (json['out'] ?? 0) as int,
        balance: (json['balance'] ?? 0) as int,
      );
}

/// The drawer view: derived from the append-only till ledger and the sales it
/// settles, never stored.
class RetailTill {
  const RetailTill({
    this.balance = 0,
    this.totalIn = 0,
    this.totalOut = 0,
    this.sales = 0,
    this.revenue = 0,
    this.byMethod = const [],
    this.entries = const [],
  });

  final int balance;
  final int totalIn;
  final int totalOut;
  final int sales;
  final int revenue;
  final List<RetailMethodTotal> byMethod;
  final List<RetailTillMovement> entries;

  factory RetailTill.fromJson(Map<String, dynamic> json) => RetailTill(
        balance: (json['balance'] ?? 0) as int,
        totalIn: (json['in'] ?? 0) as int,
        totalOut: (json['out'] ?? 0) as int,
        sales: (json['sales'] ?? 0) as int,
        revenue: (json['revenue'] ?? 0) as int,
        byMethod: ((json['byMethod'] ?? const []) as List)
            .map((v) =>
                RetailMethodTotal.fromJson((v as Map).cast<String, dynamic>()))
            .toList(),
        entries: ((json['entries'] ?? const []) as List)
            .map((v) =>
                RetailTillMovement.fromJson((v as Map).cast<String, dynamic>()))
            .toList(),
      );
}
