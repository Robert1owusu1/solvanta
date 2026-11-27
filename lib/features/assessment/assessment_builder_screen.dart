import 'dart:async';

import 'package:flutter/material.dart';

import '../../core/models/assessment.dart';
import '../../core/models/class_room.dart';
import '../../core/models/question.dart';
import '../../core/models/subjects.dart';
import '../../core/models/user.dart';
import '../../core/scope/teacher_scope.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'assessment_repository.dart';
import 'question_editor_screen.dart';

class AssessmentBuilderScreen extends StatefulWidget {
  const AssessmentBuilderScreen({super.key, this.presets, this.existing});

  final AssessmentBuilderPresets? presets;

  /// The paper being edited. Null creates a new assessment.
  final Assessment? existing;

  @override
  State<AssessmentBuilderScreen> createState() => _AssessmentBuilderScreenState();
}

class AssessmentBuilderPresets {
  final String topicTitle;
  final AssessmentType type;

  const AssessmentBuilderPresets({
    this.topicTitle = '',
    this.type = AssessmentType.exercise,
  });
}

class _AssessmentBuilderScreenState extends State<AssessmentBuilderScreen> {
  late final TextEditingController _title;
  final _maxScore = TextEditingController();
  bool _scoreOnly = false;
  final _repo = AssessmentRepository();

  /// Fetched once: every dropdown change calls setState, and a fresh future
  /// per build blanked the class list (and its picker) on each one.
  late final Future<List<ClassRoom>> _classes = _loadClasses();
  String _subjectId = 'MATH';
  late AssessmentType _type;
  User? _user;
  late Set<AssessmentType> _allowed;

  @override
  void initState() {
    super.initState();
    final existing = widget.existing;
    _title = TextEditingController(
        text: existing?.title ?? widget.presets?.topicTitle ?? '');
    _type = existing?.type ?? widget.presets?.type ?? AssessmentType.exercise;
    _allowed = AssessmentType.values.toSet();
    _subjectId = existing?.subjectId ?? 'MATH';
    _classId = existing?.classId;
    _selected = [...?existing?.questions];
    _scoreOnly = existing?.isScoreOnly ?? false;
    if (existing?.maxScore != null) {
      _maxScore.text = _formatScore(existing!.maxScore!);
    }
    _loadUser();
  }

  String _formatScore(double v) =>
      v == v.roundToDouble() ? v.toStringAsFixed(0) : v.toString();

  @override
  void dispose() {
    _title.dispose();
    _maxScore.dispose();
    super.dispose();
  }

  /// The signed-in teacher's classes (main class plus allocations); an
  /// owner/leader sees every class. The first visible class becomes the
  /// default so a save never falls back to a hard-coded class id.
  Future<List<ClassRoom>> _loadClasses() async {
    final all = await StudentsRepository().classes();
    final user = await AuthRepository().currentUser();
    final visible =
        user == null ? all : await TeacherScope.classesFor(user, all);
    if (_classId == null && visible.isNotEmpty) {
      _classId = visible.first.id;
    }
    unawaited(_loadSubjectScope());
    return visible;
  }

  Future<void> _loadUser() async {
    final user = await AuthRepository().currentUser();
    if (!mounted) return;
    final allowed = AssessmentType.values
        .where((t) => user?.role.canCreateAssessmentOf(t) ?? true)
        .toSet();
    setState(() {
      _user = user;
      _allowed = allowed;
    });
    unawaited(_loadSubjectScope());
    // Restricted preset — e.g. a teacher opening the intervention
    // re-assessment builder (preset: Remedial): say why instead of silently
    // downgrading the type.
    final preset = widget.presets;
    if (preset != null &&
        user != null &&
        !user.role.canCreateAssessmentOf(preset.type)) {
      svSnack(context,
          'Only school admins and headteachers can create '
          '${preset.type.label} assessments.',
          error: true);
      Navigator.of(context).pop(false);
    }
  }

  String? _classId;
  List<Question> _selected = [];

  /// Subject ids the signed-in teacher may upload for, or null when there is
  /// no client-side restriction (leader, or nothing configured yet).
  Set<String>? _subjectIds;

  List<Subject> get _visibleSubjects {
    final ids = _subjectIds;
    if (ids == null) return subjects;
    return [
      for (final s in subjects)
        if (ids.contains(s.id)) s,
    ];
  }

  Future<void> _loadSubjectScope() async {
    final user = _user;
    if (user == null) return;
    final classId = _classId ?? '';
    final owned = {if (widget.existing != null) widget.existing!.subjectId};
    final ids = await TeacherScope.subjectsFor(
      user,
      classId,
      owned: owned,
    );
    // A slower answer for a class the user already switched away from must not
    // overwrite the current scope.
    if (!mounted || classId != (_classId ?? '')) return;
    setState(() {
      _subjectIds = ids;
      final visible = _visibleSubjects;
      if (visible.isNotEmpty && !visible.any((s) => s.id == _subjectId)) {
        _subjectId = visible.first.id;
      }
    });
  }

