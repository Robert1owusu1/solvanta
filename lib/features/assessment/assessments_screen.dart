import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../core/api/api_client.dart';
import '../../core/models/assessment.dart';
import '../../core/models/subjects.dart';
import '../../core/models/user.dart';
import '../../core/responsive.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/data_table.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'assessment_builder_screen.dart';
import 'assessment_permissions.dart';
import 'assessment_repository.dart';
import 'bulk_assessments_repository.dart';
import 'draft_preview_screen.dart';
import 'manual_scores/score_entry_screen.dart';
import 'marking_scheme_editor_screen.dart';
import 'marking_workspace_screen.dart';
import 'score_sheet/score_sheet_screen.dart';

/// Opens the right screen for an assessment: score-only papers go straight to
/// manual score entry (they have no questions to capture), everything else to
/// the capture flow.
void _openAssessment(BuildContext context, Assessment a) {
  Navigator.of(context).push(
    MaterialPageRoute(
      builder: (_) => a.isScoreOnly
          ? ScoreEntryScreen(assessment: a)
          : AssessmentMarkingWorkspaceScreen(assessment: a),
    ),
  );
}

/// Mints a signed, expiring, read-only preview link for a paper and offers to
/// copy it or open it. The link carries no pupil data and no answer key, so it
/// is safe to hand to a proofreader who has no account.
Future<void> _shareDraftLink(BuildContext context, Assessment a) async {
  final repo = BulkAssessmentRepository();
  try {
    final link = await repo.draftLink(a.id);
    if (!context.mounted) return;
    final url = repo.publicUrl(link);
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Preview link'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'Anyone with this link can read the paper until it expires. '
              'Answers and pupil marks are never included.',
            ),
            const SizedBox(height: 12),
            SelectableText(url, style: const TextStyle(fontSize: 12)),
            if (link.expiresAt.isNotEmpty) ...[
              const SizedBox(height: 8),
              Text(
                'Expires ${link.expiresAt}',
                style: TextStyle(color: AppColors.muted, fontSize: 12),
              ),
            ],
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Close'),
          ),
          TextButton.icon(
            onPressed: () {
              Clipboard.setData(ClipboardData(text: url));
              Navigator.pop(ctx);
              svSnack(context, 'Preview link copied');
            },
            icon: const Icon(Icons.copy),
            label: const Text('Copy'),
          ),
          FilledButton.icon(
            onPressed: () {
              Navigator.pop(ctx);
              Navigator.of(context).push(
                MaterialPageRoute(
                  builder: (_) => DraftPreviewScreen(token: link.token),
                ),
              );
            },
            icon: const Icon(Icons.open_in_new),
            label: const Text('Open'),
          ),
        ],
      ),
    );
  } on ApiException catch (e) {
    if (context.mounted) svSnack(context, e.message, error: true);
  }
}

class AssessmentsScreen extends StatefulWidget {
  const AssessmentsScreen({super.key});

  @override
  State<AssessmentsScreen> createState() => _AssessmentsScreenState();
}

class _AssessmentsScreenState extends State<AssessmentsScreen> {
  late Future<List<Assessment>> _data;
  User? _user;

  @override
  void initState() {
    super.initState();
    _data = AssessmentRepository().assessments();
    _loadUser();
  }

  Future<void> _loadUser() async {
    final user = await AuthRepository().currentUser();
    if (!mounted) return;
    setState(() => _user = user);
  }

  /// Edit is offered only to the uploader (or a leader in a normal school).
  bool _canEdit(Assessment a) {
    final user = _user;
    return user != null && AssessmentPermissions.canEdit(user, a);
  }

  void _reload() => setState(() { _data = AssessmentRepository().assessments(); });

  Future<void> _create() async {
    await Navigator.of(context).push(
      MaterialPageRoute(builder: (_) => const AssessmentBuilderScreen()),
    );
    _reload();
  }

