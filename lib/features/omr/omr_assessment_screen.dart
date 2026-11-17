import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import '../../core/api/api_client.dart';
import '../../core/models/omr.dart';
import '../../core/models/role.dart';
import '../../core/models/subjects.dart';
import '../../core/platform/file_share.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'omr_repository.dart';
import 'omr_review_screen.dart';

/// One OMR paper: the roster and its marks, the answer key, the scanned pages
/// and the results.
///
/// Every mark shown here is the server's: a scan is graded against the key on
/// the server, and a mark entered by hand is recorded as `manual`. The screen
/// never computes a total from what it happens to have loaded.
class OmrAssessmentScreen extends StatefulWidget {
  const OmrAssessmentScreen({
    super.key,
    required this.assessment,
    this.client,
    this.role,
  });

  final OmrAssessment assessment;
  final ApiClient? client;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;

  @override
  State<OmrAssessmentScreen> createState() => _OmrAssessmentScreenState();
}

class _OmrAssessmentScreenState extends State<OmrAssessmentScreen> {
  AppRole _sessionRole = AppRole.staff;

  late final OmrRepository _repo = OmrRepository(client: widget.client);
  final _picker = ImagePicker();

  List<OmrRosterRow> _roster = const [];
  List<OmrTemplate> _templates = const [];
  List<OmrJob> _jobs = const [];
  OmrAnswerKey? _key;
  OmrAnalytics? _analytics;
  Map<String, String> _answers = {};
  String _templateId = '';
  String? _pupilId;
  bool _loading = true;
  bool _working = false;
  Object? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canWrite => _role.canWriteOmr;

