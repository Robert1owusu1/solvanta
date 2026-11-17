import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'inventory_repository.dart';

/// Inventory analytics (parity Phase 6b): the shelf's value, which categories
/// hold it, how the shop sold this month and what moved fastest. Every figure
/// is the server's projection of the same movements and sales — this screen
/// computes nothing of its own.
class InventoryAnalyticsScreen extends StatefulWidget {
  const InventoryAnalyticsScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<InventoryAnalyticsScreen> createState() =>
      _InventoryAnalyticsScreenState();
}

class _InventoryAnalyticsScreenState extends State<InventoryAnalyticsScreen> {
  late final InventoryRepository _repo = InventoryRepository(
    client: widget.client,
  );

  InventoryOverview? _overview;
  List<InventoryCategoryRow> _categories = const [];
  List<InventoryTrendPoint> _trends = const [];
  List<InventoryProductRow> _top = const [];
  bool _loading = true;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  @override
  void initState() {
    super.initState();
    if (_online) _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final results = await Future.wait<Object>([
        _repo.overview(),
        _repo.byCategory(),
        _repo.salesTrends(),
        _repo.topProducts(),
      ]);
      if (!mounted) return;
      setState(() {
        _overview = results[0] as InventoryOverview;
        _categories = results[1] as List<InventoryCategoryRow>;
        _trends = results[2] as List<InventoryTrendPoint>;
        _top = results[3] as List<InventoryProductRow>;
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

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Inventory Analytics',
        subtitle: _overview == null
            ? 'Stock value & shop performance'
            : '${_overview!.from} → ${_overview!.to}',
        actions: [
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _load,
            ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Analytics need the school server',
              message: 'Stock and sales are shared school records.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load inventory analytics.',
                      onRetry: _load,
                    )
                  : _body(_overview!),
    );
  }

  Widget _body(InventoryOverview o) {
    return ListView(
      padding: const EdgeInsets.only(bottom: 48),
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
          child: Container(
            padding: const EdgeInsets.all(20),
            decoration: BoxDecoration(
              gradient: const LinearGradient(
                colors: [AppTheme.brand, AppTheme.brandLight],
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
              ),
              borderRadius: BorderRadius.circular(20),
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
                const SizedBox(height: 6),
                Text(
                  '${o.stockValue} GHS',
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 38,
                    fontWeight: FontWeight.w800,
                    letterSpacing: -1,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  '${o.stockUnits} units · ${o.activeProducts} active products · '
                  '${o.lowStock} low · ${o.outOfStock} out',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .8),
                    fontSize: 12,
                  ),
                ),
              ],
            ),
          ),
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              _stat('Revenue', o.revenue),
              _stat('Sales', o.sales),
              _stat('Units sold', o.unitsSold),
              _stat('Discounts', o.discounts),
              _stat('Movements', o.movements),
            ],
          ),
        ),
        SvSectionTitle('By category', trailing: Text('${_categories.length}')),
        if (_categories.isEmpty)
          const SvEmptyState(
            icon: Icons.category_outlined,
            title: 'No categories yet',
            message: 'Group the catalogue to see where the stock value sits.',
          )
        else
          for (final c in _categories) _categoryRow(c),
        SvSectionTitle('Daily sales', trailing: Text('${_trends.length}')),
        if (_trends.isEmpty)
          const SvEmptyState(
            icon: Icons.timeline,
            title: 'No sales in this window',
            message: 'The counter will build a daily line here.',
          )
        else
          for (final t in _trends.reversed.take(14).toList().reversed)
            _trendRow(t),
        SvSectionTitle('Best sellers', trailing: Text('${_top.length}')),
        if (_top.isEmpty)
          const SvEmptyState(
            icon: Icons.local_fire_department_outlined,
            title: 'Nothing sold yet',
            message: 'The fastest movers appear after the first sale.',
          )
        else
          for (final p in _top.take(15)) _productRow(p),
      ],
    );
  }

  Widget _stat(String label, int value) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: AppColors.brand.withValues(alpha: .08),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: TextStyle(color: AppColors.muted, fontSize: 11.5)),
          const SizedBox(height: 2),
          Text(
            '$value',
            style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 18),
          ),
        ],
      ),
    );
  }

  Widget _categoryRow(InventoryCategoryRow c) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.category_outlined, color: AppColors.brand),
      title: Text(c.categoryName.isEmpty ? 'Uncategorised' : c.categoryName),
      subtitle: Text('${c.products} products · ${c.units} units · '
          '${c.lowStock} need restocking'),
      trailing: Text(
        '${c.value} GHS',
        style: const TextStyle(fontWeight: FontWeight.w800),
      ),
    );
  }

  Widget _trendRow(InventoryTrendPoint t) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.swap_vert, color: AppColors.brand),
      title: Text(t.period),
      subtitle: Text('${t.sales} sales · ${t.units} units · '
          'discount ${t.discount}'),
      trailing: Text(
        '${t.revenue} GHS',
        style: const TextStyle(fontWeight: FontWeight.w800),
      ),
    );
  }

  Widget _productRow(InventoryProductRow p) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.local_fire_department_outlined,
          color: AppColors.warning),
      title: Text(p.productName.isEmpty ? p.productId : p.productName),
      subtitle: Text('${p.units} sold · ${p.sales} sale(s) · '
          '${p.stock} left · discount ${p.discount}'),
      trailing: Text(
        '${p.revenue} GHS',
        style: const TextStyle(fontWeight: FontWeight.w800),
      ),
    );
  }
}
