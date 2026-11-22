/// One short question attached to a school event (a consent line, a meal
/// choice, a pick-up name). Answers live in [EventRsvp.answers] keyed by [id].
class EventQuestion {
  const EventQuestion({
    required this.id,
    required this.prompt,
    this.required = false,
  });

  final String id;
  final String prompt;
  final bool required;

  factory EventQuestion.fromJson(Map<String, dynamic> json) => EventQuestion(
    id: (json['id'] ?? '') as String,
    prompt: (json['prompt'] ?? '') as String,
    required: json['required'] == true,
  );

  Map<String, dynamic> toJson() => {
    'id': id,
    'prompt': prompt,
    'required': required,
  };
}

/// A school or class event: a trip, a meeting, a mufti day or a consent form.
class SchoolEvent {
  const SchoolEvent({
    required this.id,
    required this.title,
    required this.date,
    required this.start,
    this.description = '',
    this.end = '',
    this.location = '',
    this.audience = 'class',
    this.classId = '',
    this.requiresRsvp = false,
    this.rsvpDeadline = '',
    this.questions = const [],
    this.status = 'open',
    this.createdById = '',
    this.createdByName = '',
    this.createdAt = '',
  });

  final String id;
  final String title;
  final String description;
  final String date; // yyyy-MM-dd
  final String start; // HH:MM
  final String end; // HH:MM or empty
  final String location;
  final String audience; // school | class
  final String classId;
  final bool requiresRsvp;
  final String rsvpDeadline; // yyyy-MM-dd or empty
  final List<EventQuestion> questions;
  final String status; // open | closed | cancelled
  final String createdById;
  final String createdByName;
  final String createdAt;

  bool get isSchoolWide => audience == 'school' || classId.isEmpty;
  bool get isOpen => status == 'open';
  bool get isCancelled => status == 'cancelled';
  String get timeLabel => end.isEmpty ? start : '$start - $end';

  /// A copy with a new lifecycle status (open / closed / cancelled).
  SchoolEvent withStatus(String nextStatus) => SchoolEvent(
    id: id,
    title: title,
    description: description,
    date: date,
    start: start,
    end: end,
    location: location,
    audience: audience,
    classId: classId,
    requiresRsvp: requiresRsvp,
    rsvpDeadline: rsvpDeadline,
    questions: questions,
    status: nextStatus,
    createdById: createdById,
    createdByName: createdByName,
    createdAt: createdAt,
  );

  factory SchoolEvent.fromJson(Map<String, dynamic> json) => SchoolEvent(
    id: json['id'] as String,
    title: (json['title'] ?? '') as String,
    description: (json['description'] ?? '') as String,
    date: (json['date'] ?? '') as String,
    start: (json['start'] ?? '') as String,
    end: (json['end'] ?? '') as String,
    location: (json['location'] ?? '') as String,
    audience: (json['audience'] ?? 'class') as String,
    classId: (json['classId'] ?? '') as String,
    requiresRsvp: json['requiresRsvp'] == true,
    rsvpDeadline: (json['rsvpDeadline'] ?? '') as String,
    questions: [
      for (final q in (json['questions'] ?? const []) as List)
        EventQuestion.fromJson((q as Map).cast<String, dynamic>()),
    ],
    status: (json['status'] ?? 'open') as String,
    createdById: (json['createdById'] ?? '') as String,
    createdByName: (json['createdByName'] ?? '') as String,
    createdAt: (json['createdAt'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    'id': id,
    'title': title,
    'description': description,
    'date': date,
    'start': start,
    'end': end,
    'location': location,
    'audience': audience,
    'classId': classId,
    'requiresRsvp': requiresRsvp,
    'rsvpDeadline': rsvpDeadline,
    'questions': [for (final q in questions) q.toJson()],
    'status': status,
    'createdById': createdById,
    'createdByName': createdByName,
    'createdAt': createdAt,
  };
}

/// One family's or pupil's reply to an event.
class EventRsvp {
  const EventRsvp({
    required this.id,
    required this.eventId,
    required this.studentId,
    required this.response,
    this.guests = 0,
    this.answers = const {},
    this.note = '',
    this.respondedById = '',
    this.respondedByName = '',
    this.respondedAt = '',
  });

  final String id;
  final String eventId;
  final String studentId;
  final String response; // going | not_going
  final int guests;
  final Map<String, String> answers;
  final String note;
  final String respondedById;
  final String respondedByName;
  final String respondedAt;

  bool get isGoing => response == 'going';

  static String idFor(String eventId, String studentId) =>
      'RSVP-$eventId-$studentId';

  factory EventRsvp.fromJson(Map<String, dynamic> json) => EventRsvp(
    id: json['id'] as String,
    eventId: (json['eventId'] ?? '') as String,
    studentId: (json['studentId'] ?? '') as String,
    response: (json['response'] ?? 'not_going') as String,
    guests: (json['guests'] as num?)?.toInt() ?? 0,
    answers: {
      for (final entry in ((json['answers'] ?? const {}) as Map).entries)
        entry.key as String: entry.value as String,
    },
    note: (json['note'] ?? '') as String,
    respondedById: (json['respondedById'] ?? '') as String,
    respondedByName: (json['respondedByName'] ?? '') as String,
    respondedAt: (json['respondedAt'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    'id': id,
    'eventId': eventId,
    'studentId': studentId,
    'response': response,
    'guests': guests,
    'answers': answers,
    'note': note,
    'respondedById': respondedById,
    'respondedByName': respondedByName,
    'respondedAt': respondedAt,
  };
}
