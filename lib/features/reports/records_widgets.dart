import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/platform/file_share.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';

/// Shared states for the records screens, so transcripts, report cards and the
/// remarks bank all say the same thing when the school server is unreachable.

class RecordsServerNote extends StatelessWidget {
  const RecordsServerNote({super.key, required this.what, required this.why});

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

class RecordsErrorNote extends StatelessWidget {
  const RecordsErrorNote({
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
                ? (error as ApiException).isNetwork
                      ? "Couldn't reach the school server."
                      : (error as ApiException).message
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

class RecordsEmptyNote extends StatelessWidget {
  const RecordsEmptyNote({super.key, required this.text, this.icon});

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

/// A human-readable average: `88.9`, or `—` when there is no figure. Never
/// invents a zero for work that has not been marked.
String recordsAverage(double value) =>
    value <= 0 ? '—' : value.toStringAsFixed(1);

/// A file name that is safe to hand to a share sheet on every platform.
String recordsFileName(String name) {
  final cleaned = name
      .replaceAll(RegExp(r'[\\/:*?"<>|]+'), ' ')
      .replaceAll(RegExp(r'\s+'), ' ')
      .trim();
  return '${cleaned.isEmpty ? 'document' : cleaned}.pdf';
}

/// Hands [bytes] to the share sheet (or downloads them on the web), with the
/// same failure surface every records screen uses.
Future<void> recordsShare(
  BuildContext context,
  List<int> bytes,
  String name, {
  String mime = 'application/pdf',
}) async {
  try {
    await saveAndShareFile(Uint8List.fromList(bytes), name, mime);
  } catch (e) {
    if (!context.mounted) return;
    svSnack(context, 'Could not open the document: $e', error: true);
  }
}

/// The one-line status badge used for transcripts and batches.
class RecordsBadge extends StatelessWidget {
  const RecordsBadge({
    super.key,
    required this.label,
    required this.color,
    this.icon,
  });

  final String label;
  final Color color;
  final IconData? icon;

  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
    decoration: BoxDecoration(
      color: color.withValues(alpha: .12),
      borderRadius: BorderRadius.circular(999),
    ),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (icon != null) ...[
          Icon(icon, size: 14, color: color),
          const SizedBox(width: 4),
        ],
        Text(
          label,
          style: TextStyle(
            color: color,
            fontSize: 12,
            fontWeight: FontWeight.w700,
          ),
        ),
      ],
    ),
  );
}

/// A compact two-column stat used in the records summaries.
class RecordsStat extends StatelessWidget {
  const RecordsStat({
    super.key,
    required this.label,
    required this.value,
    this.caption,
  });

  final String label;
  final String value;
  final String? caption;

  @override
  Widget build(BuildContext context) => Expanded(
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: TextStyle(color: AppColors.muted, fontSize: 12)),
        const SizedBox(height: 2),
        Text(
          value,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: const TextStyle(fontWeight: FontWeight.w800, fontSize: 18),
        ),
        if (caption != null)
          Text(
            caption!,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(color: AppColors.muted, fontSize: 11),
          ),
      ],
    ),
  );
}
