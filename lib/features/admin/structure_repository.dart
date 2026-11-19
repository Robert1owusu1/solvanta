import '../../core/api/api_client.dart';
import '../../core/models/class_room.dart';
import '../../core/models/structure.dart';
import '../../core/models/user.dart';

/// Server-only access to the Phase 1 structure & people endpoints.
///
/// Every write passes `offlineQueue: false`: a school year, an allocation or a
/// guardian link is shared configuration, and queuing it would let two devices
/// create conflicting versions of the same school year. Reads and writes fail
/// loudly instead, so the screens can show "connect to the server".
class StructureRepository {
  StructureRepository({ApiClient? client}) : _api = client ?? ApiClient();

  final ApiClient _api;

  Future<dynamic> _write(String method, String path, [Object? body]) =>
      _api.request(method, path, body: body, offlineQueue: false);

  // --- Academic years ---

  Future<List<AcademicYear>> academicYears() async => [
    for (final r in await _api.get('/api/academic/years') as List)
      AcademicYear.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<AcademicYear> createAcademicYear(Map<String, dynamic> body) async =>
      AcademicYear.fromJson(
        ((await _write('POST', '/api/academic/years', body)) as Map)
            .cast<String, dynamic>(),
      );

  Future<void> updateAcademicYear(String id, Map<String, dynamic> body) =>
      _write('PUT', '/api/academic/years/$id', body);

  Future<void> deleteAcademicYear(String id) =>
      _write('DELETE', '/api/academic/years/$id');

  Future<void> activateAcademicYear(String id) =>
      _write('POST', '/api/academic/years/$id/activate');

  Future<AcademicYear> rolloverAcademicYear(
    String id,
    Map<String, dynamic> body,
  ) async => AcademicYear.fromJson(
    ((await _write('POST', '/api/academic/years/$id/rollover', body)) as Map)
        .cast<String, dynamic>(),
  );

  // --- Class ↔ subject and departments ---

  Future<List<ClassSubject>> classSubjects() async => [
    for (final r in await _api.get('/api/structure/classes-subjects') as List)
      ClassSubject.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<void> addClassSubject(ClassSubject cs) => _write(
    'PUT',
    '/api/structure/classes/${cs.classId}/subjects/${cs.subjectId}',
    {'academicYearId': cs.academicYearId},
  );

  Future<void> removeClassSubject(ClassSubject cs) => _write(
    'DELETE',
    '/api/structure/classes/${cs.classId}/subjects/${cs.subjectId}'
        '${cs.academicYearId.isEmpty ? '' : '?year=${cs.academicYearId}'}',
  );

  Future<List<Department>> departments() async => [
    for (final r in await _api.get('/api/structure/departments') as List)
      Department.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<void> saveDepartment(Department d) => d.id.isEmpty
      ? _write('POST', '/api/structure/departments', d.toJson())
      : _write('PUT', '/api/structure/departments/${d.id}', d.toJson());

  Future<void> deleteDepartment(String id) =>
      _write('DELETE', '/api/structure/departments/$id');

  // --- Staff allocations ---

  Future<List<StaffAssignment>> staffAssignments() async => [
    for (final r in await _api.get('/api/staff/assignments') as List)
      StaffAssignment.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<void> saveAssignment(StaffAssignment a) => a.id.isEmpty
      ? _write('POST', '/api/staff/assignments', a.toJson())
      : _write('PUT', '/api/staff/assignments/${a.id}', a.toJson());

  Future<void> deleteAssignment(String id) =>
      _write('DELETE', '/api/staff/assignments/$id');

  // --- Guardians ---

  Future<List<Guardian>> guardians() async => [
    for (final r in await _api.get('/api/students/guardians') as List)
      Guardian.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<List<GuardianLinkRequest>> guardianRequests() async => [
    for (final r in await _api.get('/api/guardian-link-requests') as List)
      GuardianLinkRequest.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<Guardian> myGuardian() async => Guardian.fromJson(
    ((await _api.get('/api/guardians/me')) as Map).cast<String, dynamic>(),
  );

  Future<List<GuardianLinkRequest>> myGuardianRequests() async => [
    for (final r in await _api.get('/api/guardian-link-requests/me') as List)
      GuardianLinkRequest.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<GuardianLinkRequest> requestGuardianLink({
    required String studentId,
    String relation = '',
    String note = '',
  }) async => GuardianLinkRequest.fromJson(
    ((await _write('POST', '/api/guardian-link-requests', {
      'studentId': studentId,
      'relation': relation,
      'note': note,
    })) as Map).cast<String, dynamic>(),
  );

  Future<void> decideGuardianRequest(String id, {required bool approve}) =>
      _write(
        'POST',
        '/api/guardian-link-requests/$id/${approve ? 'approve' : 'reject'}',
      );

  Future<Map<String, dynamic>> bulkGuardians(
    List<Map<String, dynamic>> rows,
  ) async => ((await _write('POST', '/api/guardians/bulk', {
    'guardians': rows,
  })) as Map).cast<String, dynamic>();

  // --- Accounts ---

  Future<List<User>> users() async => [
    for (final r in await _api.get('/api/users') as List)
      User.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<List<User>> bannedUsers() async => [
    for (final r in await _api.get('/api/user/banned') as List)
      User.fromJson((r as Map).cast<String, dynamic>()),
  ];

  Future<Map<String, dynamic>> bulkUsers(
    List<Map<String, dynamic>> rows,
  ) async => ((await _write('POST', '/api/user/register/bulk', {
    'users': rows,
  })) as Map).cast<String, dynamic>();

  Future<void> banUser(
    String id, {
    required String reason,
    String expires = '',
  }) => _write('POST', '/api/user/$id/ban', {
    'reason': reason,
    'expires': expires,
  });

  Future<void> unbanUser(String id) => _write('POST', '/api/user/$id/unban');

  // --- Read-only support data ---

  Future<List<ClassRoom>> classes() async => [
    for (final r in await _api.get('/api/school/classes') as List)
      ClassRoom.fromJson((r as Map).cast<String, dynamic>()),
  ];
}
