import 'package:flutter/widgets.dart';

import 'bug_report_theme.dart';

/// The colors the bug report screen draws with. The screen does not read the
/// app's Material or Cupertino theme, so it follows the device's light or
/// dark setting and takes the accent from [BugReportColors.primaryColor].
@immutable
class BugReportPalette {
  final Brightness brightness;
  final Color background;
  final Color text;
  final Color secondaryText;
  final Color divider;
  final Color primary;
  final Color toastBackground;
  final Color toastText;

  const BugReportPalette._({
    required this.brightness,
    required this.background,
    required this.text,
    required this.secondaryText,
    required this.divider,
    required this.primary,
    required this.toastBackground,
    required this.toastText,
  });

  factory BugReportPalette.of(BuildContext context, BugReportTheme theme) {
    final dark = MediaQuery.platformBrightnessOf(context) == Brightness.dark;
    if (dark) {
      return BugReportPalette._(
        brightness: Brightness.dark,
        background: const Color(0xFF121212),
        text: const Color(0xFFF2F2F7),
        secondaryText: const Color(0xFF9A9AA0),
        divider: const Color(0x29FFFFFF),
        primary: theme.colors.primaryColor ?? const Color(0xFF60A5FA),
        toastBackground: const Color(0xFFF2F2F7),
        toastText: const Color(0xFF1C1C1E),
      );
    }
    return BugReportPalette._(
      brightness: Brightness.light,
      background: const Color(0xFFFFFFFF),
      text: const Color(0xFF1C1C1E),
      secondaryText: const Color(0xFF6B6B70),
      divider: const Color(0x1F000000),
      primary: theme.colors.primaryColor ?? const Color(0xFF2563EB),
      toastBackground: const Color(0xFF2C2C2E),
      toastText: const Color(0xFFF2F2F7),
    );
  }
}
