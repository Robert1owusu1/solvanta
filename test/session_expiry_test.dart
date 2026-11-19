import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'package:solvanta/core/api/api_client.dart';

/// A dead bearer token used to fail silently: every read logged 401, the app
/// kept the "signed in" session and retried forever, and the operator saw
/// stale local data with no way back to the sign-in form.
///
/// The client now reports the expiry once, drops the token, and the app signs
/// out. These tests pin the rules that keep that from misfiring: credential
/// checks (`/auth/*`, wrong-password responses) and clients built before a
/// re-login must not end a live session.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  setUpAll(() => SharedPreferences.setMockInitialValues({}));

  late int status;
  late int expired;

  ApiClient newClient() => ApiClient(
    baseUrl: 'http://solvanta.test',
    client: MockClient((request) async {
      return http.Response(
        status == 401 ? '{"error":"Invalid or expired token"}' : '{}',
        status,
        headers: {'content-type': 'application/json'},
      );
    }),
  );

  Matcher throwsStatus(int code) => throwsA(
    isA<ApiException>().having((e) => e.statusCode, 'statusCode', code),
  );

  setUp(() {
    ApiClient.resetSessionExpiryForTests();
    status = 401;
    expired = 0;
    ApiClient.onSessionExpired = () async => expired++;
  });

  tearDown(ApiClient.resetSessionExpiryForTests);

  test('a 401 on a token-bearing request ends the session once', () async {
    final client = newClient()..token = 'dead';

    await expectLater(client.get('/api/records/students'), throwsStatus(401));

    expect(expired, 1, reason: 'the app must be told to sign out');
    expect(client.token, isNull, reason: 'the dead token must be dropped');
    expect(
      ApiClient.sharedToken,
      isNull,
      reason: 'no other client may keep presenting it',
    );
  });

  test('a request without a token never expires the session', () async {
    final client = newClient();

    await expectLater(client.get('/api/schools'), throwsStatus(401));

    expect(
      expired,
      0,
      reason: 'signed-out reads are the caller\'s problem, not an expiry',
    );
  });

  test(
    'a fresh login clears the latch so a later expiry still signs out',
    () async {
      final client = newClient()..token = 'dead';
      await expectLater(client.get('/api/records/students'), throwsStatus(401));
      expect(expired, 1);

      client.token = 'fresh'; // what RemoteDataSource.login does
      await expectLater(client.get('/api/records/students'), throwsStatus(401));

      expect(expired, 2, reason: 'the second dead session must sign out too');
    },
  );

  test('concurrent 401s report one expiry, not one per request', () async {
    final client = newClient()..token = 'dead';

    final results = await Future.wait([
      client
          .get('/api/records/a')
          .then<Object?>((_) => null, onError: (Object e) => e),
      client
          .get('/api/records/b')
          .then<Object?>((_) => null, onError: (Object e) => e),
      client
          .get('/api/records/c')
          .then<Object?>((_) => null, onError: (Object e) => e),
    ]);

    expect(results, everyElement(isA<ApiException>()));
    expect(expired, 1, reason: 'a screenful of 401s must not sign out thrice');
  });

  group('credential checks keep the session', () {
    final cases = <(String, String)>[
      ('POST', '/auth/login'),
      ('POST', '/auth/mfa/verify'),
      ('POST', '/auth/logout'),
      ('DELETE', '/api/me'),
      ('PATCH', '/api/users/USR-001/password'),
    ];

    for (final (method, path) in cases) {
      test(
        '$method $path answers 401 for a wrong password, not a dead token',
        () async {
          final client = newClient()..token = 'live';

          await expectLater(
            client.request(method, path, offlineQueue: false),
            throwsStatus(401),
          );

          expect(expired, 0);
          expect(
            client.token,
            'live',
            reason: 'the session is still valid; only the password was wrong',
          );
          expect(ApiClient.sharedToken, 'live');
        },
      );
    }
  });

  test(
    'a client holding a pre-login token cannot end the new session',
    () async {
      // An older screen's client survived the re-login still presenting the old
      // token; its 401 must not sign out the account that just signed in.
      final stale = newClient()..token = 'old';
      newClient().token = 'fresh';

      await expectLater(stale.get('/api/records/students'), throwsStatus(401));

      expect(expired, 0);
      expect(ApiClient.sharedToken, 'fresh');
    },
  );
}
