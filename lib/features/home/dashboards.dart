import 'package:flutter/material.dart';

import '../../core/models/capabilities.dart';
import '../../core/models/role.dart';
import '../../core/models/school.dart';
import '../../core/models/user.dart';
import '../admin/parent_linking_screen.dart';
import '../admin/academic_years_screen.dart';
import '../admin/accounts_access_screen.dart';
import '../admin/guardian_registry_screen.dart';
import '../admin/plans_screen.dart';
import '../admin/school_structure_screen.dart';
import '../admin/usage_screen.dart';
import '../admin/school_admin_screen.dart';
import '../admin/schools_screen.dart';
import '../admin/sms_credits_screen.dart';
import '../admin/sms_screen.dart';
import '../admin/staff_allocations_screen.dart';
import '../admin/staff_screen.dart';
import '../assessment/assessments_screen.dart';
import '../assessment/bulk_assessments_screen.dart';
import '../assessment/question_bank_screen.dart';
import '../assignments/assignments_screen.dart';
import '../attendance/attendance_correction_screen.dart';
import '../canteen/canteen_analytics_screen.dart';
import '../canteen/canteen_screen.dart';
import '../attendance/attendance_screen.dart';
import '../attendance/student_check_in_screen.dart';
import '../analytics/activity_feed_screen.dart';
import '../analytics/analytics_screen.dart';
import '../analytics/assessment_reports_screen.dart';
import '../analytics/class_analysis_screen.dart';
import '../analytics/learning_profile_screen.dart';
import '../analytics/scoring_profiles_screen.dart';
import '../analytics/student_analysis_screen.dart';
import '../analytics/teacher_reports_screen.dart';
import '../audit/audit_screen.dart';
import '../calendar/academic_calendar_screen.dart';
import '../communication/announcements_screen.dart';
import '../compliance/compliance_screen.dart';
import '../communication/messages_screen.dart';
import '../events/events_screen.dart';
import '../fees/fees_module.dart';
import '../fees/fee_analytics_screen.dart';
import '../fees/fee_types_screen.dart';
import '../fees/bulk_invoices_screen.dart';
import '../independent/my_classes_screen.dart';
import '../independent/team_screen.dart';
import '../interventions/interventions_screen.dart';
import '../inventory/inventory_analytics_screen.dart';
import '../inventory/inventory_screen.dart';
import '../retail/retail_pos_screen.dart';
import '../marking/marking_dashboard_screen.dart';
import '../notifications/notification_settings_screen.dart';
import '../ocr/ocr_review_screen.dart';
import '../omr/omr_screen.dart';
import '../prep/prep_screen.dart';
import '../prep/study_hub_screen.dart';
import '../questions/question_gen_screen.dart';
import '../reports/marking_feedback_screen.dart';
import '../reports/parent_meetings_screen.dart';
import '../reports/report_card_screen.dart';
import '../reports/report_card_publish_screen.dart';
import '../reports/report_card_setup_screen.dart';
import '../reports/independent_report_screen.dart';
import '../reports/transcripts_screen.dart';
import '../reports/reports_screen.dart';
import '../resources/resources_screen.dart';
import '../rooms/rooms_screen.dart';
import '../safety/safety_gate_screen.dart';
import '../safety/safety_training_screen.dart';
import '../settings/my_plan_screen.dart';
import '../students/guardian_link_screen.dart';
import '../students/student_qr_screen.dart';
import '../students/students_screen.dart';
import '../timetable/timetable_screen.dart';
import '../billing/credits_screen.dart';
import '../billing/expert_reviews_screen.dart';
import 'child_view_screen.dart';
import 'widgets/dashboard_scaffold.dart';

