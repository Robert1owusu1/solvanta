import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../theme/app_theme.dart';

/// One plotted value: its axis label, its value (0–100 for a percentage, or
/// a count) and the line a tooltip or table row shows for it.
class ChartPoint {
  const ChartPoint(this.label, this.value, this.detail);

  final String label;
  final double value;
  final String detail;
}

/// One segment of a [DonutChart].
class ChartSlice {
  const ChartSlice(this.label, this.value, this.color, {this.detail = ''});

  final String label;
  final double value;
  final Color color;
  final String detail;
}

const _axisWidth = 32.0;

String _num(double v) =>
    v % 1 == 0 ? v.toStringAsFixed(0) : v.toStringAsFixed(1);

/// Recessive gridlines with their values, shared by both chart forms.
class _Grid extends StatelessWidget {
  const _Grid({required this.max, required this.unit, required this.child});

  final double max;
  final String unit;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final style = TextStyle(fontSize: 10, color: AppColors.muted);
    return Row(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SizedBox(
          width: _axisWidth,
          child: Column(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            crossAxisAlignment: CrossAxisAlignment.end,
            children: [
              Text('${_num(max)}$unit', style: style),
              Text('${_num(max / 2)}$unit', style: style),
              Text('0', style: style),
            ],
          ),
        ),
        const SizedBox(width: 6),
        Expanded(
          child: Stack(
            children: [
              Positioned.fill(
                child: Column(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    for (var i = 0; i < 3; i++)
                      Container(
                        height: 1,
                        color: AppColors.border.withValues(
                          alpha: i == 2 ? 1 : .5,
                        ),
                      ),
                  ],
                ),
              ),
              Positioned.fill(child: child),
            ],
          ),
        ),
      ],
    );
  }
}

/// Columns from a zero baseline, rounded at the data end, each with a
/// tooltip; values are labelled directly when there are few enough to fit.
class BarChart extends StatelessWidget {
  const BarChart({
    super.key,
    required this.points,
    required this.max,
    required this.unit,
    this.color,
  });

  final List<ChartPoint> points;

  /// The top of the scale; null rounds the largest value up to a nice step.
  final double? max;
  final String unit;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final top = max ?? _niceMax(points.map((p) => p.value).fold(0.0, math.max));
    final labelled = points.length <= 8;
    final fill = color ?? AppColors.chart;
    return Column(
      children: [
        Expanded(
          child: _Grid(
            max: top,
            unit: unit,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                for (final p in points)
                  Expanded(
                    child: Tooltip(
                      message: p.detail,
                      triggerMode: TooltipTriggerMode.tap,
                      child: LayoutBuilder(
                        builder: (context, c) {
                          final h = top <= 0
                              ? 0.0
                              : (c.maxHeight - 14) *
                                    (p.value / top).clamp(0.0, 1.0);
                          return Column(
                            mainAxisAlignment: MainAxisAlignment.end,
                            children: [
                              if (labelled)
                                Text(
                                  '${_num(p.value.roundToDouble())}$unit',
                                  style: TextStyle(
                                    fontSize: 10,
                                    color: AppColors.body,
                                  ),
                                ),
                              Container(
                                width: math.min(28, c.maxWidth * .6),
                                height: math.max(h, p.value > 0 ? 2 : 0),
                                decoration: BoxDecoration(
                                  color: fill,
                                  borderRadius: const BorderRadius.vertical(
                                    top: Radius.circular(4),
                                  ),
                                ),
                              ),
                            ],
                          );
                        },
                      ),
                    ),
                  ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 4),
        _XLabels(points),
      ],
    );
  }

  static double _niceMax(double v) {
    if (v <= 0) return 1;
    final step = math.pow(10, (math.log(v) / math.ln10).floor()).toDouble();
    return (v / step).ceil() * step;
  }
}

class _XLabels extends StatelessWidget {
  const _XLabels(this.points);

  final List<ChartPoint> points;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.only(left: _axisWidth + 6),
      child: Row(
        children: [
          for (final p in points)
            Expanded(
              child: Text(
                p.label,
                textAlign: TextAlign.center,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(fontSize: 10, color: AppColors.muted),
              ),
            ),
        ],
      ),
    );
  }
}

/// A single-series line with a light area beneath it. Hovering or tapping
/// shows a crosshair on the nearest day and its value.
class LineChart extends StatefulWidget {
  const LineChart({
    super.key,
    required this.points,
    required this.max,
    required this.unit,
    this.color,
  });

  final List<ChartPoint> points;
  final double max;
  final String unit;
  final Color? color;

