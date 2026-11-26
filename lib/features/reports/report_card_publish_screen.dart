import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/models/school_term.dart';
import '../../core/models/student.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'records_models.dart';
import 'records_repository.dart';
import 'records_widgets.dart';

/// Publish report cards: a deliberate release step that freezes one card per
/// pupil and term, re-publishes as a new version, and exports a class batch.
class ReportCardPublishScreen extends StatefulWidget {
  const ReportCardPublishScreen({
    super.key,
    this.client,
    this.repository,
    this.role,
  });

  final ApiClient? client;
  final RecordsRepository? repository;
  final AppRole? role;

  @override
  State<ReportCardPublishScreen> createState() =>
      _ReportCardPublishScreenState();
}

typedef _PublishData = ({
  AppRole? role,
  List<ClassRoom> classes,
  List<Student> students,
  List<ReportCardTemplate> templates,
  List<PublishedReportCard> cards,
  List<StaleReportCard> stale,
  SchoolTerm term,
});

class _ReportCardPublishScreenState extends State<ReportCardPublishScreen> {
  late final RecordsRepository _repo =
      widget.repository ?? RecordsRepository(client: widget.client);
  late Future<_PublishData> _data = _load();
  bool _busy = false;

  String _classId = '';
  String _studentId = '';
  String _templateId = '';
  final TextEditingController _term = TextEditingController();
  bool _seededTerm = false;

  bool get _online =>
      widget.repository != null ||
      widget.client != null ||
      ApiClient.isConfigured;

