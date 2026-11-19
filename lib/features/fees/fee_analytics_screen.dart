import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/school_term.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'fee_admin_repository.dart';
import 'fee_admin_widgets.dart';
import 'fee_models.dart';

/// Fee analytics: collected vs outstanding by class and by fee type, the
/// debtor list with its ageing, and the payment trend. Every figure is a
/// projection of the same invoice/payment ledger the parent sees — no
/// analytics table exists to disagree with a bill.
class FeeAnalyticsScreen extends StatefulWidget {
  const FeeAnalyticsScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<FeeAnalyticsScreen> createState() => _FeeAnalyticsScreenState();
}

typedef _AnalyticsData = ({
  FeesOverview overview,
  List<FeeClassRow> classes,
  List<FeeTypeRow> types,
  List<OutstandingBalance> debtors,
  FeePaymentTrends trends,
  List<String> terms,
  SchoolTerm term,
});

class _FeeAnalyticsScreenState extends State<FeeAnalyticsScreen> {
  late final FeeAdminRepository _repo = FeeAdminRepository(
    client: widget.client,
  );
  late Future<_AnalyticsData> _data = _load();
  String _term = '';
  bool _initialised = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_AnalyticsData> _load() async {
    if (!_online) {
      return (
        overview: const FeesOverview(),
        classes: const <FeeClassRow>[],
        types: const <FeeTypeRow>[],
        debtors: const <OutstandingBalance>[],
        trends: const FeePaymentTrends(),
        terms: const <String>[],
        term: SchoolTerm.fallback,
      );
    }
    final structures = await _repo.structures();
    final term = await _repo.term();
    final terms = <String>{
      term.label,
      for (final s in structures)
        if (s.term.isNotEmpty) s.term,
    }.toList()
      ..sort((a, b) => b.compareTo(a));
    if (!_initialised) {
      _initialised = true;
      _term = terms.contains(term.label) ? term.label : '';
    }
    // Fire the five projections together: they read one ledger, so they must
    // be shown as one snapshot.
    final results = await Future.wait<Object>([
      _repo.overview(term: _term),
      _repo.byClass(term: _term),
      _repo.byFeeType(term: _term),
      _repo.outstandingBalances(term: _term),
      _repo.paymentTrends(term: _term),
    ]);
    return (
      overview: results[0] as FeesOverview,
      classes: results[1] as List<FeeClassRow>,
      types: results[2] as List<FeeTypeRow>,
      debtors: results[3] as List<OutstandingBalance>,
      trends: results[4] as FeePaymentTrends,
      terms: terms,
      term: term,
    );
  }

  void _reload() => setState(() => _data = _load());

