import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/role.dart';
import '../../core/models/student.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';

/// Assessment reports: how often a class is assessed, how each subject is
/// progressing, one paper across terms and a pupil's script breakdown. The
/// same screen releases results to guardians — an explicit, confirmed action.
class AssessmentReportsScreen extends StatefulWidget {
  const AssessmentReportsScreen({
    super.key,
    this.repository,
    this.role,
    this.initialClassId = '',
  });

  final AnalyticsRepository? repository;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;
  final String initialClassId;

  @override
  State<AssessmentReportsScreen> createState() =>
      _AssessmentReportsScreenState();
}

class _AssessmentReportsScreenState extends State<AssessmentReportsScreen> {
  late final AnalyticsRepository _repo =
      widget.repository ?? AnalyticsRepository();
  String _paperId = '';
  String _studentId = '';
  String _classId = '';
  AppRole _sessionRole = AppRole.schoolAdmin;
  late Future<_ReportsData> _data = _load();
  Future<(AssessmentStat, List<TermAnalysisRow>)>? _termFuture;
  String _termPaperId = '';
  Future<Map<String, dynamic>>? _studentFuture;
  String _studentKey = '';

  bool get _online => widget.repository != null || ApiClient.isConfigured;
  AppRole get _role => widget.role ?? _sessionRole;
  bool get _canNotify => _role.canNotifyGuardians;

