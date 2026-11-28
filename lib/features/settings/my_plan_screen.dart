import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/api/remote_data_source.dart';
import '../../core/models/billing.dart';
import '../../core/models/capabilities.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../billing/credits_screen.dart';
import '../billing/paystack_checkout.dart';

/// The independent teacher's "My Plan" screen.
///
/// It shows the plan the workspace is actually on, what that plan includes,
/// this month's usage against the limits, and the plans the owner may move to
/// themselves. It talks to the server directly ([RemoteDataSource]) so the
/// figures are the server's, not a local guess.
class MyPlanScreen extends StatefulWidget {
  const MyPlanScreen({super.key, this.remote});

  final RemoteDataSource? remote;

  @override
  State<MyPlanScreen> createState() => _MyPlanScreenState();
}

/// Display names for the gated feature catalogue. The plan itself stores the
/// stable keys; this is only the label a teacher reads.
const _featureLabels = <String, String>{
  Feature.studentsRegister: 'Register students',
  Feature.studentsBulkImport: 'Bulk-import students',
  Feature.classesManage: 'Manage classes',
  Feature.assessmentsCreate: 'Create assessments',
  Feature.markingAi: 'AI marking',
  Feature.scoresManual: 'Manual score entry',
  Feature.scoresBulkUpload: 'Bulk score upload',
  Feature.scoreSheet: 'Score sheet',
  Feature.exportXlsx: 'Excel export',
  Feature.exportPdf: 'PDF export',
  Feature.questionBank: 'Question bank',
  Feature.aiQuestionGen: 'AI question generator',
  Feature.analyticsClass: 'Class analytics',
  Feature.transferToSchool: 'Transfer to a school',
  Feature.teamManage: 'Manage your teaching team',
};

const _limitLabels = <String, String>{
  'max_students': 'Students',
  'max_classes': 'Classes',
  'max_teachers': 'Teachers (including you)',
  'ai_pages_per_month': 'AI-marked pages / month',
  'exports_per_month': 'Exports / month',
};

class _MyPlanScreenState extends State<MyPlanScreen> {
  RemoteDataSource get _remote => widget.remote ?? RemoteDataSource();
  bool get _online => widget.remote != null || ApiClient.isConfigured;

  late Future<MyBilling> _data = _online ? _load() : Future.error('offline');
  String _cycle = 'month';
  bool _busy = false;

  Future<MyBilling> _load() async {
    final billing = await _remote.myBilling();
    Capabilities.applyBilling(billing);
    return billing;
  }

  void _reload() => setState(() => _data = _load());

  void _snack(String message, {bool error = false}) {
    if (mounted) svSnack(context, message, error: error);
  }

  Future<void> _choose(MyBilling billing, Plan plan) async {
    if (_busy || plan.id == billing.plan.id) return;
    // A display estimate only; the server recomputes the amount from its own
    // student count and the catalogue before Paystack is opened.
    final amount = _cycle == 'term'
        ? plan.pricePerStudentTerm * billing.peakStudents
        : plan.pricePerStudentMonth * billing.peakStudents;
    final charge = plan.isPaid && billing.enforced;
    final ok = await svConfirm(
      context,
      title: 'Move to ${plan.name}?',
      message: charge
          ? 'About ${formatGhs(amount)} for ${billing.peakStudents} student(s) '
              'per $_cycle. You will pay securely with Paystack (card or mobile '
              'money) and the plan activates once Paystack confirms.'
          : plan.isPaid
              ? 'Billing is still in testing, so this change is free for now. '
                  'It becomes a ${formatGhs(amount)} / $_cycle charge for '
                  '${billing.peakStudents} student(s) once live billing starts.'
              : 'The free plan has no charge. You can move to a paid plan later.',
      confirmLabel: charge ? 'Continue to payment' : 'Confirm',
    );
    if (!ok || !mounted) return;

    setState(() => _busy = true);
    final outcome = await runPaystackCheckout(context,
        remote: _remote, planId: plan.id, billingCycle: _cycle);
    if (!mounted) return;
    setState(() => _busy = false);
    switch (outcome) {
      case CheckoutOutcome.succeeded:
        _snack('Your plan is now ${plan.name}.');
      case CheckoutOutcome.pending:
        _snack('Waiting for Paystack to confirm. Your plan updates automatically.');
      case CheckoutOutcome.failed:
      case CheckoutOutcome.cancelled:
        break;
    }
    _reload();
  }

