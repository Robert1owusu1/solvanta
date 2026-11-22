import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/models/class_room.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school_event.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/models/user.dart';
import 'package:solvanta/core/storage/local_store.dart';
import 'package:solvanta/core/storage/phase6_store.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/events/events_repository.dart';
import 'package:solvanta/features/events/events_screen.dart';

String _date(int days) {
  final d = DateTime.now().add(Duration(days: days));
  String two(int v) => v.toString().padLeft(2, '0');
  return '${d.year}-${two(d.month)}-${two(d.day)}';
}

SchoolEvent _event({String id = 'EVT-1', bool requiresRsvp = true}) =>
    SchoolEvent(
      id: id,
      title: 'Kakum trip',
      description: 'A day at the national park.',
      date: _date(7),
      start: '06:30',
      end: '17:00',
      location: 'Kakum',
      audience: 'school',
      requiresRsvp: requiresRsvp,
      rsvpDeadline: _date(3),
      questions: const [
        EventQuestion(id: 'EVQ-1', prompt: 'Any allergies?', required: true),
      ],
    );

void main() {
  test('SchoolEvent and EventRsvp JSON round-trip', () {
    final event = SchoolEvent.fromJson(_event().toJson());
    expect(event.title, 'Kakum trip');
    expect(event.isSchoolWide, isTrue);
    expect(event.timeLabel, '06:30 - 17:00');
    expect(event.questions.single.prompt, 'Any allergies?');

    final rsvp = EventRsvp.fromJson(
      const EventRsvp(
        id: 'RSVP-EVT-1-STU-001',
        eventId: 'EVT-1',
        studentId: 'STU-001',
        response: 'going',
        guests: 2,
        answers: {'EVQ-1': 'None'},
      ).toJson(),
    );
    expect(rsvp.isGoing, isTrue);
    expect(rsvp.answers['EVQ-1'], 'None');
    expect(EventRsvp.idFor('EVT-1', 'STU-001'), 'RSVP-EVT-1-STU-001');
  });

  test('repository stores events and replies and cascades a delete', () async {
    SharedPreferences.setMockInitialValues({});
    final repo = EventsRepository();
    await repo.upsertEvent(_event());
    await repo.upsertEvent(_event(id: 'EVT-2', requiresRsvp: false));
    expect((await repo.loadEvents()).length, 2);

    await repo.upsertRsvp(
      const EventRsvp(
        id: 'RSVP-EVT-1-STU-001',
        eventId: 'EVT-1',
        studentId: 'STU-001',
        response: 'going',
      ),
    );
    expect((await repo.replyFor('EVT-1', 'STU-001'))?.isGoing, isTrue);

    // Editing replaces by id rather than duplicating.
    await repo.upsertRsvp(
      const EventRsvp(
        id: 'RSVP-EVT-1-STU-001',
        eventId: 'EVT-1',
        studentId: 'STU-001',
        response: 'not_going',
      ),
    );
    expect((await repo.loadRsvps()).length, 1);
    expect((await repo.replyFor('EVT-1', 'STU-001'))?.isGoing, isFalse);

    await repo.removeEvent('EVT-1');
    expect((await repo.loadEvents()).single.id, 'EVT-2');
    expect(await repo.loadRsvps(), isEmpty);
  });

  testWidgets('a parent replies to an event from the list', (tester) async {
    SharedPreferences.setMockInitialValues({});
    final store = LocalStore();
    await store.saveUsers([
      const User(
        id: 'USR-PRN-001',
        name: 'Ama Owusu',
        email: 'ama@example.com',
        phone: '',
        password: '',
        role: AppRole.parent,
        studentIds: ['STU-001'],
      ),
    ]);
    await store.setSessionUser('USR-PRN-001');
    await store.saveClasses([
      const ClassRoom(id: 'JHS2A', name: 'JHS 2', stream: 'A'),
    ]);
    await store.saveStudents([
      const Student(
        id: 'STU-001',
        firstName: 'Kojo',
        lastName: 'Owusu',
        gender: 'M',
        dateOfBirth: '2012-01-01',
        admissionDate: '2025-09-01',
        admissionNo: 'ADM-001',
        classId: 'JHS2A',
        schoolId: 'SCH-001',
        status: 'Active',
        parentUserId: 'USR-PRN-001',
      ),
    ]);
    await Phase6Store().saveEventsJson([_event().toJson()]);

    tester.view.physicalSize = const Size(500, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(theme: AppTheme.light(), home: const EventsScreen()),
    );
    await tester.pumpAndSettle();
    expect(find.text('Kakum trip'), findsOneWidget);

    await tester.tap(find.text('Kakum trip'));
    await tester.pumpAndSettle();
    expect(find.text('Your reply'), findsOneWidget);
    expect(find.text('Kojo Owusu'), findsOneWidget);

    await tester.tap(find.widgetWithText(FilledButton, 'Reply'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Not going'));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(FilledButton, 'Send reply'));
    await tester.pumpAndSettle();

    final reply = await EventsRepository().replyFor('EVT-1', 'STU-001');
    expect(reply, isNotNull);
    expect(reply!.isGoing, isFalse);
    expect(find.text('Your reply'), findsOneWidget);
  });
}
