import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/assessment.dart';
import '../../core/models/bulk_assessment.dart';
import '../../core/models/class_room.dart';
import '../../core/models/student.dart';
import '../../core/models/subjects.dart';
import '../../core/scope/teacher_scope.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'bulk_assessments_repository.dart';

/// Bulk assessments with marks: build a batch of papers on this device, each
/// with its class's marks, upload them together and see a per-row report.
///
/// The server writes one paper and its marks as one unit, so a rejected row
/// never half-applies. This screen does the same offline-first on the local
/// roster it already holds; the upload itself never queues, because the report
/// (which rows landed) is the whole point.
class BulkAssessmentsScreen extends StatefulWidget {
  const BulkAssessmentsScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<BulkAssessmentsScreen> createState() => _BulkAssessmentsScreenState();
}

typedef _BulkData = ({List<ClassRoom> classes, List<Student> students});

class _BulkAssessmentsScreenState extends State<BulkAssessmentsScreen> {
  late final BulkAssessmentRepository _repo = BulkAssessmentRepository(
    client: widget.client,
  );
  late Future<_BulkData> _data = _load();

  String _classId = '';
  String _subjectId = subjects.first.id;
  AssessmentType _type = AssessmentType.quiz;
  String _date = _today();
  final _title = TextEditingController();
  final _maxScore = TextEditingController(text: '10');

  /// Per-pupil score fields for the paper being built. Rebuilt when the class
  /// changes so a stale pupil's mark can never be uploaded against another.
  final Map<String, TextEditingController> _scores = {};
  final Set<String> _absent = {};

  final List<BulkAssessmentRow> _rows = [];
  BulkReport? _report;
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  static String _today() {
    final n = DateTime.now();
    String p(int v) => v.toString().padLeft(2, '0');
    return '${n.year}-${p(n.month)}-${p(n.day)}';
  }

  @override
  void dispose() {
    _title.dispose();
    _maxScore.dispose();
    for (final c in _scores.values) {
      c.dispose();
    }
    super.dispose();
  }

  Future<_BulkData> _load() async {
    final user = await AuthRepository().currentUser();
    final students = await StudentsRepository().visibleToUser(user);
    final allClasses = await StudentsRepository().classes();
    final visible = user == null
        ? allClasses
        : await TeacherScope.classesFor(user, allClasses);
    if (_classId.isEmpty && visible.isNotEmpty) {
      _classId = visible.first.id;
    }
    _classNames = {for (final c in visible) c.id: c.displayName};
    return (classes: visible, students: students);
  }

  Map<String, String> _classNames = {};

  void _reload() => setState(() {
        _data = _load();
        _report = null;
      });

  void _selectClass(String? id) {
    if (id == null) return;
    for (final c in _scores.values) {
      c.dispose();
    }
    setState(() {
      _classId = id;
      _scores.clear();
      _absent.clear();
    });
  }

  List<Student> _roster(_BulkData data) =>
      data.students.where((s) => s.classId == _classId).toList()
        ..sort((a, b) => a.fullName.compareTo(b.fullName));

  TextEditingController _controllerFor(Student s) =>
      _scores.putIfAbsent(s.id, TextEditingController.new);

  void _addPaper(_BulkData data) {
    final title = _title.text.trim();
    if (title.isEmpty) {
      svSnack(context, 'Give the paper a title', error: true);
      return;
    }
    final max = double.tryParse(_maxScore.text.trim());
    if (max == null || max <= 0) {
      svSnack(context, 'The maximum score must be greater than 0', error: true);
      return;
    }
    final scores = <BulkScoreInput>[];
    for (final s in _roster(data)) {
      final raw = _controllerFor(s).text.trim();
      if (!_absent.contains(s.id) && raw.isEmpty) continue;
      final score = raw.isEmpty ? null : double.tryParse(raw);
      if (!_absent.contains(s.id) && score == null) {
        svSnack(context, 'Enter a number for ${s.fullName}', error: true);
        return;
      }
      if (score != null && (score < 0 || score > max)) {
        svSnack(
          context,
          '${s.fullName}\'s score must be between 0 and ${max.toStringAsFixed(0)}',
          error: true,
        );
        return;
      }
      scores.add(BulkScoreInput(
        studentId: s.id,
        score: _absent.contains(s.id) ? null : score,
        absent: _absent.contains(s.id),
      ));
    }
    if (scores.isEmpty) {
      svSnack(context, 'Enter at least one mark or absence', error: true);
      return;
    }

    final assessment = Assessment(
      id: '',
      title: title,
      type: _type,
      subjectId: _subjectId,
      classId: _classId,
      date: _date,
      createdBy: '',
      questions: const [],
      maxScore: max,
    );
    setState(() {
      _rows.add(BulkAssessmentRow(assessment: assessment, scores: scores));
      _report = null;
      _title.clear();
    });
    for (final c in _scores.values) {
      c.clear();
    }
    _absent.clear();
    svSnack(context, 'Added "${assessment.title}" to the batch');
  }

