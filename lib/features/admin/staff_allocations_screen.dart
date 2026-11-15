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

/// The explicit "who teaches what" register: one row per teacher × class ×
/// subject × year, optionally term, with at most one class teacher.
class StaffAllocationsScreen extends StatefulWidget {
  const StaffAllocationsScreen({super.key, this.client});

  final ApiClient? client;

  @override
  State<StaffAllocationsScreen> createState() => _StaffAllocationsScreenState();
}

typedef _AllocationData = ({
  List<StaffAssignment> rows,
  List<User> staff,
  List<ClassRoom> classes,
  List<AcademicYear> years,
});

class _StaffAllocationsScreenState extends State<StaffAllocationsScreen> {
  late final StructureRepository _repo = StructureRepository(
    client: widget.client,
  );
  late Future<_AllocationData> _data = _load();
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<_AllocationData> _load() async {
    if (!_online) {
      return (
        rows: const <StaffAssignment>[],
        staff: const <User>[],
        classes: const <ClassRoom>[],
        years: const <AcademicYear>[],
      );
    }
    final rows = await _repo.staffAssignments();
    final users = await _repo.users();
    final classes = await _repo.classes();
    final years = await _repo.academicYears();
    return (
      rows: rows,
      staff: [
        for (final u in users)
          if (u.role == AppRole.teacher ||
              u.role == AppRole.staff ||
              u.role == AppRole.headteacher)
            u,
      ],
      classes: classes,
      years: years,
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

  String _staffName(_AllocationData d, String id) =>
      d.staff.where((u) => u.id == id).firstOrNull?.name ?? id;
  String _className(_AllocationData d, String id) =>
      d.classes.where((c) => c.id == id).firstOrNull?.displayName ?? id;
  String _yearName(_AllocationData d, String id) => id.isEmpty
      ? 'Any year'
      : d.years.where((y) => y.id == id).firstOrNull?.name ?? id;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Staff Allocations',
        subtitle: 'Teacher × class × subject',
        actions: [
          IconButton(
            tooltip: 'Allocate a teacher',
            icon: const Icon(Icons.add),
            onPressed: _busy ? null : _edit,
          ),
        ],
      ),
      body: !_online
          ? const StructureOfflineNote(
              what: 'Staff allocations',
              why:
                  'Allocations are shared school configuration and are never '
                  'queued offline.',
            )
          : FutureBuilder<_AllocationData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return StructureErrorNote(
                    error: snap.error,
                    onRetry: _reload,
                  );
                }
                final d = snap.data!;
                if (d.rows.isEmpty) {
                  return const StructureEmptyNote(
                    text:
                        'No teaching allocations yet. Allocate a teacher to '
                        'a class and subject so their register is explicit.',
                  );
                }
                final sorted = [...d.rows]
                  ..sort(
                    (a, b) =>
                        [
                              _className(d, a.classId),
                              a.subjectId,
                              _staffName(d, a.userId),
                            ]
                            .join('/')
                            .compareTo(
                              [
                                _className(d, b.classId),
                                b.subjectId,
                                _staffName(d, b.userId),
                              ].join('/'),
                            ),
                  );
                return ListView(
                  padding: const EdgeInsets.all(12),
                  children: [
                    for (final a in sorted)
                      Card(
                        margin: const EdgeInsets.symmetric(vertical: 4),
                        child: ListTile(
                          leading: CircleAvatar(
                            backgroundColor: AppTheme.brand.withValues(
                              alpha: .12,
                            ),
                            child: Text(
                              _staffName(
                                d,
                                a.userId,
                              ).characters.first.toUpperCase(),
                            ),
                          ),
                          title: Text(
                            '${_staffName(d, a.userId)} · ${subjectName(a.subjectId)}',
                          ),
                          subtitle: Text(
                            [
                              _className(d, a.classId),
                              _yearName(d, a.academicYearId),
                              if (a.term.isNotEmpty) a.term,
                              if (a.isMainTeacher) 'Class teacher',
                            ].join(' · '),
                          ),
                          trailing: Wrap(
                            spacing: 2,
                            children: [
                              IconButton(
                                tooltip: 'Edit',
                                onPressed: _busy ? null : () => _edit(row: a),
                                icon: const Icon(Icons.edit_outlined, size: 20),
                              ),
                              IconButton(
                                tooltip: 'Remove',
                                onPressed: _busy ? null : () => _delete(a),
                                icon: const Icon(
                                  Icons.delete_outline,
                                  size: 20,
                                ),
                              ),
                            ],
                          ),
                        ),
                      ),
                  ],
                );
              },
            ),
    );
  }

  Future<void> _edit({StaffAssignment? row}) async {
    final data = await _data;
    if (!mounted) return;
    if (data.staff.isEmpty || data.classes.isEmpty) {
      _snack(
        'Add staff accounts and classes before allocating a teacher',
        error: true,
      );
      return;
    }
    var userId = row?.userId ?? data.staff.first.id;
    var classId = row?.classId ?? data.classes.first.id;
    var subjectId = row?.subjectId ?? subjects.first.id;
    var yearId =
        row?.academicYearId ??
        data.years.where((y) => y.current).firstOrNull?.id ??
        '';
    final term = TextEditingController(text: row?.term ?? '');
    var mainTeacher = row?.isMainTeacher ?? false;
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text(row == null ? 'Allocate a teacher' : 'Edit allocation'),
          content: SizedBox(
            width: 460,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: userId,
                    decoration: const InputDecoration(labelText: 'Teacher'),
                    items: [
                      for (final u in data.staff)
                        DropdownMenuItem(value: u.id, child: Text(u.name)),
                    ],
                    onChanged: (v) => setDialog(() => userId = v ?? userId),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: classId,
                    decoration: const InputDecoration(labelText: 'Class'),
                    items: [
                      for (final c in data.classes)
                        DropdownMenuItem(
                          value: c.id,
                          child: Text(c.displayName),
                        ),
                    ],
                    onChanged: (v) => setDialog(() => classId = v ?? classId),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: subjectId,
                    decoration: const InputDecoration(labelText: 'Subject'),
                    items: [
                      for (final s in subjects)
                        DropdownMenuItem(value: s.id, child: Text(s.name)),
                    ],
                    onChanged: (v) =>
                        setDialog(() => subjectId = v ?? subjectId),
                  ),
                  const SizedBox(height: 10),
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: yearId,
                    decoration: const InputDecoration(
                      labelText: 'Academic year',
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
                  const SizedBox(height: 10),
                  TextField(
                    controller: term,
                    decoration: const InputDecoration(
                      labelText: 'Term (optional)',
                      hintText: 'e.g. Term 1',
                    ),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    value: mainTeacher,
                    onChanged: (v) => setDialog(() => mainTeacher = v),
                    title: const Text('Class teacher'),
                    subtitle: const Text(
                      'At most one per class, year and term.',
                    ),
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
    await _run(
      () => _repo.saveAssignment(
        StaffAssignment(
          id: row?.id ?? '',
          userId: userId,
          classId: classId,
          subjectId: subjectId,
          academicYearId: yearId,
          term: term.text.trim(),
          isMainTeacher: mainTeacher,
        ),
      ),
      row == null ? 'Teacher allocated' : 'Allocation updated',
    );
  }

  Future<void> _delete(StaffAssignment a) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Remove allocation?'),
        content: const Text(
          'The teacher keeps their account and classes; only '
          'this teaching allocation is removed.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Remove'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.deleteAssignment(a.id), 'Allocation removed');
  }
}
