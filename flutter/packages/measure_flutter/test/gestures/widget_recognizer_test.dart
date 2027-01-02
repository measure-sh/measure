// ignore_for_file: deprecated_member_use

import 'package:flutter/material.dart' as material;
import 'package:flutter/rendering.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:measure_flutter/src/config/screenshot_mask_level.dart';
import 'package:measure_flutter/src/gestures/gesture_label_extractor.dart';
import 'package:measure_flutter/src/gestures/layout_snapshot_capture.dart';
import 'package:measure_flutter/src/gestures/widget_recognizer.dart';
import 'package:measure_flutter/src/screenshot/screenshot_mask.dart';

/// Stands in for the `TextField` of material_ui, which is not a dependency.
class TextField extends StatelessWidget {
  const TextField({super.key});

  @override
  Widget build(BuildContext context) => Column(children: [
        const Text('Hint'),
        EditableText(
          controller: TextEditingController(text: 'typed'),
          focusNode: FocusNode(),
          style: const TextStyle(fontSize: 16),
          cursorColor: const Color(0xFF000000),
          backgroundCursorColor: const Color(0xFF000000),
        ),
      ]);
}

/// Stands in for the `Slider` of material_ui.
class Slider extends StatelessWidget {
  const Slider({super.key});

  @override
  Widget build(BuildContext context) => const SizedBox(width: 100, height: 40);
}

/// Stands in for the `DropdownButton` of material_ui.
class DropdownButton<T> extends StatelessWidget {
  const DropdownButton({super.key});

  @override
  Widget build(BuildContext context) => const SizedBox(width: 100, height: 40);
}

/// An app's own widget that has the name of a Material one.
class Card extends StatelessWidget {
  const Card({super.key});

  @override
  Widget build(BuildContext context) => const Text('Balance');
}

/// An app's own widget that has the name of an input field but only shows text.
class CupertinoTextField extends StatelessWidget {
  const CupertinoTextField({super.key});

  @override
  Widget build(BuildContext context) => const Text('1234567890');
}

/// Stands in for a widget whose name was changed by obfuscation.
class Xy extends StatelessWidget {
  const Xy({super.key});

  @override
  Widget build(BuildContext context) => const SizedBox(width: 100, height: 40);
}

