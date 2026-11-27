import 'dart:convert';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:flutter/foundation.dart' show visibleForTesting;
import 'package:flutter/services.dart' show rootBundle;
import 'package:pdf/pdf.dart';
import 'package:pdf/widgets.dart' as pw;

import '../../core/models/assessment.dart';
import '../../core/models/class_ladder.dart';
import '../../core/models/class_room.dart';
import '../../core/models/grading.dart';
import '../../core/models/school.dart';
import '../../core/models/school_term.dart';
import '../../core/models/student.dart';
import '../../core/models/submission.dart';
import '../../core/models/subjects.dart';
import '../../core/theme/app_theme.dart';
import 'reporting_service.dart';

// ---------------------------------------------------------------------------
// Template identity
// ---------------------------------------------------------------------------

/// The three print-ready report-card layouts shipped with SOLVANTA.
///
/// Every template renders exactly the same [ReportCardData], so the picker can
/// swap layouts (and the live preview) without touching the data layer.
enum ReportCardTemplate {
  /// Ghanaian (GES) terminal report: crest masthead, class score / exam score
  /// grid, 1–9 grades with subject positions, conduct lines and grading key.
  classic('Terminal report'),

  /// Airy: white masthead, navy rules, per-subject bars, oversized overall.
  modern('Modern'),

  /// Ghanaian academic transcript: particulars, subject × term record,
  /// grading key and the headteacher's certification.
  transcript('Transcript');

  const ReportCardTemplate(this.label);

  /// Picker label shown under the preview and on the chips.
  final String label;
}

// ---------------------------------------------------------------------------
// Grading — each school's own scheme for the student's class
// ---------------------------------------------------------------------------

/// [scheme]'s aggregate: the grades of its core subjects plus its best
/// `bestOthers` other subjects, summed (lower is better). `null` when the
/// scheme prints no aggregate or the card doesn't have enough grades yet.
int? schemeAggregate(GradingScheme scheme, List<SubjectResult> subjects) {
  if (!scheme.showAggregate) return null;
  final cores = <int>[];
  final others = <int>[];
  for (final s in subjects) {
    final g = int.tryParse(s.termGrade ?? '');
    if (g == null) continue;
    (scheme.coreSubjects.contains(s.subjectId) ? cores : others).add(g);
  }
  others.sort();
  if (cores.length < scheme.coreSubjects.length ||
      others.length < scheme.bestOthers ||
      cores.length + scheme.bestOthers == 0) {
    return null;
  }
  return [...cores, ...others.take(scheme.bestOthers)]
      .fold<int>(0, (a, b) => a + b);
}

/// `Aggregate (best 6)` — the count of subjects [scheme] sums.
String aggregateLabel(GradingScheme scheme) =>
    'Aggregate (best ${scheme.coreSubjects.length + scheme.bestOthers})';

/// `40%` — a weight without a needless `.0`.
String weightLabel(double w) =>
    '${w == w.roundToDouble() ? w.toInt() : w.toStringAsFixed(1)}%';

/// 1, 2 or 3 from a term name (`Term 2`, `Second Term` → 2); 1 if unclear.
int termNumber(String name) {
  final n = name.toLowerCase();
  final digit = RegExp(r'\d').firstMatch(n);
  if (digit != null) return int.parse(digit.group(0)!);
  if (n.contains('third')) return 3;
  if (n.contains('second')) return 2;
  return 1;
}

/// One term on the year chart: its name and average out of 100 (`null` when
/// nothing was marked).
class YearTerm {
  const YearTerm(this.name, this.average);

  final String name;
  final double? average;
}

/// A student's academic year so far: each term out of 100, a total out of
/// 100 × terms, and the year average — the figure promotion is decided on.
class YearProgress {
  const YearProgress(this.terms);

  final List<YearTerm> terms;

  List<Map<String, dynamic>> toJson() => [
        for (final t in terms) {'name': t.name, 'average': t.average},
      ];

  factory YearProgress.fromJson(List<dynamic> j) => YearProgress([
        for (final t in j.cast<Map<String, dynamic>>())
          YearTerm(t['name'] as String, _d(t['average'])),
      ]);

  List<double> get _marked => [
        for (final t in terms)
          if (t.average != null) t.average!,
      ];

  /// Sum of the term averages (`215.5`), or `null` with none marked.
  double? get total =>
      _marked.isEmpty ? null : _marked.reduce((a, b) => a + b);

  /// `300` for three marked terms.
  int get outOf => _marked.length * 100;

  /// Mean of the term averages, or `null` with none marked.
  double? get average => total == null ? null : total! / _marked.length;

  /// `(68.5 + 72.0 + 75.0) ÷ 3 = 71.8` — how [average] is worked out.
  String get formula {
    final a = average;
    if (a == null) return '';
    final parts = _marked.map((m) => m.toStringAsFixed(1)).join(' + ');
    return _marked.length == 1
        ? '${_marked.single.toStringAsFixed(1)} (one term so far)'
        : '($parts) ÷ ${_marked.length} = ${a.toStringAsFixed(1)}';
  }
}

/// `1st`, `2nd`, `3rd`, `11th`, `22nd`…
String ordinal(int n) {
  final teen = n % 100 >= 11 && n % 100 <= 13;
  final suffix = teen
      ? 'th'
      : switch (n % 10) {
          1 => 'st',
          2 => 'nd',
          3 => 'rd',
          _ => 'th',
        };
  return '$n$suffix';
}

const _months = [
  'Jan',
  'Feb',
  'Mar',
  'Apr',
  'May',
  'Jun',
  'Jul',
  'Aug',
  'Sep',
  'Oct',
  'Nov',
  'Dec',
];

/// `2026-12-18` → `18 Dec 2026`; anything unparseable comes back as is.
String longDate(String iso) {
  final d = DateTime.tryParse(iso);
  if (d == null) return iso;
  return '${d.day} ${_months[d.month - 1]} ${d.year}';
}

// ---------------------------------------------------------------------------
// Shared data model — what all three templates agree to render
// ---------------------------------------------------------------------------

/// One subject's aggregated result on a report card.
class SubjectResult {
  const SubjectResult({
    required this.subjectId,
    required this.name,
    required this.average,
    required this.grade,
    required this.marked,
    required this.of,
    this.classScore,
    this.examScore,
    this.total,
    this.partial = false,
    this.position,
    this.positionOf = 0,
    this.classAverage,
    this.termGrade,
    this.termRemark = '',
    this.teacherInitials = '',
  });

  /// Curriculum code (`MATH`, `ENG`, …).
  final String subjectId;

  /// Display name for [subjectId] (`Mathematics`).
  final String name;

  /// Mean percentage across marked work, or `null` when nothing is marked.
  final double? average;

  /// Letter grade for [average] (`A`–`E`), or `–` when unmarked.
  final String grade;

  /// How many of the [of] assessments carry a mark.
  final int marked;
  final int of;

  /// Class work scaled to the scheme's class weight, or `null` when none is
  /// marked.
  final double? classScore;

  /// End-of-term exam scaled to the scheme's exam weight, or `null` when not
  /// marked.
  final double? examScore;

  /// Terminal total out of 100, or `null` when nothing is marked.
  final double? total;

  /// True when only one of class score / exam is in, so [total] is that
  /// component's percentage rather than the weighted sum.
  final bool partial;

  /// Position in class for this subject, or `null` when unranked.
  final int? position;
  final int positionOf;

  /// The class mean for this subject across the cohort's marked work, or
  /// `null` when no classmates' marks are on record — the marker on the
  /// performance bar. Frozen cards saved before it existed read back null.
  final double? classAverage;

  /// The school's grade for [total] (`1`, `A1`, `B`…), or `null` when
  /// unmarked, and that band's remark (`Highest`, `Credit`…).
  final String? termGrade;
  final String termRemark;

  /// Initials of the teacher who set this subject's work this term (`EM`).
  final String teacherInitials;

  /// Print-safe label for [average] — `78.5%`, or `–` when unmarked.
  String get averageLabel =>
      average == null ? '–' : '${average!.toStringAsFixed(1)}%';

  String get classScoreLabel =>
      classScore == null ? '–' : classScore!.toStringAsFixed(1);
  String get examScoreLabel =>
      examScore == null ? '–' : examScore!.toStringAsFixed(1);

  /// `78.5`, `78.5*` when [partial], or `–`.
  String get totalLabel =>
      total == null ? '–' : '${total!.toStringAsFixed(1)}${partial ? '*' : ''}';

  /// `2nd`, or `–` when unranked.
  String get positionLabel => position == null ? '–' : ordinal(position!);

  Map<String, dynamic> toJson() => {
        'subjectId': subjectId,
        'name': name,
        'average': average,
        'grade': grade,
        'marked': marked,
        'of': of,
        'classScore': classScore,
        'examScore': examScore,
        'total': total,
        'partial': partial,
        'position': position,
        'positionOf': positionOf,
        'classAverage': classAverage,
        'termGrade': termGrade,
        'termRemark': termRemark,
        'teacherInitials': teacherInitials,
      };

  factory SubjectResult.fromJson(Map<String, dynamic> j) => SubjectResult(
        subjectId: j['subjectId'] as String,
        name: j['name'] as String,
        average: _d(j['average']),
        grade: j['grade'] as String,
        marked: (j['marked'] as num).toInt(),
        of: (j['of'] as num).toInt(),
        classScore: _d(j['classScore']),
        examScore: _d(j['examScore']),
        total: _d(j['total']),
        partial: (j['partial'] ?? false) as bool,
        position: (j['position'] as num?)?.toInt(),
        positionOf: ((j['positionOf'] ?? 0) as num).toInt(),
        classAverage: _d(j['classAverage']),
        termGrade: j['termGrade'] as String?,
        termRemark: (j['termRemark'] ?? '') as String,
        teacherInitials: (j['teacherInitials'] ?? '') as String,
      );
}

/// `Ms. Efua Mensah` → `EM`; titles are skipped.
String initialsOf(String name) {
  const titles = {'MR', 'MRS', 'MS', 'MISS', 'DR', 'MADAM', 'REV', 'PROF', 'SIR'};
  return [
    for (final w in name.split(RegExp(r'[\s.]+')))
      if (w.isNotEmpty && !titles.contains(w.toUpperCase())) w[0].toUpperCase(),
  ].take(3).join();
}

double? _d(Object? v) => (v as num?)?.toDouble();

/// Attendance for the term, in school days.
class ReportAttendance {
  const ReportAttendance({required this.daysTotal, required this.daysPresent});

  /// Days recorded for the student (present, late, absent, excused).
  final int daysTotal;

  /// Days counted as present (present + late), matching the exports.
  final int daysPresent;

  /// `58/60 days present`, or `–` when there is no attendance to show.
  String get label =>
      daysTotal == 0 ? '–' : '$daysPresent/$daysTotal days present';

  /// Percentage of days present, or `null` when nothing is recorded.
  double? get rate => daysTotal == 0 ? null : 100 * daysPresent / daysTotal;

  Map<String, dynamic> toJson() =>
      {'daysTotal': daysTotal, 'daysPresent': daysPresent};

  factory ReportAttendance.fromJson(Map<String, dynamic> j) => ReportAttendance(
        daysTotal: (j['daysTotal'] as num).toInt(),
        daysPresent: (j['daysPresent'] as num).toInt(),
      );
}

/// One term's headline result — the rows of the transcript summary table.
class TermRecord {
  const TermRecord({
    required this.termLabel,
    required this.overall,
    required this.grade,
    required this.rank,
    required this.classSize,
    this.subjects = const [],
    this.aggregate,
  });

  /// `Term 1 · 2026/2027`.
  final String termLabel;

  /// Overall average for the term, or `null` when nothing was marked.
  final double? overall;

  /// Letter grade for [overall].
  final String grade;

  /// Class position for the term, or `null` when unranked.
  final int? rank;

  /// How many classmates were ranked that term.
  final int classSize;

  /// That term's subject results — the columns of the transcript record.
  final List<SubjectResult> subjects;

  /// That term's aggregate, or `null`.
  final int? aggregate;

  Map<String, dynamic> toJson() => {
        'termLabel': termLabel,
        'overall': overall,
        'grade': grade,
        'rank': rank,
        'classSize': classSize,
        'subjects': [for (final x in subjects) x.toJson()],
        'aggregate': aggregate,
      };

  factory TermRecord.fromJson(Map<String, dynamic> j) => TermRecord(
        termLabel: j['termLabel'] as String,
        overall: _d(j['overall']),
        grade: j['grade'] as String,
        rank: (j['rank'] as num?)?.toInt(),
        classSize: (j['classSize'] as num).toInt(),
        subjects: [
          for (final x in (j['subjects'] ?? const []) as List)
            SubjectResult.fromJson(x as Map<String, dynamic>),
        ],
        aggregate: (j['aggregate'] as num?)?.toInt(),
      );
}