  @override
  State<LineChart> createState() => _LineChartState();
}

class _LineChartState extends State<LineChart> {
  int? _active;

  void _pick(Offset at, double width) {
    final n = widget.points.length;
    if (n == 0) return;
    final slot = width / n;
    setState(() => _active = (at.dx / slot).floor().clamp(0, n - 1));
  }

  @override
  Widget build(BuildContext context) {
    final points = widget.points;
    return Column(
      children: [
        Expanded(
          child: _Grid(
            max: widget.max,
            unit: widget.unit,
            child: LayoutBuilder(
              builder: (context, c) {
                final active = _active;
                return MouseRegion(
                  onHover: (e) => _pick(e.localPosition, c.maxWidth),
                  onExit: (_) => setState(() => _active = null),
                  child: GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onTapDown: (e) => _pick(e.localPosition, c.maxWidth),
                    child: Semantics(
                      label: points.map((p) => p.detail).join('. '),
                      child: Stack(
                        children: [
                          Positioned.fill(
                            child: CustomPaint(
                              painter: _LinePainter(
                                values: [
                                  for (final p in points) p.value / widget.max,
                                ],
                                colour: widget.color ?? AppColors.chart,
                                ring: AppColors.elevated,
                                guide: AppColors.muted,
                                active: active,
                              ),
                            ),
                          ),
                          if (active != null)
                            Positioned(
                              top: 0,
                              left:
                                  ((active + .5) * c.maxWidth / points.length -
                                          80)
                                      .clamp(
                                        0.0,
                                        math.max(0.0, c.maxWidth - 160),
                                      ),
                              width: 160,
                              child: Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 8,
                                  vertical: 5,
                                ),
                                decoration: BoxDecoration(
                                  color: AppColors.ink,
                                  borderRadius: BorderRadius.circular(8),
                                ),
                                child: Text(
                                  points[active].detail,
                                  textAlign: TextAlign.center,
                                  style: TextStyle(
                                    fontSize: 11,
                                    color: AppColors.elevated,
                                  ),
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                );
              },
            ),
          ),
        ),
        const SizedBox(height: 4),
        _XLabels(points),
      ],
    );
  }
}

class _LinePainter extends CustomPainter {
  _LinePainter({
    required this.values,
    required this.colour,
    required this.ring,
    required this.guide,
    this.active,
  });

  final List<double> values;
  final Color colour;
  final Color ring;
  final Color guide;
  final int? active;

  @override
  void paint(Canvas canvas, Size size) {
    if (values.isEmpty) return;
    final slot = size.width / values.length;
    Offset at(int i) =>
        Offset((i + .5) * slot, size.height * (1 - values[i].clamp(0.0, 1.0)));

    final line = Path()..moveTo(at(0).dx, at(0).dy);
    for (var i = 1; i < values.length; i++) {
      line.lineTo(at(i).dx, at(i).dy);
    }
    final area = Path.from(line)
      ..lineTo(at(values.length - 1).dx, size.height)
      ..lineTo(at(0).dx, size.height)
      ..close();
    canvas.drawPath(area, Paint()..color = colour.withValues(alpha: .14));
    canvas.drawPath(
      line,
      Paint()
        ..color = colour
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2
        ..strokeJoin = StrokeJoin.round,
    );
    if (active != null) {
      final x = at(active!).dx;
      canvas.drawLine(
        Offset(x, 0),
        Offset(x, size.height),
        Paint()..color = guide.withValues(alpha: .5),
      );
    }
    for (var i = 0; i < values.length; i++) {
      final r = i == active ? 5.0 : 4.0;
      canvas.drawCircle(at(i), r + 2, Paint()..color = ring);
      canvas.drawCircle(at(i), r, Paint()..color = colour);
    }
  }

  @override
  bool shouldRepaint(_LinePainter old) =>
      old.values != values ||
      old.colour != colour ||
      old.active != active ||
      old.ring != ring;
}

/// A donut with a legend. It is deliberately a simple two-colour-safe form:
/// each slice also appears as a labelled row, so a pie is never the only way
/// to read the value.
class DonutChart extends StatelessWidget {
  const DonutChart({
    super.key,
    required this.slices,
    this.size = 136,
    this.centerLabel = '',
    this.centerValue = '',
  });

  final List<ChartSlice> slices;
  final double size;
  final String centerLabel;
  final String centerValue;

  @override
  Widget build(BuildContext context) {
    final total = slices.fold<double>(0, (sum, s) => sum + s.value);
    if (total <= 0) {
      return Padding(
        padding: const EdgeInsets.all(12),
        child: Text(
          'No data to plot yet.',
          style: TextStyle(color: AppColors.muted),
        ),
      );
    }
    return LayoutBuilder(
      builder: (context, c) {
        final donut = SizedBox(
          width: size,
          height: size,
          child: Stack(
            alignment: Alignment.center,
            children: [
              CustomPaint(
                size: Size(size, size),
                painter: _DonutPainter(slices: slices, total: total),
              ),
              Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (centerValue.isNotEmpty)
                    Text(
                      centerValue,
                      style: const TextStyle(
                        fontWeight: FontWeight.w800,
                        fontSize: 18,
                      ),
                    ),
                  if (centerLabel.isNotEmpty)
                    Text(
                      centerLabel,
                      style: TextStyle(fontSize: 10, color: AppColors.muted),
                    ),
                ],
              ),
            ],
          ),
        );
        final legend = Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            for (final s in slices)
              if (s.value > 0)
                Padding(
                  padding: const EdgeInsets.only(bottom: 4),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Container(
                        width: 10,
                        height: 10,
                        decoration: BoxDecoration(
                          color: s.color,
                          borderRadius: BorderRadius.circular(3),
                        ),
                      ),
                      const SizedBox(width: 6),
                      Flexible(
                        child: Text(
                          '${s.label}  ${_num(s.value)}',
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(fontSize: 12, color: AppColors.body),
                        ),
                      ),
                    ],
                  ),
                ),
          ],
        );
        if (c.maxWidth < 330) {
          return Column(children: [donut, const SizedBox(height: 8), legend]);
        }
        return Row(
          crossAxisAlignment: CrossAxisAlignment.center,
          children: [
            donut,
            const SizedBox(width: 12),
            Expanded(child: legend),
          ],
        );
      },
    );
  }
}

