# measure_build

`measure_build` scans your Flutter project and generates a map of the widget types the Measure SDK
should know by name. The SDK uses this map to capture layout snapshots and click events with proper
widget type information, including in builds that use `--obfuscate`.

The map contains:

* Every public widget your project declares.
* The Material and Cupertino widgets the SDK tracks, such as `ElevatedButton`, `ListTile` and
  `CupertinoButton`. They are taken from the Flutter SDK and from the `material_ui` and
  `cupertino_ui` packages, whichever your app depends on.
* The type arguments your code uses for generic widgets, such as `DropdownButton<String>`.

* [Usage](#usage)
* [Configuration](#configuration)

## Usage

### 1. Install

Add `measure_build` as a dev dependency:

```yaml
dev_dependencies:
  measure_build: ^0.1.0
  build_runner: ^2.4.0
```

### 2. Run the code generator

```bash
dart run build_runner build
```

This generates `lib/msr_widgets.g.dart` containing a map named `widgetFilter`. Run it again after you
add new widget types or move to the `material_ui` or `cupertino_ui` packages.

### 3. Use in Measure SDK initialization

Import the generated file and pass the map to your Measure configuration:

```dart
import 'package:your_app/msr_widgets.g.dart';
import 'package:measure_flutter/measure_flutter.dart';

final config = MeasureConfig(
  widgetFilter: widgetFilter,
);
```

## Configuration

You can customize the builder's behavior in `build.yaml`:

```yaml
targets:
  $default:
    builders:
      measure_build|widget_analyzer:
        # Custom output path (default: 'lib/msr_widgets.g.dart')
        output_path: lib/src/msr/msr_widgets.g.dart

        # Directories to scan for widgets (default: ['lib'])
        scan_directories:
          - lib
          - custom_widgets
        
        # Variable name for the generated map (default: 'widgetFilter')
        variable_name: msrWidgetFilter
```

* `output_path` — the path where the generated file will be saved. Defaults to '
  lib/msr_widgets.g.dart'.
* `scan_directories` — a list of directories to scan for widgets. Defaults to ['lib'].
* `variable_name` — the variable name of the generated map. Defaults to 'widgetFilter'.
