import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/role.dart';
import '../auth/auth_repository.dart';
import '../../core/models/student.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';

/// Scoring profiles: named final-score compositions with weighted components.
///
/// Leaders edit the catalogue; every analytics reader may look and compute.
/// The screen never computes a score itself — it shows the server's working,
/// including which components had no recorded work.
class ScoringProfilesScreen extends StatefulWidget {
  const ScoringProfilesScreen({super.key, this.repository, this.role});

  final AnalyticsRepository? repository;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;

  @override
  State<ScoringProfilesScreen> createState() => _ScoringProfilesScreenState();
}

class _ScoringProfilesScreenState extends State<ScoringProfilesScreen> {
  late final AnalyticsRepository _repo =
      widget.repository ?? AnalyticsRepository();
  late Future<(List<ScoringProfile>, List<Student>)> _data = _load();
  AppRole _sessionRole = AppRole.schoolAdmin;

  bool get _online => widget.repository != null || ApiClient.isConfigured;
  AppRole get _role => widget.role ?? _sessionRole;
  bool get _canEdit => _role.canManageScoringProfiles;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() => _sessionRole = user.role);
  }

  Future<(List<ScoringProfile>, List<Student>)> _load() async {
    if (!_online) return (const <ScoringProfile>[], const <Student>[]);
    final results = await Future.wait<Object>([
      _repo.profiles(),
      _repo.students(),
    ]);
    return (results[0] as List<ScoringProfile>, results[1] as List<Student>);
  }

  void _reload() => setState(() => _data = _load());

  Future<void> _edit([ScoringProfile? profile]) async {
    final saved = await showDialog<bool>(
      context: context,
      builder: (_) => _ProfileDialog(repository: _repo, profile: profile),
    );
    if (saved == true) _reload();
  }

  Future<void> _delete(ScoringProfile profile) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('Delete ${profile.name}?'),
        content: const Text(
          'The composition is removed and any department link with it. '
          'Marks already recorded are untouched.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    try {
      await _repo.deleteProfile(profile.id);
      if (mounted) _reload();
    } on ApiException catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(e.message)));
      }
    }
  }

  Future<void> _compute(ScoringProfile profile, List<Student> students) async {
    await showDialog<void>(
      context: context,
      builder: (_) => _ComputeDialog(
        repository: _repo,
        profile: profile,
        students: students,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Scoring Profiles',
        subtitle: 'Named final-score compositions',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _reload,
          ),
          if (_canEdit)
            IconButton(
              tooltip: 'New profile',
              icon: const Icon(Icons.add),
              onPressed: () => _edit(),
            ),
        ],
      ),
      body: !_online
          ? const AnalyticsServerNote(
              what: 'Scoring profiles',
              why:
                  'A profile is shared school configuration, so the weights '
                  'live on the server and every device computes the same score.',
            )
          : FutureBuilder<(List<ScoringProfile>, List<Student>)>(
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
                final (profiles, students) = snap.data!;
                if (profiles.isEmpty) {
                  return SvEmptyState(
                    icon: Icons.tune,
                    title: 'No scoring profiles yet',
                    message:
                        'A profile says how much continuous assessment, '
                        'examinations or attendance counts towards the final '
                        'score.',
                    actionLabel: _canEdit ? 'Create a profile' : null,
                    onAction: _canEdit ? () => _edit() : null,
                  );
                }
                return ListView(
                  padding: const EdgeInsets.only(bottom: 64),
                  children: [
                    Padding(
                      padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
                      child: Text(
                        '${profiles.length} profiles · readers may compute a '
                        'pupil against any active profile',
                        style: Theme.of(context).textTheme.bodySmall,
                      ),
                    ),
                    for (final p in profiles) _profileCard(p, students),
                  ],
                );
              },
            ),
    );
  }

  Widget _profileCard(ScoringProfile p, List<Student> students) {
    final theme = Theme.of(context);
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(12, 10, 6, 10),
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
                        p.name,
                        style: theme.textTheme.titleMedium?.copyWith(
                          fontWeight: FontWeight.w800,
                        ),
                      ),
                      const SizedBox(height: 2),
                      Text(
                        '${p.appliesTo} · ${p.active ? 'active' : 'inactive'}',
                        style: theme.textTheme.bodySmall,
                      ),
                    ],
                  ),
                ),
                PopupMenuButton<String>(
                  tooltip: 'Profile actions',
                  onSelected: (value) {
                    switch (value) {
                      case 'compute':
                        _compute(p, students);
                      case 'edit':
                        _edit(p);
                      case 'delete':
                        _delete(p);
                    }
                  },
                  itemBuilder: (_) => [
                    const PopupMenuItem(
                      value: 'compute',
                      child: Text('Compute a pupil'),
                    ),
                    if (_canEdit)
                      const PopupMenuItem(
                        value: 'edit',
                        child: Text('Edit profile'),
                      ),
                    if (_canEdit)
                      const PopupMenuItem(
                        value: 'delete',
                        child: Text('Delete'),
                      ),
                  ],
                ),
              ],
            ),
            if (p.description.isNotEmpty) ...[
              const SizedBox(height: 4),
              Text(p.description, style: theme.textTheme.bodySmall),
            ],
            const SizedBox(height: 8),
            Wrap(
              spacing: 6,
              runSpacing: 6,
              children: [
                for (final c in p.components)
                  Chip(
                    visualDensity: VisualDensity.compact,
                    label: Text('${c.label} ${c.weight.toStringAsFixed(0)}%'),
                  ),
              ],
            ),
            const SizedBox(height: 6),
            Text(
              'Weights total ${p.totalWeight.toStringAsFixed(0)}%'
              '${p.lastEditedBy.isEmpty ? '' : ' · last edited by ${p.lastEditedBy}'}',
              style: theme.textTheme.bodySmall,
            ),
          ],
        ),
      ),
    );
  }
}

