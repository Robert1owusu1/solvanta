import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/student.dart';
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
              label: 'Terms with marks',
              value: '${page.terms.length}',
            ),
          ],
        ),
        const SizedBox(height: 8),
        for (final term in page.terms) _termCard(term),
      ],
    );
  }

  Widget _termCard(StudentAnalysisTerm term) {
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: ExpansionTile(
        shape: const Border(),
        title: Text(
          term.label,
          style: const TextStyle(fontWeight: FontWeight.w700),
        ),
        subtitle: Text(
          '${term.average.toStringAsFixed(1)}% ${term.grade} · '
          '${term.assessments} papers · attendance '
          '${term.attendance.toStringAsFixed(0)}%',
        ),
        children: [
          if (term.position > 0)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: Align(
                alignment: Alignment.centerLeft,
                child: Text(
                  'Position ${term.position} of ${term.classSize} '
                  '(current class roll)',
                ),
              ),
            ),
          for (final subject in term.subjects)
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 6, 16, 0),
              child: Align(
                alignment: Alignment.centerLeft,
                child: Text(subject),
              ),
            ),
          const SizedBox(height: 12),
        ],
      ),
    );
  }
}
