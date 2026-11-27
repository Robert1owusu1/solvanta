import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/api/remote_data_source.dart';
import '../../core/models/billing.dart';
import '../../core/models/capabilities.dart';
import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/models/school.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../admin/admin_repository.dart';
import '../auth/auth_repository.dart';
import '../settings/my_plan_screen.dart';

/// The independent owner's teaching team (workflow IT-2).
///
/// The owner is the first seat; they add teacher accounts with a temporary
/// password, assign a main class, reset a password, suspend an account and
/// appoint exactly one co-admin. A plain teammate never reaches this screen:
/// it is registered for `schoolAdmin` in an independent workspace only.
class TeamScreen extends StatefulWidget {
  const TeamScreen({super.key, this.remote});

  final RemoteDataSource? remote;

  @override
  State<TeamScreen> createState() => _TeamScreenState();
}

typedef _TeamData = ({
  List<User> team,
  School? school,
  List<ClassRoom> classes,
  User? me,
  MyBilling? billing,
});

class _TeamScreenState extends State<TeamScreen> {
  RemoteDataSource get _remote => widget.remote ?? RemoteDataSource();
  bool get _online => widget.remote != null || ApiClient.isConfigured;

  late Future<_TeamData> _data = _load();
  bool _busy = false;

  Future<_TeamData> _load() async {
    final team = await _remote.team();
    final school = await AdminRepository().school();
    final classes = await AdminRepository().classes();
    final me = await AuthRepository().currentUser();
    MyBilling? billing;
    try {
      billing = await _remote.myBilling();
      Capabilities.applyBilling(billing);
    } catch (_) {
      // The team still works when the billing document is unavailable; the
      // seat card simply falls back to the team length.
    }
    return (team: team, school: school, classes: classes, me: me, billing: billing);
  }

  void _refresh() => setState(() {
        _data = _load();
      });

  void _snack(String message, {bool error = false}) {
    if (mounted) svSnack(context, message, error: error);
  }

