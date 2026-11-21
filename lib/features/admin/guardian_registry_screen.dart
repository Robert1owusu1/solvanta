import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/structure.dart';
import '../../core/models/student.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'structure_repository.dart';
import 'structure_widgets.dart';

/// The school's guardian registry, the parent-link request queue, and a bulk
/// import that creates parent accounts (or adds children to an existing one).
class GuardianRegistryScreen extends StatefulWidget {
  const GuardianRegistryScreen({super.key, this.client});

  final ApiClient? client;

  @override
  State<GuardianRegistryScreen> createState() => _GuardianRegistryScreenState();
}

typedef _GuardianData = ({
  List<Guardian> families,
  List<GuardianLinkRequest> requests,
  List<Student> students,
});

class _GuardianRegistryScreenState extends State<GuardianRegistryScreen> {
  late final StructureRepository _repo = StructureRepository(
    client: widget.client,
  );
  late Future<_GuardianData> _data = _load();
  bool _busy = false;
  final _bulk = TextEditingController();

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_GuardianData> _load() async {
    if (!_online) {
      return (
        families: const <Guardian>[],
        requests: const <GuardianLinkRequest>[],
        students: const <Student>[],
      );
    }
    final families = await _repo.guardians();
    final requests = await _repo.guardianRequests();
    final students = [for (final r in await _apiStudents()) r];
    return (families: families, requests: requests, students: students);
  }