  Future<_PublishData> _load() async {
    if (!_online) {
      return (
        role: widget.role,
        classes: const <ClassRoom>[],
        students: const <Student>[],
        templates: const <ReportCardTemplate>[],
        cards: const <PublishedReportCard>[],
        stale: const <StaleReportCard>[],
        term: SchoolTerm.fallback,
      );
    }
    final me = widget.role == null
        ? await AuthRepository().currentUser()
        : null;
    final role = widget.role ?? me?.role;
    final results = await Future.wait<Object>([
      _repo.classes(),
      _repo.students(),
      _repo.templates(),
      _repo.publishedCards(),
      _repo.staleCards(),
      _repo.term(),
    ]);
    final term = results[5] as SchoolTerm;
    if (!_seededTerm) {
      _term.text = term.label;
      _seededTerm = true;
    }
    final classes = results[0] as List<ClassRoom>;
    final teacherClass = role == AppRole.teacher ? me?.classId : null;
    return (
      role: role,
      classes: teacherClass == null
          ? classes
          : classes.where((c) => c.id == teacherClass).toList(),
      students: results[1] as List<Student>,
      templates: results[2] as List<ReportCardTemplate>,
      cards: results[3] as List<PublishedReportCard>,
      stale: results[4] as List<StaleReportCard>,
      term: term,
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

  Future<void> _publish() async {
    if (_studentId.isEmpty) {
      _snack('Choose a student first.', error: true);
      return;
    }
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final card = await _repo.publishCard(
        studentId: _studentId,
        term: _term.text.trim(),
        templateId: _templateId,
      );
      _snack(
        'Published ${card.studentName} · ${card.termLabel} v${card.version}',
      );
      _reload();
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _downloadPreview(_PublishData d) async {
    if (_studentId.isEmpty) {
      _snack('Choose a student first.', error: true);
      return;
    }
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final bytes = await _repo.previewCardPdf(
        studentId: _studentId,
        term: _term.text.trim(),
        templateId: _templateId,
      );
      final name =
          d.students.where((s) => s.id == _studentId).firstOrNull?.fullName ??
          'Student';
      if (!mounted) return;
      await recordsShare(
        context,
        bytes,
        recordsFileName('$name preview report card'),
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _downloadCard(PublishedReportCard card) async {
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final bytes = await _repo.cardPdf(card.id);
      if (!mounted) return;
      await recordsShare(
        context,
        bytes,
        recordsFileName('${card.studentName} report card ${card.term}'),
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _downloadBatch(_PublishData d) async {
    if (_classId.isEmpty) {
      _snack('Choose a class first.', error: true);
      return;
    }
    if (_busy) return;
    setState(() => _busy = true);
    try {
      final bytes = await _repo.batchCardZip(
        classId: _classId,
        term: _term.text.trim(),
        templateId: _templateId,
      );
      if (!mounted) return;
      await recordsShare(
        context,
        bytes,
        'report cards $_classId.zip',
        mime: 'application/zip',
      );
    } catch (e) {
      _snack(_failure(e), error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  void dispose() {
    _term.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Report Card Publishing',
        subtitle: 'Freeze, version & export class cards',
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
              what: 'Report card publishing',
              why:
                  'Publishing freezes an official card on the school server '
                  'and is never queued offline.',
            )
          : FutureBuilder<_PublishData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return RecordsErrorNote(error: snap.error, onRetry: _reload);
                }
                final d = snap.data!;
                if (!(d.role?.canPublishReportCards ?? false)) {
                  return const RecordsEmptyNote(
                    icon: Icons.lock_outline,
                    text:
                        'Publishing is a school-leader decision. Your role can '
                        'read published cards but not release new ones.',
                  );
                }
                return DefaultTabController(
                  length: 2,
                  child: Column(
                    children: [
                      const TabBar(
                        tabs: [
                          Tab(text: 'Publish'),
                          Tab(text: 'Published'),
                        ],
                      ),
                      Expanded(
                        child: TabBarView(
                          children: [_publishTab(d), _publishedTab(d)],
                        ),
                      ),
                    ],
                  ),
                );
              },
            ),
    );
  }

  Widget _staleBanner(List<StaleReportCard> stale) {
    return Card(
      margin: EdgeInsets.zero,
      color: AppColors.warningBg,
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(Icons.warning_amber_rounded, color: AppColors.warning),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(
                    '${stale.length} published card${stale.length == 1 ? '' : 's'} out of date',
                    style: const TextStyle(fontWeight: FontWeight.w800),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 4),
            Text(
              'Marks changed after these cards were published. Choose one, then Publish again to create a corrected version.',
              style: TextStyle(fontSize: 12, color: AppColors.body),
            ),
            for (final s in stale.take(5))
              ListTile(
                dense: true,
                contentPadding: EdgeInsets.zero,
                title: Text(s.studentName),
                subtitle: Text(s.termLabel),
                trailing: TextButton(
                  onPressed: () => setState(() {
                    _classId = '';
                    _studentId = s.studentId;
                    _term.text = s.termLabel;
                  }),
                  child: const Text('Use'),
                ),
              ),
            if (stale.length > 5)
              Text(
                '…and ${stale.length - 5} more.',
                style: TextStyle(fontSize: 12, color: AppColors.muted),
              ),
          ],
        ),
      ),
    );
  }

  Widget _publishTab(_PublishData d) {
    final students = _classId.isEmpty
        ? d.students
        : d.students.where((s) => s.classId == _classId).toList();
    final templates = d.templates.where((t) => t.active).toList();
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        if (d.stale.isNotEmpty) ...[
          _staleBanner(d.stale),
          const SizedBox(height: 10),
        ],
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  'Publish a report card',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
                ),
                const SizedBox(height: 4),
                Text(
                  'Publishing freezes the card. Correcting marks later and '
                  'publishing again creates version 2; version 1 stays '
                  'downloadable exactly as it was handed out.',
                  style: TextStyle(color: AppColors.muted, fontSize: 12),
                ),
                const SizedBox(height: 12),
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _classId.isEmpty ? null : _classId,
                  decoration: const InputDecoration(labelText: 'Class'),
                  hint: const Text('Choose a class'),
                  items: [
                    for (final c in d.classes)
                      DropdownMenuItem(
                        value: c.id,
                        child: Text('${c.displayName} · ${c.id}'),
                      ),
                  ],
                  onChanged: (v) => setState(() {
                    _classId = v ?? '';
                    _studentId = '';
                  }),
                ),
                const SizedBox(height: 10),
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _studentId.isEmpty ? null : _studentId,
                  decoration: const InputDecoration(labelText: 'Student'),
                  hint: Text(
                    students.isEmpty
                        ? 'No students in this class'
                        : 'Choose a student',
                  ),
                  items: [
                    for (final s in students)
                      DropdownMenuItem(value: s.id, child: Text(s.fullName)),
                  ],
                  onChanged: (v) => setState(() => _studentId = v ?? ''),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: _term,
                  decoration: const InputDecoration(
                    labelText: 'Term',
                    helperText: 'Empty uses the current term',
                  ),
                ),
                if (templates.isNotEmpty) ...[
                  const SizedBox(height: 10),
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
                ],
                const SizedBox(height: 12),
                Wrap(
                  spacing: 8,
                  runSpacing: 8,
                  children: [
                    FilledButton.icon(
                      onPressed: _busy ? null : _publish,
                      icon: const Icon(Icons.publish, size: 18),
                      label: const Text('Publish'),
                    ),
                    OutlinedButton.icon(
                      onPressed: _busy ? null : () => _downloadPreview(d),
                      icon: const Icon(Icons.picture_as_pdf_outlined, size: 18),
                      label: const Text('Preview PDF'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        const Text(
          'Release checklist',
          style: TextStyle(fontWeight: FontWeight.w800, fontSize: 15),
        ),
        const SizedBox(height: 6),
        Card(
          margin: EdgeInsets.zero,
          child: Padding(
            padding: const EdgeInsets.all(12),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: const [
                _CheckLine(
                  icon: Icons.visibility_outlined,
                  text: 'Preview a card — a preview writes nothing.',
                ),
                _CheckLine(
                  icon: Icons.push_pin_outlined,
                  text: 'Publish the card the family will receive.',
                ),
                _CheckLine(
                  icon: Icons.folder_zip_outlined,
                  text:
                      'Export the class batch after every pupil is published: '
                      'unpublished live marks are never exported.',
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }

  Widget _publishedTab(_PublishData d) {
    final cards =
        (_classId.isEmpty
                ? d.cards
                : d.cards.where((c) => c.classId == _classId).toList())
            .toList()
          ..sort((a, b) {
            final byDate = b.publishedAt.compareTo(a.publishedAt);
            return byDate != 0 ? byDate : b.id.compareTo(a.id);
          });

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
                  'Class batch export',
                  style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
                ),
                const SizedBox(height: 4),
                Text(
                  'Downloads the latest published card for every pupil in the '
                  'chosen class as a ZIP. Cards must be published first.',
                  style: TextStyle(color: AppColors.muted, fontSize: 12),
                ),
                const SizedBox(height: 10),
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: _classId.isEmpty ? null : _classId,
                  decoration: const InputDecoration(labelText: 'Class'),
                  hint: const Text('All classes'),
                  items: [
                    for (final c in d.classes)
                      DropdownMenuItem(
                        value: c.id,
                        child: Text('${c.displayName} · ${c.id}'),
                      ),
                  ],
                  onChanged: (v) => setState(() {
                    _classId = v ?? '';
                    _studentId = '';
                  }),
                ),
                const SizedBox(height: 10),
                FilledButton.tonalIcon(
                  onPressed: _busy ? null : () => _downloadBatch(d),
                  icon: const Icon(Icons.folder_zip_outlined, size: 18),
                  label: const Text('Download class ZIP'),
                ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 16),
        Row(
          children: [
            const Expanded(
              child: Text(
                'Published cards',
                style: TextStyle(fontWeight: FontWeight.w800, fontSize: 15),
              ),
            ),
            Text(
              '${cards.length}',
              style: TextStyle(color: AppColors.muted, fontSize: 12),
            ),
          ],
        ),
        const SizedBox(height: 6),
        if (cards.isEmpty)
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 18),
            child: Text(
              'Nothing published yet. Publish a card to make it available for '
              'download and for the class batch.',
              textAlign: TextAlign.center,
            ),
          )
        else
          for (final card in cards)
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
                            card.studentName,
                            style: const TextStyle(fontWeight: FontWeight.w700),
                          ),
                        ),
                        RecordsBadge(
                          label: 'v${card.version}',
                          color: AppColors.brand,
                          icon: Icons.history,
                        ),
                      ],
                    ),
                    Text(
                      '${card.classId} · ${card.termLabel}',
                      style: TextStyle(color: AppColors.muted, fontSize: 12),
                    ),
                    Text(
                      '${card.publishedBy} · ${card.publishedAt} · ${card.id}',
                      style: TextStyle(color: AppColors.muted, fontSize: 11),
                      overflow: TextOverflow.ellipsis,
                    ),
                    Align(
                      alignment: Alignment.centerRight,
                      child: TextButton.icon(
                        onPressed: _busy ? null : () => _downloadCard(card),
                        icon: const Icon(
                          Icons.picture_as_pdf_outlined,
                          size: 18,
                        ),
                        label: const Text('PDF'),
                      ),
                    ),
                  ],
                ),
              ),
            ),
      ],
    );
  }
}

class _CheckLine extends StatelessWidget {
  const _CheckLine({required this.icon, required this.text});

  final IconData icon;
  final String text;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 4),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Icon(icon, size: 18, color: AppColors.brand),
        const SizedBox(width: 8),
        Expanded(child: Text(text)),
      ],
    ),
  );
}
