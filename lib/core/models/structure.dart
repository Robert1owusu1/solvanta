import 'school_term.dart';
import 'student.dart';

/// Structure & people (parity Phase 1).
///
/// These models mirror the server's configuration tables. Unlike the offline
/// class/student mirror they are read straight from the API: a school year, a
/// staff allocation or a guardian link is shared by every device, so a local
/// copy could silently disagree with the school.

class AcademicYear {
  final String id;
  final String name;
  final String startDate;
  final String endDate;
  final bool current;
  final List<SchoolTerm> terms;

  const AcademicYear({
    required this.id,
    required this.name,
    required this.startDate,
    required this.endDate,
    required this.current,
    required this.terms,
  });

  factory AcademicYear.fromJson(Map<String, dynamic> json) => AcademicYear(
    id: (json['id'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    startDate: (json['startDate'] ?? '') as String,
    endDate: (json['endDate'] ?? '') as String,
    current: json['current'] == true,
    terms: [
      for (final t in (json['terms'] ?? const []) as List)
        SchoolTerm.fromJson((t as Map).cast<String, dynamic>()),
    ],
  );

  Map<String, dynamic> toJson() => {
    if (id.isNotEmpty) 'id': id,
    'name': name,
    'startDate': startDate,
    'endDate': endDate,
    'terms': [for (final t in terms) t.toJson()],
  };

  String get label => name;
}

class ClassSubject {
  final String classId;
  final String subjectId;
  final String academicYearId;

  const ClassSubject({
    required this.classId,
    required this.subjectId,
    this.academicYearId = '',
  });

  factory ClassSubject.fromJson(Map<String, dynamic> json) => ClassSubject(
    classId: (json['classId'] ?? '') as String,
    subjectId: (json['subjectId'] ?? '') as String,
    academicYearId: (json['academicYearId'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    'classId': classId,
    'subjectId': subjectId,
    if (academicYearId.isNotEmpty) 'academicYearId': academicYearId,
  };
}

class Department {
  final String id;
  final String name;
  final String headUserId;
  final List<String> subjectIds;
  final String notes;

  const Department({
    required this.id,
    required this.name,
    this.headUserId = '',
    this.subjectIds = const [],
    this.notes = '',
  });

  factory Department.fromJson(Map<String, dynamic> json) => Department(
    id: (json['id'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    headUserId: (json['headUserId'] ?? '') as String,
    subjectIds: [
      for (final s in (json['subjectIds'] ?? const []) as List) s as String,
    ],
    notes: (json['notes'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    if (id.isNotEmpty) 'id': id,
    'name': name,
    if (headUserId.isNotEmpty) 'headUserId': headUserId,
    'subjectIds': subjectIds,
    if (notes.isNotEmpty) 'notes': notes,
  };
}

class StaffAssignment {
  final String id;
  final String userId;
  final String classId;
  final String subjectId;
  final String academicYearId;
  final String term;
  final bool isMainTeacher;

  const StaffAssignment({
    required this.id,
    required this.userId,
    required this.classId,
    required this.subjectId,
    this.academicYearId = '',
    this.term = '',
    this.isMainTeacher = false,
  });

  factory StaffAssignment.fromJson(Map<String, dynamic> json) =>
      StaffAssignment(
        id: (json['id'] ?? '') as String,
        userId: (json['userId'] ?? '') as String,
        classId: (json['classId'] ?? '') as String,
        subjectId: (json['subjectId'] ?? '') as String,
        academicYearId: (json['academicYearId'] ?? '') as String,
        term: (json['term'] ?? '') as String,
        isMainTeacher: json['isMainTeacher'] == true,
      );

  Map<String, dynamic> toJson() => {
    'userId': userId,
    'classId': classId,
    'subjectId': subjectId,
    if (academicYearId.isNotEmpty) 'academicYearId': academicYearId,
    if (term.isNotEmpty) 'term': term,
    'isMainTeacher': isMainTeacher,
  };
}

/// One guardian-link request as the server returns it. For a parent the server
/// omits [studentFound]; only a leader sees it.
class GuardianLinkRequest {
  final String id;
  final String parentUserId;
  final String studentId;
  final String relation;
  final String note;
  final String status;
  final bool studentFound;
  final String decidedBy;
  final String decidedAt;
  final String createdAt;

  const GuardianLinkRequest({
    required this.id,
    required this.parentUserId,
    required this.studentId,
    this.relation = '',
    this.note = '',
    this.status = 'pending',
    this.studentFound = false,
    this.decidedBy = '',
    this.decidedAt = '',
    this.createdAt = '',
  });

  factory GuardianLinkRequest.fromJson(Map<String, dynamic> json) =>
      GuardianLinkRequest(
        id: (json['id'] ?? '') as String,
        parentUserId: (json['parentUserId'] ?? '') as String,
        studentId: (json['studentId'] ?? '') as String,
        relation: (json['relation'] ?? '') as String,
        note: (json['note'] ?? '') as String,
        status: (json['status'] ?? 'pending') as String,
        studentFound: json['studentFound'] == true,
        decidedBy: (json['decidedBy'] ?? '') as String,
        decidedAt: (json['decidedAt'] ?? '') as String,
        createdAt: (json['createdAt'] ?? '') as String,
      );

  bool get isPending => status == 'pending';
  bool get isApproved => status == 'approved';
}

/// A parent account and the children currently linked to it.
class Guardian {
  final String userId;
  final String name;
  final String email;
  final String phone;
  final List<String> studentIds;
  final List<Student> students;

  const Guardian({
    required this.userId,
    required this.name,
    required this.email,
    this.phone = '',
    this.studentIds = const [],
    this.students = const [],
  });

  factory Guardian.fromJson(Map<String, dynamic> json) => Guardian(
    userId: (json['userId'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    email: (json['email'] ?? '') as String,
    phone: (json['phone'] ?? '') as String,
    studentIds: [
      for (final s in (json['studentIds'] ?? const []) as List) s as String,
    ],
    students: [
      for (final s in (json['students'] ?? const []) as List)
        Student.fromJson((s as Map).cast<String, dynamic>()),
    ],
  );
}
