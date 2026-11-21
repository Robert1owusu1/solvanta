import 'package:flutter/material.dart';

import '../../core/models/capabilities.dart';
import '../../core/models/class_room.dart';
import '../../core/models/school.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../admin/admin_repository.dart';
import '../admin/grading_settings_screen.dart';
import '../settings/my_plan_screen.dart';
import '../students/students_repository.dart';

/// The independent teacher's own class structure.
///
/// A school admin gets "School & Classes" with terms, school details and a
/// single-stream dialog. An independent teacher needs the same class rows but
/// expressed for a private workspace: several streams in one save, no
/// school-only language, and a direct route to grading. Classes remain plain
/// `classes` rows (`name` + `stream`), so every picker in the app already
/// understands what this screen creates.
class MyClassesScreen extends StatefulWidget {
  const MyClassesScreen({super.key});

  @override
  State<MyClassesScreen> createState() => _MyClassesScreenState();
}

typedef _ClassesData = ({
  School? school,
  List<ClassRoom> classes,
  Map<String, int> rosters,
});

class _MyClassesScreenState extends State<MyClassesScreen> {
  late Future<_ClassesData> _data = _load();

  Future<_ClassesData> _load() async {
    final repo = AdminRepository();
    final school = await repo.school();
    final classes = await repo.classes();
    final students = await StudentsRepository().active();
    return (
      school: school,
      classes: classes,
      rosters: {
        for (final c in classes)
          c.id: students.where((s) => s.classId == c.id).length,
      },
    );
  }

  void _refresh() => setState(() {
        _data = _load();
      });

  void _snack(String message, {bool error = false}) {
    if (mounted) svSnack(context, message, error: error);
  }

  /// Whether the plan's class limit is already used up. A stream is a class
  /// row, so adding one counts too. Unknown/absent limit means unlimited.
  bool _atClassLimit(List<ClassRoom> classes) {
    final limit = Capabilities.currentBilling?.plan.limits['max_classes'];
    return limit != null && classes.length >= limit;
  }

  Future<void> _openPlans() => Navigator.of(context).push(
        MaterialPageRoute(builder: (_) => const MyPlanScreen()),
      );