/// The single source of truth every report-card template renders.
///
/// Built once by [ReportCardDataBuilder.build] and handed to both the on-screen
/// preview and [buildReportCardPdf], so the preview and the printed page can
/// never disagree.
class ReportCardData {
  const ReportCardData({
    required this.studentName,
    required this.studentId,
    required this.admissionNo,
    required this.classId,
    required this.schoolName,
    required this.schoolMotto,
    required this.schoolContact,
    required this.termLabel,
    required this.subjects,
    required this.overall,
    required this.overallGrade,
    required this.rank,
    required this.classSize,
    required this.attendance,
    required this.remark,
    required this.teacherName,
    required this.history,
    required this.generatedAt,
    this.gender = '',
    this.dateOfBirth = '',
    this.admissionDate = '',
    this.studentStatus = '',
    this.termName = '',
    this.academicYear = '',
    this.vacationDate = '',
    this.promotedTo,
    this.termNumber = 1,
    this.outcome,
    this.year = const YearProgress([]),
    this.interventionNeeded = false,
    this.feesOwing,
    this.nextTermFees,
    this.nextTermBegins = '',
    this.conduct = '',
    this.attitude = '',
    this.interest = '',
    this.headRemark = '',
    this.approvedBy = '',
    this.approvedAt = '',
    this.rollSize = 0,
    this.aggregate,
    this.scheme = gesBasicPreset,
    this.photoUrl = '',
  });

  final String studentName;
  final String studentId;
  final String admissionNo;

  /// The pupil's passport photo (data URI or URL) for the card header; empty
  /// when none is on file.
  final String photoUrl;
  final String classId;
  final String schoolName;
  final String schoolMotto;
  final String schoolContact;
  final String termLabel;

  /// Per-subject rows, sorted by name.
  final List<SubjectResult> subjects;

  /// Mean across every marked assessment, or `null` when nothing is marked.
  final double? overall;
  final String overallGrade;

  /// Class position, or `null` when the student could not be ranked.
  final int? rank;
  final int classSize;

  final ReportAttendance? attendance;

  /// Neutral, text-only class teacher's remark (never colour-coded).
  final String remark;

  /// Class teacher's name for the signature block (may be empty).
  final String teacherName;

  /// Prior terms — the transcript template's summary table. Model-ready for
  /// multi-term history; today it carries the current term only.
  final List<TermRecord> history;

  /// When this card was built, printed in the footer.
  final DateTime generatedAt;

  final String gender;

  /// `yyyy-MM-dd`, or `''` when not on record.
  final String dateOfBirth;
  final String admissionDate;
  final String studentStatus;

  /// `Term 1` and `2026/2027` — printed separately on Ghanaian cards.
  final String termName;
  final String academicYear;

  /// Last day of term (`yyyy-MM-dd`).
  final String vacationDate;

  /// The class the student is promoted to — set only when the Term 3
  /// [outcome] is [YearOutcome.promoted].
  final String? promotedTo;

  /// 1, 2 or 3 — from the term's name.
  final int termNumber;

  /// The end-of-year decision on the Term 3 card, or `null` (other terms, or
  /// the school decides by hand).
  final YearOutcome? outcome;

  /// This academic year's terms so far — the progress chart from Term 2 on.
  final YearProgress year;

  /// The year average so far is under the scheme's parent-meeting mark.
  final bool interventionNeeded;

  /// Unpaid balance on the student's invoices (GH₵), and the fees set for
  /// their class next term — `null` where the Fees module has nothing, so
  /// the line is left to be written in.
  final int? feesOwing;
  final int? nextTermFees;

  /// When school reopens (`yyyy-MM-dd`), or `''` until announced.
  final String nextTermBegins;

  /// The class teacher's assessment of the pupil, and the headteacher's
  /// remark — written on the term report; `''` leaves a line to fill in.
  final String conduct;
  final String attitude;
  final String interest;
  final String headRemark;

  /// Who approved the card and when — set only on an approved (frozen) card.
  final String approvedBy;
  final String approvedAt;

  /// True for a card the headteacher has approved: its contents are frozen.
  bool get approved => approvedBy.isNotEmpty;

  /// Everything on the card, for the frozen copy kept on approval.
  Map<String, dynamic> toJson() => {
        'studentName': studentName,
        'studentId': studentId,
        'admissionNo': admissionNo,
        'classId': classId,
        'schoolName': schoolName,
        'schoolMotto': schoolMotto,
        'schoolContact': schoolContact,
        'termLabel': termLabel,
        'subjects': [for (final x in subjects) x.toJson()],
        'overall': overall,
        'overallGrade': overallGrade,
        'rank': rank,
        'classSize': classSize,
        'attendance': attendance?.toJson(),
        'remark': remark,
        'teacherName': teacherName,
        'history': [for (final t in history) t.toJson()],
        'generatedAt': generatedAt.toIso8601String(),
        'gender': gender,
        'dateOfBirth': dateOfBirth,
        'admissionDate': admissionDate,
        'studentStatus': studentStatus,
        if (photoUrl.isNotEmpty) 'photoUrl': photoUrl,
        'termName': termName,
        'academicYear': academicYear,
        'vacationDate': vacationDate,
        'promotedTo': promotedTo,
        'termNumber': termNumber,
        'outcome': outcome?.name,
        'year': year.toJson(),
        'interventionNeeded': interventionNeeded,
        'feesOwing': feesOwing,
        'nextTermFees': nextTermFees,
        'nextTermBegins': nextTermBegins,
        'conduct': conduct,
        'attitude': attitude,
        'interest': interest,
        'headRemark': headRemark,
        'approvedBy': approvedBy,
        'approvedAt': approvedAt,
        'rollSize': rollSize,
        'aggregate': aggregate,
        'scheme': scheme.toJson(),
      };

  factory ReportCardData.fromJson(Map<String, dynamic> j) => ReportCardData(
        studentName: j['studentName'] as String,
        studentId: j['studentId'] as String,
        admissionNo: (j['admissionNo'] ?? '') as String,
        classId: j['classId'] as String,
        schoolName: (j['schoolName'] ?? '') as String,
        schoolMotto: (j['schoolMotto'] ?? '') as String,
        schoolContact: (j['schoolContact'] ?? '') as String,
        termLabel: (j['termLabel'] ?? '') as String,
        subjects: [
          for (final x in (j['subjects'] ?? const []) as List)
            SubjectResult.fromJson(x as Map<String, dynamic>),
        ],
        overall: _d(j['overall']),
        overallGrade: (j['overallGrade'] ?? '–') as String,
        rank: (j['rank'] as num?)?.toInt(),
        classSize: ((j['classSize'] ?? 0) as num).toInt(),
        attendance: j['attendance'] == null
            ? null
            : ReportAttendance.fromJson(j['attendance'] as Map<String, dynamic>),
        remark: (j['remark'] ?? '') as String,
        teacherName: (j['teacherName'] ?? '') as String,
        history: [
          for (final t in (j['history'] ?? const []) as List)
            TermRecord.fromJson(t as Map<String, dynamic>),
        ],
        generatedAt:
            DateTime.tryParse((j['generatedAt'] ?? '') as String) ?? DateTime.now(),
        gender: (j['gender'] ?? '') as String,
        photoUrl: (j['photoUrl'] ?? '') as String,
        dateOfBirth: (j['dateOfBirth'] ?? '') as String,
        admissionDate: (j['admissionDate'] ?? '') as String,
        studentStatus: (j['studentStatus'] ?? '') as String,
        termName: (j['termName'] ?? '') as String,
        academicYear: (j['academicYear'] ?? '') as String,
        vacationDate: (j['vacationDate'] ?? '') as String,
        promotedTo: j['promotedTo'] as String?,
        termNumber: ((j['termNumber'] ?? 1) as num).toInt(),
        outcome: YearOutcome.values
            .where((o) => o.name == j['outcome'])
            .firstOrNull,
        year: YearProgress.fromJson((j['year'] ?? const []) as List),
        interventionNeeded: (j['interventionNeeded'] ?? false) as bool,
        feesOwing: (j['feesOwing'] as num?)?.toInt(),
        nextTermFees: (j['nextTermFees'] as num?)?.toInt(),
        nextTermBegins: (j['nextTermBegins'] ?? '') as String,
        conduct: (j['conduct'] ?? '') as String,
        attitude: (j['attitude'] ?? '') as String,
        interest: (j['interest'] ?? '') as String,
        headRemark: (j['headRemark'] ?? '') as String,
        approvedBy: (j['approvedBy'] ?? '') as String,
        approvedAt: (j['approvedAt'] ?? '') as String,
        rollSize: ((j['rollSize'] ?? 0) as num).toInt(),
        aggregate: (j['aggregate'] as num?)?.toInt(),
        scheme: j['scheme'] == null
            ? gesBasicPreset
            : GradingScheme.fromJson(j['scheme'] as Map<String, dynamic>),
      );

  /// This card with [changes] applied (any of its JSON fields).
  ReportCardData copyWithJson(Map<String, dynamic> changes) =>
      ReportCardData.fromJson({...toJson(), ...changes});

  /// Students on the class register ("No. on roll").
  final int rollSize;

  /// The scheme's aggregate (lower is better), or `null`.
  final int? aggregate;

  /// The school's grading scheme for this student's class — its weights
  /// head the marks table and its bands make the grading key.
  final GradingScheme scheme;

  /// `2nd`, or `–` when unranked.
  String get positionLabel => rank == null ? '–' : ordinal(rank!);

  /// Sum of subject totals (`452.5`), or `null` when nothing is marked.
  double? get totalScore {
    final t = subjects.where((s) => s.total != null);
    return t.isEmpty ? null : t.fold<double>(0, (a, s) => a + s.total!);
  }

  /// Number of subjects with a total — the denominator of [totalScore].
  int get gradedSubjects => subjects.where((s) => s.total != null).length;

  /// True when any subject total is class work or exam only.
  bool get hasPartial => subjects.any((s) => s.partial);

  /// `2 of 6`, or `–` when unranked.
  String get rankLabel =>
      rank == null || classSize == 0 ? '–' : '$rank of $classSize';

  /// `86.0%`, or `–` when nothing is marked.
  String get overallLabel =>
      overall == null ? '–' : '${overall!.toStringAsFixed(1)}%';

  // --- Statistics (shared by every template's stats strip) -----------------

  /// Subjects carrying a [SubjectResult.average], highest first.
  List<SubjectResult> get _rankedByAverage {
    final marked = subjects.where((s) => s.average != null).toList()
      ..sort((a, b) => b.average!.compareTo(a.average!));
    return marked;
  }

  /// The pupil's strongest subject this term, or `null` when nothing is marked.
  SubjectResult? get bestSubject =>
      _rankedByAverage.isEmpty ? null : _rankedByAverage.first;

  /// The pupil's weakest marked subject, or `null` when nothing is marked.
  SubjectResult? get weakestSubject =>
      _rankedByAverage.isEmpty ? null : _rankedByAverage.last;

  /// How many marked subjects reach the scheme's pass mark.
  int get subjectsPassed => subjects
      .where((s) => s.average != null && s.average! >= scheme.passMark)
      .length;

  /// How many subjects carry any mark.
  int get subjectsMarked => subjects.where((s) => s.average != null).length;

  /// `5 / 6` passed, or `–` when nothing is marked.
  String get passLabel =>
      subjectsMarked == 0 ? '–' : '$subjectsPassed / $subjectsMarked';

  /// Pass rate as a percentage, or `null` when nothing is marked.
  double? get passRate => subjectsMarked == 0
      ? null
      : 100 * subjectsPassed / subjectsMarked;

  // --- Performance insights (strengths vs. things to work on) -------------

  /// The average that counts as a strength: the floor of the scheme's top
  /// band (`80` on the GES 9-point scale, `75` on the WAEC one).
  double get strongAt {
    var top = 0.0;
    for (final b in scheme.bands) {
      if (b.min > top) top = b.min;
    }
    return top;
  }

  /// Marked subjects at or above [strongAt] — the pupil's strengths,
  /// strongest first.
  List<SubjectResult> get strengthSubjects => [
        for (final s in _rankedByAverage)
          if (s.average! >= strongAt) s,
      ];

  /// Marked subjects that pass but sit below [strongAt] — steady work.
  List<SubjectResult> get steadySubjects => [
        for (final s in subjects)
          if (s.average != null &&
              s.average! >= scheme.passMark &&
              s.average! < strongAt)
            s,
      ];

  /// Marked subjects below the pass mark, weakest first — the ones that
  /// need more attention.
  List<SubjectResult> get focusSubjects {
    final focus = [
      for (final s in subjects)
        if (s.average != null && s.average! < scheme.passMark) s,
    ];
    return focus..sort((a, b) => a.average!.compareTo(b.average!));
  }

  /// Subjects with no mark recorded this term.
  List<SubjectResult> get unmarkedSubjects => [
        for (final s in subjects)
          if (s.average == null) s,
      ];

  /// [gradeSpread] ordered best band first — the slices of the grade-spread
  /// pie, so the scheme's own bands pick both the order and the labels.
  List<(String, int)> get gradeSpreadByBand {
    final spread = gradeSpread;
    return [
      for (final b in scheme.bands)
        if (spread.containsKey(b.grade)) (b.grade, spread[b.grade]!),
    ];
  }

  /// Count of each letter grade across marked subjects (`{A: 3, B: 2}`),
  /// for the grade-spread bar.
  Map<String, int> get gradeSpread {
    final out = <String, int>{};
    for (final s in subjects) {
      if (s.average == null) continue;
      final g = (s.termGrade ?? s.grade).trim();
      if (g.isEmpty || g == '–') continue;
      out[g] = (out[g] ?? 0) + 1;
    }
    return out;
  }

  /// The insights' strengths line: the top-band subjects with their marks,
  /// or the best so far when nothing reaches [strongAt].
  String get strengthsLine => strengthSubjects.isNotEmpty
      ? insightNames(strengthSubjects)
      : bestSubject == null
          ? 'no marks yet'
          : '${bestSubject!.name} ${bestSubject!.averageLabel} · best so far';

