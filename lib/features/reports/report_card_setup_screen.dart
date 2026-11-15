import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/role.dart';
import '../../core/models/school_term.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'records_models.dart';
import 'records_repository.dart';
import 'records_widgets.dart';

/// Report card setup: the server-managed template catalogue and the shared
/// remarks bank. Leaders own the catalogue; teachers may add remarks (and edit
/// only their own); support staff read both.
class ReportCardSetupScreen extends StatefulWidget {
  const ReportCardSetupScreen({
    super.key,
    this.client,
    this.repository,
    this.role,
  });

  final ApiClient? client;
  final RecordsRepository? repository;
  final AppRole? role;

  @override
  State<ReportCardSetupScreen> createState() => _ReportCardSetupScreenState();
}

typedef _SetupData = ({
  AppRole? role,
  String userId,
  List<ReportCardTemplate> templates,
  List<ReportCardRemark> remarks,
  SchoolTerm term,
});

class _ReportCardSetupScreenState extends State<ReportCardSetupScreen> {
  late final RecordsRepository _repo =
      widget.repository ?? RecordsRepository(client: widget.client);
  late Future<_SetupData> _data = _load();
  bool _busy = false;
  String _query = '';
  final TextEditingController _search = TextEditingController();

  bool get _online =>
      widget.repository != null ||
      widget.client != null ||
      ApiClient.isConfigured;