final _adminModules = [
  Module(Icons.people, 'Students', NavSection.people,
      subtitle: 'Enrol, edit, transfer, promote & graduate',
      builder: (_) => const StudentsScreen()),
  Module(Icons.verified_user, 'Staff & Teachers', NavSection.people,
      subtitle: 'Accounts, roles & class assignment',
      builder: (_) => const StaffScreen()),
  Module(Icons.school, 'School & Classes', NavSection.people,
      subtitle: 'School info, streams & class setup',
      builder: (_) => const SchoolAdminScreen()),
  Module(Icons.event_repeat, 'Academic Years', NavSection.people,
      subtitle: 'Year dates, current year & rollover',
      builder: (_) => const AcademicYearsScreen()),
  Module(Icons.account_tree_outlined, 'School Structure', NavSection.people,
      subtitle: 'Class subjects & departments',
      builder: (_) => const SchoolStructureScreen()),
  Module(Icons.assignment_ind, 'Staff Allocations', NavSection.people,
      subtitle: 'Who teaches which class & subject',
      builder: (_) => const StaffAllocationsScreen()),
  Module(Icons.family_restroom, 'Guardian Registry', NavSection.people,
      subtitle: 'Families, link requests & bulk import',
      builder: (_) => const GuardianRegistryScreen()),
  Module(Icons.manage_accounts, 'Accounts & Access', NavSection.people,
      subtitle: 'Staff accounts, suspensions & bulk import',
      builder: (_) => const AccountsAccessScreen()),
  Module(Icons.link, 'Parent Linking', NavSection.people,
      subtitle: 'Link parents to students',
      builder: (_) => const ParentLinkingScreen()),
  Module(Icons.fact_check, 'Attendance', NavSection.daily,
      subtitle: 'Daily roll, check-in/out, trends',
      builder: (_) => const AttendanceScreen()),
  Module(Icons.mode_edit_outline, 'Corrections', NavSection.daily,
      subtitle: 'Adjust rolls with a reason & audit',
      builder: (_) => const AttendanceCorrectionScreen()),
  Module(Icons.qr_code_scanner, 'Check-in', NavSection.daily,
      subtitle: 'Gate arrivals & badge lookups',
      builder: (_) => const StudentCheckInScreen()),
  Module(Icons.security, 'Safety Gate', NavSection.daily,
      subtitle: 'Pickup verification, gate audit',
      builder: (_) => const SafetyGateScreen()),
  Module(Icons.health_and_safety, 'Safety Training', NavSection.daily,
      subtitle: 'Lessons & quizzes for staff',
      builder: (_) => const SafetyTrainingScreen()),
  Module(Icons.quiz, 'Assessments', NavSection.teaching,
      subtitle: 'Create, blueprint & capture results',
      builder: (_) => const AssessmentsScreen()),
  Module(Icons.playlist_add_check_circle, 'Bulk Assessments', NavSection.teaching,
      subtitle: 'Several papers with their marks, one upload',
      builder: (_) => const BulkAssessmentsScreen()),
  Module(Icons.shelves, 'Question Bank', NavSection.teaching,
      subtitle: 'Tagged questions & marking schemes',
      builder: (_) => const QuestionBankScreen()),
  Module(Icons.auto_awesome, 'AI Question Generator', NavSection.teaching,
      subtitle: 'Request, review & publish AI drafts',
      builder: (_) => const QuestionGenScreen()),
  Module(Icons.badge, 'Mark Work', NavSection.marking,
      subtitle: 'Scan, rule marking & paper-first scoring',
      builder: (_) => const MarkingDashboardScreen()),
  Module(Icons.insights, 'Analytics', NavSection.marking,
      subtitle: 'Class average, gaps, at-risk alerts',
      builder: (_) => const AnalyticsScreen()),
  Module(Icons.support_agent, 'Interventions', NavSection.marking,
      subtitle: 'Re-mediation plans & reassessment',
      builder: (_) => const InterventionsScreen()),
  Module(Icons.person_pin, 'Learning Profiles', NavSection.marking,
      subtitle: 'Mastery, error patterns, next steps',
      builder: (_) => const LearningProfileScreen()),
  Module(Icons.calendar_month, 'Timetable', NavSection.teaching,
      subtitle: 'Class & lesson slots',
      builder: (_) => const TimetableScreen()),
  Module(Icons.event_seat_outlined, 'Rooms & Seating', NavSection.teaching,
      subtitle: 'Exam halls, room bookings & seating plans',
      builder: (_) => const RoomsScreen()),
  Module(Icons.library_books, 'Resources', NavSection.teaching,
      subtitle: 'Video, worksheet & PDF library',
      builder: (_) => const ResourcesScreen()),
  Module(Icons.assignment_turned_in, 'Assignments', NavSection.teaching,
      subtitle: 'Set & track homework',
      builder: (_) => const AssignmentsScreen()),
  Module(Icons.receipt_long, 'Reports & Export', NavSection.records,
      subtitle: 'Report cards, PDF/Excel & CSV export',
      builder: (_) => const ReportsScreen()),
  Module(Icons.fact_check_outlined, 'Marking Feedback', NavSection.marking,
      subtitle: 'Questions each class struggled with',
      builder: (_) => const MarkingFeedbackScreen()),
  Module(Icons.palette, 'Report Card Designer', NavSection.records,
      subtitle: 'Terminal report, modern & transcript PDFs',
      builder: (_) => const ReportCardScreen()),
  Module(Icons.workspace_premium, 'Transcripts', NavSection.records,
      subtitle: 'Issue, batch, revoke & verify official records',
      builder: (_) => const TranscriptsScreen()),
  Module(Icons.publish, 'Report Card Publishing', NavSection.records,
      subtitle: 'Freeze, version & export class cards',
      builder: (_) => const ReportCardPublishScreen()),
  Module(Icons.tune, 'Report Card Setup', NavSection.records,
      subtitle: 'Server templates & shared remarks bank',
      builder: (_) => const ReportCardSetupScreen()),
  Module(Icons.upload_file, 'CSV Report Cards', NavSection.records,
      subtitle: 'Turn a marks sheet into PDFs',
      builder: (_) => const IndependentReportScreen()),
  Module(Icons.event_available_outlined, 'Parent Meetings', NavSection.comms,
      subtitle: 'Follow up with families',
      builder: (_) => const ParentMeetingsScreen()),
  Module(Icons.sms_outlined, 'SMS to Parents', NavSection.comms,
      subtitle: 'Texts for families without the app',
      builder: (_) => const SmsScreen()),
  Module(Icons.history, 'Audit Log', NavSection.records,
      subtitle: 'Changes, corrections & access trail',
      builder: (_) => const AuditScreen()),
  Module(Icons.event_note, 'Academic Calendar', NavSection.comms,
      subtitle: 'Term, assessments & deadlines',
      builder: (_) => const AcademicCalendarScreen()),
  Module(Icons.campaign, 'Announcements', NavSection.comms,
      subtitle: 'School, class & emergency notices',
      builder: (_) => const AnnouncementsScreen()),
  Module(Icons.event_available_outlined, 'Events & RSVPs', NavSection.comms,
      subtitle: 'Trips, meetings, consent forms & replies',
      builder: (_) => const EventsScreen()),
  Module(Icons.account_balance_wallet, FeesModule.adminLabel, NavSection.finance,
      subtitle: 'Bills, payments & receipts',
      builder: FeesModule.adminBuilder),
  Module(Icons.category_outlined, 'Fee Types & Structures', NavSection.finance,
      subtitle: 'Catalogue, term charges & bulk publish',
      builder: (_) => const FeeTypesScreen()),
  Module(Icons.playlist_add_check, 'Bulk Invoices', NavSection.finance,
      subtitle: 'Raise a class & void cancelled bills',
      builder: (_) => const BulkInvoicesScreen()),
  Module(Icons.query_stats, 'Fee Analytics', NavSection.finance,
      subtitle: 'Collected, outstanding & payment trends',
      builder: (_) => const FeeAnalyticsScreen()),
  Module(Icons.insights_outlined, 'Class Analysis', NavSection.marking,
      subtitle: 'Overview, papers, attendance & rankings',
      builder: (_) => const ClassAnalysisScreen()),
  Module(Icons.school_outlined, 'Student Analysis', NavSection.marking,
      subtitle: 'One pupil across the terms',
      builder: (_) => const StudentAnalysisScreen()),
  Module(Icons.analytics_outlined, 'Assessment Reports', NavSection.marking,
      subtitle: 'Frequency, progress & paper drill-down',
      builder: (_) => const AssessmentReportsScreen()),
  Module(Icons.tune, 'Scoring Profiles', NavSection.marking,
      subtitle: 'Named final-score compositions',
      builder: (_) => const ScoringProfilesScreen()),
  Module(Icons.groups_outlined, 'Teacher Reports', NavSection.records,
      subtitle: 'Workload & outcomes by teacher',
      builder: (_) => const TeacherReportsScreen()),
  Module(Icons.dynamic_feed, 'Activity Feed', NavSection.records,
      subtitle: 'Who changed what, across the school',
      builder: (_) => const ActivityFeedScreen()),
  Module(Icons.verified_outlined, 'Compliance', NavSection.records,
      subtitle: 'EMIS return & governance filings',
      builder: (_) => const ComplianceScreen()),
  Module(Icons.lunch_dining, 'Canteen', NavSection.finance,
      subtitle: 'Purses, top-ups & term fees',
      builder: (_) => const CanteenScreen()),
  Module(Icons.pie_chart_outline, 'Canteen Analytics', NavSection.finance,
      subtitle: 'Collected, owing & payment mix',
      builder: (_) => const CanteenAnalyticsScreen()),
  Module(Icons.inventory_2_outlined, 'Inventory', NavSection.finance,
      subtitle: 'Catalogue, stock & shop sales',
      builder: (_) => const InventoryScreen()),
  Module(Icons.storefront_outlined, 'Inventory Analytics', NavSection.finance,
      subtitle: 'Stock value, sales & best sellers',
      builder: (_) => const InventoryAnalyticsScreen()),
  Module(Icons.point_of_sale_outlined, 'Retail POS', NavSection.finance,
      subtitle: 'Counter sales, till & promotions',
      builder: (_) => const RetailPosScreen()),
  Module(Icons.grid_on, 'OMR Sheets', NavSection.marking,
      subtitle: 'Bubble-sheet papers, scans & results',
      builder: (_) => const OmrScreen()),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

/// The platform owner: onboarding schools, then any school's management.
final _superAdminModules = [
  Module(Icons.domain_add_outlined, 'Schools', NavSection.people,
      subtitle: 'Onboard schools & their admins',
      builder: (_) => const SchoolsScreen()),
  Module(Icons.payments_outlined, 'Plans & Pricing', NavSection.records,
      subtitle: 'Platform billing, plans & limits',
      builder: (_) => const PlansScreen()),
  Module(Icons.insights_outlined, 'Usage', NavSection.records,
      subtitle: 'Per-tenant activity vs. cost',
      builder: (_) => const UsageScreen()),
  Module(Icons.sms_outlined, 'SMS Credits', NavSection.records,
      subtitle: 'Platform balance & per-text ledger',
      builder: (_) => const SmsCreditsScreen()),
  ..._adminModules,
];

/// The independent teacher's own plan: what they are on, what it includes,
/// and the plans they can move to themselves. Not shown in a normal school
/// (there the plan belongs to the school and is arranged with sales).
final _myPlanModule = Module(Icons.workspace_premium_outlined, 'My Plan',
    NavSection.records,
    subtitle: 'Your plan, usage & upgrade options',
    builder: (_) => const MyPlanScreen());

/// The independent owner's class structure. Replaces "School & Classes" in an
/// independent workspace (that screen talks about a school, a headteacher and
/// one stream per save) and keeps a route to grading. Teammates never see it:
/// only the owner/co-admin sets up classes (decision 1/2).
final _myClassesModule = Module(Icons.class_outlined, 'My Classes',
    NavSection.people,
    subtitle: 'Your classes, streams & grading',
    builder: (_) => const MyClassesScreen());

/// The independent owner's (and co-admin's) teaching team. The owner is the
/// first seat; teammates never see this module, so they cannot add accounts.
final _myTeamModule = Module(Icons.groups_2_outlined, 'My Team',
    NavSection.people,
    subtitle: 'Teachers, seats & co-admin',
    builder: (_) => const TeamScreen());

final _teacherModules = [
  Module(Icons.people, 'My Students', NavSection.people,
      subtitle: 'Class roll & learning profiles',
      builder: (_) => const StudentsScreen()),
  Module(Icons.check_circle_outline, 'Take Attendance', NavSection.daily,
      subtitle: 'Mark the class present, late, absent',
      builder: (_) => const AttendanceScreen()),
  Module(Icons.mode_edit_outline, 'Corrections', NavSection.daily,
      subtitle: 'Adjust rolls with a reason',
      builder: (_) => const AttendanceCorrectionScreen()),
  Module(Icons.qr_code_scanner, 'Check-in', NavSection.daily,
      subtitle: 'Gate arrivals & ID lookups',
      builder: (_) => const StudentCheckInScreen()),
  Module(Icons.security, 'Safety Gate', NavSection.daily,
      subtitle: 'Verify arrivals & pickups',
      builder: (_) => const SafetyGateScreen()),
  Module(Icons.assignment, 'Assessments', NavSection.teaching,
      subtitle: 'Create, blueprint & capture results',
      builder: (_) => const AssessmentsScreen()),
  Module(Icons.playlist_add_check_circle, 'Bulk Assessments', NavSection.teaching,
      subtitle: 'Several papers with their marks, one upload',
      builder: (_) => const BulkAssessmentsScreen()),
  Module(Icons.shelves, 'Question Bank', NavSection.teaching,
      subtitle: 'Tagged, curriculum-aligned questions',
      builder: (_) => const QuestionBankScreen()),
  Module(Icons.auto_awesome, 'AI Question Generator', NavSection.teaching,
      subtitle: 'Request, review & publish AI drafts',
      builder: (_) => const QuestionGenScreen()),
  Module(Icons.document_scanner, 'Mark Work', NavSection.marking,
      subtitle: 'Rule & AI-assisted marking',
      builder: (_) => const MarkingDashboardScreen()),
  Module(Icons.document_scanner_outlined, 'OCR Review', NavSection.marking,
      subtitle: 'Read photographed work, then confirm it yourself',
      builder: (_) => const OcrReviewScreen()),
  Module(Icons.grid_on, 'OMR Sheets', NavSection.marking,
      subtitle: 'Print sheets, scan pages & review readings',
      builder: (_) => const OmrScreen()),
  Module(Icons.fact_check_outlined, 'Marking Feedback', NavSection.marking,
      subtitle: 'Per-student & class feedback from marking',
      builder: (_) => const MarkingFeedbackScreen()),
  Module(Icons.workspace_premium_outlined, 'Report Cards', NavSection.marking,
      subtitle: "Your class's remarks & terminal reports",
      builder: (_) => const ReportCardScreen()),
  Module(Icons.workspace_premium, 'Transcripts', NavSection.records,
      subtitle: "Issue & download your class's official records",
      builder: (_) => const TranscriptsScreen()),
  Module(Icons.tune, 'Remarks Bank', NavSection.records,
      subtitle: 'Reusable report card comments',
      builder: (_) => const ReportCardSetupScreen()),
  Module(Icons.upload_file, 'CSV Report Cards', NavSection.records,
      subtitle: 'Turn a marks sheet into PDFs',
      builder: (_) => const IndependentReportScreen()),
  Module(Icons.event_available_outlined, 'Parent Meetings', NavSection.comms,
      subtitle: 'Follow up with families',
      builder: (_) => const ParentMeetingsScreen()),
  Module(Icons.data_exploration, 'Learning Gaps', NavSection.marking,
      subtitle: 'Class weaknesses & interventions',
      builder: (_) => const AnalyticsScreen()),
  Module(Icons.support_agent, 'Interventions', NavSection.marking,
      subtitle: 'Re-mediation plans',
      builder: (_) => const InterventionsScreen()),
  Module(Icons.calendar_month, 'Timetable', NavSection.teaching,
      subtitle: 'Class & lesson slots',
      builder: (_) => const TimetableScreen()),
  Module(Icons.event_seat_outlined, 'Rooms & Seating', NavSection.teaching,
      subtitle: 'Book a room & view exam seating',
      builder: (_) => const RoomsScreen()),
  Module(Icons.library_books, 'Resources', NavSection.teaching,
      subtitle: 'Video, worksheet & PDF library',
      builder: (_) => const ResourcesScreen()),
  Module(Icons.assignment_turned_in, 'Assignments', NavSection.teaching,
      subtitle: 'Homework you set',
      builder: (_) => const AssignmentsScreen()),
  Module(Icons.forum, 'Parent Messages', NavSection.comms,
      subtitle: 'Feedback & communication',
      builder: (_) => const MessagesScreen()),
  Module(Icons.campaign, 'Announcements', NavSection.comms,
      subtitle: 'School, class & emergency notices',
      builder: (_) => const AnnouncementsScreen()),
  Module(Icons.event_available_outlined, 'Events & RSVPs', NavSection.comms,
      subtitle: 'Trips, meetings, consent forms & replies',
      builder: (_) => const EventsScreen()),
  Module(Icons.event_note, 'Academic Calendar', NavSection.comms,
      subtitle: 'Term, assessments & deadlines',
      builder: (_) => const AcademicCalendarScreen()),
  Module(Icons.insights_outlined, 'Class Analysis', NavSection.marking,
      subtitle: 'My class: papers, attendance & rankings',
      builder: (_) => const ClassAnalysisScreen()),
  Module(Icons.school_outlined, 'Student Analysis', NavSection.marking,
      subtitle: 'One pupil across the terms',
      builder: (_) => const StudentAnalysisScreen()),
  Module(Icons.analytics_outlined, 'Assessment Reports', NavSection.marking,
      subtitle: 'Frequency, progress & release results',
      builder: (_) => const AssessmentReportsScreen()),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

final _parentModules = [
  Module(Icons.directions_walk, 'Arrival / Departure', NavSection.daily,
      subtitle: 'My children at the gate',
      builder: (_) => const ParentChildViewScreen()),
  Module(Icons.read_more, 'Results & Reports', NavSection.marking,
      subtitle: 'Assessment outcomes',
      builder: (_) => const ParentResultsScreen()),
  Module(Icons.event_available, 'Attendance', NavSection.daily,
      subtitle: 'Days present & absence',
      builder: (_) => const ParentChildViewScreen()),
  Module(Icons.link, 'Link a Child', NavSection.people,
      subtitle: 'Request a link to your child',
      builder: (_) => const GuardianLinkScreen()),
  Module(Icons.forum, 'Teacher Feedback', NavSection.comms,
      subtitle: 'Messages & updates',
      builder: (_) => const MessagesScreen()),
  Module(Icons.campaign, 'Announcements', NavSection.comms,
      subtitle: 'School, class & emergency notices',
      builder: (_) => const AnnouncementsScreen()),
  Module(Icons.event_available_outlined, 'Events & RSVPs', NavSection.comms,
      subtitle: 'Trips, meetings, consent forms & replies',
      builder: (_) => const EventsScreen()),
  Module(Icons.receipt_long, FeesModule.portalLabel, NavSection.finance,
      subtitle: 'Balances, charges & receipts',
      builder: FeesModule.parentBuilder),
  Module(Icons.lunch_dining, 'Canteen', NavSection.finance,
      subtitle: "My children's purses & top-ups",
      builder: (_) => const CanteenScreen()),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

/// BECE / WASSCE prep: on the school's own grading for the student's class.
/// Set false to pause it (hidden from every menu).
const kBecePrepEnabled = true;

final _studentModules = [
  Module(Icons.person, 'My Profile', NavSection.people,
      subtitle: 'My records, attendance & pickup list',
      builder: (_) => const StudentSelfViewScreen()),
  Module(Icons.emoji_events, 'My Results', NavSection.marking,
      subtitle: 'Scores & grades',
      builder: (_) => const StudentResultsScreen()),
  Module(Icons.campaign, 'Announcements', NavSection.comms,
      subtitle: 'School & class notices',
      builder: (_) => const AnnouncementsScreen()),
  Module(Icons.event_available_outlined, 'Events & RSVPs', NavSection.comms,
      subtitle: 'Trips, meetings & forms to answer',
      builder: (_) => const EventsScreen()),
  Module(Icons.event_note, 'Academic Calendar', NavSection.comms,
      subtitle: 'Assessments & deadlines',
      builder: (_) => const AcademicCalendarScreen()),
  Module(Icons.assignment_turned_in, 'Assignments', NavSection.teaching,
      subtitle: "What's due & submit",
      builder: (_) => const AssignmentsScreen()),
  Module(Icons.auto_stories, 'Study Hub', NavSection.teaching,
      subtitle: 'Corrections, practice, quizzes & vacation',
      builder: (_) => const StudyHubScreen()),
  if (kBecePrepEnabled)
    Module(Icons.menu_book, 'BECE / WASSCE', NavSection.teaching,
        subtitle: 'Prep & mocks',
        builder: (_) => const PrepScreen()),
  Module(Icons.account_balance_wallet, 'My Fees', NavSection.finance,
      subtitle: 'Charges, balances & receipts',
      builder: FeesModule.studentBuilder),
  Module(Icons.lunch_dining, 'Canteen', NavSection.finance,
      subtitle: 'My purse & lunch money',
      builder: (_) => const CanteenScreen()),
  Module(Icons.qr_code, 'My ID', NavSection.people,
      subtitle: 'Digital student ID card',
      builder: StudentQr.qrBuilder),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

final _staffModules = [
  Module(Icons.fact_check, 'Attendance', NavSection.daily,
      subtitle: 'Class & gate recording',
      builder: (_) => const AttendanceScreen()),
  Module(Icons.event_seat_outlined, 'Rooms & Seating', NavSection.daily,
      subtitle: 'Book a room & view exam seating',
      builder: (_) => const RoomsScreen()),
  Module(Icons.qr_code_scanner, 'Check-in', NavSection.daily,
      subtitle: 'Gate arrivals & ID lookups',
      builder: (_) => const StudentCheckInScreen()),
  Module(Icons.security, 'Safety Gate', NavSection.daily,
      subtitle: 'Gate monitoring',
      builder: (_) => const SafetyGateScreen()),
  Module(Icons.assignment, 'Assessments', NavSection.teaching,
      subtitle: 'Exam administration',
      builder: (_) => const AssessmentsScreen()),
  Module(Icons.grid_on, 'OMR Sheets', NavSection.marking,
      subtitle: 'Read bubble-sheet papers & results',
      builder: (_) => const OmrScreen()),
  Module(Icons.shelves, 'Question Bank', NavSection.teaching,
      subtitle: 'Curriculum-aligned questions',
      builder: (_) => const QuestionBankScreen()),
  Module(Icons.auto_awesome, 'AI Question Generator', NavSection.teaching,
      subtitle: 'Request, review & publish AI drafts',
      builder: (_) => const QuestionGenScreen()),
  Module(Icons.workspace_premium, 'Transcripts', NavSection.records,
      subtitle: 'Read & download official student records',
      builder: (_) => const TranscriptsScreen()),
  Module(Icons.tune, 'Remarks Bank', NavSection.records,
      subtitle: 'Reusable report card comments',
      builder: (_) => const ReportCardSetupScreen()),
  Module(Icons.upload_file, 'CSV Report Cards', NavSection.records,
      subtitle: 'Turn a marks sheet into PDFs',
      builder: (_) => const IndependentReportScreen()),
  Module(Icons.lunch_dining, 'Canteen', NavSection.finance,
      subtitle: 'Purses, top-ups & purchases',
      builder: (_) => const CanteenScreen()),
  Module(Icons.inventory_2_outlined, 'Inventory', NavSection.finance,
      subtitle: 'Stock, receipts & shop sales',
      builder: (_) => const InventoryScreen()),
  Module(Icons.point_of_sale_outlined, 'Retail POS', NavSection.finance,
      subtitle: 'Take shop payments',
      builder: (_) => const RetailPosScreen()),
  Module(Icons.campaign, 'Announcements', NavSection.comms,
      subtitle: 'School, class & emergency notices',
      builder: (_) => const AnnouncementsScreen()),
  Module(Icons.event_available_outlined, 'Events & RSVPs', NavSection.comms,
      subtitle: 'Trips, meetings & consent forms',
      builder: (_) => const EventsScreen()),
  Module(Icons.insights_outlined, 'Class Analysis', NavSection.marking,
      subtitle: 'Overview, papers, attendance & rankings',
      builder: (_) => const ClassAnalysisScreen()),
  Module(Icons.school_outlined, 'Student Analysis', NavSection.marking,
      subtitle: 'One pupil across the terms',
      builder: (_) => const StudentAnalysisScreen()),
  Module(Icons.analytics_outlined, 'Assessment Reports', NavSection.marking,
      subtitle: 'Frequency, progress & paper drill-down',
      builder: (_) => const AssessmentReportsScreen()),
  Module(Icons.dynamic_feed, 'Activity Feed', NavSection.records,
      subtitle: 'Who changed what, across the school',
      builder: (_) => const ActivityFeedScreen()),
  Module(Icons.verified_outlined, 'Compliance', NavSection.records,
      subtitle: 'EMIS return & governance filings',
      builder: (_) => const ComplianceScreen()),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

class AdminDashboard extends StatelessWidget {
  const AdminDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return _planAware(() => DashboardScaffold(
          user: user,
          listTitle: 'School Management',
          modules: modulesFor(user.role),
        ));
  }
}

class TeacherDashboard extends StatelessWidget {
  const TeacherDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return _planAware(() => DashboardScaffold(
          user: user,
          listTitle: 'My teaching day',
          modules: modulesFor(user.role),
        ));
  }
}

class ParentDashboard extends StatelessWidget {
  const ParentDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return _planAware(() => DashboardScaffold(
          user: user,
          listTitle: 'My children',
          modules: modulesFor(user.role),
        ));
  }
}

class StudentDashboard extends StatelessWidget {
  const StudentDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return _planAware(() => DashboardScaffold(
          user: user,
          listTitle: 'My learning',
          modules: modulesFor(user.role),
        ));
  }
}

class StaffDashboard extends StatelessWidget {
  const StaffDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return _planAware(() => DashboardScaffold(
          user: user,
          listTitle: 'My duties',
          modules: modulesFor(user.role),
        ));
  }
}

