import 'package:flutter/material.dart';

import '../../core/api/api_client.dart';
import '../../core/models/compliance.dart';
import '../../core/models/role.dart';
import '../../core/platform/file_share.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../auth/auth_repository.dart';
import 'compliance_report_screen.dart';
import 'compliance_repository.dart';

/// Compliance reports (EduMetrics parity, Phase 6e).
///
/// A report is a snapshot of what the school already holds, taken when it is
/// generated and stored unchanged afterwards. The GES EMIS return is one of the
/// report types, and every report downloads through the same stored snapshot —
/// there is one export path, not two.
///
/// Generating is a leader's filing. Support staff may read and download the
/// census; teachers, families, the bursar and the curriculum seat stay out of
/// it, matching the server's allow-lists.
class ComplianceScreen extends StatefulWidget {
  const ComplianceScreen({super.key, this.client, this.role});

  final ApiClient? client;

  /// Null means "use the signed-in account's role"; tests pass one.
  final AppRole? role;

  @override
  State<ComplianceScreen> createState() => _ComplianceScreenState();
}

class _ComplianceScreenState extends State<ComplianceScreen> {
  AppRole _sessionRole = AppRole.staff;

  late final ComplianceRepository _repo = ComplianceRepository(
    client: widget.client,
  );

  List<ComplianceReport> _reports = const [];
  String _type = complianceTypes.first;
  final _year = TextEditingController();
  final _from = TextEditingController();
  final _to = TextEditingController();
  bool _loading = true;
  bool _working = false;
  String? _error;

  AppRole get _role => widget.role ?? _sessionRole;
  bool get _online => widget.client != null || ApiClient.isConfigured;
  bool get _canRead => _role.canReadCompliance;
  bool get _canGenerate => _role.canGenerateCompliance;

  @override
  void initState() {
    super.initState();
    if (widget.role == null) _initSession();
    if (_online && _canRead) _load();
  }

  Future<void> _initSession() async {
    final user = await AuthRepository().currentUser();
    if (!mounted || user == null) return;
    setState(() => _sessionRole = user.role);
  }

