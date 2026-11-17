import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/canteen.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'canteen_repository.dart';

/// Canteen analytics (parity Phase 6a): collected vs spent, the arrears list a
/// bursar chases and how families actually pay. Every figure is the server's
/// projection of the same append-only ledger — this screen invents none.
class CanteenAnalyticsScreen extends StatefulWidget {
  const CanteenAnalyticsScreen({super.key, this.client, this.role});

  final ApiClient? client;
  final AppRole? role;

  @override
  State<CanteenAnalyticsScreen> createState() => _CanteenAnalyticsScreenState();
}

class _CanteenAnalyticsScreenState extends State<CanteenAnalyticsScreen> {
  late final CanteenRepository _repo = CanteenRepository(client: widget.client);

  CanteenOverview? _overview;
  List<CanteenClassRow> _classes = const [];
  List<CanteenMethodRow> _methods = const [];
  List<CanteenStudentRow> _owing = const [];
  List<CanteenTrendPoint> _trends = const [];
  bool _loading = true;
  Object? _error;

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
      final results = await Future.wait<Object>([
        _repo.overview(),
        _repo.byClass(),
        _repo.byPaymentMethod(),
        _repo.owingStudents(),
        _repo.trends(),
      ]);
      if (!mounted) return;
      setState(() {
        _overview = results[0] as CanteenOverview;
        _classes = results[1] as List<CanteenClassRow>;
        _methods = results[2] as List<CanteenMethodRow>;
        _owing = results[3] as List<CanteenStudentRow>;
        _trends = results[4] as List<CanteenTrendPoint>;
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
        title: 'Canteen Analytics',
        subtitle: _overview?.term ?? 'Collected, spent & owing',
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
              title: 'Analytics need the school server',
              message: 'The canteen ledger is shared, so it lives on the server.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load canteen analytics.',
                      onRetry: _load,
                    )
                  : _body(_overview!),
    );
  }

  Widget _body(CanteenOverview o) {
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
                  'Owing across the canteen',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .82),
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 6),
                Text(
                  '${o.owing} GHS',
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 38,
                    fontWeight: FontWeight.w800,
                    letterSpacing: -1,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  '${o.owingStudents} of ${o.accounts} purses owe · '
                  '${o.fundedStudents} funded · balance ${o.balance} GHS',
                  style: TextStyle(
                    color: Colors.white.withValues(alpha: .8),
                    fontSize: 12,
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
              _stat('Top-ups', o.topUps),
              _stat('Spent', o.spent),
              _stat('Term fees', o.charged),
              _stat('Movements', o.transactions),
              _stat('Avg balance', o.averageBalance),
            ],
          ),
        ),
        SvSectionTitle('By class', trailing: Text('${_classes.length}')),
        if (_classes.isEmpty)
          const SvEmptyState(
            icon: Icons.class_outlined,
            title: 'No classes yet',
            message: 'Open a class purse to see it here.',
          )
        else
          for (final c in _classes) _classRow(c),
        SvSectionTitle('How families pay', trailing: Text('${_methods.length}')),
        if (_methods.isEmpty)
          const SvEmptyState(
            icon: Icons.pie_chart_outline,
            title: 'No top-ups yet',
            message: 'The payment mix appears after the first top-up.',
          )
        else
          for (final m in _methods) _methodRow(m),
        SvSectionTitle(
          'Owing pupils',
          trailing: Text('${_owing.length}'),
        ),
        if (_owing.isEmpty)
          const SvEmptyState(
            icon: Icons.verified_outlined,
            title: 'Nothing owing',
            message: 'Every purse is funded for this term.',
          )
        else
          for (final s in _owing.take(25)) _owingRow(s),
        SvSectionTitle('Daily movement', trailing: Text('${_trends.length}')),
        if (_trends.isEmpty)
          const SvEmptyState(
            icon: Icons.timeline,
            title: 'No movements yet',
            message: 'Top-ups, fees and purchases will build a daily line.',
          )
        else
          for (final t in _trends.reversed.take(14).toList().reversed)
            _trendRow(t),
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

  Widget _classRow(CanteenClassRow c) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.class_outlined, color: AppColors.brand),
      title: Text(c.className.isEmpty ? c.classId : c.className),
      subtitle: Text(
          '${c.accounts} purses · top-ups ${c.credits} · spent ${c.debits}'),
      trailing: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          Text(
            '${c.balance} GHS',
            style: TextStyle(
              fontWeight: FontWeight.w800,
              color: c.balance < 0 ? AppColors.danger : AppColors.success,
            ),
          ),
          Text(
            c.owing == 0 ? 'settled' : 'owing ${c.owing}',
            style: TextStyle(color: AppColors.muted, fontSize: 11.5),
          ),
        ],
      ),
    );
  }

  Widget _methodRow(CanteenMethodRow m) {
    return ListTile(
      dense: true,
      leading: Icon(_methodIcon(m.method), color: AppColors.brand),
      title: Text(_methodLabel(m.method)),
      subtitle: Padding(
        padding: const EdgeInsets.only(top: 6),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(4),
          child: LinearProgressIndicator(
            value: (m.share.clamp(0, 100)) / 100,
            minHeight: 6,
            backgroundColor: AppColors.brand.withValues(alpha: .1),
          ),
        ),
      ),
      trailing: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          Text('${m.amount} GHS',
              style: const TextStyle(fontWeight: FontWeight.w800)),
          Text('${m.count} · ${m.share}%',
              style: TextStyle(color: AppColors.muted, fontSize: 11.5)),
        ],
      ),
    );
  }

  Widget _owingRow(CanteenStudentRow s) {
    return ListTile(
      dense: true,
      leading: CircleAvatar(
        backgroundColor: AppColors.danger.withValues(alpha: .12),
        child: Text(
          _initials(s.studentName),
          style: TextStyle(
            color: AppColors.danger,
            fontWeight: FontWeight.w800,
          ),
        ),
      ),
      title: Text(s.studentName.isEmpty ? s.studentId : s.studentName),
      subtitle: Text([
        if (s.className.isNotEmpty) s.className else s.classId,
        if (s.guardianName.isNotEmpty) s.guardianName,
        if (s.guardianPhone.isNotEmpty) s.guardianPhone,
      ].join(' · ')),
      trailing: Text(
        '${s.owed} GHS',
        style: TextStyle(
          fontWeight: FontWeight.w800,
          color: AppColors.danger,
        ),
      ),
    );
  }

  Widget _trendRow(CanteenTrendPoint t) {
    return ListTile(
      dense: true,
      leading: Icon(Icons.swap_vert, color: AppColors.brand),
      title: Text(t.period),
      subtitle: Text('${t.count} movements'),
      trailing: Text(
        '${t.net >= 0 ? '+' : ''}${t.net} GHS',
        style: TextStyle(
          fontWeight: FontWeight.w800,
          color: t.net >= 0 ? AppColors.success : AppColors.danger,
        ),
      ),
    );
  }

  static IconData _methodIcon(String method) => switch (method) {
        'momo' => Icons.phone_android,
        'bank' => Icons.account_balance_outlined,
        'cash' => Icons.payments_outlined,
        _ => Icons.more_horiz,
      };

  static String _methodLabel(String method) => switch (method) {
        'momo' => 'Mobile money',
        'bank' => 'Bank transfer',
        'cash' => 'Cash',
        _ => method.isEmpty ? 'Other' : method,
      };

  static String _initials(String name) {
    final parts = name.trim().split(RegExp(r'\s+'));
    if (parts.isEmpty || parts.first.isEmpty) return '?';
    if (parts.length == 1) return parts.first[0].toUpperCase();
    return (parts.first[0] + parts.last[0]).toUpperCase();
  }
}
