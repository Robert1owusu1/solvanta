import 'package:flutter/material.dart';

import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import 'marking_drafts_repository.dart';

/// Safe AI provider status plus the school's spend ledger.
///
/// The status is readable by teachers (the review screen needs it to explain
/// whether AI is available). The spend summary is a leadership view; when the
/// server refuses it, this screen still shows the provider status and says so.
class AiMarkingScreen extends StatefulWidget {
  const AiMarkingScreen({super.key});

  @override
  State<AiMarkingScreen> createState() => _AiMarkingScreenState();
}

class _AiMarkingScreenState extends State<AiMarkingScreen> {
  late Future<(Map<String, dynamic>, Map<String, dynamic>?)> _data;

  @override
  void initState() {
    super.initState();
    _data = _load();
  }

  Future<(Map<String, dynamic>, Map<String, dynamic>?)> _load() async {
    final repo = MarkingDraftsRepository();
    final status = await repo.aiStatus();
    final usage = await repo.aiUsage();
    return (status, usage);
  }

  void _reload() => setState(() { _data = _load(); });

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'AI marking',
        subtitle: 'Provider, routing, spend',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            icon: const Icon(Icons.refresh, color: Colors.white),
            onPressed: _reload,
          ),
        ],
      ),
      body: FutureBuilder(
        future: _data,
        builder: (context, snap) {
          if (snap.connectionState != ConnectionState.done) {
            return const SvLoading(message: 'Checking AI marking…');
          }
          if (snap.hasError) {
            return SvErrorState(
              message: 'Could not load AI marking.',
              onRetry: _reload,
            );
          }
          final (status, usage) = snap.data!;
          return ListView(
            padding: const EdgeInsets.all(16),
            children: [
              _statusCard(status),
              const SizedBox(height: 12),
              _usageCard(usage),
              const SizedBox(height: 12),
              _notice(
                Icons.privacy_tip_outlined,
                AppColors.info,
                'Student answers are untrusted data',
                'The provider receives the question, the marking scheme and the '
                    'student answer — never the student’s name. Answers are wrapped '
                    'as data and cannot change the system instructions. AI marks '
                    'are proposals until a teacher finalizes the paper.',
              ),
            ],
          );
        },
      ),
    );
  }

  Widget _statusCard(Map<String, dynamic> s) {
    final ready = s['ready'] == true;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(ready ? Icons.auto_awesome : Icons.auto_awesome_outlined,
                    color: ready ? AppColors.correct : AppColors.muted),
                const SizedBox(width: 8),
                const Expanded(
                  child: Text('Provider',
                      style: TextStyle(fontWeight: FontWeight.w800)),
                ),
                SvStatusBadge(
                  label: ready ? 'Ready' : 'Not configured',
                  icon: ready ? Icons.check_circle : Icons.info_outline,
                  color: ready ? AppColors.correct : AppColors.warning,
                ),
              ],
            ),
            const SizedBox(height: 10),
            _kv('Provider', '${s['provider'] ?? '—'}'),
            _kv('Complex model', '${s['complexModel'] ?? '—'}'),
            _kv('Economy model', '${s['economyModel'] ?? '—'}'),
            if ((s['fallbackModel'] ?? '') != '')
              _kv('Fallback', '${s['fallbackModel']}'),
            _kv('Routing', '${s['routingMode'] ?? '—'}'),
            _kv('Review below', '${((s['minConfidence'] ?? 0) as num) * 100}% confidence'),
            _kv('Prompt version', '${s['promptVersion'] ?? '—'}'),
            if (!ready && (s['unavailableMessage'] ?? '') != '')
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text('${s['unavailableMessage']}',
                    style: TextStyle(color: AppColors.warning, fontSize: 12.5)),
              ),
          ],
        ),
      ),
    );
  }

  Widget _usageCard(Map<String, dynamic>? u) {
    if (u == null) {
      return Card(
        child: ListTile(
          leading: const Icon(Icons.lock_outline),
          title: const Text('Spend is a school-leadership view'),
          subtitle: const Text(
              'Ask a school administrator to see AI requests, tokens and cost.'),
        ),
      );
    }
    final byModel = (u['byModel'] ?? const {}) as Map<String, dynamic>;
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text('Usage this school',
                style: TextStyle(fontWeight: FontWeight.w800)),
            const SizedBox(height: 8),
            Wrap(
              spacing: 16,
              runSpacing: 10,
              children: [
                _metric('Requests', '${u['requests'] ?? 0}'),
                _metric('Prompt tokens', '${u['promptTokens'] ?? 0}'),
                _metric('Output tokens', '${u['outputTokens'] ?? 0}'),
                _metric('Cost', 'GHS ${_ghs(u['costPesewas'])}'),
              ],
            ),
            if (byModel.isNotEmpty) ...[
              const Divider(height: 22),
              const Text('By model', style: TextStyle(fontWeight: FontWeight.w700)),
              const SizedBox(height: 4),
              for (final e in byModel.entries)
                Padding(
                  padding: const EdgeInsets.only(top: 4),
                  child: Row(
                    children: [
                      Expanded(child: Text(e.key)),
                      Text('${(e.value as Map)['requests'] ?? 0} calls · '
                          'GHS ${_ghs((e.value as Map)['costPesewas'])}',
                          style: TextStyle(fontSize: 12, color: AppColors.muted)),
                    ],
                  ),
                ),
            ],
          ],
        ),
      ),
    );
  }

  String _ghs(Object? pesewas) =>
      (((pesewas ?? 0) as num) / 100).toStringAsFixed(2);

  Widget _metric(String label, String value) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(value,
              style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w800)),
          Text(label, style: TextStyle(fontSize: 12, color: AppColors.muted)),
        ],
      );

  Widget _kv(String k, String v) => Padding(
        padding: const EdgeInsets.only(top: 3),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SizedBox(
                width: 120,
                child: Text(k, style: TextStyle(color: AppColors.muted))),
            Expanded(child: Text(v, style: const TextStyle(fontWeight: FontWeight.w600))),
          ],
        ),
      );

  Widget _notice(IconData icon, Color color, String title, String body) => Container(
        width: double.infinity,
        padding: const EdgeInsets.all(12),
        decoration: BoxDecoration(
          color: color.withValues(alpha: .07),
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: color.withValues(alpha: .35)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(icon, color: color, size: 18),
                const SizedBox(width: 8),
                Expanded(
                  child: Text(title,
                      style: TextStyle(
                          fontWeight: FontWeight.w700, color: color)),
                ),
              ],
            ),
            const SizedBox(height: 4),
            Text(body, style: const TextStyle(fontSize: 12.5)),
          ],
        ),
      );
}
