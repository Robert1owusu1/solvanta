import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/models/school_term.dart';
import '../../core/models/student.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'records_models.dart';
import 'records_repository.dart';
import 'records_widgets.dart';

/// Transcripts: issue one student's official record, run a class batch,
/// download the archive, revoke a document, and verify a transcript number the
/// way a third party (an employer, another school) would — without an account.
class TranscriptsScreen extends StatefulWidget {
  const TranscriptsScreen({super.key, this.client, this.repository, this.role});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  /// Injected repository for widget tests (avoids a live server).
  final RecordsRepository? repository;

  /// Injected role for widget tests; the signed-in user otherwise.
  final AppRole? role;

  @override
  State<TranscriptsScreen> createState() => _TranscriptsScreenState();
}

typedef _TranscriptData = ({
  AppRole? role,
  String? teacherClassId,
  List<ClassRoom> classes,
  List<Student> students,
  List<Transcript> transcripts,
  List<TranscriptBatch> batches,
  SchoolTerm term,
});

class _TranscriptsScreenState extends State<TranscriptsScreen> {
  late final RecordsRepository _repo =
      widget.repository ?? RecordsRepository(client: widget.client);
  late Future<_TranscriptData> _data = _load();
  bool _busy = false;
  bool _verifying = false;

  String _classId = '';
  String _studentId = '';
  String _batchClassId = '';
  final TextEditingController _term = TextEditingController();
  final TextEditingController _verifyId = TextEditingController();
  VerifiedTranscript? _verified;
  String _verifyError = '';
  bool _seededTerm = false;

  bool get _online =>
      widget.repository != null ||
      widget.client != null ||
      ApiClient.isConfigured;

