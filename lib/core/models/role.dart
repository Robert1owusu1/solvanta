import 'assessment.dart';

enum AppRole {
  superAdmin('Super Admin'),
  schoolAdmin('School Admin'),
  headteacher('Headteacher / Principal'),
  teacher('Teacher'),
  parent('Parent / Guardian'),
  student('Student'),
  staff('Authorized Staff'),
  educationAuthority('Education Authority'),
  contentEditor('Content Editor'),
  accountant('Accountant / Bursar'),
  // Platform-level human reviewer: sees only the expert review queue.
  expert('Expert Reviewer');

  const AppRole(this.label);

  final String label;

  String get key => name;

  bool get isTeacher => this == AppRole.teacher;
  bool get isParent => this == AppRole.parent;
  bool get isStudent => this == AppRole.student;

  /// A curriculum-only account: writes the question bank and resources, and
  /// never sees pupils, money, marks or the audit trail. Deliberately not
  /// "school staff" — an empty staff scope would otherwise leak the roster.
  bool get isContentEditor => this == AppRole.contentEditor;

  /// The finance-only seat: fees and the money ledger, no academic data.
  bool get isAccountant => this == AppRole.accountant;

  /// A platform expert reviewer: only the assigned review queue.
  bool get isExpert => this == AppRole.expert;

  /// May buy AI/expert credit top-ups for a school. Independent workspaces
  /// are decided by ownership on the server (`canBuyCredits`).
  bool get canBuyCredits =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.accountant;

  /// May see the money ledger at all. Broader than [isSchoolStaff] (the bursar
  /// is not academic staff) and narrower than every signed-in user — parents
  /// and pupils only reach their own invoices through the per-student scope.
  bool get isFinanceStaff => isSchoolStaff || isAccountant;

  /// May configure fees and read school-wide money analytics.
  bool get isFinanceManager =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher ||
      this == AppRole.accountant;

  bool get isSchoolStaff =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher ||
      this == AppRole.teacher ||
      this == AppRole.staff;

  /// School leaders: the roles that own release and configuration decisions
  /// (publishing, revocation, template catalogue). Matches `isLeader` on the
  /// backend and excludes teachers/support staff.
  bool get isSchoolLeader =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher;

  // ---- Capability checks (single source of truth for UI affordances) ----
  // Each helper mirrors the backend's per-route allow-list in
  // backend/internal/httpapi/server.go so the client never offers an action
  // the API would refuse (and never hides one it would allow).

  /// The school admin only (not the headteacher): the school's grading and
  /// scoring set-up — PUT /api/school/grading.
  bool get canManageGrading =>
      this == AppRole.superAdmin || this == AppRole.schoolAdmin;

  /// School administrators (not teachers/staff): student lifecycle —
  /// enroll, edit, transfer, promote, graduate.
  bool get canAdministerStudents =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher;

  /// View the whole school's student/class dataset (scope in
  /// `StudentsRepository.visibleToUser` matches backend `listStudents`).
  bool get canViewAllStudents => isSchoolStaff;

  /// Teachers and above (not staff): create/edit/delete bank questions,
  /// create assignments, apply assessment verdicts.
  bool get canCreateAssessments =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher ||
      this == AppRole.teacher;

  /// Exam-related assessment types only school leaders may create (mirrors the
  /// backend's `adminOnlyAssessmentTypes` in assessments.go): Mid-Term /
  /// End-of-Term / Mock examinations plus formal Diagnostic / Remedial
  /// assessments.
  static const Set<AssessmentType> examRestrictedTypes = {
    AssessmentType.midTerm,
    AssessmentType.endTerm,
    AssessmentType.mock,
    AssessmentType.diagnostic,
    AssessmentType.remedial,
  };

  /// School leaders (not teachers/staff): create exam-type assessments.
  bool get canCreateExams =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher;

  /// Whether this role may create an assessment of [type] — teachers keep
  /// quizzes/class tests/exercises/homework/vacation work; exam-related types
  /// are school-leaders only.
  bool canCreateAssessmentOf(AssessmentType type) =>
      canCreateAssessments &&
      (!examRestrictedTypes.contains(type) || canCreateExams);

  bool get canManageQuestionBank =>
      canCreateAssessments || isContentEditor;
  bool get canCreateAssignments => canCreateAssessments;

  /// Add or edit the shared resource library (staff and curriculum editors).
  bool get canManageResources => isSchoolStaff || isContentEditor;

  /// Record the daily roll / gate check-ins (staff + teachers + admins).
  bool get canSaveAttendance => isSchoolStaff;

  /// Post school/class/emergency announcements (matches backend: staff+).
  bool get canPostAnnouncements => isSchoolStaff;

  /// Read the audit trail — admins only (matches backend /api/audit).
  bool get canViewAudit =>
      this == AppRole.superAdmin ||
      this == AppRole.schoolAdmin ||
      this == AppRole.headteacher;

  /// Configure the fee catalogue and published structures, generate and void
  /// invoices (matches the backend's financeManagers allow-list).
  bool get canManageFees => isFinanceManager;

  /// Read the school-wide fee analytics — finance managers only.
  bool get canViewFeeAnalytics => isFinanceManager;