  @override
  void dispose() {
    _year.dispose();
    _from.dispose();
    _to.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      final reports = await _repo.reports();
      if (!mounted) return;
      setState(() {
        _reports = reports;
        _loading = false;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e is ApiException ? e.message : 'Could not load the reports.';
        _loading = false;
      });
    }
  }

  Future<void> _generate() async {
    final from = _from.text.trim();
    final to = _to.text.trim();
    if (from.isNotEmpty && to.isNotEmpty && from.compareTo(to) > 0) {
      _say('The window starts after it ends.');
      return;
    }
    setState(() => _working = true);
    try {
      final report = await _repo.generate(
        reportType: _type,
        parameters: ComplianceParameters(
          academicYearId: _year.text.trim(),
          from: from,
          to: to,
        ),
      );
      if (!mounted) return;
      setState(() => _working = false);
      await _load();
      if (!mounted) return;
      await _open(report);
    } catch (e) {
      if (!mounted) return;
      setState(() => _working = false);
      _say(e is ApiException ? e.message : 'Could not generate the report.');
    }
  }

  Future<void> _open(ComplianceReport report) async {
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => ComplianceReportScreen(
          report: report,
          client: widget.client,
          role: widget.role,
        ),
      ),
    );
  }

  Future<void> _download(ComplianceReport report) async {
    try {
      final bytes = await _repo.download(report.id);
      await saveAndShareFile(
        bytes,
        '${report.reportType.toLowerCase()}-${report.id}.csv',
        'text/csv',
      );
    } catch (e) {
      if (!mounted) return;
      _say(e is ApiException ? e.message : 'Could not download the report.');
    }
  }

  void _say(String message) {
    if (!mounted) return;
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(message)));
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: SvScreenHeader(
        title: 'Compliance',
        subtitle: _reports.isEmpty
            ? 'EMIS return & governance filings'
            : '${_reports.length} filed report${_reports.length == 1 ? '' : 's'}',
        actions: [
          if (_online && _canRead)
            IconButton(
              tooltip: 'Refresh',
              icon: const Icon(Icons.refresh, color: Colors.white),
              onPressed: _load,
            ),
        ],
      ),
      body: !_online
          ? const SvEmptyState(
              icon: Icons.cloud_off,
              title: 'Compliance needs the school server',
              message:
                  'A return is a filed snapshot of the school record, so '
                  'it is generated and stored on the server.',
            )
          : !_canRead
          ? const SvEmptyState(
              icon: Icons.lock_outline,
              title: 'Compliance is a leadership filing',
              message:
                  'A leader, or support staff preparing the census, '
                  'can read these reports.',
            )
          : _loading
          ? const Center(child: CircularProgressIndicator())
          : _error != null
          ? SvErrorState(message: _error!, onRetry: _load)
          : _body(),
    );
  }

  Widget _body() {
    return RefreshIndicator(
      onRefresh: _load,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 40),
        children: [
          if (_canGenerate) _generateCard(),
          const SizedBox(height: 8),
          const SvSectionTitle('Filed reports'),
          if (_reports.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(vertical: 32),
              child: SvEmptyState(
                icon: Icons.verified_outlined,
                title: 'Nothing filed yet',
                message:
                    'Generate the EMIS return or an internal compliance '
                    'snapshot. A filed report never changes afterwards.',
              ),
            )
          else
            for (final report in _reports)
              Card(
                child: ListTile(
                  leading: CircleAvatar(
                    backgroundColor: AppTheme.brand.withValues(alpha: .12),
                    child: Icon(
                      report.isEmis ? Icons.public : Icons.fact_check_outlined,
                      color: AppTheme.brand,
                    ),
                  ),
                  title: Text(
                    report.label,
                    style: const TextStyle(fontWeight: FontWeight.w700),
                  ),
                  subtitle: Text(
                    [
                      '${report.rowCount} rows',
                      if (report.generatedAt.isNotEmpty) report.generatedAt,
                      if (report.generatedBy.isNotEmpty) report.generatedBy,
                    ].join(' · '),
                  ),
                  trailing: IconButton(
                    tooltip: 'Download CSV',
                    icon: const Icon(Icons.download_outlined),
                    onPressed: () => _download(report),
                  ),
                  onTap: () => _open(report),
                ),
              ),
        ],
      ),
    );
  }

  Widget _generateCard() {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Text(
              'Generate a report',
              style: TextStyle(fontWeight: FontWeight.w800, fontSize: 16),
            ),
            const SizedBox(height: 4),
            const Text(
              'The report is a snapshot of the school record at this moment. '
              'The GES EMIS return and every internal report download through '
              'the same stored snapshot.',
              style: TextStyle(fontSize: 12),
            ),
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              initialValue: _type,
              decoration: const InputDecoration(labelText: 'Report'),
              items: [
                for (final t in complianceTypes)
                  DropdownMenuItem(
                    value: t,
                    child: Text(complianceTypeLabel(t)),
                  ),
              ],
              onChanged: (v) => setState(() => _type = v ?? _type),
            ),
            const SizedBox(height: 6),
            Text(
              complianceTypeDescription(_type),
              style: const TextStyle(fontSize: 12),
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 12,
              runSpacing: 12,
              children: [
                SizedBox(
                  width: 220,
                  child: TextField(
                    controller: _year,
                    decoration: const InputDecoration(
                      labelText: 'Academic year (optional)',
                      hintText: '2025/2026',
                    ),
                  ),
                ),
                SizedBox(
                  width: 180,
                  child: TextField(
                    controller: _from,
                    decoration: const InputDecoration(
                      labelText: 'From (optional)',
                      hintText: 'yyyy-MM-dd',
                    ),
                  ),
                ),
                SizedBox(
                  width: 180,
                  child: TextField(
                    controller: _to,
                    decoration: const InputDecoration(
                      labelText: 'To (optional)',
                      hintText: 'yyyy-MM-dd',
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 8),
            const Text(
              'Attendance defaults to the last 90 days (a term). Leave the '
              'window blank to cover the whole school.',
              style: TextStyle(fontSize: 12),
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              onPressed: _working ? null : _generate,
              icon: _working
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.playlist_add_check),
              label: const Text('Generate'),
            ),
          ],
        ),
      ),
    );
  }
}
