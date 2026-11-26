import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/assessment.dart';
import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/charts.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';
import 'student_analysis_screen.dart';

/// The projections are one class's worth of server work; every tab's
/// future is created once per class, not on every rebuild (a `FutureBuilder`
/// handed a fresh future each build would refetch forever).
typedef _ClassTabFutures = ({
  Future<ClassAnalysisOverview> overview,
  Future<SubjectPerformanceReport> subjects,
  Future<List<AssessmentStat>> papers,
  Future<AssessmentTypeReport> types,
  Future<List<List<Map<String, dynamic>>>> attendance,
  Future<(List<Map<String, dynamic>>, List<Map<String, dynamic>>)> trends,
  Future<List<RankingRow>> rankings,
  Future<List<AssessmentStat>> mocks,
});

/// The class analysis suite: one screen over the same gradebook, attendance
/// and homework records (overview, subjects, papers, attendance, trends,
/// rankings, mocks). A teacher is scoped by the server to the classes in
/// their staff assignments.
class ClassAnalysisScreen extends StatefulWidget {
  const ClassAnalysisScreen({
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
  State<ClassAnalysisScreen> createState() => _ClassAnalysisScreenState();
}

class _ClassAnalysisScreenState extends State<ClassAnalysisScreen> {
  late final AnalyticsRepository _repo =
      widget.repository ?? AnalyticsRepository();
  late Future<List<ClassRoom>> _classes = _loadClasses();
  String _classId = '';
  String _ownClassId = '';
  Set<String> _teacherClassIds = {};
  AppRole _sessionRole = AppRole.schoolAdmin;
  _ClassTabFutures? _tabs;
  String _pupilFilter = 'all';

  bool get _online => widget.repository != null || ApiClient.isConfigured;
  AppRole get _role => widget.role ?? _sessionRole;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    final ids = <String>{if ((user.classId ?? '').isNotEmpty) user.classId!};
    if (user.role == AppRole.teacher) {
      try {
        final rows = await _repo.staffAssignments(userId: user.id);
        for (final r in rows) {
          final id = (r['classId'] ?? '') as String;
          if (id.isNotEmpty) ids.add(id);
        }
      } catch (_) {
        // The class list still works without the allocation list; the server
        // remains the authority and will refuse a class outside the scope.
      }
    }
    if (!mounted) return;
    setState(() {
      _sessionRole = user.role;
      final own = user.classId ?? '';
      _ownClassId = own;
      _teacherClassIds = ids;
      if (own.isNotEmpty) {
        _classId = own;
        _classes = _loadClasses();
      } else if (ids.isNotEmpty) {
        _classId = ids.first;
        _classes = _loadClasses();
      }
    });
  }

  Future<List<ClassRoom>> _loadClasses() async {
    if (!_online) return const <ClassRoom>[];
    final list = await _repo.classes();
    if (_classId.isEmpty && list.isNotEmpty) {
      final preferred = list.where((c) => c.id == widget.initialClassId);
      _classId = preferred.isNotEmpty ? preferred.first.id : list.first.id;
    }
    if (_classId.isNotEmpty) _tabs = _tabFuturesFor(_classId);
    return list;
  }

  _ClassTabFutures _tabFuturesFor(String classId) => (
    overview: _repo.classOverview(classId: classId),
    subjects: _repo.subjectPerformance(classId: classId),
    papers: _repo.assessmentStatistics(classId: classId),
    types: _repo.assessmentTypes(classId: classId),
    attendance: Future.wait([
      _repo.attendanceBreakdown(classId: classId),
      _repo.attendanceTrends(classId: classId),
    ]),
    trends: _repo.performanceTrends(classId: classId),
    rankings: _repo.rankings(classId: classId),
    mocks: _repo.mockClass(classId),
  );

  void _reload() => setState(() => _classes = _loadClasses());

  void _selectClass(String? id) {
    if (id == null || id == _classId) return;
    setState(() {
      _classId = id;
      _tabs = _tabFuturesFor(id);
    });
  }

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 7,
      child: Scaffold(
        appBar: SvScreenHeader(
          title: 'Class Analysis',
          subtitle: 'Performance, attendance & rankings',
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
                what: 'Class analysis',
                why:
                    'Every figure is projected from the school server, so the '
                    'class screen agrees with the report cards.',
              )
            : FutureBuilder<List<ClassRoom>>(
                future: _classes,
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
                  final all = snap.data ?? const <ClassRoom>[];
                  // A teacher analyses their own class; the server enforces
                  // the same scope, and offering other classes would only
                  // produce 403s.
                  final classes = _role == AppRole.teacher
                      ? [
                          for (final c in all)
                            if (_teacherClassIds.isEmpty
                                ? c.id == _ownClassId
                                : _teacherClassIds.contains(c.id))
                              c,
                        ]
                      : all;
                  if (classes.isEmpty) {
                    return const SvEmptyState(
                      icon: Icons.school_outlined,
                      title: 'No classes to analyse',
                      message: 'Add classes and record marks first.',
                    );
                  }
                  final tabs = _tabs;
                  if (tabs == null) {
                    return const Center(child: CircularProgressIndicator());
                  }
                  return Column(
                    children: [
                      Padding(
                        padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
                        child: DropdownButtonFormField<String>(
                          initialValue: _classId.isEmpty ? null : _classId,
                          isExpanded: true,
                          decoration: const InputDecoration(labelText: 'Class'),
                          items: [
                            for (final c in classes)
                              DropdownMenuItem(
                                value: c.id,
                                child: Text(c.displayName),
                              ),
                          ],
                          onChanged: _selectClass,
                        ),
                      ),
                      const TabBar(
                        isScrollable: true,
                        tabAlignment: TabAlignment.start,
                        tabs: [
                          Tab(text: 'Overview'),
                          Tab(text: 'Subjects'),
                          Tab(text: 'Papers'),
                          Tab(text: 'Attendance'),
                          Tab(text: 'Trends'),
                          Tab(text: 'Rankings'),
                          Tab(text: 'Mocks'),
                        ],
                      ),
                      Expanded(
                        child: TabBarView(
                          children: [
                            _futureTab(tabs.overview),
                            _subjectsTab(tabs.subjects),
                            _papersTab(tabs.papers, tabs.types),
                            _attendanceTab(tabs.attendance),
                            _trendsTab(tabs.trends),
                            _rankingsTab(tabs.rankings),
                            _mocksTab(tabs.mocks),
                          ],
                        ),
                      ),
                    ],
                  );
                },
              ),
      ),
    );
  }

  Widget _futureTab<T>(Future<T> future) => FutureBuilder<T>(
    future: future,
    builder: (context, snap) {
      if (snap.connectionState != ConnectionState.done) {
        return const Center(child: CircularProgressIndicator());
      }
      if (snap.hasError) {
        return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
      }
      return _tabBody(snap.data as Object?);
    },
  );

  Widget _tabBody(Object? data) {
    if (data is ClassAnalysisOverview) return _overview(data);
    return const SizedBox.shrink();
  }

  String _thresholdText(PerformanceThresholds t) {
    final source = t.source == 'default'
        ? 'platform fallback'
        : 'school policy';
    return 'On track ≥ ${t.onTrackAt.toStringAsFixed(0)}% · '
        'critical < ${t.criticalBelow.toStringAsFixed(0)}% · $source';
  }

  Widget _overview(ClassAnalysisOverview o) {
    final counts = o.statusCounts;
    final graded =
        (counts['onTrack'] ?? 0) +
        (counts['needsSupport'] ?? 0) +
        (counts['critical'] ?? 0);
    final statusSlices = [
      ChartSlice(
        'Performing',
        (counts['onTrack'] ?? 0).toDouble(),
        AppColors.success,
      ),
      ChartSlice(
        'Needs a little help',
        (counts['needsSupport'] ?? 0).toDouble(),
        AppColors.warning,
      ),
      ChartSlice(
        'Not good at all',
        (counts['critical'] ?? 0).toDouble(),
        AppColors.danger,
      ),
      ChartSlice(
        'No marks yet',
        (counts['noData'] ?? 0).toDouble(),
        AppColors.muted,
      ),
    ];
    final gradeSlices = [
      for (var i = 0; i < o.gradeDistribution.length; i++)
        if (o.gradeDistribution[i].count > 0)
          ChartSlice(
            'Grade ${o.gradeDistribution[i].grade}',
            o.gradeDistribution[i].count.toDouble(),
            _gradeColor(i),
            detail: o.gradeDistribution[i].remark,
          ),
    ];
    final delta = o.average - o.previousAverage;
    final comparison = o.previousTerm.isEmpty
        ? 'No earlier term to compare'
        : '${delta >= 0 ? '+' : ''}${delta.toStringAsFixed(1)} pts vs ${o.previousTerm}';
    return ListView(
      padding: const EdgeInsets.only(top: 8, bottom: 48),
      children: [
        AnalyticsStatGrid(
          tiles: [
            AnalyticsStat(
              label: 'Class average',
              value: '${o.average.toStringAsFixed(1)}%',
              caption: o.grade.isEmpty
                  ? 'No grade yet'
                  : 'Grade ${o.grade} · $comparison',
              emphasis: true,
            ),
            AnalyticsStat(
              label: 'Pupils',
              value: '${o.students}',
              caption: '${o.scoredStudents} with marked work',
            ),
            AnalyticsStat(label: 'Papers this term', value: '${o.assessments}'),
            AnalyticsStat(
              label: 'Needs attention',
              value:
                  '${(counts['needsSupport'] ?? 0) + (counts['critical'] ?? 0)}',
              caption: 'Needs help or not doing well',
            ),
          ],
        ),
        AnalyticsSectionHeading('Performance status'),
        AnalyticsChartCard(
          title: 'Where the class stands',
          subtitle: _thresholdText(o.thresholds),
          height: 180,
          empty: graded == 0 && (counts['noData'] ?? 0) == 0,
          emptyMessage: 'No pupil has marked work this term.',
          child: DonutChart(
            slices: statusSlices,
            centerValue: '${o.scoredStudents}/${o.students}',
            centerLabel: 'with marks',
          ),
        ),
        AnalyticsSectionHeading('Grade distribution'),
        AnalyticsChartCard(
          title: 'School grades',
          subtitle: 'Counted with this class’s grading scheme, highest first.',
          height: 180,
          empty: gradeSlices.isEmpty,
          emptyMessage: 'No marked paper to grade yet.',
          child: DonutChart(
            slices: gradeSlices,
            centerValue: '${o.scoredStudents}',
            centerLabel: 'graded',
          ),
        ),
        AnalyticsSectionHeading('Attendance'),
        AnalyticsPercentBar(
          label: 'Class attendance',
          value: o.attendancePercentage,
        ),
        AnalyticsSectionHeading('Subject picture'),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                o.topSubject.isEmpty
                    ? 'No subject has marked work yet.'
                    : 'Strongest: ${o.topSubject}',
              ),
              const SizedBox(height: 4),
              Text(
                o.weakestSubject.isEmpty ? '' : 'Weakest: ${o.weakestSubject}',
                style: TextStyle(color: AppColors.muted),
              ),
            ],
          ),
        ),
      ],
    );
  }

  Widget _subjectsTab(Future<SubjectPerformanceReport> future) {
    return FutureBuilder<SubjectPerformanceReport>(
      future: future,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Center(child: CircularProgressIndicator());
        }
        if (snap.hasError) {
          return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
        }
        final report = snap.data!;
        if (report.subjects.isEmpty) {
          return const SvEmptyState(
            icon: Icons.menu_book_outlined,
            title: 'No subject results yet',
            message: 'Record marks and each subject will appear here.',
          );
        }
        final points = [
          for (final s in report.subjects)
            ChartPoint(
              s.subjectName,
              s.average,
              '${s.subjectName}: ${s.average.toStringAsFixed(1)}% · '
              '${s.pupils} pupils · on track ${s.onTrackRate.toStringAsFixed(0)}%',
            ),
        ];
        return ListView(
          padding: const EdgeInsets.only(top: 8, bottom: 48),
          children: [
            AnalyticsChartCard(
              title: 'Subject averages',
              subtitle: 'A level playing field: every subject is out of 100.',
              height: 230,
              child: BarChart(points: points, max: 100, unit: '%'),
            ),
            for (final s in report.subjects)
              Card(
                margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
                child: Padding(
                  padding: const EdgeInsets.all(12),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        children: [
                          Expanded(
                            child: Text(
                              s.subjectName,
                              style: const TextStyle(
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                          Text(
                            '${s.average.toStringAsFixed(1)}% ${s.grade}',
                            style: const TextStyle(fontWeight: FontWeight.w700),
                          ),
                        ],
                      ),
                      const SizedBox(height: 2),
                      Text(
                        '${s.pupils} pupils · ${s.assessments} papers · '
                        'high ${s.highest.toStringAsFixed(0)} · '
                        'low ${s.lowest.toStringAsFixed(0)}',
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                      const SizedBox(height: 8),
                      AnalyticsPercentBar(
                        label: 'Subject average',
                        value: s.average,
                        caption:
                            'Pass ${s.passRate.toStringAsFixed(0)}% · '
                            'on track ${s.onTrackRate.toStringAsFixed(0)}%',
                      ),
                      const SizedBox(height: 4),
                      StatusLegend(counts: s.statusCounts, total: s.pupils),
                    ],
                  ),
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _papersTab(
    Future<List<AssessmentStat>> papers,
    Future<AssessmentTypeReport> types,
  ) {
    return FutureBuilder<AssessmentTypeReport>(
      future: types,
      builder: (context, typeSnap) {
        return FutureBuilder<List<AssessmentStat>>(
          future: papers,
          builder: (context, paperSnap) {
            if (typeSnap.connectionState != ConnectionState.done ||
                paperSnap.connectionState != ConnectionState.done) {
              return const Center(child: CircularProgressIndicator());
            }
            if (typeSnap.hasError) {
              return AnalyticsErrorNote(
                error: typeSnap.error,
                onRetry: _reload,
              );
            }
            if (paperSnap.hasError) {
              return AnalyticsErrorNote(
                error: paperSnap.error,
                onRetry: _reload,
              );
            }
            final report = typeSnap.data!;
            final list = paperSnap.data ?? const <AssessmentStat>[];
            if (list.isEmpty && report.types.isEmpty) {
              return const SvEmptyState(
                icon: Icons.quiz_outlined,
                title: 'No papers this term',
                message:
                    'Create an assessment and record marks to see its spread.',
              );
            }
            final points = [
              for (final t in report.types)
                ChartPoint(
                  t.label,
                  t.average,
                  '${t.label}: ${t.average.toStringAsFixed(1)}% · '
                  '${t.entries} scripts · ${t.papers} papers',
                ),
            ];
            return ListView(
              padding: const EdgeInsets.only(top: 8, bottom: 48),
              children: [
                AnalyticsChartCard(
                  title: 'By assessment type',
                  subtitle:
                      'Exercise, class test, quiz and examination averages.',
                  height: 210,
                  empty: points.isEmpty,
                  emptyMessage: 'No marked papers yet.',
                  child: BarChart(points: points, max: 100, unit: '%'),
                ),
                if (report.homework != null) _homeworkCard(report.homework!),
                AnalyticsSectionHeading('Every paper'),
                for (final p in list) _paperCard(p),
              ],
            );
          },
        );
      },
    );
  }

  Widget _homeworkCard(HomeworkSummary h) {
    if (h.assignments == 0) return const SizedBox.shrink();
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'Homework / assignments',
              style: TextStyle(fontWeight: FontWeight.w700),
            ),
            const SizedBox(height: 2),
            Text(
              '${h.assignments} assignments · ${h.completed} of ${h.possible} completions',
              style: Theme.of(context).textTheme.bodySmall,
            ),
            const SizedBox(height: 8),
            AnalyticsPercentBar(
              label: 'Completion',
              value: h.completionRate,
              caption: h.completionRecorded
                  ? 'Recorded by pupils or teachers'
                  : 'No completion has been recorded yet.',
            ),
            if (h.hasAverage)
              AnalyticsPercentBar(
                label: 'Marked homework average',
                value: h.average,
                caption:
                    '${h.marked} marked assignment${h.marked == 1 ? '' : 's'}',
              ),
          ],
        ),
      ),
    );
  }

  Widget _paperCard(AssessmentStat p) {
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(p.title, style: const TextStyle(fontWeight: FontWeight.w700)),
            const SizedBox(height: 2),
            Text(
              '${AssessmentType.fromKey(p.type).label} · ${p.subjectName} · '
              '${p.date} · ${p.entries} marked'
              '${p.absent == 0 ? '' : ' · ${p.absent} absent'}',
              style: Theme.of(context).textTheme.bodySmall,
            ),
            const SizedBox(height: 8),
            AnalyticsPercentBar(
              label: 'Average',
              value: p.average,
              caption:
                  'Pass ${p.passRate.toStringAsFixed(0)}% · '
                  'high ${p.highest.toStringAsFixed(0)} · '
                  'low ${p.lowest.toStringAsFixed(0)}',
            ),
          ],
        ),
      ),
    );
  }

  Color _gradeColor(int i) {
    const palette = [
      Color(0xFF1B5E20),
      Color(0xFF2E7D32),
      Color(0xFF558B2F),
      Color(0xFFF9A825),
      Color(0xFFEF6C00),
      Color(0xFFD84315),
      Color(0xFFC62828),
      Color(0xFF8E0000),
      Color(0xFF5D4037),
    ];
    return palette[i % palette.length];
  }

  Widget _attendanceTab(Future<List<List<Map<String, dynamic>>>> future) {
    return FutureBuilder<List<List<Map<String, dynamic>>>>(
      future: future,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Center(child: CircularProgressIndicator());
        }
        if (snap.hasError) {
          return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
        }
        final breakdown = snap.data![0];
        final points = snap.data![1];
        final chart = [
          for (final p in points)
            ChartPoint(
              '${p['date'] ?? ''}',
              ((p['percentage'] ?? 0) as num).toDouble(),
              '${p['date'] ?? ''}: '
                  '${((p['percentage'] ?? 0) as num).toStringAsFixed(0)}% · '
                  '${p['present']} present · ${p['late']} late · '
                  '${p['absent']} absent',
            ),
        ];
        return ListView(
          padding: const EdgeInsets.only(top: 8, bottom: 48),
          children: [
            AnalyticsChartCard(
              title: 'Attendance day by day',
              subtitle: 'Present plus late, as a share of the marked roll.',
              height: 190,
              empty: chart.isEmpty,
              emptyMessage: 'No attendance has been marked this term.',
              child: LineChart(points: chart, max: 100, unit: '%'),
            ),
            AnalyticsSectionHeading('Pupils'),
            for (final s in breakdown)
              AnalyticsListTile(
                title: (s['studentName'] ?? '') as String,
                subtitle:
                    '${s['present']} present · ${s['late']} late · '
                    '${s['absent']} absent · ${s['excused']} excused',
                trailing: Text(
                  '${((s['percentage'] ?? 0) as num).toStringAsFixed(0)}%',
                ),
              ),
          ],
        );
      },
    );
  }

  Widget _trendsTab(
    Future<(List<Map<String, dynamic>>, List<Map<String, dynamic>>)> future,
  ) {
    return FutureBuilder<
      (List<Map<String, dynamic>>, List<Map<String, dynamic>>)
    >(
      future: future,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Center(child: CircularProgressIndicator());
        }
        if (snap.hasError) {
          return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
        }
        final (papers, terms) = snap.data!;
        final paperPoints = [
          for (final p in papers)
            ChartPoint(
              '${p['date'] ?? ''}',
              ((p['average'] ?? 0) as num).toDouble(),
              '${p['date'] ?? ''} · ${p['title'] ?? ''}: '
                  '${((p['average'] ?? 0) as num).toStringAsFixed(1)}% · '
                  '${p['entries']} marked',
            ),
        ];
        final termPoints = [
          for (final t in terms)
            ChartPoint(
              '${t['term'] ?? ''}',
              ((t['average'] ?? 0) as num).toDouble(),
              '${t['term']} · ${t['year']}: '
                  '${((t['average'] ?? 0) as num).toStringAsFixed(1)}% · '
                  '${t['scoredStudents']} pupils · ${t['assessments']} papers',
            ),
        ];
        return ListView(
          padding: const EdgeInsets.only(top: 8, bottom: 48),
          children: [
            AnalyticsChartCard(
              title: 'Paper by paper',
              subtitle: 'The class average in date order.',
              height: 200,
              empty: paperPoints.isEmpty,
              emptyMessage: 'No marked paper this term.',
              child: LineChart(points: paperPoints, max: 100, unit: '%'),
            ),
            AnalyticsChartCard(
              title: 'Term by term',
              subtitle: 'The same pupils, the same rule, across taught terms.',
              height: 200,
              empty: termPoints.isEmpty,
              emptyMessage: 'No term has marked work yet.',
              child: BarChart(points: termPoints, max: 100, unit: '%'),
            ),
          ],
        );
      },
    );
  }

  Widget _rankingsTab(Future<List<RankingRow>> future) {
    return FutureBuilder<List<RankingRow>>(
      future: future,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Center(child: CircularProgressIndicator());
        }
        if (snap.hasError) {
          return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
        }
        final rows = snap.data ?? const <RankingRow>[];
        if (rows.isEmpty) {
          return const SvEmptyState(
            icon: Icons.leaderboard_outlined,
            title: 'No rankings yet',
            message: 'Rankings appear once marks are recorded.',
          );
        }
        final filtered = _pupilFilter == 'all'
            ? rows
            : [
                for (final r in rows)
                  if (r.status == _pupilFilter) r,
              ];
        return Column(
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(
                  children: [
                    for (final (key, label) in [
                      ('all', 'All'),
                      ('onTrack', 'Performing'),
                      ('needsSupport', 'Needs help'),
                      ('critical', 'Not good'),
                      ('noData', 'No marks'),
                    ])
                      Padding(
                        padding: const EdgeInsets.only(right: 6),
                        child: ChoiceChip(
                          label: Text(label),
                          selected: _pupilFilter == key,
                          onSelected: (_) => setState(() => _pupilFilter = key),
                        ),
                      ),
                  ],
                ),
              ),
            ),
            Expanded(
              child: filtered.isEmpty
                  ? const SvEmptyState(
                      icon: Icons.filter_alt_off_outlined,
                      title: 'No pupil in this band',
                      message: 'Choose another status to see the class.',
                    )
                  : ListView.builder(
                      padding: const EdgeInsets.only(bottom: 48),
                      itemCount: filtered.length,
                      itemBuilder: (context, i) => _pupilRow(filtered[i]),
                    ),
            ),
          ],
        );
      },
    );
  }

  Widget _pupilRow(RankingRow r) {
    final trendIcon = switch (r.trend) {
      'improving' => Icons.trending_up,
      'declining' => Icons.trending_down,
      _ => Icons.trending_flat,
    };
    final trendColor = switch (r.trend) {
      'improving' => AppColors.success,
      'declining' => AppColors.danger,
      _ => AppColors.muted,
    };
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 5, 12, 5),
      child: InkWell(
        onTap: () {
          Navigator.of(context).push(
            MaterialPageRoute(
              builder: (_) => StudentAnalysisScreen(
                repository: widget.repository,
                initialStudentId: r.studentId,
              ),
            ),
          );
        },
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  CircleAvatar(
                    radius: 15,
                    child: Text(r.rank == 0 ? '–' : '${r.rank}'),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      r.studentName,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(fontWeight: FontWeight.w700),
                    ),
                  ),
                  PerformanceChip(
                    status: r.status,
                    label: r.statusLabel,
                    compact: true,
                  ),
                ],
              ),
              const SizedBox(height: 6),
              Wrap(
                spacing: 10,
                runSpacing: 2,
                children: [
                  Text(
                    r.assessments == 0
                        ? 'No marks'
                        : '${r.average.toStringAsFixed(1)}% ${r.grade}',
                    style: const TextStyle(fontWeight: FontWeight.w700),
                  ),
                  Text('Attendance ${r.attendance.toStringAsFixed(0)}%'),
                  if (r.homeworkAssigned > 0)
                    Text(
                      r.homeworkRecorded
                          ? 'Homework ${r.homeworkCompleted}/${r.homeworkAssigned}'
                          : 'Homework not tracked',
                    ),
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Icon(trendIcon, size: 14, color: trendColor),
                      const SizedBox(width: 2),
                      Text(
                        r.trend.isEmpty ? 'Steady' : r.trend,
                        style: TextStyle(color: trendColor, fontSize: 12),
                      ),
                    ],
                  ),
                ],
              ),
              if (r.reasons.isNotEmpty) ...[
                const SizedBox(height: 4),
                for (final reason in r.reasons.take(2))
                  Text(
                    '• $reason',
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
              ],
            ],
          ),
        ),
      ),
    );
  }

  Widget _mocksTab(Future<List<AssessmentStat>> future) {
    return FutureBuilder<List<AssessmentStat>>(
      future: future,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return const Center(child: CircularProgressIndicator());
        }
        if (snap.hasError) {
          return AnalyticsErrorNote(error: snap.error, onRetry: _reload);
        }
        final mocks = snap.data ?? const <AssessmentStat>[];
        if (mocks.isEmpty) {
          return const SvEmptyState(
            icon: Icons.science_outlined,
            title: 'No mock examinations',
            message: 'Mocks appear here once a mock paper is created.',
          );
        }
        return ListView(
          padding: const EdgeInsets.only(bottom: 48),
          children: [
            for (final m in mocks)
              Card(
                margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
                child: Padding(
                  padding: const EdgeInsets.all(12),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        m.title,
                        style: const TextStyle(fontWeight: FontWeight.w700),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        '${m.subjectName} · ${m.date} · ${m.entries} marked',
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                      const SizedBox(height: 6),
                      AnalyticsPercentBar(
                        label: 'Mock average',
                        value: m.average,
                        caption: m.entries == 0
                            ? 'No scripts recorded yet — no average invented.'
                            : 'Pass ${m.passRate.toStringAsFixed(0)}%',
                      ),
                    ],
                  ),
                ),
              ),
          ],
        );
      },
    );
  }
}
