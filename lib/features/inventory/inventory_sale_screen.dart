import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'inventory_repository.dart';

/// The shop counter (parity Phase 6b): pick products and quantities, then let
/// the server price the basket.
///
/// The subtotal shown below is a preview of catalogue prices only. Discounts
/// are applied by the API from the active discount rules, so the receipt after
/// the sale is the authoritative total — this screen never sends or invents a
/// price.
class InventorySaleScreen extends StatefulWidget {
  const InventorySaleScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<InventorySaleScreen> createState() => _InventorySaleScreenState();
}

class _InventorySaleScreenState extends State<InventorySaleScreen> {
  late final InventoryRepository _repo = InventoryRepository(
    client: widget.client,
  );

  List<InventoryProduct> _products = const [];
  final Map<String, int> _cart = {};
  String _method = 'cash';
  String _query = '';
  final _paid = TextEditingController();
  bool _loading = true;
  bool _busy = false;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  @override
  void initState() {
    super.initState();
    if (_online) _load();
  }

  @override
  void dispose() {
    _paid.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final products = await _repo.products(active: 'true');
      if (!mounted) return;
      setState(() {
        _products = products;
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
        if ('${p.name} ${p.sku}'.toLowerCase().contains(q)) p,
    ];
  }

  int get _units => _cart.values.fold(0, (sum, q) => sum + q);

  int get _preview {
    var total = 0;
    for (final p in _products) {
      total += (p.salePrice) * (_cart[p.id] ?? 0);
    }
    return total;
  }

  void _bump(InventoryProduct p, int delta) {
    final next = (_cart[p.id] ?? 0) + delta;
    if (next > p.stock) {
      svSnack(context, 'Only ${p.stock} on the shelf', error: true);
      return;
    }
    setState(() {
      if (next <= 0) {
        _cart.remove(p.id);
      } else {
        _cart[p.id] = next;
      }
    });
  }

  Future<void> _complete() async {
    if (_cart.isEmpty) {
      svSnack(context, 'Add at least one product', error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final sale = await _repo.sell(
        method: _method,
        amountPaid: int.tryParse(_paid.text.trim()) ?? 0,
        lines: [
          for (final e in _cart.entries)
            (productId: e.key, quantity: e.value),
        ],
      );
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (_) => _ReceiptDialog(sale: sale),
      );
      if (mounted) Navigator.pop(context, sale);
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'New sale',
        subtitle: _cart.isEmpty
            ? 'Pick products for the basket'
            : '$_units item(s) · $_preview GHS before discounts',
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'The counter needs the school server',
              message: 'A sale and its stock-out rows are one server write.',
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
      bottomNavigationBar: !_online || _loading || _error != null
          ? null
          : SafeArea(
              minimum: const EdgeInsets.all(12),
              child: _checkout(),
            ),
    );
  }

  Widget _body() {
    final rows = _visible;
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
          child: SvSearchField(
            hint: 'Search a product',
            onChanged: (v) => setState(() => _query = v),
          ),
        ),
        Expanded(
          child: rows.isEmpty
              ? const SvEmptyState(
                  icon: Icons.inventory_2_outlined,
                  title: 'No products on sale',
                  message: 'Add an active product to the catalogue first.',
                )
              : ListView.builder(
                  padding: const EdgeInsets.only(bottom: 12),
                  itemCount: rows.length,
                  itemBuilder: (context, i) => _tile(rows[i]),
                ),
        ),
      ],
    );
  }

  Widget _tile(InventoryProduct p) {
    final qty = _cart[p.id] ?? 0;
    return ListTile(
      title: Text(p.name),
      subtitle: Text([
        '${p.salePrice} GHS',
        '${p.stock} on the shelf',
      ].join(' · ')),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          IconButton(
            tooltip: 'Remove one',
            onPressed: qty == 0 ? null : () => _bump(p, -1),
            icon: const Icon(Icons.remove_circle_outline),
          ),
          Text('$qty',
              style: const TextStyle(fontWeight: FontWeight.w800)),
          IconButton(
            tooltip: 'Add one',
            onPressed: p.stock <= qty ? null : () => _bump(p, 1),
            icon: const Icon(Icons.add_circle_outline),
          ),
        ],
      ),
    );
  }

  Widget _checkout() {
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: Theme.of(context).colorScheme.surface,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: AppColors.muted.withValues(alpha: .2)),
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Expanded(
                child: DropdownButtonFormField<String>(
                  initialValue: _method,
                  isExpanded: true,
                  decoration: const InputDecoration(labelText: 'Method'),
                  items: const [
                    DropdownMenuItem(value: 'cash', child: Text('Cash')),
                    DropdownMenuItem(
                        value: 'momo', child: Text('Mobile money')),
                    DropdownMenuItem(value: 'bank', child: Text('Bank transfer')),
                    DropdownMenuItem(value: 'other', child: Text('Other')),
                  ],
                  onChanged: (v) => setState(() => _method = v ?? _method),
                ),
              ),
              const SizedBox(width: 10),
              SizedBox(
                width: 120,
                child: TextField(
                  controller: _paid,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Paid GHS',
                    helperText: 'exact if blank',
                    helperMaxLines: 2,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Row(
            children: [
              Expanded(
                child: Text(
                  '$_preview GHS subtotal before discounts',
                  style: TextStyle(color: AppColors.muted, fontSize: 12.5),
                ),
              ),
              FilledButton.icon(
                onPressed: _busy ? null : _complete,
                icon: const Icon(Icons.check),
                label: const Text('Complete sale'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _ReceiptDialog extends StatelessWidget {
  const _ReceiptDialog({required this.sale});

  final InventorySale sale;

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Sale complete'),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            for (final line in sale.lines)
              Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: Row(
                  children: [
                    Expanded(
                      child: Text(
                        '${line.quantity} × ${line.productName}',
                        style: const TextStyle(fontSize: 13),
                      ),
                    ),
                    Text('${line.total} GHS',
                        style: const TextStyle(
                            fontSize: 13, fontWeight: FontWeight.w700)),
                  ],
                ),
              ),
            const Divider(),
            Text('Subtotal ${sale.subtotal} GHS'),
            if (sale.discount > 0)
              Text('Discount -${sale.discount} GHS',
                  style: TextStyle(color: AppColors.success)),
            Text(
              'Total ${sale.total} GHS',
              style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 18),
            ),
            const SizedBox(height: 4),
            Text('${sale.methodLabel} · paid ${sale.amountPaid} · '
                'change ${sale.change}'),
          ],
        ),
      ),
      actions: [
        FilledButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Done'),
        ),
      ],
    );
  }
}
