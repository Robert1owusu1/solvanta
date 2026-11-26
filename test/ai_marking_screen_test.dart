import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/features/marking/ai_marking_screen.dart';

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  testWidgets('AI marking status fits a phone when no provider is configured',
      (tester) async {
    tester.view.physicalSize = const Size(390, 844);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(const MaterialApp(home: AiMarkingScreen()));
    await tester.pumpAndSettle();

    expect(find.text('AI marking'), findsOneWidget);
    expect(find.text('Not configured'), findsOneWidget);
    expect(find.text('Spend is a school-leadership view'), findsOneWidget);
    expect(find.text('Student answers are untrusted data'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
