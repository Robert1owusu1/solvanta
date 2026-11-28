import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/billing.dart';
import '../../core/models/capabilities.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';

/// Super-admin "Plans & Pricing" (Phase 4). The platform ships in **testing**
/// mode — free for everyone, usage still counted — and this screen is where the
/// super admin later turns pricing on and shapes the plans. Talks to the server
/// directly ([ApiClient]).
class PlansScreen extends StatefulWidget {
  const PlansScreen({super.key, this.client});

  final ApiClient? client;

  @override
  State<PlansScreen> createState() => _PlansScreenState();
}

/// The features shown as per-plan toggles (the ones an independent teacher can
/// actually be granted or denied).
const _togglableFeatures = <String, String>{
  Feature.markingAi: 'AI marking',
  Feature.scoresManual: 'Manual scores',
  Feature.scoresBulkUpload: 'Bulk score upload',
  Feature.scoreSheet: 'Score sheet',
  Feature.exportXlsx: 'Excel export',
  Feature.exportPdf: 'PDF export',
  Feature.questionBank: 'Question bank',
  Feature.aiQuestionGen: 'AI question generator',
  Feature.analyticsClass: 'Class analytics',
};

class _PlansScreenState extends State<PlansScreen> {
  ApiClient get _api => widget.client ?? ApiClient();
  bool get _online => widget.client != null || ApiClient.isConfigured;

  late Future<(PlatformSettings, List<Plan>, List<TopupPack>)> _data =
      _online ? _load() : Future.error('offline');

  Future<(PlatformSettings, List<Plan>, List<TopupPack>)> _load() async {
    final s = PlatformSettings.fromJson(
        await _api.get('/api/platform/billing') as Map<String, dynamic>);
    final plans = (await _api.get('/api/plans') as List)
        .cast<Map<String, dynamic>>()
        .map(Plan.fromJson)
        .toList();
    final packs = (await _api.get('/api/platform/billing/packs') as List)
        .cast<Map<String, dynamic>>()
        .map(TopupPack.fromJson)
        .toList();
    return (s, plans, packs);
  }

  void _reload() => setState(() => _data = _load());

  void _snack(String m, {bool error = false}) {
    if (mounted) svSnack(context, m, error: error);
  }

  Future<void> _saveSettings(PlatformSettings s, {PlatformSettings? before}) async {
    final turningOn = s.isLive &&
        s.enforcementEnabled &&
        !(before != null && before.isLive && before.enforcementEnabled);
    if (turningOn &&
        !await svConfirm(context,
            title: 'Start charging?',
            message:
                'Live mode with enforcement on means real Paystack charges, plan limits '
                'and credit deductions from ${s.liveStartDate.isEmpty ? 'now' : s.liveStartDate}. '
                'Check the go-live checklist in docs/PAYMENTS.md first.',
            confirmLabel: 'Start charging')) {
      return;
    }
    try {
      await _api.put('/api/platform/billing', s.toJson());
      _snack('Billing settings saved.');
      _reload();
    } on ApiException catch (e) {
      _snack(e.message, error: true);
    }
  }

