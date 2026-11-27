import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../../../core/models/attendance.dart';
import '../../../core/models/grading.dart';
import '../../../core/models/user.dart';
import '../../../core/responsive.dart';
import '../../../core/storage/local_store.dart';
import '../../../core/sync/server_sync.dart';
import '../../../core/theme/app_theme.dart';
import '../../../core/ui/charts.dart';
import '../../../core/ui/ui_kit.dart';
import '../../assessment/assessment_repository.dart';
import 'home_panels.dart';

export '../../../core/ui/charts.dart' show ChartPoint, BarChart, LineChart;

/// The charts on the home dashboard, scoped to what the signed-in person may
/// see: a teacher their class, a parent their children, a student themself,
/// leaders the whole school. Every chart is one series, so its title names
/// it and there is no legend; each can be switched to a table.
class HomeCharts extends StatefulWidget {
  const HomeCharts({super.key, required this.user});

  final User user;

  @override
  State<HomeCharts> createState() => _HomeChartsState();
}

class _HomeChartsState extends State<HomeCharts> {
  late Future<_ChartData> _future = _load();

  @override
  void initState() {
    super.initState();
    ServerSync.instance.addListener(_reload);
  }

  @override
  void dispose() {
    ServerSync.instance.removeListener(_reload);
    super.dispose();
  }

  void _reload() {
    if (mounted) {
      setState(() {
        _future = _load();
      });
    }
  }

  Future<_ChartData> _load() async {
    final user = widget.user;
    final students = await homeScope(user);
    final ids = {for (final s in students) s.id};
    final repo = AssessmentRepository();
    final assessments = await repo.assessments();
    final subs = (await repo.submissions())
        .where((s) => ids.contains(s.studentId))
        .toList();
    final attendance = (await LocalStore().loadAttendance())
        .where((r) => ids.contains(r.studentId))
        .toList();
    final family = user.role.isParent || user.role.isStudent;

    // Attendance: share present (or late) per school day, the last ten.
    final byDay = <String, List<AttendanceRecord>>{};
    for (final r in attendance) {
      byDay.putIfAbsent(r.date, () => []).add(r);
    }
    final days = byDay.keys.toList()..sort();
    final attendancePoints = [
      for (final d in days.skip(math.max(0, days.length - 10)))
        () {
          final rs = byDay[d]!;
          final here = rs
              .where(
                (r) =>
                    r.status == AttendanceStatus.present ||
                    r.status == AttendanceStatus.late,
              )
              .length;
          final pct = 100 * here / rs.length;
          return ChartPoint(
            _shortDate(d),
            pct,
            '${_shortDate(d)}: ${pct.round()}% present ($here of ${rs.length})',
          );
        }(),
    ];

    // Results: average score per assessment, oldest first, the last eight.
    final byId = {for (final a in assessments) a.id: a};
    final scored = <String, List<double>>{};
    for (final s in subs) {
      final a = byId[s.assessmentId];
      if (a == null || a.effectiveTotal <= 0) continue;
      scored.putIfAbsent(a.id, () => []).add(100 * s.earned / a.effectiveTotal);
    }
    final marked = scored.keys.map((id) => byId[id]!).toList()
      ..sort((a, b) => a.date.compareTo(b.date));
    final resultPoints = [
      for (final a in marked.skip(math.max(0, marked.length - 8)))
        () {
          final pcts = scored[a.id]!;
          final avg = pcts.reduce((x, y) => x + y) / pcts.length;
          final who = family
              ? ''
              : ' · ${pcts.length} paper${pcts.length == 1 ? '' : 's'}';
          return ChartPoint(a.title, avg, '${a.title}: ${avg.round()}%$who');
        }(),
    ];

    // Grade spread over every marked paper in view, on the school's scheme:
    // the one these papers' classes share, else the school default.
    final schemes = {
      for (final id in scored.keys)
        SchoolGrading.current.schemeFor(byId[id]!.classId),
    };
    final scheme = schemes.length == 1
        ? schemes.single
        : SchoolGrading.current.defaultScheme;
    final grades = [for (final b in scheme.bands) b.grade];
    final counts = {for (final g in grades) g: 0};
    for (final e in scored.entries) {
      for (final p in e.value) {
        final g = schoolGrade(p, byId[e.key]!.classId);
        if (counts.containsKey(g)) counts[g] = counts[g]! + 1;
      }
    }
    final gradePoints = [
      for (final g in grades)
        ChartPoint(
          g,
          counts[g]!.toDouble(),
          'Grade $g: ${counts[g]} paper${counts[g] == 1 ? '' : 's'}',
        ),
    ];

    return _ChartData(
      attendance: attendancePoints,
      results: resultPoints,
      grades: scored.isEmpty ? const [] : gradePoints,
      family: family,
    );
  }

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<_ChartData>(
      future: _future,
      builder: (context, snap) {
        final d = snap.data;
        if (d == null) {
          // Placeholders the size of the charts, so the page doesn't jump.
          return Padding(
            padding: const EdgeInsets.fromLTRB(12, 4, 12, 4),
            child: ResponsiveGridView(
              minItemWidth: 320,
              maxColumns: 3,
              minColumns: 1,
              mainAxisSpacing: 12,
              crossAxisSpacing: 12,
              childAspectRatio: 1.45,
              padding: EdgeInsets.zero,
              shrinkWrap: true,
              physics: const NeverScrollableScrollPhysics(),
              children: const [
                SvCardSkeleton(lines: 5),
                SvCardSkeleton(lines: 5),
                SvCardSkeleton(lines: 5),
              ],
            ),
          );
        }
        final who = widget.user.role.isTeacher
            ? 'Your class'
            : d.family
            ? (widget.user.role.isParent ? 'Your children' : 'You')
            : 'Whole school';
        final cards = [
          ChartCard(
            title: 'Attendance',
            subtitle:
                '$who · % present, last ${d.attendance.length} school days',
            points: d.attendance,
            empty: 'No attendance recorded yet.',
            chart: (p) => LineChart(points: p, max: 100, unit: '%'),
          ),
          ChartCard(
            title: d.family ? 'Results' : 'Average results',
            subtitle: '$who · score % per assessment',
            points: d.results,
            empty: 'No marked work yet.',
            chart: (p) => BarChart(points: p, max: 100, unit: '%'),
          ),
          if (!d.family)
            ChartCard(
              title: 'Grade spread',
              subtitle: '$who · marked papers per grade',
              points: d.grades,
              empty: 'No marked work yet.',
              chart: (p) => BarChart(points: p, max: null, unit: ''),
            ),
        ];
        return Padding(
          padding: const EdgeInsets.fromLTRB(12, 4, 12, 4),
          child: ResponsiveGridView(
            minItemWidth: 320,
            maxColumns: 3,
            minColumns: 1,
            mainAxisSpacing: 12,
            crossAxisSpacing: 12,
            childAspectRatio: 1.45,
            padding: EdgeInsets.zero,
            shrinkWrap: true,
            physics: const NeverScrollableScrollPhysics(),
            children: cards,
          ),
        );
      },
    );
  }
}

