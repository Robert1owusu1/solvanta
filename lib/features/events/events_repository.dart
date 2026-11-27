import 'dart:convert';

import '../../core/models/school_event.dart';
import '../../core/storage/phase6_store.dart';
import '../../core/sync/server_sync.dart';

/// Reads and writes school events and the family replies to them, mirroring
/// each change to the backend's `events` and `rsvps` record kinds.
///
/// Events are class-scoped on the server; a reply is pupil-scoped, so a parent
/// only ever pulls their own children's replies while staff pull the roll-up.
class EventsRepository {
  EventsRepository({Phase6Store? store}) : _store = store ?? Phase6Store();

  final Phase6Store _store;

  Future<List<SchoolEvent>> loadEvents() async =>
      (await _store.loadEventsJson()).map(SchoolEvent.fromJson).toList();

  Future<List<EventRsvp>> loadRsvps() async =>
      (await _store.loadRsvpsJson()).map(EventRsvp.fromJson).toList();

  Future<void> saveEvents(List<SchoolEvent> events) async {
    final before = {
      for (final e in await _store.loadEventsJson()) e['id'] as String: e,
    };
    final after = [for (final e in events) e.toJson()];
    await _store.saveEventsJson(after);
    await _mirror('events', before, after);
  }

  Future<void> saveRsvps(List<EventRsvp> rsvps) async {
    final before = {
      for (final r in await _store.loadRsvpsJson()) r['id'] as String: r,
    };
    final after = [for (final r in rsvps) r.toJson()];
    await _store.saveRsvpsJson(after);
    await _mirror('rsvps', before, after);
  }

  Future<void> upsertEvent(SchoolEvent event) async {
    final all = await loadEvents();
    final i = all.indexWhere((e) => e.id == event.id);
    if (i >= 0) {
      all[i] = event;
    } else {
      all.add(event);
    }
    await saveEvents(all);
  }

  Future<void> removeEvent(String id) async {
    final all = await loadEvents();
    await saveEvents([
      for (final e in all)
        if (e.id != id) e,
    ]);
    final rsvps = await loadRsvps();
    await saveRsvps([
      for (final r in rsvps)
        if (r.eventId != id) r,
    ]);
  }

  Future<void> upsertRsvp(EventRsvp rsvp) async {
    final all = await loadRsvps();
    final i = all.indexWhere((r) => r.id == rsvp.id);
    if (i >= 0) {
      all[i] = rsvp;
    } else {
      all.add(rsvp);
    }
    await saveRsvps(all);
  }

  Future<void> removeRsvp(String id) async {
    final all = await loadRsvps();
    await saveRsvps([
      for (final r in all)
        if (r.id != id) r,
    ]);
  }

  /// The reply for one pupil to one event, if the family has already replied.
  Future<EventRsvp?> replyFor(String eventId, String studentId) async {
    for (final r in await loadRsvps()) {
      if (r.eventId == eventId && r.studentId == studentId) return r;
    }
    return null;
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
