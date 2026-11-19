import 'package:shared_preferences/shared_preferences.dart';

import '../../features/admin/structure_repository.dart';
import '../api/api_client.dart';
import '../models/class_room.dart';
import '../models/role.dart';
import '../models/user.dart';

/// The classes a signed-in teacher may work in (workflow IT-3).
///
/// The rule mirrors the API's `teacherClassIDs`: the teacher's main class plus
/// every class they hold a staff allocation for. Leaders are never narrowed.
/// The last server answer is cached per account so a device that goes offline
/// after a pull still knows the teacher's classes; with no cache and no
/// network the main class is the fallback, which is the pre-IT-3 behaviour.
abstract final class TeacherScope {
  static String _key(String userId) => 'solvanta.teacher_classes.$userId';

  /// Class ids [user] may open. Empty for a teacher with no main class and no
  /// allocation; every class for a leader.
  static Future<Set<String>> classIds(User user) async {
    final ids = <String>{};
    final main = user.classId ?? '';
    if (main.isNotEmpty) ids.add(main);
    if (user.role != AppRole.teacher) return ids;
    ids.addAll(await _cached(user.id));
    if (!ApiClient.isConfigured) return ids;
    try {
      final rows = await StructureRepository().staffAssignments();
      for (final a in rows) {
        if (a.userId == user.id && a.classId.isNotEmpty) ids.add(a.classId);
      }
      await _save(user.id, ids);
    } catch (_) {
      // Offline or the server is unavailable: keep the cached/main answer.
    }
    return ids;
  }

  /// [all] narrowed to the classes [user] may use. Leaders keep every class.
  static Future<List<ClassRoom>> classesFor(
    User user,
    List<ClassRoom> all,
  ) async {
    if (user.role != AppRole.teacher) return all;
    final ids = await classIds(user);
    return [
      for (final c in all)
        if (ids.contains(c.id)) c,
    ];
  }

  static Future<Set<String>> _cached(String userId) async {
    final prefs = await SharedPreferences.getInstance();
    return (prefs.getStringList(_key(userId)) ?? const []).toSet();
  }

  static Future<void> _save(String userId, Set<String> ids) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setStringList(_key(userId), ids.toList()..sort());
  }
}
