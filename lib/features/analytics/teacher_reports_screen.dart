import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/role.dart';
import '../../core/platform/file_share.dart';
import '../../core/ui/ui_kit.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';

/// Teacher reports: workload and outcomes attributed by the account that
/// created each paper. Leaders only — a teacher does not audit colleagues.
class TeacherReportsScreen extends StatefulWidget {
  const TeacherReportsScreen({
    super.key,
    this.repository,
    this.role = AppRole.schoolAdmin,
  });

  final AnalyticsRepository? repository;
  final AppRole role;

  @override
  State<TeacherReportsScreen> createState() => _TeacherReportsScreenState();
}

typedef _TeacherData = ({
  Map<String, dynamic> overview,
  List<TeacherReportRow> teachers,
});

class _TeacherReportsScreenState extends State<TeacherReportsScreen> {
  late final AnalyticsRepository _repo =
      widget.repository ?? AnalyticsRepository();
  late Future<_TeacherData> _data = _load();

  bool get _online => widget.repository != null || ApiClient.isConfigured;

  Future<_TeacherData> _load() async {
    if (!_online) {
      return (
        overview: const <String, dynamic>{},
        teachers: const <TeacherReportRow>[],
      );
    }
    final results = await Future.wait<Object>([
      _repo.teacherOverview(),
      _repo.teachers(),
    ]);
    return (
      overview: (results[0] as Map).cast<String, dynamic>(),
      teachers: results[1] as List<TeacherReportRow>,
    );
  }

  void _reload() => setState(() => _data = _load());

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Teacher Reports',
        subtitle: 'Workload & outcomes by teacher',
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
              what: 'Teacher reports',
              why:
                  'Papers are attributed on the server, so the totals cannot '
                  'drift between devices.',
            )
          : FutureBuilder<_TeacherData>(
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
                if (data.teachers.isEmpty) {
                  return const SvEmptyState(
                    icon: Icons.person_search_outlined,
                    title: 'No teacher accounts',
                    message:
                        'Add teachers, then their papers and outcomes appear '
                        'here.',
                  );
                }
                return ListView(
                  padding: const EdgeInsets.only(bottom: 48),
                  children: [
                    _overview(data.overview),
                    const AnalyticsSectionHeading('Teachers'),
                    for (final t in data.teachers) _teacherTile(t),
                    Padding(
                      padding: const EdgeInsets.fromLTRB(16, 10, 16, 0),
                      child: Text(
                        'Attribution is by the account that created each '
                        'paper. Submissions carry no marker id, so this is a '
                        'workload view, not a per-script claim.',
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                    ),
                  ],
                );
              },
            ),
    );
  }

  Widget _overview(Map<String, dynamic> o) {
    String text(String key) => '${o[key] ?? 0}';
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        const SizedBox(height: 8),
        AnalyticsStatGrid(
          tiles: [
            AnalyticsStat(
              label: 'Teachers',
              value: text('teachers'),
              caption: '${text('teachersWithAssessments')} with papers',
              emphasis: true,
            ),
            AnalyticsStat(
              label: 'Papers',
              value: text('assessments'),
              caption: '${text('marked')} marked scripts',
            ),
            AnalyticsStat(
              label: 'Average',
              value: '${o['average'] ?? 0}%',
              caption: 'Pass ${o['passRate'] ?? 0}%',
            ),
            AnalyticsStat(
              label: 'Unattributed',
              value: text('unattributed'),
              caption: 'Papers with no matching account',
            ),
          ],
        ),
      ],
    );
  }

  Widget _teacherTile(TeacherReportRow t) {
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: ListTile(
        onTap: () => _openDetail(t),
        title: Text(
          t.name,
          style: const TextStyle(fontWeight: FontWeight.w700),
        ),
        subtitle: Text(
          [
            if (t.classNames.isNotEmpty) t.classNames.join(', '),
            '${t.assessments} papers',
            '${t.marked} marked',
            if (t.average > 0) 'avg ${t.average.toStringAsFixed(1)}%',
          ].join(' · '),
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
        ),
        trailing: const Icon(Icons.chevron_right),
      ),
    );
  }

  Future<void> _openDetail(TeacherReportRow t) async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      showDragHandle: true,
      builder: (_) => _TeacherDetailSheet(repository: _repo, teacher: t),
    );
  }
}

class _TeacherDetailSheet extends StatefulWidget {
  const _TeacherDetailSheet({required this.repository, required this.teacher});

  final AnalyticsRepository repository;
  final TeacherReportRow teacher;

  @override
  State<_TeacherDetailSheet> createState() => _TeacherDetailSheetState();
}

class _TeacherDetailSheetState extends State<_TeacherDetailSheet> {
  late final Future<Map<String, dynamic>> _detail = widget.repository
      .teacherDetail(teacherId: widget.teacher.userId);
  bool _busy = false;

  Future<void> _export() async {
    setState(() => _busy = true);
    try {
      final bytes = await widget.repository.teacherExport(
        widget.teacher.userId,
      );
      await saveAndShareFile(
        Uint8List.fromList(bytes),
        'teacher-report-${widget.teacher.name.replaceAll(' ', '-')}.csv',
        'text/csv',
      );
    } catch (e) {
      if (mounted) svSnack(context, 'Could not export: $e', error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
        child: FutureBuilder<Map<String, dynamic>>(
          future: _detail,
          builder: (context, snap) {
            if (snap.connectionState != ConnectionState.done) {
              return const SizedBox(
                height: 160,
                child: Center(child: CircularProgressIndicator()),
              );
            }
            final body = snap.data ?? const <String, dynamic>{};
            final papers = [
              for (final p in (body['papers'] as List? ?? const []))
                (p as Map).cast<String, dynamic>(),
            ];
            return SingleChildScrollView(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    widget.teacher.name,
                    style: Theme.of(context).textTheme.titleLarge,
                  ),
                  const SizedBox(height: 4),
                  Text(
                    '${widget.teacher.assessments} papers · '
                    '${widget.teacher.marked} marked · '
                    'average ${widget.teacher.average.toStringAsFixed(1)}%',
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      for (final s in widget.teacher.subjectNames)
                        Chip(
                          visualDensity: VisualDensity.compact,
                          label: Text(s),
                        ),
                    ],
                  ),
                  if (papers.isEmpty)
                    const Padding(
                      padding: EdgeInsets.symmetric(vertical: 12),
                      child: Text('No papers attributed to this account.'),
                    ),
                  for (final p in papers)
                    AnalyticsListTile(
                      title: '${p['title'] ?? ''}',
                      subtitle:
                          '${p['className'] ?? p['classId'] ?? ''} · '
                          '${p['subjectName'] ?? ''} · ${p['date'] ?? ''}',
                      trailing: Text(
                        '${p['entries'] ?? 0} marked · '
                        '${p['average'] ?? 0}%',
                      ),
                    ),
                  const SizedBox(height: 8),
                  FilledButton.icon(
                    onPressed: _busy ? null : _export,
                    icon: const Icon(Icons.download),
                    label: Text(_busy ? 'Exporting…' : 'Export CSV'),
                  ),
                ],
              ),
            );
          },
        ),
      ),
    );
  }
}
