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

/// Independent report cards: paste a marks sheet, preview the cards, download a
/// PDF. No pupil is enrolled and no card is published — the generator is a
/// pure CSV → PDF path for a school that has not imported its roster yet.
class IndependentReportScreen extends StatefulWidget {
  const IndependentReportScreen({
    super.key,
    this.client,
    this.repository,
    this.role,
  });

  final ApiClient? client;
  final RecordsRepository? repository;
  final AppRole? role;

  @override
  State<IndependentReportScreen> createState() =>
      _IndependentReportScreenState();
}

typedef _IndependentData = ({
  AppRole? role,
  List<ReportCardTemplate> templates,
  SchoolTerm term,
});

class _IndependentReportScreenState extends State<IndependentReportScreen> {
  late final RecordsRepository _repo =
      widget.repository ?? RecordsRepository(client: widget.client);
  late Future<_IndependentData> _data = _load();
  final TextEditingController _csv = TextEditingController();
  String _templateId = '';
  bool _busy = false;
  IndependentReportPreview? _preview;

  static const _sample =
      'student,class,subject,score,total\n'
      'Ama Mensah,JHS1A,Mathematics,82,100\n'
      'Ama Mensah,JHS1A,English,74,100\n'
      'Kofi Boateng,JHS1A,Mathematics,65,100';

  bool get _online =>
      widget.repository != null ||
      widget.client != null ||
      ApiClient.isConfigured;

  Future<_IndependentData> _load() async {
    if (!_online) {
      return (
        role: widget.role,
        templates: const <ReportCardTemplate>[],
        term: SchoolTerm.fallback,
      );
    }
    final me = widget.role == null
        ? await AuthRepository().currentUser()
        : null;
    final results = await Future.wait<Object>([
      _repo.templates(),
      _repo.term(),
    ]);
    return (
      role: widget.role ?? me?.role,
      templates: results[0] as List<ReportCardTemplate>,
      term: results[1] as SchoolTerm,
    );
  }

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

  Future<void> _previewCards() async {
    if (_csv.text.trim().isEmpty) {
      _snack('Paste a CSV with a header row first.', error: true);
      return;
    }
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final preview = await _repo.independentPreview(
        _csv.text,
        templateId: _templateId,
      );
      setState(() => _preview = preview);
      _snack(
        '${preview.count} report card${preview.count == 1 ? '' : 's'} ready',
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _download() async {
    if (_csv.text.trim().isEmpty) {
      _snack('Paste a CSV with a header row first.', error: true);
      return;
    }
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final bytes = await _repo.independentPdf(
        _csv.text,
        templateId: _templateId,
      );
      if (!mounted) return;
      await recordsShare(context, bytes, 'independent-report-cards.pdf');
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  void dispose() {
    _csv.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'CSV Report Cards',
        subtitle: 'Turn a marks sheet into PDFs',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _busy || !_online
                ? null
                : () => setState(() => _data = _load()),
          ),
        ],
      ),
      body: !_online
          ? const RecordsServerNote(
              what: 'CSV report cards',
              why:
                  'The PDF is rendered by the server from the sheet you paste, '
                  'so no pupil record is ever created on this device.',
            )
          : FutureBuilder<_IndependentData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return RecordsErrorNote(
                    error: snap.error,
                    onRetry: () => setState(() => _data = _load()),
                  );
                }
                final d = snap.data!;
                if (!(d.role?.canUseIndependentReports ?? true)) {
                  return const RecordsEmptyNote(
                    icon: Icons.lock_outline,
                    text:
                        'Report cards are available to school and teaching '
                        'staff only.',
                  );
                }
                return _body(d);
              },
            ),
    );
  }

  Widget _body(_IndependentData d) {
    final templates = d.templates.where((t) => t.active).toList();
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Paste a marks sheet',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
                ),
                const SizedBox(height: 4),
                Text(
                  'Two shapes are accepted: one row per subject '
                  '(student,class,subject,score,total) or one column per subject '
                  '(student,class,mathematics,english,…). A blank cell is no '
                  'result, never a zero. Nothing is enrolled or published.',
                  style: TextStyle(color: AppColors.muted, fontSize: 12),
                ),
                const SizedBox(height: 10),
                if (templates.isNotEmpty)
                  DropdownButtonFormField<String>(
                    isExpanded: true,
                    initialValue: _templateId.isEmpty ? null : _templateId,
                    decoration: const InputDecoration(labelText: 'Template'),
                    hint: const Text('Default active template'),
                    items: [
                      for (final t in templates)
                        DropdownMenuItem(
                          value: t.id,
                          child: Text('${t.name} · ${t.layoutLabel}'),
                        ),
                    ],
                    onChanged: (v) => setState(() => _templateId = v ?? ''),
                  ),
                const SizedBox(height: 10),
                TextField(
                  controller: _csv,
                  minLines: 6,
                  maxLines: 12,
                  style: const TextStyle(fontFamily: 'monospace', fontSize: 12),
                  decoration: const InputDecoration(
                    labelText: 'CSV',
                    alignLabelWithHint: true,
                    hintText: 'student,class,subject,score,total',
                  ),
                ),
                const SizedBox(height: 8),
                Align(
                  alignment: Alignment.centerLeft,
                  child: TextButton.icon(
                    onPressed: _busy
                        ? null
                        : () => setState(() {
                            _csv.text = _sample;
                            _preview = null;
                          }),
                    icon: const Icon(Icons.playlist_add, size: 18),
                    label: const Text('Use a sample sheet'),
                  ),
                ),
                const SizedBox(height: 4),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    FilledButton.icon(
                      onPressed: _busy ? null : _previewCards,
                      icon: const Icon(Icons.visibility_outlined, size: 18),
                      label: const Text('Preview'),
                    ),
                    OutlinedButton.icon(
                      onPressed: _busy ? null : _download,
                      icon: const Icon(Icons.picture_as_pdf_outlined, size: 18),
                      label: const Text('Download PDF'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
        if (_preview != null) ...[
          const SizedBox(height: 16),
          Row(
            children: [
              const Expanded(
                child: Text(
                  'Cards in this sheet',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 15),
                ),
              ),
              Text(
                '${_preview!.count}',
                style: TextStyle(color: AppColors.muted, fontSize: 12),
              ),
            ],
          ),
          const SizedBox(height: 6),
          for (final card in _preview!.students)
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
                            card.studentName,
                            style: const TextStyle(fontWeight: FontWeight.w700),
                          ),
                        ),
                        Text(
                          '${recordsAverage(card.overallAverage)} · '
                          '${card.overallGrade}',
                          style: const TextStyle(fontWeight: FontWeight.w700),
                        ),
                      ],
                    ),
                    Text(
                      '${card.classId} · ${card.term.isEmpty ? d.term.label : card.term}',
                      style: TextStyle(color: AppColors.muted, fontSize: 12),
                    ),
                    const SizedBox(height: 4),
                    for (final s in card.subjects)
                      Padding(
                        padding: const EdgeInsets.symmetric(vertical: 1),
                        child: Row(
                          children: [
                            Expanded(child: Text(s.subjectName)),
                            Text(
                              '${recordsAverage(s.average)}  ${s.grade}',
                              style: const TextStyle(
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ],
                        ),
                      ),
                  ],
                ),
              ),
            ),
        ],
      ],
    );
  }
}
