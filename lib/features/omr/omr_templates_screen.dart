import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/omr.dart';
import '../../core/models/role.dart';
import '../../core/platform/file_share.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'omr_repository.dart';

/// The shared bubble-sheet layouts (EduMetrics parity, Phase 6d).
///
/// A layout is a printed document: the server draws the A4 sheet from it and
/// the detector samples the same coordinates, so a template is owned by the
/// school's leaders rather than by one teacher. Retiring a layout archives it —
/// sheets already printed keep their meaning.
class OmrTemplatesScreen extends StatefulWidget {
  const OmrTemplatesScreen({super.key, this.client, this.role});

  final ApiClient? client;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;

  @override
  State<OmrTemplatesScreen> createState() => _OmrTemplatesScreenState();
}

class _OmrTemplatesScreenState extends State<OmrTemplatesScreen> {
  AppRole _sessionRole = AppRole.staff;

  late final OmrRepository _repo = OmrRepository(client: widget.client);

  List<OmrTemplate> _templates = const [];
  bool _loading = true;
  Object? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canManage => _role.canManageOmrTemplates;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
    if (_online) _load();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() => _sessionRole = user.role);
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final templates = await _repo.templates();
      if (!mounted) return;
      setState(() {
        _templates = templates;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e;
        _loading = false;
      });
    }
  }

  Future<void> _edit([OmrTemplate? template]) async {
    final saved = await showDialog<bool>(
      context: context,
      builder: (_) => _TemplateDialog(repo: _repo, initial: template),
    );
    if (saved == true && mounted) await _load();
  }

  Future<void> _print(OmrTemplate template) async {
    try {
      final bytes = await _repo.sheetBytes(template.id);
      await saveAndShareFile(
        bytes,
        'omr-sheet-${template.id}.pdf',
        'application/pdf',
      );
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            e is ApiException ? e.message : 'Could not build the sheet.',
          ),
        ),
      );
    }
  }

  Future<void> _retire(OmrTemplate template) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('Retire “${template.name}”?'),
        content: const Text(
          'Sheets already printed from it stay readable, and the name is '
          'freed for a replacement.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: const Text('Retire'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    try {
      await _repo.deactivateTemplate(template.id);
      if (mounted) await _load();
    } catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            e is ApiException ? e.message : 'Could not retire the template.',
          ),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Sheet templates',
        subtitle: 'Shared printable layouts',
        actions: [
          if (_online && _canManage)
            IconButton(
              tooltip: 'New template',
              icon: const Icon(Icons.add, color: Colors.white),
              onPressed: () => _edit(),
            ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Templates live on the school server',
              message: 'Printing and scanning both use the shared layout.',
            )
          : _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null
          ? SvErrorState(
              message: _error is ApiException
                  ? (_error as ApiException).message
                  : 'Could not load the templates.',
              onRetry: _load,
            )
          : _templates.isEmpty
          ? const SvEmptyState(
              icon: Icons.dashboard_customize_outlined,
              title: 'No templates yet',
              message:
                  'A template fixes the bubble grid the '
                  'detector reads and the PDF prints.',
            )
          : ListView.separated(
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
              itemCount: _templates.length,
              separatorBuilder: (_, _) => const SizedBox(height: 10),
              itemBuilder: (context, i) {
                final t = _templates[i];
                return Card(
                  child: ListTile(
                    title: Text(
                      t.name,
                      style: const TextStyle(fontWeight: FontWeight.w700),
                    ),
                    subtitle: Text(
                      [
                        t.grid.summary,
                        if (t.description.isNotEmpty) t.description,
                        if (!t.active) 'Retired',
                      ].join(' · '),
                    ),
                    trailing: _canManage
                        ? PopupMenuButton<String>(
                            onSelected: (action) {
                              if (action == 'print') _print(t);
                              if (action == 'edit') _edit(t);
                              if (action == 'retire') _retire(t);
                            },
                            itemBuilder: (_) => [
                              const PopupMenuItem(
                                value: 'print',
                                child: Text('Print sheet'),
                              ),
                              const PopupMenuItem(
                                value: 'edit',
                                child: Text('Edit'),
                              ),
                              if (t.active)
                                const PopupMenuItem(
                                  value: 'retire',
                                  child: Text('Retire'),
                                ),
                            ],
                          )
                        : IconButton(
                            tooltip: 'Print sheet',
                            icon: const Icon(Icons.print_outlined),
                            onPressed: () => _print(t),
                          ),
                  ),
                );
              },
            ),
    );
  }
}

