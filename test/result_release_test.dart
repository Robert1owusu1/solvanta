import 'package:flutter_test/flutter_test.dart';

import 'package:solvanta/core/models/school.dart';

void main() {
  test('result release defaults to immediate and survives a round trip', () {
    final immediate = School.fromJson({'id': 'SCH-001', 'name': 'Demo'});
    expect(immediate.resultRelease, ResultRelease.immediate);
    expect(immediate.toJson()['resultRelease'], 'immediate');
    expect(immediate.toJson()['markingMode'], 'both');

    final published = School.fromJson({
      'id': 'SCH-001',
      'name': 'Demo',
      'resultRelease': 'published',
    });
    expect(published.resultRelease, ResultRelease.published);
    expect(published.toJson()['resultRelease'], 'published');

    final copy = published.copyWith(resultRelease: ResultRelease.immediate);
    expect(copy.resultRelease, ResultRelease.immediate);
  });
}
