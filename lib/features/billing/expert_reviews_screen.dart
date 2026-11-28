import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/api/remote_data_source.dart';
import '../../core/models/billing.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';

/// The teacher's side of expert review: what was requested, and the expert's
/// proposed marks to accept (one credit consumed) or reject (credit returned).
/// With [expertMode] it is the expert's assigned queue instead.
class ExpertReviewsScreen extends StatefulWidget {
  const ExpertReviewsScreen(
      {super.key, this.remote, this.expertMode = false, this.canAssign = false});

  final RemoteDataSource? remote;
  final bool expertMode;

  /// Super-admin mode: assign a requested review to an expert account.
  final bool canAssign;

  @override
  State<ExpertReviewsScreen> createState() => _ExpertReviewsScreenState();
}

class _ExpertReviewsScreenState extends State<ExpertReviewsScreen> {
  late final RemoteDataSource _remote = widget.remote ?? RemoteDataSource();
  bool get _online => widget.remote != null || ApiClient.isConfigured;
  late Future<List<ExpertReview>> _data =
      _online ? _remote.expertReviews() : Future.error('offline');
  bool _busy = false;

  void _reload() => setState(() => _data = _remote.expertReviews());

  Future<void> _act(Future<ExpertReview> Function() action, String done) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await action();
      if (mounted) svSnack(context, done);
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    }
    if (!mounted) return;
    setState(() => _busy = false);
    _reload();
  }

  Future<void> _reject(ExpertReview r) async {
    final reason = TextEditingController();
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Reject this review?'),
        content: TextField(
          controller: reason,
          maxLength: 300,
          decoration: const InputDecoration(labelText: 'Reason (optional)'),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Back')),
          FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Reject and return credit')),
        ],
      ),
    );
    if (ok != true) return;
    await _act(() => _remote.rejectExpertReview(r.id, reason: reason.text.trim()),
        'Review rejected. Your credit was returned.');
  }

  Future<void> _assign(ExpertReview r) async {
    final id = TextEditingController(text: r.expertUserId);
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Assign to an expert'),
        content: TextField(
          controller: id,
          decoration: const InputDecoration(
              labelText: 'Expert user ID', helperText: 'An account with the expert role'),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Back')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Assign')),
        ],
      ),
    );
    if (ok != true || id.text.trim().isEmpty) return;
    await _act(() => _remote.assignExpertReview(r.id, id.text.trim()), 'Review assigned.');
  }

  Future<void> _submit(ExpertReview r) async {
    final marks = await Navigator.of(context).push<List<ReviewMark>>(
        MaterialPageRoute(builder: (_) => _MarksEditor(review: r)));
    if (marks == null || marks.isEmpty) return;
    await _act(() => _remote.submitExpertReview(r.id, marks: marks),
        'Review submitted to the teacher.');
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: widget.expertMode ? 'Review queue' : 'Expert reviews',
        subtitle: widget.expertMode
            ? 'Papers assigned to you'
            : 'Human review of AI-marked papers',
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Server required',
              message: 'Expert reviews live on the server.')
          : FutureBuilder<List<ExpertReview>>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const SvListSkeleton();
                }
                if (snap.hasError) {
                  return SvErrorState(message: 'Could not load reviews', onRetry: _reload);
                }
                final reviews = snap.data!;
                if (reviews.isEmpty) {
                  return SvEmptyState(
                    icon: Icons.verified_user_outlined,
                    title: widget.expertMode ? 'Nothing assigned' : 'No expert reviews yet',
                    message: widget.expertMode
                        ? 'New papers appear here when they are assigned to you.'
                        : 'Request one from a marked paper. It uses one expert review credit, '
                            'charged only if you accept the result.',
                  );
                }
                return RefreshIndicator(
                  onRefresh: () async => _reload(),
                  child: ListView(
                    padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
                    children: [for (final r in reviews) _card(r)],
                  ),
                );
              },
            ),
    );
  }

  Widget _card(ExpertReview r) {
    final teacherActions = !widget.expertMode && r.awaitingTeacher;
    final canCancel = !widget.expertMode && r.open && !r.awaitingTeacher;
    final expertActions = widget.expertMode &&
        (r.status == 'assigned' || r.status == 'in_review');
    final assignAction = widget.canAssign &&
        (r.status == 'requested' || r.status == 'assigned');
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            Expanded(
              child: Text(
                  r.studentId.isEmpty ? 'Paper ${r.id}' : 'Student ${r.studentId}',
                  style: const TextStyle(fontWeight: FontWeight.w700)),
            ),
            Text(r.statusLabel,
                style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: r.awaitingTeacher ? AppColors.brand : AppColors.muted)),
          ]),
          if (r.dueAt.isNotEmpty && r.open)
            Text('Due ${r.dueAt}', style: TextStyle(fontSize: 12, color: AppColors.muted)),
          if (r.notes.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(r.notes, style: TextStyle(fontSize: 12.5, color: AppColors.body)),
            ),
          if (r.marks.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text('Proposed total ${_fmt(r.proposedTotal)} / ${_fmt(r.maxTotal)}',
                style: const TextStyle(fontWeight: FontWeight.w700)),
            for (final m in r.marks)
              Text('Q${m.questionNumber}: ${_fmt(m.marks)}/${_fmt(m.maxMarks)}'
                  '${m.comment.isEmpty ? '' : ' — ${m.comment}'}',
                  style: TextStyle(fontSize: 12, color: AppColors.body)),
          ],
          if (teacherActions || canCancel || expertActions || assignAction) ...[
            const SizedBox(height: 10),
            Wrap(spacing: 8, children: [
              if (teacherActions) ...[
                FilledButton(
                  onPressed: _busy
                      ? null
                      : () => _act(() => _remote.acceptExpertReview(r.id),
                          'Accepted. One expert review credit was used.'),
                  child: const Text('Accept'),
                ),
                OutlinedButton(
                    onPressed: _busy ? null : () => _reject(r), child: const Text('Reject')),
              ],
              if (canCancel)
                OutlinedButton(
                  onPressed: _busy
                      ? null
                      : () => _act(() => _remote.cancelExpertReview(r.id),
                          'Cancelled. Your credit was returned.'),
                  child: const Text('Cancel request'),
                ),
              if (assignAction)
                OutlinedButton(
                    onPressed: _busy ? null : () => _assign(r),
                    child: Text(r.status == 'assigned' ? 'Reassign' : 'Assign expert')),
              if (expertActions)
                FilledButton(
                    onPressed: _busy ? null : () => _submit(r),
                    child: const Text('Enter marks')),
            ]),
          ],
        ]),
      ),
    );
  }

  static String _fmt(double v) =>
      v == v.roundToDouble() ? v.toStringAsFixed(0) : v.toStringAsFixed(2);
}

