import 'package:flutter/material.dart';

import '../../core/models/class_room.dart';
import '../../core/models/role.dart';
import '../../core/models/school_event.dart';
import '../../core/models/user.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'events_repository.dart';

/// Creates or edits an event. Leaders may post to the whole school; teachers
/// and staff post to a class they work with. A reply-requesting event can carry
/// a short form and a deadline.
class EventBuilderScreen extends StatefulWidget {
  const EventBuilderScreen({
    super.key,
    required this.classes,
    required this.user,
    this.existing,
  });

  final List<ClassRoom> classes;
  final User user;
  final SchoolEvent? existing;

  @override
  State<EventBuilderScreen> createState() => _EventBuilderScreenState();
}

class _EventBuilderScreenState extends State<EventBuilderScreen> {
  late final TextEditingController _title;
  late final TextEditingController _description;
  late final TextEditingController _location;
  late final TextEditingController _start;
  late final TextEditingController _end;
  late DateTime _date;
  late bool _schoolWide;
  late String _classId;
  late bool _requiresRsvp;
  DateTime? _deadline;
  late List<_QuestionEdit> _questions;

  @override
  void initState() {
    super.initState();
    final existing = widget.existing;
    _title = TextEditingController(text: existing?.title ?? '');
    _description = TextEditingController(text: existing?.description ?? '');
    _location = TextEditingController(text: existing?.location ?? '');
    _start = TextEditingController(text: existing?.start ?? '09:00');
    _end = TextEditingController(text: existing?.end ?? '');
    _date = DateTime.tryParse(existing?.date ?? '') ?? _plusDays(7);
    _schoolWide = existing?.isSchoolWide ?? false;
    _classId =
        existing?.classId ??
        (widget.classes.isNotEmpty ? widget.classes.first.id : '');
    _requiresRsvp = existing?.requiresRsvp ?? false;
    _deadline = DateTime.tryParse(existing?.rsvpDeadline ?? '');
    _questions = [
      for (final q in existing?.questions ?? const <EventQuestion>[])
        _QuestionEdit(
          id: q.id,
          controller: TextEditingController(text: q.prompt),
        ),
    ];
  }

  @override
  void dispose() {
    _title.dispose();
    _description.dispose();
    _location.dispose();
    _start.dispose();
    _end.dispose();
    for (final c in _questions) {
      c.controller.dispose();
    }
    super.dispose();
  }

  DateTime _plusDays(int days) {
    final now = DateTime.now();
    return DateTime(now.year, now.month, now.day).add(Duration(days: days));
  }

  String _iso(DateTime d) {
    String two(int v) => v.toString().padLeft(2, '0');
    return '${d.year}-${two(d.month)}-${two(d.day)}';
  }

  bool get _leader =>
      widget.user.isSchoolLeader || widget.user.role == AppRole.superAdmin;

  Future<void> _pickDate({required bool deadline}) async {
    final picked = await showDatePicker(
      context: context,
      initialDate: deadline ? (_deadline ?? _date) : _date,
      firstDate: DateTime.now().subtract(const Duration(days: 365)),
      lastDate: DateTime.now().add(const Duration(days: 730)),
    );
    if (picked == null) return;
    setState(() {
      if (deadline) {
        _deadline = picked;
      } else {
        _date = picked;
      }
    });
  }

  Future<void> _save() async {
    final title = _title.text.trim();
    if (title.isEmpty) {
      svSnack(context, 'Give the event a title.', error: true);
      return;
    }
    if (!_schoolWide && _classId.isEmpty) {
      svSnack(context, 'Choose the class this event is for.', error: true);
      return;
    }
    if (_start.text.trim().isEmpty) {
      svSnack(context, 'Add a start time (HH:MM).', error: true);
      return;
    }
    if (_requiresRsvp && _deadline != null && _deadline!.isAfter(_date)) {
      svSnack(
        context,
        'The reply deadline cannot be after the event.',
        error: true,
      );
      return;
    }
    final existing = widget.existing;
    final event = SchoolEvent(
      id: existing?.id ?? 'EVT-${DateTime.now().millisecondsSinceEpoch}',
      title: title,
      description: _description.text.trim(),
      date: _iso(_date),
      start: _start.text.trim(),
      end: _end.text.trim(),
      location: _location.text.trim(),
      audience: _schoolWide ? 'school' : 'class',
      classId: _schoolWide ? '' : _classId,
      requiresRsvp: _requiresRsvp,
      rsvpDeadline: _requiresRsvp && _deadline != null ? _iso(_deadline!) : '',
      questions: _requiresRsvp
          ? [
              for (final q in _questions)
                if (q.controller.text.trim().isNotEmpty)
                  EventQuestion(id: q.id, prompt: q.controller.text.trim()),
            ]
          : const [],
      status: existing?.status ?? 'open',
      createdById: existing?.createdById ?? widget.user.id,
      createdByName: existing?.createdByName ?? widget.user.name,
      createdAt: existing?.createdAt ?? '',
    );
    await EventsRepository().upsertEvent(event);
    if (!mounted) return;
    Navigator.pop(context, true);
  }