  void _selectTerm(String? value) {
    setState(() {
      _term = value ?? '';
      _data = _load();
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Fee Analytics',
        subtitle: 'Collected, outstanding & payment trends',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _reload,
          ),
        ],
      ),
      body: !_online
          ? const FeeServerNote(
              what: 'Fee analytics',
              why:
                  'Reports are projected from the school server ledger, so '
                  'every device reads one set of figures.',
            )
          : FutureBuilder<_AnalyticsData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return FeeErrorNote(error: snap.error, onRetry: _reload);
                }
                final data = snap.data!;
                return ListView(
                  padding: const EdgeInsets.only(bottom: 64),
                  children: [
                    _termPicker(data),
                    _overviewSection(data.overview),
                    _classesSection(data.classes),
                    _typesSection(data.types),
                    _debtorsSection(data.debtors),
                    _trendsSection(data.trends),
                  ],
                );
              },
            ),
    );
  }

  Widget _termPicker(_AnalyticsData data) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
      child: DropdownButtonFormField<String>(
        isExpanded: true,
        initialValue: _term.isEmpty ? '' : _term,
        decoration: const InputDecoration(labelText: 'Term'),
        items: [
          const DropdownMenuItem(value: '', child: Text('Every term')),
          for (final t in data.terms)
            DropdownMenuItem(value: t, child: Text(t)),
        ],
        onChanged: _selectTerm,
      ),
    );
  }

  Widget _overviewSection(FeesOverview o) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SvSectionTitle(
          'Overview',
          trailing: o.generatedAt.isEmpty
              ? null
              : Text(
                  o.generatedAt,
                  style: Theme.of(context).textTheme.bodySmall,
                ),
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: LayoutBuilder(
            builder: (context, constraints) {
              final width = constraints.maxWidth;
              final columns = width >= 720 ? 4 : 2;
              final tile = (width - (columns - 1) * 8) / columns;
              return Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  SizedBox(
                    width: tile,
                    child: FeeMoneyStat(
                      label: 'Billed',
                      amount: o.billed,
                      caption: '${o.invoiceCount} invoices',
                    ),
                  ),
                  SizedBox(
                    width: tile,
                    child: FeeMoneyStat(
                      label: 'Collected',
                      amount: o.collected,
                      caption: '${o.collectionRate}% of billed',
                      emphasis: true,
                    ),
                  ),
                  SizedBox(
                    width: tile,
                    child: FeeMoneyStat(
                      label: 'Outstanding',
                      amount: o.outstanding,
                      caption: '${o.studentCount} students',
                    ),
                  ),
                  SizedBox(
                    width: tile,
                    child: FeeMoneyStat(
                      label: 'Overdue',
                      amount: o.overdueAmount,
                      caption: '${o.overdueCount} invoices',
                    ),
                  ),
                ],
              );
            },
          ),
        ),
        const SizedBox(height: 10),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: FeeShareBar(value: o.collected, total: o.billed, height: 10),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 6, 16, 0),
          child: Text(
            '${o.paidCount} paid · ${o.partialCount} partial · '
            '${o.dueCount} due · ${o.overdueCount} overdue',
            style: Theme.of(context).textTheme.bodySmall,
          ),
        ),
      ],
    );
  }

  Widget _classesSection(List<FeeClassRow> rows) {
    if (rows.isEmpty) {
      return const Padding(
        padding: EdgeInsets.only(top: 12),
        child: FeeEmptyNote(
          icon: Icons.school_outlined,
          text: 'No invoices for this term, so there is nothing to compare '
              'by class yet.',
        ),
      );
    }
    final maxBilled = rows
        .map((r) => r.billed)
        .fold<int>(0, (a, b) => a > b ? a : b);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SvSectionTitle('By class'),
        for (final r in rows)
          Card(
            margin: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          r.className.isEmpty ? r.classId : r.className,
                          style: const TextStyle(fontWeight: FontWeight.w700),
                        ),
                      ),
                      Text('${r.students} students'),
                    ],
                  ),
                  const SizedBox(height: 6),
                  Text(
                    'Billed ${svCedis(r.billed)} · collected '
                    '${svCedis(r.collected)} · outstanding '
                    '${svCedis(r.outstanding)}',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                  const SizedBox(height: 6),
                  FeeShareBar(value: r.collected, total: maxBilled),
                  if (r.overdueCount > 0)
                    Padding(
                      padding: const EdgeInsets.only(top: 4),
                      child: Text(
                        '${r.overdueCount} overdue invoice'
                        '${r.overdueCount == 1 ? '' : 's'}',
                        style: TextStyle(color: AppColors.danger, fontSize: 12),
                      ),
                    ),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Widget _typesSection(List<FeeTypeRow> rows) {
    if (rows.isEmpty) {
      return const Padding(
        padding: EdgeInsets.only(top: 12),
        child: FeeEmptyNote(
          icon: Icons.category_outlined,
          text: 'No fee types appear in this term’s bills.',
        ),
      );
    }
    final maxBilled =
        rows.map((r) => r.billed).fold<int>(0, (a, b) => a > b ? a : b);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SvSectionTitle('By fee type'),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 0, 16, 4),
          child: Text(
            'Payments settle an invoice, not a line: collected per type is '
            'allocated in proportion to each line’s share.',
            style: Theme.of(context).textTheme.bodySmall,
          ),
        ),
        for (final r in rows)
          Card(
            margin: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          r.name.isEmpty ? r.feeTypeId : r.name,
                          style: const TextStyle(fontWeight: FontWeight.w700),
                        ),
                      ),
                      Text('${r.lineCount} lines'),
                    ],
                  ),
                  const SizedBox(height: 6),
                  Text(
                    'Billed ${svCedis(r.billed)} · collected '
                    '${svCedis(r.collected)} · outstanding '
                    '${svCedis(r.outstanding)}',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                  const SizedBox(height: 6),
                  FeeShareBar(value: r.collected, total: maxBilled),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Widget _debtorsSection(List<OutstandingBalance> rows) {
    if (rows.isEmpty) {
      return const Padding(
        padding: EdgeInsets.only(top: 12),
        child: FeeEmptyNote(
          icon: Icons.verified_outlined,
          text: 'Nothing outstanding for this term. Every bill is settled.',
        ),
      );
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SvSectionTitle('Outstanding balances',
            trailing: Text('${rows.length} students')),
        for (final r in rows)
          Card(
            margin: const EdgeInsets.symmetric(horizontal: 12, vertical: 3),
            child: ListTile(
              dense: true,
              title: Text(
                '${r.studentName} · ${r.className}',
                style: const TextStyle(fontWeight: FontWeight.w600),
              ),
              subtitle: Text(
                [
                  r.studentId,
                  if (r.oldestDueDate.isNotEmpty) 'oldest due ${r.oldestDueDate}',
                  if (r.daysOverdue > 0) '${r.daysOverdue} days overdue',
                ].join(' · '),
              ),
              trailing: Column(
                mainAxisAlignment: MainAxisAlignment.center,
                crossAxisAlignment: CrossAxisAlignment.end,
                children: [
                  Text(
                    svCedis(r.outstanding),
                    style: const TextStyle(fontWeight: FontWeight.w700),
                  ),
                  Text(r.ageing, style: const TextStyle(fontSize: 11)),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Widget _trendsSection(FeePaymentTrends trends) {
    final maxMonth = trends.months
        .map((m) => m.collected)
        .fold<int>(0, (a, b) => a > b ? a : b);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SvSectionTitle(
          'Payment trends',
          trailing: Text(svCedis(trends.total)),
        ),
        if (trends.months.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(horizontal: 16),
            child: Text('No payments recorded in this window yet.'),
          )
        else
          for (final m in trends.months)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 4),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Expanded(child: Text(m.month)),
                      Text(
                        '${svCedis(m.collected)} · ${m.payments} '
                        'payment${m.payments == 1 ? '' : 's'}',
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                    ],
                  ),
                  const SizedBox(height: 4),
                  FeeShareBar(value: m.collected, total: maxMonth, height: 6),
                ],
              ),
            ),
        if (trends.methods.isNotEmpty) ...[
          const SvSectionTitle('By channel'),
          for (final m in trends.methods)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 2, 16, 2),
              child: Row(
                children: [
                  Expanded(child: Text(m.label)),
                  Text(
                    '${svCedis(m.collected)} · ${m.payments}',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ],
              ),
            ),
        ],
      ],
    );
  }
}