class _DonutPainter extends CustomPainter {
  _DonutPainter({required this.slices, required this.total});

  final List<ChartSlice> slices;
  final double total;

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    final stroke = size.shortestSide * .16;
    final arc = Rect.fromCircle(
      center: rect.center,
      radius: (size.shortestSide - stroke) / 2,
    );
    var start = -math.pi / 2;
    const gap = .035;
    for (final s in slices) {
      if (s.value <= 0) continue;
      final sweep = (s.value / total) * math.pi * 2;
      canvas.drawArc(
        arc,
        start + gap / 2,
        math.max(0, sweep - gap),
        false,
        Paint()
          ..color = s.color
          ..style = PaintingStyle.stroke
          ..strokeWidth = stroke
          ..strokeCap = StrokeCap.butt,
      );
      start += sweep;
    }
  }

  @override
  bool shouldRepaint(_DonutPainter old) =>
      old.slices != slices || old.total != total;
}

/// A tiny trend line for a list row. It has no axes and no tooltip; the row's
/// text carries the numbers, so the sparkline is decoration, not evidence.
class Sparkline extends StatelessWidget {
  const Sparkline({
    super.key,
    required this.values,
    this.color,
    this.height = 28,
  });

  final List<double> values;
  final Color? color;
  final double height;

  @override
  Widget build(BuildContext context) {
    if (values.length < 2) {
      return SizedBox(height: height);
    }
    return SizedBox(
      height: height,
      width: 72,
      child: CustomPaint(
        painter: _SparkPainter(
          values: values,
          colour: color ?? AppColors.chart,
        ),
      ),
    );
  }
}

class _SparkPainter extends CustomPainter {
  _SparkPainter({required this.values, required this.colour});

  final List<double> values;
  final Color colour;

  @override
  void paint(Canvas canvas, Size size) {
    if (values.length < 2) return;
    final lo = values.reduce(math.min);
    final hi = values.reduce(math.max);
    final span = (hi - lo).abs() < .001 ? 1.0 : hi - lo;
    final dx = size.width / (values.length - 1);
    final path = Path();
    for (var i = 0; i < values.length; i++) {
      final y = size.height - ((values[i] - lo) / span) * (size.height - 4) - 2;
      final p = Offset(i * dx, y);
      if (i == 0) {
        path.moveTo(p.dx, p.dy);
      } else {
        path.lineTo(p.dx, p.dy);
      }
    }
    canvas.drawPath(
      path,
      Paint()
        ..color = colour
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.8
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round,
    );
    final lastY =
        size.height - ((values.last - lo) / span) * (size.height - 4) - 2;
    canvas.drawCircle(Offset(size.width, lastY), 2.5, Paint()..color = colour);
  }

  @override
  bool shouldRepaint(_SparkPainter old) =>
      old.values != values || old.colour != colour;
}