  Future<List<Student>> _apiStudents() async {
    final api = widget.client ?? ApiClient();
    final rows = await api.get('/api/students') as List;
    return [
      for (final r in rows)
        Student.fromJson((r as Map).cast<String, dynamic>()),
    ];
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

  String _studentName(_GuardianData d, String id) {
    final s = d.students.where((x) => x.id == id).firstOrNull;
    return s == null ? id : '${s.fullName} · $id';
  }

  String _parentName(_GuardianData d, String id) =>
      d.families.where((g) => g.userId == id).firstOrNull?.name ?? id;

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 3,
      child: Scaffold(
        appBar: SvScreenHeader(
          title: 'Guardian Registry',
          subtitle: 'Families, link requests & bulk import',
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
                Tab(text: 'Families'),
                Tab(text: 'Requests'),
                Tab(text: 'Bulk import'),
              ],
            ),
            Expanded(
              child: !_online
                  ? const StructureOfflineNote(
                      what: 'Guardian links',
                      why:
                          'A link decides who may see a child, so it is shared '
                          'with the school and never queued offline.',
                    )
                  : FutureBuilder<_GuardianData>(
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
                          children: [_families(d), _requests(d), _bulkTab()],
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _families(_GuardianData d) {
    if (d.families.isEmpty) {
      return const StructureEmptyNote(
        text:
            'No parent accounts yet. Use Bulk import or create a parent '
            'account in Students & Parents.',
      );
    }
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        for (final g in d.families)
          Card(
            margin: const EdgeInsets.symmetric(vertical: 4),
            child: ListTile(
              leading: CircleAvatar(
                backgroundColor: AppTheme.brand.withValues(alpha: .12),
                child: Text(g.name.isEmpty ? '?' : g.name[0].toUpperCase()),
              ),
              title: Text(g.name),
              subtitle: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text([g.email, if (g.phone.isNotEmpty) g.phone].join(' · ')),
                  const SizedBox(height: 6),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      if (g.studentIds.isEmpty)
                        const Text(
                          'No children linked',
                          style: TextStyle(fontSize: 12),
                        ),
                      for (final id in g.studentIds)
                        Chip(
                          visualDensity: VisualDensity.compact,
                          label: Text(_studentName(d, id)),
                        ),
                    ],
                  ),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Widget _requests(_GuardianData d) {
    final pending = d.requests.where((r) => r.isPending).toList();
    final decided = d.requests.where((r) => !r.isPending).toList();
    if (d.requests.isEmpty) {
      return const StructureEmptyNote(
        text:
            'No link requests yet. Parents can ask from their own '
            '"Link a Child" screen.',
      );
    }
    Widget row(GuardianLinkRequest r) => Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: ListTile(
        leading: Icon(
          r.isApproved
              ? Icons.check_circle_outline
              : r.isPending
              ? Icons.hourglass_empty
              : Icons.cancel_outlined,
          color: r.isApproved
              ? AppColors.success
              : r.isPending
              ? AppColors.gold
              : AppColors.danger,
        ),
        title: Text(
          '${_parentName(d, r.parentUserId)} → '
          '${_studentName(d, r.studentId)}',
        ),
        subtitle: Text(
          [
            r.status,
            if (r.relation.isNotEmpty) r.relation,
            if (r.note.isNotEmpty) r.note,
            if (r.isPending && !r.studentFound)
              'Student not on the roster — cannot be approved',
          ].join(' · '),
        ),
        trailing: r.isPending
            ? Wrap(
                spacing: 4,
                children: [
                  TextButton(
                    onPressed: _busy
                        ? null
                        : () => _run(
                            () => _repo.decideGuardianRequest(
                              r.id,
                              approve: true,
                            ),
                            'Child linked to ${_parentName(d, r.parentUserId)}',
                          ),
                    child: const Text('Approve'),
                  ),
                  TextButton(
                    onPressed: _busy
                        ? null
                        : () => _run(
                            () => _repo.decideGuardianRequest(
                              r.id,
                              approve: false,
                            ),
                            'Request rejected',
                          ),
                    child: const Text('Reject'),
                  ),
                ],
              )
            : null,
      ),
    );
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        if (pending.isNotEmpty) ...[
          const SvSectionTitle('Waiting for a decision'),
          for (final r in pending) row(r),
        ],
        if (decided.isNotEmpty) ...[
          const SvSectionTitle('Decided'),
          for (final r in decided) row(r),
        ],
      ],
    );
  }

  Widget _bulkTab() => ListView(
    padding: const EdgeInsets.all(12),
    children: [
      const Text(
        'One family per line, fields separated by "|":\n'
        'name | email | phone | password | studentId1,studentId2',
        style: TextStyle(fontWeight: FontWeight.w700),
      ),
      const SizedBox(height: 6),
      const Text(
        'An existing parent account is reused and the extra children are '
        'linked — re-running the same import is safe. Passwords are only '
        'needed for new accounts.',
      ),
      const SizedBox(height: 10),
      TextField(
        controller: _bulk,
        minLines: 6,
        maxLines: 14,
        decoration: const InputDecoration(
          border: OutlineInputBorder(),
          hintText: 'Ama Mensah | ama@example.com | 0240000000 | Parent123 | STU-001,STU-002',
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
            label: const Text('Import guardians'),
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
        bad.add(
          'Line ${i + 1}: use name | email | phone | password | students',
        );
        continue;
      }
      rows.add({
        'name': parts[0],
        'email': parts[1],
        'phone': parts[2],
        'password': parts[3],
        'studentIds': parts[4]
            .split(',')
            .map((s) => s.trim())
            .where((s) => s.isNotEmpty)
            .toList(),
      });
    }
    if (bad.isNotEmpty) {
      _snack(bad.first, error: true);
      return;
    }
    if (rows.isEmpty) {
      _snack('Add at least one family', error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final out = await _repo.bulkGuardians(rows);
      final created = (out['created'] as List? ?? const []).length;
      final linked = (out['linked'] as List? ?? const []).length;
      final errors = (out['errors'] as List? ?? const []);
      _bulk.clear();
      _reload();
      if (errors.isEmpty) {
        _snack('$created created, $linked updated');
      } else {
        final first = (errors.first as Map)['error'];
        _snack(
          '$created created, $linked updated, ${errors.length} '
          'failed: $first',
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
}
