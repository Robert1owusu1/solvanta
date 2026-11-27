// Records, report cards & transcripts (parity Phase 3).
//
// These are server documents rather than offline sync records: a transcript is
// an official record frozen when it is generated, a published report card is an
// immutable version, and templates/remarks are shared school configuration.
// The models therefore mirror `backend/internal/domain/reports.go` exactly and
// are only ever filled from the API.

Map<String, dynamic> _map(Object? value) =>
    (value as Map).cast<String, dynamic>();

List<Map<String, dynamic>> _rows(Object? value) => [
  for (final r in (value as List? ?? const []))
    (r as Map).cast<String, dynamic>(),
];

List<String> _strings(Object? value) => [
  for (final v in (value as List? ?? const [])) v as String,
];

/// One student's official academic record. [snapshot] is the frozen document:
/// a later mark correction never rewrites a transcript that has left school.
class Transcript {
  const Transcript({
    required this.id,
    required this.studentId,
    required this.studentName,
    required this.classId,
    required this.year,
    required this.status,
    required this.snapshot,
    required this.generatedBy,
    required this.generatedAt,
    this.reason = '',
    this.revokedBy = '',
    this.revokedAt = '',
  });

  final String id;
  final String studentId;
  final String studentName;
  final String classId;
  final String year;

  /// `active` or `revoked`.
  final String status;
  final String reason;
  final TranscriptSnapshot snapshot;
  final String generatedBy;
  final String generatedAt;
  final String revokedBy;
  final String revokedAt;

  bool get isRevoked => status == revokedStatus;

  static const activeStatus = 'active';
  static const revokedStatus = 'revoked';

  factory Transcript.fromJson(Map<String, dynamic> json) => Transcript(
    id: json['id'] as String,
    studentId: (json['studentId'] ?? '') as String,
    studentName: (json['studentName'] ?? '') as String,
    classId: (json['classId'] ?? '') as String,
    year: (json['year'] ?? '') as String,
    status: (json['status'] ?? activeStatus) as String,
    reason: (json['reason'] ?? '') as String,
    snapshot: TranscriptSnapshot.fromJson(
      json['snapshot'] is Map ? _map(json['snapshot']) : const {},
    ),
    generatedBy: (json['generatedBy'] ?? '') as String,
    generatedAt: (json['generatedAt'] ?? '') as String,
    revokedBy: (json['revokedBy'] ?? '') as String,
    revokedAt: (json['revokedAt'] ?? '') as String,
  );
}

class TranscriptSubject {
  const TranscriptSubject({
    required this.subjectId,
    required this.subjectName,
    required this.average,
    required this.grade,
    this.assessments = 0,
  });

  final String subjectId;
  final String subjectName;
  final double average;
  final String grade;
  final int assessments;

  factory TranscriptSubject.fromJson(Map<String, dynamic> json) =>
      TranscriptSubject(
        subjectId: (json['subjectId'] ?? '') as String,
        subjectName: (json['subjectName'] ?? json['subjectId'] ?? '') as String,
        average: ((json['average'] ?? 0) as num).toDouble(),
        grade: (json['grade'] ?? '') as String,
        assessments: ((json['assessments'] ?? 0) as num).toInt(),
      );
}

class TranscriptTerm {
  const TranscriptTerm({
    required this.year,
    required this.name,
    required this.subjects,
    required this.average,
    required this.grade,
    this.attendancePercent = 0,
    this.totalDays = 0,
  });

  final String year;
  final String name;
  final List<TranscriptSubject> subjects;
  final double average;
  final String grade;
  final double attendancePercent;
  final int totalDays;

  String get label => name.isEmpty ? year : '$name · $year';

