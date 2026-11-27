import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'analytics_models.dart';

/// Shared pieces for the Phase 4 analytics screens.

class AnalyticsServerNote extends StatelessWidget {
  const AnalyticsServerNote({super.key, required this.what, required this.why});

  final String what;
  final String why;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          const Icon(Icons.cloud_off, size: 40),
          const SizedBox(height: 12),
          Text(
            '$what needs the school server',
            textAlign: TextAlign.center,
            style: const TextStyle(fontWeight: FontWeight.w700),
          ),
          const SizedBox(height: 6),
          Text(why, textAlign: TextAlign.center),
        ],
      ),
    ),
  );
}

class AnalyticsErrorNote extends StatelessWidget {
  const AnalyticsErrorNote({
    super.key,
    required this.error,
    required this.onRetry,
  });

  final Object? error;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          const Icon(Icons.error_outline, size: 40),
          const SizedBox(height: 12),
          Text(
            error is ApiException
                ? (error as ApiException).message
                : 'Could not load this screen.',
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: 12),
          FilledButton.tonal(
            onPressed: onRetry,
            child: const Text('Try again'),
          ),
        ],
      ),
    ),
  );
}

/// One figure tile. [value] is pre-formatted by the server-facing model.
class AnalyticsStat extends StatelessWidget {
  const AnalyticsStat({
    super.key,
    required this.label,
    required this.value,
    this.caption,
    this.emphasis = false,
  });

  final String label;
  final String value;
  final String? caption;
  final bool emphasis;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Container(
      padding: const EdgeInsets.all(12),
      decoration: BoxDecoration(
        color: emphasis
            ? AppTheme.brand.withValues(alpha: .08)
            : theme.colorScheme.surfaceContainerHighest.withValues(alpha: .5),
        borderRadius: BorderRadius.circular(12),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            label,
            style: theme.textTheme.labelMedium?.copyWith(
              color: theme.colorScheme.onSurfaceVariant,
            ),
          ),
          const SizedBox(height: 4),
          Text(
            value,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: theme.textTheme.titleMedium?.copyWith(
              fontWeight: FontWeight.w800,
              color: emphasis ? AppTheme.brand : null,
            ),
          ),
          if (caption != null && caption!.isNotEmpty) ...[
            const SizedBox(height: 2),
            Text(
              caption!,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: theme.textTheme.bodySmall,
            ),
          ],
        ],
      ),
    );
  }
}

/// A responsive row of [AnalyticsStat]s.
class AnalyticsStatGrid extends StatelessWidget {
  const AnalyticsStatGrid({super.key, required this.tiles});

  final List<Widget> tiles;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 12),
      child: LayoutBuilder(
        builder: (context, constraints) {
          final width = constraints.maxWidth;
          final columns = width >= 720 ? 4 : 2;
          final tile = (width - (columns - 1) * 8) / columns;
          return Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [for (final t in tiles) SizedBox(width: tile, child: t)],
          );
        },
      ),
    );
  }
}

/// A labelled percentage row that stays readable at 390 px.
class AnalyticsPercentBar extends StatelessWidget {
  const AnalyticsPercentBar({
    super.key,
    required this.label,
    required this.value,
    this.caption,
    this.color,
  });

  final String label;
  final double value;
  final String? caption;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final pct = value.clamp(0, 100).toDouble();
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodyMedium,
                ),
              ),
              const SizedBox(width: 8),
              Text(
                '${pct.toStringAsFixed(1)}%',
                style: theme.textTheme.bodyMedium?.copyWith(
                  fontWeight: FontWeight.w700,
                ),
              ),
            ],
          ),
          const SizedBox(height: 4),
          ClipRRect(
            borderRadius: BorderRadius.circular(6),
            child: LinearProgressIndicator(
              value: pct / 100,
              minHeight: 6,
              backgroundColor: theme.colorScheme.surfaceContainerHighest,
              color: color ?? AppTheme.brand,
            ),
          ),
          if (caption != null && caption!.isNotEmpty) ...[
            const SizedBox(height: 3),
            Text(caption!, style: theme.textTheme.bodySmall),
          ],
        ],
      ),
    );
  }
}

