import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:measure_flutter/measure_flutter.dart';
import 'package:measure_flutter/src/bug_report/ui/add_image_button.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_input.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';
import 'package:measure_flutter/src/bug_report/ui/screenshot_list_item.dart';
import 'package:measure_flutter/src/bug_report/ui/send_button.dart';
import 'package:measure_flutter/src/logger/logger.dart';

import '../utils/fake_config_provider.dart';
import '../utils/fake_id_provider.dart';
import '../utils/fake_image_picker_wrapper.dart';
import '../utils/fake_measure.dart';
import '../utils/fake_shake_detector.dart';
import '../utils/noop_logger.dart';

void main() {
  group('BugReport Widget Tests', () {
    final Logger logger = NoopLogger();
    late FakeMeasure fakeMeasure;
    late FakeConfigProvider configProvider;

    setUp(() {
      fakeMeasure = FakeMeasure();
      configProvider = FakeConfigProvider();
    });

    tearDown(() {
      fakeMeasure.clear();
    });

    Widget createBugReportApp({
      MsrAttachment? screenshot,
      List<MsrAttachment>? screenshots,
      Map<String, AttributeValue>? attributes,
      BugReportTheme? theme,
      Brightness systemBrightness = Brightness.light,
      FakeImagePickerWrapper? imagePicker,
    }) {
      // If multiple screenshots provided, use only the first one as initial screenshot
      // since BugReport only accepts single initial screenshot
      final initialScreenshot = screenshots?.isNotEmpty == true ? screenshots!.first : screenshot;

      return WidgetsApp(
        color: const Color(0xFFFFFFFF),
        builder: (context, _) => MediaQuery(
          data: MediaQuery.of(context).copyWith(platformBrightness: systemBrightness),
          child: Overlay.wrap(
            child: BugReport(
              initialScreenshot: initialScreenshot,
              attributes: attributes,
              theme: theme ?? const BugReportTheme(),
              logger: logger,
              configProvider: configProvider,
              idProvider: FakeIdProvider(),
              imagePicker: imagePicker ?? FakeImagePickerWrapper(),
              shakeDetector: FakeShakeDetector(),
            ),
          ),
        ),
      );
    }

    testWidgets('initializes with empty state', (tester) async {
      await tester.pumpWidget(createBugReportApp());

      expect(find.text('Report a Bug'), findsOneWidget);
      expect(find.text('Send'), findsOneWidget);
      expect(find.text('Add from Gallery'), findsOneWidget);
      expect(find.byType(BugReportInput), findsOneWidget);
      expect(find.byType(ListView), findsOneWidget);
    });

    testWidgets('send button is disabled in empty state', (tester) async {
      await tester.pumpWidget(createBugReportApp());

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNull);
    });

    testWidgets('initializes with initial screenshot', (tester) async {
      final initialScreenshot = MsrAttachment(
        name: 'initial.png',
        path: '/fake/path/initial.png',
        type: AttachmentType.screenshot,
        id: 'initial',
        size: 100,
      );

      await tester.pumpWidget(createBugReportApp(screenshot: initialScreenshot));

      expect(find.byType(ScreenshotListItem), findsOneWidget);
    });

    testWidgets('send button enables when text is entered', (tester) async {
      await tester.pumpWidget(createBugReportApp());

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNull);

      await tester.enterText(find.byType(EditableText), 'Bug description');
      await tester.pump();

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNotNull);
    });

    testWidgets('send button disables when text is cleared', (tester) async {
      await tester.pumpWidget(createBugReportApp());

      await tester.enterText(find.byType(EditableText), 'Bug description');
      await tester.pump();

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNotNull);

      await tester.enterText(find.byType(EditableText), '');
      await tester.pump();

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNull);
    });

    testWidgets('send button disables with only whitespace', (tester) async {
      await tester.pumpWidget(createBugReportApp());

      await tester.enterText(find.byType(EditableText), '   ');
      await tester.pump();

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNull);
    });

    testWidgets('can send with only screenshot, no text', (tester) async {
      final initialScreenshot = MsrAttachment(
        name: 'initial.png',
        path: '/fake/path/initial.png',
        type: AttachmentType.screenshot,
        id: 'initial',
        size: 100,
      );

      await tester.pumpWidget(createBugReportApp(screenshot: initialScreenshot));

      expect(tester.widget<SendButton>(find.byType(SendButton)).onSend, isNotNull);
    });

    testWidgets('closes screen after sending bug report', (tester) async {
      await tester.pumpWidget(
        WidgetsApp(
          color: const Color(0xFFFFFFFF),
          pageRouteBuilder: <T>(settings, builder) => PageRouteBuilder<T>(
            settings: settings,
            pageBuilder: (context, _, __) => builder(context),
          ),
          home: Builder(
            builder: (context) => GestureDetector(
              onTap: () => Navigator.push(
                context,
                PageRouteBuilder<void>(
                  pageBuilder: (_, __, ___) => BugReport(
                    logger: logger,
                    configProvider: configProvider,
                    idProvider: FakeIdProvider(),
                    imagePicker: FakeImagePickerWrapper(),
                    shakeDetector: FakeShakeDetector(),
                  ),
                ),
              ),
              child: const Text('Open Bug Report'),
            ),
          ),
        ),
      );

      await tester.tap(find.text('Open Bug Report'));
      await tester.pumpAndSettle();

      expect(find.text('Report a Bug'), findsOneWidget);

      await tester.enterText(find.byType(EditableText), 'Test bug');
      await tester.pump();

      await tester.tap(find.byType(SendButton));
      await tester.pumpAndSettle();

      expect(find.text('Report a Bug'), findsNothing);
      expect(find.text('Open Bug Report'), findsOneWidget);
    });

    testWidgets('shows add image button when height allows', (tester) async {
      await tester.pumpWidget(createBugReportApp());

      expect(find.byType(AddImageButton), findsOneWidget);
    });

    testWidgets('hides bottom section when height is too small', (tester) async {
      await tester.binding.setSurfaceSize(const Size(400, 200));

      await tester.pumpWidget(createBugReportApp());

      expect(find.byType(AddImageButton), findsNothing);

      await tester.binding.setSurfaceSize(null);
    });

    testWidgets('follows the system brightness', (tester) async {
      await tester.pumpWidget(createBugReportApp(systemBrightness: Brightness.dark));
      expect(
        tester.widget<BugReportInput>(find.byType(BugReportInput)).palette.background,
        const Color(0xFF121212),
      );

      await tester.pumpWidget(createBugReportApp(systemBrightness: Brightness.light));
      expect(
        tester.widget<BugReportInput>(find.byType(BugReportInput)).palette.background,
        const Color(0xFFFFFFFF),
      );
    });

    testWidgets('leaves the navigation bar as the app set it', (tester) async {
      for (final brightness in Brightness.values) {
        await tester.pumpWidget(createBugReportApp(systemBrightness: brightness));
        await tester.pump();

        final style = SystemChrome.latestStyle!;
        expect(style.statusBarIconBrightness, isNot(brightness));
        expect(style.systemNavigationBarColor, isNull);
        expect(style.systemNavigationBarIconBrightness, isNull);
      }
    });

    testWidgets('uses custom colors and brightness if provided', (tester) async {
      const colors = BugReportColors(
        primaryColor: Color(0xFF9C27B0),
        backgroundColor: Color(0xFF101820),
        textColor: Color(0xFFFEE715),
        secondaryTextColor: Color(0xFFAAAAAA),
        borderColor: Color(0xFF00FF00),
        brightness: Brightness.dark,
      );

      await tester.pumpWidget(createBugReportApp(theme: const BugReportTheme(colors: colors)));

      final BugReportPalette palette =
          tester.widget<BugReportInput>(find.byType(BugReportInput)).palette;
      expect(palette.button, colors.primaryColor);
      expect(palette.background, colors.backgroundColor);
      expect(palette.text, colors.textColor);
      expect(palette.secondaryText, colors.secondaryTextColor);
      expect(palette.outline, colors.borderColor);
      expect(palette.screenshotBorder, colors.borderColor);
      expect(palette.brightness, Brightness.dark);
    });

    testWidgets('uses custom text from theme if provided', (tester) async {
      const customTheme = BugReportTheme(
        text: BugReportText(
          appBarTitle: 'Custom Bug Report',
          sendButton: 'Custom Send Report',
          inputPlaceHolder: 'Custom enter bug details here...',
          addFromGalleryButton: 'Custom add Images',
        ),
      );

      await tester.pumpWidget(createBugReportApp(theme: customTheme));

      // Verify custom text is displayed
      expect(find.text('Custom Bug Report'), findsOneWidget);
      expect(find.text('Custom Send Report'), findsOneWidget);
      expect(find.text('Custom enter bug details here...'), findsOneWidget);
      expect(find.text('Custom add Images'), findsOneWidget);
    });

    testWidgets('shows loading state when picking images', (tester) async {
      final fakeImagePicker = FakeImagePickerWrapper();
      fakeImagePicker.delay = const Duration(milliseconds: 100);

      await tester.pumpWidget(createBugReportApp(imagePicker: fakeImagePicker));

      // Initially should show normal button
      expect(find.text('Add from Gallery'), findsOneWidget);
      expect(find.text('Loading...'), findsNothing);

      // Tap the add image button
      await tester.tap(find.byType(AddImageButton));
      await tester.pump(); // Trigger the loading state

      // Should now show loading state
      expect(find.text('Loading...'), findsOneWidget);
      expect(find.text('Add from Gallery'), findsNothing);

      // Verify button is disabled during loading
      final addImageButton = tester.widget<AddImageButton>(find.byType(AddImageButton));
      expect(addImageButton.isLoading, isTrue);

      // Wait for the async operation to complete
      await tester.pumpAndSettle();

      // Should return to normal state after completion
      expect(find.text('Add from Gallery'), findsOneWidget);
      expect(find.text('Loading...'), findsNothing);
    });

    testWidgets('shows a message when the screenshot limit is reached', (tester) async {
      final screenshots = List.generate(
        configProvider.maxAttachmentsInBugReport - 1,
        (i) => MsrAttachment(
          name: '$i.png',
          path: '/fake/path/$i.png',
          type: AttachmentType.screenshot,
          id: '$i',
          size: 100,
        ),
      );
      final imagePicker = FakeImagePickerWrapper()..resultImages = screenshots;
      await tester.pumpWidget(createBugReportApp(
        screenshot: screenshots.first,
        imagePicker: imagePicker,
      ));
      await tester.tap(find.byType(AddImageButton));
      await tester.pumpAndSettle();

      await tester.tap(find.byType(AddImageButton));
      await tester.pump();

      expect(
        find.text('Maximum ${configProvider.maxAttachmentsInBugReport} screenshots allowed'),
        findsOneWidget,
      );
    });

    testWidgets('labels the buttons and the description for screen readers', (tester) async {
      final semantics = tester.ensureSemantics();
      await tester.pumpWidget(createBugReportApp());

      expect(
        tester.getSemantics(find.byType(SendButton)),
        isSemantics(label: 'Send', isButton: true, hasEnabledState: true, isEnabled: false),
      );
      expect(
        tester.getSemantics(find.byType(EditableText)),
        isSemantics(label: 'Briefly describe the issue you are facing', isTextField: true),
      );
      await expectLater(tester, meetsGuideline(androidTapTargetGuideline));
      semantics.dispose();
    });

    testWidgets('opens the keyboard when a screen reader taps the description', (tester) async {
      final semantics = tester.ensureSemantics();
      await tester.pumpWidget(createBugReportApp());

      tester.semantics.tap(
        find.semantics.byLabel('Briefly describe the issue you are facing'),
      );
      await tester.pump();

      expect(tester.testTextInput.isVisible, isTrue);
      semantics.dispose();
    });

    testWidgets('shows selection handles after a long press', (tester) async {
      await tester.pumpWidget(createBugReportApp());
      await tester.enterText(find.byType(EditableText), 'crash on checkout');
      await tester.pump();

      await tester.longPressAt(
        tester.getTopLeft(find.byType(EditableText)) + const Offset(20, 10),
      );
      await tester.pumpAndSettle();

      final field = tester.state<EditableTextState>(find.byType(EditableText));
      expect(field.widget.controller.selection, const TextSelection(baseOffset: 0, extentOffset: 5));
      final handles = find.byWidgetPredicate((widget) =>
          widget is DecoratedBox &&
          widget.decoration is BoxDecoration &&
          (widget.decoration as BoxDecoration).color == field.widget.cursorColor);
      expect(handles, findsNWidgets(2));

      await tester.drag(handles.last, const Offset(1000, 0));
      await tester.pumpAndSettle();
      expect(field.widget.controller.selection, const TextSelection(baseOffset: 0, extentOffset: 17));
    });

    for (final platform in [TargetPlatform.android, TargetPlatform.iOS]) {
      testWidgets('copies and pastes the description on $platform', (tester) async {
        debugDefaultTargetPlatformOverride = platform;
        String? clipboard;
        tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
          SystemChannels.platform,
          (call) async => switch (call.method) {
            'Clipboard.setData' => clipboard = call.arguments['text'] as String,
            'Clipboard.getData' => {'text': clipboard},
            'Clipboard.hasStrings' => {'value': true},
            _ => null,
          },
        );
        await tester.binding.setSurfaceSize(const Size(320, 640));
        await tester.pumpWidget(createBugReportApp());
        await tester.enterText(find.byType(EditableText), 'crash');
        await tester.pump();

        final field = tester.state<EditableTextState>(find.byType(EditableText));
        final controller = field.widget.controller;
        controller.selection = const TextSelection(baseOffset: 0, extentOffset: 5);
        field.showToolbar();
        await tester.pumpAndSettle();
        await tester.tap(find.text('Copy'));
        await tester.pumpAndSettle();
        expect(clipboard, 'crash');

        controller.selection = const TextSelection.collapsed(offset: 5);
        field.showToolbar();
        await tester.pumpAndSettle();
        await tester.tap(find.text('Paste'));
        await tester.pumpAndSettle();
        expect(controller.text, 'crashcrash');

        await tester.binding.setSurfaceSize(null);
        debugDefaultTargetPlatformOverride = null;
      });
    }
  });
}
