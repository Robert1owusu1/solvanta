import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/school_term.dart';
import '../../core/models/structure.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'structure_repository.dart';

/// Academic years: the school's year list, which one is current, and rollover.
///
/// Server-only by design (never the offline outbox): two devices creating a
/// year at once would otherwise produce two "current" years.
class AcademicYearsScreen extends StatefulWidget {
  const AcademicYearsScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<AcademicYearsScreen> createState() => _AcademicYearsScreenState();
}

class _AcademicYearsScreenState extends State<AcademicYearsScreen> {
  late final StructureRepository _repo = StructureRepository(
    client: widget.client,
  );
  late Future<List<AcademicYear>> _years = _load();
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  Future<List<AcademicYear>> _load() async =>
      _online ? _repo.academicYears() : const <AcademicYear>[];

  void _reload() => setState(() => _years = _load());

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
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Academic Years',
        subtitle: 'Year dates, current year & rollover',
        actions: [
          IconButton(
            tooltip: 'Add academic year',
            icon: const Icon(Icons.add),
            onPressed: _busy ? null : _add,
          ),
        ],
      ),
      body: !_online
          ? const _OfflineNote(
              what: 'Academic years',
              why:
                  'A school year is shared by every device and is never '
                  'queued offline.',
            )
          : FutureBuilder<List<AcademicYear>>(
              future: _years,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return _ErrorNote(error: snap.error, onRetry: _reload);
                }
                final years = snap.data ?? const <AcademicYear>[];
                if (years.isEmpty) {
                  return const _EmptyNote(
                    text:
                        'No academic years yet. Add the year the school is '
                        'running, then use Rollover when it ends.',
                  );
                }
                return ListView(
                  padding: const EdgeInsets.all(12),
                  children: [for (final y in years) _yearCard(context, y)],
                );
              },
            ),
    );
  }

  Widget _yearCard(BuildContext context, AcademicYear y) {
    final termCount = y.terms.length;
    return Card(
      margin: const EdgeInsets.symmetric(vertical: 5),
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    y.name,
                    style: const TextStyle(
                      fontSize: 16,
                      fontWeight: FontWeight.w700,
                    ),
                  ),
                ),
                if (y.current)
                  const Chip(
                    label: Text('Current'),
                    visualDensity: VisualDensity.compact,
                  ),
              ],
            ),
            const SizedBox(height: 4),
            Text(
              [
                if (y.startDate.isNotEmpty || y.endDate.isNotEmpty)
                  '${y.startDate.isEmpty ? '?' : y.startDate} → '
                      '${y.endDate.isEmpty ? '?' : y.endDate}',
                '$termCount ${termCount == 1 ? 'term' : 'terms'}',
              ].join(' · '),
              style: Theme.of(context).textTheme.bodySmall,
            ),
            if (termCount > 0) ...[
              const SizedBox(height: 8),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  for (final t in y.terms)
                    Chip(
                      label: Text('${t.name} · ${t.start}'),
                      visualDensity: VisualDensity.compact,
                    ),
                ],
              ),
            ],
            const SizedBox(height: 8),
            Wrap(
              alignment: WrapAlignment.end,
              spacing: 8,
              children: [
                if (!y.current)
                  TextButton.icon(
                    onPressed: _busy ? null : () => _activate(y),
                    icon: const Icon(Icons.check_circle_outline, size: 18),
                    label: const Text('Make current'),
                  ),
                TextButton.icon(
                  onPressed: _busy ? null : () => _rollover(y),
                  icon: const Icon(Icons.forward, size: 18),
                  label: const Text('Rollover'),
                ),
                TextButton.icon(
                  onPressed: _busy ? null : () => _edit(y),
                  icon: const Icon(Icons.edit_outlined, size: 18),
                  label: const Text('Edit'),
                ),
                IconButton(
                  tooltip: 'Delete',
                  onPressed: _busy ? null : () => _delete(y),
                  icon: const Icon(Icons.delete_outline, size: 20),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _activate(AcademicYear y) =>
      _run(() => _repo.activateAcademicYear(y.id), '${y.name} is now current');

  Future<void> _delete(AcademicYear y) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text('Delete ${y.name}?'),
        content: const Text(
          'The year is removed from the school. A current year, or one with '
          'staff allocations, cannot be deleted.',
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
    await _run(() => _repo.deleteAcademicYear(y.id), '${y.name} deleted');
  }

  Future<void> _add() => _yearDialog();

  Future<void> _edit(AcademicYear y) => _yearDialog(year: y);

  Future<void> _rollover(AcademicYear y) async {
    final nextName = _nextYearName(y.name);
    final start = _shiftDate(y.startDate);
    final end = _shiftDate(y.endDate);
    final terms = [
      for (final t in y.terms)
        SchoolTerm(
          year: nextName,
          name: t.name,
          start: _shiftDate(t.start),
          end: _shiftDate(t.end),
        ),
    ];
    final edited = await _yearDialog(
      title: 'Roll over ${y.name}',
      initial: AcademicYear(
        id: '',
        name: nextName,
        startDate: start,
        endDate: end,
        current: false,
        terms: terms,
      ),
      rollover: true,
      sourceId: y.id,
    );
    if (edited != null) _reload();
  }

  Future<AcademicYear?> _yearDialog({
    AcademicYear? year,
    String? title,
    AcademicYear? initial,
    bool rollover = false,
    String? sourceId,
  }) async {
    final seed = initial ?? year;
    final name = TextEditingController(text: seed?.name ?? '');
    final start = TextEditingController(text: seed?.startDate ?? '');
    final end = TextEditingController(text: seed?.endDate ?? '');
    final termNames = [
      for (var i = 0; i < 3; i++)
        TextEditingController(
          text: (seed != null && seed.terms.length > i)
              ? seed.terms[i].name
              : 'Term ${i + 1}',
        ),
    ];
    final termStarts = [
      for (var i = 0; i < 3; i++)
        TextEditingController(
          text: (seed != null && seed.terms.length > i)
              ? seed.terms[i].start
              : '',
        ),
    ];
    final termEnds = [
      for (var i = 0; i < 3; i++)
        TextEditingController(
          text: (seed != null && seed.terms.length > i)
              ? seed.terms[i].end
              : '',
        ),
    ];
    var copyConfig = true;
    var activate = rollover;
    String? error;

    final result = await showDialog<AcademicYear>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDialog) => AlertDialog(
          title: Text(
            title ?? (year == null ? 'Add academic year' : 'Edit year'),
          ),
          content: SizedBox(
            width: 460,
            child: SingleChildScrollView(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  TextField(
                    controller: name,
                    decoration: const InputDecoration(
                      labelText: 'Name (e.g. 2027/2028)',
                    ),
                  ),
                  const SizedBox(height: 10),
                  _dateField(ctx, start, 'Start date'),
                  const SizedBox(height: 10),
                  _dateField(ctx, end, 'End date'),
                  const SizedBox(height: 16),
                  const Align(
                    alignment: Alignment.centerLeft,
                    child: Text(
                      'Terms',
                      style: TextStyle(fontWeight: FontWeight.w700),
                    ),
                  ),
                  const SizedBox(height: 6),
                  for (var i = 0; i < 3; i++) ...[
                    Row(
                      children: [
                        SizedBox(
                          width: 90,
                          child: TextField(
                            controller: termNames[i],
                            decoration: const InputDecoration(
                              labelText: 'Name',
                            ),
                          ),
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: _dateField(ctx, termStarts[i], 'Starts'),
                        ),
                        const SizedBox(width: 8),
                        Expanded(child: _dateField(ctx, termEnds[i], 'Ends')),
                      ],
                    ),
                    const SizedBox(height: 8),
                  ],
                  const Align(
                    alignment: Alignment.centerLeft,
                    child: Text(
                      'Leave a term blank to add it later. Terms must sit '
                      'inside the year.',
                      style: TextStyle(fontSize: 12),
                    ),
                  ),
                  if (rollover) ...[
                    const Divider(),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      value: copyConfig,
                      onChanged: (v) => setDialog(() => copyConfig = v),
                      title: const Text('Copy class subjects & allocations'),
                      subtitle: const Text(
                        'No pupil is promoted by a rollover.',
                      ),
                    ),
                    SwitchListTile(
                      contentPadding: EdgeInsets.zero,
                      value: activate,
                      onChanged: (v) => setDialog(() => activate = v),
                      title: const Text('Make the new year current'),
                    ),
                  ],
                  if (error != null) ...[
                    const SizedBox(height: 8),
                    Align(
                      alignment: Alignment.centerLeft,
                      child: Text(
                        error!,
                        style: TextStyle(color: AppColors.danger),
                      ),
                    ),
                  ],
                ],
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                final terms = <SchoolTerm>[];
                for (var i = 0; i < 3; i++) {
                  final n = termNames[i].text.trim();
                  final s = termStarts[i].text.trim();
                  final e = termEnds[i].text.trim();
                  if (n.isEmpty && s.isEmpty && e.isEmpty) continue;
                  if (n.isEmpty || s.isEmpty || e.isEmpty) {
                    setDialog(
                      () => error =
                          'Term ${i + 1} needs a name, start and end date.',
                    );
                    return;
                  }
                  terms.add(
                    SchoolTerm(
                      year: name.text.trim(),
                      name: n,
                      start: s,
                      end: e,
                    ),
                  );
                }
                Navigator.pop(
                  ctx,
                  AcademicYear(
                    id: year?.id ?? '',
                    name: name.text.trim(),
                    startDate: start.text.trim(),
                    endDate: end.text.trim(),
                    current: year?.current ?? false,
                    terms: terms,
                  ),
                );
              },
              child: Text(rollover ? 'Roll over' : 'Save'),
            ),
          ],
        ),
      ),
    );

    if (result == null) return null;
    setState(() => _busy = true);
    try {
      if (rollover && sourceId != null) {
        await _repo.rolloverAcademicYear(sourceId, {
          'name': result.name,
          'startDate': result.startDate,
          'endDate': result.endDate,
          'terms': [for (final t in result.terms) t.toJson()],
          'copyConfig': copyConfig,
          'activate': activate,
        });
        _snack('${result.name} created. No pupils were promoted.');
      } else if (year == null) {
        await _repo.createAcademicYear(result.toJson());
        _snack('${result.name} added');
      } else {
        await _repo.updateAcademicYear(year.id, {
          'name': result.name,
          'startDate': result.startDate,
          'endDate': result.endDate,
          'terms': [for (final t in result.terms) t.toJson()],
        });
        _snack('${result.name} updated');
      }
      _reload();
      return result;
    } on ApiException catch (e) {
      _snack(
        e.isNetwork ? "Couldn't reach the school server." : e.message,
        error: true,
      );
      return null;
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _dateField(
    BuildContext context,
    TextEditingController controller,
    String label,
  ) {
    return TextField(
      controller: controller,
      decoration: InputDecoration(
        labelText: label,
        suffixIcon: IconButton(
          tooltip: 'Pick a date',
          icon: const Icon(Icons.calendar_today_outlined, size: 18),
          onPressed: () async {
            final parsed =
                DateTime.tryParse(controller.text.trim()) ?? DateTime.now();
            final picked = await showDatePicker(
              context: context,
              initialDate: parsed,
              firstDate: DateTime(2000),
              lastDate: DateTime(2100),
            );
            if (picked != null) {
              controller.text = _iso(picked);
            }
          },
        ),
      ),
    );
  }

  static String _iso(DateTime d) =>
      '${d.year.toString().padLeft(4, '0')}-'
      '${d.month.toString().padLeft(2, '0')}-'
      '${d.day.toString().padLeft(2, '0')}';

  static String _shiftDate(String value) {
    final d = DateTime.tryParse(value);
    if (d == null) return '';
    return _iso(DateTime(d.year + 1, d.month, d.day));
  }

  static String _nextYearName(String name) {
    final m = RegExp(r'(\d{4})\s*[/\-]\s*(\d{4})').firstMatch(name);
    if (m == null) return name;
    final a = int.parse(m.group(1)!) + 1;
    final b = int.parse(m.group(2)!) + 1;
    return '$a/$b';
  }
}

class _OfflineNote extends StatelessWidget {
  const _OfflineNote({required this.what, required this.why});

  final String what;
  final String why;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          const Icon(Icons.cloud_off, size: 40),
          const SizedBox(height: 12),
          Text(
            '$what needs the school server',
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 6),
          Text(why, textAlign: TextAlign.center),
        ],
      ),
    ),
  );
}

class _ErrorNote extends StatelessWidget {
  const _ErrorNote({required this.error, required this.onRetry});

  final Object? error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          const Icon(Icons.error_outline, size: 40),
          const SizedBox(height: 12),
          Text(
            error is ApiException
                ? (error as ApiException).message
                : 'Could not load this screen.',
          ),
          const SizedBox(height: 12),
          FilledButton.tonal(
            onPressed: onRetry,
            child: const Text('Try again'),
          ),
        ],
      ),
    ),
  );
}

class _EmptyNote extends StatelessWidget {
  const _EmptyNote({required this.text});

  final String text;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Text(text, textAlign: TextAlign.center),
    ),
  );
}
