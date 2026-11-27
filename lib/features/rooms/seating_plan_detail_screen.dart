import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../core/models/seating_plan.dart';
import '../../core/platform/file_share.dart';
import '../../core/storage/local_store.dart';
import '../../core/theme/app_theme.dart';
import '../../core/ui/ui_kit.dart';
import '../admin/admin_repository.dart';
import '../auth/auth_repository.dart';
import '../students/students_repository.dart';
import 'rooms_repository.dart';
import 'seating_grid.dart';
import 'seating_plan_builder_screen.dart';
import 'seating_plan_pdf.dart';

/// One saved seating chart: the particulars, the full desk grid and the
/// print / CSV / edit actions. Reading a chart must never require editing it,
/// so this is the screen invigilators open on the day.
class SeatingPlanDetailScreen extends StatefulWidget {
  const SeatingPlanDetailScreen({super.key, required this.planId});

  final String planId;

  @override
  State<SeatingPlanDetailScreen> createState() =>
      _SeatingPlanDetailScreenState();
}

class _SeatingPlanDetailScreenState extends State<SeatingPlanDetailScreen> {
  SeatingPlan? _plan;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    final plans = await RoomsRepository().loadPlans();
    final match = plans
        .where((p) => p.id == widget.planId)
        .cast<SeatingPlan?>();
    setState(() {
      _plan = match.isEmpty ? null : match.first;
      _loading = false;
    });
  }

  Future<void> _edit() async {
    final plan = _plan;
    if (plan == null) return;
    final rooms = await RoomsRepository().loadRooms();
    final classes = await StudentsRepository().classes();
    final students = await StudentsRepository().all();
    final staff = await AdminRepository().staffList();
    final user = await AuthRepository().currentUser();
    if (!mounted) return;
    final saved = await Navigator.of(context).push<bool>(
      MaterialPageRoute(
        builder: (_) => SeatingPlanBuilderScreen(
          rooms: rooms,
          classes: classes,
          students: students,
          staff: staff,
          existing: plan,
          createdById: user?.id ?? '',
          createdByName: user?.name ?? '',
        ),
      ),
    );
    if (saved == true) _load();
  }

  Future<void> _print() async {
    final plan = _plan;
    if (plan == null) return;
    try {
      final school = await LocalStore().loadSchool();
      await SeatingPlanPdf(school: school).share(plan);
    } catch (e) {
      if (mounted) {
        svSnack(context, 'Could not build the seating PDF: $e', error: true);
      }
    }
  }

  Future<void> _csv() async {
    final plan = _plan;
    if (plan == null) return;
    final rows = <List<String>>[
      ['Seat', 'Student', 'Admission no.', 'Class', 'Row', 'Column'],
      for (final seat in plan.seats)
        [
          '${seat.number}',
          seat.studentName,
          seat.admissionNo,
          seat.classId,
          '${seat.row + 1}',
          '${seat.column + 1}',
        ],
    ];
    final body = rows.map((r) => r.map(_csvCell).join(',')).join('\r\n');
    await saveAndShareFile(
      Uint8List.fromList(utf8.encode(body)),
      'seating-${_safe(plan.title)}.csv',
      'text/csv',
    );
  }

  String _csvCell(String value) => '"${value.replaceAll('"', '""')}"';

  String _safe(String value) {
    final cleaned = value
        .toLowerCase()
        .replaceAll(RegExp(r'[^a-z0-9]+'), '-')
        .replaceAll(RegExp(r'^-+|-+$'), '');
    return cleaned.isEmpty ? 'seating-plan' : cleaned;
  }

  Future<void> _delete() async {
    final plan = _plan;
    if (plan == null) return;
    final ok = await svConfirm(
      context,
      title: 'Delete this seating plan?',
      message:
          'The chart for ${plan.title} will be removed from every signed-in device.',
      confirmLabel: 'Delete',
      destructive: true,
    );
    if (!ok) return;
    await RoomsRepository().removePlan(plan.id);
    if (!mounted) return;
    Navigator.pop(context, true);
  }

  @override
  Widget build(BuildContext context) {
    final plan = _plan;
    return Scaffold(
      appBar: SvScreenHeader(
        title: plan?.title ?? 'Seating plan',
        subtitle: plan == null
            ? null
            : '${plan.roomName} · ${plan.date} · ${plan.seats.length} candidates',
        actions: [
          if (plan != null)
            IconButton(
              tooltip: 'Edit',
              onPressed: _edit,
              icon: const Icon(Icons.edit_outlined, color: Colors.white),
            ),
          if (plan != null)
            IconButton(
              tooltip: 'Delete',
              onPressed: _delete,
              icon: const Icon(Icons.delete_outline, color: Colors.white),
            ),
        ],
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : plan == null
          ? SvEmptyState(
              icon: Icons.event_seat_outlined,
              title: 'Seating plan not found',
              message: 'It may have been deleted on another device.',
            )
          : ListView(
              padding: const EdgeInsets.fromLTRB(16, 16, 16, 32),
              children: [
                _particulars(plan),
                const SizedBox(height: 16),
                Row(
                  children: [
                    Expanded(
                      child: OutlinedButton.icon(
                        onPressed: _print,
                        icon: const Icon(Icons.picture_as_pdf_outlined),
                        label: const Text('Print / PDF'),
                      ),
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: OutlinedButton.icon(
                        onPressed: _csv,
                        icon: const Icon(Icons.table_chart_outlined),
                        label: const Text('CSV'),
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 20),
                const SvSectionTitle('Seating grid'),
                Card(
                  child: Padding(
                    padding: const EdgeInsets.all(10),
                    child: SeatGrid(plan: plan),
                  ),
                ),
                if (plan.invigilators.isNotEmpty) ...[
                  const SizedBox(height: 20),
                  const SvSectionTitle('Invigilators'),
                  Wrap(
                    spacing: 8,
                    runSpacing: 4,
                    children: [
                      for (final i in plan.invigilators)
                        Chip(
                          avatar: const Icon(
                            Icons.visibility_outlined,
                            size: 16,
                          ),
                          label: Text(i.name),
                        ),
                    ],
                  ),
                ],
              ],
            ),
    );
  }

  Widget _particulars(SeatingPlan plan) {
    final classes = plan.classIds.join(', ');
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    plan.title,
                    style: const TextStyle(
                      fontSize: 17,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                Chip(
                  label: Text(plan.status.toUpperCase()),
                  visualDensity: VisualDensity.compact,
                  backgroundColor: AppColors.success.withValues(alpha: .1),
                ),
              ],
            ),
            const SizedBox(height: 8),
            _line(
              Icons.calendar_today_outlined,
              '${plan.date} · ${plan.timeLabel}',
            ),
            _line(
              Icons.meeting_room_outlined,
              plan.roomName.isEmpty ? 'No room named' : plan.roomName,
            ),
            _line(
              Icons.groups_outlined,
              classes.isEmpty ? 'No classes recorded' : 'Classes: $classes',
            ),
            _line(
              Icons.event_seat_outlined,
              '${plan.seats.length} candidates · ${plan.rows} rows × ${plan.columns} desks',
            ),
            if (plan.createdByName.isNotEmpty)
              _line(Icons.person_outline, 'Prepared by ${plan.createdByName}'),
          ],
        ),
      ),
    );
  }

  Widget _line(IconData icon, String text) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 2),
    child: Row(
      children: [
        Icon(icon, size: 16, color: AppColors.muted),
        const SizedBox(width: 8),
        Expanded(child: Text(text, style: const TextStyle(fontSize: 13))),
      ],
    ),
  );
}