  Future<void> _edit(Assessment a) async {
    await Navigator.of(context).push(
      MaterialPageRoute(builder: (_) => AssessmentBuilderScreen(existing: a)),
    );
    _reload();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Assessments',
        actions: [
          IconButton(
            tooltip: 'Score sheet',
            icon: const Icon(Icons.grid_on, color: Colors.white),
            onPressed: () => Navigator.of(context).push(
              MaterialPageRoute(builder: (_) => const ScoreSheetScreen()),
            ),
          ),
        ],
      ),
      floatingActionButton: FloatingActionButton.extended(
        onPressed: _create,
        icon: const Icon(Icons.add),
        label: const Text('New assessment'),
      ),
      body: FutureBuilder(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const SvListSkeleton();
          }
          if (snap.hasError) {
            return SvErrorState(
              message: 'Could not load assessments',
              onRetry: _reload,
            );
          }
          final assessments = snap.data ?? [];
          if (assessments.isEmpty) {
            return SvEmptyState(
              icon: Icons.assignment_outlined,
              title: 'No assessments yet',
              message: 'Create the first assessment for your class.',
              actionLabel: 'New assessment',
              onAction: _create,
            );
          }
          return ResponsiveBuilder(
            phone: (context) => ListView.builder(
              padding: const EdgeInsets.only(bottom: 96),
              itemCount: assessments.length,
              itemBuilder: (context, i) => _AssessmentListItem(
                assessment: assessments[i],
                index: i,
                canEdit: _canEdit(assessments[i]),
                onEdit: () => _edit(assessments[i]),
              ),
            ),
            tablet: (context) => _AssessmentGrid(
              assessments: assessments,
              canEditOf: _canEdit,
              onEdit: _edit,
            ),
            // Desktop: a sortable table; a row opens results capture.
            desktop: (context) => SvDataTable<Assessment>(
              rows: assessments,
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 96),
              onOpen: (a) => _openAssessment(context, a),
              actions: (a) => PopupMenuButton<String>(
                tooltip: 'Paper actions',
                icon: Icon(Icons.more_vert, size: 20, color: AppColors.brand),
                onSelected: (value) {
                  if (value == 'edit') {
                    _edit(a);
                  } else if (value == 'preview') {
                    _shareDraftLink(context, a);
                  } else if (value == 'scheme') {
                    Navigator.of(context).push(
                      MaterialPageRoute(
                        builder: (_) => MarkingSchemeEditorScreen(assessment: a),
                      ),
                    );
                  }
                },
                itemBuilder: (_) => [
                  if (_canEdit(a))
                    const PopupMenuItem(
                      value: 'edit',
                      child: Text('Edit paper'),
                    ),
                  const PopupMenuItem(
                    value: 'preview',
                    child: Text('Share preview link'),
                  ),
                  const PopupMenuItem(
                    value: 'scheme',
                    child: Text('Marking scheme'),
                  ),
                ],
              ),
              columns: [
                SvColumn(
                  label: 'Title',
                  flex: 4,
                  sortKey: (a) => a.title.toLowerCase(),
                  cell: (a) => Text(a.title, style: const TextStyle(fontWeight: FontWeight.w700)),
                ),
                SvColumn(label: 'Type', sortKey: (a) => a.type.label, cell: (a) => Text(a.type.label)),
                SvColumn(label: 'Subject', sortKey: (a) => subjectName(a.subjectId), cell: (a) => Text(subjectName(a.subjectId))),
                SvColumn(label: 'Class', flex: 1, sortKey: (a) => a.classId, cell: (a) => Text(a.classId)),
                SvColumn(label: 'Date', sortKey: (a) => a.date, cell: (a) => Text(a.date)),
                SvColumn(label: 'Marks', flex: 1, numeric: true, sortKey: (a) => a.effectiveTotal,
                    cell: (a) => Text(a.effectiveTotal.toStringAsFixed(0))),
              ],
            ),
          );
        },
      ),
    );
  }
}

class _AssessmentListItem extends StatelessWidget {
  const _AssessmentListItem({
    required this.assessment,
    required this.index,
    required this.canEdit,
    required this.onEdit,
  });

  final Assessment assessment;
  final int index;
  final bool canEdit;
  final VoidCallback onEdit;

  @override
  Widget build(BuildContext context) {
    return SvEntrance(
      delay: Duration(milliseconds: 40 * index.clamp(0, 10)),
      child: SvPressScale(
        child: SvAvatarTile(
          title: assessment.title,
          meta:
              '${assessment.type.label} · ${subjectName(assessment.subjectId)} · ${assessment.classId}',
          icon: Icons.assignment,
          trailing: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (canEdit)
                IconButton(
                  icon: const Icon(Icons.edit_outlined, size: 20),
                  color: AppColors.brand,
                  tooltip: 'Edit paper',
                  onPressed: onEdit,
                ),
              IconButton(
                icon: const Icon(Icons.edit_note, size: 22),
                color: AppColors.brand,
                tooltip: 'Enter scores',
                onPressed: () => Navigator.of(context).push(
                  MaterialPageRoute(
                    builder: (_) => ScoreEntryScreen(assessment: assessment),
                  ),
                ),
              ),
              if (!assessment.isScoreOnly)
                IconButton(
                  icon: const Icon(Icons.assignment_turned_in_outlined, size: 20),
                  color: AppColors.brand,
                  tooltip: 'Marking scheme',
                  onPressed: () => Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => MarkingSchemeEditorScreen(assessment: assessment),
                    ),
                  ),
                ),
              IconButton(
                icon: const Icon(Icons.link, size: 20),
                color: AppColors.brand,
                tooltip: 'Share preview link',
                onPressed: () => _shareDraftLink(context, assessment),
              ),
              Text('${assessment.effectiveTotal.toStringAsFixed(0)} marks',
                  style: TextStyle(
                      fontWeight: FontWeight.w700,
                      fontSize: 12,
                      color: AppColors.brand)),
              const SizedBox(width: 2),
              Icon(Icons.chevron_right,
                  size: 20, color: AppColors.muted),
            ],
          ),
          onTap: () => _openAssessment(context, assessment),
        ),
      ),
    );
  }
}

