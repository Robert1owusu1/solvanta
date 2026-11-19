import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/inventory.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'inventory_repository.dart';

/// Catalogue setup (parity Phase 6b): categories, product groups and the
/// discount rules a sale applies. Every write is a finance-manager action on
/// the server; this screen is only reachable through that capability.
class InventorySettingsScreen extends StatefulWidget {
  const InventorySettingsScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<InventorySettingsScreen> createState() =>
      _InventorySettingsScreenState();
}

class _InventorySettingsScreenState extends State<InventorySettingsScreen> {
  late final InventoryRepository _repo = InventoryRepository(
    client: widget.client,
  );

  List<InventoryCategory> _categories = const [];
  List<InventoryGroup> _groups = const [];
  List<InventoryDiscount> _discounts = const [];
  List<InventoryProduct> _products = const [];
  bool _loading = true;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canManage => (widget.role ?? AppRole.schoolAdmin).canManageInventory;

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
        _repo.categories(),
        _repo.groups(),
        _repo.discounts(),
        _repo.products(),
      ]);
      if (!mounted) return;
      setState(() {
        _categories = results[0] as List<InventoryCategory>;
        _groups = results[1] as List<InventoryGroup>;
        _discounts = results[2] as List<InventoryDiscount>;
        _products = results[3] as List<InventoryProduct>;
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

  Future<void> _run(Future<void> Function() write) async {
    try {
      await write();
      if (!mounted) return;
      svSnack(context, 'Saved');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    }
  }

  Future<void> _addCategory() async {
    final body = await showDialog<({String name, String description})>(
      context: context,
      builder: (_) => const _CategoryDialog(),
    );
    if (body == null || !mounted) return;
    await _run(() => _repo.saveCategory(
          name: body.name,
          description: body.description,
        ));
  }

  Future<void> _addGroup() async {
    final body = await showDialog<({String name, int pct, List<String> ids})>(
      context: context,
      builder: (_) => _GroupDialog(products: _products),
    );
    if (body == null || !mounted) return;
    await _run(() => _repo.saveGroup(
          name: body.name,
          discountPct: body.pct,
          productIds: body.ids,
        ));
  }

  Future<void> _addDiscount() async {
    final body = await showDialog<
        ({String name, String scope, String targetId, int pct, String from, String to})>(
      context: context,
      builder: (_) => _DiscountDialog(
        categories: _categories,
        groups: _groups,
        products: _products,
      ),
    );
    if (body == null || !mounted) return;
    await _run(() => _repo.saveDiscount(
          name: body.name,
          scope: body.scope,
          targetId: body.targetId,
          percent: body.pct,
          startsAt: body.from,
          endsAt: body.to,
        ));
  }

  Future<void> _delete(String label, Future<void> Function() remove) async {
    final ok = await svConfirm(
      context,
      title: 'Delete $label?',
      message: 'This removes it from the catalogue. Stock history is kept.',
      confirmLabel: 'Delete',
    );
    if (ok) await _run(remove);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Catalogue setup',
        subtitle: 'Categories, groups & discounts',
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
              title: 'Setup needs the school server',
              message: 'The catalogue is shared with every counter.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load the catalogue setup.',
                      onRetry: _load,
                    )
                  : _body(),
    );
  }

  Widget _body() {
    return ListView(
      padding: const EdgeInsets.only(bottom: 48),
      children: [
        SvSectionTitle(
          'Categories',
          trailing: _canManage
              ? TextButton(onPressed: _addCategory, child: const Text('Add'))
              : null,
        ),
        if (_categories.isEmpty)
          const SvEmptyState(
            icon: Icons.category_outlined,
            title: 'No categories',
            message: 'A category groups products in reports and discounts.',
          )
        else
          for (final c in _categories)
            ListTile(
              dense: true,
              title: Text(c.name),
              subtitle: c.description.isEmpty ? null : Text(c.description),
              trailing: _canManage
                  ? IconButton(
                      tooltip: 'Delete ${c.name}',
                      icon: const Icon(Icons.delete_outline),
                      onPressed: () => _delete(
                          c.name, () => _repo.deleteCategory(c.id)),
                    )
                  : null,
            ),
        SvSectionTitle(
          'Product groups',
          trailing: _canManage
              ? TextButton(onPressed: _addGroup, child: const Text('Add'))
              : null,
        ),
        if (_groups.isEmpty)
          const SvEmptyState(
            icon: Icons.workspaces_outline,
            title: 'No groups',
            message: 'A group bundles products so one discount can cover them.',
          )
        else
          for (final g in _groups)
            ListTile(
              dense: true,
              title: Text(g.name),
              subtitle: Text('${g.productIds.length} products · '
                  '${g.discountPct}% default'),
              trailing: _canManage
                  ? IconButton(
                      tooltip: 'Delete ${g.name}',
                      icon: const Icon(Icons.delete_outline),
                      onPressed: () =>
                          _delete(g.name, () => _repo.deleteGroup(g.id)),
                    )
                  : null,
            ),
        SvSectionTitle(
          'Discounts',
          trailing: _canManage
              ? TextButton(onPressed: _addDiscount, child: const Text('Add'))
              : null,
        ),
        if (_discounts.isEmpty)
          const SvEmptyState(
            icon: Icons.percent,
            title: 'No discounts',
            message: 'The counter applies the best active discount at sale '
                'time; the price is still the server\'s.',
          )
        else
          for (final d in _discounts)
            ListTile(
              dense: true,
              leading: const Icon(Icons.percent),
              title: Text('${d.name} · ${d.percent}%'),
              subtitle: Text([
                d.scopeLabel,
                if (d.startsAt.isNotEmpty || d.endsAt.isNotEmpty)
                  '${d.startsAt.isEmpty ? 'always' : d.startsAt} → '
                      '${d.endsAt.isEmpty ? 'always' : d.endsAt}',
              ].join(' · ')),
              trailing: _canManage
                  ? IconButton(
                      tooltip: 'Delete ${d.name}',
                      icon: const Icon(Icons.delete_outline),
                      onPressed: () =>
                          _delete(d.name, () => _repo.deleteDiscount(d.id)),
                    )
                  : null,
            ),
      ],
    );
  }
}

