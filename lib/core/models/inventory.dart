/// Inventory (EduMetrics parity, Phase 6b).
///
/// Stock is never a number stored on a product: it is the fold of append-only
/// movements. The server derives `stock`, `stockValue`, `status` and a batch's
/// `quantity` on every read, and this client shows exactly those figures. A
/// sale's unit price and discount are the server's too — the counter sends a
/// product and a quantity, never a price.
///
/// Money is whole GHS integers, matching fees and the canteen.
library;

class InventoryCategory {
  const InventoryCategory({
    required this.id,
    required this.name,
    this.description = '',
    this.active = true,
  });

  final String id;
  final String name;
  final String description;
  final bool active;

  factory InventoryCategory.fromJson(Map<String, dynamic> json) =>
      InventoryCategory(
        id: (json['id'] ?? '') as String,
        name: (json['name'] ?? '') as String,
        description: (json['description'] ?? '') as String,
        active: (json['active'] ?? true) as bool,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'description': description,
        'active': active,
      };
}

class InventoryProduct {
  const InventoryProduct({
    required this.id,
    required this.name,
    this.sku = '',
    this.categoryId = '',
    this.categoryName = '',
    this.unit = '',
    this.costPrice = 0,
    this.salePrice = 0,
    this.reorderLevel = 0,
    this.active = true,
    this.stock = 0,
    this.stockValue = 0,
    this.status = 'out',
    this.lastMoved = '',
  });

  final String id;
  final String name;
  final String sku;
  final String categoryId;
  final String categoryName;
  final String unit;
  final int costPrice;
  final int salePrice;
  final int reorderLevel;
  final bool active;

  /// Derived by the server from the movement fold (read-only here).
  final int stock;
  final int stockValue;
  final String status; // ok | low | out
  final String lastMoved;

  bool get outOfStock => status == 'out' || stock <= 0;
  bool get lowStock => status == 'low';
  bool get needsRestock => outOfStock || lowStock;

  String get statusLabel => outOfStock
      ? 'Out of stock'
      : lowStock
          ? 'Low stock'
          : 'In stock';

  factory InventoryProduct.fromJson(Map<String, dynamic> json) =>
      InventoryProduct(
        id: (json['id'] ?? '') as String,
        name: (json['name'] ?? '') as String,
        sku: (json['sku'] ?? '') as String,
        categoryId: (json['categoryId'] ?? '') as String,
        categoryName: (json['categoryName'] ?? '') as String,
        unit: (json['unit'] ?? '') as String,
        costPrice: (json['costPrice'] ?? 0) as int,
        salePrice: (json['salePrice'] ?? 0) as int,
        reorderLevel: (json['reorderLevel'] ?? 0) as int,
        active: (json['active'] ?? true) as bool,
        stock: (json['stock'] ?? 0) as int,
        stockValue: (json['stockValue'] ?? 0) as int,
        status: (json['status'] ?? 'out') as String,
        lastMoved: (json['lastMoved'] ?? '') as String,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        if (sku.isNotEmpty) 'sku': sku,
        if (categoryId.isNotEmpty) 'categoryId': categoryId,
        if (unit.isNotEmpty) 'unit': unit,
        'costPrice': costPrice,
        'salePrice': salePrice,
        'reorderLevel': reorderLevel,
        'active': active,
      };
}

class InventoryBatch {
  const InventoryBatch({
    required this.id,
    required this.productId,
    this.productName = '',
    this.batchNo = '',
    this.unitCost = 0,
    this.receivedAt = '',
    this.expiryDate = '',
    this.note = '',
    this.quantity = 0,
  });

  final String id;
  final String productId;
  final String productName;
  final String batchNo;
  final int unitCost;
  final String receivedAt;
  final String expiryDate;
  final String note;

  /// Derived from the batch's movements.
  final int quantity;

