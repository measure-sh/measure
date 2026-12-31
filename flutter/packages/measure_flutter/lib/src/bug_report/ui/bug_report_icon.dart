import 'package:flutter/widgets.dart';

enum BugReportIconType { back, close, image }

/// The icons of the bug report screen. They are drawn in code because the icon
/// fonts belong to Material and Cupertino.
class BugReportIcon extends StatelessWidget {
  final BugReportIconType type;
  final Color color;
  final double size;

  const BugReportIcon(this.type, {super.key, required this.color, this.size = 24});

  @override
  Widget build(BuildContext context) {
    final icon = CustomPaint(size: Size.square(size), painter: _IconPainter(type, color));
    if (type == BugReportIconType.back && Directionality.of(context) == TextDirection.rtl) {
      return Transform.flip(flipX: true, child: icon);
    }
    return icon;
  }
}

class _IconPainter extends CustomPainter {
  final BugReportIconType type;
  final Color color;

  const _IconPainter(this.type, this.color);

  @override
  void paint(Canvas canvas, Size size) {
    // The paths are laid out on a 24 by 24 grid.
    canvas.scale(size.width / 24);
    final path = switch (type) {
      BugReportIconType.back => Path()
        ..moveTo(20, 12)
        ..lineTo(5, 12)
        ..moveTo(12, 5)
        ..lineTo(5, 12)
        ..lineTo(12, 19),
      BugReportIconType.close => Path()
        ..moveTo(6, 6)
        ..lineTo(18, 18)
        ..moveTo(18, 6)
        ..lineTo(6, 18),
      BugReportIconType.image => Path()
        ..addRRect(RRect.fromLTRBR(3, 4, 21, 20, const Radius.circular(2)))
        ..addOval(Rect.fromCircle(center: const Offset(8.5, 9), radius: 1.5))
        ..moveTo(4, 18)
        ..lineTo(10, 13)
        ..lineTo(13, 15.5)
        ..lineTo(16, 12.5)
        ..lineTo(20.5, 17),
    };
    // Drawn as one path, so overlapping lines do not darken a see-through color.
    canvas.drawPath(
      path,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2,
    );
  }

  @override
  bool shouldRepaint(_IconPainter oldDelegate) =>
      oldDelegate.type != type || oldDelegate.color != color;
}