  Future<void> _savePlan(Plan p, {bool create = false}) async {
    try {
      if (create) {
        await _api.post('/api/plans', p.toJson());
      } else {
        await _api.put('/api/plans/${p.id}', p.toJson());
      }
      if (mounted) Navigator.of(context).pop();
      _snack('Plan saved.');
      _reload();
    } on ApiException catch (e) {
      _snack(e.message, error: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
          title: 'Plans & Pricing', subtitle: 'Platform billing (super admin)'),
      floatingActionButton: _online
          ? FloatingActionButton.extended(
              onPressed: () => _editPlan(
                  const Plan(id: '', name: 'New plan', kind: 'independent'),
                  create: true),
              icon: const Icon(Icons.add),
              label: const Text('New plan'),
            )
          : null,
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Server required',
              message: 'Plans & pricing live on the server.')
          : FutureBuilder<(PlatformSettings, List<Plan>, List<TopupPack>)>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const SvListSkeleton();
                }
                if (snap.hasError) {
                  return SvErrorState(
                      message: 'Could not load plans', onRetry: _reload);
                }
                final (settings, plans, packs) = snap.data!;
                return ListView(
                  padding: const EdgeInsets.fromLTRB(16, 16, 16, 90),
                  children: [
                    _billingCard(settings),
                    const SizedBox(height: 18),
                    Text('Plans',
                        style: TextStyle(
                            fontWeight: FontWeight.w700, color: AppColors.ink)),
                    const SizedBox(height: 8),
                    for (final p in plans) _planCard(p),
                    const SizedBox(height: 18),
                    Row(children: [
                      Expanded(
                        child: Text('Top-up packs',
                            style: TextStyle(
                                fontWeight: FontWeight.w700,
                                color: AppColors.ink)),
                      ),
                      TextButton.icon(
                        onPressed: () => _editPack(null),
                        icon: const Icon(Icons.add),
                        label: const Text('New pack'),
                      ),
                    ]),
                    if (packs.isEmpty)
                      Text('No packs yet. Schools and teachers cannot buy credits until you add one.',
                          style: TextStyle(fontSize: 12, color: AppColors.muted)),
                    for (final p in packs) _packTile(p),
                  ],
                );
              },
            ),
    );
  }

  Widget _billingCard(PlatformSettings s) {
    final charging = s.isLive && s.enforcementEnabled;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('Billing mode',
                style: TextStyle(
                    fontWeight: FontWeight.w700, color: AppColors.ink)),
            const SizedBox(height: 8),
            SegmentedButton<String>(
              segments: const [
                ButtonSegment(value: 'testing', label: Text('Testing (free)')),
                ButtonSegment(value: 'live', label: Text('Live')),
              ],
              selected: {s.billingMode},
              showSelectedIcon: false,
              onSelectionChanged: (sel) => _saveSettings(
                  s.copyWith(billingMode: sel.first), before: s),
            ),
            SwitchListTile(
              contentPadding: EdgeInsets.zero,
              value: s.enforcementEnabled,
              onChanged: (v) =>
                  _saveSettings(s.copyWith(enforcementEnabled: v), before: s),
              title: const Text('Enforcement'),
              subtitle: const Text(
                  'Master switch for Paystack charges, plan limits and credit deductions'),
            ),
            Text(
              charging
                  ? 'Charging from ${s.liveStartDate.isEmpty ? 'now' : s.liveStartDate} · grace ${s.graceDays} days'
                  : 'Free for everyone: no charges, limits or credit deductions. Usage is still counted.',
              style: TextStyle(
                  fontSize: 12,
                  color: charging ? AppColors.warning : AppColors.body),
            ),
            const SizedBox(height: 8),
            Text(
              'Independent teachers pay by Paystack. School plans are arranged '
              'with sales and activated here; schools buy only credit top-ups.',
              style: TextStyle(
                  fontSize: 12,
                  fontStyle: FontStyle.italic,
                  color: AppColors.muted),
            ),
            const SizedBox(height: 8),
            OutlinedButton.icon(
              onPressed: () => _editSettings(s),
              icon: const Icon(Icons.tune),
              label: const Text('Credits, dunning & sales contact'),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _editSettings(PlatformSettings s) async {
    final c = {
      'ai': TextEditingController(text: pesewasToInput(s.aiCreditPricePesewas)),
      'expert': TextEditingController(
          text: pesewasToInput(s.expertReviewCreditPricePesewas)),
      'sla': TextEditingController(text: '${s.expertReviewSlaHours}'),
      'low': TextEditingController(text: '${s.lowCreditThreshold}'),
      'grace': TextEditingController(text: '${s.graceDays}'),
      'dunning': TextEditingController(text: s.dunningDays),
      'start': TextEditingController(text: s.liveStartDate),
      'phone': TextEditingController(text: s.salesPhone),
      'whatsapp': TextEditingController(text: s.salesWhatsapp),
      'email': TextEditingController(text: s.salesEmail),
    };
    var topups = s.schoolTopupEnabled;
    Widget field(String key, String label, {TextInputType? type}) => Padding(
          padding: const EdgeInsets.only(bottom: 8),
          child: TextField(
              controller: c[key],
              keyboardType: type,
              decoration: InputDecoration(labelText: label)),
        );
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (ctx) => Padding(
        padding: EdgeInsets.only(
            bottom: MediaQuery.of(ctx).viewInsets.bottom,
            left: 16,
            right: 16,
            top: 16),
        child: StatefulBuilder(
          builder: (ctx, setSheet) => SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text('Billing settings',
                    style: TextStyle(fontSize: 18, fontWeight: FontWeight.w700)),
                const SizedBox(height: 12),
                field('start', 'Live start date (yyyy-MM-dd, empty = now)'),
                field('grace', 'Grace days after a failed renewal',
                    type: TextInputType.number),
                field('dunning', 'Retry days after failure (e.g. 1,3,5)'),
                field('ai', 'AI credit price (GHS, for reference/grants)',
                    type: const TextInputType.numberWithOptions(decimal: true)),
                field('expert', 'Expert review credit price (GHS)',
                    type: const TextInputType.numberWithOptions(decimal: true)),
                field('sla', 'Expert review SLA (hours)',
                    type: TextInputType.number),
                field('low', 'Low-credit warning threshold',
                    type: TextInputType.number),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  value: topups,
                  onChanged: (v) => setSheet(() => topups = v),
                  title: const Text('Schools may buy credit top-ups'),
                ),
                field('phone', 'Sales phone'),
                field('whatsapp', 'Sales WhatsApp number'),
                field('email', 'Sales email'),
                const SizedBox(height: 8),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed: () {
                      final ai = parseGhsToPesewas(c['ai']!.text);
                      final expert = parseGhsToPesewas(c['expert']!.text);
                      final start = c['start']!.text.trim();
                      if (ai == null || expert == null) {
                        _snack('Enter prices like 2 or 2.50', error: true);
                        return;
                      }
                      if (start.isNotEmpty &&
                          !RegExp(r'^\d{4}-\d{2}-\d{2}$').hasMatch(start)) {
                        _snack('Start date must be yyyy-MM-dd', error: true);
                        return;
                      }
                      Navigator.of(ctx).pop();
                      _saveSettings(
                          s.copyWith(
                            liveStartDate: start,
                            graceDays: int.tryParse(c['grace']!.text.trim()) ?? s.graceDays,
                            dunningDays: c['dunning']!.text.trim(),
                            aiCreditPricePesewas: ai,
                            expertReviewCreditPricePesewas: expert,
                            expertReviewSlaHours:
                                int.tryParse(c['sla']!.text.trim()) ?? s.expertReviewSlaHours,
                            lowCreditThreshold:
                                int.tryParse(c['low']!.text.trim()) ?? s.lowCreditThreshold,
                            schoolTopupEnabled: topups,
                            salesPhone: c['phone']!.text.trim(),
                            salesWhatsapp: c['whatsapp']!.text.trim(),
                            salesEmail: c['email']!.text.trim(),
                          ),
                          before: s);
                    },
                    child: const Text('Save settings'),
                  ),
                ),
                const SizedBox(height: 16),
              ],
            ),
          ),
        ),
      ),
    );
    for (final ctl in c.values) {
      ctl.dispose();
    }
  }

  Widget _packTile(TopupPack p) => Card(
        child: ListTile(
          title: Text(p.name, style: const TextStyle(fontWeight: FontWeight.w700)),
          subtitle: Text('${p.credits} ${creditTypeLabel(p.creditType).toLowerCase()} · '
              '${formatGhs(p.pricePesewas)} · ${p.audience}'
              '${p.active ? '' : ' · inactive'}'),
          trailing: Row(mainAxisSize: MainAxisSize.min, children: [
            IconButton(
                tooltip: 'Edit',
                icon: const Icon(Icons.edit_outlined),
                onPressed: () => _editPack(p)),
            IconButton(
                tooltip: 'Delete',
                icon: const Icon(Icons.delete_outline),
                onPressed: () => _deletePack(p)),
          ]),
        ),
      );

  Future<void> _deletePack(TopupPack p) async {
    if (!await svConfirm(context,
        title: 'Delete ${p.name}?',
        message: 'Nobody can buy it after this. Credits already bought are kept.',
        confirmLabel: 'Delete')) {
      return;
    }
    try {
      await _api.delete('/api/platform/billing/packs/${p.id}');
      _snack('Pack deleted.');
      _reload();
    } on ApiException catch (e) {
      _snack(e.message, error: true);
    }
  }

  Future<void> _editPack(TopupPack? pack) async {
    final name = TextEditingController(text: pack?.name ?? '');
    final credits = TextEditingController(text: '${pack?.credits ?? 50}');
    final price = TextEditingController(
        text: pack == null ? '' : pesewasToInput(pack.pricePesewas));
    var type = pack?.creditType ?? aiMarkingCredit;
    var audience = pack?.audience ?? 'both';
    var active = pack?.active ?? true;
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (ctx) => Padding(
        padding: EdgeInsets.only(
            bottom: MediaQuery.of(ctx).viewInsets.bottom,
            left: 16,
            right: 16,
            top: 16),
        child: StatefulBuilder(
          builder: (ctx, setSheet) => SingleChildScrollView(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(pack == null ? 'New top-up pack' : 'Edit top-up pack',
                    style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w700)),
                const SizedBox(height: 12),
                TextField(
                    controller: name,
                    decoration: const InputDecoration(labelText: 'Name')),
                const SizedBox(height: 10),
                SegmentedButton<String>(
                  segments: const [
                    ButtonSegment(value: aiMarkingCredit, label: Text('AI marking')),
                    ButtonSegment(value: expertReviewCredit, label: Text('Expert review')),
                  ],
                  selected: {type},
                  showSelectedIcon: false,
                  onSelectionChanged: (v) => setSheet(() => type = v.first),
                ),
                const SizedBox(height: 10),
                Row(children: [
                  Expanded(
                    child: TextField(
                        controller: credits,
                        keyboardType: TextInputType.number,
                        decoration: const InputDecoration(labelText: 'Credits')),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: TextField(
                        controller: price,
                        keyboardType:
                            const TextInputType.numberWithOptions(decimal: true),
                        decoration: const InputDecoration(labelText: 'Price (GHS)')),
                  ),
                ]),
                const SizedBox(height: 10),
                SegmentedButton<String>(
                  segments: const [
                    ButtonSegment(value: 'both', label: Text('Everyone')),
                    ButtonSegment(value: 'school', label: Text('Schools')),
                    ButtonSegment(value: 'independent', label: Text('Teachers')),
                  ],
                  selected: {audience},
                  showSelectedIcon: false,
                  onSelectionChanged: (v) => setSheet(() => audience = v.first),
                ),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  value: active,
                  onChanged: (v) => setSheet(() => active = v),
                  title: const Text('Active'),
                ),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed: () async {
                      final n = int.tryParse(credits.text.trim());
                      final pesewas = parseGhsToPesewas(price.text);
                      if (name.text.trim().isEmpty ||
                          n == null ||
                          n <= 0 ||
                          pesewas == null ||
                          pesewas <= 0) {
                        _snack('Name, credits and a positive price are required',
                            error: true);
                        return;
                      }
                      final body = TopupPack(
                        id: pack?.id ?? '',
                        name: name.text.trim(),
                        description: pack?.description ?? '',
                        creditType: type,
                        credits: n,
                        pricePesewas: pesewas,
                        audience: audience,
                        active: active,
                        sortOrder: pack?.sortOrder ?? 0,
                      ).toJson();
                      try {
                        if (pack == null) {
                          await _api.post('/api/platform/billing/packs', body);
                        } else {
                          await _api.put('/api/platform/billing/packs/${pack.id}', body);
                        }
                        if (ctx.mounted) Navigator.of(ctx).pop();
                        _snack('Pack saved.');
                        _reload();
                      } on ApiException catch (e) {
                        _snack(e.message, error: true);
                      }
                    },
                    child: const Text('Save pack'),
                  ),
                ),
                const SizedBox(height: 16),
              ],
            ),
          ),
        ),
      ),
    );
    name.dispose();
    credits.dispose();
    price.dispose();
  }

  Widget _planCard(Plan p) {
    // Live preview for a teacher with 45 students.
    const sample = 45;
    final month = formatGhs(p.pricePerStudentMonth * sample);
    final term = formatGhs(p.pricePerStudentTerm * sample);
    return Card(
      child: ListTile(
        title: Text(p.name,
            style: const TextStyle(fontWeight: FontWeight.w700)),
        subtitle: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('${p.kind}${p.isFreeTier ? ' · free tier' : ''}'
                '${p.active ? '' : ' · inactive'}'),
            Text('A teacher with $sample students pays $month / month or $term / term',
                style: TextStyle(fontSize: 12, color: AppColors.body)),
          ],
        ),
        trailing: const Icon(Icons.edit_outlined),
        onTap: () => _editPlan(p),
      ),
    );
  }

  Future<void> _editPlan(Plan plan, {bool create = false}) async {
    final name = TextEditingController(text: plan.name);
    final month =
        TextEditingController(text: pesewasToInput(plan.pricePerStudentMonth));
    final term =
        TextEditingController(text: pesewasToInput(plan.pricePerStudentTerm));
    final aiIncluded =
        TextEditingController(text: '${plan.aiCreditsIncluded}');
    final expertIncluded =
        TextEditingController(text: '${plan.expertReviewCreditsIncluded}');
    final maxStudents = TextEditingController(
        text: plan.limits['max_students']?.toString() ?? '');
    final features = {..._togglableFeatures.keys.fold<Map<String, bool>>(
        {}, (m, k) => m..[k] = plan.includes(k))};
    var active = plan.active;
    var kind = plan.kind.isEmpty ? 'independent' : plan.kind;
    var freeTier = plan.isFreeTier;

    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (ctx) => Padding(
        padding: EdgeInsets.only(
            bottom: MediaQuery.of(ctx).viewInsets.bottom,
            left: 16,
            right: 16,
            top: 16),
        child: StatefulBuilder(
          builder: (ctx, setSheet) => SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(create ? 'New plan' : 'Edit plan',
                    style: const TextStyle(
                        fontSize: 18, fontWeight: FontWeight.w700)),
                const SizedBox(height: 12),
                TextField(
                    controller: name,
                    decoration: const InputDecoration(labelText: 'Name')),
                const SizedBox(height: 10),
                if (create) ...[
                  Text('Who the plan is for',
                      style: TextStyle(fontSize: 12, color: AppColors.body)),
                  const SizedBox(height: 6),
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(
                          value: 'independent',
                          label: Text('Independent teacher')),
                      ButtonSegment(value: 'school', label: Text('School')),
                    ],
                    selected: {kind},
                    showSelectedIcon: false,
                    onSelectionChanged: (sel) =>
                        setSheet(() => kind = sel.first),
                  ),
                  const SizedBox(height: 10),
                ],
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  value: freeTier,
                  onChanged: (v) => setSheet(() => freeTier = v),
                  title: const Text('Free tier (self-serve, price ignored)'),
                ),
                Row(children: [
                  Expanded(
                    child: TextField(
                      controller: month,
                      keyboardType:
                          const TextInputType.numberWithOptions(decimal: true),
                      decoration: const InputDecoration(
                          labelText: 'GHS / student / month'),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: TextField(
                      controller: term,
                      keyboardType:
                          const TextInputType.numberWithOptions(decimal: true),
                      decoration: const InputDecoration(
                          labelText: 'GHS / student / term'),
                    ),
                  ),
                ]),
                const SizedBox(height: 10),
                TextField(
                  controller: maxStudents,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Max students',
                    hintText: 'Leave empty for unlimited',
                  ),
                ),
                const SizedBox(height: 10),
                Row(children: [
                  Expanded(
                    child: TextField(
                      controller: aiIncluded,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(
                          labelText: 'AI credits / period'),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: TextField(
                      controller: expertIncluded,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(
                          labelText: 'Expert credits / period'),
                    ),
                  ),
                ]),
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  value: active,
                  onChanged: (v) => setSheet(() => active = v),
                  title: const Text('Active'),
                ),
                const Divider(),
                Text('Features included',
                    style: TextStyle(
                        fontWeight: FontWeight.w700, color: AppColors.ink)),
                for (final e in _togglableFeatures.entries)
                  CheckboxListTile(
                    contentPadding: EdgeInsets.zero,
                    dense: true,
                    value: features[e.key] ?? false,
                    onChanged: (v) =>
                        setSheet(() => features[e.key] = v ?? false),
                    title: Text(e.value),
                  ),
                const SizedBox(height: 12),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton(
                    onPressed: () {
                      final ms = int.tryParse(maxStudents.text.trim());
                      final priceMonth = parseGhsToPesewas(month.text);
                      final priceTerm = parseGhsToPesewas(term.text);
                      if (priceMonth == null || priceTerm == null) {
                        _snack('Enter prices like 12 or 12.50', error: true);
                        return;
                      }
                      final aiCredits =
                          int.tryParse(aiIncluded.text.trim()) ?? 0;
                      final expertCredits =
                          int.tryParse(expertIncluded.text.trim()) ?? 0;
                      // Keep every other limit; only max_students is edited
                      // here (null when empty → unlimited).
                      final limits = <String, int?>{
                        ...plan.limits,
                        'max_students': ms,
                      };
                      // Editing keeps the plan's id and kind; creating uses the
                      // chosen kind.
                      final updated = create
                          ? Plan(
                              id: '',
                              name: name.text.trim(),
                              kind: kind,
                              isFreeTier: freeTier,
                              active: active,
                              pricePerStudentMonth: priceMonth,
                              pricePerStudentTerm: priceTerm,
                              features: features,
                              limits: limits,
                              aiCreditsIncluded: aiCredits,
                              expertReviewCreditsIncluded: expertCredits,
                            )
                          : plan.copyWith(
                              name: name.text.trim(),
                              isFreeTier: freeTier,
                              active: active,
                              pricePerStudentMonth: priceMonth,
                              pricePerStudentTerm: priceTerm,
                              features: features,
                              limits: limits,
                              aiCreditsIncluded: aiCredits,
                              expertReviewCreditsIncluded: expertCredits,
                            );
                      _savePlan(updated, create: create);
                    },
                    child: const Text('Save plan'),
                  ),
                ),
                const SizedBox(height: 16),
              ],
            ),
          ),
        ),
      ),
    );
    name.dispose();
    month.dispose();
    term.dispose();
    maxStudents.dispose();
    aiIncluded.dispose();
    expertIncluded.dispose();
  }
}
