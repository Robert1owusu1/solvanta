// Screenshot harness for the report-card live preview: pumps
// [ReportCardScreen] at a small-laptop window and at phone width, steps
// through all three templates, and writes one PNG per size+template.
//
//   REPORT_CARD_PREVIEW_OUT=<dir> flutter test test/report_card_preview_capture_test.dart
//
// Without the env var it still runs as a smoke test (no files written).
// Real fonts (Roboto + Material icons from the Flutter SDK) are loaded so
// the captures show real glyphs instead of the test font's solid blocks.
import 'dart:io';
import 'dart:ui' show ImageByteFormat;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:solvanta/core/theme/app_theme.dart';
import 'package:solvanta/features/auth/auth_repository.dart';
import 'package:solvanta/features/reports/report_card_pdf.dart';
import 'package:solvanta/features/reports/report_card_screen.dart';

const _sizes = <String, Size>{
  'wide_1366x768': Size(1366, 768),
  'phone_390x844': Size(390, 844),
};

Future<void> _settle(WidgetTester tester, [int n = 10]) async {
  for (var i = 0; i < n; i++) {
    await tester.runAsync(
      () => Future<void>.delayed(const Duration(milliseconds: 40)),
    );
    await tester.pump(const Duration(milliseconds: 100));
  }
}

/// Load a font file from the Flutter SDK's material_fonts cache under
/// [name]. Fail-soft: without it the captures still render (blocky).
Future<void> _addFont(String path, String name) async {
  final file = File(path);
  if (!file.existsSync()) return;
  final bytes = file.readAsBytesSync();
  final loader = FontLoader(name)
    ..addFont(
      Future.value(
        ByteData.view(bytes.buffer, bytes.offsetInBytes, bytes.length),
      ),
    );
  await loader.load();
}

/// flutter_tester ships only the blocky test font — load the SDK's Roboto
/// (the app's default text) and the Material icon font so screenshots show
/// real text and icons.
Future<void> _loadRealFonts() async {
  try {
    final engineDir = File(Platform.resolvedExecutable).parent;
    final fonts =
        '${engineDir.parent.parent.path}${Platform.pathSeparator}material_fonts';
    await _addFont('$fonts${Platform.pathSeparator}roboto-regular.ttf', 'Roboto');
    // Aliased over the engine's fallback name so any style that never asks
    // for Roboto by name still lands on real glyphs.
    await _addFont('$fonts${Platform.pathSeparator}roboto-regular.ttf', 'Ahem');
    await _addFont(
      '$fonts${Platform.pathSeparator}materialicons-regular.otf',
      'MaterialIcons',
    );
  } catch (_) {
    // Keep going — the capture itself must not fail on font discovery.
  }
}

/// The app sets button/chip text styles explicitly (family null → the test
/// engine's blocky default). Re-point every style family at Roboto so all
/// labels render real glyphs.
ThemeData _realFonts(ThemeData base) {
  const family = TextStyle(fontFamily: 'Roboto');
  return base.copyWith(
    textTheme: base.textTheme.apply(fontFamily: 'Roboto'),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(textStyle: family),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(textStyle: family),
    ),
    elevatedButtonTheme: ElevatedButtonThemeData(
      style: ElevatedButton.styleFrom(textStyle: family),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(textStyle: family),
    ),
    chipTheme: base.chipTheme.copyWith(
      labelStyle: (base.chipTheme.labelStyle ?? const TextStyle())
          .copyWith(fontFamily: 'Roboto', color: Colors.black87),
    ),
    dropdownMenuTheme: DropdownMenuThemeData(textStyle: family),
    popupMenuTheme: PopupMenuThemeData(
      textStyle: (base.popupMenuTheme.textStyle ?? const TextStyle())
          .copyWith(fontFamily: 'Roboto'),
    ),
    // Pushed routes (the zoom view) sit outside the home-level font
    // wrapper, so the AppBar title needs the family here too.
    appBarTheme: base.appBarTheme.copyWith(
      titleTextStyle:
          (base.appBarTheme.titleTextStyle ?? const TextStyle())
              .copyWith(fontFamily: 'Roboto'),
    ),
  );
}

Future<void> _capture(WidgetTester tester, GlobalKey key, String path) async {
  // toImage resolves on a real engine future — it must run outside the
  // test's fake-async zone or it never completes.
  final png = await tester.runAsync(() async {
    final boundary = tester.renderObject<RenderRepaintBoundary>(find.byKey(key));
    final image = await boundary.toImage(pixelRatio: 2);
    final data = await image.toByteData(format: ImageByteFormat.png);
    return data!.buffer.asUint8List();
  });
  File(path).writeAsBytesSync(png!);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUp(() => SharedPreferences.setMockInitialValues({}));

  testWidgets('report-card preview captures at laptop and phone sizes', (
    tester,
  ) async {
    final out = Platform.environment['REPORT_CARD_PREVIEW_OUT'];
    await tester.runAsync(
      () => AuthRepository().login(email: 'head@school.gh', password: 'head123'),
    );
    await _loadRealFonts();

    for (final entry in _sizes.entries) {
      tester.view.physicalSize = entry.value;
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);

      final key = GlobalKey();
      await tester.pumpWidget(
        // Outside MaterialApp so captures include pushed routes (zoom view).
        RepaintBoundary(
          key: key,
          child: MaterialApp(
            debugShowCheckedModeBanner: false,
            theme: _realFonts(AppTheme.light()),
            home: DefaultTextStyle(
              style: const TextStyle(
                fontFamily: 'Roboto',
                color: Colors.black87,
              ),
              child: const ReportCardScreen(),
            ),
          ),
        ),
      );
      await _settle(tester);
      expect(find.byType(ReportCardScreen), findsOneWidget);

      for (final t in ReportCardTemplate.values) {
        if (t != ReportCardTemplate.classic) {
          final chip = find.text(t.label);
          // Defensive: the chips now wrap, but if a label ever lands past
          // the viewport edge, scroll it into view before tapping.
          if (tester.getCenter(chip).dx > entry.value.width - 8) {
            await tester.drag(find.byType(ChoiceChip).last, const Offset(-160, 0));
            await tester.pumpAndSettle();
          }
          await tester.tap(chip);
          await tester.pumpAndSettle();
        }
        expect(find.text(t.label), findsWidgets);
        if (out != null) {
          await _capture(tester, key, '$out/${entry.key}_${t.name}.png');
        }
      }

      // Fullscreen zoom: the toolbar button opens the pinch-zoom view and
      // close returns to the fitted page.
      await tester.tap(find.byTooltip('Open fullscreen preview'));
      await tester.pumpAndSettle();
      expect(find.byType(InteractiveViewer), findsOneWidget, reason: entry.key);
      expect(
        find.text('Live preview · ${ReportCardTemplate.transcript.label}'),
        findsOneWidget,
      );
      if (out != null) {
        await _capture(tester, key, '$out/${entry.key}_zoom.png');
      }
      await tester.tap(find.byTooltip('Close preview'));
      await tester.pumpAndSettle();
      expect(find.byType(InteractiveViewer), findsNothing);

      // Tapping the preview itself opens the same zoom view.
      await tester.tap(find.byKey(const ValueKey('report-preview-tap')));
      await tester.pumpAndSettle();
      expect(find.byType(InteractiveViewer), findsOneWidget);
      await tester.tap(find.byTooltip('Close preview'));
      await tester.pumpAndSettle();
      expect(find.byType(InteractiveViewer), findsNothing);
    }
  });
}
