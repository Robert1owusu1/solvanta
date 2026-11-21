import 'dart:convert';

import '../../core/models/room.dart';
import '../../core/models/room_booking.dart';
import '../../core/models/seating_plan.dart';
import '../../core/storage/phase6_store.dart';
import '../../core/sync/server_sync.dart';

/// Reads and writes the school's rooms, room bookings and exam seating plans,
/// mirroring every change to the backend's `rooms`, `room_bookings` and
/// `seating_plans` record kinds — the same offline-first pattern as the
/// timetable and cover planner.
///
/// Only changes are sent: an unchanged row is not re-uploaded, so editing one
/// room never rewrites the whole registry.
class RoomsRepository {
  RoomsRepository({Phase6Store? store}) : _store = store ?? Phase6Store();

  final Phase6Store _store;

  Future<List<Room>> loadRooms() async =>
      (await _store.loadRoomsJson()).map(Room.fromJson).toList();

  Future<List<RoomBooking>> loadBookings() async =>
      (await _store.loadRoomBookingsJson()).map(RoomBooking.fromJson).toList();

  Future<List<SeatingPlan>> loadPlans() async =>
      (await _store.loadSeatingPlansJson()).map(SeatingPlan.fromJson).toList();

  Future<void> upsertRoom(Room room) async {
    final all = await loadRooms();
    await saveRooms(_replace(all, room, (r) => r.id));
  }

  Future<void> removeRoom(String id) async {
    final all = await loadRooms();
    await saveRooms([
      for (final r in all)
        if (r.id != id) r,
    ]);
    // A removed room must not leave bookings pointing at nothing.
    final bookings = await loadBookings();
    await saveBookings([
      for (final b in bookings)
        if (b.roomId != id) b,
    ]);
  }

  Future<void> saveRooms(List<Room> rooms) async {
    final before = {
      for (final r in await _store.loadRoomsJson()) r['id'] as String: r,
    };
    final after = [for (final r in rooms) r.toJson()];
    await _store.saveRoomsJson(after);
    await _mirror('rooms', before, after);
  }

  Future<void> upsertBooking(RoomBooking booking) async {
    final all = await loadBookings();
    await saveBookings(_replace(all, booking, (b) => b.id));
  }

  Future<void> removeBooking(String id) async {
    final all = await loadBookings();
    await saveBookings([
      for (final b in all)
        if (b.id != id) b,
    ]);
  }

  Future<void> saveBookings(List<RoomBooking> bookings) async {
    final before = {
      for (final b in await _store.loadRoomBookingsJson()) b['id'] as String: b,
    };
    final after = [for (final b in bookings) b.toJson()];
    await _store.saveRoomBookingsJson(after);
    await _mirror('room_bookings', before, after);
  }

  Future<void> upsertPlan(SeatingPlan plan) async {
    final all = await loadPlans();
    await savePlans(_replace(all, plan, (p) => p.id));
  }

  Future<void> removePlan(String id) async {
    final all = await loadPlans();
    await savePlans([
      for (final p in all)
        if (p.id != id) p,
    ]);
  }

  Future<void> savePlans(List<SeatingPlan> plans) async {
    final before = {
      for (final p in await _store.loadSeatingPlansJson()) p['id'] as String: p,
    };
    final after = [for (final p in plans) p.toJson()];
    await _store.saveSeatingPlansJson(after);
    await _mirror('seating_plans', before, after);
  }

  List<T> _replace<T>(List<T> all, T item, String Function(T) id) {
    final index = all.indexWhere((x) => id(x) == id(item));
    if (index >= 0) {
      all[index] = item;
    } else {
      all.add(item);
    }
    return all;
  }

  Future<void> _mirror(
    String kind,
    Map<String, dynamic> before,
    List<Map<String, dynamic>> after,
  ) async {
    final sync = ServerSync.instance;
    if (!sync.enabled) return;
    for (final row in after) {
      final id = row['id'] as String;
      if (jsonEncode(before.remove(id)) != jsonEncode(row)) {
        await sync.send('PUT', '/api/records/$kind/$id', body: row);
      }
    }
    for (final id in before.keys) {
      await sync.send('DELETE', '/api/records/$kind/$id');
    }
  }
}
