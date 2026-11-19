import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'inventory_repository.dart';

/// One product (parity Phase 6b): its derived shelf position, the batches it
/// was received in and every movement that changed it.
///
/// Receiving and adjusting are two dialogs that each post one movement. The
/// screen never edits the stock figure; it reloads the server's fold.
class InventoryProductScreen extends StatefulWidget {
  const InventoryProductScreen({
    super.key,
    required this.productId,
    this.client,
    this.role,
  });

  final String productId;
  final ApiClient? client;
  final AppRole? role;

  @override
  State<InventoryProductScreen> createState() => _InventoryProductScreenState();
}

class _InventoryProductScreenState extends State<InventoryProductScreen> {
  late final InventoryRepository _repo = InventoryRepository(
    client: widget.client,
  );

  InventoryProduct? _product;
  List<InventoryBatch> _batches = const [];
  List<InventoryMovement> _movements = const [];
  bool _loading = true;
  bool _busy = false;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canWrite => (widget.role ?? AppRole.staff).canWriteInventory;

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
      final product = await _repo.product(widget.productId);
      final results = await Future.wait<Object>([
        _repo.batches(productId: widget.productId),
        _repo.movements(productId: widget.productId),
      ]);
      if (!mounted) return;
      setState(() {
        _product = product;
        _batches = results[0] as List<InventoryBatch>;
        _movements = results[1] as List<InventoryMovement>;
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

  Future<void> _receive() async {
    final input = await showDialog<({int qty, int cost, String batch, String expiry, String note})>(
      context: context,
      builder: (_) => _ReceiveDialog(product: _product!),
    );
    if (input == null || !mounted) return;
    setState(() => _busy = true);
    try {
      await _repo.receive(
        productId: widget.productId,
        quantity: input.qty,
        unitCost: input.cost,
        batchNo: input.batch,
        expiryDate: input.expiry,
        note: input.note,
      );
      if (!mounted) return;
      svSnack(context, 'Received ${input.qty} into stock');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _move() async {
    final input = await showDialog<({String reason, String direction, int qty, String note})>(
      context: context,
      builder: (_) => _StockDialog(),
    );
    if (input == null || !mounted) return;
    setState(() => _busy = true);
    try {
      await _repo.recordMovement(
        productId: widget.productId,
        reason: input.reason,
        direction: input.direction,
        quantity: input.qty,
        note: input.note,
      );
      if (!mounted) return;
      svSnack(context, 'Stock movement recorded');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final p = _product;
    return Scaffold(
      appBar: SvScreenHeader(
        title: p?.name ?? 'Product',
        subtitle: p == null ? 'Stock & movements' : '${p.stock} in stock · ${p.statusLabel}',
        actions: [
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _busy ? null : _load,
            ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Stock needs the school server',
              message: 'Batches and movements are shared records.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load this product.',
                      onRetry: _load,
                    )
                  : _body(_product!),
    );
  }

  Widget _body(InventoryProduct p) {
    final colour = p.outOfStock
        ? AppColors.danger
        : p.lowStock
            ? AppColors.warning
            : AppColors.success;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.only(bottom: 48),
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
            child: Container(
              padding: const EdgeInsets.all(18),
              decoration: BoxDecoration(
                color: colour.withValues(alpha: .08),
                borderRadius: BorderRadius.circular(18),
                border: Border.all(color: colour.withValues(alpha: .25)),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(p.statusLabel,
                      style: TextStyle(
                          color: colour, fontWeight: FontWeight.w700)),
                  const SizedBox(height: 4),
                  Text(
                    '${p.stock} ${p.unit.isEmpty ? 'units' : p.unit} on hand',
                    style: const TextStyle(
                        fontSize: 24, fontWeight: FontWeight.w800),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    'Sale ${p.salePrice} GHS · cost ${p.costPrice} GHS · '
                    'value ${p.stockValue} GHS',
                    style: TextStyle(color: AppColors.muted, fontSize: 12.5),
                  ),
                  if (p.reorderLevel > 0) ...[
                    const SizedBox(height: 4),
                    Text(
                      'Reorder at ${p.reorderLevel}',
                      style: TextStyle(color: AppColors.muted, fontSize: 12.5),
                    ),
                  ],
                  if (_canWrite) ...[
                    const SizedBox(height: 12),
                    Wrap(
                      spacing: 8,
                      children: [
                        FilledButton.icon(
                          onPressed: _busy ? null : _receive,
                          icon: const Icon(Icons.move_to_inbox_outlined),
                          label: const Text('Receive stock'),
                        ),
                        OutlinedButton.icon(
                          onPressed: _busy ? null : _move,
                          icon: const Icon(Icons.swap_vert),
                          label: const Text('Move stock'),
                        ),
                      ],
                    ),
                  ],
                ],
              ),
            ),
          ),
          SvSectionTitle('Batches', trailing: Text('${_batches.length}')),
          if (_batches.isEmpty)
            const SvEmptyState(
              icon: Icons.inventory_outlined,
              title: 'No batches yet',
              message: 'Receive stock to open the first batch.',
            )
          else
            for (final b in _batches) _batchTile(b),
          SvSectionTitle('Movements', trailing: Text('${_movements.length}')),
          if (_movements.isEmpty)
            const SvEmptyState(
              icon: Icons.history,
              title: 'No movements yet',
              message: 'Every receipt, sale and adjustment is listed here.',
            )
          else
            for (final m in _movements.reversed.take(60)) _movementTile(m),
        ],
      ),
    );
  }

  Widget _batchTile(InventoryBatch b) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.inventory_outlined, color: AppColors.brand),
      title: Text(b.batchNo.isEmpty ? b.id : b.batchNo),
      subtitle: Text([
        if (b.receivedAt.isNotEmpty) 'received ${b.receivedAt}',
        '${b.quantity} left',
        if (b.expiryDate.isNotEmpty) 'expires ${b.expiryDate}',
      ].join(' · ')),
      trailing: Text(
        '${b.unitCost} GHS',
        style: const TextStyle(fontWeight: FontWeight.w700),
      ),
    );
  }

  Widget _movementTile(InventoryMovement m) {
    final colour = m.isIn ? AppColors.success : AppColors.danger;
    return ListTile(
      dense: true,
      leading: Icon(m.isIn ? Icons.arrow_downward : Icons.arrow_upward,
          color: colour),
      title: Text(m.reasonLabel),
      subtitle: Text([
        m.at,
        if (m.note.isNotEmpty) m.note,
        if (m.reference.isNotEmpty) m.reference,
      ].join(' · ')),
      trailing: Text(
        '${m.isIn ? '+' : '-'}${m.quantity}',
        style: TextStyle(fontWeight: FontWeight.w800, color: colour),
      ),
    );
  }
}

