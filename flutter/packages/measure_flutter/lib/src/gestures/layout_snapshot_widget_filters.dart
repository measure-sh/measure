import 'package:flutter/widgets.dart';

// Material and Cupertino widgets are recognized by name. The SDK can't check
// for their types, because an app can get them from the Flutter SDK or from
// the `material_ui` and `cupertino_ui` packages, and those declare different
// classes. The name comes from the app's `widgetFilter`. For a widget that is
// not in it, the name of the runtime type is used, which only matches in a
// build that is not obfuscated.

const Set<String> _designWidgets = {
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

const Set<String> _clickableDesignWidgets = {
  'FilledButton',
  'OutlinedButton',
  'TextButton',
  'ElevatedButton',
  'MaterialButton',
  'IconButton',
  'FloatingActionButton',
  'CupertinoButton',
  'ListTile',
  'PopupMenuButton',
  'PopupMenuItem',
  'DropdownButton',
  'DropdownMenuItem',
  'ExpansionTile',
  'Card',
  'InputChip',
  'ActionChip',
  'FilterChip',
  'ChoiceChip',
  'Checkbox',
  'Switch',
  'Radio',
  'CupertinoSwitch',
  'CheckboxListTile',
  'SwitchListTile',
  'RadioListTile',
  'Slider',
  'RangeSlider',
  'CupertinoSlider',
  'TextField',
  'TextFormField',
  'CupertinoTextField',
  'Stepper',
};

const Map<String, String> _designWidgetElementTypes = {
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
};

const Set<String> _inputDesignWidgets = {
  'TextField',
  'TextFormField',
  'CupertinoTextField',
};

/// Returns an un-obfuscated name for the given widget, null if the widget is
/// not in [widgetFilter] and is not one of the widgets library types below.
String? getWidgetName(Widget widget, Map<Type, String>? widgetFilter) {
  final name = widgetFilter?[widget.runtimeType];
  if (name != null) {
    return name;
  }
  return switch (widget) {
    Container _ => 'Container',
    Row _ => 'Row',
    Column _ => 'Column',
    ListView _ => 'ListView',
    PageView _ => 'PageView',
    SingleChildScrollView _ => 'SingleChildScrollView',
    ScrollView _ => 'ScrollView',
    Text _ => 'Text',
    RichText _ => 'RichText',
    _ => _designWidgetNameOf(widget.runtimeType),
  };
}

/// Returns an un-obfuscated name for the given widget if it responds to
/// clicks, null otherwise.
String? getClickableWidgetName(Widget widget, Map<Type, String>? widgetFilter) {
  if (widget is GestureDetector) {
    final hasHandler = widget.onTap != null ||
        widget.onDoubleTap != null ||
        widget.onLongPress != null;
    return hasHandler ? 'GestureDetector' : null;
  }
  final name = _nameOf(widget, widgetFilter);
  if (name == null || !_clickableDesignWidgets.contains(name)) {
    return null;
  }
  return _isEnabled(name, widget) ? name : null;
}

/// Returns an un-obfuscated name for the given widget
/// type, null if no match is found.
String? getScrollableWidgetName(Widget widget) {
  return switch (widget) {
    ListView _ => 'ListView',
    PageView _ => 'PageView',
    SingleChildScrollView _ => 'SingleChildScrollView',
    ScrollView _ => 'ScrollView',
    _ => null,
  };
}

/// Returns the element type for the given widget based on its semantic purpose.
/// Returns "container" as the default if no specific match is found.
String getWidgetElementType(Widget widget, Map<Type, String>? widgetFilter) {
  final designType = _designWidgetElementTypes[_nameOf(widget, widgetFilter)];
  if (designType != null) {
    return designType;
  }
  return switch (widget) {
    GestureDetector _ => 'button',
    Text _ => 'text',
    RichText _ => 'text',
    ListView _ => 'list',
    _ => 'container',
  };
}

/// Whether the widget is a Material or Cupertino text input.
bool isInputWidget(Widget widget, Map<Type, String>? widgetFilter) {
  return _inputDesignWidgets.contains(_nameOf(widget, widgetFilter));
}

String? _nameOf(Widget widget, Map<Type, String>? widgetFilter) {
  return widgetFilter?[widget.runtimeType] ??
      _designWidgetNameOf(widget.runtimeType);
}

/// Returns the name of [type] without its type arguments, if it is the name
/// of a Material or Cupertino widget.
String? _designWidgetNameOf(Type type) {
  final typeName = type.toString();
  final typeArgumentsStart = typeName.indexOf('<');
  final name = typeArgumentsStart == -1
      ? typeName
      : typeName.substring(0, typeArgumentsStart);
  return _designWidgets.contains(name) ? name : null;
}

/// Whether the Material or Cupertino widget called [name] has a handler set.
///
/// The widget is read as dynamic because the SDK does not import its class. A
/// widget of the app that only shares the name does not have these members,
/// and is not treated as clickable.
bool _isEnabled(String name, dynamic widget) {
  try {
    return switch (name) {
      'FilledButton' ||
      'OutlinedButton' ||
      'TextButton' ||
      'ElevatedButton' ||
      'MaterialButton' ||
      'CupertinoButton' ||
      'PopupMenuButton' ||
      'PopupMenuItem' =>
        widget.enabled == true,
      'IconButton' ||
      'FloatingActionButton' ||
      'InputChip' ||
      'ActionChip' =>
        widget.onPressed != null,
      'DropdownButton' ||
      'Checkbox' ||
      'Switch' ||
      'CupertinoSwitch' ||
      'CheckboxListTile' ||
      'SwitchListTile' ||
      'Slider' ||
      'RangeSlider' ||
      'CupertinoSlider' =>
        widget.onChanged != null,
      'FilterChip' || 'ChoiceChip' => widget.onSelected != null,
      _ => true,
    };
  } on NoSuchMethodError {
    return false;
  }
}
