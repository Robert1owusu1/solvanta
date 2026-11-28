import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:image_picker/image_picker.dart';

import '../../core/api/api_client.dart';
import '../../core/models/assessment.dart';
import '../../core/models/marking_workspace.dart';
import '../../core/models/scan_page.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../assignments/assignment_crop_screen.dart';
import '../auth/auth_repository.dart';
import '../billing/credits_screen.dart';
import '../marking/draft_review_screen.dart';
import '../reports/records_widgets.dart';
import 'assessment_repository.dart';
import 'scans_repository.dart';

/// The student-by-student marking workspace for one assessment.
///
/// This is the entry point from Assessments: the teacher sees the whole roster
/// with search, progress and the state of each paper, then opens one student at
/// a time. The assessment itself is never restarted to move to the next pupil.
class AssessmentMarkingWorkspaceScreen extends StatefulWidget {
  const AssessmentMarkingWorkspaceScreen({super.key, required this.assessment});

  final Assessment assessment;

  @override
  State<AssessmentMarkingWorkspaceScreen> createState() =>
      _AssessmentMarkingWorkspaceScreenState();
}

class _AssessmentMarkingWorkspaceScreenState
    extends State<AssessmentMarkingWorkspaceScreen> {
  late Future<MarkingWorkspace> _data;
  final _search = TextEditingController();
  String _filter = 'all';

  @override
  void initState() {
    super.initState();
    _data = _load();
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<MarkingWorkspace> _load() =>
      AssessmentRepository().markingWorkspace(widget.assessment.id);

  void _reload() => setState(() {
    _data = _load();
  });

  List<WorkspaceStudent> _visible(List<WorkspaceStudent> all) {
    final q = _search.text.trim().toLowerCase();
    return all.where((s) {
      if (_filter != 'all' && s.status != _filter) return false;
      if (q.isEmpty) return true;
      return s.student.fullName.toLowerCase().contains(q) ||
          s.student.admissionNo.toLowerCase().contains(q);
    }).toList();
  }

  Future<void> _open(List<WorkspaceStudent> visible, int index) async {
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => StudentPaperScreen(
          assessment: widget.assessment,
          students: visible,
          index: index,
        ),
      ),
    );
    if (mounted) _reload();
  }

  Future<void> _printPaper() async {
    try {
      final bytes = await AssessmentRepository().paperPdf(widget.assessment.id);
      if (!mounted) return;
      await recordsShare(context, bytes, 'paper-${widget.assessment.id}.pdf');
    } catch (e) {
      if (mounted) {
        svSnack(context, 'Could not print the paper: $e', error: true);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final a = widget.assessment;
    return Scaffold(
      appBar: SvScreenHeader(
        title: a.title,
        subtitle: '${a.classId} · ${a.questions.length} questions',
        actions: [
          IconButton(
            tooltip: 'Print exam paper',
            icon: const Icon(
              Icons.picture_as_pdf_outlined,
              color: Colors.white,
            ),
            onPressed: _printPaper,
          ),
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh, color: Colors.white),
            onPressed: _reload,
          ),
        ],
      ),
      body: FutureBuilder<MarkingWorkspace>(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const SvListSkeleton();
          }
          if (snap.hasError) {
            return SvErrorState(
              message: 'Could not load the assessment workspace.',
              onRetry: _reload,
            );
          }
          final ws = snap.data!;
          final visible = _visible(ws.students);
          return RefreshIndicator(
            onRefresh: () async => _reload(),
            child: ListView(
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
              children: [
                _progressCard(ws),
                const SizedBox(height: 12),
                TextField(
                  controller: _search,
                  decoration: const InputDecoration(
                    hintText: 'Search name or admission number',
                    prefixIcon: Icon(Icons.search),
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                  onChanged: (_) => setState(() {}),
                ),
                const SizedBox(height: 10),
                SizedBox(
                  height: 40,
                  child: ListView(
                    scrollDirection: Axis.horizontal,
                    children: [
                      for (final f in const [
                        ('all', 'All'),
                        ('notStarted', 'Not started'),
                        ('uploaded', 'Uploaded'),
                        ('processing', 'Processing'),
                        ('awaitingReview', 'Awaiting review'),
                        ('requiresAttention', 'Needs attention'),
                        ('completed', 'Completed'),
                      ])
                        Padding(
                          padding: const EdgeInsets.only(right: 8),
                          child: FilterChip(
                            label: Text(f.$2),
                            selected: _filter == f.$1,
                            onSelected: (_) => setState(() => _filter = f.$1),
                          ),
                        ),
                    ],
                  ),
                ),
                const SizedBox(height: 8),
                if (visible.isEmpty)
                  const Padding(
                    padding: EdgeInsets.symmetric(vertical: 40),
                    child: Center(
                      child: Text('No students match this filter.'),
                    ),
                  )
                else
                  for (var i = 0; i < visible.length; i++)
                    _studentTile(visible, i),
              ],
            ),
          );
        },
      ),
    );
  }

  Widget _progressCard(MarkingWorkspace ws) {
    final p = ws.progress;
    final done = p.completed;
    final pct = p.total == 0 ? 0.0 : done / p.total;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    '$done of ${p.total} students marked',
                    style: const TextStyle(
                      fontSize: 16,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                Text(
                  '${(pct * 100).round()}%',
                  style: const TextStyle(fontWeight: FontWeight.w800),
                ),
              ],
            ),
            const SizedBox(height: 8),
            ClipRRect(
              borderRadius: BorderRadius.circular(8),
              child: LinearProgressIndicator(value: pct, minHeight: 8),
            ),
            const SizedBox(height: 10),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                _count('Uploaded', p.uploaded),
                _count('Processing', p.processing),
                _count('Awaiting review', p.awaitingReview),
                _count('Needs attention', p.requiresAttention),
                _count('Not started', p.notStarted),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Widget _count(String label, int n) => SvStatusBadge(
    label: '$label $n',
    icon: n == 0 ? Icons.remove : Icons.circle,
    color: n == 0 ? AppColors.muted : AppColors.brand,
  );

  Widget _studentTile(List<WorkspaceStudent> visible, int index) {
    final s = visible[index];
    final info = statusInfo(s.status);
    final score = s.finalized || s.submitted
        ? '${s.earned.toStringAsFixed(1)} / ${s.total.toStringAsFixed(0)}'
        : null;
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: ListTile(
        leading: CircleAvatar(
          backgroundColor: info.color.withValues(alpha: .12),
          child: Text(
            s.student.initials,
            style: TextStyle(
              fontWeight: FontWeight.w700,
              color: info.color,
              fontSize: 12,
            ),
          ),
        ),
        title: Text(
          s.student.fullName,
          style: const TextStyle(fontWeight: FontWeight.w600),
        ),
        subtitle: Text(
          [
            if (s.student.admissionNo.isNotEmpty) s.student.admissionNo,
            if (s.scanCount > 0) '${s.scanCount} page(s)',
            if (s.needsReview > 0) '${s.needsReview} to check',
            if (score != null) score,
          ].join(' · '),
        ),
        trailing: SvStatusBadge(
          label: info.label,
          icon: info.icon,
          color: info.color,
        ),
        onTap: () => _open(visible, index),
      ),
    );
  }
}