const _sources = <(String, String)>[
  ('classScore', 'Continuous assessment'),
  ('exam', 'Examinations'),
  ('all', 'All graded work'),
  ('attendance', 'Attendance'),
  ('quiz', 'Quizzes'),
  ('classTest', 'Class tests'),
  ('homework', 'Homework'),
  ('exercise', 'Exercises'),
  ('mock', 'Mock examinations'),
  ('midTerm', 'Mid-term examinations'),
  ('endTerm', 'End-of-term examinations'),
  ('diagnostic', 'Diagnostic tests'),
  ('remedial', 'Remedial work'),
  ('vacation', 'Vacation work'),
];

class _ProfileDialog extends StatefulWidget {
  const _ProfileDialog({required this.repository, this.profile});

  final AnalyticsRepository repository;
  final ScoringProfile? profile;

  @override
  State<_ProfileDialog> createState() => _ProfileDialogState();
}

class _ProfileDialogState extends State<_ProfileDialog> {
  late final TextEditingController _name = TextEditingController(
    text: widget.profile?.name ?? '',
  );
  late final TextEditingController _description = TextEditingController(
    text: widget.profile?.description ?? '',
  );
  late final TextEditingController _classes = TextEditingController(
    text: widget.profile?.classNames.join(', ') ?? '',
  );
  late bool _active = widget.profile?.active ?? true;
  late final List<_ComponentDraft> _components =
      widget.profile == null || widget.profile!.components.isEmpty
      ? [_ComponentDraft('classScore', 30), _ComponentDraft('exam', 70)]
      : [
          for (final c in widget.profile!.components)
            _ComponentDraft(c.source, c.weight, label: c.label),
        ];
  bool _saving = false;
  String? _error;

  @override
  void dispose() {
    _name.dispose();
    _description.dispose();
    _classes.dispose();
    for (final c in _components) {
      c.dispose();
    }
    super.dispose();
  }

  double get _total => _components.fold(0, (sum, c) => sum + c.weight);

  Future<void> _save() async {
    setState(() => _error = null);
    if (_name.text.trim().isEmpty) {
      setState(() => _error = 'Give the profile a name.');
      return;
    }
    if ((_total - 100).abs() > 0.01) {
      setState(
        () => _error =
            'Weights must add up to 100 — they add up to ${_total.toStringAsFixed(0)}.',
      );
      return;
    }
    setState(() => _saving = true);
    try {
      await widget.repository.saveProfile(
        ScoringProfile(
          id: widget.profile?.id ?? '',
          name: _name.text.trim(),
          description: _description.text.trim(),
          classNames: [
            for (final n in _classes.text.split(','))
              if (n.trim().isNotEmpty) n.trim(),
          ],
          components: [
            for (final c in _components)
              ScoringComponent(
                key: c.source,
                label: c.label,
                source: c.source,
                weight: c.weight,
              ),
          ],
          active: _active,
        ),
      );
      if (mounted) Navigator.pop(context, true);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(
        widget.profile == null ? 'New scoring profile' : 'Edit profile',
      ),
      content: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              TextField(
                controller: _name,
                decoration: const InputDecoration(labelText: 'Name'),
              ),
              const SizedBox(height: 8),
              TextField(
                controller: _description,
                decoration: const InputDecoration(labelText: 'Description'),
              ),
              const SizedBox(height: 8),
              TextField(
                controller: _classes,
                decoration: const InputDecoration(
                  labelText: 'Class levels',
                  hintText: 'e.g. JHS1, JHS2 (empty = every class)',
                ),
              ),
              const SizedBox(height: 8),
              SwitchListTile(
                contentPadding: EdgeInsets.zero,
                value: _active,
                onChanged: (v) => setState(() => _active = v),
                title: const Text('Active'),
              ),
              const SizedBox(height: 4),
              Row(
                children: [
                  const Expanded(
                    child: Text(
                      'Components',
                      style: TextStyle(fontWeight: FontWeight.w700),
                    ),
                  ),
                  Text(
                    '${_total.toStringAsFixed(0)}%',
                    style: TextStyle(
                      fontWeight: FontWeight.w700,
                      color: (_total - 100).abs() > 0.01
                          ? AppColors.danger
                          : AppColors.success,
                    ),
                  ),
                ],
              ),
              for (var i = 0; i < _components.length; i++)
                Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Row(
                    children: [
                      Expanded(
                        child: DropdownButtonFormField<String>(
                          initialValue: _components[i].source,
                          isExpanded: true,
                          decoration: const InputDecoration(
                            labelText: 'Source',
                          ),
                          items: [
                            for (final s in _sources)
                              DropdownMenuItem(value: s.$1, child: Text(s.$2)),
                          ],
                          onChanged: (v) {
                            if (v != null) {
                              setState(() => _components[i].source = v);
                            }
                          },
                        ),
                      ),
                      const SizedBox(width: 8),
                      SizedBox(
                        width: 76,
                        child: TextField(
                          controller: _components[i].weightController,
                          keyboardType: TextInputType.number,
                          decoration: const InputDecoration(labelText: '%'),
                          onChanged: (_) => setState(() {}),
                        ),
                      ),
                      IconButton(
                        tooltip: 'Remove component',
                        onPressed: _components.length == 1
                            ? null
                            : () => setState(
                                () => _components.removeAt(i).dispose(),
                              ),
                        icon: const Icon(Icons.close),
                      ),
                    ],
                  ),
                ),
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  onPressed: () => setState(
                    () => _components.add(_ComponentDraft('all', 0)),
                  ),
                  icon: const Icon(Icons.add),
                  label: const Text('Add component'),
                ),
              ),
              if (_error != null)
                Text(_error!, style: TextStyle(color: AppColors.danger)),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: _saving ? null : () => Navigator.pop(context, false),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: _saving ? null : _save,
          child: Text(_saving ? 'Saving…' : 'Save'),
        ),
      ],
    );
  }
}