  OmrTemplate? get _template {
    for (final t in _templates) {
      if (t.id == _templateId) return t;
    }
    for (final t in _templates) {
      if (t.id == _key?.templateId) return t;
    }
    return _templates.isEmpty ? null : _templates.first;
  }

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
      final roster = await _repo.roster(widget.assessment.id);
      final templates = await _repo.templates(active: 'true');
      final key = await _repo.answerKey(widget.assessment.id);
      final jobs = await _repo.jobs(assessmentId: widget.assessment.id);
      final analytics = await _repo.analytics(widget.assessment.id);
      if (!mounted) return;
      setState(() {
        _roster = roster;
        _templates = templates;
        _key = key;
        _jobs = jobs;
        _analytics = analytics;
        _templateId =
            key?.templateId ?? (templates.isEmpty ? '' : templates.first.id);
        _answers = {
          for (final e in (key?.answers ?? const {}).entries) e.key: e.value,
        };
        _pupilId = roster.isEmpty ? null : roster.first.studentId;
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

  Future<void> _saveKey() async {
    final template = _template;
    if (template == null) {
      _say('Create a sheet template before recording the key.');
      return;
    }
    final answers = <String, String>{
      for (final e in _answers.entries)
        if (e.value.isNotEmpty) e.key: e.value,
    };
    if (answers.isEmpty) {
      _say('Answer at least one question.');
      return;
    }
    setState(() => _working = true);
    try {
      final saved = await _repo.saveAnswerKey(
        id: _key?.id ?? '',
        assessmentId: widget.assessment.id,
        templateId: template.id,
        answers: answers,
      );
      if (!mounted) return;
      setState(() {
        _key = saved;
        _working = false;
      });
      _say('Answer key saved (${saved.keyed} questions).');
    } catch (e) {
      if (!mounted) return;
      setState(() => _working = false);
      _say(e is ApiException ? e.message : 'Could not save the key.');
    }
  }

  Future<void> _scan() async {
    final key = _key;
    if (key == null) {
      _say('Record the answer key before scanning sheets.');
      return;
    }
    final file = await _picker.pickImage(
      source: ImageSource.gallery,
      maxWidth: 2400,
      imageQuality: 92,
    );
    if (file == null) return;
    setState(() => _working = true);
    try {
      final bytes = await file.readAsBytes();
      final job = await _repo.scan(
        assessmentId: widget.assessment.id,
        answerKeyId: key.id,
        imageBase64: base64Encode(bytes),
        studentId: _pupilId ?? '',
      );
      if (!mounted) return;
      setState(() => _working = false);
      await _load();
      if (!mounted) return;
      if (job.needsReview) {
        await _openReview(job);
      } else {
        _say(
          job.failed
              ? 'The page could not be read: ${job.error}'
              : 'Read: ${job.grade.label}'
                    '${job.reading.ambiguous.isEmpty ? '' : ' · needs review'}',
        );
      }
    } catch (e) {
      if (!mounted) return;
      setState(() => _working = false);
      _say(e is ApiException ? e.message : 'Could not upload the page.');
    }
  }

  Future<void> _openReview(OmrJob job) async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => OmrReviewScreen(
          job: job,
          roster: _roster,
          client: widget.client,
          role: widget.role,
        ),
      ),
    );
    if (mounted) await _load();
  }

  Future<void> _downloadSheet() async {
    final template = _template;
    if (template == null) return;
    try {
      final bytes = await _repo.sheetBytes(
        template.id,
        assessmentName: widget.assessment.name,
      );
      await saveAndShareFile(
        bytes,
        'omr-sheet-${template.id}.pdf',
        'application/pdf',
      );
    } catch (e) {
      if (!mounted) return;
      _say(e is ApiException ? e.message : 'Could not build the sheet.');
    }
  }

  Future<void> _enterMark(OmrRosterRow row) async {
    final ctrl = TextEditingController(
      text: row.scored ? row.score.toString() : '',
    );
    final saved = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(row.studentName),
        content: TextField(
          controller: ctrl,
          keyboardType: TextInputType.number,
          autofocus: true,
          decoration: InputDecoration(
            labelText: 'Score out of ${widget.assessment.maxScore}',
            helperText: row.scored
                ? 'Currently ${omrSourceLabel(row.source).toLowerCase()}.'
                : 'No mark recorded yet.',
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () async {
              final score = int.tryParse(ctrl.text.trim());
              if (score == null ||
                  score < 0 ||
                  score > widget.assessment.maxScore) {
                return;
              }
              try {
                await _repo.saveScore(
                  widget.assessment.id,
                  row.studentId,
                  score,
                );
                if (context.mounted) Navigator.of(context).pop(true);
              } catch (e) {
                if (context.mounted) {
                  ScaffoldMessenger.of(context).showSnackBar(
                    SnackBar(
                      content: Text(
                        e is ApiException
                            ? e.message
                            : 'Could not save the mark.',
                      ),
                    ),
                  );
                }
              }
            },
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (saved == true && mounted) await _load();
  }

  void _say(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(message)));
  }

  @override
  Widget build(BuildContext context) {
    final paper = widget.assessment;
    return DefaultTabController(
      length: 4,
      child: Scaffold(
        appBar: AppBar(
          title: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(paper.name),
              Text(
                '${subjectName(paper.subjectId)} · ${paper.classId} · '
                'max ${paper.maxScore}',
                style: const TextStyle(fontSize: 12),
              ),
            ],
          ),
          actions: [
            if (_online && _template != null)
              IconButton(
                tooltip: 'Download the printable sheet',
                icon: const Icon(Icons.print_outlined),
                onPressed: _downloadSheet,
              ),
            if (_online)
              IconButton(
                tooltip: 'Refresh',
                icon: const Icon(Icons.refresh),
                onPressed: _load,
              ),
          ],
          bottom: const TabBar(
            isScrollable: true,
            tabs: [
              Tab(text: 'Marks'),
              Tab(text: 'Answer key'),
              Tab(text: 'Scan'),
              Tab(text: 'Results'),
            ],
          ),
        ),
        body: !_online
            ? const SvEmptyState(
                icon: Icons.cloud_off,
                title: 'This paper lives on the school server',
                message: 'Connect to read its roster, key and scanned pages.',
              )
            : _loading
            ? const Center(child: CircularProgressIndicator())
            : _error != null
            ? SvErrorState(
                message: _error is ApiException
                    ? (_error as ApiException).message
                    : 'Could not load the paper.',
                onRetry: _load,
              )
            : Column(
                children: [
                  if (_working) const LinearProgressIndicator(),
                  Expanded(
                    child: TabBarView(
                      children: [
                        _marksTab(),
                        _keyTab(),
                        _scanTab(),
                        _resultsTab(),
                      ],
                    ),
                  ),
                ],
              ),
      ),
    );
  }

  // --- Marks -------------------------------------------------------------

  Widget _marksTab() {
    if (_roster.isEmpty) {
      return const SvEmptyState(
        icon: Icons.people_outline,
        title: 'No pupils in this class',
        message: 'A paper is marked against its class roll.',
      );
    }
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView.separated(
        padding: const EdgeInsets.only(bottom: 32),
        itemCount: _roster.length,
        separatorBuilder: (_, _) => const Divider(height: 1),
        itemBuilder: (context, i) {
          final row = _roster[i];
          return ListTile(
            leading: SizedBox(
              width: 40,
              child: Text(
                row.scored ? '${row.score}' : '—',
                textAlign: TextAlign.center,
                style: TextStyle(
                  fontSize: 18,
                  fontWeight: FontWeight.w800,
                  color: row.scored ? AppColors.correct : AppColors.body,
                ),
              ),
            ),
            title: Text(row.studentName),
            subtitle: Text(
              [
                if (row.indexNumber.isNotEmpty) row.indexNumber,
                if (row.scored) omrSourceLabel(row.source) else 'Not marked',
              ].join(' · '),
            ),
            trailing: _canWrite
                ? IconButton(
                    tooltip: row.scored ? 'Change mark' : 'Enter mark',
                    icon: const Icon(Icons.edit_outlined),
                    onPressed: () => _enterMark(row),
                  )
                : null,
          );
        },
      ),
    );
  }

  // --- Answer key --------------------------------------------------------

  Widget _keyTab() {
    final template = _template;
    if (template == null) {
      return const SvEmptyState(
        icon: Icons.dashboard_customize_outlined,
        title: 'No sheet templates yet',
        message:
            'A key is written against a printed layout. Ask a leader to '
            'create a template first.',
      );
    }
    final options = template.grid.columns;
    // A key recorded against another layout may name an option this sheet does
    // not print; keep it selectable so the form shows what is stored.
    List<String> optionsFor(String q) {
      final stored = _answers[q];
      return <String>{
        ...options,
        if (stored != null && stored.isNotEmpty) stored,
      }.toList()..sort();
    }

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
      children: [
        Text(
          '${template.name} · ${template.grid.summary}',
          style: const TextStyle(fontWeight: FontWeight.w700),
        ),
        const SizedBox(height: 4),
        const Text(
          'Shade-one-answer key. The key never leaves the server: a scan is '
          'graded there.',
          style: TextStyle(fontSize: 12),
        ),
        const SizedBox(height: 12),
        for (var q = 1; q <= template.grid.rows; q++)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: Row(
              children: [
                SizedBox(
                  width: 92,
                  child: Text(
                    'Question $q',
                    style: const TextStyle(fontSize: 13),
                  ),
                ),
                Expanded(
                  child: DropdownButtonFormField<String>(
                    initialValue: _answers['$q'],
                    isDense: true,
                    decoration: const InputDecoration(
                      isDense: true,
                      border: OutlineInputBorder(),
                    ),
                    items: [
                      const DropdownMenuItem(value: '', child: Text('—')),
                      for (final o in optionsFor('$q'))
                        DropdownMenuItem(value: o, child: Text(o)),
                    ],
                    onChanged: _canWrite
                        ? (v) => setState(() {
                            if (v == null || v.isEmpty) {
                              _answers.remove('$q');
                            } else {
                              _answers['$q'] = v;
                            }
                          })
                        : null,
                  ),
                ),
              ],
            ),
          ),
        const SizedBox(height: 16),
        if (_canWrite)
          FilledButton.icon(
            onPressed: _working ? null : _saveKey,
            icon: const Icon(Icons.save_outlined),
            label: Text(_key == null ? 'Save the key' : 'Update the key'),
          ),
      ],
    );
  }

  // --- Scan --------------------------------------------------------------

  Widget _scanTab() {
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 20, 16, 32),
      children: [
        Container(
          padding: const EdgeInsets.all(18),
          decoration: BoxDecoration(
            color: AppTheme.brand.withValues(alpha: .07),
            borderRadius: BorderRadius.circular(16),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                'A4 portrait, bubbles shaded with a dark pencil',
                style: TextStyle(fontWeight: FontWeight.w700),
              ),
              const SizedBox(height: 6),
              const Text(
                'The reader samples the printed circles; it does not read '
                'handwriting. A page that is not the printed sheet, or a row '
                'with two marks, is refused or sent to review — it is never '
                'guessed.',
                style: TextStyle(fontSize: 12),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                initialValue: _pupilId,
                decoration: const InputDecoration(
                  labelText: 'Who wrote this sheet?',
                  helperText:
                      'The index box is handwriting; you identify '
                      'the pupil.',
                ),
                items: [
                  for (final row in _roster)
                    DropdownMenuItem(
                      value: row.studentId,
                      child: Text(row.studentName),
                    ),
                ],
                onChanged: (v) => setState(() => _pupilId = v),
              ),
              const SizedBox(height: 16),
              Row(
                children: [
                  Expanded(
                    child: FilledButton.icon(
                      onPressed: _canWrite && !_working && _key != null
                          ? _scan
                          : null,
                      icon: const Icon(Icons.upload_file),
                      label: const Text('Upload a page'),
                    ),
                  ),
                ],
              ),
              if (_key == null)
                const Padding(
                  padding: EdgeInsets.only(top: 10),
                  child: Text(
                    'Record the answer key first.',
                    style: TextStyle(fontSize: 12),
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: 20),
        if (_jobs.isNotEmpty) ...[
          const SvSectionTitle('Recent pages'),
          for (final job in _jobs.take(5))
            ListTile(
              dense: true,
              contentPadding: EdgeInsets.zero,
              leading: SvStatusBadge(
                label: omrStatusLabel(job.status),
                icon: job.status == OmrStatus.completed
                    ? Icons.check_circle
                    : job.status == OmrStatus.failed
                    ? Icons.error_outline
                    : Icons.flag_outlined,
                color: job.status == OmrStatus.completed
                    ? AppColors.correct
                    : job.status == OmrStatus.failed
                    ? AppColors.incorrect
                    : AppColors.needsReview,
              ),
              title: Text(
                job.grade.total == 0
                    ? 'Reading'
                    : '${job.grade.correct}/${job.grade.total} correct',
              ),
              subtitle: Text(job.error.isEmpty ? job.at : job.error),
              trailing: job.needsReview
                  ? TextButton(
                      onPressed: () => _openReview(job),
                      child: const Text('Review'),
                    )
                  : null,
            ),
        ],
      ],
    );
  }

  // --- Results -----------------------------------------------------------

  Widget _resultsTab() {
    final analytics = _analytics;
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
        children: [
          if (analytics != null)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Wrap(
                  spacing: 28,
                  runSpacing: 12,
                  children: [
                    _metric('Marked', '${analytics.studentsScored}'),
                    _metric('Average', '${analytics.avgPct}%'),
                    _metric('Highest', '${analytics.highest}'),
                    _metric('Lowest', '${analytics.lowest}'),
                    _metric(
                      'Pages read',
                      '${analytics.completed}/${analytics.totalJobs}',
                    ),
                  ],
                ),
              ),
            ),
          const SizedBox(height: 16),
          const SvSectionTitle('Scanned pages'),
          if (_jobs.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 24),
              child: Text('No pages have been scanned for this paper yet.'),
            )
          else
            for (final job in _jobs)
              Card(
                child: ListTile(
                  leading: SvStatusBadge(
                    label: omrStatusLabel(job.status),
                    icon: job.status == OmrStatus.completed
                        ? Icons.check_circle
                        : job.status == OmrStatus.failed
                        ? Icons.error_outline
                        : Icons.flag_outlined,
                    color: job.status == OmrStatus.completed
                        ? AppColors.correct
                        : job.status == OmrStatus.failed
                        ? AppColors.incorrect
                        : AppColors.needsReview,
                  ),
                  title: Text(
                    job.studentId.isEmpty
                        ? 'Unassigned page'
                        : _nameOf(job.studentId),
                  ),
                  subtitle: Text(
                    [
                      job.grade.label,
                      if (job.reviewedBy.isNotEmpty)
                        'reviewed by ${job.reviewedBy}',
                      if (job.error.isNotEmpty) job.error,
                    ].join(' · '),
                  ),
                  trailing: _canWrite && job.needsReview
                      ? TextButton(
                          onPressed: () => _openReview(job),
                          child: const Text('Review'),
                        )
                      : null,
                ),
              ),
        ],
      ),
    );
  }

  String _nameOf(String studentId) {
    for (final row in _roster) {
      if (row.studentId == studentId) return row.studentName;
    }
    return studentId;
  }

  Widget _metric(String label, String value) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    mainAxisSize: MainAxisSize.min,
    children: [
      Text(
        value,
        style: const TextStyle(fontSize: 20, fontWeight: FontWeight.w800),
      ),
      Text(label, style: const TextStyle(fontSize: 11)),
    ],
  );
}
