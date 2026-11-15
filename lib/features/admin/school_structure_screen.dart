import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/structure.dart';
import '../../core/models/role.dart';
import '../../core/models/subjects.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'structure_repository.dart';
import 'structure_widgets.dart';

/// School structure: which subjects each class studies, and the departments
/// that group those subjects. Both are shared configuration, so this screen
/// talks to the server and never queues a write.
class SchoolStructureScreen extends StatefulWidget {
  const SchoolStructureScreen({super.key, this.client});

  final ApiClient? client;

  @override
  State<SchoolStructureScreen> createState() => _SchoolStructureScreenState();
}

typedef _StructureData = ({
  List<ClassRoom> classes,
  List<ClassSubject> subjects,
  List<Department> departments,
  List<AcademicYear> years,
  List<User> staff,
});

class _SchoolStructureScreenState extends State<SchoolStructureScreen> {
  late final StructureRepository _repo = StructureRepository(
    client: widget.client,
  );
  late Future<_StructureData> _data = _load();
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_StructureData> _load() async {
    if (!_online) {
      return (
        classes: const <ClassRoom>[],
        subjects: const <ClassSubject>[],
        departments: const <Department>[],
        years: const <AcademicYear>[],
        staff: const <User>[],
      );
    }
    final classes = await _repo.classes();
    final subjects = await _repo.classSubjects();
    final departments = await _repo.departments();
    final years = await _repo.academicYears();
    final users = await _repo.users();
    return (
      classes: classes,
      subjects: subjects,
      departments: departments,
      years: years,
      staff: [
        for (final u in users)
          if (u.role == AppRole.teacher ||
              u.role == AppRole.staff ||
              u.role == AppRole.headteacher ||
              u.role == AppRole.schoolAdmin)
            u,
      ],
    );
  }

  void _reload() => setState(() => _data = _load());

