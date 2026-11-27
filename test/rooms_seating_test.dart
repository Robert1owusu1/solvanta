import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/models/room.dart';
import 'package:solvanta/core/models/room_booking.dart';
import 'package:solvanta/core/models/seating_plan.dart';
import 'package:solvanta/core/storage/phase6_store.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/rooms/rooms_repository.dart';
import 'package:solvanta/features/rooms/rooms_screen.dart';
import 'package:solvanta/features/rooms/seating_plan_pdf.dart';

Room _room(String id, {String name = 'Main Hall'}) => Room(
  id: id,
  name: name,
  building: 'Block A',
  capacity: 60,
  rows: 6,
  columns: 10,
);

RoomBooking _booking(
  String id, {
  String room = 'ROOM-1',
  String date = '2026-11-25',
  String start = '09:00',
  String end = '11:00',
}) => RoomBooking(
  id: id,
  roomId: room,
  date: date,
  start: start,
  end: end,
  title: 'Maths mock',
);

void main() {
  test('Room JSON round-trips and derives its seat count', () {
    final room = Room.fromJson(_room('ROOM-1').toJson());
    expect(room.name, 'Main Hall');
    expect(room.gridSeats, 60);
    expect(room.seats, 60);
    expect(room.examSeats(1), 30); // every other desk in a 6×10 grid

    final capacityOnly = Room.fromJson(
      _room('ROOM-2').copyWith(capacity: 40, rows: 0, columns: 0).toJson(),
    );
    expect(capacityOnly.examSeats(0), 0);
    expect(capacityOnly.seats, 40);
  });

  test('RoomBooking overlap and conflict use half-open windows', () {
    final first = _booking('A', start: '09:00', end: '11:00');
    // Overlaps from either side.
    expect(_booking('B', start: '10:30', end: '12:00').overlaps(first), isTrue);
    expect(_booking('C', start: '08:00', end: '09:30').overlaps(first), isTrue);
    // Touching at the boundary is free; another room or date is free.
    expect(
      _booking('D', start: '11:00', end: '12:00').overlaps(first),
      isFalse,
    );
    expect(_booking('E', start: '09:00', end: '11:00').overlaps(first), isTrue);
    expect(
      _booking(
        'F',
        room: 'ROOM-2',
        start: '10:00',
        end: '12:00',
      ).overlaps(first),
      isFalse,
    );
    expect(
      _booking(
        'G',
        date: '2026-11-26',
        start: '10:00',
        end: '12:00',
      ).overlaps(first),
      isFalse,
    );
    // The id being edited is not a clash with itself.
    expect(RoomBooking.conflict([first], first), isNull);
    final clash = RoomBooking.conflict([
      first,
    ], _booking('H', start: '10:00', end: '12:00'));
    expect(clash?.id, 'A');
  });

  test('seating positions alternate rows and leave spacing between desks', () {
    final positions = examPositions(2, 6, spacing: 1);
    expect(positions.length, 6);
    expect(
      [for (final p in positions) '${p.row}:${p.column}'],
      ['0:0', '0:2', '0:4', '1:4', '1:2', '1:0'],
    );
    expect(examSeatCount(6, 10, spacing: 1), 30);
    expect(examSeatCount(6, 10, spacing: 0), 60);
    expect(examSeatCount(0, 10), 0);
  });

  test(
    'generated seats mix classes, number uniquely and are deterministic',
    () {
      final candidates = [
        for (var i = 0; i < 4; i++)
          SeatingCandidate(
            id: 'STU-A$i',
            name: 'A Pupil $i',
            classId: 'A',
            admissionNo: 'ADM-A$i',
          ),
        for (var i = 0; i < 4; i++)
          SeatingCandidate(
            id: 'STU-B$i',
            name: 'B Pupil $i',
            classId: 'B',
            admissionNo: 'ADM-B$i',
          ),
      ];
      final seats = generateSeats(
        candidates: candidates,
        rows: 2,
        columns: 8,
        spacing: 1,
        seed: 'exam-1',
      );
      expect(seats.length, 8);
      expect([for (final s in seats) s.number], [1, 2, 3, 4, 5, 6, 7, 8]);
      final positions = {for (final s in seats) '${s.row}:${s.column}'};
      expect(positions.length, seats.length);
      // The first two candidates come from different classes.
      expect(seats[0].classId, isNot(seats[1].classId));

      final again = generateSeats(
        candidates: candidates,
        rows: 2,
        columns: 8,
        spacing: 1,
        seed: 'exam-1',
      );
      expect(
        [for (final s in again) '${s.number}:${s.studentId}'],
        [for (final s in seats) '${s.number}:${s.studentId}'],
      );

      final plan = SeatingPlan(
        id: 'SEAT-1',
        title: 'Maths mock',
        date: '2026-11-25',
        start: '09:00',
        rows: 2,
        columns: 8,
        spacing: 1,
        seats: seats,
      );
      expect(
        plan.seatAt(seats.first.row, seats.first.column)?.studentId,
        seats.first.studentId,
      );
      expect(plan.timeLabel, '09:00');

      expect(
        () => generateSeats(
          candidates: candidates,
          rows: 1,
          columns: 4,
          spacing: 1,
        ),
        throwsArgumentError,
      );
    },
  );

  test(
    'repository stores rooms, bookings and plans, and cleans bookings',
    () async {
      SharedPreferences.setMockInitialValues({});
      final repo = RoomsRepository();

      await repo.upsertRoom(_room('ROOM-1'));
      await repo.upsertRoom(_room('ROOM-2', name: 'Exam Hall'));
      expect((await repo.loadRooms()).map((r) => r.id), ['ROOM-1', 'ROOM-2']);

      await repo.upsertBooking(_booking('A'));
      await repo.upsertBooking(
        _booking('B', room: 'ROOM-2', date: '2026-11-26'),
      );
      expect((await repo.loadBookings()).length, 2);

      final seats = generateSeats(
        candidates: [
          const SeatingCandidate(
            id: 'STU-001',
            name: 'Kojo Owusu',
            classId: 'JHS2A',
          ),
        ],
        rows: 2,
        columns: 4,
        spacing: 1,
        seed: 'x',
      );
      final plan = SeatingPlan(
        id: 'SEAT-1',
        title: 'Maths mock',
        date: '2026-11-25',
        start: '09:00',
        rows: 2,
        columns: 4,
        seats: seats,
      );
      await repo.upsertPlan(plan);
      expect((await repo.loadPlans()).single.title, 'Maths mock');

      await repo.removeRoom('ROOM-1');
      expect((await repo.loadBookings()).map((b) => b.id), ['B']);

      await repo.upsertPlan(
        SeatingPlan(
          id: plan.id,
          title: 'Maths mock (final)',
          date: plan.date,
          start: plan.start,
          rows: plan.rows,
          columns: plan.columns,
          seats: plan.seats,
        ),
      );
      expect((await repo.loadPlans()).single.title, 'Maths mock (final)');
    },
  );

  test('the PDF builds a non-empty document', () async {
    final seats = generateSeats(
      candidates: [
        const SeatingCandidate(
          id: 'STU-001',
          name: 'Kojo Owusu',
          classId: 'JHS2A',
        ),
      ],
      rows: 2,
      columns: 4,
      spacing: 1,
      seed: 'x',
    );
    final plan = SeatingPlan(
      id: 'SEAT-1',
      title: 'Maths mock',
      date: '2026-11-25',
      start: '09:00',
      end: '11:00',
      roomName: 'Main Hall',
      rows: 2,
      columns: 4,
      seats: seats,
      invigilators: const [Invigilator(id: 'T-1', name: 'Ms. Efua')],
    );
    final bytes = await SeatingPlanPdf().build(plan);
    expect(bytes.length, greaterThan(1000));
  });

  testWidgets('rooms screen shows the registry, bookings and plans', (
    tester,
  ) async {
    SharedPreferences.setMockInitialValues({});
    final today = DateTime.now();
    String two(int v) => v.toString().padLeft(2, '0');
    final iso = '${today.year}-${two(today.month)}-${two(today.day)}';

    final store = Phase6Store();
    await store.saveRoomsJson([_room('ROOM-1').toJson()]);
    await store.saveRoomBookingsJson([_booking('A', date: iso).toJson()]);
    final seats = generateSeats(
      candidates: [
        const SeatingCandidate(
          id: 'STU-001',
          name: 'Kojo Owusu',
          classId: 'JHS2A',
        ),
      ],
      rows: 2,
      columns: 4,
      spacing: 1,
      seed: 'x',
    );
    await store.saveSeatingPlansJson([
      SeatingPlan(
        id: 'SEAT-1',
        title: 'End of term paper',
        date: iso,
        start: '09:00',
        rows: 2,
        columns: 4,
        seats: seats,
      ).toJson(),
    ]);

    tester.view.physicalSize = const Size(500, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(theme: AppTheme.light(), home: const RoomsScreen()),
    );
    await tester.pumpAndSettle();

    expect(find.text('Main Hall'), findsOneWidget);
    await tester.tap(find.text('Bookings'));
    await tester.pumpAndSettle();
    expect(find.text('Maths mock'), findsOneWidget);
    await tester.tap(find.text('Seating'));
    await tester.pumpAndSettle();
    expect(find.text('End of term paper'), findsOneWidget);
  });
}
