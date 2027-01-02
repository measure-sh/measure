import 'package:flutter/widgets.dart';

import '../screenshot/msr_mask.dart';
import 'layout_snapshot_widget_filters.dart';
import 'widget_recognizer.dart';

const int _labelMaxChars = 32;

/// The visible text and accessibility label captured for a clicked element.
class GestureLabels {
  final String? label;
  final String? semanticLabel;

  const GestureLabels(this.label, this.semanticLabel);

  static const GestureLabels empty = GestureLabels(null, null);
}

/// Extracts the gesture [GestureLabels] from the clicked [element]'s subtree.
///
/// The first visible [Text] found in tree order is captured and truncated.
/// Text from input fields is never captured, and `MsrMask`-wrapped subtrees are
/// skipped to honor the same masking applied to screenshots. An [element] inside
/// an `MsrMask` has no labels.
GestureLabels extractGestureLabels(
  Element element, {
  Map<Type, String>? widgetFilter,
}) {
  if (_isInsideMask(element)) return GestureLabels.empty;

  final recognizer = WidgetRecognizer(widgetFilter);
  String? label;
  String? semanticLabel;

  void visit(Element node) {
    if (label != null) {
      return;
    }

    final widget = node.widget;

    // Never capture text from input fields.
    if (widget is EditableText || recognizer.isInputField(widget)) {
      return;
    }

    if (widget is MsrMask) {
      return;
    }

    semanticLabel ??= _semanticLabelOf(widget);

    if (widget is Text) {
      label = _normalize(widget.data ?? widget.textSpan?.toPlainText());
      return;
    }
    if (widget is RichText) {
      label = _normalize(widget.text.toPlainText());
      return;
    }

    node.visitChildElements(visit);
  }

  visit(element);

  return GestureLabels(
    label != null ? _truncate(label!) : null,
    semanticLabel != null ? _truncate(semanticLabel!) : null,
  );
}

bool _isInsideMask(Element element) {
  var isMasked = false;
  element.visitAncestorElements((ancestor) {
    isMasked = ancestor.widget is MsrMask;
    return !isMasked;
  });
  return isMasked;
}

String? _semanticLabelOf(Widget widget) {
  if (widget is Semantics) {
    return _normalize(widget.properties.label) ?? _normalize(widget.properties.tooltip);
  }
  if (widget is Icon) return _normalize(widget.semanticLabel);
  if (widget is Image) return _normalize(widget.semanticLabel);
  return _normalize(getTooltipMessage(widget));
}

String? _normalize(String? value) {
  if (value == null) return null;
  final collapsed = value.trim().replaceAll(RegExp(r'\s+'), ' ');
  if (collapsed.isEmpty) return null;
  // Icon-font / non-text glyphs render as a □ box; require a real letter or
  // digit so those are not captured as labels.
  if (!collapsed.contains(RegExp(r'[\p{L}\p{N}]', unicode: true))) {
    return null;
  }
  return collapsed;
}

String _truncate(String value) {
  if (value.length > _labelMaxChars) {
    return '${value.substring(0, _labelMaxChars - 1)}…';
  }
  return value;
}
