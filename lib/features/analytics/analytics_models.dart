/// Phase 4 analytics models — thin typed views over the server's projections.
///
/// Nothing here computes a mark: the server owns every average, grade and
/// coverage figure so the client cannot disagree with a report card.
library;

class ScoringComponent {
  const ScoringComponent({
    required this.key,
    required this.label,
    required this.source,
    required this.weight,
  });

  final String key;
  final String label;
  final String source;
  final double weight;

  factory ScoringComponent.fromJson(Map<String, dynamic> json) =>
      ScoringComponent(
        key: (json['key'] ?? '') as String,
        label: (json['label'] ?? '') as String,
        source: (json['source'] ?? '') as String,
        weight: ((json['weight'] ?? 0) as num).toDouble(),
      );

  Map<String, dynamic> toJson() => {
    'key': key,
    'label': label,
    'source': source,
    'weight': weight,
  };
}

class ScoringProfile {
  const ScoringProfile({
    required this.id,
    required this.name,
    this.description = '',
    this.classNames = const [],
    this.components = const [],
    this.active = true,
    this.createdBy = '',
    this.updatedAt = '',
    this.lastEditedBy = '',
  });

  final String id;
  final String name;
  final String description;
  final List<String> classNames;
  final List<ScoringComponent> components;
  final bool active;
  final String createdBy;
  final String updatedAt;
  final String lastEditedBy;

  double get totalWeight => components.fold(0, (sum, c) => sum + c.weight);

  String get appliesTo =>
      classNames.isEmpty ? 'Every class' : classNames.join(', ');

