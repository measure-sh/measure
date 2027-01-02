import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/shake_detector.dart';
import 'package:measure_flutter/src/bug_report/ui/image_picker.dart';
import 'package:measure_flutter/src/bug_report/ui/send_button.dart';
import 'package:measure_flutter/src/logger/log_level.dart';
import 'package:measure_flutter/src/logger/logger.dart';
import 'package:measure_flutter/src/utils/id_provider.dart';

import '../../../measure_flutter.dart';
import '../../config/config_provider.dart';
import 'add_image_button.dart';
import 'bug_report_button.dart';
import 'bug_report_icon.dart';
import 'bug_report_input.dart';
import 'bug_report_palette.dart';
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
  String? _message;

  @override
  void initState() {
    super.initState();
    widget.shakeDetector.setBugReportFlowActive();
    screenshotsState = ScreenshotsState();
    screenshotsState.initializeWithScreenshot(widget.initialScreenshot);
  }

  @override
  void dispose() {
    widget.shakeDetector.setBugReportFlowInactive();
    screenshotsState.dispose();
    textController.dispose();
    super.dispose();
  }

  bool _shouldEnableSendButton() =>
      screenshotsState.hasScreenshots || textController.text.trim().isNotEmpty;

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
      setState(() => _message = 'Maximum $limit screenshots allowed');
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

  void _removeScreenshot(int index) {
    screenshotsState.removeScreenshot(index);
    setState(() => _message = null);
  }

  Widget _buildHeader(BugReportPalette palette) {
    final canGoBack = ModalRoute.of(context)?.impliesAppBarDismissal ?? false;
    return SizedBox(
      height: 64,
      child: NavigationToolbar(
        leading: canGoBack
            ? BugReportButton(
                label: 'Back',
                onPressed: () => Navigator.maybePop(context),
                child: Center(
                  widthFactor: 1,
                  child: BugReportIcon(BugReportIconType.back, color: palette.text),
                ),
              )
            : null,
        middle: Semantics(
          container: true,
          header: true,
          child: Text(
            widget.theme.text.appBarTitle,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: palette.text,
              fontSize: 18,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
        trailing: ListenableBuilder(
          listenable: Listenable.merge([screenshotsState, textController]),
          builder: (context, _) => SendButton(
            text: widget.theme.text.sendButton,
            palette: palette,
            onSend: _shouldEnableSendButton() ? _trackBugReport : null,
          ),
        ),
      ),
    );
  }

  Widget _buildBody(BugReportPalette palette) {
    return LayoutBuilder(builder: (context, constraints) {
      final shouldHideBottom = constraints.maxHeight < 240;
      final maxBottomHeight = constraints.maxHeight * 0.3;
      final message = _message;
      return Column(
        children: [
          Expanded(
            child: BugReportInput(
              controller: textController,
              placeholder: widget.theme.text.inputPlaceHolder,
              maxLength: widget.configProvider.maxDescriptionLengthInBugReport,
              palette: palette,
            ),
          ),
          if (!shouldHideBottom) ...[
            ConstrainedBox(
              constraints: BoxConstraints(maxHeight: maxBottomHeight),
              child: ListenableBuilder(
                listenable: screenshotsState,
                builder: (context, _) {
                  return ListView.builder(
                    padding: const EdgeInsets.symmetric(horizontal: 8),
                    scrollDirection: Axis.horizontal,
                    itemCount: screenshotsState.screenshots.length,
                    itemBuilder: (context, index) => ScreenshotListItem(
                      screenshot: screenshotsState.screenshots[index],
                      palette: palette,
                      onDelete: () => _removeScreenshot(index),
                    ),
                  );
                },
              ),
            ),
            if (message != null)
              Padding(
                padding: const EdgeInsets.only(top: 12),
                child: Semantics(
                  liveRegion: true,
                  child: Text(
                    message,
                    style: TextStyle(color: palette.secondaryText, fontSize: 14),
                  ),
                ),
              ),
            AddImageButton(
              text: widget.theme.text.addFromGalleryButton,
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
    final palette = BugReportPalette.of(context, widget.theme.colors);
    final isDark = palette.brightness == Brightness.dark;
    return AnnotatedRegion<SystemUiOverlayStyle>(
      // SystemUiOverlayStyle.light and dark also turn the navigation bar black,
      // and it stays black after this screen closes.
      value: SystemUiOverlayStyle(
        statusBarColor: const Color(0x00000000),
        statusBarBrightness: palette.brightness,
        statusBarIconBrightness: isDark ? Brightness.light : Brightness.dark,
      ),
      child: ColoredBox(
        color: palette.background,
        child: DefaultTextStyle(
          style: const TextStyle(decoration: TextDecoration.none),
          child: Padding(
            padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
            child: SafeArea(
              child: Column(
                children: [
                  _buildHeader(palette),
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
