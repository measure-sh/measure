import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_theme.dart';

/// The colors the bug report screen is drawn with. The defaults match the
/// native Android bug report screen.
class BugReportPalette {
  final Brightness brightness;
  final Color background;
  final Color text;
  final Color secondaryText;
  final Color disabled;
  final Color button;
  final Color outline;
  final Color screenshotBorder;
  final Color closeButtonBackground;

  const BugReportPalette._({
    required this.brightness,
    required this.background,
    required this.text,
    required this.secondaryText,
    required this.disabled,
    required this.button,
    required this.outline,
    required this.screenshotBorder,
    required this.closeButtonBackground,
  });

  factory BugReportPalette.of(BuildContext context, BugReportColors colors) {
    final brightness = colors.brightness ?? MediaQuery.platformBrightnessOf(context);
    final isDark = brightness == Brightness.dark;
    final text = colors.textColor ??
        (isDark ? const Color(0xDEFFFFFF) : const Color(0xDE000000));
    final primary = colors.primaryColor;
    return BugReportPalette._(
      brightness: brightness,
      background: colors.backgroundColor ??
          (isDark ? const Color(0xFF121212) : const Color(0xFFFFFFFF)),
      text: text,
      secondaryText: colors.secondaryTextColor ??
          (isDark ? const Color(0x99FFFFFF) : const Color(0x99000000)),
      disabled: primary?.withAlpha(0x66) ??
          (isDark ? const Color(0x40828282) : const Color(0x61000000)),
      button: primary ?? text,
      outline: colors.borderColor ??
          (isDark ? const Color(0x1FFFFFFF) : const Color(0x1F000000)),
      screenshotBorder: colors.borderColor ??
          (isDark ? const Color(0x66575757) : const Color(0x7ABBBBBB)),
      closeButtonBackground:
          isDark ? const Color(0xFF4B4B4B) : const Color(0xFFCDCDCD),
    );
  }
}