  /// The insights' focus line: subjects below the pass mark, weakest
  /// first — or the next goal when everything marked has passed.
  String get focusLine => focusSubjects.isNotEmpty
      ? insightNames(focusSubjects)
      : subjectsMarked == 0
          ? 'no marks yet'
          : 'Next goal: keep every subject at '
              '${scheme.passMark.round()}% or above';

  /// The term before this one on the card — `history` is oldest-first with
  /// this term last — or `null` on a card that has only one term.
  TermRecord? get previousTerm =>
      history.length >= 2 ? history[history.length - 2] : null;

  /// The previous term's average per subject, the baseline the insights'
  /// up/down arrows read against. Empty when there is no previous term.
  Map<String, double> get previousSubjectAverages {
    final prev = previousTerm;
    if (prev == null) return const {};
    return {
      for (final s in prev.subjects)
        if (s.average != null) s.subjectId: s.average!,
    };
  }

  /// Marked terms on the year so far — a trend line draws from two up.
  int get trendTerms => year.terms.where((t) => t.average != null).length;
}

/// `Mathematics 92.0% · Integrated Science 84.0% · +1 more` — subjects
/// with their marks, capped at [max] so a long list stays one glanceable
/// line. Shared by the preview and the printed card so the two can never
/// disagree on what the insights say.
String insightNames(List<SubjectResult> list, {int max = 3}) {
  final out = [for (final s in list.take(max)) '${s.name} ${s.averageLabel}'];
  if (list.length > max) out.add('+${list.length - max} more');
  return out.join(' · ');
}

/// One plain sentence about the term: the pupil's average and where the
/// work stands — the weakest subjects when any sit under the pass mark,
/// otherwise the spread between strongest and weakest. Shared by the
/// preview and the printed card.
String insightSummary(ReportCardData d) {
  final first =
      d.studentName.trim().split(RegExp(r'\s+')).firstOrNull ?? d.studentName;
  if (d.subjectsMarked == 0 || d.overall == null) {
    return 'No work has been marked for $first yet.';
  }
  final head = '$first averaged ${d.overallLabel}';
  final focus = d.focusSubjects;
  if (focus.isNotEmpty) {
    final shown = [for (final s in focus.take(3)) s.name];
    final more = focus.length - shown.length;
    var names = shown.length == 1
        ? shown.single
        : '${shown.take(shown.length - 1).join(', ')} and ${shown.last}';
    if (more > 0) names = '$names and $more more';
    return '$head; $names ${focus.length == 1 ? 'is' : 'are'} below the '
        '${d.scheme.passMark.round()}% pass mark.';
  }
  final best = d.bestSubject;
  if (best == null) return head;
  final weak = d.weakestSubject;
  return weak != null && weak.name != best.name
      ? '$head, strongest in ${best.name} and weakest in ${weak.name}.'
      : '$head, strongest in ${best.name}.';
}

// ---------------------------------------------------------------------------
// Builder
// ---------------------------------------------------------------------------

/// Turns raw assessment data into [ReportCardData] — the aggregates, the class
/// rank and the teacher's remark live here so all three templates share them.
class ReportCardDataBuilder {
  const ReportCardDataBuilder._();

  /// Builds the report card for [student] for [term].
  ///
  /// Only assessments dated inside [term] count (undated ones are taken as
  /// this term's). [roster] is walked for the class positions; [pastTerms]
  /// adds earlier columns to the transcript; [attendance] is optional so a
  /// card still renders with no roll data — the caller scopes it to [term].
  /// Scores and grades follow the scheme [grading] sets for the class (found
  /// through [classes]); without one, the GES default.
  static ReportCardData build({
    required Student student,
    required School school,
    required SchoolTerm term,
    required List<Assessment> assessments,
    required List<AssessmentSubmission> subs,
    required List<Student> roster,
    List<FinishedTerm> pastTerms = const [],
    String teacherName = '',
    ({int total, int present})? attendance,
    GradingConfig? grading,
    List<ClassRoom> classes = const [],
    int? feesOwing,
    int? Function(String classId)? nextTermFeesFor,
    Map<String, List<ReportCardRow>> assignmentRows = const {},
  }) {
    final config = grading ?? GradingConfig.fallback;
    final inTerm = [
      for (final a in assessments)
        if (a.date.isEmpty || term.contains(a.date)) a,
    ];
    // Assignment rows are term-scoped by their deadline, exactly as an
    // assessment is by its date, so a Term 1 piece of homework is not
    // counted again on the Term 2 card.
    final inTermAssignments = <String, List<ReportCardRow>>{};
    for (final e in assignmentRows.entries) {
      final kept = [
        for (final r in e.value)
          if (r.date.isEmpty || term.contains(r.date)) r,
      ];
      if (kept.isNotEmpty) inTermAssignments[e.key] = kept;
    }
    // The class the term was sat in: read off the student's own marked work,
    // so a card re-printed after end-of-year promotion (JHS2A → JHS3A)
    // still reports the JHS2A term. Their current class when nothing is
    // marked yet.
    final termClass = _classSatIn(student, inTerm, subs) ?? student.classId;
    final scheme = config.schemeFor(termClass, classes);
    final satTermClass = {
      for (final a in inTerm)
        if (a.classId == termClass)
          for (final sub in subs)
            if (sub.assessmentId == a.id) sub.studentId,
    };
    final classmates = [
      for (final s in roster)
        if (s.classId == termClass || satTermClass.contains(s.id)) s,
    ];
    final current = _termResult(
      scheme: scheme,
      student: student,
      classId: termClass,
      assessments: inTerm,
      subs: subs,
      assignmentRows: inTermAssignments,
      cohort: classmates,
    );

    final att = attendance == null || attendance.total == 0
        ? null
        : ReportAttendance(
            daysTotal: attendance.total,
            daysPresent: attendance.present,
          );

    // Earlier terms, oldest first; this academic year's make the year view.
    final past = [
      for (final f in [...pastTerms]
        ..sort((a, b) => a.term.start.compareTo(b.term.start)))
        if (f.term.start != term.start)
          (
            term: f.term,
            // Graded as it was awarded: the set-up in force when it ended.
            record: _pastRecord(
              student,
              f.term,
              assessments,
              subs,
              roster,
              f.grading,
              classes,
              assignmentRows,
            ),
          ),
    ];
    final number = termNumber(term.name);
    final year = YearProgress([
      for (final p in past)
        if (p.term.year == term.year)
          YearTerm(p.term.name, p.record?.overall),
      YearTerm(term.name, current.overall),
    ]);
    final yearAverage = year.average;

    // Term 3 settles the year by the school's thresholds for this class.
    final nextClass = nextClassId(termClass, classes);
    final outcome = number == 3 && yearAverage != null
        ? scheme.outcomeFor(yearAverage, finalClass: nextClass == null)
        : null;
    final intervention =
        number >= 2 && yearAverage != null && scheme.needsIntervention(yearAverage);

    final remark = _remarkFor(
      student.firstName,
      current.overall,
      current.rank,
      current.ranked,
      current.subjects,
      outcome: outcome,
      nextClass: nextClass,
      classLevel: classLevel(termClass),
      intervention: intervention,
    );

    return ReportCardData(
      studentName: student.fullName,
      studentId: student.id,
      admissionNo: student.admissionNo,
      classId: termClass,
      schoolName: school.name,
      schoolMotto: school.motto,
      schoolContact: [
        school.address,
        school.phone,
      ].where((x) => x.trim().isNotEmpty).join(' · '),
      termLabel: term.label,
      subjects: current.subjects,
      overall: current.overall,
      overallGrade: current.overall == null
          ? '–'
          : scheme.bandFor(current.overall!).grade,
      rank: current.rank,
      classSize: current.ranked,
      attendance: att,
      remark: remark,
      teacherName: teacherName,
      history: [
        for (final p in past) ?p.record,
        current.record(term.label),
      ],
      generatedAt: DateTime.now(),
      gender: student.gender,
      photoUrl: student.photoUrl,
      dateOfBirth: student.dateOfBirth,
      admissionDate: student.admissionDate,
      studentStatus: student.status,
      termName: term.name,
      academicYear: term.year,
      vacationDate: term.end,
      termNumber: number,
      promotedTo: outcome == YearOutcome.promoted ? nextClass : null,
      outcome: outcome,
      year: year,
      interventionNeeded: intervention,
      feesOwing: feesOwing,
      // Next term's fees are for the class they will be in: the next one
      // after a Term 3 promotion, otherwise the same.
      nextTermFees: nextTermFeesFor?.call(
        outcome == YearOutcome.promoted && nextClass != null
            ? nextClass
            : termClass,
      ),
      nextTermBegins: term.nextStart,
      rollSize: classmates.length,
      aggregate: current.aggregate,
      scheme: scheme,
    );
  }

  /// [student]'s record for a finished term, or `null` when they have no
  /// marked work in it. The student may have been in another class then, so
  /// that class is read off their own submissions, and positions are taken
  /// among everyone who sat that class's work in the term, graded by the
  /// scheme that class follows.
  static TermRecord? _pastRecord(
    Student student,
    SchoolTerm term,
    List<Assessment> assessments,
    List<AssessmentSubmission> subs,
    List<Student> roster,
    GradingConfig grading,
    List<ClassRoom> classes,
    Map<String, List<ReportCardRow>> assignmentRows,
  ) {
    final inTerm = [
      for (final a in assessments)
        if (term.contains(a.date)) a,
    ];
    // A past term keeps its own assignments: the same strict date test the
    // assessments above get, since a finished term has no open-ended dates.
    final inTermAssignments = <String, List<ReportCardRow>>{};
    for (final e in assignmentRows.entries) {
      final kept = [
        for (final r in e.value)
          if (term.contains(r.date)) r,
      ];
      if (kept.isNotEmpty) inTermAssignments[e.key] = kept;
    }
    final classId = _classSatIn(student, inTerm, subs);
    if (classId == null) return null;
    final classIds = {
      for (final a in inTerm)
        if (a.classId == classId) a.id,
    };
    final sat = {
      for (final sub in subs)
        if (classIds.contains(sub.assessmentId)) sub.studentId,
    };
    final result = _termResult(
      scheme: grading.schemeFor(classId, classes),
      student: student,
      classId: classId,
      assessments: inTerm,
      subs: subs,
      assignmentRows: inTermAssignments,
      cohort: [
        for (final s in roster)
          if (sat.contains(s.id)) s,
      ],
    );
    return result.overall == null ? null : result.record(term.label);
  }

  /// The class [student] sat [inTerm]'s work in — the one most of their
  /// marked papers belong to — or `null` when none is marked.
  static String? _classSatIn(
    Student student,
    List<Assessment> inTerm,
    List<AssessmentSubmission> subs,
  ) {
    final byId = {for (final a in inTerm) a.id: a};
    final counts = <String, int>{};
    for (final sub in subs) {
      final a = byId[sub.assessmentId];
      if (a == null || sub.studentId != student.id) continue;
      counts.update(a.classId, (n) => n + 1, ifAbsent: () => 1);
    }
    if (counts.isEmpty) return null;
    return counts.entries.reduce((x, y) => y.value > x.value ? y : x).key;
  }

  /// One term's subjects, totals and positions for [student] in [classId].
  ///
  /// Positions follow Ghanaian practice: overall by total score (the sum of
  /// subject totals), each subject by its own total. Ties share a position.
  static _TermResult _termResult({
    required GradingScheme scheme,
    required Student student,
    required String classId,
    required List<Assessment> assessments,
    required List<AssessmentSubmission> subs,
    required List<Student> cohort,
    Map<String, List<ReportCardRow>> assignmentRows = const {},
  }) {
    final svc = ReportingService();
    final rows = svc.rowsFor(
      student: student,
      assessments: assessments,
      subs: subs,
      classId: classId,
      assignmentRows: assignmentRows,
    );
    final summaries = svc.subjectsFor(rows: rows);
    final scores = _terminalScores(rows, scheme);
    final myTotal = _sumTotals(scores);

    var ahead = 0;
    var ranked = 0;
    final subjectAhead = <String, int>{};
    final subjectRanked = <String, int>{};
    final subjectSum = <String, double>{};
    final subjectN = <String, int>{};
    for (final mate in cohort) {
      final mateRows = svc.rowsFor(
        student: mate,
        assessments: assessments,
        subs: subs,
        classId: classId,
        // Every classmate is ranked on the same rows: a student with
        // finalized homework must not be scored on more or fewer papers
        // than the ones they are placed against.
        assignmentRows: assignmentRows,
      );
      final mateScores = _terminalScores(mateRows, scheme);
      final mateTotal = _sumTotals(mateScores);
      if (mateTotal != null) {
        ranked++;
        if (myTotal != null && mateTotal > myTotal) ahead++;
      }
      for (final e in mateScores.entries) {
        final t = e.value.total;
        if (t == null) continue;
        subjectRanked.update(e.key, (n) => n + 1, ifAbsent: () => 1);
        final mine = scores[e.key]?.total;
        if (mine != null && t > mine) {
          subjectAhead.update(e.key, (n) => n + 1, ifAbsent: () => 1);
        }
      }
      // The cohort's mean, in the same scale the pupil's own [average]
      // uses — the class-average marker on the performance bar.
      for (final s in svc.subjectsFor(rows: mateRows)) {
        final a = s.average;
        if (a == null) continue;
        subjectSum.update(s.subjectId, (v) => v + a, ifAbsent: () => a);
        subjectN.update(s.subjectId, (n) => n + 1, ifAbsent: () => 1);
      }
    }

    final subjects = [
      for (final s in summaries)
        SubjectResult(
          subjectId: s.subjectId,
          name: subjectName(s.subjectId),
          average: s.average,
          grade: s.average == null ? '–' : scheme.bandFor(s.average!).grade,
          marked: s.attempts,
          of: s.of,
          classScore: scores[s.subjectId]?.classScore,
          examScore: scores[s.subjectId]?.examScore,
          total: scores[s.subjectId]?.total,
          partial: scores[s.subjectId]?.partial ?? false,
          position: scores[s.subjectId]?.total == null
              ? null
              : (subjectAhead[s.subjectId] ?? 0) + 1,
          positionOf: subjectRanked[s.subjectId] ?? 0,
          classAverage: subjectN[s.subjectId] == null
              ? null
              : subjectSum[s.subjectId]! / subjectN[s.subjectId]!,
          teacherInitials: initialsOf(
            _setterOf(assessments, classId, s.subjectId),
          ),
          termGrade: _band(scheme, scores[s.subjectId]?.total)?.grade,
          termRemark: _band(scheme, scores[s.subjectId]?.total)?.remark ?? '',
        ),
    ]..sort((a, b) => a.name.compareTo(b.name));
    final graded = subjects.where((s) => s.total != null).length;

    return _TermResult(
      scheme: scheme,
      subjects: subjects,
      // The average printed beside "Total score" — total ÷ subjects.
      overall: myTotal == null ? null : myTotal / graded,
      rank: myTotal == null ? null : ahead + 1,
      ranked: ranked,
      aggregate: schemeAggregate(scheme, subjects),
    );
  }