/// The expert's marking form: one row per question with marks, maximum and
/// an optional comment.
class _MarksEditor extends StatefulWidget {
  const _MarksEditor({required this.review});

  final ExpertReview review;

  @override
  State<_MarksEditor> createState() => _MarksEditorState();
}

class _Row {
  _Row(int n) : number = TextEditingController(text: '$n');
  final TextEditingController number;
  final TextEditingController marks = TextEditingController();
  final TextEditingController max = TextEditingController();
  final TextEditingController comment = TextEditingController();
}

class _MarksEditorState extends State<_MarksEditor> {
  late final List<_Row> _rows = widget.review.marks.isEmpty
      ? [_Row(1)]
      : [
          for (final m in widget.review.marks)
            _Row(m.questionNumber)
              ..marks.text = '${m.marks}'
              ..max.text = '${m.maxMarks}'
              ..comment.text = m.comment,
        ];
  String? _error;

  void _save() {
    final out = <ReviewMark>[];
    for (final r in _rows) {
      final n = int.tryParse(r.number.text.trim());
      final marks = double.tryParse(r.marks.text.trim());
      final max = double.tryParse(r.max.text.trim());
      if (n == null || n <= 0 || marks == null || max == null || marks < 0 || max <= 0) {
        setState(() => _error = 'Every row needs a question number, marks and a maximum.');
        return;
      }
      if (marks > max) {
        setState(() => _error = 'Question $n: marks cannot exceed the maximum.');
        return;
      }
      out.add(ReviewMark(
          questionNumber: n, marks: marks, maxMarks: max, comment: r.comment.text.trim()));
    }
    Navigator.of(context).pop(out);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Expert marks'), actions: [
        TextButton(onPressed: _save, child: const Text('Submit')),
      ]),
      floatingActionButton: FloatingActionButton(
        onPressed: () => setState(() => _rows.add(_Row(_rows.length + 1))),
        child: const Icon(Icons.add),
      ),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          if (_error != null)
            Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Text(_error!, style: TextStyle(color: AppColors.danger)),
            ),
          for (final r in _rows)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(10),
                child: Column(children: [
                  Row(children: [
                    SizedBox(
                      width: 60,
                      child: TextField(
                          controller: r.number,
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(labelText: 'Q')),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                          controller: r.marks,
                          keyboardType: const TextInputType.numberWithOptions(decimal: true),
                          decoration: const InputDecoration(labelText: 'Marks')),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                          controller: r.max,
                          keyboardType: const TextInputType.numberWithOptions(decimal: true),
                          decoration: const InputDecoration(labelText: 'Out of')),
                    ),
                  ]),
                  TextField(
                      controller: r.comment,
                      maxLength: 500,
                      decoration: const InputDecoration(labelText: 'Comment (optional)')),
                ]),
              ),
            ),
        ],
      ),
    );
  }
}