class _ReceiveDialog extends StatefulWidget {
  const _ReceiveDialog({required this.product});

  final InventoryProduct product;

  @override
  State<_ReceiveDialog> createState() => _ReceiveDialogState();
}

class _ReceiveDialogState extends State<_ReceiveDialog> {
  final _qty = TextEditingController();
  late final _cost =
      TextEditingController(text: '${widget.product.costPrice}');
  final _batch = TextEditingController();
  final _expiry = TextEditingController();
  final _note = TextEditingController();

  @override
  void dispose() {
    _qty.dispose();
    _cost.dispose();
    _batch.dispose();
    _expiry.dispose();
    _note.dispose();
    super.dispose();
  }

  void _submit() {
    final qty = int.tryParse(_qty.text.trim());
    if (qty == null || qty <= 0) return;
    Navigator.pop(context, (
      qty: qty,
      cost: int.tryParse(_cost.text.trim()) ?? 0,
      batch: _batch.text.trim(),
      expiry: _expiry.text.trim(),
      note: _note.text.trim(),
    ));
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text('Receive into ${widget.product.name}'),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              controller: _qty,
              keyboardType: TextInputType.number,
              autofocus: true,
              decoration: const InputDecoration(labelText: 'Quantity received'),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _cost,
                    keyboardType: TextInputType.number,
                    decoration:
                        const InputDecoration(labelText: 'Unit cost GHS'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: _batch,
                    decoration: const InputDecoration(labelText: 'Batch no.'),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _expiry,
              decoration: const InputDecoration(
                labelText: 'Expiry (yyyy-MM-dd, optional)',
              ),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _note,
              decoration: const InputDecoration(labelText: 'Note (optional)'),
            ),
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(onPressed: _submit, child: const Text('Receive')),
      ],
    );
  }
}

class _StockDialog extends StatefulWidget {
  @override
  State<_StockDialog> createState() => _StockDialogState();
}

class _StockDialogState extends State<_StockDialog> {
  final _qty = TextEditingController();
  final _note = TextEditingController();
  String _reason = 'issue';
  String _direction = 'out';

  static const _reasons = {
    'issue': 'Issued (out)',
    'return': 'Returned (in)',
    'damage': 'Damaged (out)',
    'transfer': 'Transferred (out)',
    'adjustment': 'Stock-take correction',
  };

  @override
  void dispose() {
    _qty.dispose();
    _note.dispose();
    super.dispose();
  }

  void _submit() {
    final qty = int.tryParse(_qty.text.trim());
    if (qty == null || qty <= 0) return;
    Navigator.pop(context, (
      reason: _reason,
      direction: _reason == 'adjustment' ? _direction : '',
      qty: qty,
      note: _note.text.trim(),
    ));
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Move stock'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          DropdownButtonFormField<String>(
            initialValue: _reason,
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Reason'),
            items: [
              for (final e in _reasons.entries)
                DropdownMenuItem(value: e.key, child: Text(e.value)),
            ],
            onChanged: (v) => setState(() => _reason = v ?? _reason),
          ),
          if (_reason == 'adjustment') ...[
            const SizedBox(height: 10),
            DropdownButtonFormField<String>(
              initialValue: _direction,
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Direction'),
              items: const [
                DropdownMenuItem(value: 'in', child: Text('Into stock')),
                DropdownMenuItem(value: 'out', child: Text('Out of stock')),
              ],
              onChanged: (v) => setState(() => _direction = v ?? _direction),
            ),
          ],
          const SizedBox(height: 10),
          TextField(
            controller: _qty,
            keyboardType: TextInputType.number,
            autofocus: true,
            decoration: const InputDecoration(labelText: 'Quantity'),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _note,
            decoration: const InputDecoration(labelText: 'Note (optional)'),
          ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(onPressed: _submit, child: const Text('Record')),
      ],
    );
  }
}
