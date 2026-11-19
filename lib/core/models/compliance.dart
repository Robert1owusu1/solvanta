/// Compliance reports (EduMetrics parity, Phase 6e).
///
/// A report is a snapshot the server took of data the school already holds:
/// enrolment, attendance, recorded outcomes, the fee ledger, and the GES EMIS
/// return. It is never edited afterwards, and the CSV the school downloads is
/// formatted from the snapshot itself — the EMIS return is a report type, not a
/// second export path.
///
/// Nothing here is invented. A cell the school does not hold is blank, and a
/// report with nothing to report is refused by the server rather than stored as
/// a page of zeros.
library;

/// The reports a school can generate. The EMIS return is the national filing;
/// the others are internal governance snapshots.
const complianceTypes = [
  'ENROLLMENT',
  'ATTENDANCE',
  'ASSESSMENT_OUTCOMES',
  'FINANCIAL_SUMMARY',
  'GES_EMIS',
];

const complianceStatusReady = 'READY';

String complianceTypeLabel(String type) => switch (type) {
  'ENROLLMENT' => 'Enrolment summary',
  'ATTENDANCE' => 'Attendance compliance',
  'ASSESSMENT_OUTCOMES' => 'Assessment outcomes',
  'FINANCIAL_SUMMARY' => 'Financial summary',
  'GES_EMIS' => 'GES EMIS return',
  _ => type,
};

String complianceTypeDescription(String type) => switch (type) {
  'ENROLLMENT' => 'Active pupils per class, by gender, with the class teacher.',
  'ATTENDANCE' =>
    'Present, late and absent counts for the window, with the rate.',
  'ASSESSMENT_OUTCOMES' => 'Recorded marks per paper: average and pass rate.',
  'FINANCIAL_SUMMARY' => 'Invoiced, collected and outstanding per term.',
  'GES_EMIS' =>
    'The national enrolment form: one row per class, by gender and age '
        'band.',
  _ => '',
};

/// The scope of a snapshot. All fields are optional; an unscoped report covers
/// the whole school at the moment it is generated.
class ComplianceParameters {
  const ComplianceParameters({
    this.academicYearId = '',
    this.academicTermId = '',
    this.classId = '',
    this.from = '',
    this.to = '',
  });

  final String academicYearId;
  final String academicTermId;
  final String classId;
  final String from;
  final String to;

  bool get isEmpty =>
      academicYearId.isEmpty &&
      academicTermId.isEmpty &&
      classId.isEmpty &&
      from.isEmpty &&
      to.isEmpty;

  String get windowLabel {
    if (from.isEmpty && to.isEmpty) return 'No date window';
    return '${from.isEmpty ? 'start' : from} → ${to.isEmpty ? 'today' : to}';
  }

  Map<String, dynamic> toJson() => {
    if (academicYearId.isNotEmpty) 'academicYearId': academicYearId,
    if (academicTermId.isNotEmpty) 'academicTermId': academicTermId,
    if (classId.isNotEmpty) 'classId': classId,
    if (from.isNotEmpty) 'from': from,
    if (to.isNotEmpty) 'to': to,
  };

  factory ComplianceParameters.fromJson(Map<String, dynamic> json) =>
      ComplianceParameters(
        academicYearId: (json['academicYearId'] ?? '') as String,
        academicTermId: (json['academicTermId'] ?? '') as String,
        classId: (json['classId'] ?? '') as String,
        from: (json['from'] ?? '') as String,
        to: (json['to'] ?? '') as String,
      );
}

/// One stored snapshot. [columns] and [rows] are the report's own shape, so
/// the client renders whatever the server filed without a second schema.
class ComplianceReport {
  const ComplianceReport({
    required this.id,
    required this.reportType,
    this.status = complianceStatusReady,
    this.parameters = const ComplianceParameters(),
    this.columns = const [],
    this.rows = const [],
    this.summary = const {},
    this.generatedBy = '',
    this.generatedAt = '',
    this.error = '',
  });

  final String id;
  final String reportType;
  final String status;
  final ComplianceParameters parameters;
  final List<String> columns;
  final List<Map<String, dynamic>> rows;
  final Map<String, dynamic> summary;
  final String generatedBy;
  final String generatedAt;
  final String error;

  String get label => complianceTypeLabel(reportType);
  bool get isEmis => reportType == 'GES_EMIS';
  int get rowCount => rows.length;

  /// The summary in a stable display order: the server's own keys, sorted so a
  /// re-read does not reshuffle the panel.
  List<MapEntry<String, String>> get summaryRows {
    final keys = summary.keys.toList()..sort();
    return [
      for (final key in keys)
        MapEntry(_humanKey(key), complianceCell(summary[key])),
    ];
  }

  /// A page title friendly enough for a column header.
  String columnLabel(String column) => _humanKey(column);

  factory ComplianceReport.fromJson(Map<String, dynamic> json) =>
      ComplianceReport(
        id: (json['id'] ?? '') as String,
        reportType: (json['reportType'] ?? '') as String,
        status: (json['status'] ?? complianceStatusReady) as String,
        parameters: ComplianceParameters.fromJson(
          (json['parameters'] as Map?)?.cast<String, dynamic>() ?? const {},
        ),
        columns: [for (final c in (json['columns'] as List? ?? const [])) '$c'],
        rows: [
          for (final row in (json['rows'] as List? ?? const []))
            (row as Map).cast<String, dynamic>(),
        ],
        summary: (json['summary'] as Map?)?.cast<String, dynamic>() ?? const {},
        generatedBy: (json['generatedBy'] ?? '') as String,
        generatedAt: (json['generatedAt'] ?? '') as String,
        error: (json['error'] ?? '') as String,
      );
}

/// Renders one snapshot cell. A missing value is blank, never a fabricated
/// zero; whole numbers lose their JSON `.0`.
String complianceCell(Object? value) {
  if (value == null) return '';
  if (value is double) {
    if (value == value.roundToDouble()) return value.round().toString();
    return value.toString();
  }
  return '$value';
}

/// Turns `attendanceRatePct` into `Attendance rate pct` for a header.
String _humanKey(String key) {
  final spaced = key
      .replaceAllMapped(RegExp(r'([a-z0-9])([A-Z])'), (m) => '${m[1]} ${m[2]}')
      .replaceAll('_', ' ');
  if (spaced.isEmpty) return spaced;
  return spaced[0].toUpperCase() + spaced.substring(1);
}
