import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../core/api/api_client.dart';
import '../../core/api/remote_data_source.dart';
import '../../core/models/billing.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'paystack_checkout.dart';

/// Credits & billing: both credit wallets, the top-up catalogue, payment
/// history and the credit ledger. Schools buy top-ups here (admin and
/// accountant); the school subscription itself is a sales arrangement, so a
/// school sees "Contact sales" instead of plan checkout.
class CreditsScreen extends StatefulWidget {
  const CreditsScreen({super.key, this.remote});

  final RemoteDataSource? remote;

  @override
  State<CreditsScreen> createState() => _CreditsScreenState();
}

class _Data {
  const _Data(this.billing, this.history, this.ledger);
  final MyBilling billing;
  final List<PaymentRecord> history;
  final List<LedgerEntry> ledger;
}

class _CreditsScreenState extends State<CreditsScreen> {
  late final RemoteDataSource _remote = widget.remote ?? RemoteDataSource();
  bool get _online => widget.remote != null || ApiClient.isConfigured;

  late Future<_Data> _data = _online ? _load() : Future.error('offline');
  bool _busy = false;

  Future<_Data> _load() async {
    final billing = await _remote.myBilling();
    final results = await Future.wait([
      _remote.paymentHistory().catchError((_) => <PaymentRecord>[]),
      _remote.creditLedger().catchError((_) => <LedgerEntry>[]),
    ]);
    return _Data(billing, results[0] as List<PaymentRecord>,
        results[1] as List<LedgerEntry>);
  }

  void _reload() => setState(() => _data = _load());

  Future<void> _buy(MyBilling b, TopupPack pack) async {
    if (_busy) return;
    final ok = await svConfirm(
      context,
      title: 'Buy ${pack.name}?',
      message: b.enforced
          ? '${pack.credits} ${creditTypeLabel(pack.creditType).toLowerCase()} '
              'for ${formatGhs(pack.pricePesewas)}. You will pay securely with '
              'Paystack (card or mobile money). Credits are added as soon as '
              'Paystack confirms the payment.'
          : 'Billing is in testing, so this pack is added for free.',
      confirmLabel: b.enforced ? 'Pay ${formatGhs(pack.pricePesewas)}' : 'Add credits',
    );
    if (!ok || !mounted) return;
    setState(() => _busy = true);
    final outcome =
        await runPaystackCheckout(context, remote: _remote, topupPackId: pack.id);
    if (!mounted) return;
    setState(() => _busy = false);
    switch (outcome) {
      case CheckoutOutcome.succeeded:
        svSnack(context, '${pack.credits} credits added.');
      case CheckoutOutcome.pending:
        svSnack(context, 'Waiting for Paystack. Credits appear automatically once confirmed.');
      case CheckoutOutcome.failed:
      case CheckoutOutcome.cancelled:
        break;
    }
    _reload();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
          title: 'Credits & billing', subtitle: 'AI marking and expert review credits'),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Server required',
              message: 'Credits live on the server. Connect to see them.')
          : FutureBuilder<_Data>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const SvListSkeleton();
                }
                if (snap.hasError || snap.data == null) {
                  return SvErrorState(message: 'Could not load billing', onRetry: _reload);
                }
                return RefreshIndicator(
                  onRefresh: () async => _reload(),
                  child: _content(snap.data!),
                );
              },
            ),
    );
  }

  Widget _content(_Data d) {
    final b = d.billing;
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
      children: [
        if (!b.enforced) ...[
          _notice('Testing — no charges',
              'Credits are not deducted while billing is in testing.', AppColors.success),
          const SizedBox(height: 12),
        ],
        if (b.wallet.low && b.enforced) ...[
          _notice('Credits running low',
              'Top up now so AI marking is not interrupted.', AppColors.warning),
          const SizedBox(height: 12),
        ],
        Row(children: [
          Expanded(child: _walletCard(b.wallet.of(aiMarkingCredit), Icons.auto_awesome)),
          const SizedBox(width: 12),
          Expanded(child: _walletCard(b.wallet.of(expertReviewCredit), Icons.verified_user_outlined)),
        ]),
        const SizedBox(height: 18),
        const SvSectionTitle('Top up'),
        if (!b.canBuyCredits)
          _notice('View only',
              'Ask your school administrator or accountant to buy credits.', AppColors.info)
        else if (b.topupPacks.isEmpty)
          Text('No top-up packs are available yet.',
              style: TextStyle(color: AppColors.body))
        else
          for (final p in b.topupPacks) _packCard(b, p),
        if (!b.isIndependent) ...[
          const SizedBox(height: 18),
          const SvSectionTitle('Your school plan'),
          _salesCard(b),
        ],
        const SizedBox(height: 18),
        const SvSectionTitle('Payment history'),
        if (d.history.isEmpty)
          Text('No payments yet.', style: TextStyle(color: AppColors.muted))
        else
          Card(
            child: Column(children: [
              for (final p in d.history)
                ListTile(
                  dense: true,
                  title: Text('${formatGhs(p.amountPesewas)} · ${p.purpose}'),
                  subtitle: Text([
                    p.paidAt,
                    if (p.channel.isNotEmpty) p.channel,
                    if (p.last4.isNotEmpty) '${p.cardBrand} •••• ${p.last4}',
                    p.reference,
                  ].join(' · ')),
                  trailing: Text(p.status,
                      style: TextStyle(
                          color: p.status == 'success' ? AppColors.success : AppColors.muted,
                          fontWeight: FontWeight.w700)),
                ),
            ]),
          ),
        const SizedBox(height: 18),
        const SvSectionTitle('Credit activity'),
        if (d.ledger.isEmpty)
          Text('No credit movements yet.', style: TextStyle(color: AppColors.muted))
        else
          Card(
            child: Column(children: [
              for (final e in d.ledger.take(50))
                ListTile(
                  dense: true,
                  title: Text('${_entryLabel(e)} · ${creditTypeLabel(e.creditType)}'),
                  subtitle: Text('${e.createdAt}${e.reason.isEmpty ? '' : ' · ${e.reason}'}'),
                  trailing: Text(
                    e.deltaAvailable == 0
                        ? 'held ${e.deltaReserved}'
                        : (e.deltaAvailable > 0 ? '+${e.deltaAvailable}' : '${e.deltaAvailable}'),
                    style: TextStyle(
                        fontWeight: FontWeight.w700,
                        color: e.deltaAvailable >= 0 ? AppColors.success : AppColors.danger),
                  ),
                ),
            ]),
          ),
      ],
    );
  }

  String _entryLabel(LedgerEntry e) => switch (e.entryType) {
        'purchase' => 'Purchased',
        'grant' => 'Granted',
        'reserve' => 'Held',
        'consume' => 'Used',
        'release' => 'Returned',
        'adjustment' => 'Adjusted',
        _ => e.entryType,
      };

  Widget _walletCard(Wallet w, IconData icon) => Card(
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Icon(icon, color: AppColors.brand),
            const SizedBox(height: 8),
            Text('${w.available}',
                style: const TextStyle(fontSize: 26, fontWeight: FontWeight.w800)),
            Text(creditTypeLabel(w.creditType),
                style: TextStyle(fontSize: 12, color: AppColors.body)),
            if (w.reserved > 0)
              Text('${w.reserved} in progress',
                  style: TextStyle(fontSize: 11, color: AppColors.muted)),
          ]),
        ),
      );

  Widget _packCard(MyBilling b, TopupPack p) => Card(
        child: ListTile(
          title: Text(p.name, style: const TextStyle(fontWeight: FontWeight.w700)),
          subtitle: Text(
              '${p.credits} ${creditTypeLabel(p.creditType).toLowerCase()}'
              '${p.description.isEmpty ? '' : ' · ${p.description}'}'),
          trailing: FilledButton(
            onPressed: _busy ? null : () => _buy(b, p),
            child: Text(formatGhs(p.pricePesewas)),
          ),
        ),
      );

  Widget _salesCard(MyBilling b) => Card(
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text('${b.plan.name} · ${b.statusLabel}',
                style: const TextStyle(fontWeight: FontWeight.w700)),
            if (b.periodEnd.isNotEmpty)
              Text('Current period ends ${b.periodEnd}',
                  style: TextStyle(fontSize: 12, color: AppColors.muted)),
            const SizedBox(height: 8),
            Text('School plans are arranged with our sales team. Contact us to '
                'upgrade, renew or change your student count.',
                style: TextStyle(fontSize: 12.5, color: AppColors.body)),
            const SizedBox(height: 10),
            ContactSalesButtons(sales: b.sales),
          ]),
        ),
      );

  Widget _notice(String title, String body, Color color) => Container(
        padding: const EdgeInsets.all(12),
        margin: const EdgeInsets.only(bottom: 4),
        decoration: BoxDecoration(
          color: color.withValues(alpha: .10),
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: color.withValues(alpha: .35)),
        ),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(title, style: TextStyle(fontWeight: FontWeight.w700, color: color)),
          Text(body, style: TextStyle(fontSize: 12, color: AppColors.body)),
        ]),
      );
}