  /// Who set most of [subjectId]'s work for [classId] in [assessments]
  /// (their name as recorded), or `''`.
  static String _setterOf(
    List<Assessment> assessments,
    String classId,
    String subjectId,
  ) {
    final counts = <String, int>{};
    for (final a in assessments) {
      if (a.classId != classId || a.subjectId != subjectId) continue;
      final who = a.createdBy.trim();
      if (who.isEmpty) continue;
      counts.update(who, (n) => n + 1, ifAbsent: () => 1);
    }
    if (counts.isEmpty) return '';
    return counts.entries.reduce((x, y) => y.value > x.value ? y : x).key;
  }

  /// [scheme]'s band for [total], or `null` when there is no total.
  static GradeBand? _band(GradingScheme scheme, double? total) =>
      total == null ? null : scheme.bandFor(total);

  /// Sum of subject totals, or `null` when no subject has one.
  static double? _sumTotals(Map<String, _Terminal> scores) {
    final totals = [
      for (final t in scores.values)
        if (t.total != null) t.total!,
    ];
    return totals.isEmpty ? null : totals.reduce((a, b) => a + b);
  }

  /// Per-subject class score, exam score and total, weighted as [scheme]
  /// says (30/70, 40/60…). The exam is the end-of-term examination; every
  /// other marked piece of work is class work. With only one side marked,
  /// the total is that side's percentage and flagged [_Terminal.partial].
  static Map<String, _Terminal> _terminalScores(
    List<ReportCardRow> rows,
    GradingScheme scheme,
  ) {
    double? mean(Iterable<double> xs) =>
        xs.isEmpty ? null : xs.reduce((a, b) => a + b) / xs.length;
    final out = <String, _Terminal>{};
    final bySubject = <String, List<ReportCardRow>>{};
    for (final r in rows) {
      if (r.pct != null) (bySubject[r.subjectId] ??= []).add(r);
    }
    for (final e in bySubject.entries) {
      final classPct = mean(
        e.value
            .where((r) => r.type != AssessmentType.endTerm)
            .map((r) => r.pct!),
      );
      final examPct = mean(
        e.value
            .where((r) => r.type == AssessmentType.endTerm)
            .map((r) => r.pct!),
      );
      final cs =
          classPct == null ? null : classPct * scheme.classWeight / 100;
      final es = examPct == null ? null : examPct * scheme.examWeight / 100;
      out[e.key] = (cs != null && es != null)
          ? _Terminal(cs, es, cs + es, false)
          : _Terminal(cs, es, classPct ?? examPct, true);
    }
    return out;
  }

  /// A neutral remark built from the numbers — strengths and position only,
  /// never green/red verdicts (grades stay black on white in print).
  static String _remarkFor(
    String firstName,
    double? overall,
    int? rank,
    int classSize,
    List<SubjectResult> subjects, {
    YearOutcome? outcome,
    String? nextClass,
    String classLevel = '',
    bool intervention = false,
  }) {
    final year = switch (outcome) {
      YearOutcome.promoted => ' Promoted to ${nextClass ?? 'the next class'}.',
      YearOutcome.repeated => ' To repeat $classLevel next year.',
      YearOutcome.review => ' Promotion will be decided by the headteacher.',
      YearOutcome.completed => ' Has completed this stage of school.',
      null => '',
    };
    final meet = intervention
        ? " We would like to meet $firstName's parents to plan extra support."
        : '';
    if (overall == null) {
      return 'No marks have been recorded for $firstName this term yet. '
          'The report will be completed once assessments are marked.'
          '$year$meet';
    }
    final effort = overall >= 75
        ? 'a strong, consistent effort'
        : overall >= 55
        ? 'a steady effort with clear room to build on'
        : 'an honest effort; further practice will build confidence';
    final ranked = subjects.where((s) => s.average != null).toList()
      ..sort((a, b) => (b.average ?? 0).compareTo(a.average ?? 0));
    final strength = ranked.isEmpty
        ? ''
        : ' ${ranked.first.name} is the strongest area '
              '(${ranked.first.averageLabel}).';
    final place = rank == null || classSize == 0
        ? ''
        : ' Position: ${ordinal(rank)} out of $classSize.';
    return '$firstName has shown $effort this term, averaging '
        '${overall.toStringAsFixed(1)}%.'
        '$strength$place$year$meet';
  }
}

/// One student's results for one term.
class _TermResult {
  const _TermResult({
    required this.scheme,
    required this.subjects,
    required this.overall,
    required this.rank,
    required this.ranked,
    required this.aggregate,
  });

  final GradingScheme scheme;
  final List<SubjectResult> subjects;
  final double? overall;
  final int? rank;
  final int ranked;
  final int? aggregate;

  TermRecord record(String label) => TermRecord(
    termLabel: label,
    overall: overall,
    grade: overall == null ? '–' : scheme.bandFor(overall!).grade,
    rank: rank,
    classSize: ranked,
    subjects: subjects,
    aggregate: aggregate,
  );
}

/// One subject's terminal-report scores for one student.
class _Terminal {
  const _Terminal(this.classScore, this.examScore, this.total, this.partial);

  final double? classScore;
  final double? examScore;
  final double? total;
  final bool partial;
}

// ---------------------------------------------------------------------------
// PDF palette — derived from the const brand tokens (never raw hex).
// Printed pages are always white, so the light palette is the correct choice
// regardless of the app's current brightness.
// ---------------------------------------------------------------------------

final PdfColor _navy = PdfColor.fromInt(AppTheme.brand.toARGB32());
final PdfColor _navyLight = PdfColor.fromInt(AppTheme.brandLight.toARGB32());
final PdfColor _navy100 = PdfColor.fromInt(AppTheme.navy100.toARGB32());
final PdfColor _navy50 = PdfColor.fromInt(AppTheme.navy50.toARGB32());
final PdfColor _gold = PdfColor.fromInt(AppTheme.gold.toARGB32());
final PdfColor _paper = PdfColor.fromInt(AppPalette.light.surface.toARGB32());
final PdfColor _ink = PdfColor.fromInt(AppPalette.light.ink.toARGB32());
final PdfColor _muted = PdfColor.fromInt(AppPalette.light.body.toARGB32());
final PdfColor _hair = PdfColor.fromInt(AppPalette.light.border.toARGB32());
final PdfColor _correct =
    PdfColor.fromInt(AppPalette.light.correct.toARGB32());
final PdfColor _incorrect =
    PdfColor.fromInt(AppPalette.light.incorrect.toARGB32());

// Text styles are runtime `final`s rather than `const`: pdf's `TextStyle`
// const-ctor evaluates its initializer list at compile time, and the analyzer
// rejects `const` for every style that passes `fontWeight: FontWeight.bold`.
// They are also referenced only from runtime widget arguments.
final pw.TextStyle _kvValue = pw.TextStyle(
  fontSize: 8.5,
  color: PdfColors.black,
);
final pw.TextStyle _statValue = pw.TextStyle(
  fontSize: 11,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);
final pw.TextStyle _grade = pw.TextStyle(
  fontSize: 9.5,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);
final pw.TextStyle _score = pw.TextStyle(
  fontSize: 20,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);
final pw.TextStyle _kicker = pw.TextStyle(
  fontSize: 9,
  letterSpacing: 1.6,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);

final pw.TextStyle _kvLabel = pw.TextStyle(
  fontSize: 8.5,
  fontWeight: pw.FontWeight.bold,
  color: _ink,
);
final pw.TextStyle _section = pw.TextStyle(
  fontSize: 11,
  fontWeight: pw.FontWeight.bold,
  color: _navy,
);
final pw.TextStyle _body = pw.TextStyle(fontSize: 8.5, color: PdfColors.black);
final pw.TextStyle _mutedText = pw.TextStyle(fontSize: 7.5, color: _muted);
final pw.TextStyle _statLabel = pw.TextStyle(
  fontSize: 6.5,
  letterSpacing: 0.8,
  color: _muted,
);
final pw.TextStyle _modernSchool = pw.TextStyle(
  fontSize: 14,
  fontWeight: pw.FontWeight.bold,
  color: _navy,
);
final pw.TextStyle _modernName = pw.TextStyle(
  fontSize: 15,
  fontWeight: pw.FontWeight.bold,
  color: _ink,
);
final pw.TextStyle _subjectName = pw.TextStyle(fontSize: 9, color: _ink);

// ---------------------------------------------------------------------------
// Font
// ---------------------------------------------------------------------------

Future<pw.ThemeData>? _theme;

/// Noto Sans, bundled with the app, for every report-card PDF: unlike the
/// PDF's built-in Helvetica it draws –, ₵ and Ghanaian letters (ɛ, ɔ).
/// Loaded once; if the font can't be read the card still prints in
/// Helvetica rather than not at all.
Future<pw.ThemeData> reportCardTheme() => _theme ??= () async {
      try {
        Future<pw.Font> font(String style) async => pw.Font.ttf(
            await rootBundle.load('assets/fonts/NotoSans-$style.ttf'));
        return pw.ThemeData.withFont(
          base: await font('Regular'),
          bold: await font('Bold'),
          italic: await font('Italic'),
          boldItalic: await font('BoldItalic'),
        );
      } catch (_) {
        _theme = null; // try again next time
        return pw.ThemeData();
      }
    }();

// ---------------------------------------------------------------------------
// Public entry point
// ---------------------------------------------------------------------------

/// Renders [data] as a single-page A4 PDF in [template] and returns its bytes.
///
/// No build context — the caller writes the bytes to a file and hands them
/// to the share sheet.
Future<Uint8List> buildReportCardPdf(
  ReportCardData data,
  ReportCardTemplate template,
) =>
    buildClassReportPdf([data], template);

/// The body of one printed page for [template] — exported so tests can
/// measure how much of an A4 sheet a card fills; [buildClassReportPdf]
/// prints exactly this widget.
@visibleForTesting
pw.Widget reportCardPageForTest(
  ReportCardData data,
  ReportCardTemplate template,
) =>
    switch (template) {
      ReportCardTemplate.classic => _terminalPage(data),
      ReportCardTemplate.modern => _modernPage(data),
      ReportCardTemplate.transcript => _transcriptPage(data),
    };

/// Every card in [cards] as one A4 PDF, a page each — a whole class printed
/// in one go.
Future<Uint8List> buildClassReportPdf(
  List<ReportCardData> cards,
  ReportCardTemplate template,
) async {
  final doc = pw.Document(theme: await reportCardTheme());
  for (final data in cards) {
    doc.addPage(
      pw.Page(
        pageFormat: PdfPageFormat.a4,
        margin: pw.EdgeInsets.zero,
        build: (context) => switch (template) {
          ReportCardTemplate.classic => _terminalPage(data),
          ReportCardTemplate.modern => _modernPage(data),
          ReportCardTemplate.transcript => _transcriptPage(data),
        },
      ),
    );
  }
  return doc.save();
}

// ---------------------------------------------------------------------------
// Shared building blocks
// ---------------------------------------------------------------------------

/// Section heading (`Subjects`, `Term record`, …).
pw.Widget _title(String text) => pw.Padding(
  padding: const pw.EdgeInsets.only(top: 12, bottom: 5),
  child: pw.Text(text, style: _section),
);

/// Compact statistic tile (Class / Rank / Attendance).
pw.Widget _stat(String label, String value) => pw.Expanded(
  child: pw.Container(
    margin: const pw.EdgeInsets.only(right: 6),
    padding: const pw.EdgeInsets.all(6),
    decoration: pw.BoxDecoration(
      color: _navy50,
      border: pw.Border.all(color: _navy100, width: 0.6),
      borderRadius: pw.BorderRadius.circular(4),
    ),
    child: pw.Column(
      crossAxisAlignment: pw.CrossAxisAlignment.start,
      children: [
        pw.Text(label.toUpperCase(), style: _statLabel),
        pw.SizedBox(height: 2),
        pw.Text(value, style: _statValue),
      ],
    ),
  ),
);

