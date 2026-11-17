import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/retail.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'retail_repository.dart';

/// The shop's drawer (parity Phase 6c): the balance is the fold of the
/// append-only till ledger, and every entry names the sale that moved it. The
/// screen computes nothing — it displays the server's derived totals.
class RetailTillScreen extends StatefulWidget {
  const RetailTillScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<RetailTillScreen> createState() => _RetailTillScreenState();
}

class _RetailTillScreenState extends State<RetailTillScreen> {
  late final RetailRepository _repo = RetailRepository(client: widget.client);

  RetailTill? _till;
  bool _loading = true;
  Object? _error;

  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canView => (widget.role ?? AppRole.staff).canViewRetailTill;

  @override
  void initState() {
    super.initState();
    if (_online && _canView) _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final till = await _repo.till();
      if (!mounted) return;
      setState(() {
        _till = till;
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

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Till & Drawer',
        subtitle: _till == null
            ? 'Money movements from the counter'
            : '${_till!.sales} sales · ${_till!.revenue} GHS',
        actions: [
          if (_online && _canView)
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
              title: 'The drawer needs the school server',
              message: 'Till entries are shared money records.',
            )
          : !_canView
              ? const SvEmptyState(
                  icon: Icons.lock_outline,
                  title: 'The drawer is a finance view',
                  message: 'A leader or the bursar can read the till balance.',
                )
              : _loading
                  ? const Center(child: CircularProgressIndicator())
                  : _error != null
                      ? SvErrorState(
                          message: _error is ApiException
                              ? (_error as ApiException).message
                              : 'Could not load the drawer.',
                          onRetry: _load,
                        )
                      : _body(_till!),
    );
  }

  Widget _body(RetailTill till) {
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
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
                    'Balance in the drawer',
                    style: TextStyle(
                      color: Colors.white.withValues(alpha: .82),
                      fontSize: 13,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  const SizedBox(height: 6),
                  Text(
                    '${till.balance} GHS',
                    style: const TextStyle(
                      color: Colors.white,
                      fontSize: 38,
                      fontWeight: FontWeight.w800,
                      letterSpacing: -1,
                    ),
                  ),
                  const SizedBox(height: 4),
                  Text(
                    'taken ${till.totalIn} · refunded ${till.totalOut} · '
                    'revenue ${till.revenue}',
                    style: TextStyle(
                      color: Colors.white.withValues(alpha: .8),
                      fontSize: 12,
                    ),
                  ),
                ],
              ),
            ),
          ),
          SvSectionTitle('By payment method',
              trailing: Text('${till.byMethod.length}')),
          if (till.byMethod.isEmpty)
            const SvEmptyState(
              icon: Icons.account_balance_wallet_outlined,
              title: 'No money moved yet',
              message: 'The first counter sale posts a till entry here.',
            )
          else
            for (final m in till.byMethod) _methodRow(m),
          SvSectionTitle('Movements', trailing: Text('${till.entries.length}')),
          if (till.entries.isEmpty)
            const SvEmptyState(
              icon: Icons.receipt_long_outlined,
              title: 'No till entries',
              message: 'Every sale writes one append-only money movement.',
            )
          else
            for (final m in till.entries.take(100)) _entryTile(m),
        ],
      ),
    );
  }

  Widget _methodRow(RetailMethodTotal m) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.account_balance_wallet_outlined,
          color: AppColors.brand),
      title: Text(_methodLabel(m.method)),
      subtitle: Text('in ${m.totalIn} · out ${m.totalOut}'),
      trailing: Text(
        '${m.balance} GHS',
        style: const TextStyle(fontWeight: FontWeight.w800),
      ),
    );
  }

  Widget _entryTile(RetailTillMovement m) {
    final colour = m.isIn ? AppColors.success : AppColors.danger;
    return ListTile(
      dense: true,
      leading: Icon(m.isIn ? Icons.arrow_downward : Icons.arrow_upward,
          color: colour),
      title: Text(m.methodLabel),
      subtitle: Text([
        m.at,
        if (m.saleId.isNotEmpty) 'sale ${m.saleId}',
        if (m.recordedBy.isNotEmpty) m.recordedBy,
      ].join(' · ')),
      trailing: Text(
        '${m.isIn ? '+' : '-'}${m.amount}',
        style: TextStyle(fontWeight: FontWeight.w800, color: colour),
      ),
    );
  }

  String _methodLabel(String method) => switch (method) {
        'cash' => 'Cash',
        'momo' => 'Mobile money',
        'bank' => 'Bank transfer',
        _ => 'Other',
      };
}
