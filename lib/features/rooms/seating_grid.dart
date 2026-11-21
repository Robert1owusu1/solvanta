import 'package:flutter/material.dart';

import '../../core/models/seating_plan.dart';
import '../../core/theme/app_theme.dart';

/// The examination grid: one cell per desk, with empty desks left blank.
/// Horizontally scrollable when a hall is wider than the screen; the printed
/// PDF uses the same row/column order.
class SeatGrid extends StatelessWidget {
  const SeatGrid({
    super.key,
    required this.plan,
    this.cellWidth = 96,
    this.cellHeight = 76,
  });

  final SeatingPlan plan;
  final double cellWidth;
  final double cellHeight;

  @override
  Widget build(BuildContext context) {
    if (plan.rows <= 0 || plan.columns <= 0) {
      return Text(
        'No grid saved with this plan.',
        style: TextStyle(color: AppColors.muted),
      );
    }
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              const SizedBox(width: 30),
              for (var column = 0; column < plan.columns; column++)
                SizedBox(
                  width: cellWidth,
                  child: Center(
                    child: Text(
                      'C${column + 1}',
                      style: TextStyle(
                        fontSize: 9,
                        fontWeight: FontWeight.w700,
                        color: AppColors.muted,
                      ),
                    ),
                  ),
                ),
            ],
          ),
          for (var row = 0; row < plan.rows; row++)
            Row(
              children: [
                SizedBox(
                  width: 30,
                  child: Text(
                    'R${row + 1}',
                    style: TextStyle(
                      fontSize: 11,
                      fontWeight: FontWeight.w700,
                      color: AppColors.muted,
                    ),
                  ),
                ),
                for (var column = 0; column < plan.columns; column++)
                  _cell(context, plan.seatAt(row, column)),
              ],
            ),
        ],
      ),
    );
  }

  Widget _cell(BuildContext context, Seat? seat) {
    final border = Border.all(color: AppColors.border.withValues(alpha: .7));
    if (seat == null) {
      return Container(
        width: cellWidth,
        height: cellHeight,
        margin: const EdgeInsets.all(2),
        decoration: BoxDecoration(
          border: border,
          borderRadius: BorderRadius.circular(8),
          color: AppColors.muted.withValues(alpha: .04),
        ),
        alignment: Alignment.center,
        child: Text('·', style: TextStyle(color: AppColors.muted)),
      );
    }
    return Container(
      width: cellWidth,
      height: cellHeight,
      margin: const EdgeInsets.all(2),
      padding: const EdgeInsets.all(5),
      decoration: BoxDecoration(
        border: Border.all(color: AppTheme.brand.withValues(alpha: .35)),
        borderRadius: BorderRadius.circular(8),
        color: AppTheme.brand.withValues(alpha: .06),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            children: [
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                decoration: BoxDecoration(
                  color: AppTheme.brand,
                  borderRadius: BorderRadius.circular(4),
                ),
                child: Text(
                  '${seat.number}',
                  style: const TextStyle(
                    color: Colors.white,
                    fontSize: 9,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              const SizedBox(width: 4),
              Expanded(
                child: Text(
                  seat.classId,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 9,
                    color: AppColors.muted,
                    fontWeight: FontWeight.w600,
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 3),
          Expanded(
            child: Text(
              seat.studentName,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 11,
                height: 1.15,
                fontWeight: FontWeight.w700,
              ),
            ),
          ),
          if (seat.admissionNo.isNotEmpty)
            Text(
              seat.admissionNo,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(fontSize: 8, color: AppColors.muted),
            ),
        ],
      ),
    );
  }
}
