import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'inventory_analytics_screen.dart';
import 'inventory_product_screen.dart';
import 'inventory_repository.dart';
import 'inventory_sale_screen.dart';
import 'inventory_sales_screen.dart';
import 'inventory_settings_screen.dart';

/// The school shop (EduMetrics parity, Phase 6b): the catalogue, its derived
/// stock position and the way into receiving stock, moving it and selling.
///
/// The shelf figure on this screen is the server's fold of append-only
/// movements. The screen never adds or subtracts stock itself — every change
/// is a movement the server records and returns.
class InventoryScreen extends StatefulWidget {
  const InventoryScreen({super.key, this.client, this.role});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  /// For tests; the signed-in role otherwise.
  final AppRole? role;

  @override
  State<InventoryScreen> createState() => _InventoryScreenState();
}

class _InventoryScreenState extends State<InventoryScreen> {
  late final InventoryRepository _repo = InventoryRepository(
    client: widget.client,
  );

  List<InventoryProduct> _products = const [];
  List<InventoryCategory> _categories = const [];
  AppRole _sessionRole = AppRole.staff;
  String _query = '';
  bool _loading = true;
  Object? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canManage => _role.canManageInventory;
  bool get _canWrite => _role.canWriteInventory;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
    if (_online) _load();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() => _sessionRole = user.role);
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final results = await Future.wait<Object>([
        _repo.products(),
        _repo.categories(),
      ]);
      if (!mounted) return;
      setState(() {
        _products = results[0] as List<InventoryProduct>;
        _categories = results[1] as List<InventoryCategory>;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e;
        _loading = false;
      });
    }
  }

  List<InventoryProduct> get _visible {
    final q = _query.trim().toLowerCase();
    if (q.isEmpty) return _products;
    return [
      for (final p in _products)
        if ('${p.name} ${p.sku} ${p.categoryName}'.toLowerCase().contains(q))
          p,
    ];
  }

  Future<void> _edit([InventoryProduct? product]) async {
    final saved = await showDialog<InventoryProduct>(
      context: context,
      builder: (_) => _ProductDialog(
        categories: _categories,
        product: product,
      ),
    );
    if (saved == null || !mounted) return;
    try {
      await _repo.saveProduct(
        id: saved.id,
        name: saved.name,
        sku: saved.sku,
        categoryId: saved.categoryId,
        unit: saved.unit,
        costPrice: saved.costPrice,
        salePrice: saved.salePrice,
        reorderLevel: saved.reorderLevel,
      );
      if (!mounted) return;
      svSnack(context, product == null ? 'Product added' : 'Product saved');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    }
  }

  void _open(InventoryProduct product) {
    Navigator.of(context)
        .push(MaterialPageRoute(
          builder: (_) => InventoryProductScreen(
            productId: product.id,
            client: widget.client,
            role: _role,
          ),
        ))
        .then((_) => _load());
  }

  Future<void> _sell() async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => InventorySaleScreen(
        client: widget.client,
        role: _role,
      ),
    ));
    if (mounted) _load();
  }

  int get _stockValue =>
      _products.fold(0, (sum, p) => sum + p.stockValue);
  int get _lowCount => _products.where((p) => p.needsRestock).length;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Inventory',
        subtitle: 'Catalogue, stock & shop sales',
        actions: [
          if (_online && _canWrite)
            IconButton(
              tooltip: 'Sell',
              icon: const Icon(Icons.point_of_sale, color: Colors.white),
              onPressed: _sell,
            ),
          if (_online && _canManage)
            IconButton(
              tooltip: 'Inventory analytics',
              icon: const Icon(Icons.insights, color: Colors.white),
              onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                builder: (_) => InventoryAnalyticsScreen(
                  client: widget.client,
                  role: _role,
                ),
              )),
            ),
          if (_online) _menu(),
        ],
      ),
      floatingActionButton: _online && _canManage
          ? FloatingActionButton.extended(
              onPressed: () => _edit(),
              icon: const Icon(Icons.add),
              label: const Text('Add product'),
            )
          : null,
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'The shop needs the school server',
              message: 'Stock and sales are shared school records, so they are '
                  'kept on the server rather than on this device.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load the catalogue.',
                      onRetry: _load,
                    )
                  : _body(),
    );
  }

  Widget _menu() {
    return PopupMenuButton<String>(
      icon: const Icon(Icons.more_vert, color: Colors.white),
      onSelected: (value) async {
        switch (value) {
          case 'sales':
            await Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => InventorySalesScreen(
                client: widget.client,
                role: _role,
              ),
            ));
            if (mounted) _load();
          case 'settings':
            await Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => InventorySettingsScreen(
                client: widget.client,
                role: _role,
              ),
            ));
            if (mounted) _load();
          case 'refresh':
            await _load();
        }
      },
      itemBuilder: (_) => [
        if (_canWrite)
          const PopupMenuItem(value: 'sales', child: Text('Sales register')),
        if (_canManage)
          const PopupMenuItem(value: 'settings', child: Text('Catalogue setup')),
        const PopupMenuItem(value: 'refresh', child: Text('Refresh')),
      ],
    );
  }

  Widget _body() {
    final rows = _visible;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.only(bottom: 96),
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 4),
            child: _summary(),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
            child: SvSearchField(
              hint: 'Search a product or SKU',
              onChanged: (v) => setState(() => _query = v),
            ),
          ),
          if (_products.isEmpty)
            const SvEmptyState(
              icon: Icons.inventory_2_outlined,
              title: 'No products yet',
              message: 'Add the first product, then receive a batch into it. '
                  'Stock is only ever the sum of movements.',
            )
          else if (rows.isEmpty)
            const SvEmptyState(
              icon: Icons.search_off,
              title: 'No match',
              message: 'No product matches that search.',
            )
          else
            for (final p in rows) _tile(p),
        ],
      ),
    );
  }

  Widget _summary() {
    return Container(
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        gradient: const LinearGradient(
          colors: [AppTheme.brand, AppTheme.brandLight],
          begin: Alignment.topLeft,
          end: Alignment.bottomRight,
        ),
        borderRadius: BorderRadius.circular(18),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Stock on the shelf',
            style: TextStyle(
              color: Colors.white.withValues(alpha: .82),
              fontSize: 13,
              fontWeight: FontWeight.w600,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            '$_stockValue GHS',
            style: const TextStyle(
              color: Colors.white,
              fontSize: 32,
              fontWeight: FontWeight.w800,
              letterSpacing: -.8,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            '${_products.length} products · $_lowCount need restocking',
            style: TextStyle(
              color: Colors.white.withValues(alpha: .8),
              fontSize: 12,
            ),
          ),
        ],
      ),
    );
  }

  Widget _tile(InventoryProduct p) {
    final colour = p.outOfStock
        ? AppColors.danger
        : p.lowStock
            ? AppColors.warning
            : AppColors.success;
    return ListTile(
      onTap: () => _open(p),
      leading: CircleAvatar(
        backgroundColor: colour.withValues(alpha: .12),
        child: Icon(Icons.inventory_2_outlined, color: colour),
      ),
      title: Text(p.name),
      subtitle: Text([
        if (p.sku.isNotEmpty) p.sku,
        if (p.categoryName.isNotEmpty) p.categoryName,
        '${p.stock} in stock',
      ].join(' · ')),
      trailing: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          Text(
            '${p.salePrice} GHS',
            style: const TextStyle(fontWeight: FontWeight.w800),
          ),
          Text(
            p.statusLabel,
            style: TextStyle(fontSize: 11.5, color: colour),
          ),
        ],
      ),
    );
  }
}

