import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/sms_credits.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'sms_credits_repository.dart';

/// The platform's SMS credit balance and ledger. Super-admin only: a school
/// buys through the platform, so this is where purchases, corrections and the
/// per-text debits that reconcile with the SMS log are kept.
class SmsCreditsScreen extends StatefulWidget {
  const SmsCreditsScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<SmsCreditsScreen> createState() => _SmsCreditsScreenState();
}

class _SmsCreditsScreenState extends State<SmsCreditsScreen> {
  late final SmsCreditsRepository _repo = SmsCreditsRepository(
    client: widget.client,
  );

  SmsCreditAccount? _account;
  Object? _error;
  bool _loading = true;
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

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
      final account = await _repo.account();
      if (!mounted) return;
      setState(() {
        _account = account;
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

  Future<void> _topUp() async {
    final amount = await _askNumber(
      title: 'Add credits',
      label: 'Credits to add',
      helper: 'Each text the provider sends costs one credit.',
      confirm: 'Add',
    );
    if (amount == null || !mounted) return;
    await _write(() => _repo.topUp(amount));
  }

  Future<void> _setBalance() async {
    final amount = await _askNumber(
      title: 'Set the balance',
      label: 'New balance',
      helper: 'The ledger records the difference as one adjustment, so the '
          'activity still adds up.',
      confirm: 'Set',
      initial: _account?.balance ?? 0,
    );
    if (amount == null || !mounted) return;
    await _write(() => _repo.setBalance(amount));
  }

  Future<void> _write(Future<SmsCreditAccount> Function() action) async {
    setState(() => _busy = true);
    try {
      final account = await action();
      if (!mounted) return;
      setState(() => _account = account);
      svSnack(context, 'SMS credits updated');
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<int?> _askNumber({
    required String title,
    required String label,
    required String helper,
    required String confirm,
    int? initial,
  }) =>
      showDialog<int>(
        context: context,
        builder: (_) => _NumberDialog(
          title: title,
          label: label,
          helper: helper,
          confirm: confirm,
          initial: initial,
        ),
      );

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'SMS Credits',
        subtitle: 'Platform balance & per-text ledger',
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
              title: 'SMS credits need the platform server',
              message: 'The credit ledger is shared by every school, so it is '
                  'kept on the server, not on this device.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load the SMS credit ledger.',
                      onRetry: _load,
                    )
                  : _body(_account!),
    );
  }

  Widget _body(SmsCreditAccount account) {
    return ListView(
      padding: const EdgeInsets.only(bottom: 48),
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
          child: Container(
            padding: const EdgeInsets.all(20),
            decoration: BoxDecoration(
              gradient: const LinearGradient(
                colors: [AppTheme.brand, AppTheme.brandLight],
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
              ),
              borderRadius: BorderRadius.circular(20),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Available credits',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .8),
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 6),
                Text(
                  '${account.balance}',
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 40,
                    fontWeight: FontWeight.w800,
                    letterSpacing: -1,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  'One credit per text your provider accepts. Failed or '
                  'unconfigured sends cost nothing.',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .78),
                    fontSize: 12,
                    height: 1.4,
                  ),
                ),
              ],
            ),
          ),
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              _stat('Purchased', account.purchased),
              _stat('Spent', account.spent),
              _stat('Texts this month', account.sentThisMonth),
            ],
          ),
        ),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 14, 16, 4),
          child: Row(
            children: [
              Expanded(
                child: FilledButton.icon(
                  onPressed: _busy ? null : _topUp,
                  icon: const Icon(Icons.add),
                  label: const Text('Add credits'),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: _busy ? null : _setBalance,
                  icon: const Icon(Icons.tune),
                  label: const Text('Set balance'),
                ),
              ),
            ],
          ),
        ),
        SvSectionTitle(
          'Recent activity',
          trailing: Text(
            '${account.activity.length}',
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
        ),
        if (account.activity.isEmpty)
          const SvEmptyState(
            icon: Icons.receipt_long_outlined,
            title: 'No movements yet',
            message: 'Add credits and the ledger will start here.',
          )
        else
          for (final row in account.activity) _activityTile(row),
      ],
    );
  }

  Widget _stat(String label, int value) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: AppColors.brand.withValues(alpha: .08),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: TextStyle(color: AppColors.muted, fontSize: 11.5)),
          const SizedBox(height: 2),
          Text(
            '$value',
            style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 18),
          ),
        ],
      ),
    );
  }

  Widget _activityTile(SmsActivity row) {
    final entry = row.entry;
    final positive = entry.delta >= 0;
    return ListTile(
      dense: true,
      leading: Icon(
        entry.isSend ? Icons.sms_outlined : Icons.add_circle_outline,
        color: positive ? AppColors.success : AppColors.brand,
      ),
      title: Text(entry.label),
      subtitle: Text(
        [
          if (entry.at.isNotEmpty) entry.at,
          if (entry.actor.isNotEmpty) entry.actor,
          if (entry.isSend && entry.ref.isNotEmpty) 'log ${entry.ref}',
        ].join(' · '),
      ),
      trailing: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          Text(
            positive ? '+${entry.delta}' : '${entry.delta}',
            style: TextStyle(
              fontWeight: FontWeight.w800,
              color: positive ? AppColors.success : AppColors.danger,
            ),
          ),
          Text(
            'balance ${row.balanceAfter}',
            style: TextStyle(color: AppColors.muted, fontSize: 11),
          ),
        ],
      ),
    );
  }
}

/// Owns its controller through the dialog's exit animation; disposing it when
/// [showDialog] returns would tear it down while the field is still painting.
class _NumberDialog extends StatefulWidget {
  const _NumberDialog({
    required this.title,
    required this.label,
    required this.helper,
    required this.confirm,
    this.initial,
  });

  final String title;
  final String label;
  final String helper;
  final String confirm;
  final int? initial;

  @override
  State<_NumberDialog> createState() => _NumberDialogState();
}

class _NumberDialogState extends State<_NumberDialog> {
  late final _controller =
      TextEditingController(text: widget.initial == null ? '' : '${widget.initial}');

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _submit() {
    final n = int.tryParse(_controller.text.trim());
    if (n == null || n < 0) return;
    Navigator.pop(context, n);
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.title),
      content: TextField(
        controller: _controller,
        keyboardType: TextInputType.number,
        autofocus: true,
        decoration: InputDecoration(
          labelText: widget.label,
          helperText: widget.helper,
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(onPressed: _submit, child: Text(widget.confirm)),
      ],
    );
  }
}
