import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/school_term.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'fee_admin_repository.dart';
import 'fee_admin_widgets.dart';
import 'fee_models.dart';

/// The school's finance catalogue: the reusable charge definitions (tuition,
/// feeding, PTA levy, exam fee…) and the per-class structures published for a
/// term. Both are shared configuration, so this screen talks to the school
/// server and never queues a write offline.
class FeeTypesScreen extends StatefulWidget {
  const FeeTypesScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<FeeTypesScreen> createState() => _FeeTypesScreenState();
}

typedef _CatalogueData = ({
  List<FeeType> types,
  List<FeeStructure> structures,
  List<ClassRoom> classes,
  SchoolTerm term,
});

class _FeeTypesScreenState extends State<FeeTypesScreen> {
  late final FeeAdminRepository _repo = FeeAdminRepository(
    client: widget.client,
  );
  late Future<_CatalogueData> _data = _load();
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_CatalogueData> _load() async {
    if (!_online) {
      return (
        types: const <FeeType>[],
        structures: const <FeeStructure>[],
        classes: const <ClassRoom>[],
        term: SchoolTerm.fallback,
      );
    }
    final results = await Future.wait<Object>([
      _repo.feeTypes(),
      _repo.structures(),
      _repo.classes(),
      _repo.term(),
    ]);
    return (
      types: results[0] as List<FeeType>,
      structures: results[1] as List<FeeStructure>,
      classes: results[2] as List<ClassRoom>,
      term: results[3] as SchoolTerm,
    );
  }

  void _reload() => setState(() => _data = _load());