  void _openCredits() => Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => CreditsScreen(remote: widget.remote)));

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'My Plan',
        subtitle: 'What you are on, what it includes, and upgrades',
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Server required',
              message: 'Your plan lives on the server. Connect to see it.',
            )
          : FutureBuilder<MyBilling>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const SvListSkeleton();
                }
                if (snap.hasError || snap.data == null) {
                  return SvErrorState(
                      message: 'Could not load your plan', onRetry: _reload);
                }
                return _content(snap.data!);
              },
            ),
    );
  }

  Widget _content(MyBilling b) {
    final plan = b.plan;
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
      children: [
        _currentPlanCard(b),
        if (b.isTesting) ...[
          const SizedBox(height: 12),
          _notice(
            'Testing — free access',
            'Every feature is open while we test. Usage is still counted so '
                'pricing can be set from real numbers.',
            AppColors.success,
          ),
        ],
        if (!b.isTesting && !b.liveOn && b.liveStartDate.isNotEmpty) ...[
          const SizedBox(height: 12),
          _notice(
            'Paid billing starts ${b.liveStartDate}',
            'Until then everything stays free. From that date your plan '
                '(${plan.name}) applies.',
            AppColors.warning,
          ),
        ],
        const SizedBox(height: 12),
        _creditsCard(b),
        const SizedBox(height: 18),
        const SvSectionTitle('What this plan includes'),
        _featuresCard(plan),
        const SizedBox(height: 18),
        const SvSectionTitle('This month'),
        _usageCard(b),
        const SizedBox(height: 18),
        const SvSectionTitle('Your limits'),
        _limitsCard(plan),
        if (b.availablePlans.isNotEmpty && b.canManagePlan) ...[
          const SizedBox(height: 18),
          Row(
            children: [
              const Expanded(child: SvSectionTitle('Plans you can move to')),
              if (b.availablePlans.any((p) => p.isPaid))
                SegmentedButton<String>(
                  segments: const [
                    ButtonSegment(value: 'month', label: Text('Monthly')),
                    ButtonSegment(value: 'term', label: Text('Termly')),
                  ],
                  selected: {_cycle},
                  showSelectedIcon: false,
                  onSelectionChanged: (v) => setState(() => _cycle = v.first),
                ),
            ],
          ),
          const SizedBox(height: 8),
          for (final p in b.availablePlans) _planCard(b, p),
          const SizedBox(height: 8),
          Text(
            b.enforced
                ? 'Payments are processed securely by Paystack (card and mobile '
                    'money). SOLVANTA never sees your card details.'
                : 'Plans can be changed freely during testing.',
            style: TextStyle(fontSize: 11.5, color: AppColors.muted),
          ),
        ],
        if (!b.canManagePlan) ...[
          const SizedBox(height: 18),
          _notice(
            'Your school manages this plan',
            'School plans are arranged with our sales team. Ask your school '
                'administrator, or contact sales below.',
            AppColors.info,
          ),
          const SizedBox(height: 10),
          ContactSalesButtons(sales: b.sales),
        ],
      ],
    );
  }

  Widget _currentPlanCard(MyBilling b) {
    final plan = b.plan;
    final statusColor = b.isTesting
        ? AppColors.success
        : b.subscriptionStatus == 'past_due'
            ? AppColors.warning
            : b.subscriptionStatus == 'cancelled'
                ? AppColors.danger
                : AppColors.brand;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(plan.name,
                      style: const TextStyle(
                          fontSize: 18, fontWeight: FontWeight.w700)),
                ),
                Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
                  decoration: BoxDecoration(
                    color: statusColor.withValues(alpha: .12),
                    borderRadius: BorderRadius.circular(20),
                  ),
                  child: Text(b.statusLabel,
                      style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w700,
                          color: statusColor)),
                ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              plan.isFreeTier
                  ? 'Free plan'
                  : '${formatGhs(plan.pricePerStudentMonth)} / student / month · '
                      '${formatGhs(plan.pricePerStudentTerm)} / student / term',
              style: TextStyle(fontSize: 12.5, color: AppColors.body),
            ),
            if (b.periodEnd.isNotEmpty) ...[
              const SizedBox(height: 4),
              Text('Current period ends ${b.periodEnd}',
                  style: TextStyle(fontSize: 11.5, color: AppColors.muted)),
            ],
            if (b.previewMonthPesewas > 0 || b.previewTermPesewas > 0) ...[
              const SizedBox(height: 8),
              Text(
                'For your ${b.peakStudents} student(s): '
                '${formatGhs(b.previewMonthPesewas)} / month or '
                '${formatGhs(b.previewTermPesewas)} / term',
                style: TextStyle(fontSize: 12, color: AppColors.body),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _creditsCard(MyBilling b) {
    final ai = b.wallet.of(aiMarkingCredit);
    final expert = b.wallet.of(expertReviewCredit);
    return Card(
      child: ListTile(
        leading: Icon(Icons.auto_awesome,
            color: b.wallet.low && b.enforced ? AppColors.warning : AppColors.brand),
        title: Text('${ai.available} AI marking · ${expert.available} expert review credits'),
        subtitle: Text(b.canBuyCredits
            ? 'Buy top-ups and see your payment history'
            : 'See balances and payment history'),
        trailing: const Icon(Icons.chevron_right),
        onTap: _openCredits,
      ),
    );
  }

  Widget _featuresCard(Plan plan) {
    final included = <String>[];
    final excluded = <String>[];
    for (final entry in _featureLabels.entries) {
      (plan.includes(entry.key) ? included : excluded).add(entry.value);
    }
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (included.isEmpty)
              Text('No features are included on this plan.',
                  style: TextStyle(color: AppColors.body))
            else
              Wrap(
                spacing: 8,
                runSpacing: 8,
                children: [
                  for (final f in included)
                    Chip(
                      avatar: Icon(Icons.check_circle,
                          size: 16, color: AppColors.success),
                      label: Text(f, style: const TextStyle(fontSize: 12)),
                    ),
                ],
              ),
            if (excluded.isNotEmpty) ...[
              const SizedBox(height: 10),
              Text('Not included: ${excluded.join(', ')}',
                  style: TextStyle(fontSize: 11.5, color: AppColors.muted)),
            ],
          ],
        ),
      ),
    );
  }

  Widget _usageCard(MyBilling b) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Wrap(
          spacing: 24,
          runSpacing: 12,
          children: [
            _stat('Students', '${b.peakStudents}'),
            _stat('Classes', '${b.classes}'),
            _stat('Teachers', '${b.teachers}'),
            _stat('AI pages', '${b.aiPages}'),
            _stat('Exports', '${b.exports}'),
          ],
        ),
      ),
    );
  }

  Widget _stat(String label, String value) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(value,
              style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w700)),
          Text(label,
              style: TextStyle(fontSize: 11.5, color: AppColors.muted)),
        ],
      );

  Widget _limitsCard(Plan plan) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          children: [
            for (final entry in _limitLabels.entries)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 5),
                child: Row(
                  children: [
                    Expanded(
                        child: Text(entry.value,
                            style: TextStyle(color: AppColors.body))),
                    Text(plan.limitLabel(entry.key),
                        style: const TextStyle(fontWeight: FontWeight.w700)),
                  ],
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _planCard(MyBilling billing, Plan plan) {
    final current = plan.id == billing.plan.id;
    final amount = _cycle == 'term'
        ? plan.pricePerStudentTerm * billing.peakStudents
        : plan.pricePerStudentMonth * billing.peakStudents;
    final included = plan.includedFeatures.length;
    return Card(
      child: ListTile(
        contentPadding: const EdgeInsets.fromLTRB(16, 8, 12, 8),
        title: Row(
          children: [
            Expanded(
              child: Text(plan.name,
                  style: const TextStyle(fontWeight: FontWeight.w700)),
            ),
            if (plan.isFreeTier)
              Text('Free',
                  style: TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w700,
                      color: AppColors.success)),
          ],
        ),
        subtitle: Padding(
          padding: const EdgeInsets.only(top: 4),
          child: Text(
            plan.isFreeTier
                ? 'No charge · $included features'
                : '${formatGhs(amount)} / $_cycle for ${billing.peakStudents} '
                    'student(s) · $included features',
            style: TextStyle(fontSize: 12, color: AppColors.body),
          ),
        ),
        trailing: current
            ? const Chip(label: Text('Current'))
            : FilledButton(
                onPressed: _busy ? null : () => _choose(billing, plan),
                child: Text(plan.isPaid ? 'Upgrade' : 'Choose'),
              ),
      ),
    );
  }

  Widget _notice(String title, String body, Color color) => Container(
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: color.withValues(alpha: .10),
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: color.withValues(alpha: .35)),
        ),
        child: Row(children: [
          Icon(Icons.workspace_premium_outlined, color: color, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title,
                  style: TextStyle(fontWeight: FontWeight.w700, color: color)),
              Text(body, style: TextStyle(fontSize: 12, color: AppColors.body)),
            ]),
          ),
        ]),
      );
}
