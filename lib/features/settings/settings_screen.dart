import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/platform/file_share.dart';
import '../auth/auth_repository.dart';
import '../../core/models/billing.dart';
import '../../core/models/capabilities.dart';
import '../../core/models/school.dart';
import '../../core/settings/app_settings.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/mfa_settings_screen.dart';
import '../help/help_screen.dart';
import '../legal/legal_screen.dart';
import '../security/security.dart';
import 'my_plan_screen.dart';

/// Appearance, feedback, data, security and accessibility preferences.
///
/// Everything here writes through [AppSettings], which persists to
/// `shared_preferences` and notifies listeners — `SolvantaApp` rebuilds the
/// theme and the text scale in response, so changes apply live.
class SettingsScreen extends StatefulWidget {
  const SettingsScreen({super.key});

  @override
  State<SettingsScreen> createState() => _SettingsScreenState();
}

class _SettingsScreenState extends State<SettingsScreen> {
  final _settings = AppSettings.instance;

  @override
  void initState() {
    super.initState();
    // Make sure persisted values are in before the first frame renders them.
    _settings.load();
  }

  Future<void> _downloadMyData() async {
    try {
      final data = await ApiClient().get('/api/me/export');
      await saveAndShareFile(
        Uint8List.fromList(utf8.encode(const JsonEncoder.withIndent('  ').convert(data))),
        'my-solvanta-data.json',
        'application/json',
      );
    } catch (_) {
      if (mounted) svSnack(context, 'Could not export your data.', error: true);
    }
  }

