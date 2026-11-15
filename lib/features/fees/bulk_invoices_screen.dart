import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/school_term.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'fee_admin_repository.dart';
import 'fee_admin_widgets.dart';
import 'fee_models.dart';

/// Bulk invoices: raise a whole class's bill for a term in one action, and
/// void cancelled bills with a reason. The server owns the idempotency — this
/// screen never builds an invoice id, so a second press cannot double-bill.
class BulkInvoicesScreen extends StatefulWidget {
  const BulkInvoicesScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<BulkInvoicesScreen> createState() => _BulkInvoicesScreenState();
}

typedef _InvoiceData = ({
  List<ClassRoom> classes,
  List<FeeType> types,
  List<FeeStructure> structures,
  List<Invoice> invoices,
  SchoolTerm term,
});

class _BulkInvoicesScreenState extends State<BulkInvoicesScreen> {
  late final FeeAdminRepository _repo = FeeAdminRepository(
    client: widget.client,
  );
  late Future<_InvoiceData> _data = _load();
  bool _busy = false;

  String _classId = '';
  String _term = '';
  String _issueDate = '';
  String _dueDate = '';
  final Set<String> _feeTypeIds = <String>{};
  final Set<String> _structureIds = <String>{};
  BulkReport? _report;

  final Set<String> _voidIds = <String>{};
  final TextEditingController _voidReason = TextEditingController();
  final TextEditingController _search = TextEditingController();
  String _query = '';

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_InvoiceData> _load() async {
    if (!_online) {
      return (
        classes: const <ClassRoom>[],
        types: const <FeeType>[],
        structures: const <FeeStructure>[],
        invoices: const <Invoice>[],
        term: SchoolTerm.fallback,
      );
    }
    final results = await Future.wait<Object>([
      _repo.classes(),
      _repo.feeTypes(),
      _repo.structures(),
      _repo.invoices(),
      _repo.term(),
    ]);
    final term = results[4] as SchoolTerm;
    if (_term.isEmpty) _term = term.label;
    if (_issueDate.isEmpty) _issueDate = term.start;
    if (_dueDate.isEmpty) _dueDate = term.end;
    return (
      classes: results[0] as List<ClassRoom>,
      types: results[1] as List<FeeType>,
      structures: results[2] as List<FeeStructure>,
      invoices: results[3] as List<Invoice>,
      term: term,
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

  bool get _canSubmit =>
      _classId.isNotEmpty &&
      _issueDate.trim().isNotEmpty &&
      _dueDate.trim().isNotEmpty &&
      (_feeTypeIds.isNotEmpty || _structureIds.isNotEmpty);

  Future<void> _generate({required bool dryRun}) async {
    if (!_canSubmit) {
      _snack(
        'Choose a class and at least one charge, then the dates.',
        error: true,
      );
      return;
    }
    setState(() => _busy = true);
    try {
      final report = await _repo.generateInvoices(
        classId: _classId,
        term: _term.trim(),
        issueDate: _issueDate.trim(),
        dueDate: _dueDate.trim(),
        feeTypeIds: _feeTypeIds.toList(),
        structureIds: _structureIds.toList(),
        dryRun: dryRun,
      );
      setState(() => _report = report);
      _snack(
        dryRun
            ? '${report.created} invoice${report.created == 1 ? '' : 's'} would be raised'
            : '${report.created} raised'
                '${report.skipped > 0 ? ', ${report.skipped} already billed' : ''}'
                '${report.failed > 0 ? ', ${report.failed} failed' : ''}',
        error: report.failed > 0 && report.created == 0,
      );
      if (!dryRun) _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _voidSelected() async {
    if (_voidIds.isEmpty) {
      _snack('Select at least one invoice to void.', error: true);
      return;
    }
    if (_voidReason.text.trim().isEmpty) {
      _snack('A reason is required: voiding money is never anonymous.',
          error: true);
      return;
    }
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Void ${_voidIds.length} invoice${_voidIds.length == 1 ? '' : 's'}?'),
        content: const Text(
          'The bills stay in the history with the reason you gave, and stop '
          'counting towards balances. Invoices that already have a payment '
          'recorded are refused — reverse the payment first.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            child: const Text('Void'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    setState(() => _busy = true);
    try {
      final report = await _repo.voidInvoices(
        _voidIds.toList(),
        reason: _voidReason.text.trim(),
      );
      setState(() {
        _voidIds.clear();
        _voidReason.clear();
      });
      _snack(
        '${report.skipped} voided'
        '${report.failed > 0 ? ', ${report.failed} refused' : ''}',
        error: report.failed > 0 && report.skipped == 0,
      );
      _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  void dispose() {
    _voidReason.dispose();
    _search.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 2,
      child: Scaffold(
        appBar: SvScreenHeader(
          title: 'Bulk Invoices',
          subtitle: 'Raise a class & void cancelled bills',
          actions: [
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh),
              onPressed: _busy ? null : _reload,
            ),
          ],
        ),
        body: !_online
            ? const FeeServerNote(
                what: 'Bulk invoicing',
                why:
                    'A whole class is billed on the school server so two '
                    'devices cannot raise the same invoice twice.',
              )
            : Column(
                children: [
                  const TabBar(
                    tabs: [
                      Tab(text: 'Generate'),
                      Tab(text: 'Void'),
                    ],
                  ),
                  Expanded(
                    child: FutureBuilder<_InvoiceData>(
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
                            _generateTab(data),
                            _voidTab(data),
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

  // --- Generate ------------------------------------------------------------

  Widget _generateTab(_InvoiceData data) {
    final structuresForClass = data.structures
        .where((s) =>
            s.active &&
            (_classId.isEmpty ||
                s.classId == FeeStructure.allClasses ||
                s.classId == _classId))
        .toList();
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _classId.isEmpty ? null : _classId,
                  decoration: const InputDecoration(labelText: 'Class'),
                  hint: const Text('Choose a class'),
                  items: [
                    for (final c in data.classes)
                      DropdownMenuItem(
                        value: c.id,
                        child: Text('${c.displayName} · ${c.id}'),
                      ),
                  ],
                  onChanged: (v) => setState(() {
                    _classId = v ?? '';
                    _structureIds.clear();
                  }),
                ),
                const SizedBox(height: 10),
                TextFormField(
                  initialValue: _term,
                  onChanged: (v) => _term = v,
                  decoration: const InputDecoration(labelText: 'Term'),
                ),
                const SizedBox(height: 10),
                Row(
                  children: [
                    Expanded(
                      child: TextFormField(
                        initialValue: _issueDate,
                        onChanged: (v) => _issueDate = v,
                        decoration: const InputDecoration(
                          labelText: 'Issue date',
                          helperText: 'yyyy-mm-dd',
                        ),
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: TextFormField(
                        initialValue: _dueDate,
                        onChanged: (v) => _dueDate = v,
                        decoration: const InputDecoration(
                          labelText: 'Due date',
                          helperText: 'yyyy-mm-dd',
                        ),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 12),
        SvSectionTitle('Catalogue charges'),
        if (data.types.where((t) => t.active).isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 16),
            child: Text('No active fee types. Add them in Fee Types first.'),
          )
        else
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final t in data.types.where((t) => t.active))
                  FilterChip(
                    label: Text('${t.name} · ${svCedis(t.defaultAmount)}'),
                    selected: _feeTypeIds.contains(t.id),
                    onSelected: (v) => setState(() {
                      if (v) {
                        _feeTypeIds.add(t.id);
                      } else {
                        _feeTypeIds.remove(t.id);
                      }
                    }),
                  ),
              ],
            ),
          ),
        const SizedBox(height: 8),
        SvSectionTitle(
          'Published structures',
          trailing: _classId.isEmpty
              ? null
              : Text(
                  _classId,
                  style: Theme.of(context).textTheme.bodySmall,
                ),
        ),
        if (structuresForClass.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 16),
            child: Text(
              'No structures published for this class yet. Pick a class, or '
              'publish structures in Fee Types.',
            ),
          )
        else
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final s in structuresForClass)
                  FilterChip(
                    label: Text('${s.name} · ${svCedis(s.amount)}'),
                    selected: _structureIds.contains(s.id),
                    onSelected: (v) => setState(() {
                      if (v) {
                        _structureIds.add(s.id);
                      } else {
                        _structureIds.remove(s.id);
                      }
                    }),
                  ),
              ],
            ),
          ),
        const SizedBox(height: 16),
        Wrap(
          alignment: WrapAlignment.end,
          spacing: 8,
          runSpacing: 8,
          children: [
            OutlinedButton.icon(
              onPressed: _busy ? null : () => _generate(dryRun: true),
              icon: const Icon(Icons.visibility_outlined, size: 18),
              label: const Text('Preview'),
            ),
            FilledButton.icon(
              onPressed: _busy ? null : () => _generate(dryRun: false),
              icon: const Icon(Icons.receipt_long, size: 18),
              label: const Text('Generate invoices'),
            ),
          ],
        ),
        if (_report != null) ...[
          const SizedBox(height: 16),
          SvSectionTitle(
            _report!.dryRun ? 'Preview' : 'Run report',
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 6),
            child: Text(
              '${_report!.created} created · ${_report!.skipped} skipped · '
              '${_report!.failed} failed',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ),
          for (final row in _report!.results) _resultTile(row),
        ],
        const SizedBox(height: 64),
      ],
    );
  }

  Widget _resultTile(BulkRowResult row) {
    final label = row.invoiceId.isNotEmpty
        ? row.invoiceId
        : row.studentId.isNotEmpty
            ? row.studentId
            : row.id;
    return Card(
      margin: const EdgeInsets.symmetric(horizontal: 12, vertical: 3),
      child: ListTile(
        dense: true,
        leading: Icon(
          row.failed
              ? Icons.error_outline
              : row.status == 'skipped'
                  ? Icons.skip_next_outlined
                  : Icons.check_circle_outline,
          color: row.failed
              ? AppColors.danger
              : row.status == 'skipped'
                  ? AppColors.info
                  : AppColors.success,
        ),
        title: Text(label.isEmpty ? row.status : label),
        subtitle: Text(
          [
            row.classId,
            row.message.isEmpty ? row.status : row.message,
          ].where((e) => e.isNotEmpty).join(' · '),
        ),
        trailing: row.amount == 0 ? null : Text(svCedis(row.amount)),
      ),
    );
  }

  // --- Void ----------------------------------------------------------------

  Widget _voidTab(_InvoiceData data) {
    final query = _query.trim().toLowerCase();
    final invoices = data.invoices.where((inv) {
      if (query.isEmpty) return true;
      return [inv.id, inv.studentId, inv.term, inv.status.name]
          .join(' ')
          .toLowerCase()
          .contains(query);
    }).toList()
      ..sort((a, b) => a.id.compareTo(b.id));
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
          child: Column(
            children: [
              SvSearchField(
                controller: _search,
                hint: 'Search invoice, student or term',
                onChanged: (v) => setState(() => _query = v),
              ),
              const SizedBox(height: 10),
              TextField(
                controller: _voidReason,
                decoration: const InputDecoration(
                  labelText: 'Reason (required)',
                  hintText: 'e.g. Duplicate term run',
                ),
              ),
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerRight,
                child: FilledButton.icon(
                  onPressed: _busy ? null : _voidSelected,
                  style: FilledButton.styleFrom(
                    backgroundColor: AppColors.danger,
                  ),
                  icon: const Icon(Icons.block, size: 18),
                  label: Text('Void selected (${_voidIds.length})'),
                ),
              ),
            ],
          ),
        ),
        const Divider(height: 20),
        Expanded(
          child: invoices.isEmpty
              ? const FeeEmptyNote(
                  icon: Icons.receipt_long_outlined,
                  text: 'No invoices on the server yet. Generate a class run '
                      'on the other tab.',
                )
              : ListView.builder(
                  padding: const EdgeInsets.only(bottom: 64),
                  itemCount: invoices.length,
                  itemBuilder: (context, index) {
                    final inv = invoices[index];
                    return _invoiceTile(inv);
                  },
                ),
        ),
      ],
    );
  }

  Widget _invoiceTile(Invoice inv) {
    final selected = _voidIds.contains(inv.id);
    return Card(
      margin: const EdgeInsets.symmetric(horizontal: 12, vertical: 3),
      child: CheckboxListTile(
        dense: true,
        value: selected,
        onChanged: inv.voided || inv.amountPaid > 0
            ? null
            : (v) => setState(() {
                  if (v == true) {
                    _voidIds.add(inv.id);
                  } else {
                    _voidIds.remove(inv.id);
                  }
                }),
        title: Text(
          '${inv.studentId} · ${svCedis(inv.total)}',
          style: const TextStyle(fontWeight: FontWeight.w600),
        ),
        subtitle: Text(
          [
            inv.id,
            inv.term,
            if (inv.voided) 'void: ${inv.voidReason}'
                else if (inv.amountPaid > 0) 'has a payment — reverse first'
                else '${svCedis(inv.balance)} outstanding',
          ].where((e) => e.isNotEmpty).join(' · '),
        ),
      ),
    );
  }
}
