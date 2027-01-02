import 'dart:async';

import 'package:analyzer/dart/analysis/results.dart';
import 'package:analyzer/dart/ast/ast.dart';
import 'package:analyzer/dart/ast/visitor.dart';
import 'package:analyzer/dart/element/element.dart';
import 'package:analyzer/dart/element/nullability_suffix.dart';
import 'package:analyzer/dart/element/type.dart';
import 'package:build/build.dart';
import 'package:glob/glob.dart';

const String kDefaultOutputPath = 'lib/msr_widgets.g.dart';
const List<String> kDefaultScanDirectories = ['lib'];
const String kLibPrefix = 'lib/';
const int kLibPrefixLength = 4; // Length of 'lib/'

const String _kSyntheticInputSuffix = r'lib/$lib$';
const String _kGeneratedFilePattern = '.g.dart';
const String _kDartFileGlob = '/**.dart';

const Set<String> _kExcludedWidgets = {
  'Widget',
  'StatelessWidget',
  'StatefulWidget',
};

const String kDefaultVariableName = 'widgetFilter';
const String _kGeneratedFileHeader = '// GENERATED CODE - DO NOT MODIFY BY HAND';
const String _kGeneratedFileIgnoreDirective = '// ignore_for_file: unused_import, implementation_imports';

const String _kPackageUriPrefix = 'package:';
const String _kDartUriPrefix = 'dart:';
const String _kDartInternalUriPrefix = 'dart:_';
const String _kDartCoreUri = 'dart:core';
const String _kFlutterLibraryIdentifier = 'flutter';
const String _kFlutterWidgetsPrefix = 'package:flutter/src/widgets/';

/// Dart libraries that do not exist on Android and iOS.
const Set<String> _kUnsupportedLibraries = {
  'dart:html',
  'dart:indexed_db',
  'dart:js',
  'dart:js_interop',
  'dart:js_interop_unsafe',
  'dart:js_util',
  'dart:mirrors',
  'dart:svg',
  'dart:ui_web',
  'dart:web_audio',
  'dart:web_gl',
};

/// Finds all Flutter widgets used in a project and writes them
/// to a dart file as a map of widget name to class name.
///
/// This builder scans all Dart files in configured directories (defaults to `lib`),
/// analyzes classes, methods, and their instantiations to discover
/// all widgets that extend from Flutter's base `Widget` class. Flutter's own
/// basic widgets, such as `Padding`, are left out.
///
/// By default, the generated dart file is written to
/// `lib/msr_widgets.g.dart` and contains a const map named
/// `widgetFilter` that maps widget types to their names.
///
/// ## Configuration
///
/// Configure the builder in your `build.yaml`:
///
/// ```yaml
/// targets:
///   $default:
///     builders:
///       measure_build|widget_analyzer:
///         options:
///           # Optional: Custom output path (defaults to 'lib/msr_widgets.g.dart')
///           output_path: lib/src/msr/msr_widgets.g.dart
///           # Optional: Directories to scan (defaults to ['lib'])
///           scan_directories:
///             - lib
///             - path/foo/bar/
///           # Optional: Variable name for the generated map (defaults to 'widgetFilter')
///           variable_name: customWidgetFilter
/// ```
///
/// ## Usage
///
/// The result can be plugged into Measure SDK initialization in the following way:
///
/// ```dart
/// final config = MeasureConfig(
///  widgetFilter: widgetFilter,
/// )
/// Measure.init(context, config)
/// ```
class WidgetAnalyzerBuilder extends Builder {
  @override
  final Map<String, List<String>> buildExtensions;

  final String outputPath;
  final List<String> scanDirectories;
  final String variableName;

  WidgetAnalyzerBuilder({
    required this.buildExtensions,
    this.outputPath = kDefaultOutputPath,
    this.scanDirectories = kDefaultScanDirectories,
    this.variableName = kDefaultVariableName,
  });

