/// Per-account notification settings (parity Phase 5).
///
/// The server owns these choices so a parent who turns texts off keeps them
/// off after reinstalling the app — a device-local copy would silently
/// re-enable them on the next phone. An account with no saved row gets every
/// channel on, which is the behaviour that existed before preferences.
library;

/// The four channels a notification can use. [label] and [description] are
/// shown on the settings screen; the enum name is the JSON key the API uses.
enum NotificationChannel {
  inApp('In-app', 'Alerts inside SOLVANTA'),
  push('Push', 'Banners on this device'),
  email('Email', 'Messages to your inbox'),
  sms('SMS', 'Texts to your phone');

  const NotificationChannel(this.label, this.description);

  final String label;
  final String description;
}

class NotificationPreferences {
  const NotificationPreferences({
    required this.userId,
    required this.inApp,
    required this.push,
    required this.email,
    required this.sms,
    this.kinds = const {},
    this.updatedAt = '',
  });

  /// The account these choices belong to. The API never lets a caller write
  /// another user's row; this is carried for display and round-tripping.
  final String userId;

  final bool inApp;
  final bool push;
  final bool email;
  final bool sms;

  /// Per-kind overrides, e.g. `{'feeReminder': false}`. A kind that is absent
  /// follows its channel switch; the channel is the master switch.
  final Map<String, bool> kinds;

  final String updatedAt;

  bool channelEnabled(NotificationChannel channel) => switch (channel) {
        NotificationChannel.inApp => inApp,
        NotificationChannel.push => push,
        NotificationChannel.email => email,
        NotificationChannel.sms => sms,
      };

  /// Whether a notification of [kind] may go out on [channel]. A per-kind
  /// override wins over the channel flag, so "no fee-reminder texts" can be
  /// expressed without turning texts off entirely.
  bool allows(String kind, NotificationChannel channel) =>
      channelEnabled(channel) && (kinds[kind] ?? true);

  NotificationPreferences withChannel(
    NotificationChannel channel,
    bool value,
  ) =>
      NotificationPreferences(
        userId: userId,
        inApp: channel == NotificationChannel.inApp ? value : inApp,
        push: channel == NotificationChannel.push ? value : push,
        email: channel == NotificationChannel.email ? value : email,
        sms: channel == NotificationChannel.sms ? value : sms,
        kinds: kinds,
        updatedAt: updatedAt,
      );

  factory NotificationPreferences.fromJson(Map<String, dynamic> json) {
    final raw = json['kinds'];
    return NotificationPreferences(
      userId: (json['userId'] ?? '') as String,
      // Absent booleans default to on: the API omits nothing, but a partial
      // payload from an older client must not look like "everything off".
      inApp: (json['inApp'] as bool?) ?? true,
      push: (json['push'] as bool?) ?? true,
      email: (json['email'] as bool?) ?? true,
      sms: (json['sms'] as bool?) ?? true,
      kinds: raw is Map
          ? {
              for (final e in raw.entries)
                if (e.value is bool) e.key.toString(): e.value as bool,
            }
          : const {},
      updatedAt: (json['updatedAt'] ?? '') as String,
    );
  }

  Map<String, dynamic> toJson() => {
        'userId': userId,
        'inApp': inApp,
        'push': push,
        'email': email,
        'sms': sms,
        if (kinds.isNotEmpty) 'kinds': kinds,
        if (updatedAt.isNotEmpty) 'updatedAt': updatedAt,
      };
}

/// One browser endpoint registered for web push. The endpoint itself (a
/// capability URL) is deliberately not part of this model: the server never
/// echoes it back.
class PushDevice {
  const PushDevice({
    required this.id,
    required this.platform,
    this.userAgent = '',
    this.createdAt = '',
    this.updatedAt = '',
  });

  final String id;
  final String platform;
  final String userAgent;
  final String createdAt;
  final String updatedAt;

  String get description {
    final agent = userAgent.trim();
    if (agent.isNotEmpty) return agent;
    return platform.isEmpty ? 'Web browser' : platform;
  }

  factory PushDevice.fromJson(Map<String, dynamic> json) => PushDevice(
        id: (json['id'] ?? '') as String,
        platform: (json['platform'] ?? '') as String,
        userAgent: (json['userAgent'] ?? '') as String,
        createdAt: (json['createdAt'] ?? '') as String,
        updatedAt: (json['updatedAt'] ?? '') as String,
      );
}

/// What this deployment can do about web push, and which of the caller's
/// devices are already subscribed.
class WebPushStatus {
  const WebPushStatus({
    required this.enabled,
    this.publicKey = '',
    this.subscribed = false,
    this.count = 0,
    this.devices = const [],
  });

  /// False when no VAPID key is configured: the in-app feed still works.
  final bool enabled;

  /// The browser's `applicationServerKey`; empty when [enabled] is false.
  final String publicKey;

  final bool subscribed;
  final int count;
  final List<PushDevice> devices;

  factory WebPushStatus.fromJson(Map<String, dynamic> json) => WebPushStatus(
        enabled: (json['enabled'] ?? false) as bool,
        publicKey: (json['publicKey'] ?? '') as String,
        subscribed: (json['subscribed'] ?? false) as bool,
        count: (json['count'] ?? 0) as int,
        devices: [
          for (final d in (json['subscriptions'] ?? const []) as List)
            if (d is Map) PushDevice.fromJson(d.cast<String, dynamic>()),
        ],
      );
}
