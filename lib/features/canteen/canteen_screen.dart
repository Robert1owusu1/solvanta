import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/canteen.dart';
import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/models/school_term.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'canteen_account_screen.dart';
import 'canteen_analytics_screen.dart';
import 'canteen_repository.dart';

/// The canteen purse register (EduMetrics parity, Phase 6a): who has a purse,
/// what is on it and who owes. Opening a class's purses and the arrears view
/// are finance actions; a family reaches the same screen and sees only its own
/// children because the server scopes the list.
class CanteenScreen extends StatefulWidget {
  const CanteenScreen({super.key, this.client, this.role});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  /// For tests; the signed-in role otherwise.
  final AppRole? role;

  @override
  State<CanteenScreen> createState() => _CanteenScreenState();
}

class _CanteenScreenState extends State<CanteenScreen> {
  late final CanteenRepository _repo = CanteenRepository(client: widget.client);

  AppRole _sessionRole = AppRole.schoolAdmin;
  List<CanteenAccount> _accounts = const [];
  List<ClassRoom> _classes = const [];
  SchoolTerm? _term;
  String _query = '';
  bool _loading = true;
  bool _busy = false;
  Object? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canManage => _role.canManageCanteen;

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
      final term = await _repo.term();
      final results = await Future.wait<Object>([
        _repo.accounts(term: term.label),
        if (_canManage) _repo.classes() else Future.value(const <ClassRoom>[]),
      ]);
      if (!mounted) return;
      setState(() {
        _term = term;
        _accounts = results[0] as List<CanteenAccount>;
        _classes = results[1] as List<ClassRoom>;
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

  Future<void> _initialize() async {
    if (_classes.isEmpty) return;
    final choice = await showDialog<({String classId, int fee})>(
      context: context,
      builder: (_) => _OpenClassDialog(classes: _classes),
    );
    if (choice == null || !mounted) return;
    setState(() => _busy = true);
    try {
      final report = await _repo.initialize(
        classId: choice.classId,
        termFee: choice.fee,
      );
      if (!mounted) return;
      svSnack(
        context,
        '${report['created'] ?? 0} purses opened, '
        '${report['existing'] ?? 0} already existed',
      );
      await _load();
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _search(String value) async {
    setState(() => _query = value.trim().toLowerCase());
  }

  List<CanteenAccount> get _visible {
    if (_query.isEmpty) return _accounts;
    return [
      for (final a in _accounts)
        if ('${a.studentName} ${a.classId} ${a.className}'
                .toLowerCase()
                .contains(_query) ||
            a.studentId.toLowerCase().contains(_query))
          a,
    ];
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Canteen',
        subtitle: _term?.label ?? 'Prepaid purses & ledger',
        actions: [
          if (_online && _canManage)
            IconButton(
              tooltip: 'Canteen analytics',
              icon: const Icon(Icons.insights, color: Colors.white),
              onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                builder: (_) => CanteenAnalyticsScreen(
                  client: widget.client,
                  role: _role,
                ),
              )),
            ),
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _busy ? null : _load,
            ),
        ],
      ),
      floatingActionButton: _online && _canManage
          ? FloatingActionButton.extended(
              onPressed: _busy ? null : _initialize,
              icon: const Icon(Icons.group_add_outlined),
              label: const Text('Open a class'),
            )
          : null,
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'The canteen needs the school server',
              message: 'Purses and their ledger are shared money, so they are '
                  'kept on the server rather than on this device.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load the canteen.',
                      onRetry: _load,
                    )
                  : _body(),
    );
  }

  Widget _body() {
    final rows = _visible;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.only(bottom: 96),
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 4),
            child: SvSearchField(
              hint: 'Search a pupil or class',
              onChanged: _search,
            ),
          ),
          if (_accounts.isEmpty)
            const SvEmptyState(
              icon: Icons.lunch_dining_outlined,
              title: 'No canteen purses yet',
              message: 'Open a class to give each pupil a purse and post the '
                  'term fee once.',
            )
          else if (rows.isEmpty)
            const SvEmptyState(
              icon: Icons.search_off,
              title: 'No match',
              message: 'No purse matches that search.',
            )
          else
            for (final a in rows) _tile(a),
        ],
      ),
    );
  }

  Widget _tile(CanteenAccount a) {
    return ListTile(
      leading: CircleAvatar(
        backgroundColor: AppColors.brand.withValues(alpha: .12),
        child: Text(
          _initials(a.studentName),
          style: TextStyle(
            color: AppColors.brand,
            fontWeight: FontWeight.w800,
          ),
        ),
      ),
      title: Text(a.studentName.isEmpty ? a.studentId : a.studentName),
      subtitle: Text([
        if (a.className.isNotEmpty) a.className else a.classId,
        'top-ups ${a.topUps}',
        'spent ${a.spent}',
        if (a.status != 'active') a.status,
      ].join(' · ')),
      trailing: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          Text(
            '${a.balance} GHS',
            style: TextStyle(
              fontWeight: FontWeight.w800,
              color: a.owes ? AppColors.danger : AppColors.success,
            ),
          ),
          Text(
            a.owes ? 'owing ${a.owed}' : 'on the purse',
            style: TextStyle(color: AppColors.muted, fontSize: 11.5),
          ),
        ],
      ),
      onTap: () => Navigator.of(context).push(MaterialPageRoute(
        builder: (_) => CanteenAccountScreen(
          accountId: a.id,
          client: widget.client,
          role: _role,
        ),
      )),
    );
  }

  static String _initials(String name) {
    final parts = name.trim().split(RegExp(r'\s+'));
    if (parts.isEmpty || parts.first.isEmpty) return '?';
    if (parts.length == 1) return parts.first[0].toUpperCase();
    return (parts.first[0] + parts.last[0]).toUpperCase();
  }
}

/// Owns the dialog's controllers until the exit animation finishes; disposing
/// them when [showDialog] returns tears them down while still on screen.
class _OpenClassDialog extends StatefulWidget {
  const _OpenClassDialog({required this.classes});

  final List<ClassRoom> classes;

  @override
  State<_OpenClassDialog> createState() => _OpenClassDialogState();
}

class _OpenClassDialogState extends State<_OpenClassDialog> {
  final _amount = TextEditingController();
  late String _classId = widget.classes.first.id;

  @override
  void dispose() {
    _amount.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: const Text('Open a class canteen'),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          DropdownButtonFormField<String>(
            initialValue: _classId,
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Class'),
            items: [
              for (final c in widget.classes)
                DropdownMenuItem(value: c.id, child: Text(c.name)),
            ],
            onChanged: (v) => setState(() => _classId = v ?? _classId),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _amount,
            keyboardType: TextInputType.number,
            decoration: const InputDecoration(
              labelText: 'Term fee (GHS)',
              helperText: 'Charged once to each new purse. 0 opens it '
                  'without a charge.',
            ),
          ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () => Navigator.pop(
            context,
            (classId: _classId, fee: int.tryParse(_amount.text.trim()) ?? 0),
          ),
          child: const Text('Open purses'),
        ),
      ],
    );
  }
}
