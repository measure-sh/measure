import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';

const double _handleSize = 22;

/// Round handles for changing the selected text.
class BugReportSelectionHandles extends TextSelectionControls
    with TextSelectionHandleControls {
  final Color color;

  BugReportSelectionHandles(this.color);

  // EditableText drops the visible handles when it gets controls that are not
  // equal to the previous ones, which would be on every rebuild.
  @override
  bool operator ==(Object other) =>
      other is BugReportSelectionHandles && other.color == color;

  @override
  int get hashCode => color.hashCode;

  @override
  Size getHandleSize(double textLineHeight) => const Size.square(_handleSize);

  @override
  Offset getHandleAnchor(TextSelectionHandleType type, double textLineHeight) {
    return switch (type) {
      TextSelectionHandleType.left => const Offset(_handleSize, 0),
      TextSelectionHandleType.right => Offset.zero,
      TextSelectionHandleType.collapsed => const Offset(_handleSize / 2, -4),
    };
  }

  @override
  Widget buildHandle(
    BuildContext context,
    TextSelectionHandleType type,
    double textLineHeight, [
    VoidCallback? onTap,
  ]) {
    // iOS moves the cursor by dragging in the text and shows no handle for it.
    if (type == TextSelectionHandleType.collapsed &&
        defaultTargetPlatform == TargetPlatform.iOS) {
      return const SizedBox.shrink();
    }
    // The corner that touches the text is square, like the handles on Android.
    const round = Radius.circular(_handleSize / 2);
    return GestureDetector(
      onTap: onTap,
      behavior: HitTestBehavior.translucent,
      child: SizedBox.square(
        dimension: _handleSize,
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: color,
            borderRadius: BorderRadius.only(
              topLeft: type == TextSelectionHandleType.right ? Radius.zero : round,
              topRight: type == TextSelectionHandleType.left ? Radius.zero : round,
              bottomLeft: round,
              bottomRight: round,
            ),
          ),
        ),
      ),
    );
  }
}

/// The cut, copy, paste and select all menu. Uses the system menu on iOS
/// versions that have one.
class BugReportContextMenu extends StatelessWidget {
  final EditableTextState editableTextState;
  final BugReportPalette palette;

  const BugReportContextMenu({
    super.key,
    required this.editableTextState,
    required this.palette,
  });

  @override
  Widget build(BuildContext context) {
    if (SystemContextMenu.isSupportedByField(editableTextState)) {
      return SystemContextMenu.editableText(editableTextState: editableTextState);
    }
    final anchors = editableTextState.contextMenuAnchors;
    final topPadding = MediaQuery.paddingOf(context).top + 8;
    final offset = Offset(8, topPadding);
    return Padding(
      padding: EdgeInsets.fromLTRB(8, topPadding, 8, 8),
      child: CustomSingleChildLayout(
        delegate: TextSelectionToolbarLayoutDelegate(
          anchorAbove: anchors.primaryAnchor - offset - const Offset(0, 8),
          anchorBelow:
              (anchors.secondaryAnchor ?? anchors.primaryAnchor) - offset + const Offset(0, 24),
        ),
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: palette.background,
            border: Border.all(color: palette.outline),
            borderRadius: BorderRadius.circular(8),
            boxShadow: const [BoxShadow(color: Color(0x33000000), blurRadius: 8)],
          ),
          child: Wrap(
            children: [
              for (final item in editableTextState.contextMenuButtonItems)
                if (_labelOf(context, item) case final label?)
                  _MenuButton(label: label, onPressed: item.onPressed, palette: palette),
            ],
          ),
        ),
      ),
    );
  }

  String? _labelOf(BuildContext context, ContextMenuButtonItem item) {
    final localizations = WidgetsLocalizations.of(context);
    return item.label ??
        switch (item.type) {
          ContextMenuButtonType.cut => localizations.cutButtonLabel,
          ContextMenuButtonType.copy => localizations.copyButtonLabel,
          ContextMenuButtonType.paste => localizations.pasteButtonLabel,
          ContextMenuButtonType.selectAll => localizations.selectAllButtonLabel,
          _ => null,
        };
  }
}

class _MenuButton extends StatelessWidget {
  final String label;
  final VoidCallback? onPressed;
  final BugReportPalette palette;

  const _MenuButton({
    required this.label,
    required this.onPressed,
    required this.palette,
  });

  @override
  Widget build(BuildContext context) {
    return Semantics(
      button: true,
      child: GestureDetector(
        onTap: onPressed,
        behavior: HitTestBehavior.opaque,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 14),
          child: Text(
            label,
            // The menu is in the app's overlay, so it would inherit the
            // app's text style.
            style: TextStyle(
              inherit: false,
              color: palette.text,
              fontSize: 14,
              height: 1.4,
              fontWeight: FontWeight.w500,
              textBaseline: TextBaseline.alphabetic,
            ),
          ),
        ),
      ),
    );
  }
}