  /// Record a payment against an invoice (backend: IsFinanceStaff; teachers
  /// and support staff may take money at the office).
  bool get canRecordPayments => isFinanceStaff;

  /// Open a class's canteen purses, set term fees and read the arrears view
  /// (backend `canteenManagers`: leaders + bursar).
  bool get canManageCanteen => isFinanceManager;

  /// Move canteen money — a top-up at the desk or a purchase (backend
  /// `canteenWriters`: leaders, bursar and support staff; not teachers).
  bool get canWriteCanteen => isFinanceManager || this == AppRole.staff;

  /// Configure the school shop — products, categories, batches, groups,
  /// discounts, reports and analytics (backend `inventoryManagers`: leaders
  /// + bursar).
  bool get canManageInventory => isFinanceManager;

  /// Run the shop counter — receive stock, move stock and sell (backend
  /// `inventoryWriters`: leaders, bursar and support staff; not teachers).
  bool get canWriteInventory => isFinanceManager || this == AppRole.staff;

  /// Read the school-wide inventory analytics and exports.
  bool get canViewInventoryAnalytics => isFinanceManager;

  /// Configure retail promotions and read the drawer (backend
  /// `retailManagers`: leaders + bursar).
  bool get canManageRetail => isFinanceManager;

  /// Run the shop counter and read its register (backend `retailWriters`:
  /// leaders, bursar and support staff; not teachers).
  bool get canWriteRetail => isFinanceManager || this == AppRole.staff;

  /// Read the till balance and every money movement in the drawer.
  bool get canViewRetailTill => isFinanceManager;

  // ---- OMR bubble sheets (Phase 6d) ----

  /// Edit the shared sheet layouts (backend `omrManagers`: school leaders).
  /// A layout is a printed document, so it belongs with the other shared
  /// templates, not with the teacher who scans a page.
  bool get canManageOmrTemplates => isSchoolLeader;

  /// Create papers, key them, scan and review sheets (backend `omrWriters`:
  /// leaders + teachers). A mark is an academic record, so support staff are
  /// excluded.
  bool get canWriteOmr => isSchoolLeader || this == AppRole.teacher;

  /// Read papers, rosters and results (backend `omrReaders`: writers plus
  /// support staff and the education authority).
  bool get canReadOmr => isSchoolStaff || this == AppRole.educationAuthority;

  // ---- Compliance reports (Phase 6e) ----

  /// Read filed compliance reports and the GES EMIS return (backend
  /// `complianceReaders`: leaders, support staff and the education authority).
  /// Teachers and the finance seat are deliberately excluded.
  bool get canReadCompliance =>
      isSchoolLeader ||
      this == AppRole.staff ||
      this == AppRole.educationAuthority;

  /// Generate and file a report — a filing on the school's behalf (backend
  /// `complianceManagers`: school leaders).
  bool get canGenerateCompliance => isSchoolLeader;

  // ---- Records, report cards & transcripts (Phase 3) ----

  /// Read transcripts and published report cards: leaders, teachers and
  /// support staff (backend `reportReaders`).
  bool get canReadRecords => isSchoolStaff;

  /// Issue a transcript for a pupil. Teachers are scoped by the server to
  /// their own class (backend `reportWriters`).
  bool get canGenerateTranscript =>
      isSchoolLeader || this == AppRole.teacher;

  /// Batch generation, batch archives and revocation are release decisions
  /// (backend `reportManagers`).
  bool get canManageTranscripts => isSchoolLeader;

  /// Publish a report card and export a class batch (backend `reportManagers`).
  bool get canPublishReportCards => isSchoolLeader;

  /// Edit the server-managed template catalogue (backend `reportManagers`).
  bool get canManageReportTemplates => isSchoolLeader;

  /// Add or edit remarks. Teachers may only change their own entries; leaders
  /// may change any (backend `reportWriters` + handler ownership check).
  bool get canWriteRemarks => isSchoolLeader || this == AppRole.teacher;

  /// The CSV → PDF generator creates nothing on the server, so every records
  /// reader may use it (backend `reportReaders`).
  bool get canUseIndependentReports => isSchoolStaff;

  // ---- Analytics (Phase 4) ----

  /// Read the class/student/mock/assessment projections (backend
  /// `analyticsReaders`). Finance and curriculum seats see no marks.
  bool get canReadAssessmentAnalytics => isSchoolStaff;

  /// Edit the scoring-profile catalogue — shared school configuration
  /// (backend `analyticsManagers`).
  bool get canManageScoringProfiles => isSchoolLeader;

  /// Read teacher workload reports. Leaders only: a teacher does not audit
  /// colleagues (backend `analyticsManagers`).
  bool get canReadTeacherReports => isSchoolLeader;

  /// Read the activity feed projection of the audit chain. Leaders and
  /// support staff; teachers are deliberately excluded (backend
  /// `activityReaders`).
  bool get canReadActivity => isSchoolLeader || this == AppRole.staff;

  /// Release results to families (backend: leaders + the owning teacher).
  bool get canNotifyGuardians => isSchoolLeader || this == AppRole.teacher;

  static AppRole fromKey(String key) =>
      AppRole.values.firstWhere((r) => r.name == key, orElse: () => AppRole.student);
}