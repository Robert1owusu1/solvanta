import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/student.dart';
import '../../core/models/subjects.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/charts.dart';
import '../../core/ui/ui_kit.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';

/// One pupil across every term the school has taught: subject averages,
/// attendance, position and paper count. The position is measured against the
/// pupil's current class roll, which the server states explicitly.
class StudentAnalysisScreen extends StatefulWidget {
  const StudentAnalysisScreen({
    super.key,
    this.repository,
    this.initialStudentId = '',
  });

  final AnalyticsRepository? repository;
  final String initialStudentId;

  @override
  State<StudentAnalysisScreen> createState() => _StudentAnalysisScreenState();
}

class _StudentAnalysisScreenState extends State<StudentAnalysisScreen> {
  late final AnalyticsRepository _repo =
      widget.repository ?? AnalyticsRepository();
  late Future<List<Student>> _students = _loadStudents();
  String _studentId = '';
  Future<StudentAnalysisPage>? _page;

  bool get _online => widget.repository != null || ApiClient.isConfigured;

  Future<List<Student>> _loadStudents() async {
    if (!_online) return const <Student>[];
    final list = await _repo.students();
    if (_studentId.isEmpty && list.isNotEmpty) {
      final preferred = list.where((s) => s.id == widget.initialStudentId);
      _studentId = preferred.isNotEmpty ? preferred.first.id : list.first.id;
      _page = _repo.studentAnalysis(_studentId);
    }
    return list;
  }

