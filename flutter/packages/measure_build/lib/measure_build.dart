import 'package:build/build.dart';
import 'package:measure_build/src/builders/widget_analyzer_builder.dart';

Builder widgetAnalyzerBuilder(BuilderOptions options) {
  final outputPath = _outputPath(options);
  final scanDirs = options.config['scan_directories'];
  final List<String> scanDirectories;
  if (scanDirs is List) {
    scanDirectories = scanDirs.whereType<String>().toList();
  } else {
    scanDirectories = kDefaultScanDirectories;
  }
  final variableName = _stringOption(options, 'variable_name') ?? kDefaultVariableName;
  final relativePath = outputPath.substring(kLibPrefixLength);

  return WidgetAnalyzerBuilder(
    buildExtensions: {
      r'$lib$': [relativePath],
    },
    outputPath: outputPath,
    scanDirectories: scanDirectories,
    variableName: variableName,
  );
}

/// Returns the default path if the configured one is not a Dart file in `lib`,
/// because build_runner fails the build for any other path.
String _outputPath(BuilderOptions options) {
  final path = _stringOption(options, 'output_path');
  if (path == null) return kDefaultOutputPath;
  if (path.startsWith(kLibPrefix) && path.endsWith('.dart') && !path.contains('..')) return path;
  log.warning('Ignored the option output_path, expected a Dart file in lib/ but found: $path');
  return kDefaultOutputPath;
}

/// Returns null for an option of the wrong type, so that a mistake in the
/// configuration does not fail the build.
String? _stringOption(BuilderOptions options, String name) {
  final value = options.config[name];
  if (value == null || value is String) return value as String?;
  log.warning('Ignored the option $name, expected text but found: $value');
  return null;
}
