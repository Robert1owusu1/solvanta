import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/bulk_assessment.dart';
import '../../core/models/question.dart';
import '../../core/models/subjects.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'bulk_assessments_repository.dart';

/// A read-only view of a draft paper from a signed preview link. The link is
/// the whole credential — this screen never asks who is signed in — and the
/// server has already stripped the answer key before sending the paper.
class DraftPreviewScreen extends StatefulWidget {
  const DraftPreviewScreen({super.key, required this.token, this.client});

  final String token;

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<DraftPreviewScreen> createState() => _DraftPreviewScreenState();
}

class _DraftPreviewScreenState extends State<DraftPreviewScreen> {
  late final BulkAssessmentRepository _repo = BulkAssessmentRepository(
    client: widget.client,
  );
  late Future<DraftPreview> _data = _repo.preview(widget.token);

  bool get _online => widget.client != null || ApiClient.isConfigured;

  void _reload() => setState(() => _data = _repo.preview(widget.token));

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Draft Preview',
        subtitle: 'Read-only copy without the answer key',
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Preview needs the school server',
              message: 'The link is verified on the server before the paper is '
                  'shown.',
            )
          : FutureBuilder<DraftPreview>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  final error = snap.error;
                  return SvErrorState(
                    message: error is ApiException
                        ? error.message
                        : 'This preview link is invalid or has expired.',
                    onRetry: _reload,
                  );
                }
                return _body(snap.data!);
              },
            ),
    );
  }

  Widget _body(DraftPreview preview) {
    final a = preview.assessment;
    return ListView(
      padding: const EdgeInsets.only(bottom: 48),
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
          child: Container(
            padding: const EdgeInsets.all(16),
            decoration: BoxDecoration(
              color: AppColors.brand.withValues(alpha: .08),
              borderRadius: BorderRadius.circular(16),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  a.title,
                  style: const TextStyle(
                      fontSize: 18, fontWeight: FontWeight.w800),
                ),
                const SizedBox(height: 4),
                Text(
                  [
                    a.type.label,
                    subjectName(a.subjectId),
                    a.classId,
                    if (a.date.isNotEmpty) a.date,
                  ].join(' · '),
                  style: TextStyle(color: AppColors.muted, fontSize: 12.5),
                ),
                const SizedBox(height: 8),
                Text(
                  '${a.effectiveTotal.toStringAsFixed(0)} marks · '
                  '${a.questions.length} question(s)',
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
                if (preview.schoolName.isNotEmpty) ...[
                  const SizedBox(height: 6),
                  Text(
                    preview.schoolName,
                    style: TextStyle(color: AppColors.muted, fontSize: 12.5),
                  ),
                ],
              ],
            ),
          ),
        ),
        if (a.questions.isEmpty)
          const SvEmptyState(
            icon: Icons.description_outlined,
            title: 'This paper has no questions',
            message: 'It is a score-only paper: pupils are marked on paper and '
                'the total is recorded.',
          )
        else
          for (var i = 0; i < a.questions.length; i++)
            _questionTile(i, a.questions[i]),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
          child: Text(
            preview.expiresAt.isEmpty
                ? 'Answers are hidden. This link expires automatically.'
                : 'Answers are hidden. This link expires ${preview.expiresAt}.',
            style: TextStyle(color: AppColors.muted, fontSize: 12),
          ),
        ),
      ],
    );
  }

  Widget _questionTile(int index, Question q) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 0),
      child: Container(
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          border: Border.all(color: AppColors.brand.withValues(alpha: .15)),
          borderRadius: BorderRadius.circular(14),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Text(
                  'Q${index + 1}',
                  style: const TextStyle(fontWeight: FontWeight.w800),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    q.type.label,
                    style: TextStyle(color: AppColors.muted, fontSize: 12),
                  ),
                ),
                Text(
                  '${q.marks.toStringAsFixed(q.marks == q.marks.roundToDouble() ? 0 : 1)} mark(s)',
                  style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 12),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Text(q.stem, style: const TextStyle(height: 1.4)),
            for (final option in q.options)
              Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text('• $option', style: const TextStyle(height: 1.35)),
              ),
          ],
        ),
      ),
    );
  }
}
