import 'dart:math' as math;

import 'package:flutter/widgets.dart';

/// Icons for the bug report screen, drawn in code. Icon fonts depend on how
/// the app sets up Material or Cupertino, so the screen cannot rely on them.
enum BugReportIconKind { back, close, photo }

class BugReportIcon extends StatelessWidget {
  final BugReportIconKind kind;
  final Color color;
  final double size;

  const BugReportIcon(this.kind,
      {super.key, required this.color, this.size = 20});

  @override
  Widget build(BuildContext context) {
    return CustomPaint(
      size: Size.square(size),
      painter: _IconPainter(kind, color),
    );
  }
}

class _IconPainter extends CustomPainter {
  final BugReportIconKind kind;
  final Color color;

  _IconPainter(this.kind, this.color);

  @override
  void paint(Canvas canvas, Size size) {
    final s = size.width;
    final paint = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = s * 0.09
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    switch (kind) {
      case BugReportIconKind.back:
        canvas.drawPath(
          Path()
            ..moveTo(s * 0.62, s * 0.18)
            ..lineTo(s * 0.3, s * 0.5)
            ..lineTo(s * 0.62, s * 0.82),
          paint,
        );
      case BugReportIconKind.close:
        canvas.drawLine(
            Offset(s * 0.25, s * 0.25), Offset(s * 0.75, s * 0.75), paint);
        canvas.drawLine(
            Offset(s * 0.75, s * 0.25), Offset(s * 0.25, s * 0.75), paint);
      case BugReportIconKind.photo:
        final frame = RRect.fromRectAndRadius(
          Rect.fromLTRB(s * 0.1, s * 0.18, s * 0.9, s * 0.82),
          Radius.circular(s * 0.12),
        );
        canvas.drawRRect(frame, paint);
        canvas.drawCircle(Offset(s * 0.34, s * 0.4), s * 0.07, paint);
        canvas.drawPath(
          Path()
            ..moveTo(s * 0.14, s * 0.74)
            ..lineTo(s * 0.4, s * 0.52)
            ..lineTo(s * 0.58, s * 0.66)
            ..lineTo(s * 0.7, s * 0.56)
            ..lineTo(s * 0.86, s * 0.7),
          paint,
        );
    }
  }

  @override
  bool shouldRepaint(_IconPainter old) =>
      old.kind != kind || old.color != color;
}

/// A spinning arc shown while images load.
class BugReportSpinner extends StatefulWidget {
  final Color color;
  final double size;

  const BugReportSpinner({super.key, required this.color, this.size = 16});

  @override
  State<BugReportSpinner> createState() => _BugReportSpinnerState();
}

class _BugReportSpinnerState extends State<BugReportSpinner>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 900),
  )..repeat();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return RotationTransition(
      turns: _controller,
      child: CustomPaint(
        size: Size.square(widget.size),
        painter: _ArcPainter(widget.color),
      ),
    );
  }
}

class _ArcPainter extends CustomPainter {
  final Color color;

  _ArcPainter(this.color);

  @override
  void paint(Canvas canvas, Size size) {
    final stroke = size.width * 0.14;
    canvas.drawArc(
      Rect.fromLTWH(
          stroke / 2, stroke / 2, size.width - stroke, size.height - stroke),
      0,
      math.pi * 1.5,
      false,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = stroke
        ..strokeCap = StrokeCap.round,
    );
  }

  @override
  bool shouldRepaint(_ArcPainter old) => old.color != color;
}