/// Curriculum authors see their two writing surfaces and nothing pupil- or
/// money-related, matching the server's content-editor scope.
final _contentEditorModules = [
  Module(Icons.shelves, 'Question Bank', NavSection.teaching,
      subtitle: 'Write & tag curriculum-aligned questions',
      builder: (_) => const QuestionBankScreen()),
  Module(Icons.library_books, 'Resources', NavSection.teaching,
      subtitle: 'Video, worksheet & PDF library',
      builder: (_) => const ResourcesScreen()),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

class ContentEditorDashboard extends StatelessWidget {
  const ContentEditorDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return DashboardScaffold(
      user: user,
      listTitle: 'Curriculum content',
      modules: _contentEditorModules,
    );
  }
}

/// The finance-only seat: money surfaces and the school's contact details,
/// nothing academic. Matches the server's accountant scope.
final _accountantModules = [
  Module(Icons.account_balance_wallet, FeesModule.adminLabel, NavSection.finance,
      subtitle: 'Bills, payments & receipts',
      builder: FeesModule.adminBuilder),
  Module(Icons.category_outlined, 'Fee Types & Structures', NavSection.finance,
      subtitle: 'Catalogue, term charges & bulk publish',
      builder: (_) => const FeeTypesScreen()),
  Module(Icons.playlist_add_check, 'Bulk Invoices', NavSection.finance,
      subtitle: 'Raise a class & void cancelled bills',
      builder: (_) => const BulkInvoicesScreen()),
  Module(Icons.query_stats, 'Fee Analytics', NavSection.finance,
      subtitle: 'Collected, outstanding & payment trends',
      builder: (_) => const FeeAnalyticsScreen()),
  Module(Icons.lunch_dining, 'Canteen', NavSection.finance,
      subtitle: 'Purses, top-ups & term fees',
      builder: (_) => const CanteenScreen()),
  Module(Icons.pie_chart_outline, 'Canteen Analytics', NavSection.finance,
      subtitle: 'Collected, owing & payment mix',
      builder: (_) => const CanteenAnalyticsScreen()),
  Module(Icons.inventory_2_outlined, 'Inventory', NavSection.finance,
      subtitle: 'Catalogue, stock & shop sales',
      builder: (_) => const InventoryScreen()),
  Module(Icons.storefront_outlined, 'Inventory Analytics', NavSection.finance,
      subtitle: 'Stock value, sales & best sellers',
      builder: (_) => const InventoryAnalyticsScreen()),
  Module(Icons.point_of_sale_outlined, 'Retail POS', NavSection.finance,
      subtitle: 'Counter sales, till & promotions',
      builder: (_) => const RetailPosScreen()),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

final _creditsModule = Module(Icons.toll_outlined, 'Credits & Billing', NavSection.finance,
    subtitle: 'AI & expert credits, top-ups, payments',
    builder: (_) => const CreditsScreen());

final _expertReviewsModule = Module(
    Icons.verified_user_outlined, 'Expert Reviews', NavSection.marking,
    subtitle: 'Human review of marked papers',
    builder: (_) => const ExpertReviewsScreen());

final _expertAssignModule = Module(
    Icons.assignment_ind_outlined, 'Expert Reviews', NavSection.marking,
    subtitle: 'Assign reviews to experts, track SLA',
    builder: (_) => const ExpertReviewsScreen(canAssign: true));

final _expertModules = [
  Module(Icons.fact_check_outlined, 'Review Queue', NavSection.marking,
      subtitle: 'Papers assigned to you',
      builder: (_) => const ExpertReviewsScreen(expertMode: true)),
  Module(Icons.notifications_active_outlined, 'Notification Settings',
      NavSection.comms,
      subtitle: 'Channels & push devices for your account',
      builder: (_) => const NotificationSettingsScreen()),
];

class ExpertDashboard extends StatelessWidget {
  const ExpertDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return DashboardScaffold(
      user: user,
      listTitle: 'Expert reviews',
      modules: modulesFor(user.role),
    );
  }
}

