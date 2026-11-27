import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/models/capabilities.dart';
import 'package:solvanta/core/models/role.dart';
import 'package:solvanta/core/models/school.dart';
import 'package:solvanta/features/home/dashboards.dart';

/// Rooms and exam seating are school operations. The module must be visible to
/// school staff and absent from an independent teacher's workspace, matching
/// the API's `rooms` feature gate.
void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    Capabilities.currentBilling = null;
  });

  bool hasRooms(AppRole role) =>
      modulesFor(role).any((m) => m.label == 'Rooms & Seating');

  bool hasEvents(AppRole role) =>
      modulesFor(role).any((m) => m.label == 'Events & RSVPs');

  test('school staff see rooms & seating', () {
    Capabilities.currentKind = SchoolKind.school;
    expect(hasRooms(AppRole.schoolAdmin), isTrue);
    expect(hasRooms(AppRole.headteacher), isTrue);
    expect(hasRooms(AppRole.teacher), isTrue);
    expect(hasRooms(AppRole.staff), isTrue);
  });

  test('families and staff see events & RSVPs', () {
    Capabilities.currentKind = SchoolKind.school;
    expect(hasEvents(AppRole.schoolAdmin), isTrue);
    expect(hasEvents(AppRole.teacher), isTrue);
    expect(hasEvents(AppRole.staff), isTrue);
    expect(hasEvents(AppRole.parent), isTrue);
    expect(hasEvents(AppRole.student), isTrue);
  });

  test('an independent workspace does not', () {
    Capabilities.currentKind = SchoolKind.independent;
    expect(hasRooms(AppRole.schoolAdmin), isFalse);
    expect(hasRooms(AppRole.teacher), isFalse);
    expect(hasEvents(AppRole.schoolAdmin), isFalse);
    expect(hasEvents(AppRole.teacher), isFalse);
    expect(hasEvents(AppRole.parent), isFalse);
  });
}