void main() {
  test('recognizes widgets by name', () {
    expect(WidgetRecognizer(null).tappableName(const Slider()), 'Slider');
    expect(WidgetRecognizer(null).elementType(const Slider()), 'slider');
    expect(WidgetRecognizer(null).snapshotName(const DropdownButton<String>()), 'DropdownButton');
    expect(WidgetRecognizer(null).elementType(const DropdownButton<String>()), 'dropdown');
  });

  test('recognizes an obfuscated widget from the widget filter', () {
    expect(WidgetRecognizer(null).snapshotName(const Xy()), isNull);
    expect(WidgetRecognizer(null).tappableName(const Xy()), isNull);

    const filter = {Xy: 'CupertinoButton'};
    expect(WidgetRecognizer(filter).snapshotName(const Xy()), 'CupertinoButton');
    expect(WidgetRecognizer(filter).tappableName(const Xy()), 'CupertinoButton');
    expect(WidgetRecognizer(filter).elementType(const Xy()), 'button');
  });

  test('keeps the name of an app widget from the widget filter', () {
    const filter = {Xy: 'CheckoutPanel'};
    expect(WidgetRecognizer(filter).snapshotName(const Xy()), 'CheckoutPanel');
    expect(WidgetRecognizer(filter).tappableName(const Xy()), isNull);
    expect(WidgetRecognizer(filter).elementType(const Xy()), 'container');
  });

  test('does not report a disabled widget from Flutter as tappable', () {
    const slider = material.Slider(value: 0, onChanged: null);
    expect(WidgetRecognizer(null).tappableName(slider), isNull);
    expect(WidgetRecognizer({material.Slider: 'Slider'}).tappableName(slider), isNull);
  });

  testWidgets('does not use the hint of an input field as a label', (tester) async {
    await tester.pumpWidget(const Directionality(
      textDirection: TextDirection.ltr,
      child: TextField(),
    ));

    final labels = extractGestureLabels(tester.element(find.byType(TextField)));
    expect(labels.label, isNull);
  });

  testWidgets('masks an input field by the same rules as one from Flutter', (tester) async {
    for (final (level, isMasked) in [
      (ScreenshotMaskLevel.allTextAndMedia, true),
      (ScreenshotMaskLevel.allText, true),
      (ScreenshotMaskLevel.allTextExceptClickable, false),
      (ScreenshotMaskLevel.sensitiveFieldsOnly, false),
    ]) {
      for (final field in const [TextField(), material.TextField()]) {
        final boundaryKey = GlobalKey();
        await tester.pumpWidget(material.MaterialApp(
          home: material.Material(child: RepaintBoundary(key: boundaryKey, child: field)),
        ));

        final rects = ScreenshotMask().findRectsToMask(
          boundaryKey.currentContext!.findRenderObject()! as RenderRepaintBoundary,
          boundaryKey.currentContext! as Element,
          level,
        );

        expect(rects.contains(tester.getRect(find.byType(EditableText))), isMasked,
            reason: '${field.runtimeType} at $level');
      }
    }
  });

  testWidgets('masks text in an app widget that is named like a clickable one', (tester) async {
    final boundaryKey = GlobalKey();
    await tester.pumpWidget(Directionality(
      textDirection: TextDirection.ltr,
      child: RepaintBoundary(key: boundaryKey, child: const Card()),
    ));

    final rects = ScreenshotMask().findRectsToMask(
      boundaryKey.currentContext!.findRenderObject()! as RenderRepaintBoundary,
      boundaryKey.currentContext! as Element,
      ScreenshotMaskLevel.allTextExceptClickable,
    );

    expect(rects, [Offset.zero & tester.getSize(find.text('Balance'))]);
  });

  testWidgets('masks text in an app widget that is named like an input field', (tester) async {
    final boundaryKey = GlobalKey();
    await tester.pumpWidget(Directionality(
      textDirection: TextDirection.ltr,
      child: RepaintBoundary(key: boundaryKey, child: const CupertinoTextField()),
    ));

    final rects = ScreenshotMask().findRectsToMask(
      boundaryKey.currentContext!.findRenderObject()! as RenderRepaintBoundary,
      boundaryKey.currentContext! as Element,
      ScreenshotMaskLevel.allTextExceptClickable,
    );

    expect(rects, [Offset.zero & tester.getSize(find.text('1234567890'))]);
  });

  testWidgets('does not mask the hint of an input field when clickable text is visible', (tester) async {
    final boundaryKey = GlobalKey();
    await tester.pumpWidget(Directionality(
      textDirection: TextDirection.ltr,
      child: RepaintBoundary(key: boundaryKey, child: const TextField()),
    ));

    final rects = ScreenshotMask().findRectsToMask(
      boundaryKey.currentContext!.findRenderObject()! as RenderRepaintBoundary,
      boundaryKey.currentContext! as Element,
      ScreenshotMaskLevel.allTextExceptClickable,
    );

    expect(rects, isEmpty);
  });

  testWidgets('captures widgets recognized by name next to widgets from Flutter', (tester) async {
    await tester.pumpWidget(material.MaterialApp(
      home: material.Material(
        child: Column(children: [
          const Slider(),
          material.Slider(value: 0, onChanged: (_) {}),
          material.TextButton(onPressed: () {}, child: const Text('Send')),
          const DropdownButton<String>(),
        ]),
      ),
    ));

    final result = LayoutSnapshotCapture.capture(
      tester.element(find.byType(Column)),
      detectionPosition: tester.getCenter(find.byType(Slider)),
      detectionMode: GestureDetectionMode.click,
      devicePixelRatio: 1,
    )!;

    expect(result.gestureElementType, 'Slider');
    expect(
      result.snapshot.children.map((node) => (node.label, node.type)),
      [('Slider', 'slider'), ('TextButton', 'button'), ('DropdownButton', 'dropdown')],
    );
  });
}
