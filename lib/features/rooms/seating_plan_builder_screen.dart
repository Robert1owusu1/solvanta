import 'package:flutter/material.dart';

import '../../core/models/class_room.dart';
import '../../core/models/room.dart';
import '../../core/models/room_booking.dart';
import '../../core/models/seating_plan.dart';
import '../../core/models/student.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'rooms_repository.dart';
import 'seating_grid.dart';

/// Builds or edits one exam seating plan: choose a room and classes, set the
/// grid and spacing, generate the chart, add invigilators and save.
///
/// The generator is deterministic, so editing the invigilators keeps the same
/// seats; changing the room, layout or classes regenerates the chart.
class SeatingPlanBuilderScreen extends StatefulWidget {
  const SeatingPlanBuilderScreen({
    super.key,
    required this.rooms,
    required this.classes,
    required this.students,
    required this.staff,
    this.existing,
    this.createdById = '',
    this.createdByName = '',
  });

  final List<Room> rooms;
  final List<ClassRoom> classes;
  final List<Student> students;
  final List<User> staff;
  final SeatingPlan? existing;
  final String createdById;
  final String createdByName;

  @override
  State<SeatingPlanBuilderScreen> createState() =>
      _SeatingPlanBuilderScreenState();
}

class _SeatingPlanBuilderScreenState extends State<SeatingPlanBuilderScreen> {
  late final TextEditingController _title;
  late final TextEditingController _start;
  late final TextEditingController _end;
  late final TextEditingController _roomName;
  late final TextEditingController _rowsCtrl;
  late final TextEditingController _colsCtrl;
  late DateTime _date;
  late String _roomId;
  late Set<String> _classIds;
  late Map<String, String> _invigilators;
  late int _spacing;
  late List<Seat> _seats;
  bool _dirty = false;

  @override
  void initState() {
    super.initState();
    final existing = widget.existing;
    final initialRoom = existing != null
        ? null
        : (widget.rooms.isNotEmpty ? widget.rooms.first : null);
    _title = TextEditingController(text: existing?.title ?? '');
    _start = TextEditingController(text: existing?.start ?? '09:00');
    _end = TextEditingController(text: existing?.end ?? '11:00');
    _roomName = TextEditingController(
      text: existing?.roomName ?? initialRoom?.name ?? '',
    );
    _rowsCtrl = TextEditingController(
      text: '${existing?.rows ?? initialRoom?.rows ?? 6}',
    );
    _colsCtrl = TextEditingController(
      text: '${existing?.columns ?? initialRoom?.columns ?? 6}',
    );
    _date = DateTime.tryParse(existing?.date ?? '') ?? _plusDays(7);
    _roomId = existing != null ? existing.roomId : (initialRoom?.id ?? '');
    _classIds = {...?existing?.classIds};
    _invigilators = {
      for (final i in existing?.invigilators ?? const <Invigilator>[])
        i.id: i.name,
    };
    _spacing = existing?.spacing ?? 1;
    _seats = existing != null ? [...existing.seats] : _buildSeats();
    if (existing == null) _dirty = true;
  }

  @override
  void dispose() {
    _title.dispose();
    _start.dispose();
    _end.dispose();
    _roomName.dispose();
    _rowsCtrl.dispose();
    _colsCtrl.dispose();
    super.dispose();
  }

  Room? _roomFor(String id) {
    for (final room in widget.rooms) {
      if (room.id == id) return room;
    }
    return null;
  }

  DateTime _plusDays(int days) {
    final now = DateTime.now();
    return DateTime(now.year, now.month, now.day).add(Duration(days: days));
  }

  String get _dateIso {
    String two(int v) => v.toString().padLeft(2, '0');
    return '${_date.year}-${two(_date.month)}-${two(_date.day)}';
  }

  int get _rows => (int.tryParse(_rowsCtrl.text) ?? 0).clamp(1, 60).toInt();
  int get _cols => (int.tryParse(_colsCtrl.text) ?? 0).clamp(1, 60).toInt();

  List<SeatingCandidate> get _candidates => [
    for (final s in widget.students)
      if (s.status == 'Active' && _classIds.contains(s.classId))
        SeatingCandidate(
          id: s.id,
          name: s.fullName,
          classId: s.classId,
          admissionNo: s.admissionNo,
        ),
  ];

  int get _capacity => examSeatCount(_rows, _cols, spacing: _spacing);

  void _regenerate({bool markDirty = true}) {
    final seats = _buildSeats();
    setState(() {
      _seats = seats;
      _dirty = markDirty || _dirty;
    });
  }

