import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/canteen.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'canteen_repository.dart';

/// One pupil's canteen purse: the derived balance, its append-only ledger and
/// the two everyday actions — a top-up and a purchase. Every row is one
/// movement; the server derives the balance, so nothing here is editable.
class CanteenAccountScreen extends StatefulWidget {
  const CanteenAccountScreen({
    super.key,
    required this.accountId,
    this.client,
    this.role,
  });

  final String accountId;
  final ApiClient? client;
  final AppRole? role;

  @override
  State<CanteenAccountScreen> createState() => _CanteenAccountScreenState();
}

class _CanteenAccountScreenState extends State<CanteenAccountScreen> {
  late final CanteenRepository _repo = CanteenRepository(client: widget.client);

  AppRole _sessionRole = AppRole.schoolAdmin;
  CanteenAccount? _account;
  List<CanteenTransaction> _txns = const [];
  bool _loading = true;
  bool _busy = false;
  Object? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canWrite => _role.canWriteCanteen;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
    if (_online) _load();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() => _sessionRole = user.role);
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final account = await _repo.account(widget.accountId);
      final txns = await _repo.transactions(accountId: widget.accountId);
      if (!mounted) return;
      setState(() {
        _account = account;
        _txns = txns;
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
    final result = await _askMovement(
      title: 'Top up the purse',
      label: 'Amount (GHS)',
      confirm: 'Top up',
      withMethod: true,
    );
    if (result == null || !mounted) return;
    await _write(() => _repo.topUp(
          accountId: widget.accountId,
          amount: result.amount,
          method: result.method,
          reference: result.note,
        ));
  }

  Future<void> _purchase() async {
    final result = await _askMovement(
      title: 'Record a purchase',
      label: 'Amount (GHS)',
      confirm: 'Post purchase',
      withNote: true,
    );
    if (result == null || !mounted) return;
    await _write(() => _repo.postTransaction(
          accountId: widget.accountId,
          kind: 'purchase',
          amount: result.amount,
          note: result.note,
        ));
  }

  Future<void> _write(Future<CanteenAccount> Function() action) async {
    setState(() => _busy = true);
    try {
      await action();
      if (!mounted) return;
      svSnack(context, 'Purse updated');
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<_Movement?> _askMovement({
    required String title,
    required String label,
    required String confirm,
    bool withMethod = false,
    bool withNote = false,
  }) =>
      showDialog<_Movement>(
        context: context,
        builder: (_) => _MovementDialog(
          title: title,
          label: label,
          confirm: confirm,
          withMethod: withMethod,
          withNote: withNote,
        ),
      );

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: _account?.studentName ?? 'Canteen purse',
        subtitle: _account == null
            ? 'Ledger'
            : '${_account!.className} · ${_account!.term}',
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
              title: 'The purse needs the school server',
              message: 'Canteen money is shared, so it is kept on the server.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load this purse.',
                      onRetry: _load,
                    )
                  : _body(_account!),
    );
  }

  Widget _body(CanteenAccount a) {
    return ListView(
      padding: const EdgeInsets.only(bottom: 48),
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
          child: Container(
            padding: const EdgeInsets.all(20),
            decoration: BoxDecoration(
              gradient: LinearGradient(
                colors: a.owes
                    ? [AppColors.danger, AppColors.danger.withValues(alpha: .75)]
                    : [AppTheme.brand, AppTheme.brandLight],
              ),
              borderRadius: BorderRadius.circular(20),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  a.owes ? 'Owing the canteen' : 'On the purse',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .82),
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 6),
                Text(
                  '${a.owes ? a.owed : a.balance} GHS',
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 38,
                    fontWeight: FontWeight.w800,
                    letterSpacing: -1,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  'Term fee ${a.termFee} · top-ups ${a.topUps} · '
                  'spent ${a.spent}',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .8),
                    fontSize: 12,
                  ),
                ),
              ],
            ),
          ),
        ),
        if (_canWrite)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 6, 16, 4),
            child: Row(
              children: [
                Expanded(
                  child: FilledButton.icon(
                    onPressed: _busy || a.status != 'active' ? null : _topUp,
                    icon: const Icon(Icons.add_card_outlined),
                    label: const Text('Top up'),
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: OutlinedButton.icon(
                    onPressed: _busy || a.status != 'active' ? null : _purchase,
                    icon: const Icon(Icons.lunch_dining_outlined),
                    label: const Text('Purchase'),
                  ),
                ),
              ],
            ),
          ),
        SvSectionTitle(
          'Ledger',
          trailing: Text(
            '${_txns.length}',
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
        ),
        if (_txns.isEmpty)
          const SvEmptyState(
            icon: Icons.receipt_long_outlined,
            title: 'No movements yet',
            message: 'A top-up or purchase will appear here.',
          )
        else
          for (final t in _txns) _row(t),
      ],
    );
  }

  Widget _row(CanteenTransaction t) {
    final icon = switch (t.kind) {
      'topup' => Icons.add_card_outlined,
      'purchase' => Icons.lunch_dining_outlined,
      'charge' => Icons.receipt_long_outlined,
      'refund' => Icons.undo,
      _ => Icons.tune,
    };
    return ListTile(
      dense: true,
      leading: Icon(
        icon,
        color: t.isCredit ? AppColors.success : AppColors.brand,
      ),
      title: Text(_kindLabel(t.kind, t.isCredit)),
      subtitle: Text([
        if (t.at.isNotEmpty) t.at,
        if (t.method.isNotEmpty) t.method,
        if (t.note.isNotEmpty) t.note,
        if (t.reference.isNotEmpty) t.reference,
      ].join(' · ')),
      trailing: Text(
        '${t.signed > 0 ? '+' : ''}${t.signed}',
        style: TextStyle(
          fontWeight: FontWeight.w800,
          color: t.isCredit ? AppColors.success : AppColors.danger,
        ),
      ),
    );
  }

  static String _kindLabel(String kind, bool credit) => switch (kind) {
        'topup' => 'Top-up',
        'purchase' => 'Purchase',
        'charge' => 'Term fee',
        'refund' => 'Refund',
        _ => credit ? 'Credit adjustment' : 'Debit adjustment',
      };
}

