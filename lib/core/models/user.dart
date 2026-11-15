import 'role.dart';

class User {
  final String id;
  final String name;
  final String email;
  final String phone;
  final String password;
  final AppRole role;
  final String? schoolId;
  final String? classId;
  final List<String> studentIds;

  /// Suspension state (leaders only). An expired ban no longer applies, but
  /// the record stays until a leader lifts it, so [banActive] is date-aware.
  final bool banned;
  final String banReason;
  final String banExpires;
  final String bannedAt;

  const User({
    required this.id,
    required this.name,
    required this.email,
    required this.phone,
    required this.password,
    required this.role,
    this.schoolId,
    this.classId,
    this.studentIds = const [],
    this.banned = false,
    this.banReason = '',
    this.banExpires = '',
    this.bannedAt = '',
  });

  bool get isSchoolStaff =>
      role == AppRole.superAdmin ||
      role == AppRole.schoolAdmin ||
      role == AppRole.headteacher ||
      role == AppRole.teacher ||
      role == AppRole.staff;

  bool get isSchoolLeader =>
      role == AppRole.schoolAdmin || role == AppRole.headteacher;

  /// May see the money ledger: school staff plus the finance-only bursar.
  bool get isFinanceStaff => isSchoolStaff || role.isAccountant;

  /// Whether the suspension still applies today. Mirrors `User.BanActive` on
  /// the server: an empty expiry means indefinite, otherwise the ban lapses at
  /// the end of its date.
  bool get banActive {
    if (!banned) return false;
    if (banExpires.isEmpty) return true;
    final today = DateTime.now();
    final iso = '${today.year.toString().padLeft(4, '0')}-'
        '${today.month.toString().padLeft(2, '0')}-'
        '${today.day.toString().padLeft(2, '0')}';
    return iso.compareTo(banExpires) <= 0;
  }

  factory User.fromJson(Map<String, dynamic> json) => User(
        id: json['id'] as String,
        name: json['name'] as String,
        email: json['email'] as String,
        phone: (json['phone'] ?? '') as String,
        password: (json['password'] ?? '') as String,
        role: AppRole.fromKey(json['role'] as String),
        schoolId: json['schoolId'] as String?,
        classId: json['classId'] as String?,
        studentIds: ((json['studentIds'] ?? const []) as List)
            .cast<String>(),
        banned: json['banned'] == true,
        banReason: (json['banReason'] ?? '') as String,
        banExpires: (json['banExpires'] ?? '') as String,
        bannedAt: (json['bannedAt'] ?? '') as String,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'email': email,
        'phone': phone,
        'password': password,
        'role': role.key,
        'schoolId': schoolId,
        'classId': classId,
        'studentIds': studentIds,
        if (banned) 'banned': banned,
        if (banReason.isNotEmpty) 'banReason': banReason,
        if (banExpires.isNotEmpty) 'banExpires': banExpires,
        if (bannedAt.isNotEmpty) 'bannedAt': bannedAt,
      };

  User copyWith({
    String? name,
    String? phone,
    bool? banned,
    String? banReason,
    String? banExpires,
    String? bannedAt,
  }) =>
      User(
        id: id,
        name: name ?? this.name,
        email: email,
        phone: phone ?? this.phone,
        password: password,
        role: role,
        schoolId: schoolId,
        classId: classId,
        studentIds: studentIds,
        banned: banned ?? this.banned,
        banReason: banReason ?? this.banReason,
        banExpires: banExpires ?? this.banExpires,
        bannedAt: bannedAt ?? this.bannedAt,
      );
}