/// Owns its controllers through the dialog's exit animation.
class _ProductDialog extends StatefulWidget {
  const _ProductDialog({required this.categories, this.product});

  final List<InventoryCategory> categories;
  final InventoryProduct? product;

  @override
  State<_ProductDialog> createState() => _ProductDialogState();
}

class _ProductDialogState extends State<_ProductDialog> {
  late final _name = TextEditingController(text: widget.product?.name ?? '');
  late final _sku = TextEditingController(text: widget.product?.sku ?? '');
  late final _unit = TextEditingController(text: widget.product?.unit ?? '');
  late final _cost = TextEditingController(
      text: widget.product == null ? '' : '${widget.product!.costPrice}');
  late final _price = TextEditingController(
      text: widget.product == null ? '' : '${widget.product!.salePrice}');
  late final _reorder = TextEditingController(
      text: widget.product == null ? '' : '${widget.product!.reorderLevel}');
  late String _categoryId = widget.product?.categoryId ?? '';

  @override
  void dispose() {
    _name.dispose();
    _sku.dispose();
    _unit.dispose();
    _cost.dispose();
    _price.dispose();
    _reorder.dispose();
    super.dispose();
  }

  void _submit() {
    final name = _name.text.trim();
    if (name.isEmpty) return;
    Navigator.pop(
      context,
      InventoryProduct(
        id: widget.product?.id ?? '',
        name: name,
        sku: _sku.text.trim(),
        categoryId: _categoryId,
        unit: _unit.text.trim(),
        costPrice: int.tryParse(_cost.text.trim()) ?? 0,
        salePrice: int.tryParse(_price.text.trim()) ?? 0,
        reorderLevel: int.tryParse(_reorder.text.trim()) ?? 0,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.product == null ? 'Add product' : 'Edit product'),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              controller: _name,
              autofocus: true,
              decoration: const InputDecoration(labelText: 'Name'),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _sku,
              decoration: const InputDecoration(labelText: 'SKU (optional)'),
            ),
            const SizedBox(height: 10),
            DropdownButtonFormField<String>(
              initialValue: _categoryId.isEmpty ? null : _categoryId,
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Category'),
              items: [
                const DropdownMenuItem(value: '', child: Text('Uncategorised')),
                for (final c in widget.categories)
                  DropdownMenuItem(value: c.id, child: Text(c.name)),
              ],
              onChanged: (v) => setState(() => _categoryId = v ?? ''),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _cost,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(labelText: 'Cost GHS'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: _price,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(labelText: 'Sale GHS'),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _unit,
                    decoration: const InputDecoration(labelText: 'Unit'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: _reorder,
                    keyboardType: TextInputType.number,
                    decoration:
                        const InputDecoration(labelText: 'Reorder level'),
                  ),
                ),
              ],
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(onPressed: _submit, child: const Text('Save')),
      ],
    );
  }
}