  Future<_SetupData> _load() async {
    if (!_online) {
      return (
        role: widget.role,
        userId: '',
        templates: const <ReportCardTemplate>[],
        remarks: const <ReportCardRemark>[],
        term: SchoolTerm.fallback,
      );
    }
    final me = widget.role == null
        ? await AuthRepository().currentUser()
        : null;
    final roles = widget.role ?? me?.role;
    final results = await Future.wait<Object>([
      _repo.templates(),
      _repo.remarks(),
      _repo.term(),
    ]);
    return (
      role: roles,
      userId: me?.id ?? '',
      templates: results[0] as List<ReportCardTemplate>,
      remarks: results[1] as List<ReportCardRemark>,
      term: results[2] as SchoolTerm,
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

  String _failure(Object error) => error is ApiException
      ? (error.isNetwork ? "Couldn't reach the school server." : error.message)
      : 'Something went wrong.';

  Future<void> _run(Future<void> Function() action, String done) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      await action();
      _snack(done);
      _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _editTemplate(
    _SetupData d, [
    ReportCardTemplate? existing,
  ]) async {
    final name = TextEditingController(text: existing?.name ?? '');
    var layout = existing?.layout ?? ReportCardTemplate.layoutTerminal;
    var active = existing?.active ?? true;
    var showAttendance = existing?.config['showAttendance'] != false;
    var showPosition = existing?.config['showPosition'] == true;
    var showFees = existing?.config['showFees'] == true;
    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text(existing == null ? 'New template' : 'Edit template'),
          content: SizedBox(
            width: 420,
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
                    initialValue: layout,
                    decoration: const InputDecoration(labelText: 'Layout'),
                    items: const [
                      DropdownMenuItem(
                        value: ReportCardTemplate.layoutTerminal,
                        child: Text('Terminal report'),
                      ),
                      DropdownMenuItem(
                        value: ReportCardTemplate.layoutModern,
                        child: Text('Modern'),
                      ),
                      DropdownMenuItem(
                        value: ReportCardTemplate.layoutTranscript,
                        child: Text('Transcript'),
                      ),
                    ],
                    onChanged: (v) => setDialog(() => layout = v ?? layout),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('Active'),
                    value: active,
                    onChanged: (v) => setDialog(() => active = v),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('Show attendance'),
                    value: showAttendance,
                    onChanged: (v) => setDialog(() => showAttendance = v),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('Show position'),
                    value: showPosition,
                    onChanged: (v) => setDialog(() => showPosition = v),
                  ),
                  SwitchListTile(
                    contentPadding: EdgeInsets.zero,
                    title: const Text('Show fee balance'),
                    value: showFees,
                    onChanged: (v) => setDialog(() => showFees = v),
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
    if (saved != true) return;
    if (name.text.trim().isEmpty) {
      _snack('Give the template a name.', error: true);
      return;
    }
    final template = ReportCardTemplate(
      id: existing?.id ?? '',
      name: name.text.trim(),
      layout: layout,
      active: active,
      config: {
        ...?existing?.config,
        'showAttendance': showAttendance,
        'showPosition': showPosition,
        'showFees': showFees,
      },
    );
    await _run(
      () => _repo.saveTemplate(template, id: existing?.id ?? ''),
      existing == null ? 'Template created' : 'Template saved',
    );
  }

  Future<void> _deleteTemplate(ReportCardTemplate t) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Delete ${t.name}?'),
        content: const Text(
          'Cards already published keep the template name they were issued '
          'with; only the reusable catalogue entry is removed.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.deleteTemplate(t.id), 'Template deleted');
  }

  Future<void> _editRemark(_SetupData d, [ReportCardRemark? existing]) async {
    final text = TextEditingController(text: existing?.text ?? '');
    final subject = TextEditingController(text: existing?.subjectId ?? '');
    final term = TextEditingController(text: existing?.term ?? d.term.name);
    final level = TextEditingController(text: existing?.level ?? '');
    final tags = TextEditingController(text: existing?.tags.join(', ') ?? '');
    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(existing == null ? 'New remark' : 'Edit remark'),
        content: SizedBox(
          width: 440,
          child: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextField(
                  controller: text,
                  maxLines: 4,
                  maxLength: 600,
                  decoration: const InputDecoration(
                    labelText: 'Remark',
                    alignLabelWithHint: true,
                  ),
                ),
                const SizedBox(height: 6),
                TextField(
                  controller: subject,
                  decoration: const InputDecoration(
                    labelText: 'Subject id (optional)',
                    hintText: 'MATH',
                  ),
                ),
                const SizedBox(height: 10),
                Row(
                  children: [
                    Expanded(
                      child: TextField(
                        controller: term,
                        decoration: const InputDecoration(
                          labelText: 'Term (optional)',
                        ),
                      ),
                    ),
                    const SizedBox(width: 10),
                    Expanded(
                      child: TextField(
                        controller: level,
                        decoration: const InputDecoration(
                          labelText: 'Level (optional)',
                          hintText: 'JHS',
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: tags,
                  decoration: const InputDecoration(
                    labelText: 'Tags (comma separated)',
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
    );
    if (saved != true) return;
    if (text.text.trim().isEmpty) {
      _snack('Write the remark text.', error: true);
      return;
    }
    final body = <String, dynamic>{
      'text': text.text.trim(),
      'subjectId': subject.text.trim(),
      'term': term.text.trim(),
      'level': level.text.trim(),
      'tags': [
        for (final tag in tags.text.split(','))
          if (tag.trim().isNotEmpty) tag.trim(),
      ],
    };
    await _run(
      () => _repo.saveRemark(body, id: existing?.id ?? ''),
      existing == null ? 'Remark added' : 'Remark saved',
    );
  }

  Future<void> _deleteRemark(ReportCardRemark r) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete this remark?'),
        content: Text(r.text),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    await _run(() => _repo.deleteRemark(r.id), 'Remark deleted');
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Report Card Setup',
        subtitle: 'Server templates & remarks bank',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _busy || !_online ? null : _reload,
          ),
        ],
      ),
      body: !_online
          ? const RecordsServerNote(
              what: 'Report card setup',
              why:
                  'Templates and the remarks bank are shared school '
                  'configuration, so they live on the server.',
            )
          : FutureBuilder<_SetupData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return RecordsErrorNote(error: snap.error, onRetry: _reload);
                }
                final d = snap.data!;
                final canManage = d.role?.canManageReportTemplates ?? false;
                return DefaultTabController(
                  length: 2,
                  initialIndex: canManage ? 0 : 1,
                  child: Column(
                    children: [
                      const TabBar(
                        tabs: [
                          Tab(text: 'Templates'),
                          Tab(text: 'Remarks'),
                        ],
                      ),
                      Expanded(
                        child: TabBarView(
                          children: [_templatesTab(d), _remarksTab(d)],
                        ),
                      ),
                    ],
                  ),
                );
              },
            ),
    );
  }

  Widget _templatesTab(_SetupData d) {
    final canManage = d.role?.canManageReportTemplates ?? false;
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    canManage
                        ? 'Layouts every published card can use. The renderer '
                              'ignores config keys it does not know.'
                        : 'Layouts a school leader has made available. You can '
                              'read them here; only leaders may change them.',
                    style: TextStyle(color: AppColors.muted, fontSize: 12),
                  ),
                ),
                if (canManage)
                  FilledButton.tonalIcon(
                    onPressed: _busy ? null : () => _editTemplate(d),
                    icon: const Icon(Icons.add, size: 18),
                    label: const Text('New'),
                  ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 12),
        if (d.templates.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 18),
            child: Text(
              'No templates yet. A school without one still gets the default '
              'terminal layout.',
              textAlign: TextAlign.center,
            ),
          )
        else
          for (final t in d.templates)
            Card(
              margin: const EdgeInsets.symmetric(vertical: 4),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(12, 10, 12, 6),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(
                            t.name,
                            style: const TextStyle(fontWeight: FontWeight.w700),
                          ),
                        ),
                        RecordsBadge(
                          label: t.active ? 'Active' : 'Inactive',
                          color: t.active ? AppColors.correct : AppColors.muted,
                          icon: t.active
                              ? Icons.check_circle_outline
                              : Icons.pause_circle_outline,
                        ),
                      ],
                    ),
                    const SizedBox(height: 2),
                    Text(
                      '${t.layoutLabel} · ${_configSummary(t.config)}',
                      style: TextStyle(color: AppColors.muted, fontSize: 12),
                    ),
                    if (canManage)
                      Wrap(
                        spacing: 4,
                        alignment: WrapAlignment.end,
                        children: [
                          TextButton.icon(
                            onPressed: _busy ? null : () => _editTemplate(d, t),
                            icon: const Icon(Icons.edit_outlined, size: 18),
                            label: const Text('Edit'),
                          ),
                          TextButton.icon(
                            onPressed: _busy ? null : () => _deleteTemplate(t),
                            style: TextButton.styleFrom(
                              foregroundColor: AppColors.danger,
                            ),
                            icon: const Icon(Icons.delete_outline, size: 18),
                            label: const Text('Delete'),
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

  String _configSummary(Map<String, dynamic> config) {
    final parts = <String>[
      if (config['showAttendance'] != false) 'attendance',
      if (config['showPosition'] == true) 'position',
      if (config['showFees'] == true) 'fees',
    ];
    return parts.isEmpty ? 'results only' : parts.join(', ');
  }

  Widget _remarksTab(_SetupData d) {
    final canWrite = d.role?.canWriteRemarks ?? false;
    final role = d.role;
    final q = _query.trim().toLowerCase();
    final remarks = d.remarks.where((r) {
      if (q.isEmpty) return true;
      return r.text.toLowerCase().contains(q) ||
          r.tags.join(' ').toLowerCase().contains(q) ||
          r.subjectId.toLowerCase().contains(q);
    }).toList();

    bool canChange(ReportCardRemark r) =>
        canWrite &&
        ((role?.isSchoolLeader ?? false) ||
            (d.userId.isNotEmpty && r.authorId == d.userId));

    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Row(
          children: [
            Expanded(
              child: SvSearchField(
                controller: _search,
                hint: 'Find a remark or tag',
                onChanged: (v) => setState(() => _query = v),
              ),
            ),
            if (canWrite) ...[
              const SizedBox(width: 8),
              IconButton.filledTonal(
                tooltip: 'Add a remark',
                onPressed: _busy ? null : () => _editRemark(d),
                icon: const Icon(Icons.add),
              ),
            ],
          ],
        ),
        const SizedBox(height: 8),
        Text(
          canWrite
              ? 'Reusable sentences, filterable by subject, term and level. '
                    'You may edit your own; leaders may edit any.'
              : 'Reusable sentences written by the school team.',
          style: TextStyle(color: AppColors.muted, fontSize: 12),
        ),
        const SizedBox(height: 8),
        if (remarks.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 18),
            child: Text(
              'No remarks match. Add one so the next report card is quicker to '
              'write.',
              textAlign: TextAlign.center,
            ),
          )
        else
          for (final r in remarks)
            Card(
              margin: const EdgeInsets.symmetric(vertical: 4),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(12, 10, 12, 6),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(r.text),
                    const SizedBox(height: 4),
                    Text(
                      [
                        if (r.subjectId.isNotEmpty) r.subjectId,
                        if (r.term.isNotEmpty) r.term,
                        if (r.level.isNotEmpty) r.level,
                        if (r.tags.isNotEmpty) r.tags.join(', '),
                        if (r.authorName.isNotEmpty) r.authorName,
                      ].join(' · '),
                      style: TextStyle(color: AppColors.muted, fontSize: 12),
                    ),
                    if (canChange(r))
                      Wrap(
                        spacing: 4,
                        alignment: WrapAlignment.end,
                        children: [
                          TextButton.icon(
                            onPressed: _busy ? null : () => _editRemark(d, r),
                            icon: const Icon(Icons.edit_outlined, size: 18),
                            label: const Text('Edit'),
                          ),
                          TextButton.icon(
                            onPressed: _busy ? null : () => _deleteRemark(r),
                            style: TextButton.styleFrom(
                              foregroundColor: AppColors.danger,
                            ),
                            icon: const Icon(Icons.delete_outline, size: 18),
                            label: const Text('Delete'),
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
}
