import 'package:build_test/build_test.dart';
import 'package:logging/logging.dart';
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

const buttonLibrary = '''
import 'package:flutter/widgets.dart';

class Button<T> extends StatelessWidget {
  const Button();
  @override
  Widget build(Object context) => this;
}
''';

void main() {
  group('WidgetAnalyzerBuilder', () {
    test('detects StatelessWidget subclass', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('// GENERATED CODE - DO NOT MODIFY BY HAND'),
            contains('MyStatelessWidget'),
            contains("i1.MyStatelessWidget: 'MyStatelessWidget'"),
          ])),
        },

      );
    });

    test('detects StatefulWidget subclass', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg2|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('MyStatefulWidget'),
            isNot(contains('_MyStatefulWidgetState')), // Private widgets excluded
          ])),
        },

      );
    });

    test('excludes base Flutter widget types', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg3|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('MyWidget'),
            isNot(contains(".Widget: 'Widget'")),
            isNot(contains(".StatelessWidget: 'StatelessWidget'")),
            isNot(contains(".StatefulWidget: 'StatefulWidget'")),
          ])),
        },

      );
    });

    test('handles multiple widgets in single file', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg4|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('WidgetA'),
            contains('WidgetB'),
            contains('WidgetC'),
          ])),
        },

      );
    });

    test('sorts widgets alphabetically', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg5|lib/msr_widgets.g.dart': decodedMatches(
            matches(RegExp(r'AWidget.*MWidget.*ZWidget', dotAll: true)),
          ),
        },

      );
    });

    test('skips .g.dart files', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg6|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('RealWidget'),
            isNot(contains('GeneratedWidget')),
          ])),
        },

      );
    });

    test('generates correct file structure', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg7|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('// GENERATED CODE - DO NOT MODIFY BY HAND'),
            contains('// ignore_for_file: unused_import, implementation_imports'),
            contains('const Map<Type, String> widgetFilter = {'),
            contains("i1.TestWidget: 'TestWidget',"),
            contains('};'),
          ])),
        },

      );
    });

    test('supports custom variable name', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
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
          'flutter|lib/msr_widgets.g.dart': anything, // Flutter mock package output
          'test_pkg8|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains('const Map<Type, String> customWidgetFilter = {'),
            contains("i1.MyCustomWidget: 'MyCustomWidget',"),
            isNot(contains('widgetFilter = {')),
          ])),
        },

      );
    });

    test('maps widgets with the same name from different libraries', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'old_ui|lib/old_ui.dart': buttonLibrary,
          'new_ui|lib/new_ui.dart': buttonLibrary,
          'test_pkg9|lib/my_widget.dart': '''
            import 'package:old_ui/old_ui.dart' as old;
            import 'package:new_ui/new_ui.dart';

            final buttons = [old.Button<int>(), Button<String?>()];
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'old_ui|lib/msr_widgets.g.dart': anything,
          'new_ui|lib/msr_widgets.g.dart': anything,
          'test_pkg9|lib/msr_widgets.g.dart': decodedMatches('''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: unused_import, implementation_imports

import 'package:new_ui/new_ui.dart' as i0;
import 'package:old_ui/old_ui.dart' as i1;

const Map<Type, String> widgetFilter = {
  i0.Button<String?>: 'Button',
  i1.Button<int>: 'Button',
};
'''),
        },
      );
    });

    test('leaves out the basic widgets of Flutter', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/src/widgets/framework.dart': mockFlutterWidgets,
          'flutter|lib/widgets.dart': "export 'src/widgets/framework.dart';",
          'flutter|lib/src/material/button.dart': buttonLibrary,
          'test_pkg14|lib/my_widget.dart': '''
            import 'package:flutter/src/material/button.dart';
            import 'package:flutter/widgets.dart';

            class MyContainer extends Container {
              const MyContainer();
            }

            final widgets = [Container(), MyContainer(), Button<Container>()];
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'test_pkg14|lib/msr_widgets.g.dart': decodedMatches(allOf([
            contains("MyContainer: 'MyContainer'"),
            contains("Button<i1.Container>: 'Button'"),
            isNot(contains("'Container'")),
          ])),
        },
      );
    });

    test('leaves out types that the generated file cannot name', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'ui|lib/ui.dart': buttonLibrary,
          'test_pkg11|lib/my_widget.dart': '''
            import 'dart:async';
            import 'dart:io';
            import 'package:ui/ui.dart';

            extension type Label(Button<int> button) implements Button<int> {}

            final buttons = [
              Label(Button<int>()),
              Button<HttpClient>(),
              Button<FutureOr<Object>>(),
              Button<Object>(),
            ];
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'ui|lib/msr_widgets.g.dart': anything,
          'test_pkg11|lib/msr_widgets.g.dart': decodedMatches('''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: unused_import, implementation_imports

import 'package:ui/ui.dart' as i0;

const Map<Type, String> widgetFilter = {
  i0.Button<Object>: 'Button',
  i0.Button<int>: 'Button',
};
'''),
        },
      );
    });

    test('skips files that only compile for the web', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
      );

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg12|lib/web_helper.dart': "import 'dart:js_interop';",
          'test_pkg12|lib/web_view.dart': '''
            import 'package:flutter/widgets.dart';
            import 'web_helper.dart';

            class WebView extends StatelessWidget {}
          ''',
          'test_pkg12|lib/mobile_view.dart': '''
            import 'package:flutter/widgets.dart';

            class MobileView extends StatelessWidget {}
          ''',
          'test_pkg12|lib/home.dart': '''
            import 'package:flutter/widgets.dart';
            import 'web_view.dart' if (dart.library.io) 'mobile_view.dart';

            class Home extends StatelessWidget {}
          ''',
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'test_pkg12|lib/msr_widgets.g.dart': decodedMatches('''
// GENERATED CODE - DO NOT MODIFY BY HAND
// ignore_for_file: unused_import, implementation_imports

import 'package:test_pkg12/home.dart' as i0;
import 'package:test_pkg12/mobile_view.dart' as i1;

const Map<Type, String> widgetFilter = {
  i0.Home: 'Home',
  i1.MobileView: 'MobileView',
};
'''),
        },
      );
    });

    test('skips a file it cannot read and warns about it', () async {
      final builder = WidgetAnalyzerBuilder(
        buildExtensions: {r'$lib$': ['msr_widgets.g.dart']},
      );
      final warnings = <String>[];

      await testBuilder(
        builder,
        {
          'flutter|lib/widgets.dart': mockFlutterWidgets,
          'test_pkg10|lib/broken.dart': 'class {{{ extends',
          'test_pkg10|lib/my_widget.dart': '''
            import 'package:flutter/widgets.dart';

            class WorkingWidget extends StatelessWidget {
              const WorkingWidget();
              @override
              Widget build(Object context) => this;
            }
          ''',
        },
        onLog: (record) {
          if (record.level >= Level.WARNING) warnings.add(record.message);
        },
        outputs: {
          'flutter|lib/msr_widgets.g.dart': anything,
          'test_pkg10|lib/msr_widgets.g.dart':
              decodedMatches(contains("WorkingWidget: 'WorkingWidget',")),
        },
      );

      expect(warnings, [contains('Skipped lib/broken.dart, it could not be read: ')]);
    });
  });
}