class _CategoryDialog extends StatefulWidget {
  const _CategoryDialog();

  @override
  State<_CategoryDialog> createState() => _CategoryDialogState();
}

class _CategoryDialogState extends State<_CategoryDialog> {
  final _name = TextEditingController();
  final _description = TextEditingController();

  @override
  void dispose() {
    _name.dispose();
    _description.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Add category'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          TextField(
            controller: _name,
            autofocus: true,
            decoration: const InputDecoration(labelText: 'Name'),
          ),
          const SizedBox(height: 10),
          TextField(
            controller: _description,
            decoration: const InputDecoration(labelText: 'Description'),
          ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () {
            final name = _name.text.trim();
            if (name.isEmpty) return;
            Navigator.pop(context,
                (name: name, description: _description.text.trim()));
          },
          child: const Text('Save'),
        ),
      ],
    );
  }
}

class _GroupDialog extends StatefulWidget {
  const _GroupDialog({required this.products});

  final List<InventoryProduct> products;

  @override
  State<_GroupDialog> createState() => _GroupDialogState();
}

class _GroupDialogState extends State<_GroupDialog> {
  final _name = TextEditingController();
  final _pct = TextEditingController();
  final Set<String> _selected = {};

  @override
  void dispose() {
    _name.dispose();
    _pct.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Add product group'),
      content: SizedBox(
        width: 360,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              TextField(
                controller: _name,
                autofocus: true,
                decoration: const InputDecoration(labelText: 'Name'),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _pct,
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(
                  labelText: 'Default discount %',
                  helperText: 'Stands for every product in the group until a '
                      'better rule applies; 0 means none.',
                ),
              ),
              const SizedBox(height: 12),
              Text('Products', style: TextStyle(color: AppColors.muted)),
              const SizedBox(height: 4),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  for (final p in widget.products)
                    FilterChip(
                      label: Text(p.name),
                      selected: _selected.contains(p.id),
                      onSelected: (on) => setState(() {
                        if (on) {
                          _selected.add(p.id);
                        } else {
                          _selected.remove(p.id);
                        }
                      }),
                    ),
                ],
              ),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () {
            final name = _name.text.trim();
            if (name.isEmpty) return;
            Navigator.pop(context, (
              name: name,
              pct: int.tryParse(_pct.text.trim()) ?? 0,
              ids: _selected.toList(),
            ));
          },
          child: const Text('Save'),
        ),
      ],
    );
  }
}

class _DiscountDialog extends StatefulWidget {
  const _DiscountDialog({
    required this.categories,
    required this.groups,
    required this.products,
  });

  final List<InventoryCategory> categories;
  final List<InventoryGroup> groups;
  final List<InventoryProduct> products;

  @override
  State<_DiscountDialog> createState() => _DiscountDialogState();
}

class _DiscountDialogState extends State<_DiscountDialog> {
  final _name = TextEditingController();
  final _pct = TextEditingController();
  final _from = TextEditingController();
  final _to = TextEditingController();
  String _scope = 'product';
  String _targetId = '';

  @override
  void dispose() {
    _name.dispose();
    _pct.dispose();
    _from.dispose();
    _to.dispose();
    super.dispose();
  }

  List<DropdownMenuItem<String>> get _targets => switch (_scope) {
        'category' => [
            for (final c in widget.categories)
              DropdownMenuItem(value: c.id, child: Text(c.name)),
          ],
        'group' => [
            for (final g in widget.groups)
              DropdownMenuItem(value: g.id, child: Text(g.name)),
          ],
        _ => [
            for (final p in widget.products)
              DropdownMenuItem(value: p.id, child: Text(p.name)),
          ],
      };

  @override
  Widget build(BuildContext context) {
    final targets = _targets;
    final selected =
        targets.any((t) => t.value == _targetId) ? _targetId : null;
    return AlertDialog(
      title: const Text('Add discount'),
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
              initialValue: _scope,
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Applies to'),
              items: const [
                DropdownMenuItem(value: 'product', child: Text('One product')),
                DropdownMenuItem(
                    value: 'category', child: Text('A category')),
                DropdownMenuItem(
                    value: 'group', child: Text('A product group')),
              ],
              onChanged: (v) => setState(() {
                _scope = v ?? _scope;
                _targetId = '';
              }),
            ),
            const SizedBox(height: 10),
            DropdownButtonFormField<String>(
              initialValue: selected,
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Target'),
              items: targets,
              onChanged: (v) => setState(() => _targetId = v ?? ''),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _pct,
              keyboardType: TextInputType.number,
              decoration: const InputDecoration(labelText: 'Percent off'),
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
        FilledButton(
          onPressed: () {
            final name = _name.text.trim();
            final pct = int.tryParse(_pct.text.trim()) ?? 0;
            if (name.isEmpty || _targetId.isEmpty || pct <= 0) return;
            Navigator.pop(context, (
              name: name,
              scope: _scope,
              targetId: _targetId,
              pct: pct,
              from: _from.text.trim(),
              to: _to.text.trim(),
            ));
          },
          child: const Text('Save'),
        ),
      ],
    );
  }
}
