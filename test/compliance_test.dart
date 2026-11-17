import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';
import 'package:solvanta/core/models/compliance.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/compliance/compliance_repository.dart';
import 'package:solvanta/features/compliance/compliance_screen.dart';

/// Compliance reports parity (Phase 6e), client side.
///
/// A report is the server's stored snapshot. The client renders its own columns
/// and rows, and downloads the CSV from the same record — there is no second
/// export path to drift.

const _emis = {
  'id': 'CMP-1',
  'reportType': 'GES_EMIS',
  'status': 'READY',
  'parameters': {'academicYearId': '2025/2026', 'to': '2026-11-17'},
  'columns': [
    'school',
    'class',
    'male',
    'female',
    'total',
    'age15Plus',
    'ageUnknown',
  ],
  'rows': [
    {
      'school': 'Accra Junior High School',
      'class': 'JHS 2 A',
      'male': 3,
      'female': 3,
      'total': 6,
      'age15Plus': 6,
      'ageUnknown': 0,
    },
    {
      'school': 'Accra Junior High School',
      'class': 'JHS 1 A',
      'male': 1,
      'female': 1,
      'total': 2,
      'age15Plus': 0,
      'ageUnknown': 0,
    },
  ],
  'summary': {
    'students': 8,
    'classes': 2,
    'male': 4,
    'female': 4,
    'ageUnknown': 0,
    'asOf': '2026-11-17',
  },
  'generatedBy': 'Kwame Boateng',
  'generatedAt': '2026-11-17 10:00',
};

ApiClient _server({List<Map<String, dynamic>>? writes}) {
  final log = writes ?? <Map<String, dynamic>>[];
  http.Response json(Object? body, [int status = 200]) => http.Response.bytes(
    utf8.encode(jsonEncode(body)),
    status,
    headers: const {'content-type': 'application/json; charset=utf-8'},
  );
  return ApiClient(
    baseUrl: 'http://api.test',
    client: MockClient((req) async {
      final path = req.url.path;
      if (path.endsWith('/download')) {
        return http.Response.bytes(
          utf8.encode('class,total\nJHS 2 A,6\n'),
          200,
          headers: const {'content-type': 'text/csv'},
        );
      }
      if (req.method != 'GET') {
        log.add({
          'method': req.method,
          'path': path,
          'body': req.body.isEmpty ? null : jsonDecode(req.body),
        });
        return json(_emis, 201);
      }
      if (path == '/api/compliance/reports') {
        return json(const {
          'data': [_emis],
          'total': 1,
          'page': 1,
          'limit': 25,
        });
      }
      if (path == '/api/compliance/reports/CMP-1') return json(_emis);
      return json(const {'error': 'not found'}, 404);
    }),
  );
}

