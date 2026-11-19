import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/structure.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../admin/structure_repository.dart';
import '../admin/structure_widgets.dart';

/// A parent's own view of their children and link requests.
///
/// The school's roster is never listed here: a parent types the student id the
/// school gave them. An unknown id is accepted as a request (so the form cannot
/// be used to enumerate pupils) and the parent sees only that it is pending.
class GuardianLinkScreen extends StatefulWidget {
  const GuardianLinkScreen({super.key, this.client});

  final ApiClient? client;

  @override
  State<GuardianLinkScreen> createState() => _GuardianLinkScreenState();
}

typedef _LinkData = ({Guardian me, List<GuardianLinkRequest> requests});

class _GuardianLinkScreenState extends State<GuardianLinkScreen> {
  late final StructureRepository _repo = StructureRepository(
    client: widget.client,
  );
  late Future<_LinkData> _data = _load();
  bool _busy = false;
  final _studentId = TextEditingController();
  final _relation = TextEditingController();
  final _note = TextEditingController();

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_LinkData> _load() async {
    if (!_online) {
      return (
        me: const Guardian(userId: '', name: '', email: ''),
        requests: const <GuardianLinkRequest>[],
      );
    }
    final me = await _repo.myGuardian();
    final requests = await _repo.myGuardianRequests();
    return (me: me, requests: requests);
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

  @override
  void dispose() {
    _studentId.dispose();
    _relation.dispose();
    _note.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Link a Child',
        subtitle: 'Children on your account & link requests',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _busy ? null : _reload,
          ),
        ],
      ),
      body: !_online
          ? const StructureOfflineNote(
              what: 'Guardian links',
              why:
                  'A link decides which child you can see, so it is shared '
                  'with the school and never queued offline.',
            )
          : FutureBuilder<_LinkData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return StructureErrorNote(
                    error: snap.error,
                    onRetry: _reload,
                  );
                }
                return _content(snap.data!);
              },
            ),
    );
  }

  Widget _content(_LinkData d) {
    final linked = d.me.students;
    final pending = d.requests.where((r) => r.isPending).toList();
    final decided = d.requests.where((r) => !r.isPending).toList();
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        const SvSectionTitle('My children'),
        if (linked.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 12),
            child: Text(
              'No children linked yet. Ask the school for your child\'s '
              'student ID, then send a link request below.',
              textAlign: TextAlign.center,
            ),
          ),
        for (final s in linked)
          Card(
            margin: const EdgeInsets.symmetric(vertical: 4),
            child: ListTile(
              leading: const Icon(Icons.school_outlined),
              title: Text(s.fullName),
              subtitle: Text(
                [s.id, if (s.admissionNo.isNotEmpty) s.admissionNo].join(' · '),
              ),
            ),
          ),
        const SizedBox(height: 8),
        const SvSectionTitle('Request a link'),
        Card(
          margin: const EdgeInsets.symmetric(vertical: 4),
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              children: [
                TextField(
                  controller: _studentId,
                  textCapitalization: TextCapitalization.characters,
                  decoration: const InputDecoration(
                    labelText: 'Student ID',
                    hintText: 'e.g. STU-001',
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _relation,
                  decoration: const InputDecoration(
                    labelText: 'Relationship (optional)',
                    hintText: 'e.g. mother, uncle',
                  ),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _note,
                  maxLines: 2,
                  decoration: const InputDecoration(
                    labelText: 'Note to the school (optional)',
                  ),
                ),
                const SizedBox(height: 10),
                Align(
                  alignment: Alignment.centerRight,
                  child: FilledButton.icon(
                    onPressed: _busy ? null : _submit,
                    icon: const Icon(Icons.send, size: 18),
                    label: const Text('Send request'),
                  ),
                ),
              ],
            ),
          ),
        ),
        if (pending.isNotEmpty) ...[
          const SizedBox(height: 8),
          const SvSectionTitle('Waiting for the school'),
          for (final r in pending)
            Card(
              margin: const EdgeInsets.symmetric(vertical: 4),
              child: ListTile(
                leading: const Icon(Icons.hourglass_empty),
                title: Text('Student ${r.studentId}'),
                subtitle: Text(
                  [
                    'Pending',
                    if (r.relation.isNotEmpty) r.relation,
                    if (r.note.isNotEmpty) r.note,
                  ].join(' · '),
                ),
              ),
            ),
        ],
        if (decided.isNotEmpty) ...[
          const SizedBox(height: 8),
          const SvSectionTitle('Decided'),
          for (final r in decided)
            Card(
              margin: const EdgeInsets.symmetric(vertical: 4),
              child: ListTile(
                leading: Icon(
                  r.isApproved
                      ? Icons.check_circle_outline
                      : Icons.cancel_outlined,
                  color: r.isApproved ? AppColors.success : AppColors.danger,
                ),
                title: Text('Student ${r.studentId}'),
                subtitle: Text(
                  [
                    r.isApproved ? 'Approved' : 'Not approved',
                    if (r.decidedAt.isNotEmpty) r.decidedAt,
                  ].join(' · '),
                ),
              ),
            ),
        ],
      ],
    );
  }

  Future<void> _submit() async {
    final studentId = _studentId.text.trim();
    if (studentId.isEmpty) {
      _snack('Enter the student ID the school gave you', error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      await _repo.requestGuardianLink(
        studentId: studentId,
        relation: _relation.text.trim(),
        note: _note.text.trim(),
      );
      _studentId.clear();
      _relation.clear();
      _note.clear();
      _snack('Request sent. The school will review it.');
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
}
