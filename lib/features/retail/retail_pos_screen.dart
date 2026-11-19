import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/retail.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'retail_discounts_screen.dart';
import 'retail_repository.dart';
import 'retail_sales_screen.dart';
import 'retail_till_screen.dart';

/// The shop counter (EduMetrics parity, Phase 6c): pick products and
/// quantities, take the money, and receive the receipt the server wrote.
///
/// The subtotal below is a preview of catalogue prices only. Line discounts
/// and the basket promotion are the server's, and one sale moves the shelf and
/// the till together — this screen never sends or calculates a price.
class RetailPosScreen extends StatefulWidget {
  const RetailPosScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<RetailPosScreen> createState() => _RetailPosScreenState();
}

class _RetailPosScreenState extends State<RetailPosScreen> {
  late final RetailRepository _repo = RetailRepository(client: widget.client);

  List<InventoryProduct> _products = const [];
  final Map<String, int> _cart = {};
  String _method = 'cash';
  String _query = '';
  final _paid = TextEditingController();

  /// One idempotency key per checkout attempt: if the response is lost after
  /// the server wrote the sale, tapping again returns that same receipt
  /// instead of taking the goods and the money twice.
  String? _pendingSaleId;

  bool _loading = true;
  bool _busy = false;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canManage => (widget.role ?? AppRole.staff).canManageRetail;
  bool get _canWrite => (widget.role ?? AppRole.staff).canWriteRetail;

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
      final products = await _repo.products();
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

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Retail POS',
        subtitle: _cart.isEmpty
            ? 'Take a shop payment'
            : '$_units item(s) · $_preview GHS before discounts',
        actions: [
          if (_online) _menu(),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'The counter needs the school server',
              message: 'One sale moves stock and money together, so it is kept '
                  'on the server rather than on this device.',
            )
          : !_canWrite
              ? const SvEmptyState(
                  icon: Icons.lock_outline,
                  title: 'The counter is read-only for this account',
                  message: 'A leader, the bursar or support staff can take '
                      'payments. The sales register is still available.',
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
      bottomNavigationBar:
          !_online || !_canWrite || _loading || _error != null
              ? null
          : SafeArea(
              minimum: const EdgeInsets.all(12),
              child: _checkout(),
            ),
    );
  }

  Widget _menu() {
    return PopupMenuButton<String>(
      icon: const Icon(Icons.more_vert, color: Colors.white),
      onSelected: (value) async {
        switch (value) {
          case 'sales':
            await Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => RetailSalesScreen(
                client: widget.client,
                role: widget.role,
              ),
            ));
          case 'discounts':
            await Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => RetailDiscountsScreen(
                client: widget.client,
                role: widget.role,
              ),
            ));
          case 'till':
            await Navigator.of(context).push(MaterialPageRoute(
              builder: (_) => RetailTillScreen(
                client: widget.client,
                role: widget.role,
              ),
            ));
          case 'refresh':
            await _load();
        }
      },
      itemBuilder: (_) => [
        const PopupMenuItem(value: 'sales', child: Text('Sales register')),
        if (_canManage)
          const PopupMenuItem(value: 'discounts', child: Text('Promotions')),
        if (_canManage)
          const PopupMenuItem(value: 'till', child: Text('Till & drawer')),
        const PopupMenuItem(value: 'refresh', child: Text('Refresh')),
      ],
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
      total += p.salePrice * (_cart[p.id] ?? 0);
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
    _pendingSaleId ??=
        'RTLS-APP-${DateTime.now().microsecondsSinceEpoch}';
    try {
      final sale = await _repo.sell(
        id: _pendingSaleId,
        method: _method,
        amountPaid: int.tryParse(_paid.text.trim()) ?? 0,
        lines: [
          for (final e in _cart.entries)
            (productId: e.key, quantity: e.value),
        ],
      );
      _pendingSaleId = null;
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (_) => _RetailReceiptDialog(sale: sale),
      );
      if (mounted) Navigator.pop(context, sale);
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _tile(InventoryProduct p) {
    final qty = _cart[p.id] ?? 0;
    return ListTile(
      title: Text(p.name),
      subtitle: Text('${p.salePrice} GHS · ${p.stock} on the shelf'),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          IconButton(
            tooltip: 'Remove one',
            onPressed: qty == 0 ? null : () => _bump(p, -1),
            icon: const Icon(Icons.remove_circle_outline),
          ),
          Text('$qty', style: const TextStyle(fontWeight: FontWeight.w800)),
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
                  '$_preview GHS before discounts · the till and shelf move '
                  'together',
                  style: TextStyle(color: AppColors.muted, fontSize: 12.5),
                ),
              ),
              FilledButton.icon(
                onPressed: _busy ? null : _complete,
                icon: const Icon(Icons.check),
                label: const Text('Take payment'),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _RetailReceiptDialog extends StatelessWidget {
  const _RetailReceiptDialog({required this.sale});

  final RetailSale sale;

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
            if (sale.lineDiscount > 0)
              Text('Line discounts -${sale.lineDiscount} GHS'),
            if (sale.basketDiscount > 0)
              Text('Basket offer -${sale.basketDiscount} GHS',
                  style: TextStyle(color: AppColors.success)),
            Text(
              'Total ${sale.total} GHS',
              style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 18),
            ),
            const SizedBox(height: 4),
            Text('${sale.methodLabel} · paid ${sale.amountPaid} · '
                'change ${sale.change}'),
            if (sale.tillMovementId.isNotEmpty) ...[
              const SizedBox(height: 2),
              Text(
                'Till entry ${sale.tillMovementId}',
                style: TextStyle(color: AppColors.muted, fontSize: 11.5),
              ),
            ],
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