  /// Whether the question set differs from the paper being edited. Answers and
  /// marks are keyed by student, so a change here never deletes marks — the
  /// builder only warns.
  bool _questionsChanged(Assessment existing) {
    final before = existing.questions.map((q) => q.id).toSet();
    final after = _selected.map((q) => q.id).toSet();
    return before.length != after.length || !before.containsAll(after);
  }

  Future<void> _generateBlueprint() async {
    final bank = await _repo.bank();
    final picked = _repo.blueprintPick(
        from: bank, subjectId: _subjectId, count: 5);
    if (!mounted) return;
    final merged = <String, Question>{};
    for (final q in _selected) {
      merged[q.id] = q;
    }
    for (final q in picked) {
      merged[q.id] = q;
    }
    setState(() => _selected = merged.values.toList());
  }

  Future<void> _addQuestion() async {
    final q = await Navigator.of(context).push<Question>(
      MaterialPageRoute(builder: (_) => const QuestionEditorScreen()),
    );
    if (q != null && mounted) {
      setState(() => _selected = [..._selected, q]);
    }
  }

  Future<void> _save() async {
    if (_title.text.trim().isEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
          const SnackBar(content: Text('Enter a title')));
      return;
    }
    if (_classId == null || _classId!.isEmpty) {
      svSnack(context, 'Choose the class this paper is for.', error: true);
      return;
    }
    if (_visibleSubjects.isEmpty) {
      svSnack(
          context,
          'You are not allocated to any subject yet. Ask your workspace '
          'owner to allocate the subject you teach.',
          error: true);
      return;
    }
    double? maxScore;
    if (_scoreOnly) {
      maxScore = double.tryParse(_maxScore.text.trim().replaceAll(',', '.'));
      if (maxScore == null || maxScore <= 0) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: const Text('Enter a max score greater than 0'),
            backgroundColor: AppColors.danger,
          ),
        );
        return;
      }
    } else if (_selected.isEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
              'Add at least one question before saving. Publishers without '
              'questions crash for students, so we won\'t create one.'),
          backgroundColor: AppColors.danger,
        ),
      );
      return;
    }
    final user = await AuthRepository().currentUser();
    if (user == null || !user.role.canCreateAssessmentOf(_type)) {
      if (!mounted) return;
      svSnack(context,
          'Only school admins and headteachers can create '
          '${_type.label} assessments.',
          error: true);
      return;
    }
    final existing = widget.existing;
    // Marks are keyed by student and survive a paper edit, but changing the
    // questions still deserves a non-blocking confirmation.
    if (existing != null && _questionsChanged(existing)) {
      final subs = await _repo.submissions();
      final scored = subs.any((s) => s.assessmentId == existing.id);
      if (!mounted) return;
      if (scored) {
        final proceed = await showDialog<bool>(
          context: context,
          builder: (ctx) => AlertDialog(
            title: const Text('Marks already recorded'),
            content: const Text(
              'This paper already has marks. Changing its questions will not '
              'delete them, but check the score sheet afterwards.',
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(ctx, false),
                child: const Text('Cancel'),
              ),
              FilledButton(
                onPressed: () => Navigator.pop(ctx, true),
                child: const Text('Save anyway'),
              ),
            ],
          ),
        );
        if (proceed != true) return;
      }
    }
    final now = DateTime.now();
    final today =
        '${now.year.toString().padLeft(4, '0')}-${now.month.toString().padLeft(2, '0')}-${now.day.toString().padLeft(2, '0')}';
    final assessment = Assessment(
      // Editing keeps the id so submissions and scores stay attached.
      id: existing?.id ?? 'ASSMT-${DateTime.now().millisecondsSinceEpoch}',
      title: _title.text.trim(),
      type: _type,
      subjectId: _subjectId,
      classId: _classId!,
      date: (existing?.date ?? '').isNotEmpty ? existing!.date : today,
      createdBy: existing?.createdBy ?? user.name,
      createdById: existing?.createdById ?? user.id,
      questions: _scoreOnly ? const [] : _selected,
      maxScore: maxScore,
    );
    await _repo.saveAssessment(assessment);
    if (!mounted) return;
    Navigator.of(context).pop(true);
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
          title: Text(
              widget.existing == null ? 'New assessment' : 'Edit assessment')),
      body: FutureBuilder<List<ClassRoom>>(
        future: _classes,
        builder: (context, snap) {
          final classes = snap.data ?? [];
          final visibleSubjects = _visibleSubjects;
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              TextField(
                controller: _title,
                decoration: const InputDecoration(labelText: 'Title'),
              ),
              const SizedBox(height: 14),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: visibleSubjects.any((s) => s.id == _subjectId)
                    ? _subjectId
                    : null,
                decoration: const InputDecoration(labelText: 'Subject'),
                items: [
                  for (final s in visibleSubjects)
                    DropdownMenuItem(value: s.id, child: Text(s.name)),
                ],
                onChanged: (v) =>
                    setState(() => _subjectId = v ?? _subjectId),
              ),
              if (_subjectIds != null)
                Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Text(
                    'You can add papers for the subjects you teach.',
                    style: TextStyle(fontSize: 12, color: AppColors.body),
                  ),
                ),
              const SizedBox(height: 14),
              DropdownButtonFormField<AssessmentType>(
                isExpanded: true,
                initialValue: _allowed.contains(_type) ? _type : null,
                decoration: const InputDecoration(labelText: 'Type'),
                items: [
                  for (final t in _allowed.toList()
                    ..sort((a, b) => a.index.compareTo(b.index)))
                    DropdownMenuItem(value: t, child: Text(t.label)),
                ],
                onChanged: (v) =>
                    setState(() => _type = v ?? AssessmentType.exercise),
              ),
              if (_user != null && !_user!.role.canCreateExams)
                Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Text(
                    'Exams (Mid-Term, End-of-Term, Mock) and formal '
                    'Diagnostic / Remedial assessments are created by your '
                    'school admin.',
                    style: TextStyle(
                        fontSize: 12, color: AppColors.body),
                  ),
                ),
              const SizedBox(height: 14),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: _classId,
                decoration: const InputDecoration(labelText: 'Class'),
                items: [
                  for (final c in classes)
                    DropdownMenuItem(value: c.id, child: Text(c.displayName)),
                ],
                onChanged: (v) {
                  setState(() => _classId = v);
                  unawaited(_loadSubjectScope());
                },
              ),
              const SizedBox(height: 16),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                value: _scoreOnly,
                onChanged: (v) => setState(() => _scoreOnly = v),
                title: const Text('Score only (marked on paper)'),
                subtitle: Text(
                  'Record a final mark per pupil out of a max score, with no '
                  'questions.',
                  style: TextStyle(fontSize: 12, color: AppColors.body),
                ),
              ),
              if (_scoreOnly) ...[
                const SizedBox(height: 8),
                TextField(
                  controller: _maxScore,
                  keyboardType:
                      const TextInputType.numberWithOptions(decimal: true),
                  decoration: const InputDecoration(
                    labelText: 'Max score',
                    hintText: 'e.g. 20',
                  ),
                ),
              ] else ...[
                const SizedBox(height: 16),
                Row(
                  children: [
                    Expanded(
                      child: Text(
                          'Questions (${_selected.length}) · ${_selected.fold<double>(0, (s, q) => s + q.marks)} marks',
                          style: const TextStyle(
                              fontSize: 16, fontWeight: FontWeight.w700)),
                    ),
                    TextButton(
                      onPressed: _generateBlueprint,
                      child: const Text('Add from bank'),
                    ),
                    TextButton(
                      onPressed: _addQuestion,
                      child: const Text('+ New'),
                    ),
                  ],
                ),
                if (_selected.isEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 12),
                    child: Text(
                        'No questions yet. Use "Add from bank" to '
                        'auto-select from the question bank by subject, or add '
                        'your own.',
                        style: TextStyle(color: AppColors.muted)),
                  ),
                for (final q in _selected)
                  Card(
                    margin: const EdgeInsets.symmetric(vertical: 4),
                    child: ListTile(
                      dense: true,
                      title: Text(q.stem,
                          maxLines: 2, overflow: TextOverflow.ellipsis),
                      subtitle: Text(
                          '${q.type.label} · ${q.topic} · ${q.marks.toStringAsFixed(0)} marks · ${q.difficulty}/3'),
                      trailing: IconButton(
                        tooltip: 'Remove ${q.topic} from this paper',
                        icon: Icon(Icons.remove_circle_outline,
                            color: AppColors.danger),
                        onPressed: () => setState(() => _selected =
                            _selected.where((x) => x.id != q.id).toList()),
                      ),
                    ),
                  ),
              ],
              const SizedBox(height: 24),
              FilledButton(
                onPressed: _save,
                style: FilledButton.styleFrom(
                    padding: const EdgeInsets.symmetric(vertical: 16)),
                child: const Text('Save assessment'),
              ),
            ],
          );
        },
      ),
    );
  }
}