class _MovementDialog extends StatefulWidget {
  const _MovementDialog({
    required this.title,
    required this.label,
    required this.confirm,
    required this.withMethod,
    required this.withNote,
  });

  final String title;
  final String label;
  final String confirm;
  final bool withMethod;
  final bool withNote;

  @override
  State<_MovementDialog> createState() => _MovementDialogState();
}

/// Owns its text controllers for the dialog's whole lifetime: disposing them
/// as soon as [showDialog] returns would tear them down mid-exit-animation,
/// while the fields are still painting.
class _MovementDialogState extends State<_MovementDialog> {
  final _amount = TextEditingController();
  final _note = TextEditingController();
  String _method = 'cash';

  @override
  void dispose() {
    _amount.dispose();
    _note.dispose();
    super.dispose();
  }

  void _submit() {
    final n = int.tryParse(_amount.text.trim());
    if (n == null || n <= 0) return;
    Navigator.pop(
      context,
      _Movement(amount: n, method: _method, note: _note.text.trim()),
    );
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.title),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          TextField(
            controller: _amount,
            keyboardType: TextInputType.number,
            autofocus: true,
            decoration: InputDecoration(labelText: widget.label),
          ),
          if (widget.withMethod) ...[
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              initialValue: _method,
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Method'),
              items: const [
                DropdownMenuItem(value: 'cash', child: Text('Cash')),
                DropdownMenuItem(value: 'momo', child: Text('Mobile money')),
                DropdownMenuItem(value: 'bank', child: Text('Bank transfer')),
                DropdownMenuItem(value: 'other', child: Text('Other')),
              ],
              onChanged: (v) => setState(() => _method = v ?? _method),
            ),
          ],
          if (widget.withNote) ...[
            const SizedBox(height: 12),
            TextField(
              controller: _note,
              decoration: const InputDecoration(
                labelText: 'What was bought (optional)',
              ),
            ),
          ],
        ],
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

class _Movement {
  const _Movement({required this.amount, this.method = 'cash', this.note = ''});

  final int amount;
  final String method;
  final String note;
}
