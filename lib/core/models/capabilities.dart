import 'package:flutter/foundation.dart';

import 'billing.dart';
import 'school.dart';

/// Feature catalogue — mirrors `backend/internal/domain/capabilities.go`. Every
/// gated feature is named once here and on the server, so the capability matrix
/// is defined in one place. Phase 4 layers per-plan toggles and limits on top.
abstract final class Feature {
  static const studentsRegister = 'students.register';
  static const studentsBulkImport = 'students.bulkImport';
  static const classesManage = 'classes.manage';
  static const assessmentsCreate = 'assessments.create';
  static const markingAi = 'marking.ai';
  static const scoresManual = 'scores.manual';
  static const scoresBulkUpload = 'scores.bulkUpload';
  static const scoreSheet = 'scoreSheet.view';
  static const exportXlsx = 'export.xlsx';
  static const exportPdf = 'export.pdf';
  static const questionBank = 'questionBank';
  static const aiQuestionGen = 'aiQuestionGen';
  static const analyticsClass = 'analytics.class';
  static const transferToSchool = 'transfer.toSchool';

  // Narrow management features an independent workspace may use without
  // unlocking the school-only staff module.
  static const teamManage = 'team.manage';
  static const structureManage = 'structure.manage';

  /// Rooms, exam seating and room booking are school operations.
  static const rooms = 'rooms';

  /// Events and RSVPs need parent accounts, which independent workspaces lack.
  static const events = 'events';

  /// Roll-taking needs a physical site and a class register, so attendance
  /// stays a school-only module for independent teachers.
  static const attendance = 'attendance';

  // Features an independent workspace does NOT get.
  static const fees = 'fees';
  static const gate = 'gate';
  static const sms = 'sms';
  static const staffManage = 'staff.manage';
  static const announcements = 'announcements';
  static const reportApproval = 'reportApproval';
  static const analyticsSchool = 'analytics.school';
  static const audit = 'audit';
  static const parentStudent = 'logins.parentStudent';
}

/// Features an independent teacher's workspace cannot use — the school-only
/// modules. Mirrors `independentDenied` in Go.
const _independentDenied = {
  Feature.fees,
  Feature.gate,
  Feature.sms,
  Feature.staffManage,
  Feature.announcements,
  Feature.reportApproval,
  Feature.analyticsSchool,
  Feature.audit,
  Feature.parentStudent,
  Feature.rooms,
  Feature.events,
  Feature.attendance,
};

/// The single capability check the client goes through, instead of scattered
/// `if independent` tests. A normal school allows everything (role gates still
/// apply); an independent workspace is denied the school-only modules.
///
/// Phase 4 layers the workspace's plan on top: in live billing mode a feature
/// the plan does not include is denied too. Testing mode (and any time the
/// plan has not loaded yet) keeps every feature open, matching the API.
abstract final class Capabilities {
  static bool schoolAllows(SchoolKind kind, String feature) {
    if (kind == SchoolKind.independent) {
      return !_independentDenied.contains(feature);
    }
    return true;
  }

  static bool allows(School school, String feature) =>
      schoolAllows(school.kind, feature);

  /// The current workspace's kind, kept up to date like [School] loads. Screens
  /// and the module grid read this synchronously to hide what the workspace
  /// cannot use. Defaults to a normal school.
  static SchoolKind currentKind = SchoolKind.school;

  /// The signed-in workspace's billing status, loaded from `/api/billing/me`
  /// on every pull. Null means "not loaded yet" — treated as testing so an
  /// offline or slow start never locks a teacher out of their own data.
  static MyBilling? currentBilling;

  /// Bumped whenever the plan/billing state changes, so dashboards rebuild
  /// their module grid after an upgrade without a restart.
  static final ValueNotifier<int> planRevision = ValueNotifier<int>(0);

  /// Applies a fresh billing document (or clears it on sign-out).
  static void applyBilling(MyBilling? billing) {
    currentBilling = billing;
    planRevision.value++;
  }

  /// The plan includes [feature] right now. Kind first (independent vs school),
  /// then the plan — but only once billing is live. Reads are never blocked by
  /// a plan, which is why this only governs actions/modules.
  static bool featureAllowed(String feature) {
    if (!schoolAllows(currentKind, feature)) return false;
    final billing = currentBilling;
    if (billing == null || !billing.liveOn) return true;
    return billing.plan.includes(feature);
  }

  static bool current(String feature) => featureAllowed(feature);

  /// The current plan's name, for the Account tab, or null when unknown.
  static String? get currentPlanName => currentBilling?.plan.name;
}