  factory TranscriptTerm.fromJson(Map<String, dynamic> json) => TranscriptTerm(
    year: (json['year'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    subjects: [
      for (final r in _rows(json['subjects'])) TranscriptSubject.fromJson(r),
    ],
    average: ((json['average'] ?? 0) as num).toDouble(),
    grade: (json['grade'] ?? '') as String,
    attendancePercent: ((json['attendancePercent'] ?? 0) as num).toDouble(),
    totalDays: ((json['totalDays'] ?? 0) as num).toInt(),
  );
}

/// The frozen document behind a transcript. [transcriptId] doubles as the
/// public verification number.
class TranscriptSnapshot {
  const TranscriptSnapshot({
    required this.schoolName,
    required this.studentId,
    required this.studentName,
    required this.classId,
    required this.year,
    required this.terms,
    this.schoolMotto = '',
    this.transcriptId = '',
    this.generatedAt = '',
  });

  final String schoolName;
  final String schoolMotto;
  final String studentId;
  final String studentName;
  final String classId;
  final String year;
  final String transcriptId;
  final List<TranscriptTerm> terms;
  final String generatedAt;

  factory TranscriptSnapshot.fromJson(Map<String, dynamic> json) =>
      TranscriptSnapshot(
        schoolName: (json['schoolName'] ?? '') as String,
        schoolMotto: (json['schoolMotto'] ?? '') as String,
        studentId: (json['studentId'] ?? '') as String,
        studentName: (json['studentName'] ?? '') as String,
        classId: (json['classId'] ?? '') as String,
        year: (json['year'] ?? '') as String,
        transcriptId: (json['transcriptId'] ?? '') as String,
        terms: [
          for (final r in _rows(json['terms'])) TranscriptTerm.fromJson(r),
        ],
        generatedAt: (json['generatedAt'] ?? '') as String,
      );
}

/// One batch generation run, downloadable as a ZIP of active transcripts.
class TranscriptBatch {
  const TranscriptBatch({
    required this.id,
    required this.classId,
    required this.term,
    required this.transcriptIds,
    required this.count,
    required this.createdBy,
    required this.createdAt,
  });

  final String id;
  final String classId;
  final String term;
  final List<String> transcriptIds;
  final int count;
  final String createdBy;
  final String createdAt;

  factory TranscriptBatch.fromJson(Map<String, dynamic> json) =>
      TranscriptBatch(
        id: json['id'] as String,
        classId: (json['classId'] ?? '') as String,
        term: (json['term'] ?? '') as String,
        transcriptIds: _strings(json['transcriptIds']),
        count: ((json['count'] ?? 0) as num).toInt(),
        createdBy: (json['createdBy'] ?? '') as String,
        createdAt: (json['createdAt'] ?? '') as String,
      );
}

class TranscriptBatchResult {
  const TranscriptBatchResult({required this.batch, this.skipped = const []});

  final TranscriptBatch batch;

  /// Pupils with no graded work: an official transcript is never invented.
  final List<String> skipped;
}

/// What a stranger sees when checking a transcript number.
class VerifiedTranscript {
  const VerifiedTranscript({
    required this.valid,
    required this.id,
    required this.status,
    required this.studentName,
    required this.classId,
    required this.schoolName,
    required this.year,
    required this.message,
    this.generatedAt = '',
    this.revokedAt = '',
  });

  final bool valid;
  final String id;
  final String status;
  final String studentName;
  final String classId;
  final String schoolName;
  final String year;
  final String message;
  final String generatedAt;
  final String revokedAt;

  factory VerifiedTranscript.fromJson(Map<String, dynamic> json) =>
      VerifiedTranscript(
        valid: json['valid'] == true,
        id: (json['id'] ?? '') as String,
        status: (json['status'] ?? '') as String,
        studentName: (json['studentName'] ?? '') as String,
        classId: (json['classId'] ?? '') as String,
        schoolName: (json['schoolName'] ?? '') as String,
        year: (json['year'] ?? '') as String,
        message: (json['message'] ?? '') as String,
        generatedAt: (json['generatedAt'] ?? '') as String,
        revokedAt: (json['revokedAt'] ?? '') as String,
      );
}

class ReportCardSubject {
  const ReportCardSubject({
    required this.subjectId,
    required this.subjectName,
    required this.average,
    required this.grade,
    this.remark = '',
    this.assessments = 0,
  });

  final String subjectId;
  final String subjectName;
  final double average;
  final String grade;
  final String remark;
  final int assessments;

  factory ReportCardSubject.fromJson(Map<String, dynamic> json) =>
      ReportCardSubject(
        subjectId: (json['subjectId'] ?? '') as String,
        subjectName: (json['subjectName'] ?? json['subjectId'] ?? '') as String,
        average: ((json['average'] ?? 0) as num).toDouble(),
        grade: (json['grade'] ?? '') as String,
        remark: (json['remark'] ?? '') as String,
        assessments: ((json['assessments'] ?? 0) as num).toInt(),
      );
}

class ReportCardAttendance {
  const ReportCardAttendance({
    this.present = 0,
    this.late = 0,
    this.absent = 0,
    this.excused = 0,
    this.totalDays = 0,
    this.percentage = 0,
  });

  final int present;
  final int late;
  final int absent;
  final int excused;
  final int totalDays;
  final double percentage;

  factory ReportCardAttendance.fromJson(Map<String, dynamic> json) =>
      ReportCardAttendance(
        present: ((json['present'] ?? 0) as num).toInt(),
        late: ((json['late'] ?? 0) as num).toInt(),
        absent: ((json['absent'] ?? 0) as num).toInt(),
        excused: ((json['excused'] ?? 0) as num).toInt(),
        totalDays: ((json['totalDays'] ?? 0) as num).toInt(),
        percentage: ((json['percentage'] ?? 0) as num).toDouble(),
      );
}

/// The frozen card behind a published report.
class ReportCardSnapshot {
  const ReportCardSnapshot({
    required this.schoolName,
    required this.studentId,
    required this.studentName,
    required this.classId,
    required this.term,
    required this.year,
    required this.subjects,
    required this.overallAverage,
    required this.overallGrade,
    this.attendance = const ReportCardAttendance(),
    this.schoolMotto = '',
    this.teacherRemark = '',
    this.headRemark = '',
    this.conduct = '',
    this.attitude = '',
    this.interest = '',
    this.templateId = '',
    this.templateName = '',
    this.layout = '',
    this.publishedAt = '',
  });

  final String schoolName;
  final String schoolMotto;
  final String studentId;
  final String studentName;
  final String classId;
  final String term;
  final String year;
  final List<ReportCardSubject> subjects;
  final double overallAverage;
  final String overallGrade;
  final ReportCardAttendance attendance;
  final String teacherRemark;
  final String headRemark;
  final String conduct;
  final String attitude;
  final String interest;
  final String templateId;
  final String templateName;
  final String layout;
  final String publishedAt;

  String get termLabel => term.isEmpty ? year : '$term · $year';

  factory ReportCardSnapshot.fromJson(Map<String, dynamic> json) =>
      ReportCardSnapshot(
        schoolName: (json['schoolName'] ?? '') as String,
        schoolMotto: (json['schoolMotto'] ?? '') as String,
        studentId: (json['studentId'] ?? '') as String,
        studentName: (json['studentName'] ?? '') as String,
        classId: (json['classId'] ?? '') as String,
        term: (json['term'] ?? '') as String,
        year: (json['year'] ?? '') as String,
        subjects: [
          for (final r in _rows(json['subjects']))
            ReportCardSubject.fromJson(r),
        ],
        overallAverage: ((json['overallAverage'] ?? 0) as num).toDouble(),
        overallGrade: (json['overallGrade'] ?? '') as String,
        attendance: ReportCardAttendance.fromJson(
          json['attendance'] is Map ? _map(json['attendance']) : const {},
        ),
        teacherRemark: (json['teacherRemark'] ?? '') as String,
        headRemark: (json['headRemark'] ?? '') as String,
        conduct: (json['conduct'] ?? '') as String,
        attitude: (json['attitude'] ?? '') as String,
        interest: (json['interest'] ?? '') as String,
        templateId: (json['templateId'] ?? '') as String,
        templateName: (json['templateName'] ?? '') as String,
        layout: (json['layout'] ?? '') as String,
        publishedAt: (json['publishedAt'] ?? '') as String,
      );
}

/// One immutable published card. Re-publishing the same student and term makes
/// [version] + 1, and every earlier version stays downloadable unchanged.
class PublishedReportCard {
  const PublishedReportCard({
    required this.id,
    required this.studentId,
    required this.studentName,
    required this.classId,
    required this.term,
    required this.year,
    required this.version,
    required this.snapshot,
    required this.publishedBy,
    required this.publishedAt,
    this.templateId = '',
  });

  final String id;
  final String studentId;
  final String studentName;
  final String classId;
  final String term;
  final String year;
  final int version;
  final String templateId;
  final ReportCardSnapshot snapshot;
  final String publishedBy;
  final String publishedAt;

  String get termLabel => '$term · $year';

  factory PublishedReportCard.fromJson(Map<String, dynamic> json) =>
      PublishedReportCard(
        id: json['id'] as String,
        studentId: (json['studentId'] ?? '') as String,
        studentName: (json['studentName'] ?? '') as String,
        classId: (json['classId'] ?? '') as String,
        term: (json['term'] ?? '') as String,
        year: (json['year'] ?? '') as String,
        version: ((json['version'] ?? 0) as num).toInt(),
        templateId: (json['templateId'] ?? '') as String,
        snapshot: ReportCardSnapshot.fromJson(
          json['snapshot'] is Map ? _map(json['snapshot']) : const {},
        ),
        publishedBy: (json['publishedBy'] ?? '') as String,
        publishedAt: (json['publishedAt'] ?? '') as String,
      );
}

/// A server-managed report card layout. [config] is layout-owned JSON: the
/// renderer reads the keys it knows and ignores the rest.
class ReportCardTemplate {
  const ReportCardTemplate({
    required this.id,
    required this.name,
    required this.layout,
    this.config = const {},
    this.active = true,
    this.createdAt = '',
    this.updatedAt = '',
  });

  final String id;
  final String name;

  /// `terminal`, `modern` or `transcript`.
  final String layout;
  final Map<String, dynamic> config;
  final bool active;
  final String createdAt;
  final String updatedAt;

  static const layoutTerminal = 'terminal';
  static const layoutModern = 'modern';
  static const layoutTranscript = 'transcript';

  String get layoutLabel => switch (layout) {
    layoutModern => 'Modern',
    layoutTranscript => 'Transcript',
    _ => 'Terminal',
  };

  factory ReportCardTemplate.fromJson(Map<String, dynamic> json) =>
      ReportCardTemplate(
        id: json['id'] as String,
        name: (json['name'] ?? '') as String,
        layout: (json['layout'] ?? layoutTerminal) as String,
        config: json['config'] is Map ? _map(json['config']) : const {},
        active: (json['active'] ?? true) as bool,
        createdAt: (json['createdAt'] ?? '') as String,
        updatedAt: (json['updatedAt'] ?? '') as String,
      );

  Map<String, dynamic> toJson() => {
    'name': name,
    'layout': layout,
    'config': config,
    'active': active,
  };
}

/// One reusable sentence in the school's remarks bank.
class ReportCardRemark {
  const ReportCardRemark({
    required this.id,
    required this.text,
    this.subjectId = '',
    this.term = '',
    this.level = '',
    this.tags = const [],
    this.authorId = '',
    this.authorName = '',
    this.createdAt = '',
    this.updatedAt = '',
  });

  final String id;
  final String text;
  final String subjectId;
  final String term;
  final String level;
  final List<String> tags;
  final String authorId;
  final String authorName;
  final String createdAt;
  final String updatedAt;

  factory ReportCardRemark.fromJson(Map<String, dynamic> json) =>
      ReportCardRemark(
        id: json['id'] as String,
        text: (json['text'] ?? '') as String,
        subjectId: (json['subjectId'] ?? '') as String,
        term: (json['term'] ?? '') as String,
        level: (json['level'] ?? '') as String,
        tags: _strings(json['tags']),
        authorId: (json['authorId'] ?? '') as String,
        authorName: (json['authorName'] ?? '') as String,
        createdAt: (json['createdAt'] ?? '') as String,
        updatedAt: (json['updatedAt'] ?? '') as String,
      );
}

/// A CSV sheet resolved into cards, before anything is written. Publishing is
/// deliberately absent: the independent path re-downloads the PDF from the same
/// pasted sheet and never creates pupils or cards.
class IndependentReportPreview {
  const IndependentReportPreview({required this.count, required this.students});

  final int count;
  final List<ReportCardSnapshot> students;

  factory IndependentReportPreview.fromJson(Map<String, dynamic> json) =>
      IndependentReportPreview(
        count: ((json['count'] ?? 0) as num).toInt(),
        students: [
          for (final r in _rows(json['students']))
            ReportCardSnapshot.fromJson(r),
        ],
      );
}

/// A published card whose frozen marks no longer match the live result. The
/// school should publish a new version.
class StaleReportCard {
  const StaleReportCard({
    required this.cardId,
    required this.studentId,
    required this.studentName,
    required this.term,
    required this.year,
    required this.version,
    required this.publishedAt,
  });

  final String cardId;
  final String studentId;
  final String studentName;
  final String term;
  final String year;
  final int version;
  final String publishedAt;

  String get termLabel => '$term · $year';

  factory StaleReportCard.fromJson(Map<String, dynamic> json) =>
      StaleReportCard(
        cardId: (json['cardId'] ?? '') as String,
        studentId: (json['studentId'] ?? '') as String,
        studentName: (json['studentName'] ?? '') as String,
        term: (json['term'] ?? '') as String,
        year: (json['year'] ?? '') as String,
        version: ((json['version'] ?? 0) as num).toInt(),
        publishedAt: (json['publishedAt'] ?? '') as String,
      );
}