/// Call / WhatsApp / email buttons for the configured sales contact.
class ContactSalesButtons extends StatelessWidget {
  const ContactSalesButtons({super.key, required this.sales});

  final SalesContact sales;

  Future<void> _open(BuildContext context, Uri uri) async {
    if (!await launchUrl(uri, mode: LaunchMode.externalApplication) && context.mounted) {
      svSnack(context, 'Could not open ${uri.scheme} on this device.', error: true);
    }
  }

  @override
  Widget build(BuildContext context) {
    String digits(String v) => v.replaceAll(RegExp(r'[^0-9+]'), '');
    return Wrap(spacing: 8, runSpacing: 8, children: [
      if (sales.phone.isNotEmpty)
        OutlinedButton.icon(
          icon: const Icon(Icons.call_outlined, size: 18),
          label: const Text('Call sales'),
          onPressed: () => _open(context, Uri(scheme: 'tel', path: digits(sales.phone))),
        ),
      if (sales.whatsapp.isNotEmpty)
        OutlinedButton.icon(
          icon: const Icon(Icons.chat_outlined, size: 18),
          label: const Text('WhatsApp'),
          onPressed: () => _open(context,
              Uri.parse('https://wa.me/${digits(sales.whatsapp).replaceAll('+', '')}')),
        ),
      OutlinedButton.icon(
        icon: const Icon(Icons.mail_outline, size: 18),
        label: const Text('Email sales'),
        onPressed: () => _open(context,
            Uri(scheme: 'mailto', path: sales.email, query: 'subject=SOLVANTA school plan')),
      ),
    ]);
  }
}