/// Footer line, always centred.
pw.Widget _footer(ReportCardData d) => pw.Padding(
  padding: const pw.EdgeInsets.only(top: 12),
  child: pw.Text(
    '${approvalLine(d)} · Generated by SOLVANTA · ${_iso(d.generatedAt)} · '
    '${d.schoolName}',
    textAlign: pw.TextAlign.center,
    style: _mutedText,
  ),
);

/// `Approved by Mr. Kwame Boateng on 12 Dec 2026`, or a draft warning — so a
/// card printed before approval can never pass for the final one.
String approvalLine(ReportCardData d) {
  if (!d.approved) return 'DRAFT – not yet approved by the headteacher';
  final day = d.approvedAt.length >= 10 ? d.approvedAt.substring(0, 10) : '';
  return 'Approved by ${d.approvedBy}${day.isEmpty ? '' : ' on ${longDate(day)}'}';
}

String _iso(DateTime d) =>
    '${d.year.toString().padLeft(4, '0')}-'
    '${d.month.toString().padLeft(2, '0')}-'
    '${d.day.toString().padLeft(2, '0')}';

// ---------------------------------------------------------------------------
// Ghanaian building blocks — shared by the terminal report and transcript
// ---------------------------------------------------------------------------

final pw.TextStyle _ghSchool = pw.TextStyle(
  fontSize: 15,
  fontWeight: pw.FontWeight.bold,
  color: _navy,
  letterSpacing: 0.6,
);
final pw.TextStyle _ghSmall = pw.TextStyle(fontSize: 7.5, color: _muted);
final pw.TextStyle _ghMotto = pw.TextStyle(
  fontSize: 8,
  fontStyle: pw.FontStyle.italic,
  color: _ink,
);
final pw.TextStyle _ghBanner = pw.TextStyle(
  fontSize: 10.5,
  fontWeight: pw.FontWeight.bold,
  letterSpacing: 2.2,
  color: PdfColors.white,
);
final pw.TextStyle _ghCrest = pw.TextStyle(
  fontSize: 12,
  fontWeight: pw.FontWeight.bold,
  color: _navy,
);
final pw.TextStyle _ghLabel = pw.TextStyle(
  fontSize: 7.5,
  fontWeight: pw.FontWeight.bold,
  color: _ink,
);
final pw.TextStyle _ghValue = pw.TextStyle(
  fontSize: 8.5,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);
final pw.TextStyle _ghTh = pw.TextStyle(
  fontSize: 6.8,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);
final pw.TextStyle _ghTd = pw.TextStyle(fontSize: 8, color: PdfColors.black);
final pw.TextStyle _ghTdBold = pw.TextStyle(
  fontSize: 8,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);
final pw.TextStyle _ghSection = pw.TextStyle(
  fontSize: 8,
  fontWeight: pw.FontWeight.bold,
  letterSpacing: 1.2,
  color: _navy,
);
final pw.TextStyle _ghKey = pw.TextStyle(fontSize: 6.2, color: PdfColors.black);
final pw.TextStyle _ghKeyGrade = pw.TextStyle(
  fontSize: 8,
  fontWeight: pw.FontWeight.bold,
  color: PdfColors.black,
);

/// Initials for the crest roundel (`Accra Academy School` → `AAS`).
String schoolInitials(String name) => name
    .split(RegExp(r'\s+'))
    .where((w) => w.isNotEmpty && w[0].toUpperCase() != w[0].toLowerCase())
    .take(3)
    .map((w) => w[0].toUpperCase())
    .join();

/// `JUNIOR HIGH SCHOOL` for JHS classes, otherwise empty.
String schoolLevelFor(String classId) {
  final c = classId.toUpperCase();
  if (c.startsWith('JHS')) return 'JUNIOR HIGH SCHOOL';
  if (c.startsWith('SHS')) return 'SENIOR HIGH SCHOOL';
  if (c.startsWith('KG')) return 'KINDERGARTEN';
  if (c.startsWith('NURSERY') || c.startsWith('CRECHE')) return 'PRE-SCHOOL';
  // Standards-based names: Basic 1–6 is primary, Basic 7–9 is JHS.
  final basic = RegExp(r'^(?:B|BS|BASIC\s*)(\d+)').firstMatch(c);
  if (basic != null) {
    return int.parse(basic.group(1)!) <= 6
        ? 'PRIMARY SCHOOL'
        : 'JUNIOR HIGH SCHOOL';
  }
  if (RegExp(r'^(?:P|PRIMARY\s*)\d').hasMatch(c)) return 'PRIMARY SCHOOL';
  return '';
}

/// Double-ruled page frame every Ghanaian card is printed inside.
/// Width inside [_ghFrame]: A4 less the margin, both rules and padding.
final double _ghBodyWidth =
    PdfPageFormat.a4.width - 2 * 18 - 2 * 2.5 - 2 * 16 - 2 * (1.6 + 0.5);

/// The page body is laid out at full width and only scaled down when it is
/// taller than the frame (a long timetable plus the year chart), so nothing
/// at the foot of the card — signatures, grading key — is ever cut off.
pw.Widget _ghFrame(pw.Widget child) => pw.Container(
  color: _paper,
  padding: const pw.EdgeInsets.all(18),
  child: pw.Container(
    padding: const pw.EdgeInsets.all(2.5),
    decoration: pw.BoxDecoration(
      border: pw.Border.all(color: _navy, width: 1.6),
    ),
    child: pw.Container(
      padding: const pw.EdgeInsets.fromLTRB(16, 14, 16, 8),
      decoration: pw.BoxDecoration(
        border: pw.Border.all(color: _navy, width: 0.5),
      ),
      child: pw.FittedBox(
        fit: pw.BoxFit.scaleDown,
        alignment: pw.Alignment.topCenter,
        child: pw.SizedBox(width: _ghBodyWidth, child: child),
      ),
    ),
  ),
);

/// Crest roundel · centred school name, contact and motto · photo box, then
/// the navy title banner with its gold rule.
/// The pupil's photo for the header box, or a "PHOTO" placeholder when there
/// is no usable base64 image (a URL cannot be fetched while building the PDF).
pw.Widget _ghPhoto(String photoUrl) {
  final bytes = _photoBytes(photoUrl);
  if (bytes == null) return pw.Text('PHOTO', style: _ghSmall);
  return pw.Image(pw.MemoryImage(bytes), fit: pw.BoxFit.cover);
}

/// Decodes a base64 data-URI / bare-base64 photo to bytes, or `null` for an
/// empty value, a URL, or anything that does not decode. Never throws.
Uint8List? _photoBytes(String photo) {
  final s = photo.trim();
  if (s.isEmpty || s.startsWith('http://') || s.startsWith('https://')) {
    return null;
  }
  var payload = s;
  if (s.startsWith('data:')) {
    final comma = s.indexOf(',');
    if (comma < 0) return null;
    payload = s.substring(comma + 1);
  }
  try {
    return base64Decode(base64.normalize(payload));
  } catch (_) {
    return null;
  }
}

pw.Widget _ghHeader(ReportCardData d, String title) {
  final level = schoolLevelFor(d.classId);
  return pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      pw.Row(
        children: [
          pw.Container(
            width: 50,
            height: 50,
            alignment: pw.Alignment.center,
            decoration: pw.BoxDecoration(
              shape: pw.BoxShape.circle,
              color: _navy50,
              border: pw.Border.all(color: _navy, width: 1.4),
            ),
            child: pw.Text(schoolInitials(d.schoolName), style: _ghCrest),
          ),
          pw.SizedBox(width: 10),
          pw.Expanded(
            child: pw.Column(
              children: [
                pw.Text(
                  d.schoolName.toUpperCase(),
                  textAlign: pw.TextAlign.center,
                  style: _ghSchool,
                ),
                if (d.schoolContact.isNotEmpty)
                  pw.Text(
                    d.schoolContact,
                    textAlign: pw.TextAlign.center,
                    style: _ghSmall,
                  ),
                if (d.schoolMotto.isNotEmpty)
                  pw.Padding(
                    padding: const pw.EdgeInsets.only(top: 2),
                    child: pw.Text(
                      'Motto: ${d.schoolMotto}',
                      textAlign: pw.TextAlign.center,
                      style: _ghMotto,
                    ),
                  ),
              ],
            ),
          ),
          pw.SizedBox(width: 10),
          pw.Container(
            width: 44,
            height: 52,
            alignment: pw.Alignment.center,
            decoration: pw.BoxDecoration(
              border: pw.Border.all(color: _hair, width: 0.8),
            ),
            child: _ghPhoto(d.photoUrl),
          ),
        ],
      ),
      pw.SizedBox(height: 8),
      pw.Container(
        color: _navy,
        padding: const pw.EdgeInsets.symmetric(vertical: 4),
        alignment: pw.Alignment.center,
        child: pw.Text(
          level.isEmpty ? title : '$level · $title',
          style: _ghBanner,
        ),
      ),
      pw.Container(height: 2, color: _gold),
    ],
  );
}

/// `Label: value` over a dotted rule — blank values leave a line to fill in
/// by hand, as on a printed card.
pw.Widget _ghField(String label, String value, {double labelWidth = 0}) =>
    pw.Padding(
      padding: const pw.EdgeInsets.only(top: 4),
      child: pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.end,
        children: [
          if (labelWidth > 0)
            pw.SizedBox(
              width: labelWidth,
              child: pw.Text(label, style: _ghLabel),
            )
          else
            pw.Text('$label ', style: _ghLabel),
          pw.Expanded(
            child: pw.Container(
              padding: const pw.EdgeInsets.only(left: 3, bottom: 1),
              decoration: pw.BoxDecoration(
                border: pw.Border(
                  bottom: pw.BorderSide(
                    color: _muted,
                    width: 0.6,
                    style: pw.BorderStyle.dotted,
                  ),
                ),
              ),
              child: pw.Text(value.isEmpty ? ' ' : value, style: _ghValue),
            ),
          ),
        ],
      ),
    );

/// Two [_ghField]s side by side.
pw.Widget _ghPair(String l1, String v1, String l2, String v2) => pw.Row(
  children: [
    pw.Expanded(child: _ghField(l1, v1, labelWidth: 76)),
    pw.SizedBox(width: 14),
    pw.Expanded(child: _ghField(l2, v2, labelWidth: 76)),
  ],
);

/// Small-caps section heading with a hairline under it.
pw.Widget _ghSectionTitle(String text) => pw.Container(
  margin: const pw.EdgeInsets.only(top: 10, bottom: 4),
  padding: const pw.EdgeInsets.only(bottom: 2),
  decoration: pw.BoxDecoration(
    border: pw.Border(bottom: pw.BorderSide(color: _navy, width: 0.8)),
  ),
  child: pw.Text(text, style: _ghSection),
);

final pw.TableBorder _ghGrid = pw.TableBorder.all(
  color: PdfColors.black,
  width: 0.6,
);

pw.Widget _ghCell(
  String text, {
  pw.TextStyle? style,
  pw.TextAlign align = pw.TextAlign.center,
  PdfColor? fill,
}) => pw.Container(
  color: fill,
  padding: const pw.EdgeInsets.symmetric(horizontal: 4, vertical: 3),
  child: pw.Text(text, textAlign: align, style: style ?? _ghTd),
);

/// The school's grading key for [scheme], printed at the foot of every card.
pw.Widget _ghGradingKey(GradingScheme scheme) => pw.Column(
  crossAxisAlignment: pw.CrossAxisAlignment.stretch,
  children: [
    pw.Text('GRADING SYSTEM', style: _ghSection),
    pw.SizedBox(height: 3),
    pw.Table(
      border: _ghGrid,
      columnWidths: {
        for (var i = 0; i < scheme.bands.length; i++)
          i: const pw.FlexColumnWidth(1),
      },
      children: [
        pw.TableRow(
          children: [
            for (final (i, b) in scheme.bands.indexed)
              pw.Padding(
                padding: const pw.EdgeInsets.symmetric(vertical: 1.5),
                child: pw.Column(
                  children: [
                    pw.Text(b.grade, style: _ghKeyGrade),
                    pw.Text(scheme.rangeOf(i), style: _ghKey),
                    pw.Text(
                      b.remark,
                      textAlign: pw.TextAlign.center,
                      style: _ghKey,
                    ),
                  ],
                ),
              ),
          ],
        ),
      ],
    ),
  ],
);

final pw.BoxDecoration _ghDotted = pw.BoxDecoration(
  border: pw.Border(
    bottom: pw.BorderSide(
      color: _muted,
      width: 0.6,
      style: pw.BorderStyle.dotted,
    ),
  ),
);

/// A bold label over dotted writing lines; [text] (if any) fills the first,
/// the rest stay blank for the teacher's pen.
pw.Widget _ghLines(String label, String text, {int lines = 2}) => pw.Padding(
  padding: const pw.EdgeInsets.only(top: 5),
  child: pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      pw.Text(label, style: _ghLabel),
      if (text.isNotEmpty)
        pw.Container(
          padding: const pw.EdgeInsets.only(top: 3, bottom: 1),
          decoration: _ghDotted,
          child: pw.Text(text, style: _body),
        ),
      for (var i = text.isEmpty ? 0 : 1; i < lines; i++)
        pw.Container(height: 12, decoration: _ghDotted),
    ],
  ),
);

/// Ruled signature with its caption.
pw.Widget _ghSignature(String caption, String name) => pw.Column(
  crossAxisAlignment: pw.CrossAxisAlignment.center,
  children: [
    pw.Text(name.isEmpty ? ' ' : name, style: _ghTdBold),
    pw.SizedBox(height: 2),
    pw.Container(height: 0.6, color: PdfColors.black),
    pw.SizedBox(height: 2),
    pw.Text(caption, style: _ghSmall),
  ],
);

