import 'package:flutter/material.dart';

import '../../core/models/class_room.dart';
import '../../core/models/school_event.dart';
import '../../core/models/student.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'event_builder_screen.dart';
import 'event_detail_screen.dart';
import 'events_repository.dart';

/// School events and family replies: trips, meetings, consent forms and
/// notices. Staff see the roll-up; parents and pupils reply for themselves.
class EventsScreen extends StatefulWidget {
  const EventsScreen({super.key});

  @override
  State<EventsScreen> createState() => _EventsScreenState();
}

class _EventsScreenState extends State<EventsScreen> {
  late Future<_EventsData> _data;
  bool _past = false;

  @override
  void initState() {
    super.initState();
    _data = _load();
  }

  Future<_EventsData> _load() async {
    final user = await AuthRepository().currentUser();
    final repo = EventsRepository();
    final students = await StudentsRepository().visibleToUser(user);
    final classes = await StudentsRepository().classes();
    return _EventsData(
      user: user,
      events: await repo.loadEvents(),
      rsvps: await repo.loadRsvps(),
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

  bool _isUpcoming(SchoolEvent event) =>
      event.date.compareTo(_today) >= 0 && !event.isCancelled;

  List<Student> _eligible(_EventsData data, SchoolEvent event) => [
    for (final s in data.students)
      if (event.isSchoolWide || s.classId == event.classId) s,
  ];

  String _replyLabel(_EventsData data, SchoolEvent event) {
    final replies = [
      for (final r in data.rsvps)
        if (r.eventId == event.id) r,
    ];
    if (!_canManage(data.user)) {
      final eligible = _eligible(data, event);
      if (replies.isEmpty) return 'No reply';
      if (eligible.isNotEmpty && replies.length >= eligible.length) {
        return replies.every((r) => r.isGoing) ? 'Going' : 'Replied';
      }
      return '${replies.length}/${eligible.length} replied';
    }
    return replies.isEmpty
        ? 'No replies yet'
        : '${replies.length} repl${replies.length == 1 ? 'y' : 'ies'}';
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Events & RSVPs',
        subtitle: 'Trips, meetings, consent forms & replies',
      ),
      body: FutureBuilder<_EventsData>(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const Center(child: CircularProgressIndicator());
          }
          final data = snap.data;
          if (data == null) {
            return const Center(child: Text('Could not load events.'));
          }
          final events =
              [
                for (final e in data.events)
                  if (_past ? !_isUpcoming(e) : _isUpcoming(e)) e,
              ]..sort((a, b) {
                final byDate = _past
                    ? b.date.compareTo(a.date)
                    : a.date.compareTo(b.date);
                return byDate != 0 ? byDate : a.start.compareTo(b.start);
              });
          return Column(
            children: [
              Padding(
                padding: const EdgeInsets.fromLTRB(12, 10, 12, 4),
                child: Row(
                  children: [
                    ChoiceChip(
                      label: const Text('Upcoming'),
                      selected: !_past,
                      onSelected: (_) => setState(() => _past = false),
                    ),
                    const SizedBox(width: 8),
                    ChoiceChip(
                      label: const Text('Past'),
                      selected: _past,
                      onSelected: (_) => setState(() => _past = true),
                    ),
                    const Spacer(),
                    Text(
                      '${events.length} event${events.length == 1 ? '' : 's'}',
                      style: TextStyle(fontSize: 12, color: AppColors.muted),
                    ),
                  ],
                ),
              ),
              Expanded(
                child: events.isEmpty
                    ? SvEmptyState(
                        icon: Icons.event_outlined,
                        title: _past ? 'No past events' : 'Nothing coming up',
                        message: _canManage(data.user)
                            ? 'Post a trip, meeting or consent form for a class or the whole school.'
                            : 'New school and class events will appear here.',
                        actionLabel: _canManage(data.user)
                            ? 'Create an event'
                            : null,
                        onAction: _canManage(data.user)
                            ? () => _newEvent(data)
                            : null,
                      )
                    : ListView(
                        padding: const EdgeInsets.fromLTRB(0, 6, 0, 96),
                        children: [
                          for (final event in events) _eventTile(data, event),
                        ],
                      ),
              ),
            ],
          );
        },
      ),
      floatingActionButton: FutureBuilder<_EventsData>(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const SizedBox.shrink();
          }
          final data = snap.data;
          if (data == null || !_canManage(data.user) || _past) {
            return const SizedBox.shrink();
          }
          return FloatingActionButton.extended(
            onPressed: () => _newEvent(data),
            icon: const Icon(Icons.add),
            label: const Text('New event'),
          );
        },
      ),
    );
  }

  Widget _eventTile(_EventsData data, SchoolEvent event) {
    var classLabel = event.isSchoolWide ? 'Whole school' : event.classId;
    if (!event.isSchoolWide) {
      for (final c in data.classes) {
        if (c.id == event.classId) classLabel = c.displayName;
      }
    }
    final cancelled = event.isCancelled;
    return SvAvatarTile(
      icon: event.requiresRsvp ? Icons.event_available : Icons.event_note,
      title: event.title,
      meta:
          '${event.date} · ${event.timeLabel}'
          '${event.location.isEmpty ? '' : ' · ${event.location}'} · $classLabel',
      chip: Chip(
        label: Text(
          cancelled
              ? 'cancelled'
              : event.requiresRsvp
              ? _replyLabel(data, event)
              : event.status,
        ),
        visualDensity: VisualDensity.compact,
        backgroundColor: cancelled
            ? AppColors.danger.withValues(alpha: .1)
            : event.requiresRsvp
            ? AppTheme.brand.withValues(alpha: .08)
            : null,
      ),
      onTap: () => _open(data, event),
    );
  }

  Future<void> _newEvent(_EventsData data) async {
    final user = data.user;
    if (user == null) return;
    final saved = await Navigator.of(context).push<bool>(
      MaterialPageRoute(
        builder: (_) => EventBuilderScreen(classes: data.classes, user: user),
      ),
    );
    if (saved == true) _refresh();
  }

  Future<void> _open(_EventsData data, SchoolEvent event) async {
    await Navigator.of(context).push<bool>(
      MaterialPageRoute(builder: (_) => EventDetailScreen(eventId: event.id)),
    );
    _refresh();
  }
}

class _EventsData {
  const _EventsData({
    required this.user,
    required this.events,
    required this.rsvps,
    required this.students,
    required this.classes,
  });

  final User? user;
  final List<SchoolEvent> events;
  final List<EventRsvp> rsvps;
  final List<Student> students;
  final List<ClassRoom> classes;
}
