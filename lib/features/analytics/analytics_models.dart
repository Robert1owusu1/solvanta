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
    );
  }
}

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
  });

  final String studentId;
  final String studentName;
  final double average;
  final String grade;
  final int assessments;
  final double attendance;
  final int rank;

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
  });

  final String label;
  final double average;
  final String grade;
  final int position;
  final int classSize;
  final int assessments;
  final double attendance;
  final List<String> subjects;

  factory StudentAnalysisTerm.fromJson(Map<String, dynamic> json) {
    final att = (json['attendance'] as Map?)?.cast<String, dynamic>();
    return StudentAnalysisTerm(
      label: (json['label'] ?? '') as String,
      average: ((json['average'] ?? 0) as num).toDouble(),
      grade: (json['grade'] ?? '') as String,
      position: ((json['position'] ?? 0) as num).toInt(),
      classSize: ((json['classSize'] ?? 0) as num).toInt(),
      assessments: ((json['assessments'] ?? 0) as num).toInt(),
      attendance: ((att?['percentage'] ?? 0) as num).toDouble(),
      subjects: [
        for (final s in (json['subjects'] as List? ?? const []))
          '${(s as Map)['subjectName'] ?? ''} ${(s)['average'] ?? ''}'.trim(),
      ],
    );
  }
}

class StudentAnalysisPage {
  const StudentAnalysisPage({
    this.studentName = '',
    this.overallAverage = 0,
    this.overallGrade = '',
    this.terms = const [],
  });

  final String studentName;
  final double overallAverage;
  final String overallGrade;
  final List<StudentAnalysisTerm> terms;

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
    );
  }
}
