import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/role.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'structure_repository.dart';
import 'structure_widgets.dart';

/// Accounts & access: staff accounts, suspensions, and bulk provisioning.
///
/// Server-only. An account and its suspension must be the same on every
/// device, so nothing here is written to the offline outbox.
class AccountsAccessScreen extends StatefulWidget {
  const AccountsAccessScreen({super.key, this.client});

  final ApiClient? client;

  @override
  State<AccountsAccessScreen> createState() => _AccountsAccessScreenState();
}

typedef _AccountsData = ({List<User> users, List<User> suspended});

class _AccountsAccessScreenState extends State<AccountsAccessScreen> {
  late final StructureRepository _repo = StructureRepository(
    client: widget.client,
  );
  late Future<_AccountsData> _data = _load();
  bool _busy = false;
  final _bulk = TextEditingController();
  String _filter = 'All';

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_AccountsData> _load() async {
    if (!_online) {
      return (users: const <User>[], suspended: const <User>[]);
    }
    final users = await _repo.users();
    final suspended = await _repo.bannedUsers();
    return (users: users, suspended: suspended);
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

  Future<void> _run(Future<void> Function() action, String done) async {
    setState(() => _busy = true);
    try {
      await action();
      _snack(done);
      _reload();
    } on ApiException catch (e) {
      _snack(
        e.isNetwork ? "Couldn't reach the school server." : e.message,
        error: true,
      );
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 3,
      child: Scaffold(
        appBar: SvScreenHeader(
          title: 'Accounts & Access',
          subtitle: 'Staff accounts, suspensions & bulk import',
          actions: [
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh),
              onPressed: _busy ? null : _reload,
            ),
          ],
        ),
        body: Column(
          children: [
            const TabBar(
              tabs: [
                Tab(text: 'Accounts'),
                Tab(text: 'Suspended'),
                Tab(text: 'Bulk import'),
              ],
            ),
            Expanded(
              child: !_online
                  ? const StructureOfflineNote(
                      what: 'Accounts & access',
                      why:
                          'An account and its suspension must be the same on '
                          'every device, so nothing here is queued offline.',
                    )
                  : FutureBuilder<_AccountsData>(
                      future: _data,
                      builder: (context, snap) {
                        if (snap.connectionState != ConnectionState.done) {
                          return const Center(
                            child: CircularProgressIndicator(),
                          );
                        }
                        if (snap.hasError) {
                          return StructureErrorNote(
                            error: snap.error,
                            onRetry: _reload,
                          );
                        }
                        final d = snap.data!;
                        return TabBarView(
                          children: [
                            _accountsTab(d),
                            _suspendedTab(d),
                            _bulkTab(),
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

  Widget _accountsTab(_AccountsData d) {
    final roles = <String>{for (final u in d.users) u.role.label}.toList()
      ..sort();
    final shown = _filter == 'All'
        ? d.users
        : d.users.where((u) => u.role.label == _filter).toList();
    if (d.users.isEmpty) {
      return const StructureEmptyNote(
        text: 'No accounts yet. Add one here or in Staff & Teachers.',
      );
    }
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          child: Row(
            children: [
              for (final role in ['All', ...roles])
                Padding(
                  padding: const EdgeInsets.only(right: 6),
                  child: ChoiceChip(
                    label: Text(role),
                    selected: _filter == role,
                    onSelected: (_) => setState(() => _filter = role),
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: 8),
        for (final u in shown)
          Card(
            margin: const EdgeInsets.symmetric(vertical: 4),
            child: ListTile(
              leading: CircleAvatar(
                backgroundColor: u.banActive
                    ? AppColors.danger.withValues(alpha: .14)
                    : AppTheme.brand.withValues(alpha: .12),
                child: Icon(
                  u.banActive ? Icons.block : Icons.person_outline,
                  color: u.banActive ? AppColors.danger : AppTheme.brand,
                ),
              ),
              title: Text(u.name),
              subtitle: Text(
                [
                  u.role.label,
                  u.email,
                  if (u.banActive) 'Suspended: ${u.banReason}',
                ].join(' · '),
              ),
              trailing: u.banActive
                  ? TextButton(
                      onPressed: _busy ? null : () => _unban(u),
                      child: const Text('Lift ban'),
                    )
                  : TextButton(
                      onPressed: _busy ? null : () => _ban(u),
                      child: const Text('Suspend'),
                    ),
            ),
          ),
      ],
    );
  }

  Widget _suspendedTab(_AccountsData d) {
    if (d.suspended.isEmpty) {
      return const StructureEmptyNote(
        text:
            'No suspended accounts. A suspension is enforced at sign-in '
            'and on the account\'s existing sessions.',
      );
    }
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        for (final u in d.suspended)
          Card(
            margin: const EdgeInsets.symmetric(vertical: 4),
            child: ListTile(
              leading: Icon(Icons.block, color: AppColors.danger),
              title: Text(u.name),
              subtitle: Text(
                [
                  u.role.label,
                  u.email,
                  'Reason: ${u.banReason.isEmpty ? 'not recorded' : u.banReason}',
                  if (u.banExpires.isNotEmpty) 'Until ${u.banExpires}',
                  if (u.banExpires.isNotEmpty && !u.banActive) 'Expired',
                ].join(' · '),
              ),
              trailing: TextButton(
                onPressed: _busy ? null : () => _unban(u),
                child: const Text('Lift ban'),
              ),
            ),
          ),
      ],
    );
  }

  Widget _bulkTab() => ListView(
    padding: const EdgeInsets.all(12),
    children: [
      const Text(
        'One account per line, fields separated by "|":\n'
        'name | email | phone | password | role',
        style: TextStyle(fontWeight: FontWeight.w700),
      ),
      const SizedBox(height: 6),
      Text(
        'Roles: ${AppRole.values.map((r) => r.name).join(', ')}.\n'
        'Student and parent accounts also need a linked pupil; use the '
        'guardian import for families.',
      ),
      const SizedBox(height: 10),
      TextField(
        controller: _bulk,
        minLines: 6,
        maxLines: 14,
        decoration: const InputDecoration(
          border: OutlineInputBorder(),
          hintText:
              'Kofi Mensah | kofi@example.com | 0240000000 | '
              'Strong123 | teacher',
        ),
      ),
      const SizedBox(height: 10),
      Row(
        mainAxisAlignment: MainAxisAlignment.end,
        children: [
          TextButton(
            onPressed: _busy ? null : () => setState(_bulk.clear),
            child: const Text('Clear'),
          ),
          const SizedBox(width: 8),
          FilledButton.icon(
            onPressed: _busy ? null : _submitBulk,
            icon: const Icon(Icons.upload_file, size: 18),
            label: const Text('Import accounts'),
          ),
        ],
      ),
    ],
  );

  Future<void> _submitBulk() async {
    final rows = <Map<String, dynamic>>[];
    final bad = <String>[];
    final lines = _bulk.text.split('\n');
    for (var i = 0; i < lines.length; i++) {
      final line = lines[i].trim();
      if (line.isEmpty || line.startsWith('#')) continue;
      final parts = line.split('|').map((p) => p.trim()).toList();
      if (parts.length < 5 || parts[0].isEmpty || parts[1].isEmpty) {
        bad.add('Line ${i + 1}: use name | email | phone | password | role');
        continue;
      }
      final role = parts[4];
      if (!AppRole.values.any((r) => r.name == role)) {
        bad.add('Line ${i + 1}: unknown role "$role"');
        continue;
      }
      if (role == AppRole.parent.name || role == AppRole.student.name) {
        bad.add('Line ${i + 1}: parents and pupils need a linked pupil — '
            'add them from the Guardian Registry or Students');
        continue;
      }
      rows.add({
        'name': parts[0],
        'email': parts[1],
        'phone': parts[2],
        'password': parts[3],
        'role': role,
      });
    }
    if (bad.isNotEmpty) {
      _snack(bad.first, error: true);
      return;
    }
    if (rows.isEmpty) {
      _snack('Add at least one account', error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final out = await _repo.bulkUsers(rows);
      final created = (out['created'] as List? ?? const []).length;
      final errors = (out['errors'] as List? ?? const []);
      _bulk.clear();
      _reload();
      if (errors.isEmpty) {
        _snack('$created ${created == 1 ? 'account' : 'accounts'} created');
      } else {
        final first = (errors.first as Map)['error'];
        _snack(
          '$created created, ${errors.length} failed: $first',
          error: true,
        );
      }
    } on ApiException catch (e) {
      _snack(
        e.isNetwork ? "Couldn't reach the school server." : e.message,
        error: true,
      );
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _ban(User u) async {
    final reason = TextEditingController();
    final expires = TextEditingController();
    String? error;
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text('Suspend ${u.name}?'),
          content: SizedBox(
            width: 420,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text(
                  'The account stops working at once: sign-in is refused and '
                  'existing sessions are revoked.',
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: reason,
                  decoration: const InputDecoration(
                    labelText: 'Reason (required)',
                    hintText: 'e.g. repeated lateness',
                  ),
                  maxLength: 300,
                ),
                TextField(
                  controller: expires,
                  readOnly: true,
                  decoration: InputDecoration(
                    labelText: 'Until (optional)',
                    hintText: 'Leave empty for indefinite',
                    suffixIcon: IconButton(
                      tooltip: 'Pick a date',
                      icon: const Icon(Icons.calendar_today_outlined, size: 18),
                      onPressed: () async {
                        final now = DateTime.now();
                        final picked = await showDatePicker(
                          context: ctx,
                          initialDate: now.add(const Duration(days: 7)),
                          firstDate: now,
                          lastDate: DateTime(now.year + 5),
                        );
                        if (picked != null) {
                          expires.text =
                              '${picked.year.toString().padLeft(4, '0')}-'
                              '${picked.month.toString().padLeft(2, '0')}-'
                              '${picked.day.toString().padLeft(2, '0')}';
                        }
                      },
                    ),
                  ),
                ),
                if (error != null) ...[
                  const SizedBox(height: 8),
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Text(
                      error!,
                      style: TextStyle(color: AppColors.danger),
                    ),
                  ),
                ],
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                if (reason.text.trim().isEmpty) {
                  setDialog(
                    () => error = 'A reason is required to suspend an account.',
                  );
                  return;
                }
                Navigator.pop(ctx, true);
              },
              child: const Text('Suspend'),
            ),
          ],
        ),
      ),
    );
    if (ok != true) return;
    await _run(
      () => _repo.banUser(
        u.id,
        reason: reason.text.trim(),
        expires: expires.text.trim(),
      ),
      '${u.name} suspended',
    );
  }

  Future<void> _unban(User u) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Lift the suspension on ${u.name}?'),
        content: const Text(
          'The account can sign in again immediately. Any ban reason is '
          'cleared.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Lift ban'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.unbanUser(u.id), '${u.name} reinstated');
  }
}
