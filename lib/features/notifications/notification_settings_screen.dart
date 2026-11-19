import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/notification_preferences.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'notification_settings_repository.dart';

/// Notification settings for the signed-in account: which channels reach you,
/// and which browsers are registered for push. Kept on the server so the
/// choice survives a reinstall — the same reason a device-local copy is not
/// used for this.
class NotificationSettingsScreen extends StatefulWidget {
  const NotificationSettingsScreen({super.key, this.client});

  /// For tests; the app's own client otherwise.
  final ApiClient? client;

  @override
  State<NotificationSettingsScreen> createState() =>
      _NotificationSettingsScreenState();
}

class _NotificationSettingsScreenState
    extends State<NotificationSettingsScreen> {
  late final NotificationSettingsRepository _repo = NotificationSettingsRepository(
    client: widget.client,
  );

  NotificationPreferences? _prefs;
  WebPushStatus? _status;
  Object? _error;
  bool _loading = true;
  bool _busy = false;

  bool get _online => widget.client != null || ApiClient.isConfigured;

  @override
  void initState() {
    super.initState();
    if (_online) _load();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final results = await Future.wait<Object>([
        _repo.preferences(),
        _repo.pushStatus(),
      ]);
      if (!mounted) return;
      setState(() {
        _prefs = results[0] as NotificationPreferences;
        _status = results[1] as WebPushStatus;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e;
        _loading = false;
      });
    }
  }

  Future<void> _toggle(NotificationChannel channel, bool value) async {
    final prefs = _prefs;
    if (prefs == null || _busy) return;
    final next = prefs.withChannel(channel, value);
    setState(() {
      // Optimistic: the switch must respond instantly; a failed save is
      // rolled back below with an explanation.
      _prefs = next;
      _busy = true;
    });
    try {
      final saved = await _repo.save(next);
      if (mounted) setState(() => _prefs = saved);
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() => _prefs = prefs);
      svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _removeDevice(PushDevice device) async {
    final ok = await svConfirm(
      context,
      title: 'Remove this device?',
      message: 'It will stop receiving push notifications. You can register a '
          'browser again at any time.',
      confirmLabel: 'Remove',
      destructive: true,
    );
    if (!ok || !mounted) return;
    setState(() => _busy = true);
    try {
      await _repo.unsubscribe(device.id);
      await _load();
      if (mounted) svSnack(context, 'Device removed');
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Notification Settings',
        subtitle: 'Channels and devices for your account',
        actions: [
          if (_online)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _busy ? null : _load,
            ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Notification settings need the school server',
              message: 'Your channel choices are stored with your account so '
                  'they follow you to a new device, which needs a connection.',
            )
          : _loading
              ? const Center(child: CircularProgressIndicator())
              : _error != null
                  ? SvErrorState(
                      message: _error is ApiException
                          ? (_error as ApiException).message
                          : 'Could not load your notification settings.',
                      onRetry: _load,
                    )
                  : _body(),
    );
  }

  Widget _body() {
    final prefs = _prefs!;
    final status = _status!;
    return ListView(
      padding: const EdgeInsets.only(bottom: 48),
      children: [
        const SvSectionTitle('Channels'),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16),
          child: Text(
            'Turn a channel off to stop every notification on it. A school-wide '
            'announcement still appears in the app so nobody misses an emergency.',
            style: TextStyle(color: AppColors.muted, fontSize: 12.5, height: 1.4),
          ),
        ),
        for (final channel in NotificationChannel.values)
          SwitchListTile(
            value: prefs.channelEnabled(channel),
            onChanged: _busy ? null : (v) => _toggle(channel, v),
            secondary: Icon(_channelIcon(channel), color: AppColors.brand),
            title: Text(channel.label),
            subtitle: Text(channel.description),
          ),
        const Divider(height: 24),
        SvSectionTitle(
          'Devices',
          trailing: Text(
            '${status.count}',
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
        ),
        if (!status.enabled)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
            child: Text(
              'Push delivery is not configured on this server, so devices '
              'cannot be registered here. In-app notifications still arrive.',
              style: TextStyle(color: AppColors.muted, fontSize: 12.5, height: 1.4),
            ),
          )
        else if (status.devices.isEmpty)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
            child: Text(
              'No browser is registered for push yet. Open SOLVANTA in the web '
              'app and allow notifications to add this device.',
              style: TextStyle(color: AppColors.muted, fontSize: 12.5, height: 1.4),
            ),
          )
        else
          for (final device in status.devices)
            ListTile(
              leading: Icon(
                device.platform == 'web'
                    ? Icons.public
                    : Icons.phone_android,
                color: AppColors.brand,
              ),
              title: Text(device.description, maxLines: 2, overflow: TextOverflow.ellipsis),
              subtitle: Text(
                [
                  if (device.platform.isNotEmpty) device.platform,
                  if (device.updatedAt.isNotEmpty) 'updated ${device.updatedAt}',
                ].join(' · '),
              ),
              trailing: IconButton(
                tooltip: 'Remove device',
                icon: const Icon(Icons.delete_outline),
                color: AppColors.danger,
                onPressed: _busy ? null : () => _removeDevice(device),
              ),
            ),
        if (kDebugMode && status.enabled && status.publicKey.isNotEmpty)
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 0),
            child: Text(
              'Web push is enabled on this server.',
              style: TextStyle(color: AppColors.muted, fontSize: 11),
            ),
          ),
      ],
    );
  }

  IconData _channelIcon(NotificationChannel channel) => switch (channel) {
        NotificationChannel.inApp => Icons.notifications_active_outlined,
        NotificationChannel.push => Icons.phone_iphone,
        NotificationChannel.email => Icons.mail_outline,
        NotificationChannel.sms => Icons.sms_outlined,
      };
}
