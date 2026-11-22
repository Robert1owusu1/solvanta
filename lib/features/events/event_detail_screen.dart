import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/models/school_event.dart';
import '../../core/models/student.dart';
import '../../core/models/user.dart';
import '../../core/platform/file_share.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'event_builder_screen.dart';
import 'events_repository.dart';

/// One event. Staff see the roll-up and can edit or close it; a family replies
/// for each of its children, with the form answers kept per pupil.
class EventDetailScreen extends StatefulWidget {
  const EventDetailScreen({super.key, required this.eventId});

  final String eventId;

  @override
  State<EventDetailScreen> createState() => _EventDetailScreenState();
}

class _EventDetailScreenState extends State<EventDetailScreen> {
  late Future<_DetailData> _data;

  @override
  void initState() {
    super.initState();
    _data = _load();
  }

  Future<_DetailData> _load() async {
    final user = await AuthRepository().currentUser();
    final students = await StudentsRepository().visibleToUser(user);
    final classes = await StudentsRepository().classes();
    final events = await EventsRepository().loadEvents();
    SchoolEvent? event;
    for (final e in events) {
      if (e.id == widget.eventId) event = e;
    }
    return _DetailData(
      user: user,
      event: event,
      rsvps: [
        for (final r in await EventsRepository().loadRsvps())
          if (r.eventId == widget.eventId) r,
      ],
      students: students,
      classes: classes,
    );
  }

  void _refresh() {
    setState(() {
      _data = _load();
    });
  }

  String get _today {
    final now = DateTime.now();
    String two(int v) => v.toString().padLeft(2, '0');
    return '${now.year}-${two(now.month)}-${two(now.day)}';
  }

  bool _canManage(User? user) => user?.isSchoolStaff == true;

  bool _isLeader(User? user) =>
      user != null && (user.isSchoolLeader || user.role == AppRole.superAdmin);

  /// A class event is staff-editable; a school-wide event is leadership-only.
  bool _canManageEvent(User? user, SchoolEvent event) =>
      _canManage(user) && (_isLeader(user) || !event.isSchoolWide);

  bool _accepting(SchoolEvent event) {
    if (!event.isOpen) return false;
    final cutoff = event.rsvpDeadline.isEmpty ? event.date : event.rsvpDeadline;
    return _today.compareTo(cutoff) <= 0;
  }

  List<Student> _invited(_DetailData data, SchoolEvent event) => [
    for (final s in data.students)
      if (event.isSchoolWide || s.classId == event.classId) s,
  ];

  EventRsvp? _replyFor(_DetailData data, String studentId) {
    for (final r in data.rsvps) {
      if (r.studentId == studentId) return r;
    }
    return null;
  }

  Future<void> _edit(SchoolEvent event, _DetailData data) async {
    final user = data.user;
    if (user == null) return;
    final saved = await Navigator.of(context).push<bool>(
      MaterialPageRoute(
        builder: (_) => EventBuilderScreen(
          classes: data.classes,
          user: user,
          existing: event,
        ),
      ),
    );
    if (saved == true) _refresh();
  }

  Future<void> _setStatus(SchoolEvent event, String status) async {
    await EventsRepository().upsertEvent(event.withStatus(status));
    _refresh();
  }

  Future<void> _delete(SchoolEvent event) async {
    final ok = await svConfirm(
      context,
      title: 'Delete this event?',
      message:
          '${event.title} and every family reply will be removed from this workspace.',
      confirmLabel: 'Delete',
      destructive: true,
    );
    if (!ok) return;
    await EventsRepository().removeEvent(event.id);
    if (!mounted) return;
    Navigator.pop(context, true);
  }

  Future<void> _csv(SchoolEvent event, _DetailData data) async {
    final invited = _invited(data, event);
    final header = <String>[
      'Student',
      'Class',
      'Response',
      'Guests',
      'Note',
      for (final q in event.questions) q.prompt,
    ];
    final rows = <List<String>>[header];
    for (final student in invited) {
      final reply = _replyFor(data, student.id);
      rows.add([
        student.fullName,
        student.classId,
        reply == null ? 'no reply' : reply.response.replaceAll('_', ' '),
        reply == null ? '' : '${reply.guests}',
        reply?.note ?? '',
        for (final q in event.questions) reply?.answers[q.id] ?? '',
      ]);
    }
    final body = rows.map((r) => r.map(_csvCell).join(',')).join('\r\n');
    await saveAndShareFile(
      Uint8List.fromList(utf8.encode(body)),
      'event-${_safe(event.title)}.csv',
      'text/csv',
    );
  }

  String _csvCell(String value) => '"${value.replaceAll('"', '""')}"';