({String label, Color color, IconData icon}) statusInfo(String status) =>
    switch (status) {
      'uploaded' => (
        label: 'Uploaded',
        color: AppColors.info,
        icon: Icons.cloud_upload_outlined,
      ),
      'processing' => (
        label: 'Processing',
        color: AppColors.info,
        icon: Icons.hourglass_top,
      ),
      'awaitingReview' => (
        label: 'Review',
        color: AppColors.needsReview,
        icon: Icons.fact_check_outlined,
      ),
      'requiresAttention' => (
        label: 'Needs attention',
        color: AppColors.warning,
        icon: Icons.flag_outlined,
      ),
      'completed' => (
        label: 'Completed',
        color: AppColors.correct,
        icon: Icons.check_circle_outline,
      ),
      _ => (
        label: 'Not started',
        color: AppColors.muted,
        icon: Icons.radio_button_unchecked,
      ),
    };

/// One student's paper: multi-page capture, reorder/remove, and the
/// whole-paper process action. Previous/next move through the same filtered
/// roster without going back to the assessment.
class StudentPaperScreen extends StatefulWidget {
  const StudentPaperScreen({
    super.key,
    required this.assessment,
    required this.students,
    required this.index,
  });

  final Assessment assessment;
  final List<WorkspaceStudent> students;
  final int index;

  @override
  State<StudentPaperScreen> createState() => _StudentPaperScreenState();
}