  List<Seat> _buildSeats() {
    final candidates = _candidates;
    final capacity = _capacity;
    if (candidates.isEmpty || candidates.length > capacity) return const [];
    return generateSeats(
      candidates: candidates,
      rows: _rows,
      columns: _cols,
      spacing: _spacing,
      seed:
          '$_dateIso|$_roomId|'
          '${(_classIds.toList()..sort()).join(',')}|$_rows|$_cols|$_spacing',
    );
  }

  Future<void> _pickDate() async {
    final picked = await showDatePicker(
      context: context,
      initialDate: _date,
      firstDate: DateTime.now().subtract(const Duration(days: 365)),
      lastDate: DateTime.now().add(const Duration(days: 365 * 2)),
    );
    if (picked == null) return;
    setState(() => _date = picked);
    _regenerate();
  }

  Future<void> _save() async {
    final title = _title.text.trim();
    if (title.isEmpty) {
      svSnack(context, 'Give the exam a title.', error: true);
      return;
    }
    if (_classIds.isEmpty) {
      svSnack(context, 'Choose at least one class.', error: true);
      return;
    }
    if (_roomId.isEmpty && _roomName.text.trim().isEmpty) {
      svSnack(context, 'Choose a room or type its name.', error: true);
      return;
    }
    final start = _start.text.trim();
    if (RoomBooking.minutes(start) == null) {
      svSnack(context, 'Start time must be HH:MM.', error: true);
      return;
    }
    final end = _end.text.trim();
    if (end.isNotEmpty && RoomBooking.minutes(end) == null) {
      svSnack(context, 'End time must be HH:MM.', error: true);
      return;
    }
    final candidates = _candidates;
    if (candidates.isEmpty) {
      svSnack(
        context,
        'No active students in the chosen classes.',
        error: true,
      );
      return;
    }
    if (candidates.length > _capacity) {
      svSnack(
        context,
        '${candidates.length} candidates do not fit in $_capacity seats. '
        'Add rows/columns or reduce the spacing.',
        error: true,
      );
      return;
    }
    if (_dirty || _seats.isEmpty) {
      _regenerate(markDirty: false);
      if (_seats.isEmpty) return;
    }
    final existing = widget.existing;
    final room = _roomFor(_roomId);
    final plan = SeatingPlan(
      id: existing?.id ?? 'SEAT-${DateTime.now().millisecondsSinceEpoch}',
      title: title,
      date: _dateIso,
      start: start,
      end: end,
      roomId: _roomId,
      roomName: room?.name ?? _roomName.text.trim(),
      classIds: _classIds.toList()..sort(),
      rows: _rows,
      columns: _cols,
      spacing: _spacing,
      seats: _seats,
      invigilators: [
        for (final e in _invigilators.entries)
          Invigilator(id: e.key, name: e.value),
      ],
      status: existing?.status ?? 'draft',
      createdById: existing?.createdById ?? widget.createdById,
      createdByName: existing?.createdByName ?? widget.createdByName,
      createdAt: existing?.createdAt ?? '',
    );
    await RoomsRepository().upsertPlan(plan);
    if (!mounted) return;
    Navigator.pop(context, true);
  }