class _ChartData {
  const _ChartData({
    required this.attendance,
    required this.results,
    required this.grades,
    required this.family,
  });

  final List<ChartPoint> attendance;
  final List<ChartPoint> results;
  final List<ChartPoint> grades;
  final bool family;
}

const _months = [
  'Jan',
  'Feb',
  'Mar',
  'Apr',
  'May',
  'Jun',
  'Jul',
  'Aug',
  'Sep',
  'Oct',
  'Nov',
  'Dec',
];

String _shortDate(String iso) {
  final p = iso.split('-');
  if (p.length < 3) return iso;
  final m = int.tryParse(p[1]) ?? 0;
  return '${int.tryParse(p[2]) ?? p[2]} ${m >= 1 && m <= 12 ? _months[m - 1] : p[1]}';
}

/// A titled chart with a chart/table switch — the table is the accessible
/// view of the same numbers.
class ChartCard extends StatefulWidget {
  const ChartCard({
    super.key,
    required this.title,
    required this.subtitle,
    required this.points,
    required this.empty,
    required this.chart,
  });

  final String title;
  final String subtitle;
  final List<ChartPoint> points;
  final String empty;
  final Widget Function(List<ChartPoint>) chart;

  @override
  State<ChartCard> createState() => _ChartCardState();
}

class _ChartCardState extends State<ChartCard> {
  var _table = false;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: AppColors.elevated,
      borderRadius: BorderRadius.circular(16),
      child: Container(
        padding: const EdgeInsets.fromLTRB(14, 10, 6, 12),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: AppColors.border.withValues(alpha: .6)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        widget.title,
                        style: TextStyle(
                          fontWeight: FontWeight.w800,
                          fontSize: 15,
                          color: AppColors.ink,
                        ),
                      ),
                      Text(
                        widget.subtitle,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 11.5,
                          color: AppColors.muted,
                        ),
                      ),
                    ],
                  ),
                ),
                if (widget.points.isNotEmpty)
                  IconButton(
                    tooltip: _table ? 'Show as chart' : 'Show as table',
                    visualDensity: VisualDensity.compact,
                    onPressed: () => setState(() => _table = !_table),
                    icon: Icon(
                      _table
                          ? Icons.insert_chart_outlined
                          : Icons.table_rows_outlined,
                      size: 20,
                      color: AppColors.muted,
                    ),
                  ),
              ],
            ),
            const SizedBox(height: 8),
            Expanded(
              child: Padding(
                padding: const EdgeInsets.only(right: 8),
                child: widget.points.isEmpty
                    ? Center(
                        child: Text(
                          widget.empty,
                          style: TextStyle(color: AppColors.muted),
                        ),
                      )
                    : _table
                    ? _ChartTable(widget.points)
                    : widget.chart(widget.points),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ChartTable extends StatelessWidget {
  const _ChartTable(this.points);

  final List<ChartPoint> points;

  @override
  Widget build(BuildContext context) {
    return ListView.separated(
      itemCount: points.length,
      separatorBuilder: (_, _) => Divider(height: 1, color: AppColors.border),
      itemBuilder: (_, i) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Text(
          points[i].detail,
          style: TextStyle(fontSize: 13, color: AppColors.ink),
        ),
      ),
    );
  }
}