  Future<void> _upload() async {
    if (_rows.isEmpty || _busy) return;
    setState(() => _busy = true);
    try {
      final report = await _repo.createWithMarks(List.of(_rows));
      if (!mounted) return;
      setState(() {
        _report = report;
        if (report.created == _rows.length) _rows.clear();
      });
      svSnack(
        context,
        report.created == 0
            ? 'No paper was saved — see the report'
            : '${report.created} paper(s) saved',
        error: report.created == 0,
      );
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Bulk Assessments',
        subtitle: 'Create papers with their marks in one upload',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh, color: Colors.white),
            onPressed: _reload,
          ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Bulk upload needs the school server',
              message: 'Papers and marks are written together on the server, '
                  'so a retry can never duplicate a mark.',
            )
          : FutureBuilder<_BulkData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return SvErrorState(
                    message: 'Could not load your classes and pupils',
                    onRetry: _reload,
                  );
                }
                final data = snap.data!;
                if (data.classes.isEmpty) {
                  return const SvEmptyState(
                    icon: Icons.school_outlined,
                    title: 'No class to upload for',
                    message: 'Bulk marks are written against a class roster.',
                  );
                }
                return _body(data);
              },
            ),
    );
  }

  Widget _body(_BulkData data) {
    final roster = _roster(data);
    return ListView(
      padding: const EdgeInsets.only(bottom: 64),
      children: [
        if (_report != null) _reportCard(_report!),
        SvSectionTitle('Paper'),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: Column(
            children: [
              TextField(
                controller: _title,
                textCapitalization: TextCapitalization.sentences,
                decoration: const InputDecoration(labelText: 'Title'),
              ),
              const SizedBox(height: 10),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: _classId,
                decoration: const InputDecoration(labelText: 'Class'),
                items: [
                  for (final c in data.classes)
                    DropdownMenuItem(value: c.id, child: Text(c.displayName)),
                ],
                onChanged: _selectClass,
              ),
              const SizedBox(height: 10),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: _subjectId,
                decoration: const InputDecoration(labelText: 'Subject'),
                items: [
                  for (final s in subjects)
                    DropdownMenuItem(value: s.id, child: Text(s.name)),
                ],
                onChanged: (v) => setState(() => _subjectId = v ?? _subjectId),
              ),
              const SizedBox(height: 10),
              DropdownButtonFormField<AssessmentType>(
                isExpanded: true,
                initialValue: _type,
                decoration: const InputDecoration(labelText: 'Type'),
                items: [
                  for (final t in AssessmentType.values)
                    DropdownMenuItem(value: t, child: Text(t.label)),
                ],
                onChanged: (v) => setState(() => _type = v ?? _type),
              ),
              const SizedBox(height: 10),
              Row(
                children: [
                  Expanded(
                    child: TextField(
                      controller: _maxScore,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: 'Out of'),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    flex: 2,
                    child: OutlinedButton.icon(
                      onPressed: () async {
                        final picked = await showDatePicker(
                          context: context,
                          initialDate: DateTime.tryParse(_date) ?? DateTime.now(),
                          firstDate: DateTime(2000),
                          lastDate: DateTime(2100),
                        );
                        if (picked == null) return;
                        String p(int v) => v.toString().padLeft(2, '0');
                        setState(() => _date =
                            '${picked.year}-${p(picked.month)}-${p(picked.day)}');
                      },
                      icon: const Icon(Icons.event),
                      label: Text(_date),
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
        SvSectionTitle(
          'Marks',
          trailing: Text(
            '${roster.where((s) => _absent.contains(s.id) || _controllerFor(s).text.trim().isNotEmpty).length}'
            ' / ${roster.length}',
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
        ),
        if (roster.isEmpty)
          const SvEmptyState(
            icon: Icons.groups_outlined,
            title: 'No pupils in this class',
            message: 'Add pupils to the roster first, then record their marks.',
          )
        else
          for (final s in roster) _markRow(s),
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 14, 16, 4),
          child: FilledButton.icon(
            onPressed: () => _addPaper(data),
            icon: const Icon(Icons.playlist_add),
            label: const Text('Add paper to batch'),
          ),
        ),
        SvSectionTitle(
          'Batch',
          trailing: Text(
            '${_rows.length}',
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
        ),
        if (_rows.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: Text(
              'Papers you add appear here. Nothing is written until you upload.',
              style: TextStyle(color: AppColors.muted, fontSize: 12.5),
            ),
          )
        else ...[
          for (var i = 0; i < _rows.length; i++) _batchRow(i, _rows[i]),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
            child: FilledButton.icon(
              onPressed: _busy ? null : _upload,
              icon: _busy
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.cloud_upload),
              label: Text('Upload ${_rows.length} paper(s)'),
            ),
          ),
        ],
      ],
    );
  }

  Widget _markRow(Student s) {
    final absent = _absent.contains(s.id);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 2, 12, 2),
      child: Row(
        children: [
          Expanded(
            child: Text(
              s.fullName,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(fontWeight: FontWeight.w600),
            ),
          ),
          SizedBox(
            width: 84,
            child: TextField(
              controller: _controllerFor(s),
              enabled: !absent,
              keyboardType: const TextInputType.numberWithOptions(decimal: true),
              decoration: const InputDecoration(
                isDense: true,
                hintText: '—',
              ),
            ),
          ),
          const SizedBox(width: 6),
          Tooltip(
            message: absent ? 'Marked absent' : 'Mark absent',
            child: Checkbox(
              value: absent,
              onChanged: (v) => setState(() {
                if (v == true) {
                  _absent.add(s.id);
                  _controllerFor(s).clear();
                } else {
                  _absent.remove(s.id);
                }
              }),
            ),
          ),
        ],
      ),
    );
  }

  Widget _batchRow(int index, BulkAssessmentRow row) {
    final a = row.assessment;
    return ListTile(
      dense: true,
      leading: const Icon(Icons.assignment_outlined),
      title: Text(a.title),
      subtitle: Text(
        '${a.type.label} · ${subjectName(a.subjectId)} · ${_className(a.classId)}'
        ' · ${row.scores.length} mark(s)',
      ),
      trailing: IconButton(
        tooltip: 'Remove from batch',
        icon: const Icon(Icons.close),
        onPressed: _busy
            ? null
            : () => setState(() => _rows.removeAt(index)),
      ),
    );
  }

  String _className(String id) {
    // Populated when the roster loaded; a batch row is built from that list,
    // so a plain fallback to the id is only for an unexpected value.
    return _classNames[id] ?? id;
  }

  Widget _reportCard(BulkReport report) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
      child: Card(
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Icon(
                    report.created == 0
                        ? Icons.error_outline
                        : Icons.check_circle_outline,
                    color: report.created == 0
                        ? AppColors.danger
                        : AppColors.success,
                  ),
                  const SizedBox(width: 8),
                  Text(
                    '${report.created} created · ${report.failed} rejected',
                    style: const TextStyle(fontWeight: FontWeight.w800),
                  ),
                ],
              ),
              const SizedBox(height: 6),
              for (final row in report.results)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Icon(
                        row.created ? Icons.check : Icons.close,
                        size: 16,
                        color: row.created ? AppColors.success : AppColors.danger,
                      ),
                      const SizedBox(width: 6),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              row.title.isEmpty
                                  ? 'Row ${row.index + 1}'
                                  : row.title,
                              style: const TextStyle(fontWeight: FontWeight.w600),
                            ),
                            if (row.created)
                              Text(
                                '${row.marks} mark(s) saved',
                                style: TextStyle(
                                    color: AppColors.muted, fontSize: 12),
                              )
                            else
                              for (final e in row.errors)
                                Text(
                                  e,
                                  style: TextStyle(
                                      color: AppColors.danger, fontSize: 12),
                                ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
            ],
          ),
        ),
      ),
    );
  }
}
