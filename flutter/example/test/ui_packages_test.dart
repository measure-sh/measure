// ignore_for_file: deprecated_member_use, implementation_imports

import 'package:cupertino_ui/cupertino_ui.dart';
import 'package:flutter/material.dart' as old;
import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:measure_flutter/measure_flutter.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report.dart';
import 'package:measure_flutter/src/config/screenshot_mask_level.dart';
import 'package:measure_flutter/src/gestures/msr_gesture_detector.dart';
import 'package:measure_flutter/src/screenshot/screenshot_mask.dart';

import '../../packages/measure_flutter/test/utils/fake_config_provider.dart';
import '../../packages/measure_flutter/test/utils/fake_id_provider.dart';
import '../../packages/measure_flutter/test/utils/fake_image_picker_wrapper.dart';
import '../../packages/measure_flutter/test/utils/fake_shake_detector.dart';
import '../../packages/measure_flutter/test/utils/noop_logger.dart';

void main() {
  testWidgets('captures target and label of clicked widgets', (tester) async {
    final clicks = <(String, String?)>[];
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: MsrGestureDetector(
          onClick: (data, _, __) async => clicks.add((data.target, data.label)),
          onLongClick: (_, __, ___) async {},
          onScroll: (_) async {},
          layoutSnapshotWidgetFilter: const {},
          child: Column(children: [
            TextButton(onPressed: () {}, child: const Text('Send')),
            CupertinoButton(onPressed: () {}, child: const Text('Cancel')),
            const ListTile(title: Text('Profile')),
            Slider(value: 0, onChanged: (_) {}),
            const TextField(decoration: InputDecoration(hintText: 'Name')),
          ]),
        ),
      ),
    ));

    for (final type in [TextButton, CupertinoButton, ListTile, Slider, TextField]) {
      await tester.tap(find.byType(type));
      await tester.pump(const Duration(seconds: 1));
    }

    expect(clicks, [
      ('GestureDetector', 'Send'),
      ('CupertinoButton', 'Cancel'),
      ('ListTile', 'Profile'),
      ('Slider', null),
      ('TextField', null),
    ]);
  });

  testWidgets('captures material_ui and Flutter widgets in one snapshot', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: old.Material(
          child: Column(children: [
            TextButton(onPressed: () {}, child: const Text('new')),
            old.TextButton(onPressed: () {}, child: const Text('old')),
            CupertinoButton(onPressed: () {}, child: const Text('new')),
            DropdownButton<String>(items: const [], onChanged: (_) {}),
          ]),
        ),
      ),
    ));

    final snapshot = LayoutSnapshotCapture.capture(
      tester.element(find.byType(Column)),
      devicePixelRatio: 1,
    )!
        .snapshot;

    expect(snapshot.children.map((node) => (node.label, node.type)), [
      ('TextButton', 'button'),
      ('TextButton', 'button'),
      ('CupertinoButton', 'button'),
      ('DropdownButton', 'dropdown'),
    ]);
  });

  testWidgets('masks sensitive fields at every level', (tester) async {
    final boundaryKey = GlobalKey();
    await tester.pumpWidget(MaterialApp(
      home: Scaffold(
        body: RepaintBoundary(
          key: boundaryKey,
          child: const Column(children: [
            TextField(key: Key('name')),
            TextField(key: Key('password'), obscureText: true),
            CupertinoTextField(key: Key('city')),
            CupertinoTextField(key: Key('email'), keyboardType: TextInputType.emailAddress),
          ]),
        ),
      ),
    ));

    for (final (level, expected) in [
      (ScreenshotMaskLevel.allTextAndMedia, ['name', 'password', 'city', 'email']),
      (ScreenshotMaskLevel.allText, ['name', 'password', 'city', 'email']),
      (ScreenshotMaskLevel.allTextExceptClickable, ['password', 'email']),
      (ScreenshotMaskLevel.sensitiveFieldsOnly, ['password', 'email']),
    ]) {
      final rects = ScreenshotMask().findRectsToMask(
        boundaryKey.currentContext!.findRenderObject()! as RenderRepaintBoundary,
        boundaryKey.currentContext! as Element,
        level,
      );
      final masked = [
        for (final key in ['name', 'password', 'city', 'email'])
          if (rects.contains(tester.getRect(
            find.descendant(of: find.byKey(Key(key)), matching: find.byType(EditableText)),
          )))
            key,
      ];
      expect(masked, expected, reason: '$level');
    }
  });

  testWidgets('opens bug report screen', (tester) async {
    await tester.pumpWidget(MaterialApp(
      home: Builder(
        builder: (context) => TextButton(
          onPressed: () => Navigator.of(context).push(MaterialPageRoute<void>(
            builder: (_) => BugReport(
              theme: const BugReportTheme(),
              logger: NoopLogger(),
              configProvider: FakeConfigProvider(),
              idProvider: FakeIdProvider(),
              imagePicker: FakeImagePickerWrapper(),
              shakeDetector: FakeShakeDetector(),
              attributes: const {},
            ),
          )),
          child: const Text('Report'),
        ),
      ),
    ));

    await tester.tap(find.text('Report'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(EditableText), 'It broke');
    await tester.pump();

    expect(find.text('It broke'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });
}