  @override
  Widget build(BuildContext context) {
    final existing = widget.existing;
    final candidates = _candidates;
    final tooMany = candidates.length > _capacity;
    return Scaffold(
      appBar: SvScreenHeader(
        title: existing == null ? 'New seating plan' : 'Edit seating plan',
        subtitle: 'Exam hall, layout & invigilators',
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 110),
        children: [
          const SvSectionTitle('Exam'),
          TextField(
            controller: _title,
            textCapitalization: TextCapitalization.words,
            decoration: const InputDecoration(
              labelText: 'Exam title',
              hintText: 'e.g. End of Term Mathematics',
              border: OutlineInputBorder(),
            ),
            onChanged: (_) => _regenerate(),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: _pickDate,
                  icon: const Icon(Icons.calendar_today, size: 16),
                  label: Text(
                    MaterialLocalizations.of(context).formatMediumDate(_date),
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: TextField(
                  controller: _start,
                  decoration: const InputDecoration(
                    labelText: 'Start (HH:MM)',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: TextField(
                  controller: _end,
                  decoration: const InputDecoration(
                    labelText: 'End (HH:MM)',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 20),
          const SvSectionTitle('Room & layout'),
          DropdownButtonFormField<String>(
            initialValue: _roomId,
            isExpanded: true,
            decoration: const InputDecoration(
              labelText: 'Room',
              border: OutlineInputBorder(),
            ),
            items: [
              const DropdownMenuItem(
                value: '',
                child: Text('No room on file — type a name'),
              ),
              if (_roomId.isNotEmpty && _roomFor(_roomId) == null)
                DropdownMenuItem(
                  value: _roomId,
                  child: Text(
                    _roomName.text.isEmpty ? 'Saved room' : _roomName.text,
                  ),
                ),
              for (final room in widget.rooms)
                DropdownMenuItem(
                  value: room.id,
                  child: Text(
                    '${room.name} · ${room.capacity > 0 ? room.capacity : room.gridSeats} seats',
                  ),
                ),
            ],
            onChanged: (value) {
              setState(() {
                _roomId = value ?? '';
                final room = _roomFor(_roomId);
                if (room != null) {
                  if (room.rows > 0) _rowsCtrl.text = '${room.rows}';
                  if (room.columns > 0) _colsCtrl.text = '${room.columns}';
                  _roomName.text = room.name;
                }
              });
              _regenerate();
            },
          ),
          if (_roomId.isEmpty) ...[
            const SizedBox(height: 12),
            TextField(
              controller: _roomName,
              textCapitalization: TextCapitalization.words,
              decoration: const InputDecoration(
                labelText: 'Room or hall name',
                border: OutlineInputBorder(),
              ),
              onChanged: (_) => _regenerate(),
            ),
          ],
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: TextField(
                  controller: _rowsCtrl,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Rows',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                  onChanged: (_) => _regenerate(),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: TextField(
                  controller: _colsCtrl,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(
                    labelText: 'Desks per row',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                  onChanged: (_) => _regenerate(),
                ),
              ),
              const SizedBox(width: 8),
              Expanded(
                child: DropdownButtonFormField<int>(
                  initialValue: _spacing,
                  decoration: const InputDecoration(
                    labelText: 'Spacing',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                  items: const [
                    DropdownMenuItem(value: 0, child: Text('None')),
                    DropdownMenuItem(value: 1, child: Text('1 desk')),
                    DropdownMenuItem(value: 2, child: Text('2 desks')),
                    DropdownMenuItem(value: 3, child: Text('3 desks')),
                  ],
                  onChanged: (value) {
                    _spacing = value ?? 0;
                    _regenerate();
                  },
                ),
              ),
            ],
          ),
          const SizedBox(height: 6),
          Text(
            'This layout holds $_capacity candidates'
            '${tooMany ? ' · ${candidates.length} selected' : ''}',
            style: TextStyle(
              fontSize: 12,
              color: tooMany ? AppColors.danger : AppColors.muted,
            ),
          ),
          const SizedBox(height: 20),
          const SvSectionTitle('Classes'),
          Wrap(
            spacing: 8,
            runSpacing: 4,
            children: [
              for (final c in widget.classes)
                FilterChip(
                  label: Text(c.displayName),
                  selected: _classIds.contains(c.id),
                  onSelected: (on) {
                    setState(() {
                      if (on) {
                        _classIds.add(c.id);
                      } else {
                        _classIds.remove(c.id);
                      }
                    });
                    _regenerate();
                  },
                ),
            ],
          ),
          const SizedBox(height: 8),
          Text(
            '${candidates.length} active candidate(s) across the chosen classes',
            style: TextStyle(fontSize: 12, color: AppColors.muted),
          ),
          const SizedBox(height: 20),
          const SvSectionTitle('Invigilators'),
          if (widget.staff.isEmpty)
            Text(
              'No staff accounts to choose from.',
              style: TextStyle(color: AppColors.muted),
            )
          else
            Wrap(
              spacing: 8,
              runSpacing: 4,
              children: [
                for (final s in widget.staff)
                  FilterChip(
                    label: Text(s.name),
                    selected: _invigilators.containsKey(s.id),
                    onSelected: (on) => setState(() {
                      if (on) {
                        _invigilators[s.id] = s.name;
                      } else {
                        _invigilators.remove(s.id);
                      }
                    }),
                  ),
              ],
            ),
          const SizedBox(height: 20),
          const SvSectionTitle('Seating preview'),
          if (_seats.isEmpty)
            Text(
              candidates.isEmpty
                  ? 'Choose classes to generate the seating.'
                  : 'Not enough seats for ${candidates.length} candidates. '
                        'Increase the grid or lower the spacing.',
              style: TextStyle(
                color: candidates.isEmpty ? AppColors.muted : AppColors.danger,
              ),
            )
          else
            Card(
              child: Padding(
                padding: const EdgeInsets.all(10),
                child: SeatGrid(
                  plan: SeatingPlan(
                    id: 'preview',
                    title: _title.text,
                    date: _dateIso,
                    start: _start.text,
                    rows: _rows,
                    columns: _cols,
                    spacing: _spacing,
                    seats: _seats,
                  ),
                ),
              ),
            ),
        ],
      ),
      bottomNavigationBar: SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
          child: FilledButton.icon(
            onPressed: _save,
            icon: const Icon(Icons.event_seat),
            label: Text(
              existing == null ? 'Save seating plan' : 'Save changes',
            ),
          ),
        ),
      ),
    );
  }
}
