import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/shake_detector.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_button.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_icons.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';
import 'package:measure_flutter/src/bug_report/ui/image_picker.dart';
import 'package:measure_flutter/src/bug_report/ui/send_button.dart';
import 'package:measure_flutter/src/logger/log_level.dart';
import 'package:measure_flutter/src/logger/logger.dart';
import 'package:measure_flutter/src/utils/id_provider.dart';

import '../../../measure_flutter.dart';
import '../../config/config_provider.dart';
import 'add_image_button.dart';
import 'bug_report_input.dart';
import 'bug_report_state.dart';
import 'screenshot_list_item.dart';

class BugReport extends StatefulWidget {
  final MsrAttachment? initialScreenshot;
  final Map<String, AttributeValue>? attributes;
  final BugReportTheme theme;
  final Logger logger;
  final ConfigProvider configProvider;
  final IdProvider idProvider;
  final ImagePickerWrapper imagePicker;
  final ShakeDetector shakeDetector;

  const BugReport({
    super.key,
    required this.logger,
    required this.configProvider,
    required this.idProvider,
    required this.imagePicker,
    required this.shakeDetector,
    this.initialScreenshot,
    this.attributes,
    this.theme = const BugReportTheme(),
  });

  @override
  State<StatefulWidget> createState() => _BugReportState();
}

class _BugReportState extends State<BugReport> {
  final TextEditingController textController = TextEditingController();
  late ScreenshotsState screenshotsState;
  bool _isLoadingImages = false;

  @override
  void initState() {
    super.initState();
    widget.shakeDetector.setBugReportFlowActive();
    screenshotsState = ScreenshotsState();
    screenshotsState.initializeWithScreenshot(widget.initialScreenshot);
  }

  @override
  void dispose() {
    _message?.remove();
    widget.shakeDetector.setBugReportFlowInactive();
    screenshotsState.dispose();
    super.dispose();
  }

  bool _shouldEnableSendButton() =>
      screenshotsState.hasScreenshots || textController.text.trim().isNotEmpty;

  OverlayEntry? _message;

