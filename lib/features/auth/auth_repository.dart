import '../../core/api/api_client.dart';
import '../../core/api/remote_data_source.dart';
import '../../core/models/capabilities.dart';
import '../../core/models/role.dart';
import '../../core/models/school.dart';
import '../../core/models/user.dart';
import '../../core/security/secret_hash.dart';
import '../../core/storage/local_store.dart';
import '../../core/sync/sync_queue.dart';
import '../../core/sync/server_sync.dart';

/// Authenticates against the local seed store by default. When an API endpoint
/// is configured (`--dart-define=SOLVANTA_API=<url>` or `SOLVANTA_API_URL`),
/// `login` authenticates against the live backend instead; the returned user is
/// then mirrored into the local store so the rest of the app (dashboards,
/// repositories) keeps working with the app's usual offline data flow.
class AuthRepository {
  AuthRepository({LocalStore? store, RemoteDataSource? remote})
      : _store = store ?? LocalStore(),
        _remote = remote ??
            (ApiClient.isConfigured ? RemoteDataSource() : null);

  final LocalStore _store;
  final RemoteDataSource? _remote;

  bool get remoteEnabled => _remote != null;

  Future<User?> login({
    required String email,
    required String password,
    Future<String?> Function()? requestMfaCode,
  }) async {
    final remote = _remote;
    if (remote != null) {
      final attempt = await remote.login(email: email, password: password);
      final String token;
      final User remoteUser;
      if (attempt.mfaToken.isNotEmpty) {
        // Two-factor is on: ask the UI for the one-time code and verify it.
        final code = await requestMfaCode?.call();
        if (code == null || code.trim().isEmpty) return null;
        final verified = await remote.verifyMfa(attempt.mfaToken, code.trim());
        token = verified.token;
        remoteUser = verified.user;
      } else {
        token = attempt.token;
        remoteUser = attempt.user!;
      }
      final res = (token: token, user: remoteUser);

      // This device may still hold someone else's school data (the app was
      // closed without signing out): it goes before this account's arrives.
      final owner = await _store.dataOwner();
      if (owner != null && owner != remoteUser.id) {
        await _store.clearSchoolData();
      }
      await _store.setDataOwner(remoteUser.id);

      final users = await _store.loadUsers();
      User? existing;
      for (final u in users) {
        if (u.id == remoteUser.id) existing = u;
      }
      // The API never returns plaintext passwords, so keep the local one for
      // offline logins; mirror every other attribute from the server.
      final user = User(
        id: remoteUser.id,
        name: remoteUser.name,
        email: remoteUser.email,
        phone: remoteUser.phone,
        password: existing?.password ?? '',
        role: remoteUser.role,
        schoolId: remoteUser.schoolId,
        classId: remoteUser.classId,
        studentIds: remoteUser.studentIds,
      );
      final merged = [...users.where((u) => u.id != user.id), user];
      await _store.saveUsers(merged);
      await _store.setSessionUser(user.id);
      // Persist the bearer token too. `remote.login` already published it to
      // `ApiClient.sharedToken`, but that static dies with the process while
      // the session id above does not. Persisting only the session is what
      // made a cold start silently unauthenticated: signed in, 401 on every
      // write, and offline-first fallbacks hiding it behind local data.
      await _store.setApiToken(res.token);
      // Fill the device with this account's data before the dashboard opens
      // (bounded, so a slow network still lets the user in on local data).
      ServerSync.instance.start();
      await ServerSync.instance
          .pull()
          .timeout(const Duration(seconds: 15), onTimeout: () => false);
      return user;
    }

    final users = await _store.loadUsers();
    for (final u in users) {
      if (u.email.toLowerCase() == email.trim().toLowerCase() &&
          // The stored copy is a hash; verifySecret still accepts a legacy
          // plain value so an install that predates hashing can sign in, and
          // LocalStore.loadUsers rewrites it hashed on that first read.
          verifySecret(password, u.password)) {
        await _store.setSessionUser(u.id);
        return u;
      }
    }
    return null;
  }