  Future<void> _deleteMyAccount() async {
    if (!await svConfirm(context,
        title: 'Delete your account?',
        message: 'This permanently removes your account. It cannot be undone. '
            'You will need your password to confirm.',
        confirmLabel: 'Continue',
        destructive: true)) {
      return;
    }
    if (!mounted) return;
    final pw = TextEditingController();
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Confirm with your password'),
        content: TextField(
          controller: pw,
          obscureText: true,
          autofocus: true,
          decoration: const InputDecoration(labelText: 'Password'),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.of(ctx).pop(false),
              child: const Text('Cancel')),
          FilledButton(
            style: FilledButton.styleFrom(backgroundColor: AppColors.danger),
            onPressed: () => Navigator.of(ctx).pop(true),
            child: const Text('Delete account'),
          ),
        ],
      ),
    );
    final password = pw.text;
    pw.dispose();
    if (confirmed != true || password.isEmpty) return;
    try {
      await ApiClient()
          .request('DELETE', '/api/me', body: {'password': password}, offlineQueue: false);
      await AuthRepository().logout();
      if (!mounted) return;
      Navigator.of(context).pushNamedAndRemoveUntil('/', (_) => false);
    } on ApiException catch (e) {
      if (mounted) svSnack(context, e.message, error: true);
    }
  }

  /// For an independent workspace, a badge showing the billing status: a
  /// "Testing — free access" chip, or (once live is scheduled) a warning of the
  /// coming change. Empty for normal schools.
  Widget _billingBadge() {
    if (Capabilities.currentKind != SchoolKind.independent) {
      return const SizedBox.shrink();
    }
    // Default to the testing chip; refine from the server when reachable.
    if (!ApiClient.isConfigured) {
      return _badge('Testing — free access',
          'Every feature is free while we test. Usage is counted so pricing can be set fairly.',
          AppColors.success);
    }
    return FutureBuilder<MyBilling>(
      future: ApiClient()
          .get('/api/billing/me')
          .then((r) => MyBilling.fromJson(r as Map<String, dynamic>)),
      builder: (context, snap) {
        final b = snap.data;
        if (b == null || b.isTesting) {
          return _badge('Testing — free access',
              'Every feature is free while we test. Usage is counted so pricing can be set fairly.',
              AppColors.success);
        }
        final hint = b.canManagePlan
            ? 'Manage or upgrade it from My Plan.'
            : 'Ask your workspace owner to change it.';
        if (!b.liveOn && b.liveStartDate.isNotEmpty) {
          return _badge('Paid billing starts ${b.liveStartDate}',
              'From then, ${b.plan.name} is about ${formatGhs(b.previewMonthPesewas)} / month '
              'for your ${b.peakStudents} students. $hint',
              AppColors.warning);
        }
        return _badge('${b.plan.name} · ${b.statusLabel}',
            'About ${formatGhs(b.previewMonthPesewas)} / month (or ${formatGhs(b.previewTermPesewas)} / term) '
            'for your ${b.peakStudents} students. $hint',
            AppColors.brand);
      },
    );
  }

  Widget _badge(String title, String body, Color color) => Container(
        margin: const EdgeInsets.fromLTRB(16, 12, 16, 0),
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: color.withValues(alpha: .10),
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: color.withValues(alpha: .35)),
        ),
        child: Row(children: [
          Icon(Icons.workspace_premium_outlined, color: color, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title,
                  style: TextStyle(fontWeight: FontWeight.w700, color: color)),
              Text(body, style: TextStyle(fontSize: 12, color: AppColors.body)),
            ]),
          ),
        ]),
      );

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: _settings,
      builder: (context, _) {
        final s = _settings;
        return Scaffold(
          appBar: SvScreenHeader(title: 'Settings', subtitle: 'Appearance, alerts & privacy'),
          body: ListView(
            padding: const EdgeInsets.only(top: 8, bottom: 32),
            children: [
              _billingBadge(),
              if (Capabilities.currentKind == SchoolKind.independent) ...[
                const SvSectionTitle('Plan & billing'),
                _Card(
                  child: ListTile(
                    contentPadding: EdgeInsets.zero,
                    leading: Icon(Icons.workspace_premium_outlined,
                        color: AppColors.brand),
                    title: const Text('My plan'),
                    subtitle: Text(Capabilities.currentPlanName ??
                        'See what you are on and upgrade'),
                    trailing: const Icon(Icons.chevron_right),
                    onTap: () => Navigator.of(context).push(MaterialPageRoute(
                        builder: (_) => const MyPlanScreen())),
                  ),
                ),
              ],
              // -------------------------------------------------------------
              const SvSectionTitle('Appearance'),
              _Card(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const _Label('Theme'),
                    const SizedBox(height: 10),
                    SegmentedButton<ThemeMode>(
                      segments: const [
                        ButtonSegment(
                          value: ThemeMode.light,
                          label: Text('Light'),
                          icon: Icon(Icons.light_mode_outlined),
                        ),
                        ButtonSegment(
                          value: ThemeMode.system,
                          label: Text('System'),
                          icon: Icon(Icons.settings_brightness_outlined),
                        ),
                        ButtonSegment(
                          value: ThemeMode.dark,
                          label: Text('Dark'),
                          icon: Icon(Icons.dark_mode_outlined),
                        ),
                      ],
                      selected: {s.themeMode},
                      showSelectedIcon: false,
                      onSelectionChanged: (v) {
                        svHaptic(SvHaptic.selection);
                        s.setThemeMode(v.first);
                      },
                    ),
                    const SizedBox(height: 8),
                    Text(
                      'System follows your device setting. Brand colours and '
                      'marking states stay identical in every theme.',
                      style: TextStyle(
                        fontSize: 12,
                        height: 1.4,
                        color: AppColors.muted,
                      ),
                    ),
                  ],
                ),
              ),

              // -------------------------------------------------------------
              const SvSectionTitle('Alerts & feedback'),
              _SwitchRow(
                icon: Icons.notifications_outlined,
                color: AppColors.info,
                title: 'Notifications',
                subtitle: 'Attendance, results, messages and reminders',
                value: s.notificationsEnabled,
                onChanged: s.setNotificationsEnabled,
              ),
              _SwitchRow(
                icon: Icons.vibration,
                color: AppColors.info,
                title: 'Haptic feedback',
                subtitle: 'Tick on marking, check-in and navigation',
                value: s.haptics,
                onChanged: (v) {
                  if (v) svHaptic(SvHaptic.medium);
                  s.setHaptics(v);
                },
              ),

              // -------------------------------------------------------------
              const SvSectionTitle('Data & storage'),
              _SwitchRow(
                icon: Icons.data_saver_on_outlined,
                color: AppColors.gold,
                title: 'Data saver (offline lite)',
                subtitle: 'Prefer cached data, skip shimmer and heavy fetches',
                value: s.dataSaver,
                onChanged: s.setDataSaver,
              ),

              // -------------------------------------------------------------
              const SvSectionTitle('Security'),
              _SwitchRow(
                icon: Icons.lock_outline,
                color: AppColors.brand,
                title: 'App lock',
                subtitle: kIsWeb
                    ? 'Require a PIN when the app opens'
                    : 'Require biometrics or PIN when the app opens',
                value: s.lockEnabled,
                onChanged: (v) {
                  svHaptic(SvHaptic.medium);
                  s.setLockEnabled(v);
                },
              ),
              // Browsers have no biometric API here (local_auth has no web
              // implementation), so a biometric lock would only ever offer
              // Continue. On web the PIN is the lock — say so plainly.
              if (s.lockEnabled && kIsWeb)
                _Note(
                  s.hasLockPin
                      ? 'In the browser the app unlocks with your PIN.'
                      : 'In the browser only a PIN can lock the app. Set one '
                          'below — until then anyone can tap Continue.',
                  icon: Icons.lock_outline,
                ),
              if (s.lockEnabled && !kIsWeb)
                _Card(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const _Label('Unlock method'),
                      const SizedBox(height: 10),
                      SvFilterChips(
                        options: [
                          SvFilterOption('Biometric',
                              selected: s.lockMethod == 'biometric'),
                          SvFilterOption('PIN',
                              selected: s.lockMethod == 'pin'),
                        ],
                        onSelected: (i) {
                          svHaptic(SvHaptic.selection);
                          s.setLockMethod(i == 0 ? 'biometric' : 'pin');
                        },
                        padding: EdgeInsets.zero,
                      ),
                    ],
                  ),
                ),

              // PIN set / change / remove — self-hides while lock is off.
              const LockSettingsSection(),

              // -------------------------------------------------------------
              const SvSectionTitle('Accessibility'),
              _SwitchRow(
                icon: Icons.format_size,
                color: AppColors.info,
                title: 'Larger text',
                subtitle: 'Scale all text up by about 25%',
                value: s.largeText,
                onChanged: s.setLargeText,
              ),
              _SwitchRow(
                icon: Icons.animation,
                color: AppColors.info,
                title: 'Reduce motion',
                subtitle: 'Replace entrance animations with a simple fade',
                value: s.reduceMotion,
                onChanged: s.setReduceMotion,
              ),
              const _Note(
                'Status is never shown by colour alone: every state carries an '
                'icon and a text label, and the app respects your device '
                'text size.',
              ),

              // -------------------------------------------------------------
              const SvSectionTitle('Account security'),
              _Card(
                child: ListTile(
                  contentPadding: EdgeInsets.zero,
                  leading: Icon(Icons.verified_user_outlined,
                      color: AppColors.muted),
                  title: const Text('Two-factor authentication'),
                  subtitle: const Text('An extra code at sign-in'),
                  trailing: const Icon(Icons.chevron_right),
                  onTap: () => Navigator.of(context).push(MaterialPageRoute(
                      builder: (_) => const MfaSettingsScreen())),
                ),
              ),

              if (ApiClient.isConfigured) ...[
                // -----------------------------------------------------------
                const SvSectionTitle('Your data'),
                _Card(
                  child: Column(
                    children: [
                      ListTile(
                        contentPadding: EdgeInsets.zero,
                        leading:
                            Icon(Icons.download_outlined, color: AppColors.muted),
                        title: const Text('Download my data'),
                        subtitle: const Text('A copy of your personal data (JSON)'),
                        onTap: _downloadMyData,
                      ),
                      ListTile(
                        contentPadding: EdgeInsets.zero,
                        leading: Icon(Icons.delete_forever_outlined,
                            color: AppColors.danger),
                        title: Text('Delete my account',
                            style: TextStyle(color: AppColors.danger)),
                        subtitle: const Text('Permanently erase your account'),
                        onTap: _deleteMyAccount,
                      ),
                    ],
                  ),
                ),
              ],

              // -------------------------------------------------------------
              const SvSectionTitle('Help & legal'),
              _Card(
                child: Column(
                  children: [
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading:
                          Icon(Icons.help_outline, color: AppColors.muted),
                      title: const Text('Help & support'),
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => Navigator.of(context).push(MaterialPageRoute(
                          builder: (_) => const HelpScreen())),
                    ),
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: Icon(Icons.description_outlined,
                          color: AppColors.muted),
                      title: const Text('Terms of Service'),
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => Navigator.of(context).push(MaterialPageRoute(
                          builder: (_) =>
                              const LegalScreen(doc: LegalDoc.terms))),
                    ),
                    ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: Icon(Icons.privacy_tip_outlined,
                          color: AppColors.muted),
                      title: const Text('Privacy Policy'),
                      trailing: const Icon(Icons.chevron_right),
                      onTap: () => Navigator.of(context).push(MaterialPageRoute(
                          builder: (_) =>
                              const LegalScreen(doc: LegalDoc.privacy))),
                    ),
                  ],
                ),
              ),
            ],
          ),
        );
      },
    );
  }
}