  Future<void> _promptUpgrade(String message) async {
    final go = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Class limit reached'),
        content: Text(message),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Not now'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('See plans'),
          ),
        ],
      ),
    );
    if (go == true && mounted) await _openPlans();
  }

  /// The server's class id convention is the class code (NAME+STREAM), so the
  /// id is derived here exactly as the rest of the app derives it.
  static String _classId(String name, String stream) =>
      classCodeFor(name, stream);

  static String _key(String name, String stream) =>
      classStreamKey(name, stream);

  /// "A, B C" → [A, B, C]. A blank entry means one unstreamed class.
  static List<String> _parseStreams(String raw) => parseStreams(raw);

  Future<void> _addClasses() async {
    final name = TextEditingController();
    final streams = TextEditingController(text: 'A');
    final snap = await _data;
    if (!mounted) return;
    if (_atClassLimit(snap.classes)) {
      final limit = Capabilities.currentBilling?.plan.limits['max_classes'];
      await _promptUpgrade(
          'You are using all $limit classes on your current plan. '
          'Upgrade to add more classes or streams.');
      return;
    }
    final existingKeys = {
      for (final c in snap.classes) _key(c.name, c.stream),
    };
    final existingIds = {for (final c in snap.classes) c.id};
    if (!mounted) return;

    final saved = await showDialog<int>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Add class'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            TextField(
              controller: name,
              autofocus: true,
              textCapitalization: TextCapitalization.characters,
              decoration: const InputDecoration(
                labelText: 'Class name',
                hintText: 'JHS1',
              ),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: streams,
              textCapitalization: TextCapitalization.characters,
              decoration: const InputDecoration(
                labelText: 'Streams',
                hintText: 'A, B, C',
                helperText: 'One or more, separated by commas. '
                    'Leave empty for a single unstreamed class.',
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () async {
              final className = name.text.trim().toUpperCase();
              if (className.isEmpty) {
                _snack('Give the class a name, e.g. JHS1.', error: true);
                return;
              }
              final rows = <ClassRoom>[];
              for (final stream in _parseStreams(streams.text)) {
                final key = _key(className, stream);
                if (existingKeys.contains(key)) {
                  _snack('$className${stream.isEmpty ? '' : ' $stream'} '
                      'already exists.', error: true);
                  return;
                }
                final id = _classId(className, stream);
                if (existingIds.contains(id)) {
                  _snack('Another class already uses the code $id. '
                      'Adjust the name or stream.', error: true);
                  return;
                }
                existingKeys.add(key);
                existingIds.add(id);
                rows.add(ClassRoom(id: id, name: className, stream: stream));
              }
              await AdminRepository().saveClasses([...snap.classes, ...rows]);
              if (ctx.mounted) Navigator.pop(ctx, rows.length);
              _refresh();
            },
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (saved != null) {
      _snack(saved == 1 ? 'Class added.' : '$saved streams added.');
    }
  }

  Future<void> _addStreams(String name) async {
    final streams = TextEditingController();
    final snap = await _data;
    if (!mounted) return;
    if (_atClassLimit(snap.classes)) {
      final limit = Capabilities.currentBilling?.plan.limits['max_classes'];
      await _promptUpgrade(
          'A stream is its own class row, and you are using all $limit '
          'classes on your current plan. Upgrade to add more streams.');
      return;
    }
    final existingKeys = {
      for (final c in snap.classes) _key(c.name, c.stream),
    };
    final existingIds = {for (final c in snap.classes) c.id};

    final saved = await showDialog<int>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Add streams to $name'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            TextField(
              controller: streams,
              autofocus: true,
              textCapitalization: TextCapitalization.characters,
              decoration: const InputDecoration(
                labelText: 'Streams',
                hintText: 'D, E',
                helperText: 'One or more, separated by commas.',
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () async {
              if (streams.text.trim().isEmpty) {
                _snack('Type at least one stream, e.g. D.', error: true);
                return;
              }
              final rows = <ClassRoom>[];
              for (final stream in _parseStreams(streams.text)) {
                final key = _key(name, stream);
                if (existingKeys.contains(key)) continue;
                final id = _classId(name, stream);
                if (existingIds.contains(id)) {
                  _snack('Another class already uses the code $id.', error: true);
                  return;
                }
                existingKeys.add(key);
                existingIds.add(id);
                rows.add(ClassRoom(id: id, name: name, stream: stream));
              }
              if (rows.isEmpty) {
                _snack('Those streams already exist on $name.');
                if (ctx.mounted) Navigator.pop(ctx);
                return;
              }
              await AdminRepository().saveClasses([...snap.classes, ...rows]);
              if (ctx.mounted) Navigator.pop(ctx, rows.length);
              _refresh();
            },
            child: const Text('Add'),
          ),
        ],
      ),
    );
    if (saved != null) _snack('$saved stream(s) added to $name.');
  }

  Future<void> _editClass(ClassRoom c) async {
    final name = TextEditingController(text: c.name);
    final stream = TextEditingController(text: c.stream);
    final snap = await _data;
    if (!mounted) return;

    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Edit class'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              controller: name,
              textCapitalization: TextCapitalization.characters,
              decoration: const InputDecoration(labelText: 'Class name'),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: stream,
              textCapitalization: TextCapitalization.characters,
              decoration: InputDecoration(
                labelText: 'Stream',
                helperText: 'The class code stays ${c.id}.',
              ),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () {
              final className = name.text.trim().toUpperCase();
              if (className.isEmpty) {
                _snack('Give the class a name, e.g. JHS1.', error: true);
                return;
              }
              final next = ClassRoom(
                id: c.id,
                name: className,
                stream: stream.text.trim().toUpperCase(),
                teacherId: c.teacherId,
              );
              // Renaming onto another existing class would show two identical
              // rows; refuse it and let the teacher merge the rosters instead.
              final clash = snap.classes.any((other) =>
                  other.id != c.id &&
                  _key(other.name, other.stream) ==
                      _key(next.name, next.stream));
              if (clash) {
                _snack('${next.displayName} already exists.', error: true);
                return;
              }
              Navigator.pop(ctx, true);
              _saveEdited(next, snap.classes);
            },
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (ok == true) _snack('Class updated.');
  }

  Future<void> _saveEdited(ClassRoom next, List<ClassRoom> classes) async {
    await AdminRepository()
        .saveClasses([for (final c in classes) c.id == next.id ? next : c]);
    _refresh();
  }

  Future<void> _deleteClass(ClassRoom c) async {
    final ok = await svConfirm(
      context,
      title: 'Delete ${c.displayName}?',
      message: 'This removes the class. Classes with students cannot be '
          'deleted — move the students first.',
      confirmLabel: 'Delete',
      destructive: true,
    );
    if (!ok) return;
    final refused = await AdminRepository().deleteClass(c.id);
    if (refused != null) {
      _snack(refused, error: true);
      return;
    }
    _snack('${c.displayName} deleted.');
    _refresh();
  }

  Future<void> _editWorkspace(School school) async {
    final name = TextEditingController(text: school.name);
    final motto = TextEditingController(text: school.motto);
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Workspace name'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(
              controller: name,
              decoration: const InputDecoration(
                labelText: 'Name',
                helperText: 'Shown on reports and to your team.',
              ),
            ),
            const SizedBox(height: 12),
            TextField(
              controller: motto,
              decoration: const InputDecoration(labelText: 'Motto (optional)'),
            ),
          ],
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () {
              if (name.text.trim().isEmpty) {
                _snack('The workspace needs a name.', error: true);
                return;
              }
              Navigator.pop(ctx, true);
            },
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await AdminRepository().saveSchool(school.copyWith(
      name: name.text.trim(),
      motto: motto.text.trim(),
    ));
    _snack('Workspace updated.');
    _refresh();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'My Classes',
        subtitle: 'Your classes, streams and grading',
      ),
      body: FutureBuilder<_ClassesData>(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const SvListSkeleton();
          }
          if (snap.hasError || snap.data == null) {
            return SvErrorState(
              message: 'Could not load your classes',
              onRetry: _refresh,
            );
          }
          return _content(snap.data!);
        },
      ),
    );
  }

  Widget _content(_ClassesData data) {
    final groups = <String, List<ClassRoom>>{};
    for (final c in data.classes) {
      groups.putIfAbsent(c.name, () => []).add(c);
    }
    final totalStudents =
        data.rosters.values.fold<int>(0, (sum, count) => sum + count);

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 96),
      children: [
        _workspaceCard(data, totalStudents),
        if (_atClassLimit(data.classes)) ...[
          const SizedBox(height: 12),
          _classLimitCard(data.classes.length),
        ],
        const SizedBox(height: 12),
        Card(
          child: ListTile(
            leading: Icon(Icons.grading, color: AppColors.brand),
            title: const Text('Grading & scoring'),
            subtitle: const Text(
                'Class score / exam split and grades for each class range'),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => Navigator.of(context).push(MaterialPageRoute(
                builder: (_) => const GradingSettingsScreen())),
          ),
        ),
        const SizedBox(height: 20),
        Row(
          children: [
            const Expanded(child: SvSectionTitle('Classes & streams')),
            TextButton.icon(
              onPressed: _addClasses,
              icon: const Icon(Icons.add),
              label: const Text('Add class'),
            ),
          ],
        ),
        if (data.classes.isEmpty)
          const Padding(
            padding: EdgeInsets.only(top: 12),
            child: SvEmptyState(
              icon: Icons.class_outlined,
              title: 'No classes yet',
              message: 'Add your first class and its streams — for example '
                  'JHS1 with streams A, B and C.',
            ),
          )
        else
          for (final entry in groups.entries)
            _classGroup(entry.key, entry.value, data.rosters),
      ],
    );
  }

  Widget _classLimitCard(int used) {
    final limit = Capabilities.currentBilling?.plan.limits['max_classes'] ?? used;
    return Card(
      color: AppColors.warningBg,
      child: ListTile(
        leading: Icon(Icons.speed, color: AppColors.warning),
        title: const Text('Class limit reached',
            style: TextStyle(fontWeight: FontWeight.w700)),
        subtitle: Text('$used of $limit class rows used on your current plan.'),
        trailing: TextButton(
          onPressed: _openPlans,
          child: const Text('Upgrade'),
        ),
      ),
    );
  }

  Widget _workspaceCard(_ClassesData data, int totalStudents) {
    final school = data.school;
    final streams = data.classes.length;
    final names = {for (final c in data.classes) c.name}.length;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(20),
        child: Row(
          children: [
            CircleAvatar(
              radius: 24,
              backgroundColor: AppTheme.brand.withValues(alpha: .14),
              child: Icon(Icons.workspaces_outline, color: AppColors.brand),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    school?.name.isNotEmpty == true
                        ? school!.name
                        : 'My workspace',
                    style: const TextStyle(
                        fontSize: 17, fontWeight: FontWeight.w700),
                  ),
                  const SizedBox(height: 3),
                  Text(
                    '$names class(es) · $streams stream(s) · '
                    '$totalStudents student(s)',
                    style: TextStyle(fontSize: 12.5, color: AppColors.body),
                  ),
                ],
              ),
            ),
            if (school != null)
              IconButton(
                tooltip: 'Rename workspace',
                icon: const Icon(Icons.edit_outlined),
                onPressed: () => _editWorkspace(school),
              ),
          ],
        ),
      ),
    );
  }

  Widget _classGroup(
      String name, List<ClassRoom> group, Map<String, int> rosters) {
    final students =
        group.fold<int>(0, (sum, c) => sum + (rosters[c.id] ?? 0));
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 5),
      child: Column(
        children: [
          ListTile(
            leading: CircleAvatar(
              backgroundColor: AppTheme.brand.withValues(alpha: .1),
              child: Text(name.isEmpty ? '?' : name.substring(0, 1)),
            ),
            title: Text(name,
                style: const TextStyle(fontWeight: FontWeight.w700)),
            subtitle: Text('${group.length} stream(s) · $students student(s)'),
            trailing: PopupMenuButton<String>(
              tooltip: 'Class actions',
              onSelected: (value) {
                if (value == 'stream') _addStreams(name);
              },
              itemBuilder: (_) => const [
                PopupMenuItem(value: 'stream', child: Text('Add streams')),
              ],
            ),
          ),
          const Divider(height: 1),
          for (final c in group)
            ListTile(
              dense: true,
              contentPadding: const EdgeInsets.only(left: 72, right: 8),
              title: Text(c.stream.isEmpty ? 'No stream' : 'Stream ${c.stream}'),
              subtitle: Text('${rosters[c.id] ?? 0} active student(s)'),
              trailing: PopupMenuButton<String>(
                tooltip: 'Stream actions',
                onSelected: (value) => switch (value) {
                  'edit' => _editClass(c),
                  'delete' => _deleteClass(c),
                  _ => null,
                },
                itemBuilder: (_) => [
                  const PopupMenuItem(value: 'edit', child: Text('Edit')),
                  if ((rosters[c.id] ?? 0) == 0)
                    const PopupMenuItem(value: 'delete', child: Text('Delete')),
                ],
              ),
            ),
        ],
      ),
    );
  }
}