class _ComponentDraft {
  _ComponentDraft(this.source, double weight, {this.label = ''})
    : weightController = TextEditingController(
        text: weight == 0 ? '' : weight.toStringAsFixed(0),
      );

  String source;
  final String label;
  final TextEditingController weightController;

  double get weight => double.tryParse(weightController.text.trim()) ?? 0;

  void dispose() => weightController.dispose();
}

class _ComputeDialog extends StatefulWidget {
  const _ComputeDialog({
    required this.repository,
    required this.profile,
    required this.students,
  });

  final AnalyticsRepository repository;
  final ScoringProfile profile;
  final List<Student> students;

  @override
  State<_ComputeDialog> createState() => _ComputeDialogState();
}

class _ComputeDialogState extends State<_ComputeDialog> {
  String _studentId = '';
  ScoringResult? _result;
  String? _error;
  bool _busy = false;

  Future<void> _run() async {
    if (_studentId.isEmpty) return;
    setState(() {
      _busy = true;
      _error = null;
      _result = null;
    });
    try {
      final result = await widget.repository.compute(
        profileId: widget.profile.id,
        studentId: _studentId,
      );
      if (mounted) setState(() => _result = result);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = e.message);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.profile.name),
      content: SizedBox(
        width: 420,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              DropdownButtonFormField<String>(
                initialValue: _studentId.isEmpty ? null : _studentId,
                isExpanded: true,
                decoration: const InputDecoration(labelText: 'Pupil'),
                items: [
                  for (final s in widget.students)
                    DropdownMenuItem(value: s.id, child: Text(s.fullName)),
                ],
                onChanged: (v) => setState(() => _studentId = v ?? ''),
              ),
              const SizedBox(height: 12),
              if (_error != null)
                Text(_error!, style: TextStyle(color: AppColors.danger)),
              if (_result != null) ...[
                Text(
                  _result!.studentName,
                  style: const TextStyle(fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 4),
                Text(
                  'Final ${_result!.finalScore.toStringAsFixed(1)}%'
                  '${_result!.grade.isEmpty ? '' : ' · Grade ${_result!.grade}'}',
                  style: Theme.of(context).textTheme.titleMedium,
                ),
                const SizedBox(height: 2),
                Text(
                  _result!.complete
                      ? 'Every component had recorded work.'
                      : 'Only ${_result!.coverage.toStringAsFixed(0)}% of the '
                            'weights had recorded work; unrecorded parts are '
                            'excluded, not scored as zero.',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const SizedBox(height: 10),
                for (final c in _result!.components)
                  AnalyticsPercentBar(
                    label: c.available
                        ? '${c.label} (${c.weight.toStringAsFixed(0)}%)'
                        : '${c.label} — no recorded work',
                    value: c.available ? c.score : 0,
                    caption: c.available
                        ? '${c.assessments} paper(s) · contributes '
                              '${c.contribution.toStringAsFixed(1)}'
                        : 'Excluded from the weighted mean',
                  ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Close'),
        ),
        FilledButton(
          onPressed: _busy || _studentId.isEmpty ? null : _run,
          child: Text(_busy ? 'Computing…' : 'Compute'),
        ),
      ],
    );
  }
}