class _StudentPaperScreenState extends State<StudentPaperScreen> {
  final _picker = ImagePicker();
  final _scans = ScansRepository();
  List<ScanPage> _pages = const [];
  bool _loading = true;
  bool _working = false;
  String _error = '';
  String _draftId = '';
  String _draftStatus = '';

  WorkspaceStudent get _student => widget.students[widget.index];
  bool get _hasPrev => widget.index > 0;
  bool get _hasNext => widget.index < widget.students.length - 1;

  @override
  void initState() {
    super.initState();
    _draftId = _student.draftId;
    _draftStatus = _student.draftStatus;
    _loadPages();
  }

  Future<void> _loadPages() async {
    final all = await _scans.forAssessment(widget.assessment.id);
    final mine = all.where((s) => s.studentId == _student.student.id).toList()
      ..sort((a, b) => a.pageNumber.compareTo(b.pageNumber));
    if (!mounted) return;
    setState(() {
      _pages = mine;
      _loading = false;
      _error = '';
    });
  }

  Future<void> _addPage(ImageSource source) async {
    setState(() => _working = true);
    try {
      final file = await _picker.pickImage(
        source: source,
        maxWidth: 2400,
        maxHeight: 3200,
        imageQuality: 90,
      );
      if (file == null) return;
      final raw = await file.readAsBytes();
      if (!mounted) return;
      final cropped = await Navigator.of(context).push<PageCropResult>(
        MaterialPageRoute(builder: (_) => AssignmentCropScreen(bytes: raw)),
      );
      if (cropped == null || !mounted) return;
      final user = await AuthRepository().currentUser();
      final scan = ScanPage(
        id: 'SCAN-${DateTime.now().microsecondsSinceEpoch}',
        assessmentId: widget.assessment.id,
        studentId: _student.student.id,
        imagePath: '',
        pageNumber: _pages.length + 1,
        capturedAt: _now(),
        recorder: user?.name ?? 'Teacher',
        status: cropped.warnings.isEmpty
            ? ScanStatus.queued
            : ScanStatus.needsReview,
        qualityWarnings: cropped.warnings,
      );
      await _scans.save(scan, image: cropped.bytes, original: raw);
      await _loadPages();
    } catch (_) {
      if (mounted)
        svSnack(
          context,
          'Could not save that page. Please try again.',
          error: true,
        );
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  Future<void> _remove(ScanPage page) async {
    setState(() => _working = true);
    try {
      await _scans.delete(page.id);
      await _renumber();
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  Future<void> _move(int index, int delta) async {
    final next = index + delta;
    if (next < 0 || next >= _pages.length) return;
    setState(() => _working = true);
    try {
      final list = [..._pages];
      final item = list.removeAt(index);
      list.insert(next, item);
      _pages = list;
      await _renumber();
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  Future<void> _renumber() async {
    for (var i = 0; i < _pages.length; i++) {
      final p = _pages[i];
      if (p.pageNumber == i + 1) continue;
      await _scans.save(
        ScanPage(
          id: p.id,
          assessmentId: p.assessmentId,
          studentId: p.studentId,
          imagePath: p.imagePath,
          pageNumber: i + 1,
          capturedAt: p.capturedAt,
          recorder: p.recorder,
          status: p.status,
          qualityWarnings: p.qualityWarnings,
        ),
      );
    }
    await _loadPages();
  }

  Future<void> _process() async {
    setState(() {
      _working = true;
      _error = '';
    });
    try {
      final draft = await AssessmentRepository().processStudentPaper(
        assessmentId: widget.assessment.id,
        studentId: _student.student.id,
      );
      // The pages have been read; keep the local status honest.
      for (final p in _pages) {
        await _scans.save(p.copyWith(status: ScanStatus.processed));
      }
      if (!mounted) return;
      setState(() {
        _draftId = draft.id;
        _draftStatus = draft.status;
      });
      await Navigator.of(context).push(
        MaterialPageRoute(
          builder: (_) => DraftReviewScreen(
            draftId: draft.id,
            studentName: _student.student.fullName,
          ),
        ),
      );
      if (mounted) _loadPages();
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() => _error = e.message);
      // Out of AI marking credits: offer the top-up screen directly.
      if (e.statusCode == 402 && e.body?['credits'] == true) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
          content: Text(e.message),
          action: SnackBarAction(
            label: 'Buy credits',
            onPressed: () => Navigator.of(context).push(
                MaterialPageRoute(builder: (_) => const CreditsScreen())),
          ),
        ));
      }
    } catch (e) {
      if (mounted) {
        setState(
          () => _error = e.toString().replaceFirst('ApiException: ', ''),
        );
      }
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  Future<void> _review() async {
    if (_draftId.isEmpty) return;
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => DraftReviewScreen(
          draftId: _draftId,
          studentName: _student.student.fullName,
        ),
      ),
    );
    if (mounted) _loadPages();
  }

  Future<void> _printAnswerSheet() async {
    try {
      final bytes = await AssessmentRepository().answerSheetPdf(
        assessmentId: widget.assessment.id,
        studentId: _student.student.id,
      );
      if (!mounted) return;
      final name = _student.student.admissionNo.isEmpty
          ? _student.student.id
          : _student.student.admissionNo;
      await recordsShare(context, bytes, 'answer-sheet-$name.pdf');
    } catch (e) {
      if (mounted) {
        svSnack(context, 'Could not print the answer sheet: $e', error: true);
      }
    }
  }

  void _go(int next) {
    if (next < 0 || next >= widget.students.length) return;
    Navigator.of(context).pushReplacement(
      MaterialPageRoute(
        builder: (_) => StudentPaperScreen(
          assessment: widget.assessment,
          students: widget.students,
          index: next,
        ),
      ),
    );
  }

  String _now() {
    final d = DateTime.now();
    String p(int v) => v.toString().padLeft(2, '0');
    return '${d.year}-${p(d.month)}-${p(d.day)} ${p(d.hour)}:${p(d.minute)}';
  }

  @override
  Widget build(BuildContext context) {
    final s = _student.student;
    final info = statusInfo(_student.status);
    return Scaffold(
      appBar: AppBar(
        title: Text(s.fullName),
        actions: [
          IconButton(
            tooltip: 'Print answer sheet',
            icon: const Icon(Icons.print_outlined),
            onPressed: _working ? null : _printAnswerSheet,
          ),
          IconButton(
            tooltip: 'Previous student',
            icon: const Icon(Icons.skip_previous),
            onPressed: _hasPrev ? () => _go(widget.index - 1) : null,
          ),
          IconButton(
            tooltip: 'Next student',
            icon: const Icon(Icons.skip_next),
            onPressed: _hasNext ? () => _go(widget.index + 1) : null,
          ),
        ],
      ),
      body: _loading
          ? const SvLoading(message: 'Loading pages…')
          : ListView(
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
              children: [
                Card(
                  color: info.color.withValues(alpha: .06),
                  child: Padding(
                    padding: const EdgeInsets.all(14),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Expanded(
                              child: Text(
                                widget.assessment.title,
                                style: const TextStyle(
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                            ),
                            SvStatusBadge(
                              label: info.label,
                              icon: info.icon,
                              color: info.color,
                            ),
                          ],
                        ),
                        const SizedBox(height: 4),
                        Text(
                          [
                            s.admissionNo,
                            widget.assessment.classId,
                            '${_pages.length} page(s)',
                          ].join(' · '),
                          style: TextStyle(color: AppColors.muted),
                        ),
                      ],
                    ),
                  ),
                ),
                const SizedBox(height: 12),
                Card(
                  child: Padding(
                    padding: const EdgeInsets.all(14),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            const Icon(Icons.collections_outlined, size: 20),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Text(
                                'Answer-sheet pages (${_pages.length})',
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontWeight: FontWeight.w700,
                                ),
                              ),
                            ),
                          ],
                        ),
                        if (_pages.isEmpty)
                          Padding(
                            padding: const EdgeInsets.symmetric(vertical: 12),
                            child: Text(
                              'No pages yet. Photograph the student’s answer sheet, crop and rotate it, then add the next page.',
                              style: TextStyle(color: AppColors.muted),
                            ),
                          ),
                        for (var i = 0; i < _pages.length; i++) _pageTile(i),
                        const SizedBox(height: 10),
                        Row(
                          children: [
                            Expanded(
                              child: FilledButton.icon(
                                onPressed: _working
                                    ? null
                                    : () => _addPage(ImageSource.camera),
                                icon: const Icon(Icons.photo_camera_outlined),
                                label: const Text('Add page'),
                              ),
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: OutlinedButton.icon(
                                onPressed: _working
                                    ? null
                                    : () => _addPage(ImageSource.gallery),
                                icon: const Icon(Icons.photo_library_outlined),
                                label: const Text('Gallery'),
                              ),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                ),
                if (_error.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Text(_error, style: TextStyle(color: AppColors.danger)),
                ],
                const SizedBox(height: 14),
                if (_draftId.isNotEmpty)
                  FilledButton.tonalIcon(
                    onPressed: _working ? null : _review,
                    icon: const Icon(Icons.fact_check_outlined),
                    label: Text(
                      _draftStatus == 'finalized' || _student.finalized
                          ? 'View recorded marks'
                          : 'Review marks',
                    ),
                  ),
                if (_draftId.isNotEmpty) const SizedBox(height: 8),
                FilledButton.icon(
                  onPressed: _working || _pages.isEmpty ? null : _process,
                  icon: _working
                      ? const SizedBox(
                          width: 18,
                          height: 18,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : const Icon(Icons.auto_awesome),
                  label: Text(_working ? 'Working…' : 'Process whole paper'),
                ),
                const SizedBox(height: 6),
                Text(
                  'Reads every page, links the answers to the scheme and builds a draft. You review and finalize every mark; nothing is recorded until then.',
                  style: TextStyle(fontSize: 12, color: AppColors.muted),
                ),
              ],
            ),
    );
  }

  Future<void> _viewPage(ScanPage page, {bool original = false}) async {
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(
          original
              ? 'Original capture — page ${page.pageNumber}'
              : 'Page ${page.pageNumber}',
        ),
        content: SizedBox(
          width: 520,
          height: 420,
          child: FutureBuilder<Uint8List?>(
            future: _scans.image(page, original: original),
            builder: (context, snap) {
              if (snap.connectionState != ConnectionState.done) {
                return const Center(child: CircularProgressIndicator());
              }
              final bytes = snap.data;
              if (bytes == null) {
                return const Center(child: Text('The image is not available.'));
              }
              return InteractiveViewer(child: Image.memory(bytes));
            },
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
  }

  Widget _pageTile(int index) {
    final page = _pages[index];
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 4),
      child: Padding(
        padding: const EdgeInsets.all(8),
        child: Row(
          children: [
            Tooltip(
              message: 'Tap to view the original capture',
              child: InkWell(
                onTap: () => _viewPage(page, original: true),
                borderRadius: BorderRadius.circular(6),
                child: SizedBox(
                  width: 54,
                  height: 72,
                  child: ClipRRect(
                    borderRadius: BorderRadius.circular(6),
                    child: FutureBuilder<Uint8List?>(
                      future: _scans.image(page),
                      builder: (context, snap) {
                        final bytes = snap.data;
                        if (bytes == null) {
                          return Container(
                            color: AppColors.border,
                            child: const Icon(Icons.image_outlined),
                          );
                        }
                        return Image.memory(bytes, fit: BoxFit.cover);
                      },
                    ),
                  ),
                ),
              ),
            ),
            const SizedBox(width: 10),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    'Page ${page.pageNumber}',
                    style: const TextStyle(fontWeight: FontWeight.w700),
                  ),
                  Text(
                    page.status.label,
                    style: TextStyle(
                      fontSize: 12,
                      color: page.status == ScanStatus.needsReview
                          ? AppColors.warning
                          : AppColors.muted,
                    ),
                  ),
                  if (page.qualityWarnings.isNotEmpty)
                    Text(
                      page.qualityWarnings.join(' · '),
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(fontSize: 11, color: AppColors.warning),
                    ),
                ],
              ),
            ),
            IconButton(
              tooltip: 'Move up',
              onPressed: _working || index == 0 ? null : () => _move(index, -1),
              icon: const Icon(Icons.arrow_upward, size: 18),
            ),
            IconButton(
              tooltip: 'Move down',
              onPressed: _working || index == _pages.length - 1
                  ? null
                  : () => _move(index, 1),
              icon: const Icon(Icons.arrow_downward, size: 18),
            ),
            IconButton(
              tooltip: 'Remove page',
              onPressed: _working ? null : () => _remove(page),
              icon: const Icon(Icons.delete_outline, size: 18),
            ),
          ],
        ),
      ),
    );
  }
}
