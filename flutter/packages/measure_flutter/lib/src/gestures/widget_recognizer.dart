import 'package:flutter/widgets.dart';

import 'layout_snapshot_widget_filters.dart';

/// Element types of the widgets in `material_ui` and `cupertino_ui`, by name.
///
/// The SDK does not depend on those packages, so it can only match their
/// widgets by name. An app's own widget with one of these names is treated the
/// same way.
const _elementTypes = <String, String>{
  'FilledButton': 'button',
  'OutlinedButton': 'button',
  'TextButton': 'button',
  'ElevatedButton': 'button',
  'CupertinoButton': 'button',
  'MaterialButton': 'button',
  'IconButton': 'button',
  'FloatingActionButton': 'button',
  'PopupMenuButton': 'button',
  'PopupMenuItem': 'button',
  'ExpansionTile': 'button',
  'InkWell': 'button',
  'InkResponse': 'button',
  'InputChip': 'button',
  'ActionChip': 'button',
  'FilterChip': 'button',
  'ChoiceChip': 'button',
  'TextField': 'input',
  'TextFormField': 'input',
  'CupertinoTextField': 'input',
  'Checkbox': 'checkbox',
  'CheckboxListTile': 'checkbox',
  'Switch': 'checkbox',
  'CupertinoSwitch': 'checkbox',
  'SwitchListTile': 'checkbox',
  'Radio': 'radio',
  'RadioListTile': 'radio',
  'DropdownButton': 'dropdown',
  'DropdownMenuItem': 'dropdown',
  'Slider': 'slider',
  'RangeSlider': 'slider',
  'CupertinoSlider': 'slider',
  'ListTile': 'list',
  'Card': 'container',
  'Stepper': 'container',
  'Scaffold': 'container',
  'CupertinoPageScaffold': 'container',
  'MaterialApp': 'container',
  'CupertinoApp': 'container',
};

/// Names that get their own node in a layout snapshot.
const _snapshotNames = <String>{
  'FilledButton',
  'OutlinedButton',
  'TextButton',
  'ElevatedButton',
  'CupertinoButton',
  'MaterialButton',
  'IconButton',
  'FloatingActionButton',
  'ListTile',
  'PopupMenuButton',
  'PopupMenuItem',
  'DropdownButton',
  'DropdownMenuItem',
  'ExpansionTile',
  'Card',
  'Scaffold',
  'CupertinoPageScaffold',
  'MaterialApp',
  'CupertinoApp',
};

/// Names that can be the target of a tap.
///
/// Whether a widget is enabled cannot be read from its name. Widgets that
/// contain a [GestureDetector], such as the Material buttons, are left out,
/// because that detector already reports a tap only when they are enabled.
const _clickableNames = <String>{
  'CupertinoButton',
  'ListTile',
  'DropdownMenuItem',
  'ExpansionTile',
  'Card',
  'Radio',
  'RadioListTile',
  'Slider',
  'RangeSlider',
  'CupertinoSlider',
  'TextField',
  'TextFormField',
  'CupertinoTextField',
  'Stepper',
};

/// Names widgets from Flutter, `material_ui` and `cupertino_ui`.
///
/// Create one for each walk of the widget tree. It remembers the types it has
/// already seen.
class WidgetRecognizer {
  final Map<Type, String>? _widgetFilter;
  final _knownNames = <Type, String?>{};

  WidgetRecognizer(this._widgetFilter);

  /// Returns the name [widget] has in a layout snapshot, null if it does not
  /// get its own node.
  String? snapshotName(Widget widget) {
    final name = _widgetFilter?[widget.runtimeType] ?? getFrameworkWidgetName(widget);
    if (name != null || isFrameworkWidget(widget)) return name;
    final known = _knownName(widget);
    return _snapshotNames.contains(known) ? known : null;
  }

  /// Returns the name of [widget] if it can be tapped, null otherwise.
  String? tappableName(Widget widget) {
    final name = getClickableWidgetName(widget);
    if (name != null || isFrameworkWidget(widget)) return name;
    final known = _knownName(widget);
    return _clickableNames.contains(known) ? known : null;
  }

  /// Returns the element type of [widget], "container" if there is no better
  /// match.
  String elementType(Widget widget) {
    if (isFrameworkWidget(widget)) return getWidgetElementType(widget);
    return _elementTypes[_knownName(widget)] ?? 'container';
  }

  bool isInputField(Widget widget) => elementType(widget) == 'input';

  String? _knownName(Widget widget) {
    final type = widget.runtimeType;
    return _knownNames.putIfAbsent(type, () {
      final mapped = _widgetFilter?[type];
      if (_elementTypes.containsKey(mapped)) return mapped;
      final name = type.toString().split('<').first;
      return _elementTypes.containsKey(name) ? name : null;
    });
  }
}