  factory InventoryBatch.fromJson(Map<String, dynamic> json) => InventoryBatch(
        id: (json['id'] ?? '') as String,
        productId: (json['productId'] ?? '') as String,
        productName: (json['productName'] ?? '') as String,
        batchNo: (json['batchNo'] ?? '') as String,
        unitCost: (json['unitCost'] ?? 0) as int,
        receivedAt: (json['receivedAt'] ?? '') as String,
        expiryDate: (json['expiryDate'] ?? '') as String,
        note: (json['note'] ?? '') as String,
        quantity: (json['quantity'] ?? 0) as int,
      );
}

class InventoryMovement {
  const InventoryMovement({
    required this.id,
    required this.productId,
    this.batchId = '',
    required this.direction,
    required this.quantity,
    required this.reason,
    this.reference = '',
    this.note = '',
    this.recordedBy = '',
    this.at = '',
  });

  final String id;
  final String productId;
  final String batchId;
  final String direction; // in | out
  final int quantity;
  final String reason;
  final String reference;
  final String note;
  final String recordedBy;
  final String at;

  bool get isIn => direction == 'in';

  /// The movement as a signed shelf change, matching the server's fold.
  int get signed => isIn ? quantity : -quantity;

  String get reasonLabel => switch (reason) {
        'receipt' => 'Received',
        'sale' => 'Sold',
        'issue' => 'Issued',
        'return' => 'Returned',
        'damage' => 'Damaged',
        'transfer' => 'Transferred',
        'adjustment' => 'Adjustment',
        _ => reason,
      };

  factory InventoryMovement.fromJson(Map<String, dynamic> json) =>
      InventoryMovement(
        id: (json['id'] ?? '') as String,
        productId: (json['productId'] ?? '') as String,
        batchId: (json['batchId'] ?? '') as String,
        direction: (json['direction'] ?? 'out') as String,
        quantity: (json['quantity'] ?? 0) as int,
        reason: (json['reason'] ?? '') as String,
        reference: (json['reference'] ?? '') as String,
        note: (json['note'] ?? '') as String,
        recordedBy: (json['recordedBy'] ?? '') as String,
        at: (json['at'] ?? '') as String,
      );
}

class InventoryGroup {
  const InventoryGroup({
    required this.id,
    required this.name,
    this.productIds = const [],
    this.discountPct = 0,
    this.active = true,
  });

  final String id;
  final String name;
  final List<String> productIds;
  final int discountPct;
  final bool active;

  factory InventoryGroup.fromJson(Map<String, dynamic> json) => InventoryGroup(
        id: (json['id'] ?? '') as String,
        name: (json['name'] ?? '') as String,
        productIds: ((json['productIds'] ?? const []) as List)
            .map((v) => v.toString())
            .toList(),
        discountPct: (json['discountPct'] ?? 0) as int,
        active: (json['active'] ?? true) as bool,
      );
}

class InventoryDiscount {
  const InventoryDiscount({
    required this.id,
    required this.name,
    required this.scope,
    required this.targetId,
    required this.percent,
    this.active = true,
    this.startsAt = '',
    this.endsAt = '',
  });

  final String id;
  final String name;
  final String scope; // product | category | group
  final String targetId;
  final int percent;
  final bool active;
  final String startsAt;
  final String endsAt;

  String get scopeLabel => switch (scope) {
        'product' => 'Product',
        'category' => 'Category',
        'group' => 'Product group',
        _ => scope,
      };

  factory InventoryDiscount.fromJson(Map<String, dynamic> json) =>
      InventoryDiscount(
        id: (json['id'] ?? '') as String,
        name: (json['name'] ?? '') as String,
        scope: (json['scope'] ?? '') as String,
        targetId: (json['targetId'] ?? '') as String,
        percent: (json['percent'] ?? 0) as int,
        active: (json['active'] ?? true) as bool,
        startsAt: (json['startsAt'] ?? '') as String,
        endsAt: (json['endsAt'] ?? '') as String,
      );
}

class InventorySaleLine {
  const InventorySaleLine({
    required this.productId,
    this.productName = '',
    this.batchId = '',
    this.quantity = 0,
    this.unitPrice = 0,
    this.discountPct = 0,
    this.discount = 0,
    this.total = 0,
    this.costPrice = 0,
    this.stockAfterSale = 0,
  });

