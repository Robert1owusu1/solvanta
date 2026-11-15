import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';

/// Shared states for the server-only structure screens, so every one of them
/// says the same thing when the school server is unreachable.

class StructureOfflineNote extends StatelessWidget {
  const StructureOfflineNote({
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

class StructureErrorNote extends StatelessWidget {
  const StructureErrorNote({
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

class StructureEmptyNote extends StatelessWidget {
  const StructureEmptyNote({super.key, required this.text});

  final String text;

  @override
  Widget build(BuildContext context) => Center(
    child: Padding(
      padding: const EdgeInsets.all(24),
      child: Text(text, textAlign: TextAlign.center),
    ),
  );
}