class _Card extends StatelessWidget {
  const _Card({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 5),
      child: Card(
        margin: EdgeInsets.zero,
        child: Padding(padding: const EdgeInsets.all(16), child: child),
      ),
    );
  }
}

class _Label extends StatelessWidget {
  const _Label(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    return Text(
      text,
      style: TextStyle(
        fontSize: 12.5,
        fontWeight: FontWeight.w700,
        color: AppColors.muted,
        letterSpacing: .2,
      ),
    );
  }
}

class _SwitchRow extends StatelessWidget {
  const _SwitchRow({
    required this.icon,
    required this.color,
    required this.title,
    required this.subtitle,
    required this.value,
    required this.onChanged,
  });

  final IconData icon;
  final Color color;
  final String title;
  final String subtitle;
  final bool value;
  final ValueChanged<bool> onChanged;

  @override
  Widget build(BuildContext context) {
    return _Card(
      child: Row(
        children: [
          Container(
            width: 38,
            height: 38,
            decoration: BoxDecoration(
              color: color.withValues(alpha: .12),
              borderRadius: BorderRadius.circular(12),
            ),
            child: Icon(icon, size: 20, color: color),
          ),
          const SizedBox(width: 13),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: const TextStyle(
                      fontWeight: FontWeight.w700, fontSize: 14.5),
                ),
                const SizedBox(height: 2),
                Text(
                  subtitle,
                  style:
                      TextStyle(fontSize: 11.5, height: 1.35, color: AppColors.muted),
                ),
              ],
            ),
          ),
          Semantics(
            toggled: value,
            label: '$title, ${value ? 'on' : 'off'}',
            child: Switch(
              value: value,
              onChanged: onChanged,
              activeThumbColor: AppColors.brand,
            ),
          ),
        ],
      ),
    );
  }
}

class _Note extends StatelessWidget {
  const _Note(this.text, {this.icon = Icons.accessibility_new});

  final String text;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 0),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, size: 16, color: AppColors.muted),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              text,
              style: TextStyle(fontSize: 11.5, height: 1.45, color: AppColors.muted),
            ),
          ),
        ],
      ),
    );
  }
}
