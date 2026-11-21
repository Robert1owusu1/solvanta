import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'analytics_models.dart';
import 'analytics_repository.dart';
import 'analytics_widgets.dart';

/// School activity feed: a read-only projection of the audit chain, not a
/// second log. Leaders and support staff only.
class ActivityFeedScreen extends StatefulWidget {
  const ActivityFeedScreen({super.key, this.repository});

  final AnalyticsRepository? repository;

  @override
  State<ActivityFeedScreen> createState() => _ActivityFeedScreenState();
}

const _categories = <(String, String, IconData)>[
  ('', 'Everything', Icons.all_inclusive),
  ('assessment', 'Assessments', Icons.quiz_outlined),
  ('attendance', 'Attendance', Icons.fact_check_outlined),
  ('fees', 'Fees', Icons.receipt_long_outlined),
  ('people', 'People & access', Icons.people_outline),
  ('structure', 'Structure', Icons.account_tree_outlined),
  ('records', 'Records', Icons.workspace_premium_outlined),
  ('scoring', 'Scoring', Icons.tune),
  ('school', 'School', Icons.school_outlined),
  ('communication', 'Communication', Icons.campaign_outlined),
  ('welfare', 'Welfare', Icons.support_agent),
  ('other', 'Other', Icons.more_horiz),
];

class _ActivityFeedScreenState extends State<ActivityFeedScreen> {
  late final AnalyticsRepository _repo =
      widget.repository ?? AnalyticsRepository();
  String _category = '';
  late Future<_FeedData> _data = _load();

  bool get _online => widget.repository != null || ApiClient.isConfigured;

  Future<_FeedData> _load() async {
    if (!_online) {
      return (
        entries: const <ActivityEntry>[],
        analytics: const <String, dynamic>{},
      );
    }
    final results = await Future.wait<Object>([
      _repo.activity(category: _category),
      _repo.activityAnalytics(category: _category),
    ]);
    return (
      entries: results[0] as List<ActivityEntry>,
      analytics: (results[1] as Map).cast<String, dynamic>(),
    );
  }

  void _reload() => setState(() => _data = _load());

  void _selectCategory(String? value) {
    setState(() {
      _category = value ?? '';
      _data = _load();
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Activity Feed',
        subtitle: 'Who changed what, across the school',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh),
            onPressed: _reload,
          ),
        ],
      ),
      body: !_online
          ? const AnalyticsServerNote(
              what: 'The activity feed',
              why:
                  'The feed reads the tamper-evident audit chain on the '
                  'server; it cannot be reconstructed on a device.',
            )
          : FutureBuilder<_FeedData>(
              future: _data,
              builder: (context, snap) {
                if (snap.connectionState != ConnectionState.done) {
                  return const Center(child: CircularProgressIndicator());
                }
                if (snap.hasError) {
                  return AnalyticsErrorNote(
                    error: snap.error,
                    onRetry: _reload,
                  );
                }
                final data = snap.data!;
                return Column(
                  children: [
                    Padding(
                      padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
                      child: DropdownButtonFormField<String>(
                        initialValue: _category,
                        isExpanded: true,
                        decoration: const InputDecoration(
                          labelText: 'Category',
                        ),
                        items: [
                          for (final c in _categories)
                            DropdownMenuItem(value: c.$1, child: Text(c.$2)),
                        ],
                        onChanged: _selectCategory,
                      ),
                    ),
                    _summary(data),
                    Expanded(
                      child: data.entries.isEmpty
                          ? const SvEmptyState(
                              icon: Icons.history_toggle_off,
                              title: 'Nothing recorded yet',
                              message:
                                  'Saves, corrections, roles and releases '
                                  'appear here as they happen.',
                            )
                          : ListView.builder(
                              padding: const EdgeInsets.only(bottom: 48),
                              itemCount: data.entries.length,
                              itemBuilder: (context, i) =>
                                  _entryTile(data.entries[i]),
                            ),
                    ),
                  ],
                );
              },
            ),
    );
  }

  Widget _summary(_FeedData data) {
    final total = (data.analytics['total'] ?? 0) as num;
    final categories = [
      for (final c in (data.analytics['categories'] as List? ?? const []))
        (c as Map).cast<String, dynamic>(),
    ];
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 10, 16, 4),
          child: Text(
            '$total event${total == 1 ? '' : 's'} in this filter',
            style: Theme.of(context).textTheme.bodySmall,
          ),
        ),
        if (categories.isNotEmpty)
          SizedBox(
            height: 36,
            child: ListView(
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.symmetric(horizontal: 12),
              children: [
                for (final c in categories.take(6))
                  Padding(
                    padding: const EdgeInsets.only(right: 6),
                    child: Chip(
                      visualDensity: VisualDensity.compact,
                      label: Text('${c['key']} ${c['count']}'),
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  }

  Widget _entryTile(ActivityEntry e) {
    final spec = _categories.firstWhere(
      (c) => c.$1 == e.category,
      orElse: () => ('other', 'Other', Icons.more_horiz),
    );
    final color = e.category == 'fees'
        ? AppColors.gold
        : e.category == 'attendance'
        ? AppColors.success
        : AppTheme.brand;
    return AnalyticsListTile(
      leading: CircleAvatar(
        radius: 16,
        backgroundColor: color.withValues(alpha: .12),
        child: Icon(spec.$3, size: 16, color: color),
      ),
      title: e.detail.isEmpty ? e.action : e.detail,
      subtitle:
          '${e.actor} · ${e.timestamp}'
          '${e.target.isEmpty ? '' : ' · ${e.target}'}',
      trailing: Text(
        e.category,
        style: Theme.of(context).textTheme.labelSmall
            ?.copyWith(color: AppColors.muted),
      ),
    );
  }
}

typedef _FeedData = ({
  List<ActivityEntry> entries,
  Map<String, dynamic> analytics,
});
