import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/retail.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'retail_repository.dart';

/// Retail promotions (parity Phase 6c): basket-level offers applied by the
/// counter once a sale's subtotal reaches the promotion's minimum.
///
/// The promotional value is configuration, not a price: the server still
/// decides each sale's reduction, and a promotion below its minimum or outside
/// its window is never applied.
class RetailDiscountsScreen extends StatefulWidget {
  const RetailDiscountsScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<RetailDiscountsScreen> createState() => _RetailDiscountsScreenState();
}

class _RetailDiscountsScreenState extends State<RetailDiscountsScreen> {
  late final RetailRepository _repo = RetailRepository(client: widget.client);

  List<RetailDiscount> _discounts = const [];
  bool _loading = true;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canManage => (widget.role ?? AppRole.staff).canManageRetail;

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
      final discounts = await _repo.discounts();
      if (!mounted) return;
      setState(() {
        _discounts = discounts;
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

  Future<void> _add() async {
    final body = await showDialog<({String name, String kind, int value, int min, String from, String to})>(
      context: context,
      builder: (_) => const _PromotionDialog(),
    );
    if (body == null || !mounted) return;
    try {
      await _repo.saveDiscount(
        name: body.name,
        kind: body.kind,
        value: body.value,
        minSubtotal: body.min,
        startsAt: body.from,
        endsAt: body.to,
      );
      if (!mounted) return;
      svSnack(context, 'Promotion saved');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    }
  }

  Future<void> _delete(RetailDiscount d) async {
    final ok = await svConfirm(
      context,
      title: 'Delete ${d.name}?',
      message: 'The counter stops applying it. Completed sales keep the '
          'discount they were given.',
      confirmLabel: 'Delete',
    );
    if (!ok || !mounted) return;
    try {
      await _repo.deleteDiscount(d.id);
      if (!mounted) return;
      svSnack(context, 'Promotion deleted');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Promotions',
        subtitle: 'Basket offers the counter applies',
        actions: [
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _load,
            ),
        ],
      ),
      floatingActionButton: _online && _canManage
          ? FloatingActionButton.extended(
              onPressed: _add,
              icon: const Icon(Icons.add),
              label: const Text('Add promotion'),
            )
          : null,
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Promotions need the school server',
              message: 'Every counter reads the same promotion catalogue.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load promotions.',
                      onRetry: _load,
                    )
                  : _discounts.isEmpty
                      ? const SvEmptyState(
                          icon: Icons.percent,
                          title: 'No promotions',
                          message: 'A promotion reduces the whole basket once '
                              'its minimum is met. The server applies the best '
                              'live one.',
                        )
                      : RefreshIndicator(
                          onRefresh: _load,
                          child: ListView(
                            padding: const EdgeInsets.only(bottom: 96),
                            children: [for (final d in _discounts) _tile(d)],
                          ),
                        ),
    );
  }

  Widget _tile(RetailDiscount d) {
    return ListTile(
      leading: CircleAvatar(
        backgroundColor: AppColors.brand.withValues(alpha: .12),
        child: Icon(
          d.isPercent ? Icons.percent : Icons.payments_outlined,
          color: AppColors.brand,
        ),
      ),
      title: Text('${d.name} · ${d.valueLabel}'),
      subtitle: Text([
        d.requirementLabel,
        d.windowLabel,
        if (!d.active) 'paused',
      ].join(' · ')),
      trailing: _canManage
          ? IconButton(
              tooltip: 'Delete ${d.name}',
              icon: const Icon(Icons.delete_outline),
              onPressed: () => _delete(d),
            )
          : null,
    );
  }
}

class _PromotionDialog extends StatefulWidget {
  const _PromotionDialog();

  @override
  State<_PromotionDialog> createState() => _PromotionDialogState();
}

class _PromotionDialogState extends State<_PromotionDialog> {
  final _name = TextEditingController();
  final _value = TextEditingController();
  final _min = TextEditingController();
  final _from = TextEditingController();
  final _to = TextEditingController();
  String _kind = 'percent';

  @override
  void dispose() {
    _name.dispose();
    _value.dispose();
    _min.dispose();
    _from.dispose();
    _to.dispose();
    super.dispose();
  }

  void _submit() {
    final name = _name.text.trim();
    final value = int.tryParse(_value.text.trim());
    if (name.isEmpty || value == null || value <= 0) return;
    if (_kind == 'percent' && value > 100) return;
    Navigator.pop(context, (
      name: name,
      kind: _kind,
      value: value,
      min: int.tryParse(_min.text.trim()) ?? 0,
      from: _from.text.trim(),
      to: _to.text.trim(),
    ));
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Add promotion'),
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
            DropdownButtonFormField<String>(
              initialValue: _kind,
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Reduction'),
              items: const [
                DropdownMenuItem(
                    value: 'percent', child: Text('Percentage off')),
                DropdownMenuItem(
                    value: 'amount', child: Text('Fixed GHS off')),
              ],
              onChanged: (v) => setState(() => _kind = v ?? _kind),
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _value,
                    keyboardType: TextInputType.number,
                    decoration: InputDecoration(
                      labelText: _kind == 'percent' ? 'Percent' : 'GHS off',
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: _min,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(
                      labelText: 'Minimum basket GHS',
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 10),
            Row(
              children: [
                Expanded(
                  child: TextField(
                    controller: _from,
                    decoration: const InputDecoration(
                        labelText: 'Starts (yyyy-MM-dd)'),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: TextField(
                    controller: _to,
                    decoration:
                        const InputDecoration(labelText: 'Ends (yyyy-MM-dd)'),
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
