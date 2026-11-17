import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/compliance.dart';
import '../../core/models/role.dart';
import '../../core/platform/file_share.dart';
import 'compliance_repository.dart';

/// One filed compliance snapshot.
///
/// The table is the server's own columns and rows, so a new EMIS column or a
/// new internal report renders without a client change. The CSV comes from the
/// same stored snapshot, which is why a filed return never changes under the
/// school's feet.
class ComplianceReportScreen extends StatelessWidget {
  const ComplianceReportScreen({
    super.key,
    required this.report,
    this.client,
    this.role,
  });

  final ComplianceReport report;
  final ApiClient? client;
  final AppRole? role;

  Future<void> _download(BuildContext context) async {
    final messenger = ScaffoldMessenger.of(context);
    try {
      final bytes = await ComplianceRepository(client: client)
          .download(report.id);
      await saveAndShareFile(
        bytes,
        '${report.reportType.toLowerCase()}-${report.id}.csv',
        'text/csv',
      );
    } catch (e) {
      messenger.showSnackBar(
        SnackBar(
          content: Text(
            e is ApiException ? e.message : 'Could not download the report.',
          ),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(report.label),
            Text(
              '${report.rowCount} rows · ${report.generatedAt}',
              style: const TextStyle(fontSize: 12),
            ),
          ],
        ),
        actions: [
          IconButton(
            tooltip: 'Download CSV',
            icon: const Icon(Icons.download_outlined),
            onPressed: () => _download(context),
          ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
        children: [
          if (report.isEmis)
            Card(
              color: Theme.of(context).colorScheme.secondaryContainer,
              child: const Padding(
                padding: EdgeInsets.all(14),
                child: Text(
                  'GES EMIS return. One row per class: gender totals and age '
                  'bands as of the report date. A pupil without a birth date '
                  'is counted as unknown, never guessed.',
                ),
              ),
            ),
          const SizedBox(height: 12),
          if (report.summaryRows.isNotEmpty)
            Card(
              child: Padding(
                padding: const EdgeInsets.all(16),
                child: Wrap(
                  spacing: 24,
                  runSpacing: 14,
                  children: [
                    for (final entry in report.summaryRows)
                      SizedBox(
                        width: 150,
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              entry.value.isEmpty ? '—' : entry.value,
                              style: const TextStyle(
                                fontSize: 18,
                                fontWeight: FontWeight.w800,
                              ),
                            ),
                            Text(
                              entry.key,
                              style: const TextStyle(fontSize: 11),
                            ),
                          ],
                        ),
                      ),
                  ],
                ),
              ),
            ),
          const SizedBox(height: 20),
          Text(
            'Rows',
            style: Theme.of(context).textTheme.titleMedium
                ?.copyWith(fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 8),
          if (report.rows.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 24),
              child: Text('This snapshot has no data rows.'),
            )
          else
            SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: DataTable(
                headingRowHeight: 44,
                dataRowMinHeight: 36,
                dataRowMaxHeight: 44,
                columns: [
                  for (final column in report.columns)
                    DataColumn(
                      label: Text(
                        report.columnLabel(column),
                        style: const TextStyle(fontWeight: FontWeight.w700),
                      ),
                    ),
                ],
                rows: [
                  for (final row in report.rows)
                    DataRow(
                      cells: [
                        for (final column in report.columns)
                          DataCell(Text(complianceCell(row[column]))),
                      ],
                    ),
                ],
              ),
            ),
        ],
      ),
    );
  }
}
