/// OMR bubble sheets (EduMetrics parity, Phase 6d).
///
/// A bubble sheet is printed from a template that fixes where every circle
/// sits, so reading it is a geometry question, not handwriting. The server's
/// detector samples each circle and returns the options it is sure about; the
/// answer key turns a reading into a score. Nothing here guesses: a row with
/// two competing marks comes back as ambiguous and goes to a person.
///
/// Marks are whole integers, matching the gradebook. A score is always derived
/// from the key (correct answers × max score ÷ questions), so the sheet
/// carries a pupil's answers, never a total.
library;

/// The default bubble columns when a template names none.
const omrOptionLabels = ['A', 'B', 'C', 'D', 'E'];

/// Job statuses, upper-case to match the API contract.
abstract final class OmrStatus {
  static const queued = 'QUEUED';
  static const processing = 'PROCESSING';
  static const completed = 'COMPLETED';
  static const review = 'REVIEW_REQUIRED';
  static const failed = 'FAILED';
}

/// Where a recorded mark came from.
abstract final class OmrSource {
  static const detected = 'omr';
  static const review = 'review';
  static const manual = 'manual';
}

/// Assessment types the module accepts.
const omrAssessmentTypes = ['QUIZ', 'TEST', 'EXAM', 'ASSIGNMENT'];

String omrStatusLabel(String status) => switch (status) {
  OmrStatus.queued => 'Queued',
  OmrStatus.processing => 'Reading',
  OmrStatus.completed => 'Read',
  OmrStatus.review => 'Needs review',
  OmrStatus.failed => 'Failed',
  _ => status,
};

String omrSourceLabel(String source) => switch (source) {
  OmrSource.detected => 'Scanned sheet',
  OmrSource.review => 'Reviewed',
  OmrSource.manual => 'Entered by hand',
  _ => source.isEmpty ? '—' : source,
};

/// The bubble lattice on the page, in the template's A4/200-DPI pixel box.
class OmrGrid {
  const OmrGrid({
    this.rows = 50,
    this.cols = 5,
    this.bubbleRadiusPx = 12,
    this.startX = 200,
    this.startY = 400,
    this.stepX = 50,
    this.stepY = 35,
    this.options = const [],
  });

  final int rows;
  final int cols;
  final int bubbleRadiusPx;
  final int startX;
  final int startY;
  final int stepX;
  final int stepY;
  final List<String> options;

  /// The labels the template prints. Falls back to A–E for the columns that
  /// fit that ladder, exactly like the server's `Columns()`.
  List<String> get columns {
    if (options.isNotEmpty) return [for (final o in options) o.toUpperCase()];
    if (cols > 0 && cols <= omrOptionLabels.length) {
      return omrOptionLabels.take(cols).toList();
    }
    return [
      for (var i = 0; i < cols; i++)
        if (i < 26) String.fromCharCode(65 + i) else '?',
    ];
  }

  String get summary => '$rows questions · ${columns.join(' ')}';

  factory OmrGrid.fromJson(Map<String, dynamic> json) => OmrGrid(
    rows: (json['rows'] ?? 0) as int,
    cols: (json['cols'] ?? 0) as int,
    bubbleRadiusPx: (json['bubble_radius_px'] ?? 12) as int,
    startX: (json['start_x'] ?? 0) as int,
    startY: (json['start_y'] ?? 0) as int,
    stepX: (json['step_x'] ?? 0) as int,
    stepY: (json['step_y'] ?? 0) as int,
    options: [for (final o in (json['options'] as List? ?? const [])) '$o'],
  );

  Map<String, dynamic> toJson() => {
    'rows': rows,
    'cols': cols,
    'bubble_radius_px': bubbleRadiusPx,
    'start_x': startX,
    'start_y': startY,
    'step_x': stepX,
    'step_y': stepY,
    if (options.isNotEmpty) 'options': options,
  };

  OmrGrid copyWith({
    int? rows,
    int? cols,
    int? bubbleRadiusPx,
    List<String>? options,
  }) => OmrGrid(
    rows: rows ?? this.rows,
    cols: cols ?? this.cols,
    bubbleRadiusPx: bubbleRadiusPx ?? this.bubbleRadiusPx,
    startX: startX,
    startY: startY,
    stepX: stepX,
    stepY: stepY,
    options: options ?? this.options,
  );
}

/// The reserved index-number box. The detector does not read it (that would be
/// handwriting); it is where a person finds the pupil's number.
class OmrIDBox {
  const OmrIDBox({
    this.x = 100,
    this.y = 100,
    this.width = 300,
    this.height = 60,
  });

  final int x;
  final int y;
  final int width;
  final int height;

  factory OmrIDBox.fromJson(Map<String, dynamic> json) => OmrIDBox(
    x: (json['x'] ?? 0) as int,
    y: (json['y'] ?? 0) as int,
    width: (json['width'] ?? 0) as int,
    height: (json['height'] ?? 0) as int,
  );