/// Dashed roundel where the school stamp goes.
pw.Widget _ghStamp() => pw.Container(
  width: 58,
  height: 58,
  alignment: pw.Alignment.center,
  decoration: pw.BoxDecoration(
    shape: pw.BoxShape.circle,
    border: pw.Border.all(
      color: _muted,
      width: 0.7,
      style: pw.BorderStyle.dashed,
    ),
  ),
  child: pw.Text(
    'SCHOOL\nSTAMP',
    textAlign: pw.TextAlign.center,
    style: _ghSmall,
  ),
);

/// `GH₵ 1,250`.
String cedis(int amount) {
  final digits = amount.abs().toString();
  final buf = StringBuffer();
  for (var i = 0; i < digits.length; i++) {
    if (i > 0 && (digits.length - i) % 3 == 0) buf.write(',');
    buf.write(digits[i]);
  }
  return '${amount < 0 ? '–' : ''}GH₵ $buf';
}

/// What the Term 3 "Promoted to:" line says: the class, or why there is
/// none. Blank where the school decides by hand, so it can be written in.
String endOfYearLabel(ReportCardData d) => switch (d.outcome) {
  YearOutcome.promoted => d.promotedTo ?? '',
  YearOutcome.repeated => 'Repeated – stays in ${classLevel(d.classId)}',
  YearOutcome.completed => 'Completed ${classLevel(d.classId)}',
  YearOutcome.review => 'Awaiting headteacher\'s decision',
  null => '',
};

String _num1(double v) =>
    v == v.roundToDouble() ? v.toInt().toString() : v.toStringAsFixed(1);

/// The bars of the year chart: Terms 1–3 (a term still to come shows empty)
/// and the year average.
List<({String label, double? value, bool year})> yearBars(YearProgress y) {
  final byNumber = {for (final t in y.terms) termNumber(t.name): t};
  return [
    for (var n = 1; n <= 3; n++)
      (
        label: byNumber[n]?.name ?? 'Term $n',
        value: byNumber[n]?.average,
        year: false,
      ),
    (label: 'Year avg.', value: y.average, year: true),
  ];
}

/// "Progress this year": each term's average as a bar beside the year
/// average, the sum that gives it, the school's thresholds and — on Term 3 —
/// the decision. Printed from Term 2 on.
pw.Widget _ghYearBlock(ReportCardData d) {
  const chartH = 52.0;
  const labelH = 10.0;
  final rules = d.scheme.yearRulesLine;
  final promote = d.scheme.promoteAt ?? d.scheme.repeatBelow;
  return pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      _ghSectionTitle('PROGRESS THIS YEAR'),
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.start,
        children: [
          pw.SizedBox(
            width: 210,
            height: chartH + labelH + 12,
            child: pw.Stack(
              children: [
                pw.Row(
                  mainAxisAlignment: pw.MainAxisAlignment.spaceEvenly,
                  crossAxisAlignment: pw.CrossAxisAlignment.end,
                  children: [
                    for (final b in yearBars(d.year))
                      pw.Column(
                        mainAxisAlignment: pw.MainAxisAlignment.end,
                        children: [
                          pw.Text(
                            b.value == null ? '–' : b.value!.toStringAsFixed(1),
                            style: _ghKeyGrade,
                          ),
                          pw.Container(
                            width: 28,
                            height: b.value == null
                                ? 0.6
                                : (chartH * b.value!.clamp(0, 100) / 100)
                                      .clamp(0.6, chartH)
                                      .toDouble(),
                            color: b.value == null
                                ? _hair
                                : (b.year ? _gold : _navy),
                          ),
                          pw.SizedBox(
                            height: labelH,
                            child: pw.Text(b.label, style: _ghKey),
                          ),
                        ],
                      ),
                  ],
                ),
                if (promote != null)
                  pw.Positioned(
                    left: 0,
                    right: 0,
                    bottom: labelH + chartH * promote / 100,
                    child: pw.Container(
                      decoration: pw.BoxDecoration(
                        border: pw.Border(
                          top: pw.BorderSide(
                            color: _muted,
                            width: 0.6,
                            style: pw.BorderStyle.dashed,
                          ),
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
          pw.SizedBox(width: 12),
          pw.Expanded(
            child: pw.Column(
              crossAxisAlignment: pw.CrossAxisAlignment.start,
              children: [
                pw.Text(
                  'Year total: ${d.year.total!.toStringAsFixed(1)} out of '
                  '${d.year.outOf}',
                  style: _ghTdBold,
                ),
                pw.SizedBox(height: 2),
                pw.Text(
                  'Year average = ${d.year.formula}',
                  style: _ghTd,
                ),
                pw.SizedBox(height: 2),
                pw.Text(
                  'Each term counts its average out of 100; the year average '
                  'is their mean${promote == null ? '' : ' (dashed line: promotion mark)'}.',
                  style: _ghSmall,
                ),
                if (rules.isNotEmpty) pw.Text(rules, style: _ghSmall),
                if (d.outcome != null)
                  pw.Container(
                    margin: const pw.EdgeInsets.only(top: 4),
                    padding: const pw.EdgeInsets.symmetric(
                      horizontal: 6,
                      vertical: 3,
                    ),
                    decoration: pw.BoxDecoration(
                      border: pw.Border.all(color: _navy, width: 0.8),
                    ),
                    child: pw.Text(
                      'END OF YEAR: ${d.outcome!.label.toUpperCase()}'
                      '${d.outcome == YearOutcome.promoted && d.promotedTo != null ? ' TO ${d.promotedTo}' : ''}',
                      style: _ghTdBold,
                    ),
                  ),
                if (d.interventionNeeded)
                  pw.Padding(
                    padding: const pw.EdgeInsets.only(top: 3),
                    child: pw.Text(
                      'Parent meeting requested: the year average is below '
                      '${_num1(d.scheme.interventionBelow!)}.',
                      style: _ghTdBold,
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    ],
  );
}

// ---------------------------------------------------------------------------
// Template 1 — Ghanaian terminal report
// ---------------------------------------------------------------------------

pw.Widget _terminalPage(ReportCardData d) => _ghFrame(
  pw.Column(
    mainAxisSize: pw.MainAxisSize.min,
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      _ghHeader(d, "PUPIL'S TERMINAL REPORT"),
      pw.SizedBox(height: 4),
      _ghField('Name of pupil:', d.studentName, labelWidth: 76),
      _ghPair('Admission No.:', d.admissionNo, 'Class:', d.classId),
      _ghPair('Term:', d.termName, 'Academic year:', d.academicYear),
      _ghPair(
        'No. on roll:',
        d.rollSize == 0 ? '' : '${d.rollSize}',
        'Position in class:',
        d.rank == null ? '' : '${d.positionLabel} out of ${d.classSize}',
      ),
      _ghPair(
        'Attendance:',
        d.attendance == null
            ? ''
            : '${d.attendance!.daysPresent} out of '
                  '${d.attendance!.daysTotal}',
        'Vacation date:',
        longDate(d.vacationDate),
      ),
      _ghPair(
        'Next term begins:',
        longDate(d.nextTermBegins),
        d.termNumber == 3 ? 'Promoted to:' : '',
        endOfYearLabel(d),
      ),
      pw.SizedBox(height: 6),
      _terminalTable(d),
      pw.SizedBox(height: 4),
      pw.Container(
        padding: const pw.EdgeInsets.symmetric(horizontal: 6, vertical: 4),
        decoration: pw.BoxDecoration(
          color: _navy50,
          border: pw.Border.all(color: PdfColors.black, width: 0.6),
        ),
        child: pw.Row(
          mainAxisAlignment: pw.MainAxisAlignment.spaceBetween,
          children: [
            pw.Text(
              'Total score: ${d.totalScore == null ? '–' : '${d.totalScore!.toStringAsFixed(1)} out of ${d.gradedSubjects * 100}'}',
              style: _ghTdBold,
            ),
            pw.Text('Average: ${d.overallLabel}', style: _ghTdBold),
            if (d.scheme.showAggregate)
              pw.Text(
                '${aggregateLabel(d.scheme)}: ${d.aggregate?.toString() ?? '–'}',
                style: _ghTdBold,
              ),
          ],
        ),
      ),
      if (d.hasPartial)
        pw.Padding(
          padding: const pw.EdgeInsets.only(top: 2),
          child: pw.Text(
            '* Only class work or only the examination is recorded for '
            'this subject; the total shown is that score out of 100.',
            style: _ghSmall,
          ),
        ),
      if (d.trendTerms >= 2) _ghYearBlock(d),
      _pwInsights(
        d,
        title: _ghSectionTitle('PERFORMANCE INSIGHTS'),
        font: 5.5,
        bars: true,
      ),
      pw.SizedBox(height: 4),
      pw.Row(
        children: [
          pw.Expanded(child: _ghField('Conduct:', d.conduct)),
          pw.SizedBox(width: 10),
          pw.Expanded(child: _ghField('Attitude:', d.attitude)),
          pw.SizedBox(width: 10),
          pw.Expanded(child: _ghField('Interest:', d.interest)),
        ],
      ),
      pw.Row(
        children: [
          pw.Expanded(
            child: _ghField(
              'Fees owing:',
              d.feesOwing == null ? '' : cedis(d.feesOwing!),
            ),
          ),
          pw.SizedBox(width: 14),
          pw.Expanded(
            child: _ghField(
              "Next term's fees:",
              d.nextTermFees == null ? '' : cedis(d.nextTermFees!),
            ),
          ),
        ],
      ),
      _ghLines("Class teacher's remarks:", d.remark),
      _ghLines("Headteacher's remarks:", d.headRemark),
      pw.SizedBox(height: 18),
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.end,
        children: [
          pw.Expanded(
            child: _ghSignature("Class teacher's signature", d.teacherName),
          ),
          pw.SizedBox(width: 18),
          pw.Expanded(
            child: _ghSignature("Headteacher's signature", d.approvedBy),
          ),
          pw.SizedBox(width: 18),
          _ghStamp(),
        ],
      ),
      pw.SizedBox(height: 10),
      _ghGradingKey(d.scheme),
      _footer(d),
    ],
  ),
);

/// Subject | Class score | Exam score | Total | Grade | Pos. | Init. |
/// Remarks.
pw.Widget _terminalTable(ReportCardData d) => pw.Table(
  border: _ghGrid,
  columnWidths: const {
    0: pw.FlexColumnWidth(3.4),
    1: pw.FlexColumnWidth(1.15),
    2: pw.FlexColumnWidth(1.15),
    3: pw.FlexColumnWidth(1.15),
    4: pw.FlexColumnWidth(0.8),
    5: pw.FlexColumnWidth(0.8),
    6: pw.FlexColumnWidth(0.7),
    7: pw.FlexColumnWidth(1.7),
  },
  defaultVerticalAlignment: pw.TableCellVerticalAlignment.middle,
  children: [
    pw.TableRow(
      decoration: pw.BoxDecoration(color: _navy100),
      children: [
        _ghCell('SUBJECT', style: _ghTh, align: pw.TextAlign.left),
        _ghCell(
          'CLASS SCORE\n(${weightLabel(d.scheme.classWeight)})',
          style: _ghTh,
        ),
        _ghCell(
          'EXAM SCORE\n(${weightLabel(d.scheme.examWeight)})',
          style: _ghTh,
        ),
        _ghCell('TOTAL\n(100%)', style: _ghTh),
        _ghCell('GRADE', style: _ghTh),
        _ghCell('POS.', style: _ghTh),
        _ghCell('INIT.', style: _ghTh),
        _ghCell('REMARKS', style: _ghTh),
      ],
    ),
    for (final s in d.subjects)
      pw.TableRow(
        children: [
          _ghCell(s.name, align: pw.TextAlign.left),
          _ghCell(s.classScoreLabel),
          _ghCell(s.examScoreLabel),
          _ghCell(s.totalLabel, style: _ghTdBold),
          _ghCell(s.termGrade ?? '–', style: _ghTdBold),
          _ghCell(s.positionLabel),
          _ghCell(s.teacherInitials.isEmpty ? '–' : s.teacherInitials),
          _ghCell(s.termRemark.isEmpty ? '–' : s.termRemark),
        ],
      ),
  ],
);

// ---------------------------------------------------------------------------
// Template 2 — Modern
// ---------------------------------------------------------------------------

pw.Widget _modernPage(ReportCardData d) => pw.Container(
  color: _paper,
  padding: const pw.EdgeInsets.fromLTRB(34, 30, 34, 26),
  child: pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.start,
        children: [
          pw.Expanded(
            child: pw.Column(
              crossAxisAlignment: pw.CrossAxisAlignment.start,
              children: [
                pw.Text(d.schoolName, style: _modernSchool),
                pw.Text(d.schoolMotto, style: _mutedText),
              ],
            ),
          ),
          pw.Column(
            crossAxisAlignment: pw.CrossAxisAlignment.end,
            children: [
              pw.Text('REPORT CARD', style: _kicker),
              pw.Text(d.termLabel, style: _mutedText),
            ],
          ),
        ],
      ),
      pw.SizedBox(height: 8),
      pw.Container(height: 2, color: _navy),
      pw.SizedBox(height: 2),
      pw.Container(height: 0.8, color: _navyLight),
      pw.SizedBox(height: 16),
      pw.Text(d.studentName, style: _modernName),
      pw.SizedBox(height: 2),
      pw.Text('${d.classId} · ${d.admissionNo}', style: _mutedText),
      pw.SizedBox(height: 12),
      _pwSummaryRow(d),
      _title('Subjects'),
      pw.Container(
        alignment: pw.Alignment.centerRight,
        padding: const pw.EdgeInsets.only(bottom: 2),
        child: pw.Text(
          barKeyLine(d.scheme, change: 'ˆv'),
          style: pw.TextStyle(fontSize: 5.5, color: _muted),
          maxLines: 1,
          overflow: pw.TextOverflow.clip,
        ),
      ),
      for (final s in d.subjects)
        _modernSubjectRow(s, threshold: d.scheme.passMark, prev: d.previousSubjectAverages[s.subjectId]),
      pw.SizedBox(height: 6),
      _pwInsights(
        d,
        title: pw.Text('Performance insights', style: _section),
        trend: true,
      ),
      pw.SizedBox(height: 6),
      pw.Divider(thickness: 0.6, color: _hair),
      pw.SizedBox(height: 6),
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.end,
        children: [
          pw.Expanded(
            child: pw.Column(
              crossAxisAlignment: pw.CrossAxisAlignment.start,
              children: [
                pw.Text('OVERALL', style: _statLabel),
                pw.SizedBox(height: 2),
                pw.Text("Class teacher's remark", style: _kvLabel),
              ],
            ),
          ),
          pw.Text(d.overallLabel, style: _score),
          pw.SizedBox(width: 6),
          pw.SizedBox(
            width: 18,
            child: pw.Text(
              d.overallGrade,
              textAlign: pw.TextAlign.right,
              style: _grade,
            ),
          ),
        ],
      ),
      pw.SizedBox(height: 8),
      pw.Text(d.remark, style: _body),
      pw.SizedBox(height: 4),
      pw.Text(
        d.teacherName.isEmpty
            ? 'Class teacher'
            : 'Class teacher · ${d.teacherName}',
        style: _mutedText,
      ),
      _footer(d),
    ],
  ),
);

/// One modern subject row: name, navy progress bar, average and grade.
pw.Widget _modernSubjectRow(
  SubjectResult s, {
  required double threshold,
  required double? prev,
}) => pw.Padding(
  padding: const pw.EdgeInsets.symmetric(vertical: 3),
  child: pw.Row(
    children: [
      pw.Expanded(
        child: pw.Text(
          s.name,
          style: _subjectName,
          maxLines: 1,
          overflow: pw.TextOverflow.clip,
        ),
      ),
      _bar(
        s.average,
        classAverage: s.classAverage,
        threshold: threshold,
      ),
      pw.SizedBox(width: 8),
      pw.SizedBox(
        width: 46,
        child: pw.Text(
          s.averageLabel,
          textAlign: pw.TextAlign.right,
          style: _kvValue,
        ),
      ),
      pw.SizedBox(width: 6),
      pw.SizedBox(
        width: 18,
        child: pw.Text(s.grade, textAlign: pw.TextAlign.right, style: _grade),
      ),
      pw.SizedBox(
        width: 12,
        child: pw.Text(
          printedArrow(deltaArrow(s.average, prev)),
          textAlign: pw.TextAlign.right,
          style: pw.TextStyle(fontSize: 8, color: _ink),
        ),
      ),
    ],
  ),
);

/// Navy-only bar (one navy ramp — never traffic lights) with the class
/// average ticked in black and the pass mark as a dashed line. The ticks
/// are shapes, so a greyscale print keeps every mark.
pw.Widget _bar(
  double? average, {
  required double? classAverage,
  required double threshold,
}) {
  const width = 92.0;
  const h = 6.0;
  final filled = average == null
      ? 0.0
      : average.clamp(0, 100).toDouble() / 100 * width;
  double at(double v) => (v.clamp(0, 100) / 100) * width;
  if (average == null) {
    return pw.Container(
      width: width,
      height: h,
      decoration: pw.BoxDecoration(
        border: pw.Border.all(color: _hair, width: 0.5),
      ),
    );
  }
  return pw.Stack(
    children: [
      pw.Container(width: width, height: h, color: _navy100),
      pw.Container(width: filled, height: h, color: _navy),
      if (classAverage != null)
        pw.Positioned(
          left: at(classAverage) - 0.6,
          top: 0,
          child: pw.Container(width: 1.2, height: h, color: PdfColors.black),
        ),
      pw.Positioned(
        left: at(threshold) - 0.5,
        top: -1.5,
        child: pw.Container(
          width: 1,
          height: h + 3,
          decoration: pw.BoxDecoration(
            border: pw.Border(
              left: pw.BorderSide(
                color: _ink,
                width: 0.8,
                style: pw.BorderStyle.dashed,
              ),
            ),
          ),
        ),
      ),
    ],
  );
}

// ---------------------------------------------------------------------------
// Performance insights — the printed twin of the preview's `_pvInsights`
// ---------------------------------------------------------------------------

/// What the marks on a performance bar mean — set beside the heading of
/// the bars that carry them (`dashed = pass 50% · tick = class average …`).
/// [change] names the change mark: the preview draws ↑↓, print sets
/// `ˆv` because the bundled font carries no dingbats at all.
String barKeyLine(GradingScheme scheme, {String change = '↑↓'}) =>
    'dashed = pass ${scheme.passMark.round()}% · tick = class average · '
    '$change = vs last term';

/// The printed form of a [deltaArrow] glyph: the bundled NotoSans has
/// no ↑↓ (nor ▲▼, ✓✗ — no dingbats), so print sets direction with the
/// characters it does carry — a circumflex up, a `v` down — while the
/// preview keeps the real arrows.
String printedArrow(String arrow) {
  if (arrow == '↑') return 'ˆ';
  if (arrow == '↓') return 'v';
  return '';
}

/// `↑`, `↓` or `''`: whether [average] moved half a point or more from
/// [prev], the same subject's last term. Direction rides on the glyph, so
/// a greyscale print reads it as well as colour ever could.
String deltaArrow(double? average, double? prev) {
  if (average == null || prev == null) return '';
  final change = average - prev;
  if (change >= 0.5) return '↑';
  if (change <= -0.5) return '↓';
  return '';
}

/// Each marked term as (label, average) — the points of the trend line.
List<({String label, double value})> trendPoints(ReportCardData d) => [
      for (final t in d.year.terms)
        if (t.average != null) (label: t.name, value: t.average!),
    ];

/// The points' centres inside a [w]-wide, [plot]-tall box: x spreads
/// evenly across, y follows the 0–100 scale up the box with [inset] of
/// room for the dots. Shared so preview and print draw one line.
List<({double x, double y})> trendDots(
  List<({String label, double value})> pts,
  double w,
  double plot, {
  double inset = 4,
}) => [
      for (var i = 0; i < pts.length; i++)
        (
          x: pts.length == 1
              ? w / 2
              : inset + i * (w - 2 * inset) / (pts.length - 1),
          y: inset +
              (1 - pts[i].value.clamp(0, 100) / 100) * (plot - 2 * inset),
        ),
    ];

/// "Performance insights": one plain sentence, the grade spread as a
/// single bar with its counts written out, the year's trend when there
/// are two terms to draw, and the strengths / to-work-on lines. With
/// [bars] the dense GES form also carries the per-subject bars here —
/// score, grade, the class marker and the change since last term — as a
/// grid beside the rest, so the whole section still fits the space the
/// two pies used to take. The printed twin of the preview's `_pvInsights`;
/// nothing means by colour alone, so greyscale prints read it too.
pw.Widget _pwInsights(
  ReportCardData d, {
  required pw.Widget title,
  double font = 7,
  bool bars = false,
  bool trend = false,
}) {
  final ink = pw.TextStyle(fontSize: font, color: _ink);
  final muted = pw.TextStyle(fontSize: font * 0.82, color: _muted);
  final sentence = pw.Padding(
    padding: pw.EdgeInsets.only(bottom: font * 0.4),
    child: pw.Text(insightSummary(d), style: ink),
  );
  final distribution = pw.Padding(
    padding: pw.EdgeInsets.only(bottom: font * 0.4),
    child: _pwDistribution(d, font: font),
  );
  final trendLine = trend && d.trendTerms >= 2
      ? pw.Padding(
          padding: pw.EdgeInsets.only(bottom: font * 0.4),
          child: _pwTrend(d, font: font),
        )
      : pw.SizedBox.shrink();
  final lines = pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.start,
    children: [
      _pwInsight(_correct, 'Strengths', d.strengthsLine, font: font),
      _pwInsight(_incorrect, 'To work on', d.focusLine, font: font),
    ],
  );

  if (!bars) {
    return pw.Column(
      crossAxisAlignment: pw.CrossAxisAlignment.stretch,
      children: [
        title,
        pw.SizedBox(height: font * 0.5),
        sentence,
        distribution,
        trendLine,
        lines,
      ],
    );
  }

  // Dense form: the bar grid on the left, the distribution and the two
  // lines beside it, the sentence running underneath.
  final prev = d.previousSubjectAverages;
  return pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.end,
        children: [
          title,
          pw.SizedBox(width: font),
          pw.Expanded(
            child: pw.Container(
              alignment: pw.Alignment.centerRight,
              padding: pw.EdgeInsets.only(bottom: font * 0.2),
              child: pw.Text(
                barKeyLine(d.scheme, change: 'ˆv'),
                style: muted,
                maxLines: 1,
                overflow: pw.TextOverflow.clip,
              ),
            ),
          ),
        ],
      ),
      pw.SizedBox(height: font * 0.5),
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.start,
        children: [
          pw.Expanded(
            flex: 3,
            child: _pwBarGrid(
              d,
              font: font,
              threshold: d.scheme.passMark,
              prev: prev,
            ),
          ),
          pw.SizedBox(width: font),
          pw.Expanded(
            flex: 2,
            child: pw.Column(
              crossAxisAlignment: pw.CrossAxisAlignment.stretch,
              children: [distribution, lines],
            ),
          ),
        ],
      ),
      sentence,
    ],
  );
}

