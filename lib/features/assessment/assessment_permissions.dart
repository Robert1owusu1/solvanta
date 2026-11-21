import '../../core/models/assessment.dart';
import '../../core/models/capabilities.dart';
import '../../core/models/role.dart';
import '../../core/models/school.dart';
import '../../core/models/user.dart';

/// The client mirror of the API's assessment edit rule
/// (`updateAssessment` in backend/internal/httpapi/sync.go).
///
/// Every workspace member may see every paper; only the account that uploaded
/// one may change it, with a single exception: a school leader (schoolAdmin or
/// headteacher) in a normal school keeps the existing exam-integrity override.
/// In an independent workspace the override does not apply — not even to the
/// owner or co-admin (decision 7).
abstract final class AssessmentPermissions {
  /// Whether [a] was uploaded by [user]. Legacy papers have no stable id and
  /// fall back to the display name, exactly like the server.
  static bool authoredBy(Assessment a, User user) {
    if (a.createdById.isNotEmpty) return a.createdById == user.id;
    String norm(String s) => s.trim().toLowerCase();
    return norm(a.createdBy) == norm(user.name);
  }

  /// Whether the edit affordance should be offered for [a] to [user].
  static bool canEdit(User user, Assessment a) {
    if (user.role == AppRole.superAdmin) return true;
    if (Capabilities.currentKind == SchoolKind.independent) {
      return authoredBy(a, user);
    }
    if (user.role.isSchoolLeader) return true;
    return authoredBy(a, user);
  }
}