  factory ScoringProfile.fromJson(Map<String, dynamic> json) => ScoringProfile(
    id: (json['id'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    description: (json['description'] ?? '') as String,
    classNames: [
      for (final n in (json['classNames'] as List? ?? const [])) n as String,
    ],
    components: [
      for (final c in (json['components'] as List? ?? const []))
        ScoringComponent.fromJson((c as Map).cast<String, dynamic>()),
    ],
    active: (json['active'] ?? true) as bool,
    createdBy: (json['createdBy'] ?? '') as String,
    updatedAt: (json['updatedAt'] ?? '') as String,
    lastEditedBy: (json['lastEditedBy'] ?? '') as String,
  );
}

class ScoringBreakdown {
  const ScoringBreakdown({
    required this.label,
    required this.weight,
    required this.score,
    required this.contribution,
    required this.assessments,
    required this.available,
  });

  final String label;
  final double weight;
  final double score;
  final double contribution;
  final int assessments;
  final bool available;

  factory ScoringBreakdown.fromJson(Map<String, dynamic> json) =>
      ScoringBreakdown(
        label: (json['label'] ?? '') as String,
        weight: ((json['weight'] ?? 0) as num).toDouble(),
        score: ((json['score'] ?? 0) as num).toDouble(),
        contribution: ((json['contribution'] ?? 0) as num).toDouble(),
        assessments: ((json['assessments'] ?? 0) as num).toInt(),
        available: (json['available'] ?? false) as bool,
      );
}

class ScoringResult {
  const ScoringResult({
    required this.profileName,
    required this.studentName,
    required this.finalScore,
    required this.grade,
    required this.coverage,
    required this.complete,
    this.components = const [],
  });

  final String profileName;
  final String studentName;
  final double finalScore;
  final String grade;
  final double coverage;
  final bool complete;
  final List<ScoringBreakdown> components;

  factory ScoringResult.fromJson(Map<String, dynamic> json) => ScoringResult(
    profileName: (json['profileName'] ?? '') as String,
    studentName: (json['studentName'] ?? '') as String,
    finalScore: ((json['finalScore'] ?? 0) as num).toDouble(),
    grade: (json['grade'] ?? '') as String,
    coverage: ((json['coverage'] ?? 0) as num).toDouble(),
    complete: (json['complete'] ?? false) as bool,
    components: [
      for (final c in (json['components'] as List? ?? const []))
        ScoringBreakdown.fromJson((c as Map).cast<String, dynamic>()),
    ],
  );
}

class ClassAnalysisOverview {
  const ClassAnalysisOverview({
    this.className = '',
    this.term = '',
    this.students = 0,
    this.scoredStudents = 0,
    this.assessments = 0,
    this.average = 0,
    this.grade = '',
    this.attendancePercentage = 0,
    this.atRisk = 0,
    this.topSubject = '',
    this.weakestSubject = '',
    this.previousAverage = 0,
    this.previousTerm = '',
    this.statusCounts = const {},
    this.gradeDistribution = const [],
    this.thresholds = const PerformanceThresholds(),
  });

  final String className;
  final String term;
  final int students;
  final int scoredStudents;
  final int assessments;
  final double average;
  final String grade;
  final double attendancePercentage;
  final int atRisk;
  final String topSubject;
  final String weakestSubject;
  final double previousAverage;
  final String previousTerm;

  /// onTrack / needsSupport / critical / noData → pupil count.
  final Map<String, int> statusCounts;
  final List<GradeBandCount> gradeDistribution;
  final PerformanceThresholds thresholds;

  factory ClassAnalysisOverview.fromJson(Map<String, dynamic> json) {
    final attendance = (json['attendance'] as Map?)?.cast<String, dynamic>();
    String subjectName(Object? value) {
      final m = (value as Map?)?.cast<String, dynamic>();
      return (m?['subjectName'] ?? '') as String;
    }

    return ClassAnalysisOverview(
      className: (json['className'] ?? '') as String,
      term: (json['term'] ?? '') as String,
      students: ((json['students'] ?? 0) as num).toInt(),
      scoredStudents: ((json['scoredStudents'] ?? 0) as num).toInt(),
      assessments: ((json['assessments'] ?? 0) as num).toInt(),
      average: ((json['average'] ?? 0) as num).toDouble(),
      grade: (json['grade'] ?? '') as String,
      attendancePercentage: ((attendance?['percentage'] ?? 0) as num)
          .toDouble(),
      atRisk: ((json['atRisk'] ?? 0) as num).toInt(),
      topSubject: subjectName(json['topSubject']),
      weakestSubject: subjectName(json['weakestSubject']),
      previousAverage: ((json['previousAverage'] ?? 0) as num).toDouble(),
      previousTerm: (json['previousTerm'] ?? '') as String,
      statusCounts: _countMap(json['statusCounts']),
      gradeDistribution: [
        for (final g in (json['gradeDistribution'] as List? ?? const []))
          GradeBandCount.fromJson((g as Map).cast<String, dynamic>()),
      ],
      thresholds: json['thresholds'] is Map
          ? PerformanceThresholds.fromJson(
              (json['thresholds'] as Map).cast<String, dynamic>(),
            )
          : const PerformanceThresholds(),
    );
  }
}

Map<String, int> _countMap(Object? raw) => {
  for (final e in (raw as Map? ?? const {}).entries)
    e.key as String: ((e.value ?? 0) as num).toInt(),
};

class AssessmentStat {
  const AssessmentStat({
    required this.id,
    required this.title,
    required this.type,
    required this.subjectName,
    required this.date,
    this.entries = 0,
    this.absent = 0,
    this.average = 0,
    this.highest = 0,
    this.lowest = 0,
    this.passRate = 0,
  });

  final String id;
  final String title;
  final String type;
  final String subjectName;
  final String date;
  final int entries;
  final int absent;
  final double average;
  final double highest;
  final double lowest;
  final double passRate;

  factory AssessmentStat.fromJson(Map<String, dynamic> json) => AssessmentStat(
    id: (json['assessmentId'] ?? json['id'] ?? '') as String,
    title: (json['title'] ?? '') as String,
    type: (json['type'] ?? '') as String,
    subjectName: (json['subjectName'] ?? '') as String,
    date: (json['date'] ?? '') as String,
    entries: ((json['entries'] ?? 0) as num).toInt(),
    absent: ((json['absent'] ?? 0) as num).toInt(),
    average: ((json['average'] ?? 0) as num).toDouble(),
    highest: ((json['highest'] ?? 0) as num).toDouble(),
    lowest: ((json['lowest'] ?? 0) as num).toDouble(),
    passRate: ((json['passRate'] ?? 0) as num).toDouble(),
  );
}

class RankingRow {
  const RankingRow({
    required this.studentId,
    required this.studentName,
    this.average = 0,
    this.grade = '',
    this.assessments = 0,
    this.attendance = 0,
    this.rank = 0,
    this.status = '',
    this.statusLabel = '',
    this.reasons = const [],
    this.weakSubjects = const [],
    this.subjectStatuses = const [],
    this.thresholds = const PerformanceThresholds(),
    this.trend = '',
    this.trendDelta = 0,
    this.homeworkCompleted = 0,
    this.homeworkAssigned = 0,
    this.homeworkRecorded = false,
    this.homeworkPercent = 0,
    this.homeworkMarked = 0,
    this.homeworkAverage = 0,
    this.homeworkHasAverage = false,
  });

  final String studentId;
  final String studentName;
  final double average;
  final String grade;
  final int assessments;
  final double attendance;
  final int rank;
  final String status;
  final String statusLabel;
  final List<String> reasons;
  final List<String> weakSubjects;
  final List<PerformanceSubject> subjectStatuses;
  final PerformanceThresholds thresholds;
  final String trend;
  final double trendDelta;
  final int homeworkCompleted;
  final int homeworkAssigned;
  final bool homeworkRecorded;
  final double homeworkPercent;
  final int homeworkMarked;
  final double homeworkAverage;
  final bool homeworkHasAverage;

  factory RankingRow.fromJson(Map<String, dynamic> json) {
    final attendance = (json['attendance'] as Map?)?.cast<String, dynamic>();
    return RankingRow(
      studentId: (json['studentId'] ?? '') as String,
      studentName: (json['studentName'] ?? '') as String,
      average: ((json['average'] ?? 0) as num).toDouble(),
      grade: (json['grade'] ?? '') as String,
      assessments: ((json['assessments'] ?? 0) as num).toInt(),
      attendance: ((attendance?['percentage'] ?? 0) as num).toDouble(),
      rank: ((json['rank'] ?? 0) as num).toInt(),
      status: (json['status'] ?? '') as String,
      statusLabel: (json['statusLabel'] ?? '') as String,
      reasons: [
        for (final r in (json['reasons'] as List? ?? const [])) r as String,
      ],
      weakSubjects: [
        for (final r in (json['weakSubjects'] as List? ?? const []))
          r as String,
      ],
      subjectStatuses: [
        for (final r in (json['subjectStatuses'] as List? ?? const []))
          PerformanceSubject.fromJson((r as Map).cast<String, dynamic>()),
      ],
      thresholds: json['thresholds'] is Map
          ? PerformanceThresholds.fromJson(
              (json['thresholds'] as Map).cast<String, dynamic>(),
            )
          : const PerformanceThresholds(),
      trend: (json['trend'] ?? '') as String,
      trendDelta: ((json['trendDelta'] ?? 0) as num).toDouble(),
      homeworkCompleted: ((json['homeworkCompleted'] ?? 0) as num).toInt(),
      homeworkAssigned: ((json['homeworkAssigned'] ?? 0) as num).toInt(),
      homeworkRecorded: (json['homeworkRecorded'] ?? false) as bool,
      homeworkPercent: ((json['homeworkPercent'] ?? 0) as num).toDouble(),
      homeworkMarked: ((json['homeworkMarked'] ?? 0) as num).toInt(),
      homeworkAverage: ((json['homeworkAverage'] ?? 0) as num).toDouble(),
      homeworkHasAverage: (json['homeworkHasAverage'] ?? false) as bool,
    );
  }
}

class ActivityEntry {
  const ActivityEntry({
    required this.id,
    required this.action,
    required this.category,
    required this.actor,
    required this.target,
    required this.detail,
    required this.timestamp,
    this.reason = '',
  });

  final String id;
  final String action;
  final String category;
  final String actor;
  final String target;
  final String detail;
  final String timestamp;
  final String reason;

  /// A readable verb from the dotted action (`attendance.save` → `save`).
  String get verb {
    final i = action.indexOf('.');
    return i < 0 ? action : action.substring(i + 1);
  }

  factory ActivityEntry.fromJson(Map<String, dynamic> json) => ActivityEntry(
    id: (json['id'] ?? '') as String,
    action: (json['action'] ?? '') as String,
    category: (json['category'] ?? 'other') as String,
    actor: (json['actor'] ?? '') as String,
    target: (json['target'] ?? '') as String,
    detail: (json['detail'] ?? '') as String,
    timestamp: (json['timestamp'] ?? '') as String,
    reason: (json['reason'] ?? '') as String,
  );
}

class TeacherReportRow {
  const TeacherReportRow({
    required this.name,
    this.userId = '',
    this.email = '',
    this.classNames = const [],
    this.subjectNames = const [],
    this.assessments = 0,
    this.marked = 0,
    this.absent = 0,
    this.average = 0,
    this.passRate = 0,
    this.lastPaper = '',
  });

  final String name;
  final String userId;
  final String email;
  final List<String> classNames;
  final List<String> subjectNames;
  final int assessments;
  final int marked;
  final int absent;
  final double average;
  final double passRate;
  final String lastPaper;

  factory TeacherReportRow.fromJson(
    Map<String, dynamic> json,
  ) => TeacherReportRow(
    name: (json['name'] ?? '') as String,
    userId: (json['userId'] ?? '') as String,
    email: (json['email'] ?? '') as String,
    classNames: [
      for (final n in (json['classNames'] as List? ?? const [])) n as String,
    ],
    subjectNames: [
      for (final n in (json['subjectNames'] as List? ?? const [])) n as String,
    ],
    assessments: ((json['assessments'] ?? 0) as num).toInt(),
    marked: ((json['marked'] ?? 0) as num).toInt(),
    absent: ((json['absent'] ?? 0) as num).toInt(),
    average: ((json['average'] ?? 0) as num).toDouble(),
    passRate: ((json['passRate'] ?? 0) as num).toDouble(),
    lastPaper: (json['lastPaper'] ?? '') as String,
  );
}

class FrequencyRow {
  const FrequencyRow(this.label, this.count);

  final String label;
  final int count;
}

class AssessmentFrequency {
  const AssessmentFrequency({
    this.total = 0,
    this.byType = const [],
    this.byMonth = const [],
    this.bySubject = const [],
  });

  final int total;
  final List<FrequencyRow> byType;
  final List<FrequencyRow> byMonth;
  final List<FrequencyRow> bySubject;

  factory AssessmentFrequency.fromJson(Map<String, dynamic> json) {
    return AssessmentFrequency(
      total: ((json['total'] ?? 0) as num).toInt(),
      byType: [
        for (final r in (json['byType'] as List? ?? const []))
          FrequencyRow(
            ((r as Map)['label'] ?? r['key'] ?? '') as String,
            ((r['count'] ?? 0) as num).toInt(),
          ),
      ],
      byMonth: [
        for (final r in (json['byMonth'] as List? ?? const []))
          FrequencyRow(
            ((r as Map)['month'] ?? '') as String,
            ((r['count'] ?? 0) as num).toInt(),
          ),
      ],
      bySubject: [
        for (final r in (json['bySubject'] as List? ?? const []))
          FrequencyRow(
            ((r as Map)['subjectName'] ?? '') as String,
            ((r['count'] ?? 0) as num).toInt(),
          ),
      ],
    );
  }
}

class ProgressStudent {
  const ProgressStudent({
    required this.studentName,
    this.first = 0,
    this.latest = 0,
    this.delta = 0,
    this.trend = 'insufficient',
  });

  final String studentName;
  final double first;
  final double latest;
  final double delta;
  final String trend;

  factory ProgressStudent.fromJson(Map<String, dynamic> json) =>
      ProgressStudent(
        studentName: (json['studentName'] ?? '') as String,
        first: ((json['first'] ?? 0) as num).toDouble(),
        latest: ((json['latest'] ?? 0) as num).toDouble(),
        delta: ((json['delta'] ?? 0) as num).toDouble(),
        trend: (json['trend'] ?? 'insufficient') as String,
      );
}

class ProgressSubject {
  const ProgressSubject({required this.subjectName, this.students = const []});

  final String subjectName;
  final List<ProgressStudent> students;

  factory ProgressSubject.fromJson(Map<String, dynamic> json) =>
      ProgressSubject(
        subjectName: (json['subjectName'] ?? '') as String,
        students: [
          for (final s in (json['students'] as List? ?? const []))
            ProgressStudent.fromJson((s as Map).cast<String, dynamic>()),
        ],
      );
}

class TermAnalysisRow {
  const TermAnalysisRow({
    required this.term,
    this.average = 0,
    this.entries = 0,
    this.assessments = 0,
  });

  final String term;
  final double average;
  final int entries;
  final int assessments;

  factory TermAnalysisRow.fromJson(Map<String, dynamic> json) =>
      TermAnalysisRow(
        term: '${json['term'] ?? ''} · ${json['year'] ?? ''}',
        average: ((json['average'] ?? 0) as num).toDouble(),
        entries: ((json['entries'] ?? 0) as num).toInt(),
        assessments: ((json['assessments'] ?? 0) as num).toInt(),
      );
}

class StudentSubject {
  const StudentSubject({
    this.subjectId = '',
    this.subjectName = '',
    this.average = 0,
    this.grade = '',
    this.remark = '',
    this.assessments = 0,
    this.status = '',
    this.statusLabel = '',
  });

  final String subjectId;
  final String subjectName;
  final double average;
  final String grade;
  final String remark;
  final int assessments;
  final String status;
  final String statusLabel;

  factory StudentSubject.fromJson(Map<String, dynamic> json) => StudentSubject(
    subjectId: (json['subjectId'] ?? '') as String,
    subjectName: (json['subjectName'] ?? '') as String,
    average: ((json['average'] ?? 0) as num).toDouble(),
    grade: (json['grade'] ?? '') as String,
    remark: (json['remark'] ?? '') as String,
    assessments: ((json['assessments'] ?? 0) as num).toInt(),
    status: (json['status'] ?? '') as String,
    statusLabel: (json['statusLabel'] ?? '') as String,
  );
}

class StudentAnalysisTerm {
  const StudentAnalysisTerm({
    required this.label,
    this.average = 0,
    this.grade = '',
    this.position = 0,
    this.classSize = 0,
    this.assessments = 0,
    this.attendance = 0,
    this.subjects = const [],
    this.subjectDetails = const [],
    this.status,
    this.categories = const [],
    this.homework,
    this.trend = const [],
    this.trendDirection = '',
    this.trendDelta = 0,
  });

  final String label;
  final double average;
  final String grade;
  final int position;
  final int classSize;
  final int assessments;
  final double attendance;

  /// Backwards-compatible one-line subject labels.
  final List<String> subjects;
  final List<StudentSubject> subjectDetails;
  final PerformanceStatus? status;
  final List<AssessmentTypePerformance> categories;
  final HomeworkSummary? homework;
  final List<TrendPoint> trend;
  final String trendDirection;
  final double trendDelta;

  factory StudentAnalysisTerm.fromJson(Map<String, dynamic> json) {
    final att = (json['attendance'] as Map?)?.cast<String, dynamic>();
    final rawSubjects = json['subjects'] as List? ?? const [];
    return StudentAnalysisTerm(
      label: (json['label'] ?? '') as String,
      average: ((json['average'] ?? 0) as num).toDouble(),
      grade: (json['grade'] ?? '') as String,
      position: ((json['position'] ?? 0) as num).toInt(),
      classSize: ((json['classSize'] ?? 0) as num).toInt(),
      assessments: ((json['assessments'] ?? 0) as num).toInt(),
      attendance: ((att?['percentage'] ?? 0) as num).toDouble(),
      subjects: [
        for (final s in rawSubjects)
          '${(s as Map)['subjectName'] ?? ''} ${(s)['average'] ?? ''}'.trim(),
      ],
      subjectDetails: [
        for (final s in rawSubjects)
          StudentSubject.fromJson((s as Map).cast<String, dynamic>()),
      ],
      status: json['status'] is Map
          ? PerformanceStatus.fromJson(
              (json['status'] as Map).cast<String, dynamic>(),
            )
          : null,
      categories: [
        for (final c in (json['categories'] as List? ?? const []))
          AssessmentTypePerformance.fromJson(
            (c as Map).cast<String, dynamic>(),
          ),
      ],
      homework: json['homework'] is Map
          ? HomeworkSummary.fromJson(
              (json['homework'] as Map).cast<String, dynamic>(),
            )
          : null,
      trend: [
        for (final p in (json['trend'] as List? ?? const []))
          TrendPoint.fromJson((p as Map).cast<String, dynamic>()),
      ],
      trendDirection: (json['trendDirection'] ?? '') as String,
      trendDelta: ((json['trendDelta'] ?? 0) as num).toDouble(),
    );
  }
}

class StudentAnalysisPage {
  const StudentAnalysisPage({
    this.studentName = '',
    this.overallAverage = 0,
    this.overallGrade = '',
    this.terms = const [],
    this.currentTerm = '',
    this.currentStatus,
    this.weakTopics = const [],
  });

  final String studentName;
  final double overallAverage;
  final String overallGrade;
  final List<StudentAnalysisTerm> terms;
  final String currentTerm;
  final PerformanceStatus? currentStatus;
  final List<WeakTopic> weakTopics;

  factory StudentAnalysisPage.fromJson(Map<String, dynamic> json) {
    final overall = (json['overall'] as Map?)?.cast<String, dynamic>();
    return StudentAnalysisPage(
      studentName: (json['studentName'] ?? '') as String,
      overallAverage: ((overall?['average'] ?? 0) as num).toDouble(),
      overallGrade: (overall?['grade'] ?? '') as String,
      terms: [
        for (final t in (json['terms'] as List? ?? const []))
          StudentAnalysisTerm.fromJson((t as Map).cast<String, dynamic>()),
      ],
      currentTerm: (json['currentTerm'] ?? '') as String,
      currentStatus: json['currentStatus'] is Map
          ? PerformanceStatus.fromJson(
              (json['currentStatus'] as Map).cast<String, dynamic>(),
            )
          : null,
      weakTopics: [
        for (final w in (json['weakTopics'] as List? ?? const []))
          WeakTopic.fromJson((w as Map).cast<String, dynamic>()),
      ],
    );
  }
}

/// The school's own performance bands. Blank settings fall back on the
/// server to the parent-meeting / repeat rules, then 50 / 40.
class PerformanceThresholds {
  const PerformanceThresholds({
    this.onTrackAt = 50,
    this.criticalBelow = 40,
    this.source = 'default',
  });

  final double onTrackAt;
  final double criticalBelow;
  final String source;

  factory PerformanceThresholds.fromJson(Map<String, dynamic> json) =>
      PerformanceThresholds(
        onTrackAt: ((json['onTrackAt'] ?? 50) as num).toDouble(),
        criticalBelow: ((json['criticalBelow'] ?? 40) as num).toDouble(),
        source: (json['source'] ?? 'default') as String,
      );
}

String performanceStatusLabel(String status) => switch (status) {
  'onTrack' => 'Performing',
  'needsSupport' => 'Needs a little help',
  'critical' => 'Not good at all',
  _ => 'No marks yet',
};

class PerformanceStatus {
  const PerformanceStatus({
    this.status = '',
    this.label = '',
    this.average = 0,
    this.grade = '',
    this.hasData = false,
    this.thresholds = const PerformanceThresholds(),
    this.reasons = const [],
    this.weakSubjects = const [],
  });

  final String status;
  final String label;
  final double average;
  final String grade;
  final bool hasData;
  final PerformanceThresholds thresholds;
  final List<String> reasons;
  final List<String> weakSubjects;

  String get displayLabel =>
      label.isNotEmpty ? label : performanceStatusLabel(status);

  factory PerformanceStatus.fromJson(Map<String, dynamic> json) =>
      PerformanceStatus(
        status: (json['status'] ?? '') as String,
        label: (json['label'] ?? '') as String,
        average: ((json['average'] ?? 0) as num).toDouble(),
        grade: (json['grade'] ?? '') as String,
        hasData: (json['hasData'] ?? false) as bool,
        thresholds: json['thresholds'] is Map
            ? PerformanceThresholds.fromJson(
                (json['thresholds'] as Map).cast<String, dynamic>(),
              )
            : const PerformanceThresholds(),
        reasons: [
          for (final r in (json['reasons'] as List? ?? const [])) r as String,
        ],
        weakSubjects: [
          for (final r in (json['weakSubjects'] as List? ?? const []))
            r as String,
        ],
      );
}

class PerformanceSubject {
  const PerformanceSubject({
    this.subjectId = '',
    this.subjectName = '',
    this.average = 0,
    this.grade = '',
    this.assessments = 0,
    this.hasData = false,
    this.status = '',
  });

  final String subjectId;
  final String subjectName;
  final double average;
  final String grade;
  final int assessments;
  final bool hasData;
  final String status;

  factory PerformanceSubject.fromJson(Map<String, dynamic> json) =>
      PerformanceSubject(
        subjectId: (json['subjectId'] ?? '') as String,
        subjectName: (json['subjectName'] ?? '') as String,
        average: ((json['average'] ?? 0) as num).toDouble(),
        grade: (json['grade'] ?? '') as String,
        assessments: ((json['assessments'] ?? 0) as num).toInt(),
        hasData: (json['hasData'] ?? false) as bool,
        status: (json['status'] ?? '') as String,
      );
}

class GradeBandCount {
  const GradeBandCount({
    this.min = 0,
    this.grade = '',
    this.remark = '',
    this.count = 0,
  });

  final double min;
  final String grade;
  final String remark;
  final int count;

  factory GradeBandCount.fromJson(Map<String, dynamic> json) => GradeBandCount(
    min: ((json['min'] ?? 0) as num).toDouble(),
    grade: (json['grade'] ?? '') as String,
    remark: (json['remark'] ?? '') as String,
    count: ((json['count'] ?? 0) as num).toInt(),
  );
}

class SubjectPerformance {
  const SubjectPerformance({
    this.subjectId = '',
    this.subjectName = '',
    this.average = 0,
    this.grade = '',
    this.pupils = 0,
    this.assessments = 0,
    this.highest = 0,
    this.lowest = 0,
    this.passRate = 0,
    this.onTrackRate = 0,
    this.distribution = const {},
    this.statusCounts = const {},
  });

  final String subjectId;
  final String subjectName;
  final double average;
  final String grade;
  final int pupils;
  final int assessments;
  final double highest;
  final double lowest;
  final double passRate;
  final double onTrackRate;
  final Map<String, int> distribution;
  final Map<String, int> statusCounts;

  factory SubjectPerformance.fromJson(Map<String, dynamic> json) =>
      SubjectPerformance(
        subjectId: (json['subjectId'] ?? '') as String,
        subjectName: (json['subjectName'] ?? '') as String,
        average: ((json['average'] ?? 0) as num).toDouble(),
        grade: (json['grade'] ?? '') as String,
        pupils: ((json['pupils'] ?? 0) as num).toInt(),
        assessments: ((json['assessments'] ?? 0) as num).toInt(),
        highest: ((json['highest'] ?? 0) as num).toDouble(),
        lowest: ((json['lowest'] ?? 0) as num).toDouble(),
        passRate: ((json['passRate'] ?? 0) as num).toDouble(),
        onTrackRate: ((json['onTrackRate'] ?? 0) as num).toDouble(),
        distribution: _countMap(json['distribution']),
        statusCounts: _countMap(json['statusCounts']),
      );
}

class AssessmentTypePerformance {
  const AssessmentTypePerformance({
    this.type = '',
    this.label = '',
    this.papers = 0,
    this.entries = 0,
    this.average = 0,
    this.highest = 0,
    this.lowest = 0,
    this.passRate = 0,
    this.distribution = const {},
  });

  final String type;
  final String label;
  final int papers;
  final int entries;
  final double average;
  final double highest;
  final double lowest;
  final double passRate;
  final Map<String, int> distribution;

  factory AssessmentTypePerformance.fromJson(Map<String, dynamic> json) =>
      AssessmentTypePerformance(
        type: (json['type'] ?? '') as String,
        label: (json['label'] ?? '') as String,
        papers: ((json['papers'] ?? 0) as num).toInt(),
        entries: ((json['entries'] ?? 0) as num).toInt(),
        average: ((json['average'] ?? 0) as num).toDouble(),
        highest: ((json['highest'] ?? 0) as num).toDouble(),
        lowest: ((json['lowest'] ?? 0) as num).toDouble(),
        passRate: ((json['passRate'] ?? 0) as num).toDouble(),
        distribution: _countMap(json['distribution']),
      );
}

class HomeworkStudent {
  const HomeworkStudent({
    this.studentId = '',
    this.studentName = '',
    this.assigned = 0,
    this.completed = 0,
    this.completionRate = 0,
    this.marked = 0,
    this.average = 0,
    this.hasAverage = false,
  });

  final String studentId;
  final String studentName;
  final int assigned;
  final int completed;
  final double completionRate;
  final int marked;
  final double average;
  final bool hasAverage;

  factory HomeworkStudent.fromJson(Map<String, dynamic> json) =>
      HomeworkStudent(
        studentId: (json['studentId'] ?? '') as String,
        studentName: (json['studentName'] ?? '') as String,
        assigned: ((json['assigned'] ?? 0) as num).toInt(),
        completed: ((json['completed'] ?? 0) as num).toInt(),
        completionRate: ((json['completionRate'] ?? 0) as num).toDouble(),
        marked: ((json['marked'] ?? 0) as num).toInt(),
        average: ((json['average'] ?? 0) as num).toDouble(),
        hasAverage: (json['hasAverage'] ?? false) as bool,
      );
}

class HomeworkAssignment {
  const HomeworkAssignment({
    this.assignmentId = '',
    this.title = '',
    this.subjectId = '',
    this.subjectName = '',
    this.deadline = '',
    this.pupils = 0,
    this.completed = 0,
    this.completionRate = 0,
    this.marked = 0,
    this.average = 0,
    this.hasAverage = false,
  });

  final String assignmentId;
  final String title;
  final String subjectId;
  final String subjectName;
  final String deadline;
  final int pupils;
  final int completed;
  final double completionRate;
  final int marked;
  final double average;
  final bool hasAverage;

  factory HomeworkAssignment.fromJson(Map<String, dynamic> json) =>
      HomeworkAssignment(
        assignmentId: (json['assignmentId'] ?? '') as String,
        title: (json['title'] ?? '') as String,
        subjectId: (json['subjectId'] ?? '') as String,
        subjectName: (json['subjectName'] ?? '') as String,
        deadline: (json['deadline'] ?? '') as String,
        pupils: ((json['pupils'] ?? 0) as num).toInt(),
        completed: ((json['completed'] ?? 0) as num).toInt(),
        completionRate: ((json['completionRate'] ?? 0) as num).toDouble(),
        marked: ((json['marked'] ?? 0) as num).toInt(),
        average: ((json['average'] ?? 0) as num).toDouble(),
        hasAverage: (json['hasAverage'] ?? false) as bool,
      );
}

class HomeworkSummary {
  const HomeworkSummary({
    this.assignments = 0,
    this.pupils = 0,
    this.completed = 0,
    this.possible = 0,
    this.completionRate = 0,
    this.completionRecorded = false,
    this.marked = 0,
    this.average = 0,
    this.hasAverage = false,
    this.byStudent = const [],
    this.items = const [],
  });

  final int assignments;
  final int pupils;
  final int completed;
  final int possible;
  final double completionRate;
  final bool completionRecorded;
  final int marked;
  final double average;
  final bool hasAverage;
  final List<HomeworkStudent> byStudent;
  final List<HomeworkAssignment> items;

  factory HomeworkSummary.fromJson(Map<String, dynamic> json) =>
      HomeworkSummary(
        assignments: ((json['assignments'] ?? 0) as num).toInt(),
        pupils: ((json['pupils'] ?? 0) as num).toInt(),
        completed: ((json['completed'] ?? 0) as num).toInt(),
        possible: ((json['possible'] ?? 0) as num).toInt(),
        completionRate: ((json['completionRate'] ?? 0) as num).toDouble(),
        completionRecorded: (json['completionRecorded'] ?? false) as bool,
        marked: ((json['marked'] ?? 0) as num).toInt(),
        average: ((json['average'] ?? 0) as num).toDouble(),
        hasAverage: (json['hasAverage'] ?? false) as bool,
        byStudent: [
          for (final s in (json['byStudent'] as List? ?? const []))
            HomeworkStudent.fromJson((s as Map).cast<String, dynamic>()),
        ],
        items: [
          for (final s in (json['items'] as List? ?? const []))
            HomeworkAssignment.fromJson((s as Map).cast<String, dynamic>()),
        ],
      );
}

class AssessmentTypeReport {
  const AssessmentTypeReport({
    this.types = const [],
    this.homework,
    this.thresholds = const PerformanceThresholds(),
  });

  final List<AssessmentTypePerformance> types;
  final HomeworkSummary? homework;
  final PerformanceThresholds thresholds;
}

class TrendPoint {
  const TrendPoint({
    this.assessmentId = '',
    this.title = '',
    this.type = '',
    this.subjectName = '',
    this.date = '',
    this.percentage = 0,
    this.grade = '',
  });

  final String assessmentId;
  final String title;
  final String type;
  final String subjectName;
  final String date;
  final double percentage;
  final String grade;

  factory TrendPoint.fromJson(Map<String, dynamic> json) => TrendPoint(
    assessmentId: (json['assessmentId'] ?? '') as String,
    title: (json['title'] ?? '') as String,
    type: (json['type'] ?? '') as String,
    subjectName: (json['subjectName'] ?? '') as String,
    date: (json['date'] ?? '') as String,
    percentage: ((json['percentage'] ?? 0) as num).toDouble(),
    grade: (json['grade'] ?? '') as String,
  );
}

class WeakTopic {
  const WeakTopic({
    this.subjectId = '',
    this.topic = '',
    this.pct = 0,
    this.correct = 0,
    this.total = 0,
  });

  final String subjectId;
  final String topic;
  final double pct;
  final int correct;
  final int total;

  factory WeakTopic.fromJson(Map<String, dynamic> json) => WeakTopic(
    subjectId: (json['subjectId'] ?? '') as String,
    topic: (json['topic'] ?? '') as String,
    pct: ((json['pct'] ?? 0) as num).toDouble(),
    correct: ((json['correct'] ?? 0) as num).toInt(),
    total: ((json['total'] ?? 0) as num).toInt(),
  );
}

class SubjectPerformanceReport {
  const SubjectPerformanceReport({
    this.subjects = const [],
    this.thresholds = const PerformanceThresholds(),
  });

  final List<SubjectPerformance> subjects;
  final PerformanceThresholds thresholds;
}