  Future<_TranscriptData> _load() async {
    if (!_online) {
      return (
        role: widget.role,
        teacherClassId: null,
        classes: const <ClassRoom>[],
        students: const <Student>[],
        transcripts: const <Transcript>[],
        batches: const <TranscriptBatch>[],
        term: SchoolTerm.fallback,
      );
    }
    final me = widget.role == null
        ? await AuthRepository().currentUser()
        : null;
    final role = widget.role ?? me?.role;
    final results = await Future.wait<Object>([
      _repo.classes(),
      _repo.students(),
      _repo.transcripts(),
      _repo.term(),
      role?.canManageTranscripts == true
          ? _repo.batches()
          : Future.value(const <TranscriptBatch>[]),
    ]);
    final term = results[3] as SchoolTerm;
    if (!_seededTerm) {
      _term.text = term.label;
      _seededTerm = true;
    }
    final classes = results[0] as List<ClassRoom>;
    final teacherClass = role == AppRole.teacher ? me?.classId : null;
    return (
      role: role,
      teacherClassId: teacherClass,
      classes: teacherClass == null
          ? classes
          : classes.where((c) => c.id == teacherClass).toList(),
      students: results[1] as List<Student>,
      transcripts: results[2] as List<Transcript>,
      batches: results[4] as List<TranscriptBatch>,
      term: term,
    );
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

  String _failure(Object error) => error is ApiException
      ? (error.isNetwork ? "Couldn't reach the school server." : error.message)
      : 'Something went wrong.';

  Future<void> _run(Future<void> Function() action, String done) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await action();
      if (done.isNotEmpty) _snack(done);
      _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _preview(_TranscriptData d) async {
    if (_studentId.isEmpty) {
      _snack('Choose a student first.', error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final snapshot = await _repo.previewTranscript(_studentId);
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: const Text('Transcript preview'),
          content: SizedBox(
            width: 460,
            child: SingleChildScrollView(
              child: _SnapshotPreview(snapshot: snapshot),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Close'),
            ),
          ],
        ),
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _generate() async {
    if (_studentId.isEmpty) {
      _snack('Choose a student first.', error: true);
      return;
    }
    await _run(() async {
      final t = await _repo.generateTranscript(_studentId);
      _studentId = '';
      _snack('Issued ${t.id}');
    }, '');
  }

  Future<void> _revoke(Transcript t) async {
    final reason = TextEditingController();
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Revoke ${t.studentName}\'s transcript?'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text(
              'The document stays in the history with the reason you give, '
              'but public verification will report it as revoked from now on.',
            ),
            const SizedBox(height: 12),
            TextField(
              controller: reason,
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
            onPressed: () => Navigator.pop(ctx, true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            child: const Text('Revoke'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    if (reason.text.trim().isEmpty) {
      _snack(
        'A reason is required: revocation is never anonymous.',
        error: true,
      );
      return;
    }
    await _run(
      () => _repo.revokeTranscript(t.id, reason: reason.text.trim()),
      'Transcript revoked',
    );
  }

  Future<void> _downloadPdf(Transcript t) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final bytes = await _repo.transcriptPdf(t.id);
      if (!mounted) return;
      await recordsShare(
        context,
        bytes,
        recordsFileName('${t.studentName} transcript'),
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _generateBatch(_TranscriptData d) async {
    if (_batchClassId.isEmpty) {
      _snack('Choose a class first.', error: true);
      return;
    }
    setState(() => _busy = true);
    try {
      final result = await _repo.generateBatch(
        classId: _batchClassId,
        term: _term.text.trim(),
      );
      final skipped = result.skipped.isEmpty
          ? ''
          : ' · ${result.skipped.length} skipped (no marked work)';
      _snack('${result.batch.count} transcripts issued$skipped');
      _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _downloadBatch(TranscriptBatch b) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final bytes = await _repo.batchZip(b.id);
      if (!mounted) return;
      await recordsShare(
        context,
        bytes,
        'transcripts ${b.classId}.zip',
        mime: 'application/zip',
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _verify() async {
    final id = _verifyId.text.trim();
    if (id.isEmpty) {
      setState(() => _verifyError = 'Enter a transcript number.');
      return;
    }
    setState(() {
      _verifying = true;
      _verifyError = '';
      _verified = null;
    });
    try {
      final result = await _repo.verifyTranscript(id);
      if (!mounted) return;
      setState(() => _verified = result);
    } catch (e) {
      if (!mounted) return;
      setState(() => _verifyError = _failure(e));
    } finally {
      if (mounted) setState(() => _verifying = false);
    }
  }

  @override
  void dispose() {
    _term.dispose();
    _verifyId.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Transcripts',
        subtitle: 'Issue, batch, revoke & verify',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _busy || !_online ? null : _reload,
          ),
        ],
      ),
      body: !_online
          ? const RecordsServerNote(
              what: 'Transcripts',
              why:
                  'A transcript is an official document frozen on the school '
                  'server, so it cannot be issued or verified offline.',
            )
          : FutureBuilder<_TranscriptData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return RecordsErrorNote(error: snap.error, onRetry: _reload);
                }
                final d = snap.data!;
                final manage = d.role?.canManageTranscripts ?? false;
                return DefaultTabController(
                  length: manage ? 3 : 2,
                  child: Column(
                    children: [
                      TabBar(
                        tabs: [
                          const Tab(text: 'Transcripts'),
                          if (manage) const Tab(text: 'Batches'),
                          const Tab(text: 'Verify'),
                        ],
                      ),
                      Expanded(
                        child: TabBarView(
                          children: [
                            _issueTab(d),
                            if (manage) _batchesTab(d),
                            _verifyTab(),
                          ],
                        ),
                      ),
                    ],
                  ),
                );
              },
            ),
    );
  }

  // --- Transcripts tab -----------------------------------------------------

  Widget _issueTab(_TranscriptData d) {
    final canIssue = d.role?.canGenerateTranscript ?? false;
    final names = [for (final s in d.students) s.fullName];
    final visible = _classId.isEmpty
        ? d.transcripts
        : d.transcripts.where((t) => t.classId == _classId).toList();
    final students = _classId.isEmpty
        ? d.students
        : d.students.where((s) => s.classId == _classId).toList();

    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Issue a transcript',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
                ),
                const SizedBox(height: 4),
                Text(
                  canIssue
                      ? 'The record is frozen when issued, so later mark changes '
                            'never rewrite a document that has already left school.'
                      : 'Your role can read and download transcripts but not '
                            'issue new ones.',
                  style: TextStyle(color: AppColors.muted, fontSize: 12),
                ),
                if (canIssue) ...[
                  const SizedBox(height: 12),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _classId.isEmpty ? null : _classId,
                    decoration: const InputDecoration(labelText: 'Class'),
                    hint: const Text('Choose a class'),
                    items: [
                      for (final c in d.classes)
                        DropdownMenuItem(
                          value: c.id,
                          child: Text('${c.displayName} · ${c.id}'),
                        ),
                    ],
                    onChanged: (v) => setState(() {
                      _classId = v ?? '';
                      _studentId = '';
                    }),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _studentId.isEmpty ? null : _studentId,
                    decoration: const InputDecoration(labelText: 'Student'),
                    hint: Text(
                      students.isEmpty
                          ? 'No students in this class'
                          : 'Choose a student',
                    ),
                    items: [
                      for (var i = 0; i < students.length; i++)
                        DropdownMenuItem(
                          value: students[i].id,
                          child: Text(students[i].fullName),
                        ),
                    ],
                    onChanged: (v) => setState(() => _studentId = v ?? ''),
                  ),
                  const SizedBox(height: 12),
                  Wrap(
                    spacing: 8,
                    runSpacing: 8,
                    children: [
                      FilledButton.icon(
                        onPressed: _busy ? null : _generate,
                        icon: const Icon(Icons.workspace_premium, size: 18),
                        label: const Text('Generate transcript'),
                      ),
                      OutlinedButton.icon(
                        onPressed: _busy ? null : () => _preview(d),
                        icon: const Icon(Icons.visibility_outlined, size: 18),
                        label: const Text('Preview'),
                      ),
                    ],
                  ),
                ],
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        Row(
          children: [
            const Expanded(
              child: Text(
                'Issued transcripts',
                style: TextStyle(fontWeight: FontWeight.w800, fontSize: 15),
              ),
            ),
            Text(
              '${visible.length}',
              style: TextStyle(color: AppColors.muted, fontSize: 12),
            ),
          ],
        ),
        const SizedBox(height: 6),
        if (visible.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 18),
            child: Text(
              'No transcripts yet. Issue one for a pupil with marked work, or '
              'run a class batch.',
              textAlign: TextAlign.center,
            ),
          )
        else
          for (final t in visible)
            _TranscriptCard(
              transcript: t,
              canRevoke: d.role?.canManageTranscripts ?? false,
              busy: _busy,
              onPdf: () => _downloadPdf(t),
              onRevoke: () => _revoke(t),
            ),
        if (names.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 12),
            child: Text(
              'No students are visible to this account yet.',
              textAlign: TextAlign.center,
            ),
          ),
      ],
    );
  }

  // --- Batches tab ---------------------------------------------------------

  Widget _batchesTab(_TranscriptData d) {
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Generate a class batch',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
                ),
                const SizedBox(height: 4),
                Text(
                  'One transcript per pupil with marked work. Pupils without '
                  'graded work are reported as skipped, never given an empty '
                  'official record.',
                  style: TextStyle(color: AppColors.muted, fontSize: 12),
                ),
                const SizedBox(height: 12),
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _batchClassId.isEmpty ? null : _batchClassId,
                  decoration: const InputDecoration(labelText: 'Class'),
                  hint: const Text('Choose a class'),
                  items: [
                    for (final c in d.classes)
                      DropdownMenuItem(
                        value: c.id,
                        child: Text('${c.displayName} · ${c.id}'),
                      ),
                  ],
                  onChanged: (v) => setState(() => _batchClassId = v ?? ''),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _term,
                  decoration: const InputDecoration(
                    labelText: 'Term',
                    helperText: 'e.g. Term 1 · 2026/2027',
                  ),
                ),
                const SizedBox(height: 12),
                FilledButton.icon(
                  onPressed: _busy ? null : () => _generateBatch(d),
                  icon: const Icon(Icons.playlist_add_check, size: 18),
                  label: const Text('Generate batch'),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        const Text(
          'Batch history',
          style: TextStyle(fontWeight: FontWeight.w800, fontSize: 15),
        ),
        const SizedBox(height: 6),
        if (d.batches.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 18),
            child: Text(
              'No batches yet. A batch keeps its own archive, so it can be '
              'downloaded again later.',
              textAlign: TextAlign.center,
            ),
          )
        else
          for (final b in d.batches)
            Card(
              margin: const EdgeInsets.symmetric(vertical: 4),
              child: Padding(
                padding: const EdgeInsets.all(12),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            '${b.classId} · ${b.count} transcript${b.count == 1 ? '' : 's'}',
                            style: const TextStyle(fontWeight: FontWeight.w700),
                          ),
                        ),
                        IconButton(
                          tooltip: 'Download ZIP',
                          onPressed: _busy ? null : () => _downloadBatch(b),
                          icon: const Icon(Icons.folder_zip_outlined),
                        ),
                      ],
                    ),
                    Text(
                      [
                        if (b.term.isNotEmpty) b.term,
                        b.createdBy,
                        b.createdAt,
                        b.id,
                      ].where((s) => s.isNotEmpty).join(' · '),
                      style: TextStyle(color: AppColors.muted, fontSize: 12),
                    ),
                  ],
                ),
              ),
            ),
      ],
    );
  }

  // --- Verify tab ----------------------------------------------------------

  Widget _verifyTab() {
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Verify a transcript number',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
                ),
                const SizedBox(height: 4),
                Text(
                  'Anyone can check a transcript with its number — an employer, '
                  'another school, a parent. Only the school, pupil, year and '
                  'validity are shown; never the marks.',
                  style: TextStyle(color: AppColors.muted, fontSize: 12),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: _verifyId,
                  textCapitalization: TextCapitalization.characters,
                  decoration: const InputDecoration(
                    labelText: 'Transcript number',
                    hintText: 'TRN-…',
                  ),
                  onSubmitted: (_) => _verify(),
                ),
                const SizedBox(height: 12),
                FilledButton.icon(
                  onPressed: _verifying ? null : _verify,
                  icon: _verifying
                      ? const SizedBox(
                          width: 16,
                          height: 16,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Icons.verified_outlined, size: 18),
                  label: const Text('Verify'),
                ),
                if (_verifyError.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Text(_verifyError, style: TextStyle(color: AppColors.danger)),
                ],
              ],
            ),
          ),
        ),
        if (_verified != null) ...[
          const SizedBox(height: 16),
          Card(
            margin: EdgeInsets.zero,
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      RecordsBadge(
                        label: _verified!.valid ? 'Valid' : 'Revoked',
                        color: _verified!.valid
                            ? AppColors.correct
                            : AppColors.danger,
                        icon: _verified!.valid
                            ? Icons.check_circle_outline
                            : Icons.block,
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          _verified!.id,
                          style: const TextStyle(
                            fontWeight: FontWeight.w700,
                            fontSize: 12,
                          ),
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                    ],
                  ),
                  const SizedBox(height: 10),
                  _VerifyRow('School', _verified!.schoolName),
                  _VerifyRow('Student', _verified!.studentName),
                  _VerifyRow('Class', _verified!.classId),
                  _VerifyRow('Year', _verified!.year),
                  if (_verified!.generatedAt.isNotEmpty)
                    _VerifyRow('Issued', _verified!.generatedAt),
                  if (_verified!.revokedAt.isNotEmpty)
                    _VerifyRow('Revoked', _verified!.revokedAt),
                  const SizedBox(height: 8),
                  Text(
                    _verified!.message,
                    style: TextStyle(color: AppColors.muted, fontSize: 12),
                  ),
                ],
              ),
            ),
          ),
        ],
      ],
    );
  }
}