class AccountantDashboard extends StatelessWidget {
  const AccountantDashboard({super.key, required this.user});

  final User user;

  @override
  Widget build(BuildContext context) {
    return DashboardScaffold(
      user: user,
      listTitle: 'School finances',
      modules: modulesFor(user.role),
    );
  }
}

/// Rebuilds a dashboard when the plan changes (an upgrade from My Plan), so
/// the module grid reflects the new features without a restart.
Widget _planAware(Widget Function() build) => ValueListenableBuilder<int>(
      valueListenable: Capabilities.planRevision,
      builder: (_, _, _) => build(),
    );

/// The module set a role may reach — the single source of truth that
/// [`dashboardFor`] uses. Mirrors the backend's per-route role gates.
List<Module> modulesFor(AppRole role) {
  final base = switch (role) {
    AppRole.superAdmin => [
        ..._superAdminModules,
        _creditsModule,
        _expertAssignModule,
      ],
    AppRole.schoolAdmin || AppRole.headteacher => [
        ..._adminModules,
        _creditsModule,
        _expertReviewsModule,
      ],
    AppRole.teacher => [..._teacherModules, _expertReviewsModule],
    AppRole.parent => _parentModules,
    AppRole.student => _studentModules,
    AppRole.staff || AppRole.educationAuthority => _staffModules,
    AppRole.contentEditor => _contentEditorModules,
    AppRole.accountant => [..._accountantModules, _creditsModule],
    AppRole.expert => _expertModules,
  };
  final independent = Capabilities.currentKind == SchoolKind.independent;
  // The workspace owner (and later the co-admin) is the only role that sets up
  // classes. A teammate is a plain teacher and keeps the teacher module set.
  final workspaceAdmin = independent && role == AppRole.schoolAdmin;
  final modules = [
    if (workspaceAdmin) _myClassesModule,
    if (workspaceAdmin) _myTeamModule,
    ...base.where(
        (m) =>
            !(workspaceAdmin && m.label == 'School & Classes') &&
            !(independent &&
                (m.label == 'Rooms & Seating' || m.label == 'Events & RSVPs'))),
    if (independent) _myPlanModule,
  ];
  // The platform operator is administering tenants, not using one: a tenant
  // plan must never hide the tools they need (mirrors the API bypass).
  if (role == AppRole.superAdmin) return modules;
  return _capabilityFiltered(modules);
}

