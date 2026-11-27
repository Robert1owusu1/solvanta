import 'package:flutter/material.dart';

import '../../core/models/class_room.dart';
import '../../core/models/room.dart';
import '../../core/models/room_booking.dart';
import '../../core/models/role.dart';
import '../../core/models/seating_plan.dart';
import '../../core/models/student.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../admin/admin_repository.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'rooms_repository.dart';
import 'seating_plan_builder_screen.dart';
import 'seating_plan_detail_screen.dart';

/// Rooms, room booking and exam seating — one school-operations screen.
///
/// Existing structure is reused: classes and pupils come from the student
/// module and staff from Accounts & Access; this module adds only what was
/// missing, the physical site registry and the exams that use it.
class RoomsScreen extends StatefulWidget {
  const RoomsScreen({super.key});

  @override
  State<RoomsScreen> createState() => _RoomsScreenState();
}

class _RoomsScreenState extends State<RoomsScreen>
    with SingleTickerProviderStateMixin {
  late final TabController _tabs;
  late Future<_RoomsData> _data;
  DateTime _date = DateTime.now();

  @override
  void initState() {
    super.initState();
    _tabs = TabController(length: 3, vsync: this)..addListener(_onTab);
    _data = _load();
  }

  @override
  void dispose() {
    _tabs.dispose();
    super.dispose();
  }

  void _onTab() {
    if (!_tabs.indexIsChanging) setState(() {});
  }

  Future<_RoomsData> _load() async {
    final repo = RoomsRepository();
    final user = await AuthRepository().currentUser();
    final classes = await StudentsRepository().classes();
    final students = await StudentsRepository().all();
    final staff = await AdminRepository().staffList();
    return _RoomsData(
      user: user,
      rooms: await repo.loadRooms(),
      bookings: await repo.loadBookings(),
      plans: await repo.loadPlans(),
      classes: classes,
      students: students,
      staff: staff,
    );
  }

  void _refresh() {
    setState(() {
      _data = _load();
    });
  }

  String get _dateIso {
    String two(int v) => v.toString().padLeft(2, '0');
    return '${_date.year}-${two(_date.month)}-${two(_date.day)}';
  }

  String get _weekday {
    const names = [
      'Monday',
      'Tuesday',
      'Wednesday',
      'Thursday',
      'Friday',
      'Saturday',
      'Sunday',
    ];
    return names[_date.weekday - 1];
  }

  bool _canManageRooms(User? user) =>
      user != null && (user.isSchoolLeader || user.role == AppRole.superAdmin);

  bool _canBook(User? user) => user?.isSchoolStaff == true;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Rooms & seating',
        subtitle: 'Exam halls, bookings & seating plans',
      ),
      body: FutureBuilder<_RoomsData>(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const Center(child: CircularProgressIndicator());
          }
          final data = snap.data;
          if (data == null) {
            return const Center(child: Text('Could not load rooms.'));
          }
          return Column(
            children: [
              Material(
                color: Theme.of(context).scaffoldBackgroundColor,
                child: TabBar(
                  controller: _tabs,
                  tabs: const [
                    Tab(text: 'Rooms', icon: Icon(Icons.meeting_room_outlined)),
                    Tab(
                      text: 'Bookings',
                      icon: Icon(Icons.event_note_outlined),
                    ),
                    Tab(text: 'Seating', icon: Icon(Icons.event_seat_outlined)),
                  ],
                ),
              ),
              Expanded(
                child: TabBarView(
                  controller: _tabs,
                  children: [
                    _roomsTab(data),
                    _bookingsTab(data),
                    _seatingTab(data),
                  ],
                ),
              ),
            ],
          );
        },
      ),
      floatingActionButton: FutureBuilder<_RoomsData>(
        future: _data,
        builder: (context, snap) {
          final data = snap.data;
          if (data == null || snap.connectionState != ConnectionState.done) {
            return const SizedBox.shrink();
          }
          return switch (_tabs.index) {
            0 when _canManageRooms(data.user) => FloatingActionButton.extended(
              onPressed: () => _editRoom(data),
              icon: const Icon(Icons.add),
              label: const Text('Add room'),
            ),
            1 when _canBook(data.user) && data.rooms.isNotEmpty =>
              FloatingActionButton.extended(
                onPressed: () => _editBooking(data),
                icon: const Icon(Icons.add),
                label: const Text('Book room'),
              ),
            2 when _canBook(data.user) && data.students.isNotEmpty =>
              FloatingActionButton.extended(
                onPressed: () => _newPlan(data),
                icon: const Icon(Icons.add),
                label: const Text('New seating plan'),
              ),
            _ => const SizedBox.shrink(),
          };
        },
      ),
    );
  }

  // --- rooms ---------------------------------------------------------------

  Widget _roomsTab(_RoomsData data) {
    if (data.rooms.isEmpty) {
      return SvEmptyState(
        icon: Icons.meeting_room_outlined,
        title: 'No rooms yet',
        message:
            'Add the halls and classrooms the school can use for examinations. '
            'Seating plans and bookings build on this registry.',
        actionLabel: _canManageRooms(data.user) ? 'Add a room' : null,
        onAction: _canManageRooms(data.user) ? () => _editRoom(data) : null,
      );
    }
    final manage = _canManageRooms(data.user);
    return ListView(
      padding: const EdgeInsets.fromLTRB(0, 8, 0, 96),
      children: [
        for (final room in data.rooms)
          SvAvatarTile(
            icon: Icons.meeting_room_outlined,
            title: room.name,
            meta: [
              if (room.building.isNotEmpty) room.building,
              '${room.capacity > 0 ? room.capacity : room.gridSeats} candidates',
              if (room.rows > 0 && room.columns > 0)
                '${room.rows} × ${room.columns} grid',
              if (room.notes.isNotEmpty) room.notes,
            ].join(' · '),
            trailing: manage
                ? IconButton(
                    tooltip: 'Edit room',
                    icon: const Icon(Icons.edit_outlined),
                    onPressed: () => _editRoom(data, existing: room),
                  )
                : null,
            onTap: manage ? () => _editRoom(data, existing: room) : null,
          ),
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 12, 20, 0),
          child: Text(
            'Bookings show on the Bookings tab. Seating plans copy the roster, '
            'so a plan already printed is never changed by a later promotion.',
            style: TextStyle(fontSize: 12, color: AppColors.muted),
          ),
        ),
      ],
    );
  }

  Future<void> _editRoom(_RoomsData data, {Room? existing}) async {
    final nameCtrl = TextEditingController(text: existing?.name ?? '');
    final buildingCtrl = TextEditingController(text: existing?.building ?? '');
    final notesCtrl = TextEditingController(text: existing?.notes ?? '');
    final rowsCtrl = TextEditingController(text: '${existing?.rows ?? 6}');
    final colsCtrl = TextEditingController(text: '${existing?.columns ?? 6}');
    final capacityCtrl = TextEditingController(
      text: existing == null || existing.capacity == 0
          ? ''
          : '${existing.capacity}',
    );
    String? error;

    final saved = await showDialog<Room>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setSheet) => AlertDialog(
          title: Text(existing == null ? 'Add room' : 'Edit room'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextField(
                  controller: nameCtrl,
                  textCapitalization: TextCapitalization.words,
                  decoration: const InputDecoration(labelText: 'Room name'),
                ),
                const SizedBox(height: 8),
                TextField(
                  controller: buildingCtrl,
                  textCapitalization: TextCapitalization.words,
                  decoration: const InputDecoration(
                    labelText: 'Building (optional)',
                  ),
                ),
                const SizedBox(height: 8),
                Row(
                  children: [
                    Expanded(
                      child: TextField(
                        controller: rowsCtrl,
                        keyboardType: TextInputType.number,
                        decoration: const InputDecoration(labelText: 'Rows'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: colsCtrl,
                        keyboardType: TextInputType.number,
                        decoration: const InputDecoration(
                          labelText: 'Desks / row',
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: capacityCtrl,
                        keyboardType: TextInputType.number,
                        decoration: const InputDecoration(
                          labelText: 'Capacity',
                          hintText: 'auto',
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                TextField(
                  controller: notesCtrl,
                  decoration: const InputDecoration(
                    labelText: 'Notes (optional)',
                  ),
                ),
                if (error != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 10),
                    child: Text(
                      error!,
                      style: TextStyle(color: AppColors.danger),
                    ),
                  ),
              ],
            ),
          ),
          actions: [
            if (existing != null)
              TextButton(
                onPressed: () async {
                  final ok = await svConfirm(
                    ctx,
                    title: 'Delete room?',
                    message:
                        'Bookings for this room are removed too. Seating plans '
                        'keep their recorded room name.',
                    confirmLabel: 'Delete',
                    destructive: true,
                  );
                  if (!ok) return;
                  await RoomsRepository().removeRoom(existing.id);
                  if (ctx.mounted) Navigator.pop(ctx);
                  _refresh();
                },
                child: Text(
                  'Delete',
                  style: TextStyle(color: AppColors.danger),
                ),
              ),
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                final name = nameCtrl.text.trim();
                final rows = int.tryParse(rowsCtrl.text.trim()) ?? 0;
                final cols = int.tryParse(colsCtrl.text.trim()) ?? 0;
                final capacity = int.tryParse(capacityCtrl.text.trim()) ?? 0;
                if (name.isEmpty) {
                  setSheet(() => error = 'Give the room a name.');
                  return;
                }
                if (data.rooms.any(
                  (r) =>
                      r.id != existing?.id &&
                      r.name.trim().toLowerCase() == name.toLowerCase(),
                )) {
                  setSheet(
                    () => error = 'A room with that name already exists.',
                  );
                  return;
                }
                if (rows < 1 || cols < 1) {
                  setSheet(
                    () => error = 'Rows and desks per row must be at least 1.',
                  );
                  return;
                }
                if (capacity < 0) {
                  setSheet(() => error = 'Capacity cannot be negative.');
                  return;
                }
                Navigator.pop(
                  ctx,
                  Room(
                    id:
                        existing?.id ??
                        'ROOM-${DateTime.now().millisecondsSinceEpoch}',
                    name: name,
                    building: buildingCtrl.text.trim(),
                    notes: notesCtrl.text.trim(),
                    rows: rows,
                    columns: cols,
                    capacity: capacity,
                  ),
                );
              },
              child: const Text('Save'),
            ),
          ],
        ),
      ),
    );
    if (saved != null) {
      await RoomsRepository().upsertRoom(saved);
      _refresh();
    }
  }

  // --- bookings ------------------------------------------------------------

  Widget _bookingsTab(_RoomsData data) {
    final rooms = {for (final r in data.rooms) r.id: r};
    final bookings = [
      for (final b in data.bookings)
        if (b.date == _dateIso) b,
    ]..sort((a, b) => a.start.compareTo(b.start));
    return Column(
      children: [
        _dateBar(bookings.length),
        Expanded(
          child: bookings.isEmpty
              ? SvEmptyState(
                  icon: Icons.event_note_outlined,
                  title: 'Nothing booked on $_weekday',
                  message: data.rooms.isEmpty
                      ? 'Add a room first, then reserve it for an exam or meeting.'
                      : 'Reserve a room for a mock, exam, meeting or class.',
                  actionLabel: _canBook(data.user) && data.rooms.isNotEmpty
                      ? 'Book a room'
                      : null,
                  onAction: _canBook(data.user) && data.rooms.isNotEmpty
                      ? () => _editBooking(data)
                      : null,
                )
              : ListView.builder(
                  padding: const EdgeInsets.fromLTRB(0, 8, 0, 96),
                  itemCount: bookings.length,
                  itemBuilder: (context, i) {
                    final booking = bookings[i];
                    final room = rooms[booking.roomId];
                    final canDelete =
                        _canManageRooms(data.user) ||
                        booking.bookedById == (data.user?.id ?? '');
                    return SvAvatarTile(
                      icon: Icons.meeting_room_outlined,
                      title: booking.title,
                      meta:
                          '${booking.start} – ${booking.end} · '
                          '${room?.name ?? booking.roomId}'
                          '${booking.bookedByName.isEmpty ? '' : ' · ${booking.bookedByName}'}'
                          '${booking.notes.isEmpty ? '' : '\n${booking.notes}'}',
                      chip: Chip(
                        label: Text(booking.kind),
                        visualDensity: VisualDensity.compact,
                      ),
                      trailing: canDelete
                          ? IconButton(
                              tooltip: 'Cancel booking',
                              icon: const Icon(Icons.close),
                              onPressed: () async {
                                final ok = await svConfirm(
                                  context,
                                  title: 'Cancel this booking?',
                                  message:
                                      '${booking.title} at ${room?.name ?? booking.roomId} '
                                      'on ${booking.date}, ${booking.start}–${booking.end}.',
                                  confirmLabel: 'Cancel booking',
                                  destructive: true,
                                );
                                if (!ok) return;
                                await RoomsRepository().removeBooking(
                                  booking.id,
                                );
                                _refresh();
                              },
                            )
                          : null,
                    );
                  },
                ),
        ),
      ],
    );
  }

  Widget _dateBar(int count) {
    return Material(
      color: AppTheme.brand.withValues(alpha: .06),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 8),
        child: Row(
          children: [
            IconButton(
              tooltip: 'Previous day',
              onPressed: () {
                setState(() => _date = _date.subtract(const Duration(days: 1)));
              },
              icon: const Icon(Icons.chevron_left),
            ),
            Expanded(
              child: InkWell(
                onTap: () async {
                  final picked = await showDatePicker(
                    context: context,
                    initialDate: _date,
                    firstDate: DateTime.now().subtract(
                      const Duration(days: 365),
                    ),
                    lastDate: DateTime.now().add(const Duration(days: 730)),
                  );
                  if (picked != null) setState(() => _date = picked);
                },
                child: Column(
                  children: [
                    Text(
                      '$_weekday · $_dateIso',
                      style: const TextStyle(fontWeight: FontWeight.w700),
                    ),
                    Text(
                      count == 0
                          ? 'No bookings'
                          : '$count booking${count == 1 ? '' : 's'}',
                      style: TextStyle(fontSize: 12, color: AppColors.muted),
                    ),
                  ],
                ),
              ),
            ),
            IconButton(
              tooltip: 'Next day',
              onPressed: () {
                setState(() => _date = _date.add(const Duration(days: 1)));
              },
              icon: const Icon(Icons.chevron_right),
            ),
            IconButton(
              tooltip: 'Pick a date',
              onPressed: () async {
                final picked = await showDatePicker(
                  context: context,
                  initialDate: _date,
                  firstDate: DateTime.now().subtract(const Duration(days: 365)),
                  lastDate: DateTime.now().add(const Duration(days: 730)),
                );
                if (picked != null) setState(() => _date = picked);
              },
              icon: const Icon(Icons.calendar_today, size: 18),
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _editBooking(_RoomsData data) async {
    if (data.rooms.isEmpty) {
      svSnack(context, 'Add a room first.', error: true);
      return;
    }
    final titleCtrl = TextEditingController();
    final startCtrl = TextEditingController(text: '09:00');
    final endCtrl = TextEditingController(text: '11:00');
    final notesCtrl = TextEditingController();
    String roomId = data.rooms.first.id;
    String kind = 'exam';
    String? error;

    final saved = await showDialog<RoomBooking>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setSheet) => AlertDialog(
          title: const Text('Book a room'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                TextField(
                  controller: titleCtrl,
                  textCapitalization: TextCapitalization.sentences,
                  decoration: const InputDecoration(
                    labelText: 'What is it for?',
                    hintText: 'e.g. JHS2 Mathematics mock',
                  ),
                ),
                const SizedBox(height: 8),
                DropdownButtonFormField<String>(
                  initialValue: roomId,
                  isExpanded: true,
                  decoration: const InputDecoration(labelText: 'Room'),
                  items: [
                    for (final room in data.rooms)
                      DropdownMenuItem(
                        value: room.id,
                        child: Text(
                          '${room.name} (${room.capacity > 0 ? room.capacity : room.gridSeats})',
                        ),
                      ),
                  ],
                  onChanged: (v) =>
                      setSheet(() => roomId = v ?? data.rooms.first.id),
                ),
                const SizedBox(height: 8),
                Row(
                  children: [
                    Expanded(
                      child: TextField(
                        controller: startCtrl,
                        decoration: const InputDecoration(
                          labelText: 'Start (HH:MM)',
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: TextField(
                        controller: endCtrl,
                        decoration: const InputDecoration(
                          labelText: 'End (HH:MM)',
                        ),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                DropdownButtonFormField<String>(
                  initialValue: kind,
                  decoration: const InputDecoration(labelText: 'Type'),
                  items: const [
                    DropdownMenuItem(value: 'exam', child: Text('Examination')),
                    DropdownMenuItem(value: 'class', child: Text('Class')),
                    DropdownMenuItem(value: 'meeting', child: Text('Meeting')),
                    DropdownMenuItem(value: 'other', child: Text('Other')),
                  ],
                  onChanged: (v) => setSheet(() => kind = v ?? 'exam'),
                ),
                const SizedBox(height: 8),
                TextField(
                  controller: notesCtrl,
                  decoration: const InputDecoration(
                    labelText: 'Notes (optional)',
                  ),
                ),
                const SizedBox(height: 6),
                Align(
                  alignment: Alignment.centerLeft,
                  child: Text(
                    'Date: $_weekday · $_dateIso',
                    style: TextStyle(fontSize: 12, color: AppColors.muted),
                  ),
                ),
                if (error != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 10),
                    child: Text(
                      error!,
                      style: TextStyle(color: AppColors.danger),
                    ),
                  ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () {
                final title = titleCtrl.text.trim();
                final start = startCtrl.text.trim();
                final end = endCtrl.text.trim();
                if (title.isEmpty) {
                  setSheet(() => error = 'Say what the room is for.');
                  return;
                }
                final startMinutes = RoomBooking.minutes(start);
                final endMinutes = RoomBooking.minutes(end);
                if (startMinutes == null || endMinutes == null) {
                  setSheet(() => error = 'Times must be HH:MM.');
                  return;
                }
                if (endMinutes <= startMinutes) {
                  setSheet(() => error = 'The end time must follow the start.');
                  return;
                }
                final user = data.user;
                final booking = RoomBooking(
                  id: 'RBK-${DateTime.now().millisecondsSinceEpoch}',
                  roomId: roomId,
                  date: _dateIso,
                  start: start,
                  end: end,
                  title: title,
                  kind: kind,
                  notes: notesCtrl.text.trim(),
                  bookedById: user?.id ?? '',
                  bookedByName: user?.name ?? '',
                );
                final clash = RoomBooking.conflict(data.bookings, booking);
                if (clash != null) {
                  setSheet(
                    () => error =
                        'That clashes with ${clash.title} '
                        '(${clash.start}–${clash.end}).',
                  );
                  return;
                }
                Navigator.pop(ctx, booking);
              },
              child: const Text('Book'),
            ),
          ],
        ),
      ),
    );
    if (saved != null) {
      await RoomsRepository().upsertBooking(saved);
      _refresh();
    }
  }

  // --- seating -------------------------------------------------------------

  Widget _seatingTab(_RoomsData data) {
    final plans = [...data.plans]
      ..sort((a, b) {
        final byDate = b.date.compareTo(a.date);
        return byDate != 0 ? byDate : b.start.compareTo(a.start);
      });
    if (plans.isEmpty) {
      return SvEmptyState(
        icon: Icons.event_seat_outlined,
        title: 'No seating plans yet',
        message:
            'Pick a room, choose the classes sitting the paper and the app '
            'builds a spaced, mixed-class seating chart you can print.',
        actionLabel: _canBook(data.user) && data.students.isNotEmpty
            ? 'Create a plan'
            : null,
        onAction: _canBook(data.user) && data.students.isNotEmpty
            ? () => _newPlan(data)
            : null,
      );
    }
    return ListView(
      padding: const EdgeInsets.fromLTRB(0, 8, 0, 96),
      children: [
        for (final plan in plans)
          SvAvatarTile(
            icon: Icons.event_seat_outlined,
            title: plan.title,
            meta:
                '${plan.date} · ${plan.timeLabel} · ${plan.roomName}\n'
                '${plan.seats.length} candidates'
                '${plan.classIds.isEmpty ? '' : ' · ${plan.classIds.join(', ')}'}',
            chip: Chip(
              label: Text(plan.status),
              visualDensity: VisualDensity.compact,
            ),
            onTap: () => _openPlan(plan),
          ),
      ],
    );
  }

  Future<void> _newPlan(_RoomsData data) async {
    final saved = await Navigator.of(context).push<bool>(
      MaterialPageRoute(
        builder: (_) => SeatingPlanBuilderScreen(
          rooms: data.rooms,
          classes: data.classes,
          students: data.students,
          staff: data.staff,
          createdById: data.user?.id ?? '',
          createdByName: data.user?.name ?? '',
        ),
      ),
    );
    if (saved == true) _refresh();
  }

  Future<void> _openPlan(SeatingPlan plan) async {
    final changed = await Navigator.of(context).push<bool>(
      MaterialPageRoute(
        builder: (_) => SeatingPlanDetailScreen(planId: plan.id),
      ),
    );
    if (changed == true) _refresh();
  }
}

class _RoomsData {
  const _RoomsData({
    required this.user,
    required this.rooms,
    required this.bookings,
    required this.plans,
    required this.classes,
    required this.students,
    required this.staff,
  });

  final User? user;
  final List<Room> rooms;
  final List<RoomBooking> bookings;
  final List<SeatingPlan> plans;
  final List<ClassRoom> classes;
  final List<Student> students;
  final List<User> staff;
}
