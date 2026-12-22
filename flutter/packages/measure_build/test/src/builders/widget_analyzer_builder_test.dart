import 'package:build_test/build_test.dart';
import 'package:measure_build/src/builders/widget_analyzer_builder.dart';
import 'package:test/test.dart';

// Mock Flutter SDK classes for testing
const mockFlutterWidgets = '''
library flutter.widgets;

abstract class Widget {
  const Widget();
}

abstract class StatelessWidget extends Widget {
  const StatelessWidget();
  Widget build(Object context);
}

abstract class StatefulWidget extends Widget {
  const StatefulWidget();
}

abstract class State<T extends StatefulWidget> {
  Widget build(Object context);
}

class Container extends StatelessWidget {
  const Container();
  @override
  Widget build(Object context) => this;
}
''';

// Stands in for a Material library. The SDK's Material library and the
// material_ui package declare classes with the same names.
const mockDesignLibrary = '''
import 'package:flutter/widgets.dart';

class Scaffold extends StatelessWidget {
  const Scaffold();
  @override
  Widget build(Object context) => this;
}

class TextField extends StatelessWidget {
  const TextField();
  @override
  Widget build(Object context) => this;
}
''';

void main() {
  group('WidgetAnalyzerBuilder', () {
    test('detects StatelessWidget subclass', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class MyStatelessWidget extends StatelessWidget {
              const MyStatelessWidget();

              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg|lib/msr_widgets.g.dart': decodedMatches(
            allOf([
              contains('// GENERATED CODE - DO NOT MODIFY BY HAND'),
              contains('MyStatelessWidget'),
              contains("MyStatelessWidget: 'MyStatelessWidget'"),
            ]),
          ),
        },
      );
    });

    test('detects StatefulWidget subclass', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg2|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class MyStatefulWidget extends StatefulWidget {
              const MyStatefulWidget();
            }

            class _MyStatefulWidgetState extends State<MyStatefulWidget> {
              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg2|lib/msr_widgets.g.dart': decodedMatches(
            allOf([
              contains('MyStatefulWidget'),
              isNot(
                contains('_MyStatefulWidgetState'),
              ), // Private widgets excluded
            ]),
          ),
        },
      );
    });

    test('excludes base Flutter widget types', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg3|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class MyWidget extends StatelessWidget {
              const MyWidget();

              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg3|lib/msr_widgets.g.dart': decodedMatches(
            allOf([
              contains('MyWidget'),
              isNot(contains("Widget: 'Widget'")),
              isNot(contains("StatelessWidget: 'StatelessWidget'")),
              isNot(contains("StatefulWidget: 'StatefulWidget'")),
            ]),
          ),
        },
      );
    });

    test('handles multiple widgets in single file', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg4|lib/widgets.dart': '''
            import 'package:flutter/widgets.dart';

            class WidgetA extends StatelessWidget {
              const WidgetA();
              @override
              Widget build(Object context) => Container();
            }

            class WidgetB extends StatelessWidget {
              const WidgetB();
              @override
              Widget build(Object context) => Container();
            }

            class WidgetC extends StatefulWidget {
              const WidgetC();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg4|lib/msr_widgets.g.dart': decodedMatches(
            allOf([
              contains('WidgetA'),
              contains('WidgetB'),
              contains('WidgetC'),
            ]),
          ),
        },
      );
    });

    test('sorts widgets alphabetically', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg5|lib/widgets.dart': '''
            import 'package:flutter/widgets.dart';

            class ZWidget extends StatelessWidget {
              const ZWidget();
              @override
              Widget build(Object context) => Container();
            }

            class AWidget extends StatelessWidget {
              const AWidget();
              @override
              Widget build(Object context) => Container();
            }

            class MWidget extends StatelessWidget {
              const MWidget();
              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg5|lib/msr_widgets.g.dart': decodedMatches(
            matches(RegExp(r'AWidget.*MWidget.*ZWidget', dotAll: true)),
          ),
        },
      );
    });

    test('skips .g.dart files', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg6|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class RealWidget extends StatelessWidget {
              const RealWidget();
              @override
              Widget build(Object context) => Container();
            }
          ''',
          'test_pkg6|lib/generated.g.dart': '''
            import 'package:flutter/widgets.dart';

            class GeneratedWidget extends StatelessWidget {
              const GeneratedWidget();
              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg6|lib/msr_widgets.g.dart': decodedMatches(
            allOf([contains('RealWidget'), isNot(contains('GeneratedWidget'))]),
          ),
        },
      );
    });

    test('generates correct file structure', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg7|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class TestWidget extends StatelessWidget {
              const TestWidget();
              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg7|lib/msr_widgets.g.dart': decodedMatches(
            '''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: implementation_imports, deprecated_member_use

import 'package:test_pkg7/my_widget.dart' as i0;

const Map<Type, String> widgetFilter = {
  i0.TestWidget: 'TestWidget',
};
'''
                .trimLeft(),
          ),
        },
      );
    });

    test('supports custom variable name', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
        variableName: 'customWidgetFilter',
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg8|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class MyCustomWidget extends StatelessWidget {
              const MyCustomWidget();
              @override
              Widget build(Object context) => Container();
            }
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart':
              anything, // Flutter mock package output
          'test_pkg8|lib/msr_widgets.g.dart': decodedMatches(
            allOf([
              contains('const Map<Type, String> customWidgetFilter = {'),
              contains("MyCustomWidget: 'MyCustomWidget',"),
              isNot(contains('widgetFilter = {')),
            ]),
          ),
        },
      );
    });

    test('adds the design widgets of every imported design library', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'flutter|lib/material.dart': mockDesignLibrary,
          'material_ui|lib/material_ui.dart': mockDesignLibrary,
          'test_pkg9|lib/old_screen.dart': '''
            import 'package:flutter/material.dart';

            Object oldScreen() => const Scaffold();
          ''',
          'test_pkg9|lib/new_screen.dart': '''
            import 'package:material_ui/material_ui.dart';

            Object newScreen() => const Scaffold();
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'material_ui|lib/msr_widgets.g.dart': anything,
          'test_pkg9|lib/msr_widgets.g.dart': decodedMatches(
            '''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: implementation_imports, deprecated_member_use

import 'package:flutter/material.dart' as material;
import 'package:material_ui/material_ui.dart' as material_ui;

const Map<Type, String> widgetFilter = {
  material.Scaffold: 'Scaffold',
  material_ui.Scaffold: 'Scaffold',
  material.TextField: 'TextField',
  material_ui.TextField: 'TextField',
};
'''
                .trimLeft(),
          ),
        },
      );
    });

    test('leaves out a design library the app does not import', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'flutter|lib/material.dart': mockDesignLibrary,
          'material_ui|lib/material_ui.dart': mockDesignLibrary,
          'test_pkg10|lib/new_screen.dart': '''
            import 'package:material_ui/material_ui.dart';

            Object newScreen() => const Scaffold();
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'material_ui|lib/msr_widgets.g.dart': anything,
          'test_pkg10|lib/msr_widgets.g.dart': decodedMatches(
            '''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: implementation_imports, deprecated_member_use

import 'package:material_ui/material_ui.dart' as material_ui;

const Map<Type, String> widgetFilter = {
  material_ui.Scaffold: 'Scaffold',
  material_ui.TextField: 'TextField',
};
'''
                .trimLeft(),
          ),
        },
      );
    });

    test('adds the type arguments a generic widget is used with', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg11|lib/picker.dart': '''
            import 'package:flutter/widgets.dart';

            class Fruit {}

            class Picker<T> extends StatelessWidget {
              const Picker();
              @override
              Widget build(Object context) => this;
            }

            Object stringPicker() => const Picker<String>();

            Object fruitPicker() => const Picker<Fruit?>();
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'test_pkg11|lib/msr_widgets.g.dart': decodedMatches(
            '''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: implementation_imports, deprecated_member_use

import 'package:test_pkg11/picker.dart' as i0;

const Map<Type, String> widgetFilter = {
  i0.Picker<String>: 'Picker',
  i0.Picker<i0.Fruit?>: 'Picker',
};
'''
                .trimLeft(),
          ),
        },
      );
    });

    test('reads a file that uses a dot shorthand', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {
          r'$lib$': ['msr_widgets.g.dart'],
        },
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg12|lib/main.dart': '''
            import 'package:flutter/widgets.dart';

            class Banner extends StatelessWidget {
              const Banner();
              @override
              Widget build(Object context) => Container();
            }

            Banner root() => const .new();
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'test_pkg12|lib/msr_widgets.g.dart': decodedMatches(
            '''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: implementation_imports, deprecated_member_use

import 'package:test_pkg12/main.dart' as i0;

const Map<Type, String> widgetFilter = {
  i0.Banner: 'Banner',
};
'''
                .trimLeft(),
          ),
        },
      );
    });
  });
}