/// Module labels that belong to a school-only feature — hidden in an
/// independent teacher's workspace (the API refuses them too). Keyed by the
/// module's display label so no new field is needed on [Module].
const _moduleFeature = <String, String>{
  'Students': Feature.studentsRegister,
  'My Students': Feature.studentsRegister,
  'My Classes': Feature.classesManage,
  'My Team': Feature.teamManage,
  'School & Classes': Feature.classesManage,
  'Assessments': Feature.assessmentsCreate,
  'Question Bank': Feature.questionBank,
  'AI Question Generator': Feature.aiQuestionGen,
  'Mark Work': Feature.markingAi,
  'OCR Review': Feature.markingAi,
  'Marking Feedback': Feature.markingAi,
  'Analytics': Feature.analyticsClass,
  'Learning Gaps': Feature.analyticsClass,
  'Learning Profiles': Feature.analyticsClass,
  'Report Card Designer': Feature.exportPdf,
  'Staff & Teachers': Feature.staffManage,
  'Parent Linking': Feature.parentStudent,
  'Academic Years': Feature.structureManage,
  'School Structure': Feature.structureManage,
  'Staff Allocations': Feature.structureManage,
  'Guardian Registry': Feature.parentStudent,
  'Accounts & Access': Feature.staffManage,
  'Link a Child': Feature.parentStudent,
  'Safety Gate': Feature.gate,
  'Safety Training': Feature.gate,
  'Check-in': Feature.gate,
  'SMS to Parents': Feature.sms,
  'Audit Log': Feature.audit,
  'Announcements': Feature.announcements,
  'Parent Meetings': Feature.reportApproval,
  'Transcripts': Feature.reportApproval,
  'Report Card Publishing': Feature.reportApproval,
  'Report Card Setup': Feature.reportApproval,
  'Remarks Bank': Feature.reportApproval,
  FeesModule.adminLabel: Feature.fees,
  'Fee Types & Structures': Feature.fees,
  'Bulk Invoices': Feature.fees,
  'Fee Analytics': Feature.fees,
  'Canteen': Feature.fees,
  'Canteen Analytics': Feature.fees,
  'Inventory': Feature.fees,
  'Inventory Analytics': Feature.fees,
  'Retail POS': Feature.fees,
  'OMR Sheets': Feature.assessmentsCreate,
  // Phase 4 analytics read school-wide server projections, so an independent
  // workspace (a single teacher on a device) cannot use them.
  'Class Analysis': Feature.analyticsSchool,
  'Student Analysis': Feature.analyticsSchool,
  'Assessment Reports': Feature.analyticsSchool,
  'Scoring Profiles': Feature.analyticsSchool,
  'Teacher Reports': Feature.analyticsSchool,
  'Attendance': Feature.attendance,
  'Activity Feed': Feature.audit,
  'Compliance': Feature.analyticsSchool,
};

