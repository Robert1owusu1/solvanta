import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/omr.dart';
import '../../core/models/role.dart';
import '../../core/models/subjects.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'omr_assessment_screen.dart';
import 'omr_repository.dart';
import 'omr_templates_screen.dart';

/// OMR papers (EduMetrics parity, Phase 6d).
///
/// The landing page lists the papers that are scanned on bubble sheets. A paper
/// is not a gradebook assessment: its marks are recorded from a sheet or the
/// roster, and it never finalises a report card by itself. Teachers run the
/// paper; leaders also own the shared sheet layouts.
class OmrScreen extends StatefulWidget {
  const OmrScreen({super.key, this.client, this.role});

  final ApiClient? client;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;

  @override
  State<OmrScreen> createState() => _OmrScreenState();
}

class _OmrScreenState extends State<OmrScreen> {
  AppRole _sessionRole = AppRole.staff;

  late final OmrRepository _repo = OmrRepository(client: widget.client);

  List<OmrAssessment> _papers = const [];
  bool _loading = true;
  Object? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canRead => _role.canReadOmr;
  bool get _canWrite => _role.canWriteOmr;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
    if (_online && _canRead) _load();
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
      final papers = await _repo.assessments();
      if (!mounted) return;
      setState(() {
        _papers = papers;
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

  Future<void> _openPaper(OmrAssessment paper) async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => OmrAssessmentScreen(
          assessment: paper,
          client: widget.client,
          role: widget.role,
        ),
      ),
    );
    if (mounted) await _load();
  }

  Future<void> _newPaper() async {
    final classes = await StudentsRepository().classes();
    if (!mounted) return;
    final saved = await showDialog<OmrAssessment>(
      context: context,
      builder: (_) =>
          _NewPaperDialog(repo: _repo, classes: classes, initial: null),
    );
    if (saved != null) {
      await _load();
      if (mounted) await _openPaper(saved);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'OMR Sheets',
        subtitle: _papers.isEmpty
            ? 'Bubble-sheet papers, scans & results'
            : '${_papers.length} paper${_papers.length == 1 ? '' : 's'}',
        actions: [
          if (_online && _canRead)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _load,
            ),
          if (_online && _canRead && _role.canManageOmrTemplates)
            IconButton(
              tooltip: 'Sheet templates',
              icon: const Icon(
                Icons.dashboard_customize_outlined,
                color: Colors.white,
              ),
              onPressed: () async {
                await Navigator.of(context).push(
                  MaterialPageRoute<void>(
                    builder: (_) => OmrTemplatesScreen(
                      client: widget.client,
                      role: widget.role,
                    ),
                  ),
                );
                if (mounted) await _load();
              },
            ),
        ],
      ),
      floatingActionButton: _online && _canWrite
          ? FloatingActionButton.extended(
              onPressed: _newPaper,
              icon: const Icon(Icons.add),
              label: const Text('New paper'),
            )
          : null,
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'OMR needs the school server',
              message:
                  'Sheets are read and graded on the server, so the '
                  'paper and its key stay in one place.',
            )
          : !_canRead
          ? const SvEmptyState(
              icon: Icons.lock_outline,
              title: 'Results are an exam view',
              message:
                  'A leader, teacher or support staff member can read '
                  'OMR papers.',
            )
          : _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null
          ? SvErrorState(
              message: _error is ApiException
                  ? (_error as ApiException).message
                  : 'Could not load OMR papers.',
              onRetry: _load,
            )
          : _body(),
    );
  }

  Widget _body() {
    if (_papers.isEmpty) {
      return RefreshIndicator(
        onRefresh: _load,
        child: ListView(
          children: const [
            SizedBox(height: 80),
            SvEmptyState(
              icon: Icons.grid_on,
              title: 'No OMR papers yet',
              message:
                  'Create a paper, print its bubble sheet and scan the '
                  'pages as they come in.',
            ),
          ],
        ),
      );
    }
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView.separated(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
        itemCount: _papers.length,
        separatorBuilder: (_, _) => const SizedBox(height: 10),
        itemBuilder: (context, i) {
          final paper = _papers[i];
          return Card(
            clipBehavior: Clip.antiAlias,
            child: ListTile(
              leading: CircleAvatar(
                backgroundColor: AppTheme.brand.withValues(alpha: .12),
                child: const Icon(Icons.grid_on, color: AppTheme.brand),
              ),
              title: Text(
                paper.name,
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
              subtitle: Text(
                [
                  subjectName(paper.subjectId),
                  paper.classId,
                  paper.assessmentType,
                  'max ${paper.maxScore}',
                ].where((s) => s.isNotEmpty).join(' · '),
              ),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => _openPaper(paper),
            ),
          );
        },
      ),
    );
  }
}