class _AssessmentGrid extends StatelessWidget {
  const _AssessmentGrid({
    required this.assessments,
    required this.canEditOf,
    required this.onEdit,
  });

  final List<Assessment> assessments;
  final bool Function(Assessment) canEditOf;
  final void Function(Assessment) onEdit;

  @override
  Widget build(BuildContext context) {
    return ResponsiveGridView(
      minItemWidth: 300,
      maxColumns: 4,
      minColumns: 2,
      mainAxisSpacing: 16,
      crossAxisSpacing: 16,
      padding: const EdgeInsets.all(16),
      baseAspectRatio: 1.5,
      children: [
        for (var i = 0; i < assessments.length; i++)
          SvEntrance(
            delay: Duration(milliseconds: 40 * i.clamp(0, 10)),
            child: SvPressScale(
              child: _AssessmentGridCard(
                assessment: assessments[i],
                canEdit: canEditOf(assessments[i]),
                onEdit: () => onEdit(assessments[i]),
              ),
            ),
          ),
      ],
    );
  }
}

class _AssessmentGridCard extends StatelessWidget {
  const _AssessmentGridCard({
    required this.assessment,
    required this.canEdit,
    required this.onEdit,
  });

  final Assessment assessment;
  final bool canEdit;
  final VoidCallback onEdit;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: AppColors.elevated,
      borderRadius: BorderRadius.circular(18),
      child: InkWell(
        borderRadius: BorderRadius.circular(18),
        onTap: () => _openAssessment(context, assessment),
        child: Container(
          padding: const EdgeInsets.all(16),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(18),
            border: Border.all(color: AppColors.border),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Container(
                    width: 44,
                    height: 44,
                    decoration: BoxDecoration(
                      gradient: const LinearGradient(
                        begin: Alignment.topLeft,
                        end: Alignment.bottomRight,
                        colors: [AppTheme.navy900, AppTheme.navy700],
                      ),
                      borderRadius: BorderRadius.circular(14),
                    ),
                    child: const Icon(Icons.assignment, color: Colors.white, size: 22),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          assessment.type.label,
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w700,
                            color: AppColors.brand,
                            letterSpacing: 0.5,
                          ),
                        ),
                        Text(
                          subjectName(assessment.subjectId),
                          style: TextStyle(
                            fontSize: 11,
                            color: AppColors.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                  if (canEdit)
                    IconButton(
                      tooltip: 'Edit paper',
                      icon: const Icon(Icons.edit_outlined, size: 18),
                      color: AppColors.brand,
                      onPressed: onEdit,
                    ),
                ],
              ),
              const Spacer(),
              Text(
                assessment.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                    fontWeight: FontWeight.w800,
                    fontSize: 16,
                    color: AppColors.ink),
              ),
              const SizedBox(height: 8),
              Row(
                children: [
                  Icon(Icons.grade_outlined, size: 14, color: AppColors.muted),
                  const SizedBox(width: 4),
                  Text(
                    '${assessment.effectiveTotal.toStringAsFixed(0)} marks',
                    style: TextStyle(
                        fontWeight: FontWeight.w600,
                        fontSize: 12,
                        color: AppColors.muted),
                  ),
                  const Spacer(),
                  Text(
                    assessment.classId,
                    style: TextStyle(
                        fontSize: 11,
                        color: AppColors.muted),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Align(
                alignment: Alignment.centerRight,
                child: TextButton.icon(
                  onPressed: () => Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => MarkingSchemeEditorScreen(assessment: assessment),
                    ),
                  ),
                  icon: const Icon(Icons.assignment_turned_in, size: 16),
                  label: const Text('Marking scheme'),
                  style: TextButton.styleFrom(
                    foregroundColor: AppColors.brand,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}