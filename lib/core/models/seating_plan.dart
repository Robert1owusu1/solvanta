/// A pupil considered for an examination seating plan.
class SeatingCandidate {
  const SeatingCandidate({
    required this.id,
    required this.name,
    required this.classId,
    this.admissionNo = '',
  });

  final String id;
  final String name;
  final String classId;
  final String admissionNo;
}

/// A seat in an examination grid.
///
/// [row] and [column] are zero-based grid coordinates; [number] is the printed
/// seat number in walk order (1, 2, 3 …). Empty positions are simply absent —
/// the plan stores only occupied seats, so a spacing rule does not inflate the
/// record.
class Seat {
  const Seat({
    required this.number,
    required this.row,
    required this.column,
    required this.studentId,
    required this.studentName,
    required this.classId,
    this.admissionNo = '',
  });

  final int number;
  final int row;
  final int column;
  final String studentId;
  final String studentName;
  final String classId;
  final String admissionNo;

  factory Seat.fromJson(Map<String, dynamic> json) => Seat(
    number: (json['number'] as num?)?.toInt() ?? 0,
    row: (json['row'] as num?)?.toInt() ?? 0,
    column: (json['column'] as num?)?.toInt() ?? 0,
    studentId: (json['studentId'] ?? '') as String,
    studentName: (json['studentName'] ?? '') as String,
    classId: (json['classId'] ?? '') as String,
    admissionNo: (json['admissionNo'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    'number': number,
    'row': row,
    'column': column,
    'studentId': studentId,
    'studentName': studentName,
    'classId': classId,
    'admissionNo': admissionNo,
  };
}

class Invigilator {
  const Invigilator({required this.id, required this.name});

  final String id;
  final String name;

  factory Invigilator.fromJson(Map<String, dynamic> json) => Invigilator(
    id: (json['id'] ?? '') as String,
    name: (json['name'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {'id': id, 'name': name};
}

/// One exam's seating chart: a snapshot of the roster with its room, layout,
/// invigilators and printed seat numbers.
class SeatingPlan {
  const SeatingPlan({
    required this.id,
    required this.title,
    required this.date,
    required this.start,
    required this.rows,
    required this.columns,
    required this.seats,
    this.end = '',
    this.roomId = '',
    this.roomName = '',
    this.classIds = const [],
    this.spacing = 1,
    this.invigilators = const [],
    this.status = 'draft',
    this.createdById = '',
    this.createdByName = '',
    this.createdAt = '',
  });

  final String id;
  final String title;
  final String date; // yyyy-MM-dd
  final String start; // HH:MM
  final String end; // HH:MM or empty
  final String roomId;
  final String roomName;
  final List<String> classIds;
  final int rows;
  final int columns;
  final int spacing;
  final List<Seat> seats;
  final List<Invigilator> invigilators;
  final String status;
  final String createdById;
  final String createdByName;
  final String createdAt;

  Seat? seatAt(int row, int column) {
    for (final s in seats) {
      if (s.row == row && s.column == column) return s;
    }
    return null;
  }

  String get timeLabel => end.isEmpty ? start : '$start - $end';

  factory SeatingPlan.fromJson(Map<String, dynamic> json) => SeatingPlan(
    id: json['id'] as String,
    title: (json['title'] ?? '') as String,
    date: (json['date'] ?? '') as String,
    start: (json['start'] ?? '') as String,
    end: (json['end'] ?? '') as String,
    roomId: (json['roomId'] ?? '') as String,
    roomName: (json['roomName'] ?? '') as String,
    classIds: ((json['classIds'] ?? const []) as List).cast<String>(),
    rows: (json['rows'] as num?)?.toInt() ?? 0,
    columns: (json['columns'] as num?)?.toInt() ?? 0,
    spacing: (json['spacing'] as num?)?.toInt() ?? 0,
    seats: [
      for (final s in (json['seats'] ?? const []) as List)
        Seat.fromJson((s as Map).cast<String, dynamic>()),
    ],
    invigilators: [
      for (final i in (json['invigilators'] ?? const []) as List)
        Invigilator.fromJson((i as Map).cast<String, dynamic>()),
    ],
    status: (json['status'] ?? 'draft') as String,
    createdById: (json['createdById'] ?? '') as String,
    createdByName: (json['createdByName'] ?? '') as String,
    createdAt: (json['createdAt'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    'id': id,
    'title': title,
    'date': date,
    'start': start,
    'end': end,
    'roomId': roomId,
    'roomName': roomName,
    'classIds': classIds,
    'rows': rows,
    'columns': columns,
    'spacing': spacing,
    'seats': [for (final s in seats) s.toJson()],
    'invigilators': [for (final i in invigilators) i.toJson()],
    'status': status,
    'createdById': createdById,
    'createdByName': createdByName,
    'createdAt': createdAt,
  };
}

/// A grid coordinate chosen by the seating rules.
class SeatPosition {
  const SeatPosition(this.row, this.column);
  final int row;
  final int column;
}

/// The grid positions used for candidates: every row is walked in alternating
/// directions (a serpentine, so adjacent desks never share a reading line),
/// and [spacing] empty desks are left between candidates in each row.
List<SeatPosition> examPositions(int rows, int columns, {int spacing = 1}) {
  if (rows <= 0 || columns <= 0) return const [];
  final gap = spacing.clamp(0, 3).toInt();
  final positions = <SeatPosition>[];
  for (var row = 0; row < rows; row++) {
    for (var i = 0; i < columns; i++) {
      final column = row.isOdd ? columns - 1 - i : i;
      if (column % (gap + 1) != 0) continue;
      positions.add(SeatPosition(row, column));
    }
  }
  return positions;
}

/// How many candidates fit in a [rows] × [columns] grid with [spacing].
int examSeatCount(int rows, int columns, {int spacing = 1}) =>
    examPositions(rows, columns, spacing: spacing).length;

/// Interleaves classes so neighbouring seats usually belong to different
/// classes, then shuffles each class deterministically with [seed]. The same
/// roster, layout and seed always produce the same chart.
List<SeatingCandidate> seatOrder(
  List<SeatingCandidate> candidates,
  String seed,
) {
  final groups = <String, List<SeatingCandidate>>{};
  for (final c in candidates) {
    groups.putIfAbsent(c.classId, () => []).add(c);
  }
  final keys = groups.keys.toList()..sort();
  final state = _Lcg(_hash('$seed|${keys.join(',')}'));
  for (final key in keys) {
    final group = groups[key]!;
    group.sort((a, b) {
      final byName = a.name.toLowerCase().compareTo(b.name.toLowerCase());
      return byName != 0 ? byName : a.id.compareTo(b.id);
    });
    _shuffle(group, state);
  }
  final out = <SeatingCandidate>[];
  var remaining = true;
  while (remaining) {
    remaining = false;
    for (final key in keys) {
      final group = groups[key]!;
      if (group.isEmpty) continue;
      out.add(group.removeAt(0));
      remaining = true;
    }
  }
  return out;
}

/// Generates the occupied seats for a plan.
///
/// Throws [ArgumentError] when the candidates do not fit — the caller should
/// check [examSeatCount] first to show a friendly message.
List<Seat> generateSeats({
  required List<SeatingCandidate> candidates,
  required int rows,
  required int columns,
  int spacing = 1,
  String seed = '',
}) {
  final positions = examPositions(rows, columns, spacing: spacing);
  if (candidates.length > positions.length) {
    throw ArgumentError(
      '${candidates.length} candidates do not fit in ${positions.length} seats',
    );
  }
  final order = seatOrder(candidates, seed);
  return [
    for (var i = 0; i < order.length; i++)
      Seat(
        number: i + 1,
        row: positions[i].row,
        column: positions[i].column,
        studentId: order[i].id,
        studentName: order[i].name,
        classId: order[i].classId,
        admissionNo: order[i].admissionNo,
      ),
  ];
}

int _hash(String value) {
  var hash = 2166136261;
  for (final code in value.codeUnits) {
    hash ^= code;
    hash = (hash * 16777619) & 0x7fffffff;
  }
  return hash;
}

void _shuffle<T>(List<T> list, _Lcg random) {
  for (var i = list.length - 1; i > 0; i--) {
    final j = random.next(i + 1);
    final tmp = list[i];
    list[i] = list[j];
    list[j] = tmp;
  }
}

class _Lcg {
  _Lcg(int seed) : _state = seed == 0 ? 1 : seed;
  int _state;

  int next(int bound) {
    _state = (_state * 1103515245 + 12345) & 0x7fffffff;
    return _state % bound;
  }
}