  /// Shows [message] near the bottom of the screen for a moment.
  void _showMessage(String message) {
    _message?.remove();
    final palette = BugReportPalette.of(context, widget.theme);
    final entry = OverlayEntry(
      builder: (context) => Positioned(
        left: 24,
        right: 24,
        bottom: MediaQuery.paddingOf(context).bottom + 96,
        child: IgnorePointer(
          child: Semantics(
            liveRegion: true,
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
              decoration: BoxDecoration(
                color: palette.toastBackground,
                borderRadius: BorderRadius.circular(8),
              ),
              // Overlay entries sit outside the screen, so they need their
              // own text style instead of the app's fallback one.
              child: DefaultTextStyle(
                style: TextStyle(color: palette.toastText, fontSize: 14),
                child: Text(message),
              ),
            ),
          ),
        ),
      ),
    );
    _message = entry;
    Overlay.of(context).insert(entry);
    Future.delayed(const Duration(milliseconds: 1500), () {
      if (_message == entry) {
        entry.remove();
        _message = null;
      }
    });
  }

  void _trackBugReport() {
    final description = textController.text;
    final screenshots = screenshotsState.screenshots;
    final attributes = widget.attributes ?? {};

    // Let the user continue using the app, as
    // the track bug report method can take time to complete
    // as it needs to compress all images.
    Navigator.pop(context);

    Measure.instance.trackBugReport(
      description: description,
      attachments: screenshots,
      attributes: attributes,
    );
  }

  Future<void> _pickImageFromGallery() async {
    final limit = widget.configProvider.maxAttachmentsInBugReport;
    final remainingSlots = limit - screenshotsState.screenshots.length;

    if (remainingSlots == 0) {
      _showMessage('Maximum $limit screenshots allowed');
      return;
    }

    setState(() {
      _isLoadingImages = true;
    });

    try {
      final screenshots =
          await widget.imagePicker.pickImagesFromGallery(remainingSlots);
      if (screenshots.isNotEmpty) {
        screenshotsState.addScreenshots(screenshots);
      }
    } catch (e) {
      widget.logger.log(LogLevel.error, "Error picking images from gallery", e);
    } finally {
      if (mounted) {
        setState(() {
          _isLoadingImages = false;
        });
      }
    }
  }

  Widget _buildTopBar(BugReportPalette palette) {
    final canPop = Navigator.of(context).canPop();
    return Container(
      height: 56,
      decoration: BoxDecoration(
        border: Border(bottom: BorderSide(color: palette.divider, width: 0.5)),
      ),
      child: NavigationToolbar(
        centerMiddle: true,
        leading: canPop
            ? BugReportButton(
                onPressed: () => Navigator.of(context).maybePop(),
                semanticLabel: 'Back',
                child: Padding(
                  padding: const EdgeInsets.all(12),
                  child: BugReportIcon(
                    BugReportIconKind.back,
                    color: palette.text,
                    size: 24,
                  ),
                ),
              )
            : null,
        middle: Semantics(
          header: true,
          child: Text(
            widget.theme.text.appBarTitle,
            style: TextStyle(
              color: palette.text,
              fontSize: 18,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
        trailing: ListenableBuilder(
          listenable: Listenable.merge([screenshotsState, textController]),
          builder: (_, __) => SendButton(
            label: widget.theme.text.sendButton,
            palette: palette,
            onSend: _trackBugReport,
            enabled: _shouldEnableSendButton(),
          ),
        ),
      ),
    );
  }

  Widget _buildBody(BugReportPalette palette) {
    return LayoutBuilder(builder: (context, constraints) {
      final shouldHideBottom = constraints.maxHeight < 240;
      final maxBottomHeight = constraints.maxHeight * 0.3;
      return Column(
        children: [
          Expanded(
            child: BugReportInput(
              configProvider: widget.configProvider,
              controller: textController,
              placeholder: widget.theme.text.inputPlaceHolder,
              palette: palette,
            ),
          ),
          if (!shouldHideBottom) ...[
            ConstrainedBox(
              constraints: BoxConstraints(maxHeight: maxBottomHeight),
              child: ListenableBuilder(
                listenable: screenshotsState,
                builder: (context, _) => ListView.builder(
                  padding: const EdgeInsets.only(left: 8, right: 8),
                  scrollDirection: Axis.horizontal,
                  itemCount: screenshotsState.screenshots.length,
                  itemBuilder: (context, index) => ScreenshotListItem(
                    screenshot: screenshotsState.screenshots[index],
                    onDelete: () => screenshotsState.removeScreenshot(index),
                    palette: palette,
                  ),
                ),
              ),
            ),
            AddImageButton(
              label: widget.theme.text.addFromGalleryButton,
              palette: palette,
              onPressed: _pickImageFromGallery,
              isLoading: _isLoadingImages,
            ),
          ],
        ],
      );
    });
  }

  @override
  Widget build(BuildContext context) {
    final palette = BugReportPalette.of(context, widget.theme);
    final keyboardHeight = MediaQuery.viewInsetsOf(context).bottom;
    return AnnotatedRegion<SystemUiOverlayStyle>(
      value: (palette.brightness == Brightness.dark
              ? SystemUiOverlayStyle.light
              : SystemUiOverlayStyle.dark)
          .copyWith(statusBarColor: const Color(0x00000000)),
      child: ColoredBox(
        color: palette.background,
        child: DefaultTextStyle(
          style: TextStyle(
            color: palette.text,
            fontSize: 16,
            decoration: TextDecoration.none,
          ),
          child: Padding(
            padding: EdgeInsets.only(bottom: keyboardHeight),
            child: SafeArea(
              bottom: keyboardHeight == 0,
              child: Column(
                children: [
                  _buildTopBar(palette),
                  Expanded(child: _buildBody(palette)),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