  void _snack(String message, {bool error = false}) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(message),
          backgroundColor: error ? AppColors.danger : null,
        ),
      );
  }

  String _failure(Object error) => error is ApiException
      ? (error.isNetwork
          ? "Couldn't reach the school server."
          : error.message)
      : 'Something went wrong.';

  Future<void> _run(Future<void> Function() action, String done) async {
    setState(() => _busy = true);
    try {
      await action();
      _snack(done);
      _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 2,
      child: Scaffold(
        appBar: SvScreenHeader(
          title: 'Fee Types & Structures',
          subtitle: 'Catalogue, term charges & bulk publish',
          actions: [
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh),
              onPressed: _busy ? null : _reload,
            ),
          ],
        ),
        body: Column(
          children: [
            const TabBar(
              tabs: [
                Tab(text: 'Catalogue'),
                Tab(text: 'Structures'),
              ],
            ),
            Expanded(
              child: !_online
                  ? const FeeServerNote(
                      what: 'The fee catalogue',
                      why:
                          'Fee types and structures are shared by every device '
                          'and are never queued offline.',
                    )
                  : FutureBuilder<_CatalogueData>(
                      future: _data,
                      builder: (context, snap) {
                        if (snap.connectionState != ConnectionState.done) {
                          return const Center(
                            child: CircularProgressIndicator(),
                          );
                        }
                        if (snap.hasError) {
                          return FeeErrorNote(
                            error: snap.error,
                            onRetry: _reload,
                          );
                        }
                        final data = snap.data!;
                        return TabBarView(
                          children: [
                            _catalogueTab(data),
                            _structuresTab(data),
                          ],
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }

  // --- Catalogue -----------------------------------------------------------

  Widget _catalogueTab(_CatalogueData data) {
    if (data.types.isEmpty) {
      return const FeeEmptyNote(
        icon: Icons.category_outlined,
        text: 'No fee types yet. Add tuition, feeding or a levy to start '
            'billing.',
      );
    }
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Align(
          alignment: Alignment.centerRight,
          child: FilledButton.tonalIcon(
            onPressed: _busy ? null : () => _editType(null),
            icon: const Icon(Icons.add, size: 18),
            label: const Text('Add fee type'),
          ),
        ),
        const SizedBox(height: 4),
        for (final t in data.types) _typeCard(t),
        const SizedBox(height: 64),
      ],
    );
  }

  Widget _typeCard(FeeType t) {
    final theme = Theme.of(context);
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    t.name,
                    style: const TextStyle(
                      fontWeight: FontWeight.w700,
                      fontSize: 15,
                    ),
                  ),
                ),
                SvStatusBadge(
                  label: t.active ? 'Active' : 'Inactive',
                  icon: t.active ? Icons.check_circle : Icons.pause_circle,
                  color: t.active ? AppColors.success : AppColors.info,
                ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              '${svCedis(t.defaultAmount)} · ${t.scopeLabel}',
              style: theme.textTheme.bodyMedium,
            ),
            if (t.description.isNotEmpty) ...[
              const SizedBox(height: 4),
              Text(t.description, style: theme.textTheme.bodySmall),
            ],
            const SizedBox(height: 4),
            Wrap(
              alignment: WrapAlignment.end,
              spacing: 4,
              children: [
                TextButton.icon(
                  onPressed: _busy ? null : () => _editType(t),
                  icon: const Icon(Icons.edit_outlined, size: 18),
                  label: const Text('Edit'),
                ),
                TextButton.icon(
                  onPressed: _busy ? null : () => _deleteType(t),
                  icon: const Icon(Icons.delete_outline, size: 18),
                  label: const Text('Delete'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _editType(FeeType? existing) async {
    final name = TextEditingController(text: existing?.name ?? '');
    final amount = TextEditingController(
      text: existing == null ? '' : '${existing.defaultAmount}',
    );
    final classId = TextEditingController(text: existing?.classId ?? '');
    final description =
        TextEditingController(text: existing?.description ?? '');
    var scope = existing?.appliesTo ?? FeeType.appliesAll;
    var active = existing?.active ?? true;
    String? error;

    final result = await showDialog<FeeType>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text(existing == null ? 'Add fee type' : 'Edit fee type'),
          content: SizedBox(
            width: 460,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  TextField(
                    controller: name,
                    decoration: const InputDecoration(
                      labelText: 'Name (e.g. Tuition)',
                    ),
                  ),
                  const SizedBox(height: 10),
                  TextField(
                    controller: amount,
                    keyboardType: TextInputType.number,
                    decoration: const InputDecoration(
                      labelText: 'Default amount (GHS)',
                    ),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: scope,
                    decoration: const InputDecoration(labelText: 'Applies to'),
                    items: const [
                      DropdownMenuItem(
                        value: FeeType.appliesAll,
                        child: Text('Every student'),
                      ),
                      DropdownMenuItem(
                        value: FeeType.appliesClass,
                        child: Text('One class'),
                      ),
                      DropdownMenuItem(
                        value: FeeType.appliesStudent,
                        child: Text('One student'),
                      ),
                    ],
                    onChanged: (v) => setDialog(() => scope = v ?? scope),
                  ),
                  if (scope == FeeType.appliesClass) ...[
                    const SizedBox(height: 10),
                    TextField(
                      controller: classId,
                      decoration: const InputDecoration(
                        labelText: 'Class id (e.g. JHS2A)',
                      ),
                    ),
                  ],
                  const SizedBox(height: 10),
                  TextField(
                    controller: description,
                    maxLines: 2,
                    decoration: const InputDecoration(
                      labelText: 'Description (optional)',
                    ),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    value: active,
                    onChanged: (v) => setDialog(() => active = v),
                    title: const Text('Active'),
                    subtitle: const Text(
                      'Inactive types are not offered for billing.',
                    ),
                  ),
                  if (error != null)
                    Align(
                      alignment: Alignment.centerLeft,
                      child: Text(
                        error!,
                        style: TextStyle(color: AppColors.danger),
                      ),
                    ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                final value = int.tryParse(amount.text.trim());
                if (name.text.trim().isEmpty) {
                  setDialog(() => error = 'Give the fee a name.');
                  return;
                }
                if (value == null || value < 0) {
                  setDialog(() => error = 'Enter an amount of zero or more.');
                  return;
                }
                Navigator.pop(
                  ctx,
                  FeeType(
                    id: existing?.id ?? '',
                    name: name.text.trim(),
                    defaultAmount: value,
                    appliesTo: scope,
                    classId:
                        scope == FeeType.appliesClass ? classId.text.trim() : '',
                    description: description.text.trim(),
                    active: active,
                  ),
                );
              },
              child: Text(existing == null ? 'Add' : 'Save'),
            ),
          ],
        ),
      ),
    );
    if (result == null) return;
    await _run(
      () => _repo.saveFeeType(result, id: existing?.id ?? ''),
      existing == null ? 'Fee type added' : 'Fee type updated',
    );
  }

  Future<void> _deleteType(FeeType t) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Delete ${t.name}?'),
        content: const Text(
          'Invoices already raised keep their line amounts. The catalogue row '
          'is removed so it is no longer offered for new bills.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.deleteFeeType(t.id), 'Fee type deleted');
  }

  // --- Structures ----------------------------------------------------------

  Widget _structuresTab(_CatalogueData data) {
    final actions = Wrap(
      alignment: WrapAlignment.end,
      spacing: 8,
      runSpacing: 8,
      children: [
        OutlinedButton.icon(
          onPressed: _busy ? null : () => _bulkPublish(data),
          icon: const Icon(Icons.library_add_outlined, size: 18),
          label: const Text('Bulk publish'),
        ),
        FilledButton.tonalIcon(
          onPressed: _busy ? null : () => _editStructure(null, data),
          icon: const Icon(Icons.add, size: 18),
          label: const Text('Publish one'),
        ),
      ],
    );
    if (data.structures.isEmpty) {
      return ListView(
        padding: const EdgeInsets.all(12),
        children: [
          actions,
          const SizedBox(height: 24),
          const FeeEmptyNote(
            icon: Icons.event_note,
            text: 'No fee structures published. Publish a charge to a class '
                'for this term, then generate its invoices in one action.',
          ),
        ],
      );
    }
    final byTerm = <String, List<FeeStructure>>{};
    for (final s in data.structures) {
      (byTerm[s.term.isEmpty ? 'Unassigned term' : s.term] ??= []).add(s);
    }
    final terms = byTerm.keys.toList()..sort((a, b) => b.compareTo(a));
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        actions,
        for (final term in terms) ...[
          SvSectionTitle(term),
          for (final s in byTerm[term]!) _structureCard(s, data),
        ],
        const SizedBox(height: 64),
      ],
    );
  }

  Widget _structureCard(FeeStructure s, _CatalogueData data) {
    final classLabel = s.classId == FeeStructure.allClasses
        ? 'Every class'
        : data.classes
            .where((c) => c.id == s.classId)
            .map((c) => c.displayName)
            .firstOrNull ??
            s.classId;
    final typeName = data.types
        .where((t) => t.id == s.feeTypeId)
        .map((t) => t.name)
        .firstOrNull;
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    s.name,
                    style: const TextStyle(fontWeight: FontWeight.w700),
                  ),
                ),
                Text(
                  svCedis(s.amount),
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
              ],
            ),
            const SizedBox(height: 4),
            Text(
              [
                classLabel,
                if (s.dueDate.isNotEmpty) 'due ${s.dueDate}',
                ?typeName,
                if (!s.active) 'inactive',
              ].join(' · '),
              style: Theme.of(context).textTheme.bodySmall,
            ),
            Wrap(
              alignment: WrapAlignment.end,
              spacing: 4,
              children: [
                TextButton.icon(
                  onPressed: _busy ? null : () => _editStructure(s, data),
                  icon: const Icon(Icons.edit_outlined, size: 18),
                  label: const Text('Edit'),
                ),
                TextButton.icon(
                  onPressed: _busy ? null : () => _deleteStructure(s),
                  icon: const Icon(Icons.delete_outline, size: 18),
                  label: const Text('Delete'),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _editStructure(FeeStructure? existing, _CatalogueData data) async {
    final name = TextEditingController(text: existing?.name ?? '');
    final amount = TextEditingController(
      text: existing == null ? '' : '${existing.amount}',
    );
    final dueDate = TextEditingController(text: existing?.dueDate ?? '');
    var classId = existing?.classId ?? FeeStructure.allClasses;
    var term = existing?.term ?? data.term.label;
    var feeTypeId = existing?.feeTypeId ?? '';
    String? error;

    final result = await showDialog<FeeStructure>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text(
            existing == null ? 'Publish a fee structure' : 'Edit structure',
          ),
          content: SizedBox(
            width: 460,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  TextField(
                    controller: name,
                    decoration: const InputDecoration(
                      labelText: 'Name (e.g. Tuition — JHS 2)',
                    ),
                  ),
                  const SizedBox(height: 10),
                  TextField(
                    controller: amount,
                    keyboardType: TextInputType.number,
                    decoration:
                        const InputDecoration(labelText: 'Amount (GHS)'),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: classId,
                    decoration: const InputDecoration(labelText: 'Class'),
                    items: [
                      const DropdownMenuItem(
                        value: FeeStructure.allClasses,
                        child: Text('Every class'),
                      ),
                      for (final c in data.classes)
                        DropdownMenuItem(
                          value: c.id,
                          child: Text('${c.displayName} · ${c.id}'),
                        ),
                    ],
                    onChanged: (v) => setDialog(() => classId = v ?? classId),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: feeTypeId,
                    decoration: const InputDecoration(
                      labelText: 'Fee type (optional)',
                    ),
                    items: [
                      const DropdownMenuItem(
                        value: '',
                        child: Text('No catalogue link'),
                      ),
                      for (final t in data.types)
                        DropdownMenuItem(value: t.id, child: Text(t.name)),
                    ],
                    onChanged: (v) =>
                        setDialog(() => feeTypeId = v ?? feeTypeId),
                  ),
                  const SizedBox(height: 10),
                  TextFormField(
                    initialValue: term,
                    onChanged: (v) => term = v,
                    decoration: const InputDecoration(labelText: 'Term'),
                  ),
                  const SizedBox(height: 10),
                  TextField(
                    controller: dueDate,
                    decoration: const InputDecoration(
                      labelText: 'Due date (yyyy-mm-dd)',
                    ),
                  ),
                  if (error != null)
                    Align(
                      alignment: Alignment.centerLeft,
                      child: Text(
                        error!,
                        style: TextStyle(color: AppColors.danger),
                      ),
                    ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                final value = int.tryParse(amount.text.trim());
                if (name.text.trim().isEmpty) {
                  setDialog(() => error = 'Give the structure a name.');
                  return;
                }
                if (value == null || value <= 0) {
                  setDialog(() => error = 'Enter an amount above zero.');
                  return;
                }
                Navigator.pop(
                  ctx,
                  FeeStructure(
                    id: existing?.id ?? '',
                    name: name.text.trim(),
                    classId: classId,
                    amount: value,
                    term: term.trim(),
                    dueDate: dueDate.text.trim(),
                    feeTypeId: feeTypeId,
                    academicYearId: existing?.academicYearId ?? '',
                    active: existing?.active ?? true,
                  ),
                );
              },
              child: Text(existing == null ? 'Publish' : 'Save'),
            ),
          ],
        ),
      ),
    );
    if (result == null) return;
    await _run(
      () => _repo.saveStructure(result),
      existing == null ? 'Structure published' : 'Structure updated',
    );
  }

  Future<void> _deleteStructure(FeeStructure s) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Delete ${s.name}?'),
        content: const Text(
          'Invoices already generated from this structure are not changed.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.deleteStructure(s.id), 'Structure deleted');
  }

  /// Bulk publish: one structure per selected fee type × selected class, at
  /// the catalogue's default amount. That is the whole point of the bulk
  /// endpoint — a term's charges for a whole school in one action.
  Future<void> _bulkPublish(_CatalogueData data) async {
    if (data.types.isEmpty) {
      _snack('Add a fee type first.', error: true);
      return;
    }
    final selectedTypes = <String>{};
    final selectedClasses = <String>{FeeStructure.allClasses};
    var term = data.term.label;
    final dueDate = TextEditingController(text: data.term.start);
    String? error;

    await showDialog<void>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) {
          final rows = <FeeStructure>[
            for (final type in data.types)
              if (selectedTypes.contains(type.id))
                for (final classId in selectedClasses)
                  FeeStructure(
                    id: '',
                    name: classId == FeeStructure.allClasses
                        ? type.name
                        : '${type.name} — $classId',
                    classId: classId,
                    amount: type.defaultAmount,
                    term: term.trim(),
                    dueDate: dueDate.text.trim(),
                    feeTypeId: type.id,
                  ),
          ];
          return AlertDialog(
            title: const Text('Bulk publish structures'),
            content: SizedBox(
              width: 480,
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Text('Fee types', style: TextStyle(fontWeight: FontWeight.w700)),
                    const SizedBox(height: 6),
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      children: [
                        for (final t in data.types)
                          FilterChip(
                            label: Text('${t.name} · ${svCedis(t.defaultAmount)}'),
                            selected: selectedTypes.contains(t.id),
                            onSelected: (v) => setDialog(() {
                              if (v) {
                                selectedTypes.add(t.id);
                              } else {
                                selectedTypes.remove(t.id);
                              }
                            }),
                          ),
                      ],
                    ),
                    const SizedBox(height: 14),
                    const Text('Classes', style: TextStyle(fontWeight: FontWeight.w700)),
                    const SizedBox(height: 6),
                    Wrap(
                      spacing: 6,
                      runSpacing: 6,
                      children: [
                        FilterChip(
                          label: const Text('Every class'),
                          selected: selectedClasses.contains(FeeStructure.allClasses),
                          onSelected: (v) => setDialog(() {
                            if (v) {
                              selectedClasses.add(FeeStructure.allClasses);
                            } else {
                              selectedClasses.remove(FeeStructure.allClasses);
                            }
                          }),
                        ),
                        for (final c in data.classes)
                          FilterChip(
                            label: Text(c.displayName),
                            selected: selectedClasses.contains(c.id),
                            onSelected: (v) => setDialog(() {
                              if (v) {
                                selectedClasses.add(c.id);
                              } else {
                                selectedClasses.remove(c.id);
                              }
                            }),
                          ),
                      ],
                    ),
                    const SizedBox(height: 12),
                    TextFormField(
                      initialValue: term,
                      onChanged: (v) => term = v,
                      decoration: const InputDecoration(labelText: 'Term'),
                    ),
                    const SizedBox(height: 10),
                    TextField(
                      controller: dueDate,
                      decoration: const InputDecoration(
                        labelText: 'Due date (yyyy-mm-dd)',
                      ),
                    ),
                    const SizedBox(height: 12),
                    Text(
                      '${rows.length} structure${rows.length == 1 ? '' : 's'} will be published.',
                      style: const TextStyle(fontWeight: FontWeight.w600),
                    ),
                    if (error != null)
                      Text(error!, style: TextStyle(color: AppColors.danger)),
                  ],
                ),
              ),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: rows.isEmpty
                    ? null
                    : () async {
                        setDialog(() => error = null);
                        setState(() => _busy = true);
                        try {
                          final report = await _repo.bulkStructures(rows);
                          if (ctx.mounted) Navigator.pop(ctx);
                          _snack(
                            '${report.created} published'
                            '${report.failed > 0 ? ', ${report.failed} failed' : ''}',
                            error: report.failed > 0 && report.created == 0,
                          );
                          _reload();
                        } catch (e) {
                          setDialog(() => error = _failure(e));
                        } finally {
                          if (mounted) setState(() => _busy = false);
                        }
                      },
                child: const Text('Publish'),
              ),
            ],
          );
        },
      ),
    );
  }
}
