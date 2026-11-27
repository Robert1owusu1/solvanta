import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:pdf/pdf.dart';
import 'package:pdf/widgets.dart' as pw;
import 'package:solvanta/core/models/assessment.dart';
import 'package:solvanta/core/models/grading.dart';
import 'package:solvanta/core/models/question.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/core/models/school_term.dart';
import 'package:solvanta/core/models/student.dart';
import 'package:solvanta/core/models/submission.dart';
import 'package:solvanta/core/models/subjects.dart';
import 'package:solvanta/features/reports/report_card_pdf.dart';
import 'package:solvanta/features/reports/report_card_screen.dart';

// Performance stats (part B): per-subject bars carrying the class-average
// marker and the change since last term, one grade-distribution bar with
// plain labels, a compact summary row of only the data the card actually
// has, a trend drawn only from two terms, one plain sentence, and the
// strengths / "To work on" lines keyed to the scheme's own pass mark
// instead of a fixed 50. Every fixture here renders on both twins and
// stays inside the printed sheet budgets.

const _ama = Student(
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

const _kojo = Student(
  id: 'S2',
  firstName: 'Kojo',
  lastName: 'Asare',
  gender: 'Male',
  dateOfBirth: '2012-05-01',
  admissionDate: '2023-09-04',
  classId: 'JHS2A',
  schoolId: 'SCH-001',
  admissionNo: 'ADM-S2',
);

const _school = School(
  id: 'SCH-001',
  name: 'Achimota Hills Academy',
  motto: 'Ut Omnes Unum Sint',
);

const _term2 = SchoolTerm(
  year: '2026/2027',
  name: 'Term 2',
  start: '2026-10-19',
  end: '2026-12-18',
);

const _term1 = SchoolTerm(
  year: '2026/2027',
  name: 'Term 1',
  start: '2026-09-07',
  end: '2026-10-16',
);

const _longSubjectId = 'Advanced Mathematics And Social Studies Practical';

Assessment _assessment(String subject, {required String date}) =>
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

/// A card carrying exactly [ids]; `marks[i]` is Ama's mark for it (beyond
/// the list stays unmarked), `kojoMarks[i]` adds a classmate's for the
/// class averages, and non-empty `pastMarks` gives the card a previous
/// Term 1 to compare against (dated inside it).
ReportCardData _card({
  required List<String> ids,
  List<double?> marks = const [],
  List<double?> kojoMarks = const [],
  List<double?> pastMarks = const [],
  ({int total, int present})? attendance = (total: 60, present: 58),
  GradingConfig? grading,
}) {
  final assessments = <Assessment>[];
  final subs = <AssessmentSubmission>[];
  if (pastMarks.isNotEmpty) {
    for (var i = 0; i < ids.length && i < pastMarks.length; i++) {
      final m = pastMarks[i];
      if (m == null) continue;
      final a = _assessment(ids[i], date: '2026-10-01');
      assessments.add(a);
      subs.add(_sub(a, _ama, m));
    }
  }
  for (var i = 0; i < ids.length; i++) {
    final a = _assessment(ids[i], date: '2026-11-05');
    assessments.add(a);
    if (i < marks.length && marks[i] != null) {
      subs.add(_sub(a, _ama, marks[i]!));
    }
    if (i < kojoMarks.length && kojoMarks[i] != null) {
      subs.add(_sub(a, _kojo, kojoMarks[i]!));
    }
  }
  return ReportCardDataBuilder.build(
    student: _ama,
    school: _school,
    term: _term2,
    assessments: assessments,
    subs: subs,
    roster: const [_ama, _kojo],
    pastTerms: pastMarks.isEmpty
        ? const []
        : [FinishedTerm(_term1, grading ?? GradingConfig.fallback)],
    teacherName: 'Ms. Efua Mensah',
    attendance: attendance,
    grading: grading,
  );
}

/// A scheme that computes an aggregate, and one that does not — both
/// GES bands, so grades stay the school's 1–9.
GradingConfig get _withAgg => GradingConfig(
  schemes: [
    gesBasicPreset.copyWith(name: 'With aggregate', isDefault: true),
  ],
);

GradingConfig get _noAgg => GradingConfig(
  schemes: [
    gesBasicPreset.copyWith(
      name: 'No aggregate',
      isDefault: true,
      showAggregate: false,
    ),
  ],
);

/// The height the real printed body of [card] takes on one A4 sheet —
/// laid out unbounded, the way report_card_page_fit_test measures.
Future<double> _printedHeight(ReportCardData card, ReportCardTemplate t) async {
  final theme = await reportCardTheme();
  final ctx = pw.Context(document: PdfDocument()).inheritFromAll([theme]);
  final body = reportCardPageForTest(card, t);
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

/// The same measurement from inside a testWidgets body: the shared font
/// loader does real asset I/O, which a fake-async zone would strand (and
/// its pending future would then poison every later theme user), so the
/// work runs in runAsync's real zone — the same trick the capture harness
/// uses for toImage.
Future<double> _printedHeightT(
  WidgetTester tester,
  ReportCardData card,
  ReportCardTemplate t,
) async =>
    (await tester.runAsync(() => _printedHeight(card, t)))!;

/// Pump [card] on [t] inside the 420 × 594 preview canvas.
Future<void> _show(WidgetTester tester, ReportCardData card, ReportCardTemplate t) async {
  await tester.pumpWidget(
    MaterialApp(
      home: Center(
        child: SizedBox(
          width: 420,
          height: 594,
          child: reportCardPreviewForTest(card, t),
        ),
      ),
    ),
  );
  expect(tester.takeException(), isNull, reason: '${t.name} preview');
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  final tenIds = [for (var i = 0; i < 10; i++) subjects[i].id];

  testWidgets('a two-subject card shows bars, distribution and the lines', (
    tester,
  ) async {
    final card = _card(ids: ['MATH', 'ENG'], marks: [92, 45]);
    expect(card.subjects, hasLength(2));

    await _show(tester, card, ReportCardTemplate.modern);
    expect(find.textContaining('averaged'), findsOneWidget);
    expect(find.textContaining('below the 50% pass mark'), findsOneWidget);
    expect(find.textContaining('To work on'), findsOneWidget);
    expect(find.textContaining('Next goal'), findsNothing);
    expect(find.textContaining('Strengths'), findsOneWidget);
    expect(find.textContaining('×'), findsWidgets);
    expect(find.textContaining('dashed = pass'), findsOneWidget);
    expect(find.text('Needs focus'), findsNothing);

    await _show(tester, card, ReportCardTemplate.classic);
    expect(find.textContaining('To work on'), findsOneWidget);
    expect(find.textContaining('×'), findsWidgets);

    final modern = await _printedHeightT(tester, card, ReportCardTemplate.modern);
    final classic = await _printedHeightT(tester, card, ReportCardTemplate.classic);
    debugPrint('two-subject: modern $modern, terminal $classic');
    expect(modern, lessThanOrEqualTo(PdfPageFormat.a4.height));
    expect(classic, lessThanOrEqualTo(1015));
  });

  testWidgets('a ten-subject card keeps every subject on its own line', (
    tester,
  ) async {
    final card = _card(
      ids: tenIds,
      marks: [92, 84, 76, 68, 61, 55, 49, 43, 38, 71],
    );
    expect(card.subjects, hasLength(10));

    await _show(tester, card, ReportCardTemplate.modern);
    for (final id in tenIds.sublist(0, 10)) {
      expect(
        find.text(subjectName(id)),
        findsWidgets,
        reason: 'subject $id on the modern card',
      );
    }
    expect(find.textContaining('To work on'), findsOneWidget);

    await _show(tester, card, ReportCardTemplate.classic);
    for (final id in tenIds) {
      expect(
        find.text(subjectName(id)),
        findsWidgets,
        reason: 'subject $id on the terminal card',
      );
    }

    final modern = await _printedHeightT(tester, card, ReportCardTemplate.modern);
    final classic = await _printedHeightT(tester, card, ReportCardTemplate.classic);
    debugPrint('ten-subject: modern $modern, terminal $classic');
    expect(modern, lessThanOrEqualTo(PdfPageFormat.a4.height));
    expect(classic, lessThanOrEqualTo(1015));
  });

  testWidgets('a student with no marks is told so, without empty bars', (
    tester,
  ) async {
    final card = _card(ids: ['MATH', 'ENG', 'SCI']);
    expect(card.subjectsMarked, 0);

    await _show(tester, card, ReportCardTemplate.modern);
    expect(find.text('No work has been marked for Ama yet.'), findsOneWidget);
    expect(find.text('No grades yet'), findsOneWidget);
    expect(find.text('no marks yet'), findsNWidgets(2));
    // Only real data in the summary row: no average, no position, no
    // aggregate — the attendance this card does hold stays.
    expect(find.text('AVERAGE'), findsNothing);
    expect(find.text('POSITION'), findsNothing);
    expect(find.text('AGGREGATE'), findsNothing);
    expect(find.text('ATTENDANCE'), findsOneWidget);

    await _show(tester, card, ReportCardTemplate.classic);
    expect(find.text('No work has been marked for Ama yet.'), findsOneWidget);

    final modern = await _printedHeightT(tester, card, ReportCardTemplate.modern);
    expect(modern, lessThanOrEqualTo(PdfPageFormat.a4.height));
  });

  testWidgets('change arrows and the trend need a previous term', (
    tester,
  ) async {
    final first = _card(ids: ['MATH', 'ENG'], marks: [92, 84]);
    expect(first.previousSubjectAverages, isEmpty);
    expect(first.trendTerms, 1);

    await _show(tester, first, ReportCardTemplate.modern);
    expect(find.text('↑'), findsNothing);
    expect(find.text('↓'), findsNothing);

    // Term 1 recorded 70 and 90: Mathematics climbs, English slips, and
    // the year now has two marked terms to draw.
    final withPast = _card(
      ids: ['MATH', 'ENG'],
      marks: [92, 84],
      pastMarks: [70, 90],
    );
    expect(withPast.previousSubjectAverages['MATH'], closeTo(70, 0.01));
    expect(withPast.trendTerms, 2);

    await _show(tester, withPast, ReportCardTemplate.modern);
    expect(find.text('↑'), findsOneWidget);
    expect(find.text('↓'), findsOneWidget);
    expect(find.text('80.0'), findsOneWidget, reason: 'Term 1 on the trend');

    await _show(tester, withPast, ReportCardTemplate.classic);
    expect(find.text('↑'), findsOneWidget);
    expect(find.text('↓'), findsOneWidget);

    final modern = await _printedHeightT(tester, withPast, ReportCardTemplate.modern);
    expect(modern, lessThanOrEqualTo(PdfPageFormat.a4.height));
  });

  testWidgets('a long subject name stays on one line', (tester) async {
    final card = _card(
      ids: ['MATH', _longSubjectId],
      marks: [66, 72],
    );

    await _show(tester, card, ReportCardTemplate.modern);
    final texts = tester.widgetList<Text>(find.text(_longSubjectId)).toList();
    expect(texts, isNotEmpty);
    expect(texts.first.maxLines, 1);
    expect(texts.first.overflow, TextOverflow.ellipsis);

    await _show(tester, card, ReportCardTemplate.classic);
    expect(find.text(_longSubjectId), findsWidgets);

    final modern = await _printedHeightT(tester, card, ReportCardTemplate.modern);
    final classic = await _printedHeightT(tester, card, ReportCardTemplate.classic);
    expect(modern, lessThanOrEqualTo(PdfPageFormat.a4.height));
    expect(classic, lessThanOrEqualTo(1015));
  });

  testWidgets('the summary row shows only the data this card has', (
    tester,
  ) async {
    final full = _card(
      ids: [for (var i = 0; i < 6; i++) subjects[i].id],
      marks: [92, 84, 76, 68, 61, 55],
      grading: _withAgg,
    );
    expect(full.aggregate, isNotNull);

    await _show(tester, full, ReportCardTemplate.modern);
    expect(find.text('AVERAGE'), findsOneWidget);
    expect(find.text('AGGREGATE'), findsOneWidget);
    expect(find.text('ATTENDANCE'), findsOneWidget);
    expect(find.text('POSITION'), findsOneWidget);
    // The old extra tiles are gone: one row, real data only.
    expect(find.text('PASSED'), findsNothing);
    expect(find.text('BEST MARK'), findsNothing);
    expect(find.text('TO FOCUS ON'), findsNothing);

    final lean = _card(
      ids: ['MATH', 'ENG'],
      marks: [92, 45],
      attendance: null,
      grading: _noAgg,
    );
    await _show(tester, lean, ReportCardTemplate.modern);
    expect(find.text('AVERAGE'), findsOneWidget);
    expect(find.text('POSITION'), findsOneWidget);
    expect(find.text('ATTENDANCE'), findsNothing);
    expect(find.text('AGGREGATE'), findsNothing);
  });

  testWidgets('the pass mark comes from the scheme, not a fixed 50', (
    tester,
  ) async {
    // At the conventional 50, English (45) is work to do; the sentence
    // says which threshold it crossed.
    final conventional = _card(ids: ['MATH', 'ENG'], marks: [92, 45]);
    await _show(tester, conventional, ReportCardTemplate.modern);
    expect(
      find.textContaining('below the 50% pass mark'),
      findsOneWidget,
    );
    expect(find.textContaining('Next goal'), findsNothing);

    // A school passing at 40 keeps 45 on track — the line becomes the
    // next goal instead of the all-clear, quoting the scheme's mark.
    final custom = _card(
      ids: ['MATH', 'ENG'],
      marks: [92, 45],
      grading: GradingConfig(
        schemes: [
          gesBasicPreset.copyWith(
            name: 'Pass at 40',
            isDefault: true,
            passMark: 40,
          ),
        ],
      ),
    );
    await _show(tester, custom, ReportCardTemplate.modern);
    expect(
      find.textContaining('Next goal: keep every subject at 40% or above'),
      findsOneWidget,
    );
    expect(find.textContaining('below the 40% pass mark'), findsNothing);
    expect(find.textContaining('below the 50% pass mark'), findsNothing);
  });

  test('the class average is the cohort mean and survives a save', () {
    final card = _card(
      ids: ['MATH', 'ENG'],
      marks: [92, 84],
      kojoMarks: [70, 60],
    );
    for (final s in card.subjects) {
      expect(s.classAverage, isNotNull, reason: s.name);
    }
    // Sorted by name, so pick Mathematics out rather than trusting an index.
    final math = card.subjects.firstWhere((s) => s.subjectId == 'MATH');
    expect(math.classAverage, closeTo((math.average! + 70) / 2, 0.5));
    expect(
      SubjectResult.fromJson(math.toJson()).classAverage,
      closeTo(math.classAverage!, 0.01),
    );
  });

  test('every fixture card prints within the sheet budgets', () async {
    final cases = <String, ReportCardData>{
      'two subjects': _card(ids: ['MATH', 'ENG'], marks: [92, 45]),
      'ten subjects': _card(
        ids: tenIds,
        marks: [92, 84, 76, 68, 61, 55, 49, 43, 38, 71],
      ),
      'no marks': _card(ids: ['MATH', 'ENG', 'SCI']),
      'previous term': _card(
        ids: ['MATH', 'ENG'],
        marks: [92, 84],
        pastMarks: [70, 90],
      ),
      'long name': _card(ids: ['MATH', _longSubjectId], marks: [66, 72]),
    };
    for (final entry in cases.entries) {
      for (final t in [ReportCardTemplate.modern, ReportCardTemplate.classic]) {
        final h = await _printedHeight(entry.value, t);
        final cap = t == ReportCardTemplate.modern
            ? PdfPageFormat.a4.height
            : 1015.0;
        debugPrint('printed ${entry.key} ${t.name}: ${h.toStringAsFixed(1)}');
        expect(
          h,
          lessThanOrEqualTo(cap),
          reason: '${entry.key} · ${t.name}',
        );
      }
    }
  });

  // Sample cards for eyeballing the printed performance stats —
  // REPORT_CARD_OUT=/some/dir flutter test test/report_card_insights_test.dart
  test('export sample PDFs when REPORT_CARD_OUT is set', () async {
    final out = Platform.environment['REPORT_CARD_OUT'];
    if (out == null) return;
    final cases = <String, ReportCardData>{
      'two': _card(ids: ['MATH', 'ENG'], marks: [92, 45]),
      'trend': _card(
        ids: ['MATH', 'ENG'],
        marks: [92, 84],
        pastMarks: [70, 90],
      ),
      'ten': _card(
        ids: tenIds,
        marks: [92, 84, 76, 68, 61, 55, 49, 43, 38, 71],
      ),
    };
    for (final entry in cases.entries) {
      for (final t in [ReportCardTemplate.modern, ReportCardTemplate.classic]) {
        final bytes = await buildReportCardPdf(entry.value, t);
        File('$out/report_card_b_${entry.key}_${t.name}.pdf')
            .writeAsBytesSync(bytes);
      }
    }
  }, testOn: 'vm');
}