  Map<String, dynamic> toJson() => {
    'x': x,
    'y': y,
    'width': width,
    'height': height,
  };
}

/// A reusable sheet layout. Retiring one archives it rather than deleting it,
/// so answer keys and scanned jobs from earlier terms still name their layout.
class OmrTemplate {
  const OmrTemplate({
    required this.id,
    required this.name,
    this.description = '',
    this.grid = const OmrGrid(),
    this.idBox = const OmrIDBox(),
    this.active = true,
  });

  final String id;
  final String name;
  final String description;
  final OmrGrid grid;
  final OmrIDBox idBox;
  final bool active;

  factory OmrTemplate.fromJson(Map<String, dynamic> json) => OmrTemplate(
    id: (json['id'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    description: (json['description'] ?? '') as String,
    grid: OmrGrid.fromJson(
      (json['gridConfig'] as Map?)?.cast<String, dynamic>() ?? const {},
    ),
    idBox: OmrIDBox.fromJson(
      (json['idRoiConfig'] as Map?)?.cast<String, dynamic>() ?? const {},
    ),
    active: (json['active'] ?? true) as bool,
  );
}

/// One exam scanned on bubble sheets. Its marks are recorded explicitly from a
/// sheet or the roster and never finalise a report card by themselves.
class OmrAssessment {
  const OmrAssessment({
    required this.id,
    required this.name,
    this.subjectId = '',
    this.classId = '',
    this.assessmentType = 'EXAM',
    this.maxScore = 0,
    this.assessmentDate = '',
    this.academicYearId = '',
    this.academicTermId = '',
  });

  final String id;
  final String name;
  final String subjectId;
  final String classId;
  final String assessmentType;
  final int maxScore;
  final String assessmentDate;
  final String academicYearId;
  final String academicTermId;

  factory OmrAssessment.fromJson(Map<String, dynamic> json) => OmrAssessment(
    id: (json['id'] ?? '') as String,
    name: (json['name'] ?? '') as String,
    subjectId: (json['subjectId'] ?? '') as String,
    classId: (json['classId'] ?? '') as String,
    assessmentType: (json['assessmentType'] ?? 'EXAM') as String,
    maxScore: (json['maxScore'] ?? 0) as int,
    assessmentDate: (json['assessmentDate'] ?? '') as String,
    academicYearId: (json['academicYearId'] ?? '') as String,
    academicTermId: (json['academicTermId'] ?? '') as String,
  );
}

/// One key per assessment: question number → correct option.
class OmrAnswerKey {
  const OmrAnswerKey({
    required this.id,
    required this.assessmentId,
    required this.templateId,
    this.answers = const {},
  });

  final String id;
  final String assessmentId;
  final String templateId;
  final Map<String, String> answers;

  int get keyed => answers.length;

  factory OmrAnswerKey.fromJson(Map<String, dynamic> json) => OmrAnswerKey(
    id: (json['id'] ?? '') as String,
    assessmentId: (json['omrAssessmentId'] ?? '') as String,
    templateId: (json['templateId'] ?? '') as String,
    answers: {
      for (final e in ((json['answers'] as Map?) ?? const {}).entries)
        '${e.key}': '${e.value}',
    },
  );
}

/// What the detector saw: the option it chose for each question, and the
/// questions it refused to decide.
class OmrReading {
  const OmrReading({
    this.answers = const {},
    this.blanks = const [],
    this.ambiguous = const [],
    this.read = 0,
    this.confidence = 0,
  });

  final Map<String, String> answers;
  final List<int> blanks;
  final List<int> ambiguous;
  final int read;
  final int confidence;

  factory OmrReading.fromJson(Map<String, dynamic> json) => OmrReading(
    answers: {
      for (final e in ((json['answers'] as Map?) ?? const {}).entries)
        '${e.key}': '${e.value}',
    },
    blanks: [for (final q in (json['blanks'] as List? ?? const [])) q as int],
    ambiguous: [
      for (final q in (json['ambiguous'] as List? ?? const [])) q as int,
    ],
    read: (json['read'] ?? 0) as int,
    confidence: (json['confidence'] ?? 0) as int,
  );
}

/// The key applied to a set of answers. Every number is derived.
class OmrGrade {
  const OmrGrade({
    this.correct = 0,
    this.incorrect = 0,
    this.blank = 0,
    this.total = 0,
    this.score = 0,
    this.maxScore = 0,
    this.percent = 0,
  });

  final int correct;
  final int incorrect;
  final int blank;
  final int total;
  final int score;
  final int maxScore;
  final int percent;

  String get label => '$score / $maxScore';

  factory OmrGrade.fromJson(Map<String, dynamic> json) => OmrGrade(
    correct: (json['correct'] ?? 0) as int,
    incorrect: (json['incorrect'] ?? 0) as int,
    blank: (json['blank'] ?? 0) as int,
    total: (json['total'] ?? 0) as int,
    score: (json['score'] ?? 0) as int,
    maxScore: (json['maxScore'] ?? 0) as int,
    percent: (json['percent'] ?? 0) as int,
  );
}

/// One scanned sheet moving through the detector.
class OmrJob {
  const OmrJob({
    required this.id,
    required this.assessmentId,
    this.answerKeyId = '',
    this.status = OmrStatus.queued,
    this.error = '',
    this.reading = const OmrReading(),
    this.corrections = const {},
    this.grade = const OmrGrade(),
    this.studentId = '',
    this.studentIndex = '',
    this.attempts = 0,
    this.reviewedBy = '',
    this.at = '',
  });

  final String id;
  final String assessmentId;
  final String answerKeyId;
  final String status;
  final String error;
  final OmrReading reading;
  final Map<String, String> corrections;
  final OmrGrade grade;
  final String studentId;
  final String studentIndex;
  final int attempts;
  final String reviewedBy;
  final String at;

  bool get needsReview => status == OmrStatus.review;
  bool get failed => status == OmrStatus.failed;

  factory OmrJob.fromJson(Map<String, dynamic> json) => OmrJob(
    id: (json['id'] ?? '') as String,
    assessmentId: (json['omrAssessmentId'] ?? '') as String,
    answerKeyId: (json['answerKeyId'] ?? '') as String,
    status: (json['status'] ?? OmrStatus.queued) as String,
    error: (json['error'] ?? '') as String,
    reading: OmrReading.fromJson(
      (json['extractedData'] as Map?)?.cast<String, dynamic>() ?? const {},
    ),
    corrections: {
      for (final e in ((json['corrections'] as Map?) ?? const {}).entries)
        '${e.key}': '${e.value}',
    },
    grade: OmrGrade.fromJson(
      (json['grade'] as Map?)?.cast<String, dynamic>() ?? const {},
    ),
    studentId: (json['studentId'] ?? '') as String,
    studentIndex: (json['studentIndex'] ?? '') as String,
    attempts: (json['attempts'] ?? 0) as int,
    reviewedBy: (json['reviewedBy'] ?? '') as String,
    at: (json['at'] ?? '') as String,
  );
}

/// One pupil on an assessment's roster, with their current score when one has
/// been recorded.
class OmrRosterRow {
  const OmrRosterRow({
    required this.studentId,
    required this.studentName,
    this.indexNumber = '',
    this.classId = '',
    this.score = 0,
    this.scored = false,
    this.source = '',
    this.jobId = '',
  });

  final String studentId;
  final String studentName;
  final String indexNumber;
  final String classId;
  final int score;
  final bool scored;
  final String source;
  final String jobId;

  factory OmrRosterRow.fromJson(Map<String, dynamic> json) => OmrRosterRow(
    studentId: (json['studentId'] ?? '') as String,
    studentName: (json['studentName'] ?? '') as String,
    indexNumber: (json['indexNumber'] ?? '') as String,
    classId: (json['classId'] ?? '') as String,
    score: (json['score'] ?? 0) as int,
    scored: (json['scored'] ?? false) as bool,
    source: (json['source'] ?? '') as String,
    jobId: (json['jobId'] ?? '') as String,
  );
}

/// One percentage band in the score distribution.
class OmrBucket {
  const OmrBucket({required this.label, required this.count});

  final String label;
  final int count;

  factory OmrBucket.fromJson(Map<String, dynamic> json) => OmrBucket(
    label: (json['label'] ?? '') as String,
    count: (json['count'] ?? 0) as int,
  );
}

/// The read-only results projection: recorded marks and the scanned jobs that
/// produced them.
class OmrAnalytics {
  const OmrAnalytics({
    this.studentsScored = 0,
    this.avgPct = 0,
    this.highest = 0,
    this.lowest = 0,
    this.completed = 0,
    this.totalJobs = 0,
    this.distribution = const [],
  });

  final int studentsScored;
  final int avgPct;
  final int highest;
  final int lowest;
  final int completed;
  final int totalJobs;
  final List<OmrBucket> distribution;

  factory OmrAnalytics.fromJson(Map<String, dynamic> json) {
    final summary =
        (json['summary'] as Map?)?.cast<String, dynamic>() ?? const {};
    return OmrAnalytics(
      studentsScored: (summary['studentsScored'] ?? 0) as int,
      avgPct: (summary['avgPct'] ?? 0) as int,
      highest: (summary['highest'] ?? 0) as int,
      lowest: (summary['lowest'] ?? 0) as int,
      completed: (summary['completed'] ?? 0) as int,
      totalJobs: (summary['totalJobs'] ?? 0) as int,
      distribution: [
        for (final b in (json['distribution'] as List? ?? const []))
          OmrBucket.fromJson((b as Map).cast<String, dynamic>()),
      ],
    );
  }
}