  void _select(String? id) {
    if (id == null) return;
    setState(() {
      _studentId = id;
      _page = null;
    });
    if (id.isNotEmpty) {
      setState(() => _page = _repo.studentAnalysis(id));
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Student Analysis',
        subtitle: 'One pupil across the terms',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: () => setState(() {
              _students = _loadStudents();
              if (_studentId.isNotEmpty) {
                _page = _repo.studentAnalysis(_studentId);
              }
            }),
          ),
        ],
      ),
      body: !_online
          ? const AnalyticsServerNote(
              what: 'Student analysis',
              why:
                  'Term averages and positions are read from the school '
                  'server so the page matches the report cards.',
            )
          : FutureBuilder<List<Student>>(
              future: _students,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return AnalyticsErrorNote(
                    error: snap.error,
                    onRetry: () => setState(() {
                      _students = _loadStudents();
                    }),
                  );
                }
                final students = snap.data ?? const <Student>[];
                if (students.isEmpty) {
                  return const SvEmptyState(
                    icon: Icons.people_outline,
                    title: 'No pupils to analyse',
                    message: 'Enrol pupils and record marks first.',
                  );
                }
                return Column(
                  children: [
                    Padding(
                      padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
                      child: DropdownButtonFormField<String>(
                        initialValue: _studentId.isEmpty ? null : _studentId,
                        isExpanded: true,
                        decoration: const InputDecoration(labelText: 'Pupil'),
                        items: [
                          for (final s in students)
                            DropdownMenuItem(
                              value: s.id,
                              child: Text(
                                '${s.fullName} · ${s.classId}',
                                overflow: TextOverflow.ellipsis,
                              ),
                            ),
                        ],
                        onChanged: _select,
                      ),
                    ),
                    Expanded(
                      child: _page == null
                          ? const SizedBox.shrink()
                          : FutureBuilder<StudentAnalysisPage>(
                              future: _page,
                              builder: (context, page) {
                                if (page.connectionState !=
                                    ConnectionState.done) {
                                  return const Center(
                                    child: CircularProgressIndicator(),
                                  );
                                }
                                if (page.hasError) {
                                  return AnalyticsErrorNote(
                                    error: page.error,
                                    onRetry: () => _select(_studentId),
                                  );
                                }
                                return _pageBody(page.data!);
                              },
                            ),
                    ),
                  ],
                );
              },
            ),
    );
  }

  Widget _pageBody(StudentAnalysisPage page) {
    if (page.terms.isEmpty) {
      return const SvEmptyState(
        icon: Icons.timeline,
        title: 'No marked terms yet',
        message:
            'This pupil has no graded papers in a term the school has taught.',
      );
    }
    final positionTerm = page.currentTerm.isEmpty
        ? page.terms.last
        : page.terms.firstWhere(
            (t) => t.label == page.currentTerm,
            orElse: () => page.terms.last,
          );
    return ListView(
      padding: const EdgeInsets.only(top: 8, bottom: 48),
      children: [
        AnalyticsStatGrid(
          tiles: [
            AnalyticsStat(
              label: 'Overall average',
              value: '${page.overallAverage.toStringAsFixed(1)}%',
              caption: page.overallGrade.isEmpty
                  ? 'No grade yet'
                  : 'Grade ${page.overallGrade}',
              emphasis: true,
            ),
            AnalyticsStat(
              label: 'Status',
              value: page.currentStatus?.displayLabel ?? 'No marks yet',
              caption:
                  page.currentStatus == null ||
                      page.currentStatus!.thresholds.onTrackAt == 0
                  ? ''
                  : 'On track ≥ ${page.currentStatus!.thresholds.onTrackAt.toStringAsFixed(0)}%',
            ),
            AnalyticsStat(
              label: 'Position',
              value: positionTerm.position == 0
                  ? '–'
                  : '${positionTerm.position} of ${positionTerm.classSize}',
              caption: 'Current class roll',
            ),
            AnalyticsStat(
              label: 'Terms with marks',
              value: '${page.terms.length}',
            ),
          ],
        ),
        if (page.currentStatus != null) _statusCard(page.currentStatus!),
        for (final term in page.terms) _termCard(term),
        if (page.weakTopics.isNotEmpty) ...[
          AnalyticsSectionHeading('Weak topics'),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
            child: Text(
              'Topics where this pupil lost marks. Re-teach these before the '
              'next assessment.',
              style: TextStyle(color: AppColors.muted, fontSize: 12.5),
            ),
          ),
          for (final w in page.weakTopics)
            AnalyticsListTile(
              title: '${subjectName(w.subjectId)} · ${w.topic}',
              subtitle:
                  '${w.correct} of ${w.total} correct · '
                  '${w.pct.toStringAsFixed(0)}%',
              trailing: Icon(
                w.pct < 50 ? Icons.priority_high : Icons.info_outline,
                color: w.pct < 50 ? AppColors.danger : AppColors.warning,
              ),
            ),
        ],
      ],
    );
  }

  Widget _statusCard(PerformanceStatus status) {
    if (status.status.isEmpty) return const SizedBox.shrink();
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                PerformanceChip(status: status.status, label: status.label),
                const Spacer(),
                if (status.hasData)
                  Text(
                    '${status.average.toStringAsFixed(1)}% '
                    '${status.grade}',
                    style: const TextStyle(fontWeight: FontWeight.w800),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              'On track ≥ ${status.thresholds.onTrackAt.toStringAsFixed(0)}% · '
              'critical < ${status.thresholds.criticalBelow.toStringAsFixed(0)}%',
              style: TextStyle(color: AppColors.muted, fontSize: 12),
            ),
            if (status.reasons.isNotEmpty) ...[
              const SizedBox(height: 6),
              for (final reason in status.reasons)
                Padding(
                  padding: const EdgeInsets.only(bottom: 2),
                  child: Text('• $reason'),
                ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _termCard(StudentAnalysisTerm term) {
    final status = term.status;
    final subjectPoints = [
      for (final s in term.subjectDetails)
        ChartPoint(
          s.subjectName,
          s.average,
          '${s.subjectName}: ${s.average.toStringAsFixed(1)}% · '
          '${s.statusLabel.isEmpty ? performanceStatusLabel(s.status) : s.statusLabel}',
        ),
    ];
    final categoryPoints = [
      for (final c in term.categories)
        if (c.entries > 0)
          ChartPoint(
            c.label,
            c.average,
            '${c.label}: ${c.average.toStringAsFixed(1)}% · '
            '${c.entries} marks · ${c.papers} papers',
          ),
    ];
    final trendPoints = [
      for (final p in term.trend)
        ChartPoint(
          p.date,
          p.percentage,
          '${p.date} · ${p.title}: ${p.percentage.toStringAsFixed(1)}% '
          '${p.grade}',
        ),
    ];
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: ExpansionTile(
        shape: const Border(),
        title: Text(
          term.label,
          style: const TextStyle(fontWeight: FontWeight.w700),
        ),
        subtitle: Wrap(
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: 8,
          children: [
            Text(
              '${term.average.toStringAsFixed(1)}% ${term.grade} · '
              '${term.assessments} papers',
            ),
            if (status != null && status.status.isNotEmpty)
              PerformanceChip(
                status: status.status,
                label: status.label,
                compact: true,
              ),
          ],
        ),
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 6),
            child: Wrap(
              spacing: 14,
              runSpacing: 4,
              children: [
                if (term.position > 0)
                  Text('Position ${term.position} of ${term.classSize}'),
                Text('Attendance ${term.attendance.toStringAsFixed(0)}%'),
                if (term.homework != null && term.homework!.assignments > 0)
                  Text(
                    term.homework!.completionRecorded
                        ? 'Homework ${term.homework!.completed}/'
                              '${term.homework!.possible} completed'
                        : 'Homework not tracked yet',
                  ),
                if (term.trendDirection.isNotEmpty)
                  Text(
                    'Trend ${term.trendDirection}'
                    '${term.trendDelta == 0 ? '' : ' (${term.trendDelta.toStringAsFixed(1)} pts)'}',
                  ),
              ],
            ),
          ),
          if (subjectPoints.isNotEmpty)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 0),
              child: SizedBox(
                height: 190,
                child: BarChart(points: subjectPoints, max: 100, unit: '%'),
              ),
            ),
          for (final s in term.subjectDetails)
            AnalyticsPercentBar(
              label: s.subjectName,
              value: s.average,
              color: performanceColor(s.status),
              caption:
                  'Grade ${s.grade} · '
                  '${s.statusLabel.isEmpty ? performanceStatusLabel(s.status) : s.statusLabel}'
                  '${s.assessments == 0 ? '' : ' · ${s.assessments} papers'}',
            ),
          if (categoryPoints.isNotEmpty) ...[
            AnalyticsSectionHeading('By assessment type'),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 0),
              child: SizedBox(
                height: 180,
                child: BarChart(points: categoryPoints, max: 100, unit: '%'),
              ),
            ),
            for (final c in term.categories)
              if (c.entries > 0)
                AnalyticsPercentBar(
                  label: c.label,
                  value: c.average,
                  caption:
                      '${c.entries} marks · ${c.papers} papers · '
                      'pass ${c.passRate.toStringAsFixed(0)}%',
                ),
          ],
          if (term.homework != null && term.homework!.assignments > 0)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 8, 16, 4),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text(
                    'Homework / assignments',
                    style: TextStyle(fontWeight: FontWeight.w700),
                  ),
                  const SizedBox(height: 4),
                  AnalyticsPercentBar(
                    label: 'Completion',
                    value: term.homework!.completionRate,
                    caption: term.homework!.completionRecorded
                        ? '${term.homework!.completed} of '
                              '${term.homework!.possible} assignments completed'
                        : 'No completion has been recorded yet.',
                  ),
                  if (term.homework!.hasAverage)
                    AnalyticsPercentBar(
                      label: 'Marked homework average',
                      value: term.homework!.average,
                      caption: '${term.homework!.marked} marked',
                    ),
                ],
              ),
            ),
          if (trendPoints.length >= 2) ...[
            AnalyticsSectionHeading('Progress'),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
              child: SizedBox(
                height: 170,
                child: LineChart(points: trendPoints, max: 100, unit: '%'),
              ),
            ),
          ],
          const SizedBox(height: 8),
        ],
      ),
    );
  }
}
