import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';

/// The six projections are one class's worth of server work; every tab's
/// future is created once per class, not on every rebuild (a `FutureBuilder`
/// handed a fresh future each build would refetch forever).
typedef _ClassTabFutures = ({
  Future<ClassAnalysisOverview> overview,
  Future<List<AssessmentStat>> papers,
  Future<List<List<Map<String, dynamic>>>> attendance,
  Future<(List<Map<String, dynamic>>, List<Map<String, dynamic>>)> trends,
  Future<List<RankingRow>> rankings,
  Future<List<AssessmentStat>> mocks,
});

/// The class analysis suite: one screen, six projections over the same
/// gradebook and attendance ledger (overview, papers, attendance, trends,
/// rankings, mocks). A teacher is scoped by the server to their own class.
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
  AppRole _sessionRole = AppRole.schoolAdmin;
  _ClassTabFutures? _tabs;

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
    setState(() {
      _sessionRole = user.role;
      final own = user.classId ?? '';
      _ownClassId = own;
      if (own.isNotEmpty) {
        _classId = own;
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
    papers: _repo.assessmentStatistics(classId: classId),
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
      length: 6,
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
                  final classes =
                      _role == AppRole.teacher && _ownClassId.isNotEmpty
                      ? [
                          for (final c in all)
                            if (c.id == _ownClassId) c,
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
                            _futureTab(tabs.papers),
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
    if (data is List<AssessmentStat>) return _papers(data);
    return const SizedBox.shrink();
  }

  Widget _overview(ClassAnalysisOverview o) {
    return ListView(
      padding: const EdgeInsets.only(top: 8, bottom: 48),
      children: [
        AnalyticsStatGrid(
          tiles: [
            AnalyticsStat(
              label: 'Class average',
              value: '${o.average.toStringAsFixed(1)}%',
              caption: o.grade.isEmpty ? 'No grade yet' : 'Grade ${o.grade}',
              emphasis: true,
            ),
            AnalyticsStat(
              label: 'Pupils',
              value: '${o.students}',
              caption: '${o.scoredStudents} with marked work',
            ),
            AnalyticsStat(label: 'Papers this term', value: '${o.assessments}'),
            AnalyticsStat(
              label: 'At risk',
              value: '${o.atRisk}',
              caption: 'Below the pass threshold',
            ),
          ],
        ),
        const SizedBox(height: 12),
        AnalyticsSectionHeading('Attendance'),
        AnalyticsPercentBar(
          label: 'Class attendance',
          value: o.attendancePercentage,
        ),
        const SizedBox(height: 8),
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

  Widget _papers(List<AssessmentStat> papers) {
    if (papers.isEmpty) {
      return const SvEmptyState(
        icon: Icons.quiz_outlined,
        title: 'No papers this term',
        message: 'Create an assessment and record marks to see its spread.',
      );
    }
    return ListView.builder(
      padding: const EdgeInsets.only(bottom: 48),
      itemCount: papers.length,
      itemBuilder: (context, i) {
        final p = papers[i];
        return Card(
          margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  p.title,
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 2),
                Text(
                  '${p.subjectName} · ${p.date} · ${p.entries} marked'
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
      },
    );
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
        return ListView(
          padding: const EdgeInsets.only(bottom: 48),
          children: [
            AnalyticsSectionHeading('Day by day'),
            if (points.isEmpty)
              const Padding(
                padding: EdgeInsets.all(16),
                child: Text('No attendance has been marked this term.'),
              ),
            for (final p in points)
              AnalyticsPercentBar(
                label: '${p['date']}',
                value: ((p['percentage'] ?? 0) as num).toDouble(),
                caption:
                    '${p['present']} present · ${p['late']} late · '
                    '${p['absent']} absent',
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
        return ListView(
          padding: const EdgeInsets.only(bottom: 48),
          children: [
            AnalyticsSectionHeading('Paper by paper'),
            for (final p in papers)
              AnalyticsPercentBar(
                label: '${(p['date'] ?? '')} · ${(p['title'] ?? '')}',
                value: ((p['average'] ?? 0) as num).toDouble(),
                caption: '${p['entries']} marked',
              ),
            AnalyticsSectionHeading('Term by term'),
            for (final t in terms)
              AnalyticsPercentBar(
                label: '${t['term']} · ${t['year']}',
                value: ((t['average'] ?? 0) as num).toDouble(),
                caption:
                    '${t['scoredStudents']} pupils · '
                    '${t['assessments']} papers',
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
        return ListView.builder(
          padding: const EdgeInsets.only(bottom: 48),
          itemCount: rows.length,
          itemBuilder: (context, i) {
            final r = rows[i];
            return AnalyticsListTile(
              leading: CircleAvatar(
                radius: 16,
                child: Text(r.rank == 0 ? '–' : '${r.rank}'),
              ),
              title: r.studentName,
              subtitle:
                  '${r.assessments} papers · '
                  'attendance ${r.attendance.toStringAsFixed(0)}%',
              trailing: Text(
                r.assessments == 0
                    ? 'No marks'
                    : '${r.average.toStringAsFixed(1)}% ${r.grade}',
                style: const TextStyle(fontWeight: FontWeight.w700),
              ),
            );
          },
        );
      },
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