  final String productId;
  final String productName;
  final String batchId;
  final int quantity;
  final int unitPrice;
  final int discountPct;
  final int discount;
  final int total;
  final int costPrice;
  final int stockAfterSale;

  factory InventorySaleLine.fromJson(Map<String, dynamic> json) =>
      InventorySaleLine(
        productId: (json['productId'] ?? '') as String,
        productName: (json['productName'] ?? '') as String,
        batchId: (json['batchId'] ?? '') as String,
        quantity: (json['quantity'] ?? 0) as int,
        unitPrice: (json['unitPrice'] ?? 0) as int,
        discountPct: (json['discountPct'] ?? 0) as int,
        discount: (json['discount'] ?? 0) as int,
        total: (json['total'] ?? 0) as int,
        costPrice: (json['costPrice'] ?? 0) as int,
        stockAfterSale: (json['stockAfterSale'] ?? 0) as int,
      );
}

class InventorySale {
  const InventorySale({
    required this.id,
    this.reference = '',
    this.customer = '',
    this.studentId = '',
    this.lines = const [],
    this.subtotal = 0,
    this.discount = 0,
    this.total = 0,
    this.method = 'cash',
    this.amountPaid = 0,
    this.change = 0,
    this.status = 'completed',
    this.soldBy = '',
    this.at = '',
  });

  final String id;
  final String reference;
  final String customer;
  final String studentId;
  final List<InventorySaleLine> lines;
  final int subtotal;
  final int discount;
  final int total;
  final String method;
  final int amountPaid;
  final int change;
  final String status;
  final String soldBy;
  final String at;

  int get units => lines.fold(0, (sum, line) => sum + line.quantity);

  String get methodLabel => switch (method) {
        'cash' => 'Cash',
        'momo' => 'Mobile money',
        'bank' => 'Bank transfer',
        _ => 'Other',
      };

  factory InventorySale.fromJson(Map<String, dynamic> json) => InventorySale(
        id: (json['id'] ?? '') as String,
        reference: (json['reference'] ?? '') as String,
        customer: (json['customer'] ?? '') as String,
        studentId: (json['studentId'] ?? '') as String,
        lines: ((json['lines'] ?? const []) as List)
            .map((v) => InventorySaleLine.fromJson(
                (v as Map).cast<String, dynamic>()))
            .toList(),
        subtotal: (json['subtotal'] ?? 0) as int,
        discount: (json['discount'] ?? 0) as int,
        total: (json['total'] ?? 0) as int,
        method: (json['method'] ?? 'cash') as String,
        amountPaid: (json['amountPaid'] ?? 0) as int,
        change: (json['change'] ?? 0) as int,
        status: (json['status'] ?? 'completed') as String,
        soldBy: (json['soldBy'] ?? '') as String,
        at: (json['at'] ?? '') as String,
      );
}

// --- analytics shapes ------------------------------------------------------

class InventoryOverview {
  const InventoryOverview({
    this.products = 0,
    this.activeProducts = 0,
    this.stockUnits = 0,
    this.stockValue = 0,
    this.lowStock = 0,
    this.outOfStock = 0,
    this.movements = 0,
    this.sales = 0,
    this.revenue = 0,
    this.discounts = 0,
    this.unitsSold = 0,
    this.from = '',
    this.to = '',
  });

  final int products;
  final int activeProducts;
  final int stockUnits;
  final int stockValue;
  final int lowStock;
  final int outOfStock;
  final int movements;
  final int sales;
  final int revenue;
  final int discounts;
  final int unitsSold;
  final String from;
  final String to;

  factory InventoryOverview.fromJson(Map<String, dynamic> json) =>
      InventoryOverview(
        products: (json['products'] ?? 0) as int,
        activeProducts: (json['activeProducts'] ?? 0) as int,
        stockUnits: (json['stockUnits'] ?? 0) as int,
        stockValue: (json['stockValue'] ?? 0) as int,
        lowStock: (json['lowStock'] ?? 0) as int,
        outOfStock: (json['outOfStock'] ?? 0) as int,
        movements: (json['movements'] ?? 0) as int,
        sales: (json['sales'] ?? 0) as int,
        revenue: (json['revenue'] ?? 0) as int,
        discounts: (json['discounts'] ?? 0) as int,
        unitsSold: (json['unitsSold'] ?? 0) as int,
        from: (json['from'] ?? '') as String,
        to: (json['to'] ?? '') as String,
      );
}

