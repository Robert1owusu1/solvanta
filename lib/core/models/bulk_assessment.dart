import 'assessment.dart';

/// One mark in a bulk upload: a score, an absence, or a remark, for a pupil
/// already on the class roster.
class BulkScoreInput {
  const BulkScoreInput({
    required this.studentId,
    this.score,
    this.absent = false,
    this.remark = '',
  });

  final String studentId;
  final double? score;
  final bool absent;
  final String remark;

  Map<String, dynamic> toJson() => {
        'studentId': studentId,
        if (score != null) 'score': score,
        if (absent) 'absent': true,
        if (remark.isNotEmpty) 'remark': remark,
      };
}

/// One paper and its class's marks, as the bulk screen uploads it.
class BulkAssessmentRow {
  const BulkAssessmentRow({required this.assessment, this.scores = const []});

  final Assessment assessment;
  final List<BulkScoreInput> scores;

  Map<String, dynamic> toJson() => {
        'assessment': assessment.toJson(),
        'scores': [for (final s in scores) s.toJson()],
      };
}

/// One row's outcome from the server. `status` is `created` or `error`;
/// [errors] explains a rejected row line by line.
class BulkRowResult {
  const BulkRowResult({
    required this.index,
    this.title = '',
    this.assessmentId = '',
    required this.status,
    this.errors = const [],
    this.marks = 0,
  });

  final int index;
  final String title;
  final String assessmentId;
  final String status;
  final List<String> errors;
  final int marks;

  bool get created => status == 'created';

  factory BulkRowResult.fromJson(Map<String, dynamic> json) => BulkRowResult(
        index: (json['index'] ?? 0) as int,
        title: (json['title'] ?? '') as String,
        assessmentId: (json['assessmentId'] ?? '') as String,
        status: (json['status'] ?? 'error') as String,
        errors: [
          for (final e in (json['errors'] ?? const []) as List) e.toString(),
        ],
        marks: (json['marks'] ?? 0) as int,
      );
}

/// The per-row report the bulk screen shows after an upload.
class BulkReport {
  const BulkReport({
    required this.results,
    required this.created,
    required this.failed,
    required this.saved,
  });

  final List<BulkRowResult> results;
  final int created;
  final int failed;

  /// True when at least one row landed. The API answers 422 when nothing did,
  /// so the queue does not treat the upload as accepted.
  final bool saved;

  factory BulkReport.fromJson(Map<String, dynamic> json) => BulkReport(
        results: [
          for (final r in (json['results'] ?? const []) as List)
            if (r is Map) BulkRowResult.fromJson(r.cast<String, dynamic>()),
        ],
        created: (json['created'] ?? 0) as int,
        failed: (json['failed'] ?? 0) as int,
        saved: (json['saved'] ?? false) as bool,
      );
}

/// A signed, expiring read-only link to preview a draft paper. The token is
/// the credential; [path] is the same link as an API path.
class DraftLink {
  const DraftLink({
    required this.token,
    required this.expiresAt,
    this.path = '',
  });

  final String token;
  final String expiresAt;
  final String path;

  factory DraftLink.fromJson(Map<String, dynamic> json) => DraftLink(
        token: (json['token'] ?? '') as String,
        expiresAt: (json['expiresAt'] ?? '') as String,
        path: (json['path'] ?? '') as String,
      );
}

/// What a public preview reader receives: the paper with answers redacted.
class DraftPreview {
  const DraftPreview({
    required this.assessment,
    this.schoolName = '',
    this.expiresAt = '',
  });

  final Assessment assessment;
  final String schoolName;
  final String expiresAt;

  factory DraftPreview.fromJson(Map<String, dynamic> json) => DraftPreview(
        assessment: Assessment.fromJson(
          ((json['assessment'] ?? const {}) as Map).cast<String, dynamic>(),
        ),
        schoolName: (json['schoolName'] ?? '') as String,
        expiresAt: (json['expiresAt'] ?? '') as String,
      );
}