  @override
  FutureOr<void> build(BuildStep buildStep) async {
    // Only run on lib/$lib$ synthetic input
    if (!buildStep.inputId.path.endsWith(_kSyntheticInputSuffix)) {
      return;
    }

    final widgets = <InterfaceType>{};
    final conditionalUris = <LibraryElement, Set<Uri>>{};
    for (final directory in scanDirectories) {
      try {
        await for (final input in buildStep.findAssets(Glob('$directory$_kDartFileGlob'))) {
          if (input.path.contains(_kGeneratedFilePattern) || input.path == outputPath) {
            continue;
          }
          await _scanFile(buildStep, input, widgets, conditionalUris);
        }
      } catch (e) {
        log.warning('Skipped the directory $directory, it could not be read: $e');
      }
    }

    // The map has to be written even when nothing could be read, because the
    // app imports it.
    final outputId = AssetId(buildStep.inputId.package, outputPath);
    await buildStep.writeAsString(outputId, _generateDartFile(widgets));
  }

  Future<void> _scanFile(
    BuildStep buildStep,
    AssetId input,
    Set<InterfaceType> widgets,
    Map<LibraryElement, Set<Uri>> conditionalUris,
  ) async {
    try {
      final resolver = buildStep.resolver;
      if (!await resolver.isLibrary(input)) {
        return;
      }
      final library = await resolver.libraryFor(input);
      if (_needsUnsupportedLibrary(library, conditionalUris)) {
        log.info('Skipped ${input.path}, it does not compile for Android and iOS');
        return;
      }
      final result = await library.session.getResolvedLibraryByElement(library);
      if (result is! ResolvedLibraryResult) {
        log.warning('Skipped ${input.path}, it could not be read: $result');
        return;
      }
      final visitor = _WidgetVisitor(widgets);
      for (final element in library.classes) {
        visitor.addType(element.thisType);
      }
      for (final unit in result.units) {
        unit.unit.accept(visitor);
      }
    } catch (e) {
      log.warning('Skipped ${input.path}, it could not be read: $e');
    }
  }

  /// Whether [library] imports a library that does not exist on Android and
  /// iOS, directly or through other files. Importing it in the generated file
  /// would then fail the app's build.
  ///
  /// [conditionalUris] is shared between all files of a build. Most files
  /// import the same libraries, and parsing those again for every file takes
  /// minutes in a large app.
  bool _needsUnsupportedLibrary(
    LibraryElement library,
    Map<LibraryElement, Set<Uri>> conditionalUris,
  ) {
    final visited = <LibraryElement>{};
    final pending = [library];
    while (pending.isNotEmpty) {
      final current = pending.removeLast();
      final uri = current.uri.toString();
      if (_kUnsupportedLibraries.contains(uri)) return true;
      if (uri.startsWith(_kDartUriPrefix) || !visited.add(current)) continue;
      final conditional = conditionalUris.putIfAbsent(current, () => _conditionalUris(current));
      pending.addAll([
        ...current.firstFragment.importedLibraries,
        ...current.exportedLibraries,
      ].where((dependency) => !conditional.contains(dependency.uri)));
    }
    return false;
  }

  /// Returns the libraries that [library] imports or exports for some
  /// platforms only, such as `import 'web.dart' if (dart.library.io) 'io.dart'`.
  Set<Uri> _conditionalUris(LibraryElement library) {
    final parsed = library.session.getParsedLibraryByElement(library);
    if (parsed is! ParsedLibraryResult) return {};
    return {
      for (final unit in parsed.units)
        for (final directive in unit.unit.directives.whereType<NamespaceDirective>())
          if (directive.configurations.isNotEmpty)
            for (final uri in [directive.uri, ...directive.configurations.map((it) => it.uri)])
              if (uri.stringValue case final value?) library.uri.resolve(value),
    };
  }

  String _generateDartFile(Set<InterfaceType> widgets) {
    final libraries = <String>{};
    final names = <InterfaceType, String>{};
    for (final widget in widgets) {
      final name = widget.element.name;
      final typeLibraries = _librariesOf(widget);
      if (name == null || typeLibraries == null) continue;
      names[widget] = name;
      libraries.addAll(typeLibraries);
    }

    final sortedLibraries = libraries.toList()..sort();
    final prefixes = {
      for (final (index, library) in sortedLibraries.indexed) library: 'i$index',
    };
    final entries = {
      for (final MapEntry(key: type, value: name) in names.entries)
        "  ${_codeOf(type, prefixes)}: '$name',": (name, _codeOf(type, prefixes)),
    }.entries.toList()
      ..sort((a, b) {
        final byName = a.value.$1.compareTo(b.value.$1);
        return byName != 0 ? byName : a.value.$2.compareTo(b.value.$2);
      });

    final buffer = StringBuffer()
      ..writeln(_kGeneratedFileHeader)
      ..writeln(_kGeneratedFileIgnoreDirective)
      ..writeln();
    prefixes.forEach((library, prefix) => buffer.writeln("import '$library' as $prefix;"));
    buffer
      ..writeln()
      ..writeln('const Map<Type, String> $variableName = {');
    for (final entry in entries) {
      buffer.writeln(entry.key);
    }
    buffer.writeln('};');
    return buffer.toString();
  }

