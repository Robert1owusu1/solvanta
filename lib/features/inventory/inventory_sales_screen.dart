import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'inventory_repository.dart';
import 'inventory_sale_screen.dart';

/// The shop's sales register (parity Phase 6b): what was sold, for how much
/// and by which method. Totals are the server's snapshot from the counter, not
/// a re-computation here.
class InventorySalesScreen extends StatefulWidget {
  const InventorySalesScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<InventorySalesScreen> createState() => _InventorySalesScreenState();
}

class _InventorySalesScreenState extends State<InventorySalesScreen> {
  late final InventoryRepository _repo = InventoryRepository(
    client: widget.client,
  );

  List<InventorySale> _sales = const [];
  bool _loading = true;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canSell => (widget.role ?? AppRole.staff).canWriteInventory;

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
      final sales = await _repo.sales();
      if (!mounted) return;
      setState(() {
        _sales = sales;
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

  Future<void> _sell() async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => InventorySaleScreen(
        client: widget.client,
        role: widget.role,
      ),
    ));
    if (mounted) _load();
  }

  int get _revenue => _sales.fold(0, (sum, s) => sum + s.total);

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Sales',
        subtitle: '${_sales.length} sales · $_revenue GHS',
        actions: [
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _load,
            ),
        ],
      ),
      floatingActionButton: _online && _canSell
          ? FloatingActionButton.extended(
              onPressed: _sell,
              icon: const Icon(Icons.point_of_sale),
              label: const Text('New sale'),
            )
          : null,
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Sales need the school server',
              message: 'A sale and its stock-out rows are one server write.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load sales.',
                      onRetry: _load,
                    )
                  : _sales.isEmpty
                      ? const SvEmptyState(
                          icon: Icons.receipt_long_outlined,
                          title: 'No sales yet',
                          message: 'Record a sale at the counter and it appears '
                              'here with its stock movement.',
                        )
                      : RefreshIndicator(
                          onRefresh: _load,
                          child: ListView(
                            padding: const EdgeInsets.only(bottom: 96),
                            children: [
                              for (final s in _sales) _tile(s),
                            ],
                          ),
                        ),
    );
  }

  Widget _tile(InventorySale s) {
    return ListTile(
      leading: CircleAvatar(
        backgroundColor: AppColors.brand.withValues(alpha: .12),
        child: Icon(Icons.receipt_long_outlined, color: AppColors.brand),
      ),
      title: Text('${s.total} GHS',
          style: const TextStyle(fontWeight: FontWeight.w800)),
      subtitle: Text([
        s.at,
        s.methodLabel,
        '${s.units} item(s)',
        if (s.reference.isNotEmpty) s.reference,
      ].join(' · ')),
      trailing: s.discount > 0
          ? Text('-${s.discount}',
              style: TextStyle(color: AppColors.muted, fontSize: 12))
          : null,
    );
  }
}
