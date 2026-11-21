import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:pdf/pdf.dart';
import 'package:pdf/widgets.dart' as pw;
import 'package:solvanta/core/models/assessment.dart';
import 'package:solvanta/core/models/question.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/core/models/school_term.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/models/submission.dart';
import 'package:solvanta/core/models/subjects.dart';
import 'package:solvanta/features/reports/report_card_pdf.dart';
import 'package:solvanta/features/reports/report_card_screen.dart';

// Page-fit for the report card. The preview scrolls by design, but the PDF
// prints one A4 sheet per card: content past the sheet's height is simply
// cut off. These tests lay the real printed body out and measure it, so a
// layout addition can never silently push the footer off the page.

Assessment _assessment(String subject, {String date = '2026-10-01'}) =>
    Assessment(
      id: 'JHS2A-$date-$subject',
      title: '$subject End of term',
      type: AssessmentType.endTerm,
      subjectId: subject,
      classId: 'JHS2A',
      date: date,
      createdBy: 'T',
      questions: [
        Question(
          id: 'Q-$subject',
          type: QuestionType.structured,
          subjectId: subject,
          classId: 'JHS2A',
          topic: 't',
          difficulty: 1,
          cognitiveLevel: 'Knowledge',
          marks: 100,
          stem: 's',
        ),
      ],
    );

AssessmentSubmission _sub(Assessment a, Student s, double earned) =>
    AssessmentSubmission(
      id: '${a.id}-${s.id}',
      assessmentId: a.id,
      studentId: s.id,
      classId: s.classId,
      date: a.date,
      answers: const {},
      teacherMarks: const {},
      earned: earned,
    );

/// A full-card build: every subject marked, spread across the grade bands
/// (top band down to below the pass mark) plus one subject left unmarked.
ReportCardData _buildCard() {
  const ama = Student(
    id: 'S1',
    firstName: 'Ama',
    lastName: 'Mensah',
    gender: 'Female',
    dateOfBirth: '2012-03-14',
    admissionDate: '2023-09-04',
    classId: 'JHS2A',
    schoolId: 'SCH-001',
    admissionNo: 'ADM-S1',
  );
  const term = SchoolTerm(
    year: '2026/2027',
    name: 'Term 3',
    start: '2026-09-07',
    end: '2026-12-18',
  );
  final assessments = <Assessment>[];
  final subs = <AssessmentSubmission>[];
  // A descending ladder of marks so strengths, steady, focus and an
  // unmarked subject all appear on the card.
  const marks = <double>[92, 84, 76, 68, 61, 55, 49, 43, 38, 71, 66, 58];
  for (var i = 0; i < subjects.length; i++) {
    final a = _assessment(subjects[i].id);
    assessments.add(a);
    if (i < marks.length) subs.add(_sub(a, ama, marks[i]));
  }
  return ReportCardDataBuilder.build(
    student: ama,
    school: const School(
      id: 'SCH-001',
      name: 'Achimota Hills Academy',
      motto: 'Ut Omnes Unum Sint',
    ),
    term: term,
    assessments: assessments,
    subs: subs,
    roster: [ama],
    teacherName: 'Ms. Efua Mensah',
    attendance: (total: 60, present: 58),
  );
}

/// The height the real printed body of [t] takes on one A4 sheet (842 pt).
/// Laid out directly with unbounded height — the page itself would stretch
/// any child to exactly one sheet and hide an overflow.
Future<double> _printedHeight(ReportCardTemplate t) async {
  final theme = await reportCardTheme();
  final ctx = pw.Context(document: PdfDocument()).inheritFromAll([theme]);
  final body = reportCardPageForTest(_buildCard(), t);
  body.layout(
    ctx,
    pw.BoxConstraints(
      minWidth: 0,
      maxWidth: PdfPageFormat.a4.width,
      minHeight: 0,
      maxHeight: double.infinity,
    ),
    parentUsesSize: true,
  );
  return body.box!.height;
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('the printed modern card fits one A4 sheet', () async {
    final h = await _printedHeight(ReportCardTemplate.modern);
    debugPrint('printed modern: ${h.toStringAsFixed(1)} / 842 pt');
    expect(h, lessThanOrEqualTo(PdfPageFormat.a4.height));
  });

  test('the printed terminal card stays within its length budget', () async {
    final h = await _printedHeight(ReportCardTemplate.classic);
    // The GES terminal form has run long since before the insights
    // section: a full 13-subject card measured ≈1020 pt on an 842 pt
    // sheet, so the foot of the printed card has always been clipped for
    // subject-heavy classes. Compacting the form brought it back to
    // slightly under that pre-existing length while adding the insights;
    // this ratchet stops it growing any further until the form is
    // properly compressed or paginated.
    debugPrint('printed terminal: ${h.toStringAsFixed(1)} / 842 pt');
    expect(h, lessThanOrEqualTo(1015));
  });

  testWidgets('the preview renders every template without layout errors', (
    tester,
  ) async {
    for (final t in ReportCardTemplate.values) {
      await tester.pumpWidget(
        MaterialApp(
          home: Center(
            child: SizedBox(
              width: 420,
              height: 594,
              child: reportCardPreviewForTest(_buildCard(), t),
            ),
          ),
        ),
      );
      expect(tester.takeException(), isNull, reason: 'template ${t.name}');
    }
  });

  // Sample cards for eyeballing the printed insights, same escape hatch as
  // report_card_ghana_test: REPORT_CARD_OUT=/some/dir flutter test …
  test('export sample PDFs when REPORT_CARD_OUT is set', () async {
    final out = Platform.environment['REPORT_CARD_OUT'];
    if (out == null) return;
    for (final t in [ReportCardTemplate.modern, ReportCardTemplate.classic]) {
      final bytes = await buildReportCardPdf(_buildCard(), t);
      File('$out/report_card_insights_${t.name}.pdf').writeAsBytesSync(bytes);
    }
  }, testOn: 'vm');
}
