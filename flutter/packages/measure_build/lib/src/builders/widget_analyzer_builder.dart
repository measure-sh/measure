import 'dart:async';

import 'package:analyzer/dart/ast/ast.dart';
import 'package:analyzer/dart/ast/visitor.dart';
import 'package:analyzer/dart/element/element.dart';
import 'package:analyzer/dart/element/nullability_suffix.dart';
import 'package:analyzer/dart/element/type.dart';
import 'package:build/build.dart';
import 'package:glob/glob.dart';
import 'package:path/path.dart' as p;

const String kDefaultOutputPath = 'lib/msr_widgets.g.dart';
const List<String> kDefaultScanDirectories = ['lib'];
const String kLibPrefix = 'lib/';
const int kLibPrefixLength = 4; // Length of 'lib/'
const String kDefaultVariableName = 'widgetFilter';

const String _kSyntheticInputSuffix = r'lib/$lib$';
const String _kGeneratedFilePattern = '.g.dart';
const String _kDartFileGlob = '/**.dart';

const String _kGeneratedFileHeader =
    '// GENERATED CODE - DO NOT MODIFY BY HAND';
const String _kGeneratedFileIgnoreDirective =
    '// ignore_for_file: implementation_imports, deprecated_member_use';

const String _kFlutterPackage = 'flutter';

const Set<String> _kExcludedWidgets = {
  'Widget',
  'StatelessWidget',
  'StatefulWidget',
};

const _FlutterLibrary _kWidgetsLibrary = _FlutterLibrary(
  package: 'flutter',
  path: 'lib/widgets.dart',
  prefix: 'widgets',
  sourcePrefixes: [
    'package:flutter/widgets.dart',
    'package:flutter/src/widgets/',
  ],
);

/// The Material and Cupertino libraries an app can have. The libraries shipped
/// in the Flutter SDK and the ones in the `material_ui` and `cupertino_ui`
/// packages declare different classes with the same names.
const List<_FlutterLibrary> _kDesignLibraries = [
  _FlutterLibrary(
    package: 'material_ui',
    path: 'lib/material_ui.dart',
    prefix: 'material_ui',
    sourcePrefixes: ['package:material_ui/'],
  ),
  _FlutterLibrary(
    package: 'cupertino_ui',
    path: 'lib/cupertino_ui.dart',
    prefix: 'cupertino_ui',
    sourcePrefixes: ['package:cupertino_ui/'],
  ),
  _FlutterLibrary(
    package: 'flutter',
    path: 'lib/material.dart',
    prefix: 'material',
    sourcePrefixes: [
      'package:flutter/material.dart',
      'package:flutter/src/material/',
    ],
  ),
  _FlutterLibrary(
    package: 'flutter',
    path: 'lib/cupertino.dart',
    prefix: 'cupertino',
    sourcePrefixes: [
      'package:flutter/cupertino.dart',
      'package:flutter/src/cupertino/',
    ],
  ),
];

/// Material and Cupertino widgets the Measure SDK knows how to describe. They
/// are added for every design library the app has, even when the app code does
/// not name them, because other packages can put them in the widget tree.
const Set<String> _kDesignWidgets = {
  'ActionChip',
  'Card',
  'Checkbox',
  'CheckboxListTile',
  'ChoiceChip',
  'CupertinoApp',
  'CupertinoButton',
  'CupertinoPageScaffold',
  'CupertinoSlider',
  'CupertinoSwitch',
  'CupertinoTextField',
  'DropdownButton',
  'DropdownMenuItem',
  'ElevatedButton',
  'ExpansionTile',
  'FilledButton',
  'FilterChip',
  'FloatingActionButton',
  'IconButton',
  'InputChip',
  'ListTile',
  'MaterialApp',
  'MaterialButton',
  'OutlinedButton',
  'PopupMenuButton',
  'PopupMenuItem',
  'Radio',
  'RadioListTile',
  'RangeSlider',
  'Scaffold',
  'Slider',
  'Stepper',
  'Switch',
  'SwitchListTile',
  'TextButton',
  'TextField',
  'TextFormField',
};

class _FlutterLibrary {
  final String package;
  final String path;
  final String prefix;

  /// A library whose URI starts with one of these is part of this library.
  final List<String> sourcePrefixes;

  const _FlutterLibrary({
    required this.package,
    required this.path,
    required this.prefix,
    required this.sourcePrefixes,
  });

  AssetId get assetId => AssetId(package, path);

  String get importUri =>
      'package:$package/${path.substring(kLibPrefixLength)}';
}