/// A simple bordered list row used by the feed and teacher tables.
class AnalyticsListTile extends StatelessWidget {
  const AnalyticsListTile({
    super.key,
    required this.title,
    this.subtitle,
    this.trailing,
    this.leading,
    this.onTap,
  });

  final String title;
  final String? subtitle;
  final Widget? trailing;
  final Widget? leading;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) => ListTile(
    dense: true,
    leading: leading,
    title: Text(title, maxLines: 2, overflow: TextOverflow.ellipsis),
    subtitle: subtitle == null
        ? null
        : Text(subtitle!, maxLines: 3, overflow: TextOverflow.ellipsis),
    trailing: trailing,
    onTap: onTap,
  );
}

/// Section heading with an optional trailing action.
class AnalyticsSectionHeading extends StatelessWidget {
  const AnalyticsSectionHeading(this.title, {super.key, this.trailing});

  final String title;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) =>
      SvSectionTitle(title, trailing: trailing);
}

Color performanceColor(String status) => switch (status) {
  'onTrack' => AppColors.success,
  'needsSupport' => AppColors.warning,
  'critical' => AppColors.danger,
  _ => AppColors.muted,
};

/// The plain-language status chip used by the class roster and pupil page.
class PerformanceChip extends StatelessWidget {
  const PerformanceChip({
    super.key,
    required this.status,
    this.label = '',
    this.compact = false,
  });

  final String status;
  final String label;
  final bool compact;

  Color get _color => performanceColor(status);

  @override
  Widget build(BuildContext context) {
    final text = label.isNotEmpty ? label : performanceStatusLabel(status);
    return Container(
      padding: EdgeInsets.symmetric(
        horizontal: compact ? 8 : 10,
        vertical: compact ? 3 : 5,
      ),
      decoration: BoxDecoration(
        color: _color.withValues(alpha: .12),
        borderRadius: BorderRadius.circular(999),
        border: Border.all(color: _color.withValues(alpha: .35)),
      ),
      child: Text(
        text,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          color: _color,
          fontSize: compact ? 11 : 12,
          fontWeight: FontWeight.w700,
        ),
      ),
    );
  }
}

/// A titled, fixed-height chart. An empty data set shows a sentence rather
/// than an axis with nothing in it.
class AnalyticsChartCard extends StatelessWidget {
  const AnalyticsChartCard({
    super.key,
    required this.title,
    required this.child,
    this.subtitle = '',
    this.height = 190,
    this.empty = false,
    this.emptyMessage = 'No data to plot yet.',
  });

  final String title;
  final String subtitle;
  final Widget child;
  final double height;
  final bool empty;
  final String emptyMessage;

  @override
  Widget build(BuildContext context) {
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 6, 12, 6),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(12, 12, 12, 10),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(title, style: const TextStyle(fontWeight: FontWeight.w700)),
            if (subtitle.isNotEmpty) ...[
              const SizedBox(height: 2),
              Text(subtitle, style: Theme.of(context).textTheme.bodySmall),
            ],
            const SizedBox(height: 10),
            SizedBox(
              height: height,
              child: empty
                  ? Center(
                      child: Text(
                        emptyMessage,
                        style: TextStyle(color: AppColors.muted),
                      ),
                    )
                  : child,
            ),
          ],
        ),
      ),
    );
  }
}

/// A compact legend for a status donut. Every status is named and counted,
/// so colour is never the only carrier of meaning.
class StatusLegend extends StatelessWidget {
  const StatusLegend({super.key, required this.counts, this.total = 0});

  final Map<String, int> counts;
  final int total;

  @override
  Widget build(BuildContext context) {
    final order = ['onTrack', 'needsSupport', 'critical', 'noData'];
    final sum = total > 0 ? total : counts.values.fold(0, (a, b) => a + b);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        for (final s in order)
          if ((counts[s] ?? 0) > 0)
            Padding(
              padding: const EdgeInsets.only(bottom: 5),
              child: Row(
                children: [
                  PerformanceChip(status: s, compact: true),
                  const SizedBox(width: 6),
                  Text(
                    '${counts[s]}'
                    '${sum > 0 ? '  (${((counts[s]! / sum) * 100).round()}%)' : ''}',
                    style: TextStyle(fontSize: 12, color: AppColors.body),
                  ),
                ],
              ),
            ),
      ],
    );
  }
}
