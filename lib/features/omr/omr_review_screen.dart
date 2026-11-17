import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/omr.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'omr_repository.dart';

/// Reviews one scanned sheet (EduMetrics parity, Phase 6d).
///
/// The detector's reading is shown beside each question. A person fixes a row
/// it could not decide (or overrides one it did), assigns the pupil — the index
/// box is handwriting, so the sheet cannot name itself — and the server regrades
/// against the key. Nothing here types a total: the mark is derived.
class OmrReviewScreen extends StatefulWidget {
  const OmrReviewScreen({
    super.key,
    required this.job,
    this.roster = const [],
    this.client,
    this.role,
  });

  final OmrJob job;
  final List<OmrRosterRow> roster;
  final ApiClient? client;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;

  @override
  State<OmrReviewScreen> createState() => _OmrReviewScreenState();
}

class _OmrReviewScreenState extends State<OmrReviewScreen> {
  AppRole _sessionRole = AppRole.staff;

  late final OmrRepository _repo = OmrRepository(client: widget.client);
  late final Map<String, String> _choices = {
    for (final q in _questions) '$q': _current('$q'),
  };

  List<String> _options = const ['A', 'B', 'C', 'D', 'E'];
  late int _rows = widget.job.grade.total;
  late String _pupilId = widget.job.studentId;
  bool _loadingTemplate = true;
  bool _saving = false;
  String? _error;

  List<int> get _questions {
    final max = widget.job.grade.total > 0
        ? widget.job.grade.total
        : widget.job.reading.answers.length;
    return [for (var q = 1; q <= max; q++) q];
  }

  String _current(String q) =>
      widget.job.corrections[q] ?? widget.job.reading.answers[q] ?? '';

  AppRole get _role => widget.role ?? _sessionRole;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
    _loadTemplate();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() => _sessionRole = user.role);
  }

  Future<void> _loadTemplate() async {
    try {
      final key = await _repo.answerKey(widget.job.assessmentId);
      final templates = await _repo.templates();
      OmrTemplate? template;
      for (final t in templates) {
        if (t.id == key?.templateId) template = t;
      }
      if (!mounted) return;
      setState(() {
        if (template != null) {
          _options = template.grid.columns;
          _rows = template.grid.rows;
        }
        _loadingTemplate = false;
      });
    } catch (_) {
      // The reading still renders with the default A–E ladder; a review is a
      // correction, and a failed template lookup must not hide the page.
      if (mounted) setState(() => _loadingTemplate = false);
    }
  }

  Future<void> _save() async {
    final corrections = <String, String>{};
    for (final entry in _choices.entries) {
      if (entry.value.isNotEmpty &&
          entry.value != widget.job.reading.answers[entry.key]) {
        corrections[entry.key] = entry.value;
      }
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      final result = await _repo.review(
        widget.job.id,
        studentId: _pupilId,
        corrections: corrections,
      );
      if (!mounted) return;
      setState(() => _saving = false);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            result.unresolved > 0
                ? '${result.unresolved} question(s) still need a decision.'
                : result.scored
                ? 'Marked ${result.score} / ${widget.job.grade.maxScore}.'
                : 'Review saved. Assign a pupil to record the mark.',
          ),
        ),
      );
      Navigator.of(context).pop(true);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = e is ApiException ? e.message : 'Could not save the review.';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    final job = widget.job;
    return Scaffold(
      appBar: AppBar(
        title: const Text('Review a scanned sheet'),
        actions: [
          if (_role.canWriteOmr)
            TextButton(
              onPressed: _saving ? null : _save,
              child: const Text('Save review'),
            ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
        children: [
          Card(
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      SvStatusBadge(
                        label: omrStatusLabel(job.status),
                        icon: job.needsReview
                            ? Icons.flag_outlined
                            : job.failed
                            ? Icons.error_outline
                            : Icons.check_circle,
                        color: job.needsReview
                            ? AppColors.needsReview
                            : job.failed
                            ? AppColors.incorrect
                            : AppColors.correct,
                      ),
                      const Spacer(),
                      Text(
                        '${job.reading.read} bubbles read · '
                        '${job.reading.confidence}% solid',
                      ),
                    ],
                  ),
                  if (job.error.isNotEmpty) ...[
                    const SizedBox(height: 8),
                    Text(job.error, style: TextStyle(color: AppColors.danger)),
                  ],
                  const SizedBox(height: 12),
                  DropdownButtonFormField<String>(
                    initialValue: _pupilId.isEmpty ? null : _pupilId,
                    decoration: const InputDecoration(
                      labelText: 'Pupil',
                      helperText: 'The mark is recorded against this pupil.',
                    ),
                    items: [
                      for (final row in widget.roster)
                        DropdownMenuItem(
                          value: row.studentId,
                          child: Text(
                            [
                              row.studentName,
                              if (row.indexNumber.isNotEmpty) row.indexNumber,
                            ].join(' · '),
                          ),
                        ),
                    ],
                    onChanged: _role.canWriteOmr
                        ? (v) => setState(() => _pupilId = v ?? '')
                        : null,
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 20),
          const SvSectionTitle('Answers'),
          const Text(
            'The left column is the detector reading; choose the answer a '
            'person can see on the paper. A blank stays blank — it is not '
            'counted wrong.',
            style: TextStyle(fontSize: 12),
          ),
          const SizedBox(height: 8),
          if (_loadingTemplate)
            const Center(
              child: Padding(
                padding: EdgeInsets.all(16),
                child: CircularProgressIndicator(),
              ),
            )
          else
            for (var q = 1; q <= _rows; q++)
              _row(q, ambiguous: job.reading.ambiguous.contains(q)),
          if (_error != null) ...[
            const SizedBox(height: 12),
            Text(
              _error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ],
          const SizedBox(height: 20),
          if (_role.canWriteOmr)
            FilledButton.icon(
              onPressed: _saving ? null : _save,
              icon: const Icon(Icons.verified_outlined),
              label: const Text('Save review & regrade'),
            ),
        ],
      ),
    );
  }

  Widget _row(int question, {required bool ambiguous}) {
    final q = '$question';
    final seen = widget.job.reading.answers[q];
    final current = _choices[q] ?? _current(q);
    final options = <String>{
      ..._options,
      if (current.isNotEmpty) current,
    }.toList()..sort();
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 4),
      child: Row(
        children: [
          SizedBox(
            width: 92,
            child: Text(
              'Question $question',
              style: const TextStyle(fontSize: 13),
            ),
          ),
          SizedBox(
            width: 96,
            child: Text(
              seen == null || seen.isEmpty ? 'blank' : seen,
              style: TextStyle(
                fontWeight: FontWeight.w700,
                color: ambiguous ? AppColors.needsReview : null,
              ),
            ),
          ),
          Expanded(
            child: DropdownButtonFormField<String>(
              initialValue: current,
              isDense: true,
              decoration: InputDecoration(
                isDense: true,
                border: const OutlineInputBorder(),
                labelText: ambiguous ? 'Two marks — decide' : null,
              ),
              items: [
                const DropdownMenuItem(value: '', child: Text('Blank')),
                for (final o in options)
                  DropdownMenuItem(value: o, child: Text(o)),
              ],
              onChanged: _role.canWriteOmr
                  ? (v) => setState(() => _choices[q] = v ?? '')
                  : null,
            ),
          ),
        ],
      ),
    );
  }
}
