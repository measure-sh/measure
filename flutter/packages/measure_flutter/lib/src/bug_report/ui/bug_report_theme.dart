import 'package:flutter/widgets.dart';

/// Text configuration for customizing the bug report UI labels and messages.
/// 
/// [BugReportText] allows you to customize all user-facing text in the
/// bug report widget to match your app's tone or support localization.
/// 
/// **Example:**
/// ```dart
/// final customText = BugReportText(
///   appBarTitle: 'Send Feedback',
///   sendButton: 'Submit',
///   inputPlaceHolder: 'Tell us what went wrong...',
///   addFromGalleryButton: 'Add Image',
/// );
/// ```
@immutable
class BugReportText {
  final String appBarTitle;
  final String sendButton;
  final String inputPlaceHolder;
  final String addFromGalleryButton;

  const BugReportText({
    this.appBarTitle = 'Report a Bug',
    this.sendButton = 'Send',
    this.inputPlaceHolder = 'Briefly describe the issue you are facing',
    this.addFromGalleryButton = 'Add from Gallery',
  });

  BugReportText copyWith({
    String? appBarTitle,
    String? sendButton,
    String? inputPlaceHolder,
    String? addFromGalleryButton,
    String? maxScreenshotsMessage,
  }) {
    return BugReportText(
      appBarTitle: appBarTitle ?? this.appBarTitle,
      sendButton: sendButton ?? this.sendButton,
      inputPlaceHolder: inputPlaceHolder ?? this.inputPlaceHolder,
      addFromGalleryButton: addFromGalleryButton ?? this.addFromGalleryButton,
    );
  }

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is BugReportText &&
          runtimeType == other.runtimeType &&
          appBarTitle == other.appBarTitle &&
          sendButton == other.sendButton &&
          inputPlaceHolder == other.inputPlaceHolder &&
          addFromGalleryButton == other.addFromGalleryButton;

  @override
  int get hashCode => Object.hash(
        appBarTitle,
        sendButton,
        inputPlaceHolder,
        addFromGalleryButton,
      );
}

/// Color configuration for customizing the bug report UI appearance.
///
/// The screen has a light and a dark palette and follows the system setting.
/// Set [brightness] if your app does not follow the system, and any of the
/// colors to replace the default one.
///
/// **Example:**
/// ```dart
/// final customColors = BugReportColors(
///   primaryColor: Color(0xFF1565C0),
///   brightness: Brightness.light,
/// );
/// ```
@immutable
class BugReportColors {
  /// Color of the buttons and the text cursor. Defaults to the text color.
  final Color? primaryColor;

  /// Color behind the whole screen.
  final Color? backgroundColor;

  /// Color of the title and the description.
  final Color? textColor;

  /// Color of the placeholder and of messages.
  final Color? secondaryTextColor;

  /// Color of the outlines around the gallery button and the screenshots.
  final Color? borderColor;

  /// Which palette to use. Defaults to the system setting.
  final Brightness? brightness;

  const BugReportColors({
    this.primaryColor,
    this.backgroundColor,
    this.textColor,
    this.secondaryTextColor,
    this.borderColor,
    this.brightness,
  });

  BugReportColors copyWith({
    Color? primaryColor,
    Color? backgroundColor,
    Color? textColor,
    Color? secondaryTextColor,
    Color? borderColor,
    Brightness? brightness,
  }) {
    return BugReportColors(
      primaryColor: primaryColor ?? this.primaryColor,
      backgroundColor: backgroundColor ?? this.backgroundColor,
      textColor: textColor ?? this.textColor,
      secondaryTextColor: secondaryTextColor ?? this.secondaryTextColor,
      borderColor: borderColor ?? this.borderColor,
      brightness: brightness ?? this.brightness,
    );
  }

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is BugReportColors &&
          runtimeType == other.runtimeType &&
          primaryColor == other.primaryColor &&
          backgroundColor == other.backgroundColor &&
          textColor == other.textColor &&
          secondaryTextColor == other.secondaryTextColor &&
          borderColor == other.borderColor &&
          brightness == other.brightness;

  @override
  int get hashCode => Object.hash(
        primaryColor,
        backgroundColor,
        textColor,
        secondaryTextColor,
        borderColor,
        brightness,
      );
}

/// Complete theme configuration for the bug report UI.
/// 
/// [BugReportTheme] combines text and color customizations to provide
/// a complete theming solution for the bug report widget.
/// 
/// **Example:**
/// ```dart
/// final customTheme = BugReportTheme(
///   text: BugReportText(
///     appBarTitle: 'Report Issue',
///     sendButton: 'Submit Report',
///   ),
///   colors: BugReportColors(
///     primaryColor: Color(0xFF1565C0),
///   ),
/// );
/// 
/// // Use in bug report widget
/// Navigator.push(
///   context,
///   MaterialPageRoute(
///     builder: (context) => Measure.instance.createBugReportWidget(
///       theme: customTheme,
///     ),
///   ),
/// );
/// ```
@immutable
class BugReportTheme {
  final BugReportText text;
  final BugReportColors colors;

  const BugReportTheme({
    this.text = const BugReportText(),
    this.colors = const BugReportColors(),
  });

  BugReportTheme copyWith({
    BugReportText? text,
    BugReportColors? colors,
  }) {
    return BugReportTheme(
      text: text ?? this.text,
      colors: colors ?? this.colors,
    );
  }

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is BugReportTheme &&
          runtimeType == other.runtimeType &&
          text == other.text &&
          colors == other.colors;

  @override
  int get hashCode => Object.hash(text, colors);
}