class _VerifyRow extends StatelessWidget {
  const _VerifyRow(this.label, this.value);

  final String label;
  final String value;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 2),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        SizedBox(
          width: 76,
          child: Text(
            label,
            style: TextStyle(color: AppColors.muted, fontSize: 12),
          ),
        ),
        Expanded(
          child: Text(
            value.isEmpty ? '—' : value,
            style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 12),
          ),
        ),
      ],
    ),
  );
}

class _TranscriptCard extends StatelessWidget {
  const _TranscriptCard({
    required this.transcript,
    required this.canRevoke,
    required this.busy,
    required this.onPdf,
    required this.onRevoke,
  });

  final Transcript transcript;
  final bool canRevoke;
  final bool busy;
  final VoidCallback onPdf;
  final VoidCallback onRevoke;

  @override
  Widget build(BuildContext context) {
    final t = transcript;
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 8),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    t.studentName,
                    style: const TextStyle(fontWeight: FontWeight.w700),
                  ),
                ),
                RecordsBadge(
                  label: t.isRevoked ? 'Revoked' : 'Active',
                  color: t.isRevoked ? AppColors.danger : AppColors.correct,
                  icon: t.isRevoked ? Icons.block : Icons.check_circle_outline,
                ),
              ],
            ),
            const SizedBox(height: 2),
            Text(
              '${t.classId} · ${t.year} · ${t.generatedAt}',
              style: TextStyle(color: AppColors.muted, fontSize: 12),
            ),
            Text(
              t.id,
              style: TextStyle(color: AppColors.muted, fontSize: 11),
              overflow: TextOverflow.ellipsis,
            ),
            if (t.isRevoked && t.reason.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(top: 4),
                child: Text(
                  'Reason: ${t.reason}',
                  style: TextStyle(color: AppColors.danger, fontSize: 12),
                ),
              ),
            const SizedBox(height: 4),
            Wrap(
              spacing: 4,
              children: [
                TextButton.icon(
                  onPressed: busy ? null : onPdf,
                  icon: const Icon(Icons.picture_as_pdf_outlined, size: 18),
                  label: const Text('PDF'),
                ),
                if (canRevoke && !t.isRevoked)
                  TextButton.icon(
                    onPressed: busy ? null : onRevoke,
                    style: TextButton.styleFrom(
                      foregroundColor: AppColors.danger,
                    ),
                    icon: const Icon(Icons.block, size: 18),
                    label: const Text('Revoke'),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _SnapshotPreview extends StatelessWidget {
  const _SnapshotPreview({required this.snapshot});

  final TranscriptSnapshot snapshot;

  @override
  Widget build(BuildContext context) {
    if (snapshot.terms.isEmpty) {
      return const Text('No graded work is available for this student yet.');
    }
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          '${snapshot.studentName} · ${snapshot.classId}',
          style: const TextStyle(fontWeight: FontWeight.w800),
        ),
        const SizedBox(height: 2),
        Text(
          '${snapshot.schoolName} · ${snapshot.year}',
          style: TextStyle(color: AppColors.muted, fontSize: 12),
        ),
        for (final term in snapshot.terms) ...[
          const SizedBox(height: 12),
          Text(term.label, style: const TextStyle(fontWeight: FontWeight.w700)),
          const SizedBox(height: 4),
          for (final s in term.subjects)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 2),
              child: Row(
                children: [
                  Expanded(child: Text(s.subjectName)),
                  Text(
                    '${recordsAverage(s.average)}  ${s.grade}',
                    style: const TextStyle(fontWeight: FontWeight.w600),
                  ),
                ],
              ),
            ),
          const SizedBox(height: 4),
          Text(
            'Average ${recordsAverage(term.average)} · ${term.grade} · '
            'attendance ${term.attendancePercent.toStringAsFixed(0)}%',
            style: TextStyle(color: AppColors.muted, fontSize: 12),
          ),
        ],
      ],
    );
  }
}
