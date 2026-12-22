// Most apps still use the Material library that ships with Flutter.
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:measure_flutter/src/gestures/gesture_label_extractor.dart';
import 'package:measure_flutter/src/screenshot/msr_mask.dart';

void main() {
  group('extractGestureLabels', () {
    testWidgets('captures a button label', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: ElevatedButton(
            onPressed: () {},
            child: const Text('Add to cart'),
          ),
        ),
      );

      final labels = extractGestureLabels(
          tester.element(find.byType(ElevatedButton)), null);

      expect(labels.label, 'Add to cart');
    });

    testWidgets('captures only the first text in a container', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              key: const Key('card'),
              children: const [
                Text('one'),
                Text('two'),
                Text('three'),
                Text('four'),
              ],
            ),
          ),
        ),
      );

      final labels = extractGestureLabels(
          tester.element(find.byKey(const Key('card'))), null);

      expect(labels.label, 'one');
    });

    testWidgets('truncates to 32 chars with ellipsis', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Center(
            key: const Key('root'),
            child: const Text('This is a very long label exceeding limit'),
          ),
        ),
      );

      final labels = extractGestureLabels(
          tester.element(find.byKey(const Key('root'))), null);

      expect(labels.label!.length, lessThanOrEqualTo(32));
      expect(labels.label!.endsWith('…'), isTrue);
    });

    testWidgets('does not capture text from input fields', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: TextField(
              key: const Key('field'),
              controller: TextEditingController(text: 'secret value'),
              decoration: const InputDecoration(labelText: 'Password'),
            ),
          ),
        ),
      );

      final labels = extractGestureLabels(
        tester.element(find.byKey(const Key('field'))),
        const {TextField: 'TextField'},
      );

      expect(labels.label, isNull);
    });

    testWidgets('does not capture text inside MsrMask', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: ElevatedButton(
            onPressed: () {},
            child: const MsrMask(child: Text('4242 4242 4242 4242')),
          ),
        ),
      );

      final labels = extractGestureLabels(
          tester.element(find.byType(ElevatedButton)), null);

      expect(labels.label, isNull);
    });

    testWidgets('does not capture icon-glyph-only text', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Center(
            key: const Key('root'),
            child: Text(
              String.fromCharCode(Icons.add.codePoint),
              style: TextStyle(fontFamily: Icons.add.fontFamily),
            ),
          ),
        ),
      );

      final labels = extractGestureLabels(
          tester.element(find.byKey(const Key('root'))), null);

      expect(labels.label, isNull);
    });

    testWidgets('captures the semantic label', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          home: Semantics(
            key: const Key('root'),
            label: 'Add item to cart',
            child: const SizedBox(width: 10, height: 10),
          ),
        ),
      );

      final labels = extractGestureLabels(
          tester.element(find.byKey(const Key('root'))), null);

      expect(labels.semanticLabel, 'Add item to cart');
    });
  });
}