  String _safe(String value) {
    final cleaned = value
        .toLowerCase()
        .replaceAll(RegExp(r'[^a-z0-9]+'), '-')
        .replaceAll(RegExp(r'^-+|-+$'), '');
    return cleaned.isEmpty ? 'event' : cleaned;
  }

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<_DetailData>(
      future: _data,
      builder: (context, snap) {
        final data = snap.data;
        final event = data?.event;
        final staff = _canManage(data?.user);
        final manage = event != null && _canManageEvent(data?.user, event);
        return Scaffold(
          appBar: SvScreenHeader(
            title: event?.title ?? 'Event',
            subtitle: event == null
                ? null
                : '${event.date} · ${event.timeLabel}'
                      '${event.location.isEmpty ? '' : ' · ${event.location}'}',
            actions: [
              if (event != null && staff)
                IconButton(
                  tooltip: 'Export responses',
                  onPressed: () => _csv(event, data!),
                  icon: const Icon(
                    Icons.table_chart_outlined,
                    color: Colors.white,
                  ),
                ),
              if (event != null && manage)
                IconButton(
                  tooltip: 'Edit event',
                  onPressed: () => _edit(event, data!),
                  icon: const Icon(Icons.edit_outlined, color: Colors.white),
                ),
              if (event != null && manage)
                IconButton(
                  tooltip: 'Delete event',
                  onPressed: () => _delete(event),
                  icon: const Icon(Icons.delete_outline, color: Colors.white),
                ),
            ],
          ),
          body: snap.connectionState != ConnectionState.done
              ? const Center(child: CircularProgressIndicator())
              : event == null || data == null
              ? const SvEmptyState(
                  icon: Icons.event_busy_outlined,
                  title: 'Event not found',
                  message: 'It may have been deleted on another device.',
                )
              : _body(event, data, staff),
        );
      },
    );
  }

  Widget _body(SchoolEvent event, _DetailData data, bool staff) {
    final invited = _invited(data, event);
    final manage = _canManageEvent(data.user, event);
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
      children: [
        _detailsCard(event, data, invited.length),
        if (staff) ...[
          const SizedBox(height: 18),
          _rollup(event, data, invited),
          if (event.requiresRsvp) ...[
            const SizedBox(height: 10),
            Row(
              children: [
                if (manage && event.isOpen)
                  OutlinedButton.icon(
                    onPressed: () => _setStatus(event, 'closed'),
                    icon: const Icon(Icons.lock_outline, size: 16),
                    label: const Text('Close replies'),
                  )
                else if (manage)
                  OutlinedButton.icon(
                    onPressed: () => _setStatus(event, 'open'),
                    icon: const Icon(Icons.lock_open, size: 16),
                    label: const Text('Reopen replies'),
                  ),
                const SizedBox(width: 8),
                if (manage && !event.isCancelled)
                  TextButton.icon(
                    onPressed: () => _setStatus(event, 'cancelled'),
                    icon: Icon(
                      Icons.cancel_outlined,
                      size: 16,
                      color: AppColors.danger,
                    ),
                    label: Text(
                      'Cancel event',
                      style: TextStyle(color: AppColors.danger),
                    ),
                  ),
                const Spacer(),
                TextButton.icon(
                  onPressed: () => _csv(event, data),
                  icon: const Icon(Icons.download_outlined, size: 16),
                  label: const Text('CSV'),
                ),
              ],
            ),
          ],
        ] else if (event.requiresRsvp) ...[
          const SizedBox(height: 18),
          const SvSectionTitle('Your reply'),
          if (!_accepting(event))
            Card(
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Text(
                  event.isCancelled
                      ? 'This event was cancelled.'
                      : 'Replies are closed for this event.',
                  style: TextStyle(color: AppColors.muted),
                ),
              ),
            )
          else
            for (final student in invited)
              _familyCard(event, data, student, _replyFor(data, student.id)),
        ],
      ],
    );
  }

  Widget _detailsCard(SchoolEvent event, _DetailData data, int invited) {
    var classLabel = event.isSchoolWide ? 'Whole school' : event.classId;
    if (!event.isSchoolWide) {
      for (final c in data.classes) {
        if (c.id == event.classId) classLabel = c.displayName;
      }
    }
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    event.title,
                    style: const TextStyle(
                      fontSize: 18,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                Chip(
                  label: Text(event.status.toUpperCase()),
                  visualDensity: VisualDensity.compact,
                  backgroundColor: event.isCancelled
                      ? AppColors.danger.withValues(alpha: .1)
                      : AppTheme.brand.withValues(alpha: .08),
                ),
              ],
            ),
            if (event.description.isNotEmpty) ...[
              const SizedBox(height: 6),
              Text(event.description, style: const TextStyle(height: 1.35)),
            ],
            const SizedBox(height: 10),
            _iconLine(Icons.event, '${event.date} · ${event.timeLabel}'),
            if (event.location.isNotEmpty)
              _iconLine(Icons.place_outlined, event.location),
            _iconLine(Icons.groups_outlined, '$classLabel · $invited invited'),
            if (event.requiresRsvp)
              _iconLine(
                Icons.reply_all_outlined,
                event.rsvpDeadline.isEmpty
                    ? 'Reply before the event'
                    : 'Reply by ${event.rsvpDeadline}',
              ),
            if (event.createdByName.isNotEmpty)
              _iconLine(
                Icons.person_outline,
                'Posted by ${event.createdByName}',
              ),
          ],
        ),
      ),
    );
  }

  Widget _rollup(SchoolEvent event, _DetailData data, List<Student> invited) {
    if (!event.requiresRsvp) {
      return Card(
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Text(
            'This event does not ask for replies.',
            style: TextStyle(color: AppColors.muted),
          ),
        ),
      );
    }
    final going = data.rsvps.where((r) => r.isGoing).length;
    final notGoing = data.rsvps.length - going;
    final noReply = (invited.length - data.rsvps.length).clamp(
      0,
      invited.length,
    );
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Text(
                  'Responses',
                  style: const TextStyle(
                    fontSize: 15,
                    fontWeight: FontWeight.w800,
                  ),
                ),
                const Spacer(),
                Text(
                  '${data.rsvps.length}/${invited.length}',
                  style: TextStyle(color: AppColors.muted),
                ),
              ],
            ),
            const SizedBox(height: 8),
            ClipRRect(
              borderRadius: BorderRadius.circular(8),
              child: LinearProgressIndicator(
                value: invited.isEmpty ? 0 : data.rsvps.length / invited.length,
                minHeight: 8,
              ),
            ),
            const SizedBox(height: 10),
            Wrap(
              spacing: 8,
              runSpacing: 4,
              children: [
                _countChip('Going', going, AppColors.success),
                _countChip('Not going', notGoing, AppColors.danger),
                _countChip('No reply', noReply, AppColors.muted),
              ],
            ),
            const SizedBox(height: 12),
            for (final student in invited)
              _responseRow(event, student, _replyFor(data, student.id)),
          ],
        ),
      ),
    );
  }

  Widget _countChip(String label, int count, Color color) => Chip(
    visualDensity: VisualDensity.compact,
    backgroundColor: color.withValues(alpha: .1),
    label: Text('$label · $count'),
  );

  Widget _responseRow(SchoolEvent event, Student student, EventRsvp? reply) {
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: 5),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  '${student.fullName} · ${student.classId}',
                  style: const TextStyle(fontWeight: FontWeight.w600),
                ),
              ),
              Chip(
                visualDensity: VisualDensity.compact,
                backgroundColor: reply == null
                    ? AppColors.muted.withValues(alpha: .08)
                    : (reply.isGoing
                          ? AppColors.success.withValues(alpha: .1)
                          : AppColors.danger.withValues(alpha: .1)),
                label: Text(
                  reply == null
                      ? 'no reply'
                      : '${reply.response.replaceAll('_', ' ')}'
                            '${reply.guests > 0 ? ' +${reply.guests}' : ''}',
                ),
              ),
            ],
          ),
          if (reply != null && reply.answers.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 2, left: 2),
              child: Text(
                [
                  for (final q in event.questions)
                    if ((reply.answers[q.id] ?? '').isNotEmpty)
                      '${q.prompt}: ${reply.answers[q.id]}',
                ].join(' · '),
                style: TextStyle(fontSize: 12, color: AppColors.muted),
              ),
            ),
          if (reply != null && reply.note.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(top: 2, left: 2),
              child: Text(
                'Note: ${reply.note}',
                style: TextStyle(fontSize: 12, color: AppColors.muted),
              ),
            ),
        ],
      ),
    );
  }

  Widget _familyCard(
    SchoolEvent event,
    _DetailData data,
    Student student,
    EventRsvp? reply,
  ) {
    return Card(
      child: ListTile(
        leading: CircleAvatar(
          backgroundColor: AppTheme.brand.withValues(alpha: .12),
          child: Text(
            student.initials,
            style: TextStyle(
              color: AppColors.brand,
              fontWeight: FontWeight.w700,
            ),
          ),
        ),
        title: Text(student.fullName),
        subtitle: Text(
          reply == null
              ? 'No reply yet'
              : '${reply.response.replaceAll('_', ' ')}'
                    '${reply.guests > 0 ? ' · ${reply.guests} guest(s)' : ''}',
        ),
        trailing: FilledButton.tonal(
          onPressed: () => _reply(event, data, student, reply),
          child: Text(reply == null ? 'Reply' : 'Change'),
        ),
        onTap: () => _reply(event, data, student, reply),
      ),
    );
  }

  Future<void> _reply(
    SchoolEvent event,
    _DetailData data,
    Student student,
    EventRsvp? reply,
  ) async {
    final user = data.user;
    if (user == null) return;
    var response = reply?.response ?? 'going';
    var guests = reply?.guests ?? 0;
    final note = TextEditingController(text: reply?.note ?? '');
    final answers = {
      for (final q in event.questions)
        q.id: TextEditingController(text: reply?.answers[q.id] ?? ''),
    };
    final saved = await showModalBottomSheet<EventRsvp>(
      context: context,
      isScrollControlled: true,
      builder: (ctx) => Padding(
        padding: EdgeInsets.only(
          left: 16,
          right: 16,
          top: 16,
          bottom: MediaQuery.of(ctx).viewInsets.bottom + 16,
        ),
        child: StatefulBuilder(
          builder: (ctx, setSheet) => SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  'Reply for ${student.fullName}',
                  style: const TextStyle(
                    fontSize: 18,
                    fontWeight: FontWeight.w700,
                  ),
                ),
                const SizedBox(height: 4),
                Text(
                  '${event.title} · ${event.date} ${event.start}',
                  style: TextStyle(color: AppColors.muted),
                ),
                const SizedBox(height: 14),
                SegmentedButton<String>(
                  segments: const [
                    ButtonSegment(
                      value: 'going',
                      icon: Icon(Icons.check, size: 16),
                      label: Text('Going'),
                    ),
                    ButtonSegment(
                      value: 'not_going',
                      icon: Icon(Icons.close, size: 16),
                      label: Text('Not going'),
                    ),
                  ],
                  selected: {response},
                  onSelectionChanged: (v) => setSheet(() => response = v.first),
                ),
                if (response == 'going') ...[
                  const SizedBox(height: 12),
                  Row(
                    children: [
                      const Expanded(child: Text('Extra guests')),
                      IconButton(
                        onPressed: guests == 0
                            ? null
                            : () => setSheet(() => guests--),
                        icon: const Icon(Icons.remove_circle_outline),
                      ),
                      Text('$guests'),
                      IconButton(
                        onPressed: guests >= 10
                            ? null
                            : () => setSheet(() => guests++),
                        icon: const Icon(Icons.add_circle_outline),
                      ),
                    ],
                  ),
                ],
                for (final q in event.questions) ...[
                  const SizedBox(height: 8),
                  TextField(
                    controller: answers[q.id],
                    textCapitalization: TextCapitalization.sentences,
                    decoration: InputDecoration(
                      labelText: q.prompt,
                      border: const OutlineInputBorder(),
                    ),
                  ),
                ],
                const SizedBox(height: 8),
                TextField(
                  controller: note,
                  textCapitalization: TextCapitalization.sentences,
                  decoration: const InputDecoration(
                    labelText: 'Note (optional)',
                    border: OutlineInputBorder(),
                  ),
                ),
                const SizedBox(height: 16),
                Row(
                  children: [
                    const Spacer(),
                    FilledButton(
                      onPressed: () {
                        Navigator.pop(
                          ctx,
                          EventRsvp(
                            id: EventRsvp.idFor(event.id, student.id),
                            eventId: event.id,
                            studentId: student.id,
                            response: response,
                            guests: response == 'going' ? guests : 0,
                            answers: {
                              for (final e in answers.entries)
                                if (e.value.text.trim().isNotEmpty)
                                  e.key: e.value.text.trim(),
                            },
                            note: note.text.trim(),
                            respondedById: user.id,
                            respondedByName: user.name,
                            respondedAt: '',
                          ),
                        );
                      },
                      child: const Text('Send reply'),
                    ),
                  ],
                ),
              ],
            ),
          ),
        ),
      ),
    );
    for (final c in answers.values) {
      c.dispose();
    }
    note.dispose();
    if (saved == null) return;
    await EventsRepository().upsertRsvp(saved);
    _refresh();
  }

  Widget _iconLine(IconData icon, String text) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 2),
    child: Row(
      children: [
        Icon(icon, size: 16, color: AppColors.muted),
        const SizedBox(width: 8),
        Expanded(child: Text(text, style: const TextStyle(fontSize: 13))),
      ],
    ),
  );
}

class _DetailData {
  const _DetailData({
    required this.user,
    required this.event,
    required this.rsvps,
    required this.students,
    required this.classes,
  });

  final User? user;
  final SchoolEvent? event;
  final List<EventRsvp> rsvps;
  final List<Student> students;
  final List<ClassRoom> classes;
}
