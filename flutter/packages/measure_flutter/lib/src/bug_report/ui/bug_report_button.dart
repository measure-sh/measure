import 'package:flutter/widgets.dart';

/// Smallest width and height of anything that can be tapped on the screen.
const double _minTouchSize = 48;

/// A button with a screen reader label and a large enough touch area.
class BugReportButton extends StatefulWidget {
  final String label;

  /// Called on tap. The button is disabled when this is null.
  final VoidCallback? onPressed;
  final Widget child;

  const BugReportButton({
    super.key,
    required this.label,
    required this.onPressed,
    required this.child,
  });

  @override
  State<BugReportButton> createState() => _BugReportButtonState();
}

class _BugReportButtonState extends State<BugReportButton> {
  bool _isPressed = false;

  void _setPressed(bool isPressed) {
    if (_isPressed != isPressed) setState(() => _isPressed = isPressed);
  }

  @override
  Widget build(BuildContext context) {
    final onPressed = widget.onPressed;
    final isEnabled = onPressed != null;
    return Semantics(
      container: true,
      button: true,
      enabled: isEnabled,
      label: widget.label,
      onTap: onPressed,
      excludeSemantics: true,
      child: FocusableActionDetector(
        enabled: isEnabled,
        mouseCursor: isEnabled ? SystemMouseCursors.click : MouseCursor.defer,
        actions: {
          ActivateIntent: CallbackAction<ActivateIntent>(onInvoke: (_) => onPressed?.call()),
        },
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: onPressed,
          onTapDown: isEnabled ? (_) => _setPressed(true) : null,
          onTapUp: isEnabled ? (_) => _setPressed(false) : null,
          onTapCancel: isEnabled ? () => _setPressed(false) : null,
          child: ConstrainedBox(
            constraints: const BoxConstraints(
              minWidth: _minTouchSize,
              minHeight: _minTouchSize,
            ),
            child: Opacity(opacity: _isPressed ? 0.5 : 1, child: widget.child),
          ),
        ),
      ),
    );
  }
}