  /// Returns the libraries to import for [type], or null if [type] cannot be
  /// written in the generated file.
  Set<String>? _librariesOf(DartType type) {
    if (type is DynamicType || type is VoidType) return {};
    if (type is! InterfaceType) return null;
    // Dart treats FutureOr<Object> and Object as the same type, and a constant
    // map cannot have the same key twice.
    if (type.isDartAsyncFutureOr) return null;
    final library = type.element.library.uri.toString();
    final isImportable = library.startsWith(_kPackageUriPrefix) ||
        (library.startsWith(_kDartUriPrefix) && !library.startsWith(_kDartInternalUriPrefix));
    if (!isImportable || (type.element.name ?? '_').startsWith('_')) return null;
    final libraries = {if (library != _kDartCoreUri) library};
    for (final argument in type.typeArguments) {
      final argumentLibraries = _librariesOf(argument);
      if (argumentLibraries == null) return null;
      libraries.addAll(argumentLibraries);
    }
    return libraries;
  }

  String _codeOf(DartType type, Map<String, String> prefixes) {
    if (type is VoidType) return 'void';
    if (type is! InterfaceType) return 'dynamic';
    final arguments = type.typeArguments.map((argument) => _codeOf(argument, prefixes));
    final generics = arguments.isEmpty ? '' : '<${arguments.join(', ')}>';
    final nullable = type.nullabilitySuffix == NullabilitySuffix.question ? '?' : '';
    final prefix = prefixes[type.element.library.uri.toString()];
    return '${prefix == null ? '' : '$prefix.'}${type.element.name}$generics$nullable';
  }
}

/// Collects the widgets that are declared, created or named in a file.
class _WidgetVisitor extends RecursiveAstVisitor<void> {
  final Set<InterfaceType> widgets;

  _WidgetVisitor(this.widgets);

  void addType(DartType? staticType) {
    // An extension type is the same type at runtime as the one it wraps.
    final type = staticType?.extensionTypeErasure;
    if (type is! InterfaceType) return;
    final name = type.element.name;
    if (name != null &&
        !name.startsWith('_') &&
        !_kExcludedWidgets.contains(name) &&
        !_isBasicWidget(type) &&
        _isWidget(type)) {
      // A nullable type is not a different widget at runtime.
      widgets.add(type.element.instantiate(
        typeArguments: type.typeArguments,
        nullabilitySuffix: NullabilitySuffix.none,
      ));
    }
    type.typeArguments.forEach(addType);
  }

  /// Whether [type] is one of Flutter's basic widgets, such as `Padding` or
  /// `Semantics`. Material and Cupertino widgets are built from many of them,
  /// and they would crowd out the app's own widgets in a layout snapshot. The
  /// SDK names the useful ones, such as `Text` and `Row`, without the map.
  bool _isBasicWidget(InterfaceType type) {
    return type.element.library.uri.toString().startsWith(_kFlutterWidgetsPrefix);
  }

  bool _isWidget(InterfaceType type) {
    return [type, ...type.allSupertypes].any((supertype) =>
        supertype.element.name == 'Widget' &&
        supertype.element.library.uri.toString().contains(_kFlutterLibraryIdentifier));
  }

  @override
  void visitNamedType(NamedType node) {
    addType(node.type);
    super.visitNamedType(node);
  }

  @override
  void visitInstanceCreationExpression(InstanceCreationExpression node) {
    addType(node.staticType);
    super.visitInstanceCreationExpression(node);
  }

  @override
  void visitDotShorthandConstructorInvocation(DotShorthandConstructorInvocation node) {
    addType(node.staticType);
    super.visitDotShorthandConstructorInvocation(node);
  }
}
