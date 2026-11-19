import 'dart:async';

import 'package:flutter/material.dart';

import 'core/api/api_client.dart';
import 'core/models/app_notification.dart';
import 'core/models/user.dart';
import 'core/notifications/deep_link.dart';
import 'core/notifications/notifications.dart';
import 'core/settings/app_settings.dart';
import 'core/storage/local_store.dart';
import 'core/sync/server_sync.dart';
import 'core/sync/sync.dart';
import 'core/theme/app_theme.dart';
import 'features/auth/auth_repository.dart';
import 'features/auth/login_screen.dart';
import 'features/auth/register_screen.dart';
import 'features/home/dashboards.dart';
import 'features/home/home_shell.dart';
import 'features/home/widgets/dashboard_scaffold.dart';
import 'features/security/security.dart';

class SolvantaApp extends StatefulWidget {
  const SolvantaApp({super.key});

  @override
  State<SolvantaApp> createState() => _SolvantaAppState();
}

class _SolvantaAppState extends State<SolvantaApp> with WidgetsBindingObserver {
  final _auth = AuthRepository();
  final _settings = AppSettings.instance;

  /// App-wide navigator so notification taps can deep-link into a module
  /// screen from outside the widget tree (background / cold start).
  static final GlobalKey<NavigatorState> navigatorKey =
      GlobalKey<NavigatorState>();

  /// Lets non-widget code (server write rejections) show a SnackBar.
  static final GlobalKey<ScaffoldMessengerState> messengerKey =
      GlobalKey<ScaffoldMessengerState>();

  StreamSubscription<String>? _rejections;

