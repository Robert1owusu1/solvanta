import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/theme/app_theme.dart';
import 'fee_models.dart';

/// Shared states and small building blocks for the finance admin screens, so
/// every one of them says the same thing when the school server is
/// unreachable and a money figure is always laid out the same way.

class FeeServerNote extends StatelessWidget {
  const FeeServerNote({
    super.key,
    required this.what,
    required this.why,
  });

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

class FeeErrorNote extends StatelessWidget {
  const FeeErrorNote({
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

class FeeEmptyNote extends StatelessWidget {
  const FeeEmptyNote({super.key, required this.text, this.icon});

  final String text;
  final IconData? icon;

  @override
  Widget build(BuildContext context) => Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (icon != null) ...[
                Icon(icon, size: 36),
                const SizedBox(height: 10),
              ],
              Text(text, textAlign: TextAlign.center),
            ],
          ),
        ),
      );
}

/// One labelled money figure. Money is neutral or brand navy — never green or
/// red — so the card reads the same for a gain and a debt.
class FeeMoneyStat extends StatelessWidget {
  const FeeMoneyStat({
    super.key,
    required this.label,
    required this.amount,
    this.caption,
    this.emphasis = false,
  });

  final String label;
  final int amount;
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
            svCedis(amount),
            style: theme.textTheme.titleMedium?.copyWith(
              fontWeight: FontWeight.w800,
              color: emphasis ? AppTheme.brand : null,
            ),
          ),
          if (caption != null) ...[
            const SizedBox(height: 2),
            Text(caption!, style: theme.textTheme.bodySmall),
          ],
        ],
      ),
    );
  }
}

/// A proportion bar: [value] of [total] filled. Used for collected vs billed
/// and for one class's share of the school's money.
class FeeShareBar extends StatelessWidget {
  const FeeShareBar({
    super.key,
    required this.value,
    required this.total,
    this.color,
    this.height = 8,
  });

  final int value;
  final int total;
  final Color? color;
  final double height;

  @override
  Widget build(BuildContext context) {
    final ratio = total <= 0 ? 0.0 : (value / total).clamp(0.0, 1.0);
    return ClipRRect(
      borderRadius: BorderRadius.circular(height),
      child: LinearProgressIndicator(
        value: ratio,
        minHeight: height,
        backgroundColor:
            Theme.of(context).colorScheme.surfaceContainerHighest,
        valueColor: AlwaysStoppedAnimation<Color>(color ?? AppTheme.brand),
        semanticsLabel: '${(ratio * 100).round()} percent',
      ),
    );
  }
}

/// GHS formatting lives in fee_models; re-exported here so screens that only
/// draw stats do not need two imports.
String money(int amount) => svCedis(amount);
