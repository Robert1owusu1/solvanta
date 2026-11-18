class ClassRoom {
  final String id;
  final String name;
  final String stream;
  final String? teacherId;

  const ClassRoom({
    required this.id,
    required this.name,
    required this.stream,
    this.teacherId,
  });

  String get displayName => '$name$stream';

  factory ClassRoom.fromJson(Map<String, dynamic> json) => ClassRoom(
        id: json['id'] as String,
        name: json['name'] as String,
        stream: (json['stream'] ?? '') as String,
        teacherId: json['teacherId'] as String?,
      );

  Map<String, dynamic> toJson() => {
        'id': id,
        'name': name,
        'stream': stream,
        'teacherId': teacherId,
      };
}

/// The code (and URL id) for a class name + stream: `JHS1` + `A` → `JHS1A`.
/// Spaces and punctuation are dropped because the code travels in a URL path.
String classCodeFor(String name, String stream) {
  String clean(String value) =>
      value.toUpperCase().replaceAll(RegExp(r'[^A-Z0-9]'), '');
  return '${clean(name)}${clean(stream)}';
}

/// The identity of a class row, used to refuse two rows that would display the
/// same class twice. Case- and surrounding-space-insensitive.
String classStreamKey(String name, String stream) =>
    '${name.trim().toUpperCase()}|${stream.trim().toUpperCase()}';

/// Parses a stream entry such as `A, B C` into `[A, B, C]`. A blank entry
/// means one unstreamed class, so it resolves to `['']`.
List<String> parseStreams(String raw) {
  final seen = <String>{};
  final out = <String>[];
  for (final part in raw.split(RegExp(r'[,;\s]+'))) {
    final stream = part.trim().toUpperCase();
    if (stream.isEmpty || !seen.add(stream)) continue;
    out.add(stream);
  }
  return out.isEmpty ? const [''] : out;
}