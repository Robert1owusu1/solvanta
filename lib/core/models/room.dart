/// A physical space the school can book and lay out for examinations.
class Room {
  const Room({
    required this.id,
    required this.name,
    this.building = '',
    this.notes = '',
    this.capacity = 0,
    this.rows = 0,
    this.columns = 0,
  });

  final String id;
  final String name;
  final String building;
  final String notes;

  /// The number of candidates the room may hold. When zero the grid size is
  /// used instead.
  final int capacity;
  final int rows;
  final int columns;

  int get gridSeats => rows * columns;

  /// The usable candidate count for the registry.
  int get seats => capacity > 0 ? capacity : gridSeats;

  /// How many seats remain once [spacing] empty positions separate candidates
  /// in each row. Mirrors the generator in `seating_plan.dart`.
  int examSeats(int spacing) {
    final gap = spacing.clamp(0, 3).toInt();
    final usable = (columns + gap) ~/ (gap + 1);
    return rows * usable;
  }

  factory Room.fromJson(Map<String, dynamic> json) => Room(
    id: json['id'] as String,
    name: (json['name'] ?? '') as String,
    building: (json['building'] ?? '') as String,
    notes: (json['notes'] ?? '') as String,
    capacity: (json['capacity'] as num?)?.toInt() ?? 0,
    rows: (json['rows'] as num?)?.toInt() ?? 0,
    columns: (json['columns'] as num?)?.toInt() ?? 0,
  );

  Map<String, dynamic> toJson() => {
    'id': id,
    'name': name,
    'building': building,
    'notes': notes,
    'capacity': capacity,
    'rows': rows,
    'columns': columns,
  };

  Room copyWith({
    String? name,
    String? building,
    String? notes,
    int? capacity,
    int? rows,
    int? columns,
  }) => Room(
    id: id,
    name: name ?? this.name,
    building: building ?? this.building,
    notes: notes ?? this.notes,
    capacity: capacity ?? this.capacity,
    rows: rows ?? this.rows,
    columns: columns ?? this.columns,
  );
}