/// Finds the widgets an app can show and writes them to a dart file as a map
/// of widget type to widget name.
///
/// The map has three kinds of entries:
/// * widgets declared or used in the scanned directories (defaults to `lib`).
/// * Material and Cupertino widgets, from every design library the app or its
///   dependencies import.
/// * the type arguments a generic widget is used with, like
///   `DropdownButton<String>`, because the runtime type of a generic widget
///   includes them.
///
/// By default, the generated dart file is written to
/// `lib/msr_widgets.g.dart` and contains a const map named `widgetFilter`.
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
///         # Optional: Custom output path (defaults to 'lib/msr_widgets.g.dart')
///         output_path: lib/src/msr/msr_widgets.g.dart
///         # Optional: Directories to scan (defaults to ['lib'])
///         scan_directories:
///           - lib
///           - path/foo/bar/
///         # Optional: Variable name for the generated map (defaults to 'widgetFilter')
///         variable_name: customWidgetFilter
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

    final resolver = buildStep.resolver;
    final widgetTypes = <InterfaceType>{};

    for (final directory in scanDirectories) {
      final dartFiles = Glob('$directory$_kDartFileGlob');
      await for (final input in buildStep.findAssets(dartFiles)) {
        if (input.path.contains(_kGeneratedFilePattern) ||
            input.path == outputPath) {
          continue;
        }
        if (!await resolver.isLibrary(input)) {
          continue;
        }
        final library = await resolver.libraryFor(input);
        for (final classElement in library.classes) {
          if (_isWidget(classElement)) {
            widgetTypes.add(classElement.thisType);
          }
        }
        final visitor = _GenericWidgetUseVisitor(
          widgetTypes,
          buildStep.inputId.package,
        );
        for (final fragment in library.fragments) {
          final unit = await resolver.astNodeFor(fragment, resolve: true);
          unit?.accept(visitor);
        }
      }
    }

    // The design libraries have to be picked before their entry points are
    // resolved below, or every installed one would count as imported.
    final importedUris = await resolver.libraries
        .map((library) => library.uri.toString())
        .toList();
    final flutterLibraries = <_FlutterLibrary, LibraryElement>{};
    if (await buildStep.canRead(_kWidgetsLibrary.assetId)) {
      flutterLibraries[_kWidgetsLibrary] = await resolver.libraryFor(
        _kWidgetsLibrary.assetId,
      );
    }
    for (final designLibrary in _kDesignLibraries) {
      final isImported = importedUris.any(
        (uri) => designLibrary.sourcePrefixes.any(uri.startsWith),
      );
      if (isImported && await buildStep.canRead(designLibrary.assetId)) {
        final library = await resolver.libraryFor(designLibrary.assetId);
        flutterLibraries[designLibrary] = library;
        for (final name in _kDesignWidgets) {
          final element = library.exportNamespace.get2(name);
          if (element is ClassElement && _isWidget(element)) {
            widgetTypes.add(element.thisType);
          }
        }
      }
    }

    final dartCode = _generateDartFile(
      widgetTypes,
      flutterLibraries,
      buildStep.inputId.package,
    );
    await buildStep.writeAsString(
      AssetId(buildStep.inputId.package, outputPath),
      dartCode,
    );
  }

  String _generateDartFile(
    Set<InterfaceType> widgetTypes,
    Map<_FlutterLibrary, LibraryElement> flutterLibraries,
    String packageName,
  ) {
    final imports = _Imports(
      flutterLibraries: flutterLibraries,
      packageName: packageName,
      outputPath: outputPath,
    );

    // A map from the type literal used as the key to the widget name. Keying by
    // the literal drops duplicates, which a const map does not allow.
    final entries = <String, String>{};
    for (final type in widgetTypes) {
      final element = type.element;
      final name = element.name;
      if (name == null || _isExcluded(element)) {
        continue;
      }
      // Null for a generic widget declaration, which has no runtime type of
      // its own. Only its uses with concrete type arguments do.
      final typeLiteral = imports.typeLiteral(type);
      if (typeLiteral != null) {
        entries[typeLiteral] = name;
      }
    }

    final buffer = StringBuffer();
    buffer.writeln(_kGeneratedFileHeader);
    buffer.writeln(_kGeneratedFileIgnoreDirective);
    buffer.writeln();
    for (final import in imports.directives()) {
      buffer.writeln(import);
    }
    buffer.writeln();
    buffer.writeln('const Map<Type, String> $variableName = {');
    final sortedLiterals = entries.keys.toList()
      ..sort((a, b) {
        final byName = entries[a]!.compareTo(entries[b]!);
        return byName != 0 ? byName : a.compareTo(b);
      });
    for (final typeLiteral in sortedLiterals) {
      buffer.writeln("  $typeLiteral: '${entries[typeLiteral]}',");
    }
    buffer.writeln('};');
    return buffer.toString();
  }

  bool _isExcluded(InterfaceElement element) {
    return _kExcludedWidgets.contains(element.name) &&
        _isInFlutterPackage(element);
  }
}

bool _isInFlutterPackage(InterfaceElement element) {
  final uri = element.library.uri;
  return uri.scheme == 'package' && uri.pathSegments.first == _kFlutterPackage;
}