class InventoryStockRow {
  const InventoryStockRow({
    required this.productId,
    this.sku = '',
    required this.name,
    this.categoryId = '',
    this.categoryName = '',
    this.unit = '',
    this.stock = 0,
    this.reorderLevel = 0,
    this.costPrice = 0,
    this.salePrice = 0,
    this.stockValue = 0,
    this.status = 'out',
  });

  final String productId;
  final String sku;
  final String name;
  final String categoryId;
  final String categoryName;
  final String unit;
  final int stock;
  final int reorderLevel;
  final int costPrice;
  final int salePrice;
  final int stockValue;
  final String status;

  factory InventoryStockRow.fromJson(Map<String, dynamic> json) =>
      InventoryStockRow(
        productId: (json['productId'] ?? '') as String,
        sku: (json['sku'] ?? '') as String,
        name: (json['name'] ?? '') as String,
        categoryId: (json['categoryId'] ?? '') as String,
        categoryName: (json['categoryName'] ?? '') as String,
        unit: (json['unit'] ?? '') as String,
        stock: (json['stock'] ?? 0) as int,
        reorderLevel: (json['reorderLevel'] ?? 0) as int,
        costPrice: (json['costPrice'] ?? 0) as int,
        salePrice: (json['salePrice'] ?? 0) as int,
        stockValue: (json['stockValue'] ?? 0) as int,
        status: (json['status'] ?? 'out') as String,
      );
}

class InventoryCategoryRow {
  const InventoryCategoryRow({
    this.categoryId = '',
    this.categoryName = '',
    this.products = 0,
    this.units = 0,
    this.value = 0,
    this.lowStock = 0,
  });

  final String categoryId;
  final String categoryName;
  final int products;
  final int units;
  final int value;
  final int lowStock;

  factory InventoryCategoryRow.fromJson(Map<String, dynamic> json) =>
      InventoryCategoryRow(
        categoryId: (json['categoryId'] ?? '') as String,
        categoryName: (json['categoryName'] ?? '') as String,
        products: (json['products'] ?? 0) as int,
        units: (json['units'] ?? 0) as int,
        value: (json['value'] ?? 0) as int,
        lowStock: (json['lowStock'] ?? 0) as int,
      );
}

class InventoryTrendPoint {
  const InventoryTrendPoint({
    this.period = '',
    this.sales = 0,
    this.units = 0,
    this.revenue = 0,
    this.discount = 0,
  });

  final String period;
  final int sales;
  final int units;
  final int revenue;
  final int discount;

  factory InventoryTrendPoint.fromJson(Map<String, dynamic> json) =>
      InventoryTrendPoint(
        period: (json['period'] ?? '') as String,
        sales: (json['sales'] ?? 0) as int,
        units: (json['units'] ?? 0) as int,
        revenue: (json['revenue'] ?? 0) as int,
        discount: (json['discount'] ?? 0) as int,
      );
}

class InventoryProductRow {
  const InventoryProductRow({
    required this.productId,
    this.productName = '',
    this.units = 0,
    this.revenue = 0,
    this.discount = 0,
    this.sales = 0,
    this.stock = 0,
  });

  final String productId;
  final String productName;
  final int units;
  final int revenue;
  final int discount;
  final int sales;
  final int stock;

  factory InventoryProductRow.fromJson(Map<String, dynamic> json) =>
      InventoryProductRow(
        productId: (json['productId'] ?? '') as String,
        productName: (json['productName'] ?? '') as String,
        units: (json['units'] ?? 0) as int,
        revenue: (json['revenue'] ?? 0) as int,
        discount: (json['discount'] ?? 0) as int,
        sales: (json['sales'] ?? 0) as int,
        stock: (json['stock'] ?? 0) as int,
      );
}