  Future<void> _run(Future<void> Function() action) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await action();
    } on ApiException catch (e) {
      _snack(e.message, error: true);
    } catch (e) {
      _snack('Could not save your changes. Please try again.', error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  String _className(List<ClassRoom> classes, String? id) {
    if (id == null || id.isEmpty) return '';
    for (final c in classes) {
      if (c.id == id) return c.displayName;
    }
    return id;
  }

  Future<void> _createTeacher(_TeamData data) async {
    final name = TextEditingController();
    final email = TextEditingController();
    final phone = TextEditingController();
    final password = TextEditingController();
    String classId = '';
    final classes = data.classes;

    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setSheet) => AlertDialog(
          title: const Text('Add a teacher'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                TextField(
                  controller: name,
                  autofocus: true,
                  decoration: const InputDecoration(labelText: 'Full name'),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: email,
                  keyboardType: TextInputType.emailAddress,
                  decoration: const InputDecoration(
                    labelText: 'Email (their sign-in)',
                  ),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: phone,
                  keyboardType: TextInputType.phone,
                  decoration: const InputDecoration(labelText: 'Phone (optional)'),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: password,
                  obscureText: true,
                  decoration: const InputDecoration(
                    labelText: 'Temporary password',
                    helperText: 'Share it with them; they can change it later.',
                  ),
                ),
                const SizedBox(height: 12),
                DropdownButtonFormField<String>(
                  initialValue: classId.isEmpty ? null : classId,
                  isExpanded: true,
                  decoration: const InputDecoration(
                    labelText: 'Main class (optional)',
                  ),
                  items: [
                    const DropdownMenuItem(value: '', child: Text('No class yet')),
                    for (final c in classes)
                      DropdownMenuItem(value: c.id, child: Text(c.displayName)),
                  ],
                  onChanged: (v) => setSheet(() => classId = v ?? ''),
                ),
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
                if (name.text.trim().isEmpty ||
                    email.text.trim().isEmpty ||
                    password.text.isEmpty) {
                  svSnack(ctx, 'Name, email and a temporary password are required.',
                      error: true);
                  return;
                }
                Navigator.pop(ctx, true);
              },
              child: const Text('Add teacher'),
            ),
          ],
        ),
      ),
    );
    if (ok != true) return;

    await _run(() async {
      await _remote.createTeamTeacher(
        name: name.text.trim(),
        email: email.text.trim(),
        phone: phone.text.trim(),
        password: password.text,
        classId: classId,
      );
      _snack('Teacher added. Share the email and temporary password.');
      _refresh();
    });
  }

  Future<void> _editTeacher(_TeamData data, User member) async {
    final name = TextEditingController(text: member.name);
    final phone = TextEditingController(text: member.phone);
    String classId = member.classId ?? '';
    final classes = data.classes;

    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setSheet) => AlertDialog(
          title: Text('Edit ${member.name}'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              TextField(
                controller: name,
                decoration: const InputDecoration(labelText: 'Full name'),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: phone,
                keyboardType: TextInputType.phone,
                decoration: const InputDecoration(labelText: 'Phone'),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: classId.isEmpty ? null : classId,
                isExpanded: true,
                decoration: const InputDecoration(labelText: 'Main class'),
                items: [
                  const DropdownMenuItem(value: '', child: Text('No class yet')),
                  for (final c in classes)
                    DropdownMenuItem(value: c.id, child: Text(c.displayName)),
                ],
                onChanged: (v) => setSheet(() => classId = v ?? ''),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                if (name.text.trim().isEmpty) {
                  svSnack(ctx, 'Name cannot be empty.', error: true);
                  return;
                }
                Navigator.pop(ctx, true);
              },
              child: const Text('Save'),
            ),
          ],
        ),
      ),
    );
    if (ok != true) return;

    await _run(() async {
      await _remote.updateTeamTeacher(
        member.id,
        name: name.text.trim(),
        phone: phone.text.trim(),
        classId: classId,
      );
      _snack('${name.text.trim()} updated.');
      _refresh();
    });
  }

  Future<void> _resetPassword(User member) async {
    final password = TextEditingController();
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Reset ${member.name}\'s password'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text('They are signed out everywhere. Share the new '
                'temporary password with them.'),
            const SizedBox(height: 12),
            TextField(
              controller: password,
              obscureText: true,
              autofocus: true,
              decoration: const InputDecoration(labelText: 'New password'),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () {
              if (password.text.isEmpty) {
                svSnack(ctx, 'Enter the new password.', error: true);
                return;
              }
              Navigator.pop(ctx, true);
            },
            child: const Text('Reset'),
          ),
        ],
      ),
    );
    if (ok != true) return;

    await _run(() async {
      await _remote.resetTeamTeacherPassword(member.id, password.text);
      _snack('Password reset. Share the new one with ${member.name}.');
    });
  }

  Future<void> _ban(User member) async {
    final reason = TextEditingController();
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Suspend ${member.name}?'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text('They are signed out and cannot sign in until you '
                'lift the suspension.'),
            const SizedBox(height: 12),
            TextField(
              controller: reason,
              autofocus: true,
              maxLength: 300,
              decoration: const InputDecoration(labelText: 'Reason'),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            onPressed: () {
              if (reason.text.trim().isEmpty) {
                svSnack(ctx, 'A reason is required.', error: true);
                return;
              }
              Navigator.pop(ctx, true);
            },
            child: const Text('Suspend'),
          ),
        ],
      ),
    );
    if (ok != true) return;

    await _run(() async {
      await _remote.banTeamTeacher(member.id, reason: reason.text.trim());
      _snack('${member.name} suspended.');
      _refresh();
    });
  }

  Future<void> _unban(User member) async {
    await _run(() async {
      await _remote.unbanTeamTeacher(member.id);
      _snack('${member.name} can sign in again.');
      _refresh();
    });
  }

  Future<void> _makeCoAdmin(User member) async {
    final ok = await svConfirm(
      context,
      title: 'Make ${member.name} co-admin?',
      message: 'A co-admin can add teachers, assign classes and manage the '
          'team while you are away. There is only one co-admin. They cannot '
          'remove you or appoint another co-admin.',
      confirmLabel: 'Make co-admin',
    );
    if (!ok) return;

    await _run(() async {
      await _remote.appointCoAdmin(member.id);
      _snack('${member.name} is now the co-admin.');
      _refresh();
    });
  }

  Future<void> _removeCoAdmin(User member, {required bool self}) async {
    final ok = await svConfirm(
      context,
      title: self ? 'Step down as co-admin?' : 'Remove ${member.name} as co-admin?',
      message: self
          ? 'You become a teacher again. The owner keeps running the team.'
          : 'They become a teacher again. The owner keeps running the team.',
      confirmLabel: self ? 'Step down' : 'Remove',
      destructive: true,
    );
    if (!ok) return;

    await _run(() async {
      await _remote.removeCoAdmin(member.id);
      _snack(self ? 'You are a teacher again.' : '${member.name} is a teacher again.');
      _refresh();
    });
  }

  Future<void> _makeOwner(User member) async {
    final ok = await svConfirm(
      context,
      title: 'Hand the workspace to ${member.name}?',
      message: 'They become the owner and can manage the team, classes and '
          'plan. You become a normal teacher. Only the new owner can hand it '
          'back.',
      confirmLabel: 'Hand over',
      destructive: true,
    );
    if (!ok) return;

    await _run(() async {
      await _remote.transferWorkspaceOwnership(member.id);
      _snack('${member.name} is now the workspace owner.');
      if (mounted) Navigator.of(context).maybePop();
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'My Team',
        subtitle: 'Teachers who share this workspace',
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Server required',
              message: 'Your team lives on the server. Connect to manage it.',
            )
          : FutureBuilder<_TeamData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const SvListSkeleton();
                }
                if (snap.hasError || snap.data == null) {
                  return SvErrorState(
                    message: 'Could not load your team',
                    onRetry: _refresh,
                  );
                }
                return _content(snap.data!);
              },
            ),
    );
  }

  Widget _content(_TeamData data) {
    final me = data.me;
    final school = data.school;
    // The module is only registered for the owner and the co-admin; this guard
    // keeps a deep link from showing a teammate an empty, actionless team.
    if (me == null || me.role != AppRole.schoolAdmin) {
      return const SvEmptyState(
        icon: Icons.lock_outline,
        title: 'Only the owner manages the team',
        message: 'Ask the teacher who owns this workspace to add or change '
            'teacher accounts.',
      );
    }
    final isOwner = school != null &&
        school.ownerUserId.isNotEmpty &&
        school.ownerUserId == me.id;
    final coAdmin = data.team.where((u) =>
        u.role == AppRole.schoolAdmin && u.id != school?.ownerUserId);
    final hasCoAdmin = coAdmin.isNotEmpty;
    final limit = data.billing?.plan.limitLabel('max_teachers') ?? 'Unlimited';
    final used = data.team.length;

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
      children: [
        _seatCard(used: used, limit: limit),
        const SizedBox(height: 12),
        Row(
          children: [
            const Expanded(child: SvSectionTitle('Team')),
            TextButton.icon(
              onPressed: _busy ? null : () => _createTeacher(data),
              icon: const Icon(Icons.person_add_alt_1),
              label: const Text('Add teacher'),
            ),
          ],
        ),
        if (_busy) const LinearProgressIndicator(minHeight: 2),
        for (final member in data.team)
          _memberCard(
            data: data,
            member: member,
            isOwner: isOwner,
            isMe: member.id == me.id,
            isWorkspaceOwner: member.id == school?.ownerUserId,
            isCoAdmin: member.role == AppRole.schoolAdmin &&
                member.id != school?.ownerUserId,
            hasCoAdmin: hasCoAdmin,
          ),
        const SizedBox(height: 16),
        Text(
          'Every teacher signs in with their own email and password. They see '
          'the classes you assign; only you and the co-admin add teachers and '
          'classes.',
          style: TextStyle(fontSize: 12, color: AppColors.muted),
        ),
      ],
    );
  }

  Widget _seatCard({
    required int used,
    required String limit,
  }) {
    final numericLimit = int.tryParse(limit);
    final atLimit = numericLimit != null && used >= numericLimit;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(20),
        child: Row(
          children: [
            CircleAvatar(
              radius: 24,
              backgroundColor: AppTheme.brand.withValues(alpha: .14),
              child: Icon(Icons.groups_2_outlined, color: AppColors.brand),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('$used of $limit seats used',
                      style: const TextStyle(
                          fontSize: 16, fontWeight: FontWeight.w700)),
                  const SizedBox(height: 3),
                  Text(
                    'Seats include you, the owner.',
                    style: TextStyle(fontSize: 12.5, color: AppColors.body),
                  ),
                ],
              ),
            ),
            if (atLimit)
              TextButton(
                onPressed: () => Navigator.of(context).push(MaterialPageRoute(
                    builder: (_) => const MyPlanScreen())),
                child: const Text('Upgrade'),
              ),
          ],
        ),
      ),
    );
  }

  Widget _memberCard({
    required _TeamData data,
    required User member,
    required bool isOwner,
    required bool isMe,
    required bool isWorkspaceOwner,
    required bool isCoAdmin,
    required bool hasCoAdmin,
  }) {
    final className = _className(data.classes, member.classId);
    final canManage = isOwner || member.role == AppRole.teacher;
    // The co-admin may manage teachers. Only the owner manages the co-admin,
    // and nobody manages the owner here.
    final manageable =
        !isWorkspaceOwner && (isOwner || (isMe && isCoAdmin) || !isCoAdmin);

    return Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: ListTile(
        leading: CircleAvatar(
          backgroundColor: AppTheme.brand.withValues(alpha: .1),
          child: Text(member.name.isEmpty ? '?' : member.name.substring(0, 1)),
        ),
        title: Row(
          children: [
            Flexible(
              child: Text(
                member.name,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
            ),
            if (isMe) const SizedBox(width: 6),
            if (isMe)
              Text('(you)',
                  style: TextStyle(fontSize: 12, color: AppColors.muted)),
          ],
        ),
        subtitle: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(member.email, overflow: TextOverflow.ellipsis),
            if (className.isNotEmpty)
              Text('Main class: $className',
                  style: TextStyle(fontSize: 12, color: AppColors.body)),
            const SizedBox(height: 4),
            Wrap(
              spacing: 6,
              children: [
                if (isWorkspaceOwner)
                  SvStatusBadge(
                    label: 'Owner',
                    icon: Icons.workspace_premium,
                    color: AppColors.brand,
                  ),
                if (isCoAdmin)
                  SvStatusBadge(
                    label: 'Co-admin',
                    icon: Icons.admin_panel_settings_outlined,
                    color: AppColors.brand,
                  ),
                if (member.banActive)
                  SvStatusBadge(
                    label: 'Suspended',
                    icon: Icons.block,
                    color: AppColors.danger,
                  ),
              ],
            ),
          ],
        ),
        trailing: !manageable
            ? null
            : PopupMenuButton<String>(
                tooltip: 'Team actions',
                onSelected: (value) => switch (value) {
                  'edit' => _editTeacher(data, member),
                  'reset' => _resetPassword(member),
                  'ban' => _ban(member),
                  'unban' => _unban(member),
                  'coadmin' => _makeCoAdmin(member),
                  'owner' => _makeOwner(member),
                  'stepdown' => _removeCoAdmin(member, self: true),
                  'remove' => _removeCoAdmin(member, self: false),
                  _ => null,
                },
                itemBuilder: (_) => [
                  if (canManage) ...[
                    const PopupMenuItem(value: 'edit', child: Text('Edit')),
                    const PopupMenuItem(
                        value: 'reset', child: Text('Reset password')),
                    if (member.banActive)
                      const PopupMenuItem(
                          value: 'unban', child: Text('Lift suspension'))
                    else
                      const PopupMenuItem(
                          value: 'ban', child: Text('Suspend')),
                  ],
                  if (isOwner && !hasCoAdmin && member.role == AppRole.teacher)
                    const PopupMenuItem(
                        value: 'coadmin', child: Text('Make co-admin')),
                  if (isCoAdmin && isMe)
                    const PopupMenuItem(
                        value: 'stepdown', child: Text('Step down as co-admin')),
                  if (isCoAdmin && isOwner)
                    const PopupMenuItem(
                        value: 'remove', child: Text('Remove co-admin')),
                  if (isOwner && !isMe)
                    const PopupMenuItem(
                        value: 'owner',
                        child: Text('Make workspace owner')),
                ],
              ),
      ),
    );
  }
}