  /// True while a dead session is being torn down, so concurrent 401s from a
  /// screenful of requests sign out once instead of racing each other.
  bool _expiringSession = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    // A 401 on a request that carried a token means the saved session is dead
    // (expired, revoked, or its school/user is gone). Without this the app
    // keeps pulling and retrying a token the server will never accept, while
    // the operator sees stale local data. ApiClient calls this once.
    ApiClient.onSessionExpired = _onSessionExpired;
    // Fire-and-forget: defaults render first, then persisted preferences
    // arrive and the ListenableBuilder below rebuilds with them.
    _settings.load();
    // Charts and exports grade with the school's own scheme; load it early.
    LocalStore().loadGradingConfig().ignore();
    // The bearer token is persisted at login, but `ApiClient.sharedToken` is
    // a plain static that dies with the process — republish it before
    // ConnectivityMonitor can start, because it flushes a non-empty outbox on
    // startup and replayed writes would otherwise go out with no Authorization
    // header and 401 on the very first attempt. Failure-silent like the rest
    // of startup: a missing plugin (tests, web, desktop) can't break launch.
    _restoreApiToken()
        .whenComplete(ConnectivityMonitor.instance.start)
        .whenComplete(_startServerSync)
        .ignore();
    // A write the server refused (validation, permissions) would otherwise
    // vanish silently at the next pull; say so while the user is still here.
    _rejections = ServerSync.instance.rejections.listen((message) {
      messengerKey.currentState?.showSnackBar(SnackBar(
        content: Text('The school server didn\'t accept that change: $message'),
      ));
    });
    NotificationService.instance.init();
    NotificationService.instance.configureOnNotificationOpened(_onNotificationOpened);
  }

  /// Refreshes from the backend (when one is configured and a session was
  /// restored), then keeps refreshing in the background.
  Future<void> _startServerSync() async {
    if (!ServerSync.instance.enabled) return;
    ServerSync.instance.start();
    await ServerSync.instance.pull();
  }

  /// Re-publish the persisted backend token into `ApiClient.sharedToken`.
  ///
  /// No-op when there is no stored token (signed out, or an install that
  /// predates token persistence) — those callers simply stay unauthenticated
  /// until the next real login, which stores one.
  Future<void> _restoreApiToken() async {
    try {
      final token = await LocalStore().getApiToken();
      if (token != null && token.isNotEmpty) {
        ApiClient.sharedToken = token;
      }
    } catch (e) {
      debugPrint('[App] API token restore failed: $e');
    }
  }

  /// Ends a session the server no longer honours and returns to sign-in.
  ///
  /// `ApiClient` has already dropped the bearer token and latched the expiry,
  /// so this cannot loop on the same dead session. Signing out clears the
  /// persisted token and (in API mode) the school's cached data, then the
  /// navigation stack is replaced so Back cannot return to a signed-in screen.
  Future<void> _onSessionExpired() async {
    if (_expiringSession) return;
    _expiringSession = true;
    try {
      await _auth.logout();
    } catch (e) {
      // A missing plugin (tests/web) must not block the return to sign-in.
      debugPrint('[App] session expiry sign-out failed: $e');
    } finally {
      _expiringSession = false;
    }
    if (!mounted) return;
    navigatorKey.currentState?.pushNamedAndRemoveUntil('/login', (_) => false);
    messengerKey.currentState?.showSnackBar(
      const SnackBar(content: Text('Your session expired. Please sign in again.')),
    );
  }

  /// Route a tapped notification payload to its destination in-app.
  ///
  /// Payloads are notification ids (`NOTIF-*`). The kind of the tapped
  /// notification is resolved to the module the current user should land on
  /// (role-aware), and that module's own screen builder is pushed — one
  /// registry, no second router to keep in sync. Silently no-ops when the
  /// session isn't ready (app cold-starting, no logged-in user yet), which
  /// is the safe behaviour while the Inbox stays the catch-all.
  void _onNotificationOpened(String? payload) {
    if (payload == null || payload.isEmpty) return;
    _routeNotification(payload).ignore(); // fire-and-forget
  }

  Future<void> _routeNotification(String payload) async {
    final navigator = navigatorKey.currentState;
    if (navigator == null || !navigator.mounted) return;

    final user = await _auth.currentUser();
    if (user == null) return;

    AppNotification? tapped;
    for (final n in await LocalStore().loadNotifications()) {
      if (n.id == payload) {
        tapped = n;
        break;
      }
    }
    if (tapped == null) return;

    final label = notificationDestination(tapped.kind, user.role);
    Module? module;
    if (label != null) {
      for (final m in modulesFor(user.role)) {
        if (m.label == label) {
          module = m;
          break;
        }
      }
    }
    if (module?.builder == null || !navigator.mounted) return;

    await navigator.push(MaterialPageRoute(builder: module!.builder!));
    if (context.mounted) setState(() {}); // refresh the Inbox badge etc.
  }

  @override
  void dispose() {
    _rejections?.cancel();
    if (ApiClient.onSessionExpired == _onSessionExpired) {
      ApiClient.onSessionExpired = null;
    }
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // Coming back to the app: pick up what other devices changed meanwhile.
    if (state == AppLifecycleState.resumed) ServerSync.instance.pull().ignore();
  }

  @override
  void didChangePlatformBrightness() {
    // Only matters in ThemeMode.system, where the resolved palette changes
    // with the OS even though no preference was written.
    if (_settings.themeMode == ThemeMode.system && mounted) setState(() {});
  }

  late final Map<String, WidgetBuilder> _routes = {
    '/': (_) => _SessionGate(auth: _auth),
    '/login': (_) => const LoginScreen(),
    '/register': (_) => const RegisterScreen(),
    '/home': (_) => const HomeShellPage(),
  };

  @override
  Widget build(BuildContext context) {
    // The palette globals are read by every `AppColors.*` call site during
    // descendant builds, so resolve brightness before returning the subtree.
    return ListenableBuilder(
      listenable: _settings,
      builder: (context, _) {
        final settings = _settings;
        final brightness = settings.resolveBrightness();
        if (brightness != AppColors.brightness) {
          AppColors.setBrightness(brightness);
          // `AppColors.*` are plain getters, so screens already open (the
          // home page under Settings) don't depend on the theme and would
          // keep the old palette. Rebuild everything once after the switch.
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted) (context as Element).visitChildren(_rebuildAll);
          });
        }
        return MaterialApp(
          title: 'SOLVANTA',
          debugShowCheckedModeBanner: false,
          navigatorKey: navigatorKey,
          scaffoldMessengerKey: messengerKey,
          theme: AppTheme.light(),
          darkTheme: AppTheme.dark(),
          themeMode: settings.themeMode,
          // Accessibility: honour the app-wide larger-text switch above
          // everything else without capping the user's OS text size.
          //
          // The app-lock cover sits *inside* the scaled MediaQuery (not
          // outside it) so the lock screen honours Larger text as well —
          // the gate is a builder-level overlay, below MaterialApp, so it
          // still sees theme, localisations and a ScaffoldMessenger.
          builder: (context, child) {
            final base = child ?? const SizedBox.shrink();
            if (!settings.largeText) return AppLockGate(child: base);
            final mq = MediaQuery.of(context);
            return MediaQuery(
              data: mq.copyWith(
                textScaler: TextScaler.linear(
                  (mq.textScaler.scale(1) * 1.25).clamp(1.0, 2.2),
                ),
              ),
              child: AppLockGate(child: base),
            );
          },
          initialRoute: '/',
          routes: _routes,
          // On the web the address may name a module (`/#/take-attendance`
          // after a refresh or from a bookmark). That is not a route: open
          // the app as usual and let the dashboard open the module.
          onGenerateInitialRoutes: (name) {
            final known = _routes[name];
            if (known == null && name.length > 1) {
              pendingModuleSlug = name.substring(1).split('?').first;
            }
            return [
              MaterialPageRoute<void>(settings: const RouteSettings(name: '/'), builder: _routes['/']!),
              if (known != null && name != '/')
                MaterialPageRoute<void>(settings: RouteSettings(name: name), builder: known),
            ];
          },
        );
      },
    );
  }
}

class _SessionGate extends StatefulWidget {
  const _SessionGate({required this.auth});

  final AuthRepository auth;

  @override
  State<_SessionGate> createState() => _SessionGateState();
}

class _SessionGateState extends State<_SessionGate> {
  /// Resolved once per gate, so a rebuild can't restart the session lookup.
  late final Future<User?> _user = widget.auth.currentUser();

  @override
  Widget build(BuildContext context) {
    return FutureBuilder<User?>(
      future: _user,
      builder: (context, snap) {
        if (snap.connectionState != ConnectionState.done) {
          return Scaffold(
            body: Center(
              child: CircularProgressIndicator(
                color: AppColors.brand,
                strokeWidth: 2.5,
              ),
            ),
          );
        }
        if (snap.data != null) {
          return const HomeShellPage();
        }
        return const LoginScreen();
      },
    );
  }
}

void _rebuildAll(Element element) {
  element.markNeedsBuild();
  element.visitChildren(_rebuildAll);
}