  Future<User?> register({
    required String name,
    required String email,
    required String phone,
    required String password,
    required AppRole role,
    bool independent = false,
    bool acceptDataProtection = false,
  }) async {
    // An independent teacher gets their own isolated workspace — never the
    // default school (the old hardcoded SCH-001, a data-isolation bug).
    if (independent) {
      return _registerIndependent(
        name: name,
        email: email,
        phone: phone,
        password: password,
        acceptDataProtection: acceptDataProtection,
      );
    }

    final users = await _store.loadUsers();
    final exists = users.any((u) =>
        u.email.toLowerCase() == email.trim().toLowerCase());
    if (exists) return null;

    // `length + 1` alone collides once any account has been removed or ids
    // were assigned elsewhere; take the first number nobody holds yet.
    final taken = users.map((u) => u.id).toSet();
    var n = users.length + 1;
    while (taken.contains('USR-$n')) {
      n++;
    }
    final user = User(
      id: 'USR-$n',
      name: name.trim(),
      email: email.trim(),
      phone: phone.trim(),
      password: hashSecret(password), // Store hashed from the start
      role: role,
      schoolId: 'SCH-001',
    );
    users.add(user);
    await _store.saveUsers(users);
    await _store.setSessionUser(user.id);
    return user;
  }

  Future<User?> _registerIndependent({
    required String name,
    required String email,
    required String phone,
    required String password,
    required bool acceptDataProtection,
  }) async {
    if (!acceptDataProtection) return null;
    final remote = _remote;
    if (remote != null) {
      // The server creates the workspace tenant and signs the teacher in.
      final res = await remote.registerIndependent(
        name: name, email: email, phone: phone, password: password);
      final u = res.user;
      await _store.clearSchoolData();
      await _store.setDataOwner(u.id);
      await _store.saveUsers([u]);
      await _store.setSessionUser(u.id);
      await _store.setApiToken(res.token);
      ServerSync.instance.start();
      await ServerSync.instance
          .pull()
          .timeout(const Duration(seconds: 15), onTimeout: () => false);
      return u;
    }

    // Offline: a private workspace that is this teacher's alone.
    final users = await _store.loadUsers();
    if (users.any((u) => u.email.toLowerCase() == email.trim().toLowerCase())) {
      return null;
    }
    final workspaceId = 'WS-${DateTime.now().millisecondsSinceEpoch}';
    final userId = 'USR-${DateTime.now().millisecondsSinceEpoch}';
    final user = User(
      id: userId,
      name: name.trim(),
      email: email.trim(),
      phone: phone.trim(),
      password: hashSecret(password),
      // Owner of their own workspace: schoolAdmin rights inside it.
      role: AppRole.schoolAdmin,
      schoolId: workspaceId,
    );
    await _store.saveUsers([...users, user]);
    final now = DateTime.now().toIso8601String();
    await _store.saveSchool(School(
      id: workspaceId,
      name: '${name.trim()}’s workspace',
      kind: SchoolKind.independent,
      ownerUserId: userId,
      dataProtectionAcceptedAt: now,
    ));
    await _store.setSessionUser(user.id);
    return user;
  }

  Future<User?> currentUser() async {
    final id = await _store.getSessionUserId();
    if (id == null) return null;
    final users = await _store.loadUsers();
    for (final u in users) {
      if (u.id == id) return u;
    }
    return null;
  }

  /// Changes made on this device that haven't reached the school server yet
  /// — tries to send them first. Signing out would lose what remains.
  Future<int> unsentChanges() async {
    if (_remote == null) return 0;
    try {
      await SyncQueue.instance
          .flush(ignoreBackoff: true)
          .timeout(const Duration(seconds: 10));
    } catch (_) {
      // Offline or slow: count what is still waiting.
    }
    return (await SyncQueue.instance.pending()).length;
  }

  Future<void> logout() async {
    ServerSync.instance.stop();
    final remote = _remote;
    if (remote != null) {
      try {
        await remote.logout();
      } on ApiException {
        // Best-effort server-side revocation; the session must still end
        // locally even if the token was already invalid.
      }
    }
    await _store.clearSession();
    // Never carry the previous account's plan into the next session.
    Capabilities.applyBilling(null);
    // Drop the bearer token with the session, otherwise the next account that
    // signs in on this device starts out presenting the previous one's token
    // (401, then a silent local-only write until a fresh login replaces it).
    await _store.setApiToken(null);
    // With a school server, the server holds the school's data: none of it
    // stays on a device someone has signed out of. (Offline-only, the device
    // is the only copy, so nothing is removed.)
    if (_remote != null) await _store.clearSchoolData();
  }
}