/// Creates or edits a layout. The grid's origin and steps stay fixed: they are
/// the sheet the server prints, and letting a form nudge them would print
/// bubbles the detector does not sample.
class _TemplateDialog extends StatefulWidget {
  const _TemplateDialog({required this.repo, required this.initial});

  final OmrRepository repo;
  final OmrTemplate? initial;

  @override
  State<_TemplateDialog> createState() => _TemplateDialogState();
}

class _TemplateDialogState extends State<_TemplateDialog> {
  late final _name = TextEditingController(text: widget.initial?.name ?? '');
  late final _description = TextEditingController(
    text: widget.initial?.description ?? '',
  );
  late final _rows = TextEditingController(
    text: (widget.initial?.grid.rows ?? 50).toString(),
  );
  late final _cols = TextEditingController(
    text: (widget.initial?.grid.cols ?? 5).toString(),
  );
  late final _radius = TextEditingController(
    text: (widget.initial?.grid.bubbleRadiusPx ?? 12).toString(),
  );
  bool _saving = false;
  String? _error;

  @override
  void dispose() {
    _name.dispose();
    _description.dispose();
    _rows.dispose();
    _cols.dispose();
    _radius.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final rows = int.tryParse(_rows.text.trim()) ?? 0;
    final cols = int.tryParse(_cols.text.trim()) ?? 0;
    final radius = int.tryParse(_radius.text.trim()) ?? 0;
    if (_name.text.trim().isEmpty ||
        rows < 1 ||
        rows > 200 ||
        cols < 2 ||
        cols > 6 ||
        radius < 3 ||
        radius > 40) {
      setState(
        () => _error =
            'Name, 1–200 questions, 2–6 options and a '
            'bubble radius of 3–40 px are required.',
      );
      return;
    }
    final base = widget.initial?.grid ?? const OmrGrid();
    final grid = OmrGrid(
      rows: rows,
      cols: cols,
      bubbleRadiusPx: radius,
      startX: base.startX,
      startY: base.startY,
      stepX: base.stepX,
      stepY: base.stepY,
      options: [for (var i = 0; i < cols; i++) String.fromCharCode(65 + i)],
    );
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await widget.repo.saveTemplate(
        id: widget.initial?.id ?? '',
        name: _name.text.trim(),
        description: _description.text.trim(),
        grid: grid,
        idBox: widget.initial?.idBox ?? const OmrIDBox(),
      );
      if (!mounted) return;
      Navigator.of(context).pop(true);
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _saving = false;
        _error = e is ApiException ? e.message : 'Could not save the template.';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.initial == null ? 'New template' : 'Edit template'),
      content: SizedBox(
        width: 400,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              TextField(
                controller: _name,
                decoration: const InputDecoration(labelText: 'Name'),
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _description,
                decoration: const InputDecoration(labelText: 'Description'),
              ),
              const SizedBox(height: 12),
              Row(
                children: [
                  Expanded(
                    child: TextField(
                      controller: _rows,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: 'Questions'),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: TextField(
                      controller: _cols,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: 'Options'),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: TextField(
                      controller: _radius,
                      keyboardType: TextInputType.number,
                      decoration: const InputDecoration(labelText: 'Bubble px'),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              const Text(
                'The sheet is A4 at 200 DPI. The grid origin and spacing are '
                'fixed so the printed circles and the detector agree.',
                style: TextStyle(fontSize: 12),
              ),
              if (_error != null) ...[
                const SizedBox(height: 12),
                Text(
                  _error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: _saving ? null : () => Navigator.of(context).pop(false),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: _saving ? null : _save,
          child: const Text('Save'),
        ),
      ],
    );
  }
}