/// The per-subject bars, [perRow] cells to a row — a full class of
/// subjects stays inside the height the old pie row occupied.
pw.Widget _pwBarGrid(
  ReportCardData d, {
  required double font,
  required double threshold,
  required Map<String, double> prev,
  int perRow = 3,
}) => pw.Column(
  crossAxisAlignment: pw.CrossAxisAlignment.stretch,
  children: [
    for (var i = 0; i < d.subjects.length; i += perRow)
      pw.Row(
        crossAxisAlignment: pw.CrossAxisAlignment.start,
        children: [
          for (var j = i; j < i + perRow && j < d.subjects.length; j++)
            pw.Expanded(
              child: _pwSubjectBar(
                d.subjects[j],
                font: font,
                threshold: threshold,
                prev: prev[d.subjects[j].subjectId],
              ),
            ),
        ],
      ),
  ],
);

/// One bar cell: subject name, the bar itself, the score, the grade and
/// the change since last term. Nothing stretches — the cell keeps the
/// same shape however wide the sheet prints it.
pw.Widget _pwSubjectBar(
  SubjectResult s, {
  required double font,
  required double threshold,
  required double? prev,
}) {
  final bold = pw.TextStyle(
    fontSize: font,
    color: _ink,
    fontWeight: pw.FontWeight.bold,
  );
  return pw.Padding(
    padding: pw.EdgeInsets.symmetric(vertical: font * 0.12),
    child: pw.Row(
      children: [
        pw.Expanded(
          child: pw.Text(
            s.name,
            maxLines: 1,
            overflow: pw.TextOverflow.clip,
            style: pw.TextStyle(fontSize: font, color: _ink),
          ),
        ),
        pw.SizedBox(width: font * 0.4),
        pw.SizedBox(
          width: font * 5.2,
          child: _pwSubjectBarTrack(
            s.average,
            classAverage: s.classAverage,
            threshold: threshold,
            width: font * 5.2,
            font: font,
          ),
        ),
        pw.SizedBox(width: font * 0.35),
        pw.SizedBox(
          width: font * 3.3,
          child: pw.Text(
            s.averageLabel,
            textAlign: pw.TextAlign.right,
            style: bold,
          ),
        ),
        pw.SizedBox(
          width: font * 1.7,
          child: pw.Text(
            s.grade,
            textAlign: pw.TextAlign.right,
            style: bold,
          ),
        ),
        pw.SizedBox(
          width: font * 1.1,
          child: pw.Text(
            printedArrow(deltaArrow(s.average, prev)),
            textAlign: pw.TextAlign.right,
            style: pw.TextStyle(
              fontSize: font,
              color: printedArrow(deltaArrow(s.average, prev)).isEmpty
                  ? _muted
                  : _ink,
            ),
          ),
        ),
      ],
    ),
  );
}

/// The bar itself: a track, the fill up to the pupil's average, the
/// class-average tick and the dashed pass line — hollow when the
/// subject carries no mark, so "nothing yet" never reads as zero.
pw.Widget _pwSubjectBarTrack(
  double? average, {
  required double? classAverage,
  required double threshold,
  required double width,
  required double font,
}) {
  final h = font * 0.8;
  if (average == null) {
    return pw.Container(
      width: width,
      height: h,
      decoration: pw.BoxDecoration(
        border: pw.Border.all(color: _hair, width: 0.5),
      ),
    );
  }
  double at(double v) => (v.clamp(0, 100) / 100) * width;
  return pw.Stack(
    children: [
      pw.Container(width: width, height: h, color: _navy50),
      pw.Container(width: at(average), height: h, color: _navy),
      if (classAverage != null)
        pw.Positioned(
          left: at(classAverage) - 0.55,
          top: 0,
          child: pw.Container(width: 1.1, height: h, color: PdfColors.black),
        ),
      pw.Positioned(
        left: at(threshold) - 0.45,
        top: -font * 0.12,
        child: pw.Container(
          width: 1,
          height: h + font * 0.24,
          decoration: pw.BoxDecoration(
            border: pw.Border(
              left: pw.BorderSide(
                color: _ink,
                width: 0.7,
                style: pw.BorderStyle.dashed,
              ),
            ),
          ),
        ),
      ),
    ],
  );
}