  void _snack(String message, {bool error = false}) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
      ..hideCurrentSnackBar()
      ..showSnackBar(
        SnackBar(
          content: Text(message),
          backgroundColor: error ? AppColors.danger : null,
        ),
      );
  }

  Future<void> _run(Future<void> Function() action, String done) async {
    setState(() => _busy = true);
    try {
      await action();
      _snack(done);
      _reload();
    } on ApiException catch (e) {
      _snack(
        e.isNetwork ? "Couldn't reach the school server." : e.message,
        error: true,
      );
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 2,
      child: Scaffold(
        appBar: SvScreenHeader(
          title: 'School Structure',
          subtitle: 'Class subjects & departments',
          actions: [
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh),
              onPressed: _busy ? null : _reload,
            ),
          ],
        ),
        body: Column(
          children: [
            const TabBar(
              tabs: [
                Tab(text: 'Class subjects'),
                Tab(text: 'Departments'),
              ],
            ),
            Expanded(
              child: !_online
                  ? const StructureOfflineNote(
                      what: 'School structure',
                      why:
                          'Class-subject allocation and departments are shared '
                          'configuration and are never queued offline.',
                    )
                  : FutureBuilder<_StructureData>(
                      future: _data,
                      builder: (context, snap) {
                        if (snap.connectionState != ConnectionState.done) {
                          return const Center(
                            child: CircularProgressIndicator(),
                          );
                        }
                        if (snap.hasError) {
                          return StructureErrorNote(
                            error: snap.error,
                            onRetry: _reload,
                          );
                        }
                        final data = snap.data!;
                        return TabBarView(
                          children: [
                            _classSubjectsTab(data),
                            _departmentsTab(data),
                          ],
                        );
                      },
                    ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _classSubjectsTab(_StructureData data) {
    if (data.classes.isEmpty) {
      return const StructureEmptyNote(
        text: 'No classes yet. Set up classes in School & Classes first.',
      );
    }
    final currentYear = data.years.where((y) => y.current).firstOrNull;
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        for (final c in data.classes)
          Card(
            margin: const EdgeInsets.symmetric(vertical: 4),
            child: Padding(
              padding: const EdgeInsets.all(12),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          '${c.displayName} · ${c.id}',
                          style: const TextStyle(fontWeight: FontWeight.w700),
                        ),
                      ),
                      TextButton.icon(
                        onPressed: _busy
                            ? null
                            : () => _addClassSubject(c, data),
                        icon: const Icon(Icons.add, size: 18),
                        label: const Text('Subject'),
                      ),
                    ],
                  ),
                  const SizedBox(height: 4),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: [
                      for (final cs in data.subjects.where(
                        (cs) =>
                            cs.classId == c.id &&
                            (cs.academicYearId.isEmpty ||
                                currentYear == null ||
                                cs.academicYearId == currentYear.id),
                      ))
                        InputChip(
                          label: Text(subjectName(cs.subjectId)),
                          onDeleted: _busy
                              ? null
                              : () => _removeClassSubject(cs),
                        ),
                      if (!data.subjects.any((cs) => cs.classId == c.id))
                        const Text(
                          'No subjects allocated yet',
                          style: TextStyle(fontSize: 12),
                        ),
                    ],
                  ),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Future<void> _addClassSubject(ClassRoom c, _StructureData data) async {
    final used = {
      for (final cs in data.subjects.where((cs) => cs.classId == c.id))
        cs.subjectId,
    };
    final choices = subjects.where((s) => !used.contains(s.id)).toList();
    if (choices.isEmpty) {
      _snack('Every subject is already allocated to ${c.displayName}');
      return;
    }
    String subjectId = choices.first.id;
    String yearId = data.years.where((y) => y.current).firstOrNull?.id ?? '';
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text('Add subject to ${c.displayName}'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: subjectId,
                decoration: const InputDecoration(labelText: 'Subject'),
                items: [
                  for (final s in choices)
                    DropdownMenuItem(value: s.id, child: Text(s.name)),
                ],
                onChanged: (v) => setDialog(() => subjectId = v ?? subjectId),
              ),
              const SizedBox(height: 12),
              DropdownButtonFormField<String>(
                isExpanded: true,
                initialValue: yearId,
                decoration: const InputDecoration(
                  labelText: 'Academic year (optional)',
                ),
                items: [
                  const DropdownMenuItem(
                    value: '',
                    child: Text('Not year-specific'),
                  ),
                  for (final y in data.years)
                    DropdownMenuItem(value: y.id, child: Text(y.name)),
                ],
                onChanged: (v) => setDialog(() => yearId = v ?? ''),
              ),
            ],
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Add'),
            ),
          ],
        ),
      ),
    );
    if (ok != true) return;
    await _run(
      () => _repo.addClassSubject(
        ClassSubject(
          classId: c.id,
          subjectId: subjectId,
          academicYearId: yearId,
        ),
      ),
      '${subjectName(subjectId)} added to ${c.displayName}',
    );
  }

  Future<void> _removeClassSubject(ClassSubject cs) => _run(
    () => _repo.removeClassSubject(cs),
    '${subjectName(cs.subjectId)} removed',
  );

  Widget _departmentsTab(_StructureData data) {
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Align(
          alignment: Alignment.centerRight,
          child: FilledButton.tonalIcon(
            onPressed: _busy ? null : () => _editDepartment(null, data),
            icon: const Icon(Icons.add, size: 18),
            label: const Text('New department'),
          ),
        ),
        if (data.departments.isEmpty)
          const Padding(
            padding: EdgeInsets.all(24),
            child: Text(
              'No departments yet. Departments group subjects and can name a '
              'head of department.',
              textAlign: TextAlign.center,
            ),
          ),
        for (final d in data.departments)
          Card(
            margin: const EdgeInsets.symmetric(vertical: 4),
            child: ListTile(
              title: Text(d.name),
              subtitle: Text(
                [
                  if (d.headUserId.isNotEmpty)
                    'Head: ${data.staff.where((u) => u.id == d.headUserId).firstOrNull?.name ?? d.headUserId}',
                  if (d.subjectIds.isNotEmpty)
                    d.subjectIds.map(subjectName).join(', '),
                  if (d.notes.isNotEmpty) d.notes,
                ].join(' · '),
              ),
              trailing: Wrap(
                spacing: 2,
                children: [
                  IconButton(
                    tooltip: 'Edit',
                    onPressed: _busy ? null : () => _editDepartment(d, data),
                    icon: const Icon(Icons.edit_outlined, size: 20),
                  ),
                  IconButton(
                    tooltip: 'Delete',
                    onPressed: _busy ? null : () => _deleteDepartment(d),
                    icon: const Icon(Icons.delete_outline, size: 20),
                  ),
                ],
              ),
            ),
          ),
      ],
    );
  }

  Future<void> _editDepartment(Department? dep, _StructureData data) async {
    final name = TextEditingController(text: dep?.name ?? '');
    final notes = TextEditingController(text: dep?.notes ?? '');
    var headId = dep?.headUserId ?? '';
    final selected = {...?dep?.subjectIds};
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text(dep == null ? 'New department' : 'Edit department'),
          content: SizedBox(
            width: 440,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  TextField(
                    controller: name,
                    decoration: const InputDecoration(labelText: 'Name'),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: headId,
                    decoration: const InputDecoration(
                      labelText: 'Head of department',
                    ),
                    items: [
                      const DropdownMenuItem(value: '', child: Text('No head')),
                      for (final u in data.staff)
                        DropdownMenuItem(value: u.id, child: Text(u.name)),
                    ],
                    onChanged: (v) => setDialog(() => headId = v ?? ''),
                  ),
                  const SizedBox(height: 10),
                  TextField(
                    controller: notes,
                    decoration: const InputDecoration(labelText: 'Notes'),
                  ),
                  const SizedBox(height: 12),
                  const Align(
                    alignment: Alignment.centerLeft,
                    child: Text(
                      'Subjects',
                      style: TextStyle(fontWeight: FontWeight.w700),
                    ),
                  ),
                  for (final s in subjects)
                    CheckboxListTile(
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      value: selected.contains(s.id),
                      title: Text(s.name),
                      onChanged: (v) => setDialog(() {
                        if (v == true) {
                          selected.add(s.id);
                        } else {
                          selected.remove(s.id);
                        }
                      }),
                    ),
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Save'),
            ),
          ],
        ),
      ),
    );
    if (ok != true) return;
    if (name.text.trim().isEmpty) {
      _snack('A department needs a name', error: true);
      return;
    }
    await _run(
      () => _repo.saveDepartment(
        Department(
          id: dep?.id ?? '',
          name: name.text.trim(),
          headUserId: headId,
          subjectIds: selected.toList(),
          notes: notes.text.trim(),
        ),
      ),
      'Department saved',
    );
  }

  Future<void> _deleteDepartment(Department d) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Delete ${d.name}?'),
        content: const Text(
          'The department is removed; its subjects and '
          'classes are untouched.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.deleteDepartment(d.id), 'Department deleted');
  }
}