/// Creates or edits a paper. The class is asked for up front because both the
/// roster and the recorded marks come from it.
class _NewPaperDialog extends StatefulWidget {
  const _NewPaperDialog({
    required this.repo,
    required this.classes,
    required this.initial,
  });

  final OmrRepository repo;
  final List<ClassRoom> classes;
  final OmrAssessment? initial;

  @override
  State<_NewPaperDialog> createState() => _NewPaperDialogState();
}

class _NewPaperDialogState extends State<_NewPaperDialog> {
  late final _name = TextEditingController(text: widget.initial?.name ?? '');
  late final _max = TextEditingController(
    text: (widget.initial?.maxScore ?? 10).toString(),
  );
  late String _subjectId = widget.initial?.subjectId ?? subjects.first.id;
  late String _classId =
      widget.initial?.classId ??
      (widget.classes.isEmpty ? '' : widget.classes.first.id);
  late String _type = widget.initial?.assessmentType ?? 'TEST';
  bool _saving = false;
  String? _error;

  @override
  void dispose() {
    _name.dispose();
    _max.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final max = int.tryParse(_max.text.trim()) ?? 0;
    if (_name.text.trim().isEmpty || _classId.isEmpty || max < 1) {
      setState(
        () => _error =
            'A name, a class and a max score of at least 1 are required.',
      );
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      final paper = await widget.repo.saveAssessment(
        id: widget.initial?.id ?? '',
        name: _name.text.trim(),
        subjectId: _subjectId,
        classId: _classId,
        maxScore: max,
        assessmentType: _type,
      );
      if (!mounted) return;
      Navigator.of(context).pop(paper);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = e is ApiException ? e.message : 'Could not save the paper.';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.initial == null ? 'New OMR paper' : 'Edit paper'),
      content: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              TextField(
                controller: _name,
                decoration: const InputDecoration(labelText: 'Paper name'),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: _subjectId,
                decoration: const InputDecoration(labelText: 'Subject'),
                items: [
                  for (final s in subjects)
                    DropdownMenuItem(value: s.id, child: Text(s.name)),
                ],
                onChanged: (v) => setState(() => _subjectId = v ?? _subjectId),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: _classId.isEmpty ? null : _classId,
                decoration: const InputDecoration(labelText: 'Class'),
                items: [
                  for (final c in widget.classes)
                    DropdownMenuItem(value: c.id, child: Text(c.displayName)),
                ],
                onChanged: (v) => setState(() => _classId = v ?? ''),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: _type,
                decoration: const InputDecoration(labelText: 'Type'),
                items: [
                  for (final t in omrAssessmentTypes)
                    DropdownMenuItem(value: t, child: Text(t)),
                ],
                onChanged: (v) => setState(() => _type = v ?? _type),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _max,
                keyboardType: TextInputType.number,
                decoration: const InputDecoration(
                  labelText: 'Maximum score',
                  helperText: 'Marks are whole numbers, as in the gradebook.',
                ),
              ),
              if (_error != null) ...[
                const SizedBox(height: 12),
                Text(
                  _error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: _saving ? null : () => Navigator.of(context).pop(),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: _saving ? null : _save,
          child: _saving
              ? const SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Text('Save'),
        ),
      ],
    );
  }
}