/// The grade spread as one bar — one segment per band the scheme
/// defines — with `grade ×count` written beneath it in words, so the
/// reading survives a black-and-white print.
pw.Widget _pwDistribution(ReportCardData d, {required double font}) {
  final bands = d.gradeSpreadByBand;
  if (bands.isEmpty) {
    return pw.Text(
      'No grades yet',
      style: pw.TextStyle(fontSize: font, color: _muted),
    );
  }
  return pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.stretch,
    children: [
      pw.SizedBox(
        height: font * 0.9,
        child: pw.Row(
          children: [
            for (var i = 0; i < bands.length; i++)
              pw.Expanded(
                flex: bands[i].$2,
                child: pw.Container(
                  height: font * 0.9,
                  margin: const pw.EdgeInsets.only(right: 0.6),
                  color: _pwBandTint(i, bands.length),
                ),
              ),
          ],
        ),
      ),
      pw.SizedBox(height: font * 0.25),
      pw.Wrap(
        spacing: font * 1.1,
        runSpacing: font * 0.25,
        children: [
          for (final (grade, count) in bands)
            pw.Text(
              '$grade ×$count',
              style: pw.TextStyle(fontSize: font * 0.9, color: _ink),
            ),
        ],
      ),
    ],
  );
}

/// The year's term averages as one line with dots and labelled points —
/// drawn only when [ReportCardData.trendTerms] reaches two, so a first
/// term never shows a one-point "trend".
pw.Widget _pwTrend(ReportCardData d, {required double font}) {
  const w = 170.0;
  const plot = 15.0;
  const labelTop = plot + 1.5;
  const total = plot + 13.0;
  final pts = trendPoints(d);
  if (pts.length < 2) return pw.SizedBox.shrink();
  final dots = trendDots(pts, w, plot);
  final segs = <pw.Widget>[
    for (var i = 0; i < dots.length - 1; i++)
      pw.Positioned(
        left: (dots[i].x + dots[i + 1].x) / 2 -
            segLength(dots[i], dots[i + 1]) / 2,
        top: (dots[i].y + dots[i + 1].y) / 2 - 0.6,
        child: pw.Transform.rotate(
          angle: segAngle(dots[i], dots[i + 1]),
          child: pw.Container(
            width: segLength(dots[i], dots[i + 1]),
            height: 1.2,
            color: _navy,
          ),
        ),
      ),
    for (final p in dots)
      pw.Positioned(
        left: p.x - 1.7,
        top: p.y - 1.7,
        child: pw.Container(
          width: 3.4,
          height: 3.4,
          decoration: pw.BoxDecoration(
            borderRadius: const pw.BorderRadius.all(pw.Radius.circular(1.7)),
            color: _navy,
          ),
        ),
      ),
    for (var i = 0; i < pts.length; i++)
      pw.Positioned(
        left: dots[i].x - 24,
        top: labelTop,
        child: pw.SizedBox(
          width: 48,
          child: pw.Column(
            crossAxisAlignment: pw.CrossAxisAlignment.center,
            children: [
              pw.Text(
                pts[i].value.toStringAsFixed(1),
                textAlign: pw.TextAlign.center,
                maxLines: 1,
                style: pw.TextStyle(
                  fontSize: font * 0.8,
                  color: _ink,
                  fontWeight: pw.FontWeight.bold,
                ),
              ),
              pw.Text(
                pts[i].label,
                textAlign: pw.TextAlign.center,
                maxLines: 1,
                overflow: pw.TextOverflow.clip,
                style: pw.TextStyle(fontSize: font * 0.75, color: _muted),
              ),
            ],
          ),
        ),
      ),
  ];
  return pw.Column(
    crossAxisAlignment: pw.CrossAxisAlignment.start,
    children: [
      pw.SizedBox(width: w, height: total, child: pw.Stack(children: segs)),
    ],
  );
}

/// Length and angle of the segment from [a] to [b] — the trend line is
/// built from rotated slivers, in both the preview and the print.
double segLength(({double x, double y}) a, ({double x, double y}) b) {
  final dx = b.x - a.x;
  final dy = b.y - a.y;
  return math.sqrt(dx * dx + dy * dy);
}

double segAngle(({double x, double y}) a, ({double x, double y}) b) =>
    math.atan2(b.y - a.y, b.x - a.x);

/// The compact summary row: only what this card can really show — the
/// average when work is marked, the aggregate when the scheme computes
/// one, attendance when it is recorded and the position when the school
/// ranks. Missing data leaves its tile out instead of printing a dash.
pw.Widget _pwSummaryRow(ReportCardData d) {
  final items = <(String, String)>[
    if (d.overall != null) ('Average', d.overallLabel),
    if (d.scheme.showAggregate && d.aggregate != null)
      ('Aggregate', '${d.aggregate}'),
    if (d.attendance != null) ('Attendance', d.attendance!.label),
    if (d.rank != null) ('Position', d.rankLabel),
  ];
  if (items.isEmpty) return pw.SizedBox.shrink();
  return pw.Row(
    children: [for (final (label, value) in items) _stat(label, value)],
  );
}

/// Navy ramp across the grade bands — darkest for the best grade, the
/// printed twin of the preview's `_pvBandTint`.
PdfColor _pwBandTint(int i, int n) {
  if (n <= 1) return _navy;
  final t = i / (n - 1);
  final r = (0x1B + (0xC9 - 0x1B) * t).round();
  final g = (0x3B + (0xD8 - 0x3B) * t).round();
  final b = (0x6F + (0xEC - 0x6F) * t).round();
  return PdfColor.fromInt(0xFF000000 | (r << 16) | (g << 8) | b);
}

/// `Strengths: Mathematics 92.0% · …` — a bold, coloured label paired
/// with the words themselves, so the line never rests on colour alone.
pw.Widget _pwInsight(
  PdfColor colour,
  String label,
  String value, {
  required double font,
}) => pw.Padding(
  padding: pw.EdgeInsets.only(top: font / 4),
  child: pw.RichText(
    text: pw.TextSpan(
      children: [
        pw.TextSpan(
          text: '$label: ',
          style: pw.TextStyle(
            fontSize: font,
            fontWeight: pw.FontWeight.bold,
            color: colour,
          ),
        ),
        pw.TextSpan(
          text: value,
          style: pw.TextStyle(fontSize: font, color: _ink),
        ),
      ],
    ),
  ),
);

// ---------------------------------------------------------------------------
// Template 3 — Ghanaian academic transcript
// ---------------------------------------------------------------------------

/// Subject names across every term on record, current term first.
List<String> transcriptSubjects(ReportCardData d) {
  final names = <String>[for (final s in d.subjects) s.name];
  for (final t in d.history) {
    for (final s in t.subjects) {
      if (!names.contains(s.name)) names.add(s.name);
    }
  }
  return names;
}

/// `78.5 (2)` for [name] in term [t], or `–`.
String transcriptCell(TermRecord t, String name) {
  final s = t.subjects.where((x) => x.name == name).firstOrNull;
  if (s == null || s.total == null) return '–';
  return '${s.totalLabel} (${s.termGrade})';
}

/// Mean total for [name] across every term with a result, or `null`.
double? transcriptMean(ReportCardData d, String name) {
  final totals = [
    for (final t in d.history)
      for (final s in t.subjects)
        if (s.name == name && s.total != null) s.total!,
  ];
  if (totals.isEmpty) return null;
  return totals.reduce((a, b) => a + b) / totals.length;
}

pw.Widget _transcriptPage(ReportCardData d) {
  final names = transcriptSubjects(d);
  final terms = d.history;
  final summary = pw.TextStyle(
    fontSize: 7.5,
    fontWeight: pw.FontWeight.bold,
    color: PdfColors.black,
  );
  return _ghFrame(
    pw.Column(
      mainAxisSize: pw.MainAxisSize.min,
      crossAxisAlignment: pw.CrossAxisAlignment.stretch,
      children: [
        _ghHeader(d, 'ACADEMIC TRANSCRIPT'),
        _ghSectionTitle("STUDENT'S PARTICULARS"),
        _ghField('Name of student:', d.studentName, labelWidth: 76),
        _ghPair('Admission No.:', d.admissionNo, 'Gender:', d.gender),
        _ghPair(
          'Date of birth:',
          longDate(d.dateOfBirth),
          'Date of admission:',
          longDate(d.admissionDate),
        ),
        _ghPair('Current class:', d.classId, 'Status:', d.studentStatus),
        _ghSectionTitle('ACADEMIC RECORD'),
        pw.Table(
          border: _ghGrid,
          defaultVerticalAlignment: pw.TableCellVerticalAlignment.middle,
          columnWidths: {
            0: const pw.FlexColumnWidth(3.2),
            for (var i = 0; i < terms.length; i++)
              i + 1: const pw.FlexColumnWidth(1.4),
            terms.length + 1: const pw.FlexColumnWidth(1.1),
            terms.length + 2: const pw.FlexColumnWidth(0.8),
            terms.length + 3: const pw.FlexColumnWidth(1.6),
          },
          children: [
            pw.TableRow(
              decoration: pw.BoxDecoration(color: _navy100),
              children: [
                _ghCell('SUBJECT', style: _ghTh, align: pw.TextAlign.left),
                for (final t in terms)
                  _ghCell(
                    t.termLabel.replaceAll(' · ', '\n').toUpperCase(),
                    style: _ghTh,
                  ),
                _ghCell('MEAN\nSCORE', style: _ghTh),
                _ghCell('GRADE', style: _ghTh),
                _ghCell('REMARKS', style: _ghTh),
              ],
            ),
            for (final name in names)
              () {
                final mean = transcriptMean(d, name);
                return pw.TableRow(
                  children: [
                    _ghCell(name, align: pw.TextAlign.left),
                    for (final t in terms) _ghCell(transcriptCell(t, name)),
                    _ghCell(
                      mean == null ? '–' : mean.toStringAsFixed(1),
                      style: _ghTdBold,
                    ),
                    _ghCell(
                      mean == null ? '–' : d.scheme.bandFor(mean).grade,
                      style: _ghTdBold,
                    ),
                    _ghCell(mean == null ? '–' : d.scheme.bandFor(mean).remark),
                  ],
                );
              }(),
            for (final row in [
              (
                'Term average',
                (TermRecord t) => t.overall == null
                    ? '–'
                    : '${t.overall!.toStringAsFixed(1)}%',
              ),
              (
                'Position in class',
                (TermRecord t) => t.rank == null || t.classSize == 0
                    ? '–'
                    : '${ordinal(t.rank!)} / ${t.classSize}',
              ),
              if (d.scheme.showAggregate)
                (
                  aggregateLabel(d.scheme),
                  (TermRecord t) => t.aggregate?.toString() ?? '–',
                ),
            ])
              pw.TableRow(
                decoration: pw.BoxDecoration(color: _navy50),
                children: [
                  _ghCell(row.$1, style: summary, align: pw.TextAlign.left),
                  for (final t in terms) _ghCell(row.$2(t), style: summary),
                  _ghCell(''),
                  _ghCell(''),
                  _ghCell(''),
                ],
              ),
          ],
        ),
        pw.Padding(
          padding: const pw.EdgeInsets.only(top: 3),
          child: pw.Text(
            'Each term shows the total out of 100 with its grade in brackets. '
            'Totals weight class score ${weightLabel(d.scheme.classWeight)} '
            'and examination ${weightLabel(d.scheme.examWeight)}'
            '${d.hasPartial ? '; * marks a term with only one of the two recorded' : ''}.',
            style: _ghSmall,
          ),
        ),
        _ghSectionTitle('CONDUCT AND REMARKS'),
        _ghField('General conduct:', '', labelWidth: 76),
        _ghField('Extra-curricular:', '', labelWidth: 76),
        _ghLines("Headteacher's remarks:", ''),
        pw.SizedBox(height: 10),
        _ghGradingKey(d.scheme),
        _ghSectionTitle('CERTIFICATION'),
        pw.Text(
          'This is to certify that the above is a true and accurate record of '
          'the academic performance of ${d.studentName} '
          '(Admission No. ${d.admissionNo.isEmpty ? '–' : d.admissionNo}) '
          'at ${d.schoolName}.',
          style: _body,
        ),
        pw.SizedBox(height: 26),
        pw.Row(
          crossAxisAlignment: pw.CrossAxisAlignment.end,
          children: [
            pw.Expanded(child: _ghSignature("Headteacher's signature", '')),
            pw.SizedBox(width: 18),
            pw.Expanded(
              child: _ghSignature('Date issued', longDate(_iso(d.generatedAt))),
            ),
            pw.SizedBox(width: 18),
            _ghStamp(),
          ],
        ),
        pw.SizedBox(height: 6),
        pw.Text(
          "Not valid without the school's official stamp and the "
          "headteacher's signature.",
          textAlign: pw.TextAlign.center,
          style: pw.TextStyle(
            fontSize: 7,
            fontStyle: pw.FontStyle.italic,
            color: _ink,
          ),
        ),
        _footer(d),
      ],
    ),
  );
}