bool _isWidget(InterfaceElement element) {
  if (element.isPrivate) {
    return false;
  }
  return element.allSupertypes.any((supertype) {
    return supertype.element.name == 'Widget' &&
        _isInFlutterPackage(supertype.element);
  });
}

/// Collects the type arguments that the visited code gives to a generic app
/// widget or a generic Material or Cupertino widget. A runtime type includes
/// its type arguments, so each combination needs its own entry.
class _GenericWidgetUseVisitor extends GeneralizingAstVisitor<void> {
  final Set<InterfaceType> widgetTypes;
  final String packageName;

  _GenericWidgetUseVisitor(this.widgetTypes, this.packageName);

  @override
  void visitExpression(Expression node) {
    _add(node.staticType);
    super.visitExpression(node);
  }

  @override
  void visitNamedType(NamedType node) {
    _add(node.type);
    super.visitNamedType(node);
  }

  void _add(DartType? type) {
    if (type is! InterfaceType) {
      return;
    }
    if (type.typeArguments.isNotEmpty &&
        _isWidget(type.element) &&
        _isListed(type.element)) {
      widgetTypes.add(type);
    }
    for (final typeArgument in type.typeArguments) {
      _add(typeArgument);
    }
  }

  bool _isListed(InterfaceElement element) {
    final uri = element.library.uri;
    if (uri.scheme == 'asset' ||
        (uri.scheme == 'package' && uri.pathSegments.first == packageName)) {
      return true;
    }
    return _kDesignWidgets.contains(element.name) &&
        _kDesignLibraries.any(
          (library) => library.sourcePrefixes.any(uri.toString().startsWith),
        );
  }
}

/// Assigns an import prefix to every library the generated file needs, so two
/// widgets with the same name from different libraries do not clash.
class _Imports {
  final Map<_FlutterLibrary, LibraryElement> flutterLibraries;
  final String packageName;
  final String outputPath;

  final Map<String, String> _prefixByUri = {};
  int _otherLibraryCount = 0;

  _Imports({
    required this.flutterLibraries,
    required this.packageName,
    required this.outputPath,
  });

  List<String> directives() {
    final uris = _prefixByUri.keys.toList()..sort();
    return [for (final uri in uris) "import '$uri' as ${_prefixByUri[uri]};"];
  }

  /// Returns the source of a type literal for [type], or null when the type
  /// can't be written in the generated file.
  ///
  /// A widget's runtime type is never nullable, so the map key is written
  /// with [withNullability] off. Type arguments keep theirs.
  String? typeLiteral(DartType type, {bool withNullability = false}) {
    if (type is DynamicType) {
      return 'dynamic';
    }
    if (type is VoidType) {
      return 'void';
    }
    if (type is! InterfaceType) {
      return null;
    }
    final element = type.element;
    final name = element.name;
    if (name == null || element.isPrivate) {
      return null;
    }

    final buffer = StringBuffer();
    if (!element.library.isDartCore) {
      final prefix = _prefixFor(element);
      if (prefix == null) {
        return null;
      }
      buffer.write('$prefix.');
    }
    buffer.write(name);

    if (type.typeArguments.isNotEmpty) {
      final typeArguments = <String>[];
      for (final typeArgument in type.typeArguments) {
        final literal = typeLiteral(typeArgument, withNullability: true);
        if (literal == null) {
          return null;
        }
        typeArguments.add(literal);
      }
      buffer.write('<${typeArguments.join(', ')}>');
    }
    if (withNullability &&
        type.nullabilitySuffix == NullabilitySuffix.question) {
      buffer.write('?');
    }
    return buffer.toString();
  }

  String? _prefixFor(InterfaceElement element) {
    final name = element.name!;
    for (final MapEntry(key: flutterLibrary, value: library)
        in flutterLibraries.entries) {
      // Compared by library because the analyzer can hand out a new element
      // for the same class each time a library is resolved.
      final exported = library.exportNamespace.get2(name);
      if (exported is InterfaceElement &&
          exported.library.uri == element.library.uri) {
        _prefixByUri[flutterLibrary.importUri] = flutterLibrary.prefix;
        return flutterLibrary.prefix;
      }
    }
    final uri = _importUriOf(element.library);
    if (uri == null) {
      return null;
    }
    return _prefixByUri.putIfAbsent(uri, () => 'i${_otherLibraryCount++}');
  }

  String? _importUriOf(LibraryElement library) {
    final uri = library.uri;
    if (uri.scheme == 'package' || uri.scheme == 'dart') {
      return uri.toString();
    }
    // A library outside `lib` has an `asset:` URI and can only be imported
    // with a path relative to the generated file.
    if (uri.scheme == 'asset' && uri.pathSegments.first == packageName) {
      final libraryPath = uri.pathSegments.skip(1).join('/');
      return p.url.relative(libraryPath, from: p.url.dirname(outputPath));
    }
    return null;
  }
}