/// Whether a module's feature is available. "Reports & Export" is the one
/// module with two plan flags (Excel and PDF): it stays visible while either
/// export format is included.
bool _moduleAllowed(String label) {
  if (label == 'Reports & Export') {
    return Capabilities.current(Feature.exportXlsx) ||
        Capabilities.current(Feature.exportPdf);
  }
  final feature = _moduleFeature[label];
  return feature == null || Capabilities.current(feature);
}

/// Removes modules the current workspace's kind or plan cannot use (an
/// independent teacher loses the school-only modules; in live billing mode a
/// plan without a feature hides it too). Testing mode keeps everything open.
List<Module> _capabilityFiltered(List<Module> modules) => [
      for (final m in modules)
        if (_moduleAllowed(m.label)) m,
    ];


/// The dashboard widget for a signed-in [user].
Widget dashboardFor(User user) => switch (user.role) {
      AppRole.superAdmin ||
      AppRole.schoolAdmin ||
      AppRole.headteacher =>
        AdminDashboard(user: user),
      AppRole.teacher => TeacherDashboard(user: user),
      AppRole.parent => ParentDashboard(user: user),
      AppRole.student => StudentDashboard(user: user),
      AppRole.staff || AppRole.educationAuthority => StaffDashboard(user: user),
      AppRole.contentEditor => ContentEditorDashboard(user: user),
      AppRole.accountant => AccountantDashboard(user: user),
      AppRole.expert => ExpertDashboard(user: user),
    };