import 'assessment.dart';
import 'student.dart';

/// One student's state in the assessment marking workspace.
class WorkspaceStudent {
  const WorkspaceStudent({
    required this.student,
    required this.status,
    required this.scanCount,
    this.draftId = '',
    this.draftStatus = '',
    this.evaluator = '',
    this.earned = 0,
    this.total = 0,
    this.needsReview = 0,
    this.submitted = false,
    this.finalized = false,
    this.lastActivity = '',
  });

  final Student student;

  /// notStarted | uploaded | processing | awaitingReview | requiresAttention |
  /// completed
  final String status;
  final int scanCount;
  final String draftId;
  final String draftStatus;
  final String evaluator;
  final double earned;
  final double total;
  final int needsReview;
  final bool submitted;
  final bool finalized;
  final String lastActivity;

  bool get hasDraft => draftId.isNotEmpty;
  bool get canProcess => scanCount > 0 && status != 'completed' && status != 'processing';

  factory WorkspaceStudent.fromJson(Map<String, dynamic> json) =>
      WorkspaceStudent(
        student: Student.fromJson(json['student'] as Map<String, dynamic>),
        status: (json['status'] ?? 'notStarted') as String,
        scanCount: (json['scanCount'] ?? 0) as int,
        draftId: (json['draftId'] ?? '') as String,
        draftStatus: (json['draftStatus'] ?? '') as String,
        evaluator: (json['evaluator'] ?? '') as String,
        earned: ((json['earned'] ?? 0) as num).toDouble(),
        total: ((json['total'] ?? 0) as num).toDouble(),
        needsReview: (json['needsReview'] ?? 0) as int,
        submitted: (json['submitted'] ?? false) as bool,
        finalized: (json['finalized'] ?? false) as bool,
        lastActivity: (json['lastActivity'] ?? '') as String,
      );
}

class WorkspaceProgress {
  const WorkspaceProgress({
    this.total = 0,
    this.notStarted = 0,
    this.uploaded = 0,
    this.processing = 0,
    this.awaitingReview = 0,
    this.requiresAttention = 0,
    this.completed = 0,
  });

  final int total;
  final int notStarted;
  final int uploaded;
  final int processing;
  final int awaitingReview;
  final int requiresAttention;
  final int completed;

  factory WorkspaceProgress.fromJson(Map<String, dynamic> json) =>
      WorkspaceProgress(
        total: (json['total'] ?? 0) as int,
        notStarted: (json['notStarted'] ?? 0) as int,
        uploaded: (json['uploaded'] ?? 0) as int,
        processing: (json['processing'] ?? 0) as int,
        awaitingReview: (json['awaitingReview'] ?? 0) as int,
        requiresAttention: (json['requiresAttention'] ?? 0) as int,
        completed: (json['completed'] ?? 0) as int,
      );
}

class MarkingWorkspace {
  const MarkingWorkspace({
    required this.assessment,
    required this.students,
    required this.progress,
  });

  final Assessment assessment;
  final List<WorkspaceStudent> students;
  final WorkspaceProgress progress;

  factory MarkingWorkspace.fromJson(Map<String, dynamic> json) =>
      MarkingWorkspace(
        assessment: Assessment.fromJson(json['assessment'] as Map<String, dynamic>),
        students: ((json['students'] ?? const []) as List)
            .map((e) => WorkspaceStudent.fromJson(e as Map<String, dynamic>))
            .toList(),
        progress: WorkspaceProgress.fromJson(
            (json['progress'] ?? const {}) as Map<String, dynamic>),
      );
}
