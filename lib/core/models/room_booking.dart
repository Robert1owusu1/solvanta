/// One reservation of a [Room] for a date and a time window.
class RoomBooking {
  const RoomBooking({
    required this.id,
    required this.roomId,
    required this.date,
    required this.start,
    required this.end,
    required this.title,
    this.kind = 'exam',
    this.notes = '',
    this.bookedById = '',
    this.bookedByName = '',
  });

  final String id;
  final String roomId;
  final String date; // yyyy-MM-dd
  final String start; // HH:MM
  final String end; // HH:MM
  final String title;
  final String kind; // exam | class | meeting | other
  final String notes;
  final String bookedById;
  final String bookedByName;

  /// Minutes past midnight for a strict HH:MM, or null when it is not one.
  static int? minutes(String value) {
    final parts = value.trim().split(':');
    if (parts.length != 2) return null;
    final hour = int.tryParse(parts[0]);
    final minute = int.tryParse(parts[1]);
    if (hour == null || minute == null) return null;
    if (hour < 0 || hour > 23 || minute < 0 || minute > 59) return null;
    return hour * 60 + minute;
  }

  bool overlaps(RoomBooking other) {
    if (roomId != other.roomId || date != other.date) return false;
    final aStart = minutes(start);
    final aEnd = minutes(end);
    final bStart = minutes(other.start);
    final bEnd = minutes(other.end);
    if (aStart == null || aEnd == null || bStart == null || bEnd == null) {
      return false;
    }
    return aStart < bEnd && aEnd > bStart;
  }

  /// The first existing booking that would clash with [candidate], ignoring
  /// [candidate]'s own id (an edit of the same reservation is not a clash).
  static RoomBooking? conflict(
    Iterable<RoomBooking> existing,
    RoomBooking candidate,
  ) {
    for (final other in existing) {
      if (other.id == candidate.id) continue;
      if (candidate.overlaps(other)) return other;
    }
    return null;
  }

  factory RoomBooking.fromJson(Map<String, dynamic> json) => RoomBooking(
    id: json['id'] as String,
    roomId: (json['roomId'] ?? '') as String,
    date: (json['date'] ?? '') as String,
    start: (json['start'] ?? '') as String,
    end: (json['end'] ?? '') as String,
    title: (json['title'] ?? '') as String,
    kind: (json['kind'] ?? 'exam') as String,
    notes: (json['notes'] ?? '') as String,
    bookedById: (json['bookedById'] ?? '') as String,
    bookedByName: (json['bookedByName'] ?? '') as String,
  );

  Map<String, dynamic> toJson() => {
    'id': id,
    'roomId': roomId,
    'date': date,
    'start': start,
    'end': end,
    'title': title,
    'kind': kind,
    'notes': notes,
    'bookedById': bookedById,
    'bookedByName': bookedByName,
  };
}