  @override
  Widget build(BuildContext context) {
    final existing = widget.existing;
    return Scaffold(
      appBar: SvScreenHeader(
        title: existing == null ? 'New event' : 'Edit event',
        subtitle: 'School or class event with replies',
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 110),
        children: [
          const SvSectionTitle('Event'),
          TextField(
            controller: _title,
            textCapitalization: TextCapitalization.words,
            decoration: const InputDecoration(
              labelText: 'Title',
              hintText: 'e.g. JHS2 trip to Kakum',
              border: OutlineInputBorder(),
            ),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _description,
            minLines: 2,
            maxLines: 4,
            textCapitalization: TextCapitalization.sentences,
            decoration: const InputDecoration(
              labelText: 'Details (optional)',
              border: OutlineInputBorder(),
            ),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              Expanded(
                child: OutlinedButton.icon(
                  onPressed: () => _pickDate(deadline: false),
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
                    labelText: 'End (optional)',
                    border: OutlineInputBorder(),
                    isDense: true,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _location,
            textCapitalization: TextCapitalization.words,
            decoration: const InputDecoration(
              labelText: 'Place (optional)',
              border: OutlineInputBorder(),
            ),
          ),
          const SizedBox(height: 20),
          const SvSectionTitle('Who is it for?'),
          if (_leader)
            SegmentedButton<bool>(
              segments: const [
                ButtonSegment(value: false, label: Text('One class')),
                ButtonSegment(value: true, label: Text('Whole school')),
              ],
              selected: {_schoolWide},
              onSelectionChanged: (v) => setState(() => _schoolWide = v.first),
            )
          else
            Text(
              'You can post to the classes you work with.',
              style: TextStyle(fontSize: 12, color: AppColors.muted),
            ),
          if (!_schoolWide) ...[
            const SizedBox(height: 10),
            DropdownButtonFormField<String>(
              initialValue: _classId.isEmpty ? null : _classId,
              isExpanded: true,
              decoration: const InputDecoration(
                labelText: 'Class',
                border: OutlineInputBorder(),
              ),
              items: [
                for (final c in widget.classes)
                  DropdownMenuItem(value: c.id, child: Text(c.displayName)),
                if (_classId.isNotEmpty &&
                    !widget.classes.any((c) => c.id == _classId))
                  DropdownMenuItem(
                    value: _classId,
                    child: Text('Saved class ($_classId)'),
                  ),
              ],
              onChanged: (v) => setState(() => _classId = v ?? _classId),
            ),
          ],
          const SizedBox(height: 20),
          const SvSectionTitle('Replies & form'),
          SwitchListTile(
            contentPadding: EdgeInsets.zero,
            value: _requiresRsvp,
            onChanged: (v) => setState(() => _requiresRsvp = v),
            title: const Text('Ask families to reply'),
            subtitle: const Text(
              'Going / not going, guests and any questions below.',
            ),
          ),
          if (_requiresRsvp) ...[
            const SizedBox(height: 6),
            OutlinedButton.icon(
              onPressed: () => _pickDate(deadline: true),
              icon: const Icon(Icons.event_busy, size: 16),
              label: Text(
                _deadline == null
                    ? 'Set a reply deadline (optional)'
                    : 'Reply by ${MaterialLocalizations.of(context).formatMediumDate(_deadline!)}',
              ),
            ),
            const SizedBox(height: 14),
            Row(
              children: [
                const Text(
                  'Questions',
                  style: TextStyle(fontWeight: FontWeight.w700),
                ),
                const Spacer(),
                TextButton.icon(
                  onPressed: () => setState(
                    () => _questions.add(
                      _QuestionEdit(
                        id: 'EVQ-${DateTime.now().microsecondsSinceEpoch}',
                        controller: TextEditingController(),
                      ),
                    ),
                  ),
                  icon: const Icon(Icons.add, size: 16),
                  label: const Text('Add'),
                ),
              ],
            ),
            if (_questions.isEmpty)
              Text(
                'No questions — a plain going / not going reply.',
                style: TextStyle(fontSize: 12, color: AppColors.muted),
              )
            else
              for (var i = 0; i < _questions.length; i++)
                Padding(
                  padding: const EdgeInsets.only(bottom: 8),
                  child: Row(
                    children: [
                      Expanded(
                        child: TextField(
                          controller: _questions[i].controller,
                          textCapitalization: TextCapitalization.sentences,
                          decoration: InputDecoration(
                            labelText: 'Question ${i + 1}',
                            hintText: 'e.g. Any allergies?',
                            border: const OutlineInputBorder(),
                            isDense: true,
                          ),
                        ),
                      ),
                      IconButton(
                        tooltip: 'Remove question',
                        onPressed: () => setState(() {
                          _questions.removeAt(i).controller.dispose();
                        }),
                        icon: const Icon(Icons.close),
                      ),
                    ],
                  ),
                ),
          ],
        ],
      ),
      bottomNavigationBar: SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
          child: FilledButton.icon(
            onPressed: _save,
            icon: const Icon(Icons.event_available),
            label: Text(existing == null ? 'Publish event' : 'Save changes'),
          ),
        ),
      ),
    );
  }
}

/// A question being edited, keeping its stable id so an answer written against
/// the current prompt does not move to a different question when the list is
/// reordered.
class _QuestionEdit {
  _QuestionEdit({required this.id, required this.controller});

  final String id;
  final TextEditingController controller;
}