Future<void> _settle(WidgetTester tester) async {
  for (var i = 0; i < 6; i++) {
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 30)),
    );
    await tester.pump(const Duration(milliseconds: 100));
  }
}

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  test('compliance models render the stored snapshot', () {
    final report = ComplianceReport.fromJson(
      (_emis as Map).cast<String, dynamic>(),
    );
    expect(report.label, 'GES EMIS return');
    expect(report.isEmis, isTrue);
    expect(report.rowCount, 2);
    expect(report.rows.first['class'], 'JHS 2 A');
    expect(
      report.summaryRows.map((e) => e.key),
      containsAll(<String>['Students', 'Classes', 'Male', 'Female']),
    );
    expect(report.columnLabel('age15Plus'), 'Age15 Plus');
    expect(report.parameters.windowLabel, 'start → 2026-11-17');

    // A missing cell is blank; whole JSON numbers lose their `.0`.
    expect(complianceCell(null), '');
    expect(complianceCell(87.5), '87.5');
    expect(complianceCell(6.0), '6');
    expect(complianceCell(3), '3');
    expect(complianceTypeLabel('ATTENDANCE'), 'Attendance compliance');
    expect(complianceTypeDescription('GES_EMIS'), contains('national'));
  });

  test('compliance capabilities mirror the server allow-lists', () {
    for (final role in [
      AppRole.superAdmin,
      AppRole.schoolAdmin,
      AppRole.headteacher,
    ]) {
      expect(role.canReadCompliance, isTrue, reason: role.label);
      expect(role.canGenerateCompliance, isTrue, reason: role.label);
    }
    for (final role in [AppRole.staff, AppRole.educationAuthority]) {
      expect(role.canReadCompliance, isTrue, reason: role.label);
      expect(role.canGenerateCompliance, isFalse, reason: role.label);
    }
    for (final role in [
      AppRole.teacher,
      AppRole.parent,
      AppRole.student,
      AppRole.accountant,
      AppRole.contentEditor,
    ]) {
      expect(role.canReadCompliance, isFalse, reason: role.label);
      expect(role.canGenerateCompliance, isFalse, reason: role.label);
    }
  });

  test('the repository sends a scope, never rows or totals', () async {
    final writes = <Map<String, dynamic>>[];
    final repo = ComplianceRepository(client: _server(writes: writes));

    final reports = await repo.reports();
    expect(reports, hasLength(1));
    expect(reports.single.id, 'CMP-1');

    final generated = await repo.generate(
      reportType: 'GES_EMIS',
      parameters: const ComplianceParameters(
        academicYearId: '2025/2026',
        to: '2026-11-17',
      ),
    );
    expect(generated.rowCount, 2);
    final body = writes.single['body'] as Map<String, dynamic>;
    expect(body['reportType'], 'GES_EMIS');
    expect(body['parameters'], {
      'academicYearId': '2025/2026',
      'to': '2026-11-17',
    });
    expect(body.containsKey('rows'), isFalse);
    expect(body.containsKey('summary'), isFalse);

    final csv = await repo.download('CMP-1');
    expect(utf8.decode(csv), contains('JHS 2 A,6'));
  });

  testWidgets('a leader generates the EMIS return and reads it back', (
    tester,
  ) async {
    final writes = <Map<String, dynamic>>[];
    tester.view.physicalSize = const Size(900, 1100);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: ComplianceScreen(
          client: _server(writes: writes),
          role: AppRole.headteacher,
        ),
      ),
    );
    await _settle(tester);

    expect(find.text('Compliance'), findsOneWidget);
    expect(find.text('Generate a report'), findsOneWidget);
    expect(find.text('GES EMIS return'), findsWidgets);

    // The EMIS return is the national filing, so choose it explicitly.
    await tester.tap(find.text('Enrolment summary'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('GES EMIS return').last);
    await tester.pumpAndSettle();

    await tester.tap(find.text('Generate'));
    await _settle(tester);
    await tester.pumpAndSettle();

    expect(writes, hasLength(1));
    expect(writes.single['path'], '/api/compliance/reports');
    expect((writes.single['body'] as Map)['reportType'], 'GES_EMIS');
    // The filed snapshot opens: summary and its own table.
    expect(find.text('Rows'), findsOneWidget);
    expect(find.text('JHS 2 A'), findsOneWidget);
    expect(find.text('Age15 Plus'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('support staff read filings but cannot generate one', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(800, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: ComplianceScreen(client: _server(), role: AppRole.staff),
      ),
    );
    await _settle(tester);

    expect(find.text('GES EMIS return'), findsOneWidget);
    expect(find.textContaining('2 rows'), findsOneWidget);
    expect(find.text('Generate a report'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('a teacher sees the lock state, not the reports', (tester) async {
    tester.view.physicalSize = const Size(390, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(
      MaterialApp(
        theme: AppTheme.light(),
        home: ComplianceScreen(client: _server(), role: AppRole.teacher),
      ),
    );
    await _settle(tester);

    expect(find.text('Compliance is a leadership filing'), findsOneWidget);
    expect(find.text('GES EMIS return'), findsNothing);
    expect(tester.takeException(), isNull);
  });
}