  @override
  void initState() {
    super.initState();
    _classId = widget.initialClassId;
    if (widget.role == null) _initSession();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() {
      _sessionRole = user.role;
      _classId = widget.initialClassId.isNotEmpty
          ? widget.initialClassId
          : (user.classId ?? '');
    });
  }

  Future<_ReportsData> _load() async {
    if (!_online) {
      return (
        frequency: const AssessmentFrequency(),
        progress: const <ProgressSubject>[],
        papers: const <Map<String, dynamic>>[],
        students: const <Student>[],
      );
    }
    final results = await Future.wait<Object>([
      _repo.frequency(),
      _repo.scoreProgress(),
      _repo.assessments(),
      _repo.students(),
    ]);
    return (
      frequency: results[0] as AssessmentFrequency,
      progress: results[1] as List<ProgressSubject>,
      papers: results[2] as List<Map<String, dynamic>>,
      students: results[3] as List<Student>,
    );
  }

  void _reload() => setState(() {
    _termFuture = null;
    _studentFuture = null;
    _data = _load();
  });

  /// One future per paper/pupil choice. Handing `FutureBuilder` a new future
  /// on every rebuild would refetch without end.
  Future<(AssessmentStat, List<TermAnalysisRow>)> _termOf(String paperId) {
    if (_termFuture == null || _termPaperId != paperId) {
      _termPaperId = paperId;
      _termFuture = _repo.assessmentTermAnalysis(paperId);
    }
    return _termFuture!;
  }

  Future<Map<String, dynamic>> _studentOf(String paperId, String studentId) {
    final key = '$paperId/$studentId';
    if (_studentFuture == null || _studentKey != key) {
      _studentKey = key;
      _studentFuture = _repo.assessmentStudent(paperId, studentId);
    }
    return _studentFuture!;
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Assessment Reports',
        subtitle: 'Frequency, progress & one paper in depth',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _reload,
          ),
        ],
      ),
      body: !_online
          ? const AnalyticsServerNote(
              what: 'Assessment reports',
              why:
                  'Frequency, trends and drill-downs are read from the school '
                  'server so every device sees the same figures.',
            )
          : FutureBuilder<_ReportsData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return AnalyticsErrorNote(
                    error: snap.error,
                    onRetry: _reload,
                  );
                }
                final data = snap.data!;
                return ListView(
                  padding: const EdgeInsets.only(bottom: 64),
                  children: [
                    _frequencySection(data.frequency),
                    _progressSection(data.progress),
                    _paperSection(data),
                  ],
                );
              },
            ),
    );
  }

  Widget _frequencySection(AssessmentFrequency f) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const AnalyticsSectionHeading('How often'),
        AnalyticsStatGrid(
          tiles: [
            AnalyticsStat(
              label: 'Papers in term',
              value: '${f.total}',
              emphasis: true,
            ),
            AnalyticsStat(
              label: 'Busiest month',
              value: f.byMonth.isEmpty
                  ? '—'
                  : f.byMonth
                        .reduce((a, b) => a.count >= b.count ? a : b)
                        .label,
              caption: f.byMonth.isEmpty
                  ? 'No dated papers'
                  : '${f.byMonth.map((m) => m.count).reduce((a, b) => a + b)} dated',
            ),
          ],
        ),
        if (f.byType.isNotEmpty)
          Padding(
            padding: const EdgeInsets.fromLTRB(12, 8, 12, 0),
            child: Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final t in f.byType)
                  Chip(
                    visualDensity: VisualDensity.compact,
                    label: Text('${t.label} ${t.count}'),
                  ),
              ],
            ),
          ),
        for (final s in f.bySubject)
          AnalyticsPercentBar(
            label: s.label,
            value: f.total == 0 ? 0 : 100 * s.count / f.total,
            caption: '${s.count} paper(s)',
          ),
      ],
    );
  }

  Widget _progressSection(List<ProgressSubject> subjects) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const AnalyticsSectionHeading('Score progress'),
        if (subjects.isEmpty)
          const Padding(
            padding: EdgeInsets.all(16),
            child: Text('No subject has marked papers this term yet.'),
          ),
        for (final subject in subjects)
          Card(
            margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
            child: ExpansionTile(
              shape: const Border(),
              title: Text(
                subject.subjectName,
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
              subtitle: Text('${subject.students.length} pupils with marks'),
              children: [
                for (final s in subject.students)
                  AnalyticsListTile(
                    title: s.studentName,
                    subtitle: s.trend == 'insufficient'
                        ? 'One marked paper — no trend invented'
                        : '${s.first.toStringAsFixed(0)}% → '
                              '${s.latest.toStringAsFixed(0)}% '
                              '(${s.delta >= 0 ? '+' : ''}'
                              '${s.delta.toStringAsFixed(1)})',
                    leading: Icon(
                      s.trend == 'improving'
                          ? Icons.trending_up
                          : s.trend == 'declining'
                          ? Icons.trending_down
                          : s.trend == 'steady'
                          ? Icons.trending_flat
                          : Icons.remove,
                      color: s.trend == 'improving'
                          ? AppColors.success
                          : s.trend == 'declining'
                          ? AppColors.danger
                          : AppColors.muted,
                    ),
                  ),
                const SizedBox(height: 6),
              ],
            ),
          ),
      ],
    );
  }

  Widget _paperSection(_ReportsData data) {
    final papers = [
      for (final p in data.papers)
        if (_role != AppRole.teacher ||
            _classId.isEmpty ||
            (p['classId'] ?? '') == _classId)
          p,
    ];
    if (papers.isEmpty) {
      return const Padding(
        padding: EdgeInsets.all(16),
        child: Text('No assessments to inspect yet.'),
      );
    }
    final paper = papers.firstWhere(
      (p) => p['id'] == _paperId,
      orElse: () => papers.first,
    );
    final paperId = (paper['id'] ?? '') as String;
    final classId = (paper['classId'] ?? '') as String;
    final candidates = [
      for (final s in data.students)
        if (s.classId == classId) s,
    ];
    final studentId = candidates.any((s) => s.id == _studentId)
        ? _studentId
        : (candidates.isEmpty ? '' : candidates.first.id);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const AnalyticsSectionHeading('One paper in depth'),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12),
          child: DropdownButtonFormField<String>(
            initialValue: paperId,
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Paper'),
            items: [
              for (final p in papers)
                DropdownMenuItem(
                  value: (p['id'] ?? '') as String,
                  child: Text(
                    '${p['title'] ?? ''} · ${p['classId'] ?? ''}',
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
            ],
            onChanged: (v) => setState(() {
              _paperId = v ?? '';
              _studentId = '';
            }),
          ),
        ),
        FutureBuilder<(AssessmentStat, List<TermAnalysisRow>)>(
          future: _termOf(paperId),
          builder: (context, snap) {
            if (snap.connectionState != ConnectionState.done) {
              return const Padding(
                padding: EdgeInsets.all(16),
                child: Center(child: CircularProgressIndicator()),
              );
            }
            if (snap.hasError) {
              return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
            }
            final (stat, terms) = snap.data!;
            return Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                AnalyticsPercentBar(
                  label: 'Class average',
                  value: stat.average,
                  caption:
                      '${stat.entries} marked · pass '
                      '${stat.passRate.toStringAsFixed(0)}%',
                ),
                for (final t in terms)
                  AnalyticsPercentBar(
                    label: t.term,
                    value: t.average,
                    caption: '${t.assessments} paper(s) · ${t.entries} scripts',
                  ),
                const SizedBox(height: 8),
                if (candidates.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    child: DropdownButtonFormField<String>(
                      initialValue: studentId.isEmpty ? null : studentId,
                      isExpanded: true,
                      decoration: const InputDecoration(labelText: 'Pupil'),
                      items: [
                        for (final s in candidates)
                          DropdownMenuItem(
                            value: s.id,
                            child: Text(s.fullName),
                          ),
                      ],
                      onChanged: (v) => setState(() => _studentId = v ?? ''),
                    ),
                  ),
                if (studentId.isNotEmpty)
                  FutureBuilder<Map<String, dynamic>>(
                    future: _studentOf(paperId, studentId),
                    builder: (context, one) {
                      if (one.connectionState != ConnectionState.done) {
                        return const Padding(
                          padding: EdgeInsets.all(16),
                          child: Center(child: CircularProgressIndicator()),
                        );
                      }
                      if (one.hasError) {
                        return Padding(
                          padding: const EdgeInsets.all(16),
                          child: Text(
                            one.error is ApiException
                                ? (one.error as ApiException).message
                                : 'Could not load the script.',
                          ),
                        );
                      }
                      final body = one.data ?? const <String, dynamic>{};
                      final questions = [
                        for (final q
                            in (body['questions'] as List? ?? const []))
                          (q as Map).cast<String, dynamic>(),
                      ];
                      return Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          AnalyticsPercentBar(
                            label: '${body['studentName'] ?? ''} on this paper',
                            value: ((body['percentage'] ?? 0) as num)
                                .toDouble(),
                            caption:
                                '${body['earned'] ?? 0}/${body['total'] ?? 0} · '
                                'Grade ${body['grade'] ?? '—'} · class average '
                                '${body['classAverage'] ?? 0}%',
                          ),
                          if (questions.isNotEmpty)
                            for (final q in questions)
                              AnalyticsListTile(
                                title: 'Q ${q['questionId'] ?? ''}',
                                subtitle: '${q['topic'] ?? 'Untagged topic'}',
                                trailing: Text(
                                  '${q['score'] ?? 0}/${q['marks'] ?? 0}',
                                ),
                              ),
                        ],
                      );
                    },
                  ),
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
                  child: OutlinedButton.icon(
                    onPressed: _canNotify
                        ? () => _notify(paperId, paper)
                        : null,
                    icon: const Icon(Icons.sms_outlined),
                    label: const Text('Notify guardians'),
                  ),
                ),
              ],
            );
          },
        ),
      ],
    );
  }

  Future<void> _notify(String paperId, Map<String, dynamic> paper) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Release these results?'),
        content: Text(
          'This queues an in-app notification for each linked guardian and, '
          'where the school allows it, a text. Only pupils with a recorded '
          'script are included. '
          'Paper: ${paper['title'] ?? ''}.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Notify families'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    try {
      final result = await _repo.notifyGuardians(assessmentId: paperId);
      if (!mounted) return;
      svSnack(
        context,
        '${result['students'] ?? 0} guardian notification(s) queued'
        '${(result['sms'] ?? 0) == 0 ? '' : ', ${result['sms']} text(s)'}.',
      );
    } catch (e) {
      if (mounted) svSnack(context, 'Could not notify: $e', error: true);
    }
  }
}

typedef _ReportsData = ({
  AssessmentFrequency frequency,
  List<ProgressSubject> progress,
  List<Map<String, dynamic>> papers,
  List<Student> students,
});
