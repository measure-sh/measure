import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';
import 'package:measure_flutter/src/config/config_provider.dart';

/// Text input for the bug description, built on [EditableText] so it works
/// without Material or Cupertino. It keeps tap to place the cursor, long press
/// and double tap to select, and a toolbar to cut, copy, paste and select all.
class BugReportInput extends StatefulWidget {
  final ConfigProvider configProvider;
  final TextEditingController controller;
  final String placeholder;
  final BugReportPalette palette;

  const BugReportInput({
    super.key,
    required this.configProvider,
    required this.controller,
    required this.placeholder,
    required this.palette,
  });

  @override
  State<BugReportInput> createState() => _BugReportInputState();
}

class _BugReportInputState extends State<BugReportInput>
    implements TextSelectionGestureDetectorBuilderDelegate {
  final FocusNode _focusNode = FocusNode();
  late final TextSelectionGestureDetectorBuilder _gestures =
      TextSelectionGestureDetectorBuilder(delegate: this);

  @override
  final GlobalKey<EditableTextState> editableTextKey =
      GlobalKey<EditableTextState>();

  @override
  bool get forcePressEnabled => false;

  @override
  bool get selectionEnabled => true;

  bool _showSelectionHandles = false;

  /// Shows handles only after the cursor or selection is set by touch, the
  /// same rule Flutter's text fields use, so typing does not show a handle.
  void _handleSelectionChanged(
      TextSelection selection, SelectionChangedCause? cause) {
    final show = _gestures.shouldShowSelectionToolbar &&
        cause != SelectionChangedCause.keyboard &&
        (cause == SelectionChangedCause.longPress ||
            widget.controller.text.isNotEmpty);
    if (show != _showSelectionHandles) {
      setState(() => _showSelectionHandles = show);
    }
  }

  @override
  void dispose() {
    _focusNode.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final palette = widget.palette;
    const textStyle = TextStyle(fontSize: 16, height: 1.4);
    return Padding(
      padding: const EdgeInsets.all(24),
      child: _gestures.buildGestureDetector(
        behavior: HitTestBehavior.translucent,
        child: Stack(
          children: [
            ValueListenableBuilder<TextEditingValue>(
              valueListenable: widget.controller,
              builder: (context, value, _) => value.text.isEmpty
                  ? ExcludeSemantics(
                      child: Text(
                        widget.placeholder,
                        style: textStyle.copyWith(color: palette.secondaryText),
                      ),
                    )
                  : const SizedBox.shrink(),
            ),
            Semantics(
              label: widget.placeholder,
              textField: true,
              child: EditableText(
                key: editableTextKey,
                controller: widget.controller,
                focusNode: _focusNode,
                autofocus: false,
                maxLines: null,
                expands: true,
                keyboardType: TextInputType.multiline,
                textCapitalization: TextCapitalization.sentences,
                inputFormatters: [
                  LengthLimitingTextInputFormatter(
                    widget.configProvider.maxDescriptionLengthInBugReport,
                  ),
                ],
                style: textStyle.copyWith(color: palette.text),
                cursorColor: palette.primary,
                backgroundCursorColor: palette.secondaryText,
                selectionColor: palette.primary.withAlpha(77),
                keyboardAppearance: palette.brightness,
                rendererIgnoresPointer: true,
                showSelectionHandles: _showSelectionHandles,
                onSelectionChanged: _handleSelectionChanged,
                selectionControls: _HandleControls(palette.primary),
                contextMenuBuilder: (context, editableTextState) =>
                    _SelectionToolbar(
                  editableTextState: editableTextState,
                  palette: palette,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Round selection handles in the accent color. The toolbar is drawn by
/// [_SelectionToolbar] through [EditableText.contextMenuBuilder].
class _HandleControls extends TextSelectionControls
    with TextSelectionHandleControls {
  static const double _size = 18;
  final Color color;

  _HandleControls(this.color);

  @override
  Size getHandleSize(double textLineHeight) => const Size(_size, _size);

  @override
  Offset getHandleAnchor(TextSelectionHandleType type, double textLineHeight) {
    switch (type) {
      case TextSelectionHandleType.left:
        return const Offset(_size, 0);
      case TextSelectionHandleType.right:
        return Offset.zero;
      case TextSelectionHandleType.collapsed:
        return const Offset(_size / 2, 0);
    }
  }

  @override
  Widget buildHandle(
    BuildContext context,
    TextSelectionHandleType type,
    double textLineHeight, [
    VoidCallback? onTap,
  ]) {
    final BorderRadius radius;
    switch (type) {
      case TextSelectionHandleType.left:
        radius = const BorderRadius.only(
          bottomLeft: Radius.circular(_size),
          bottomRight: Radius.circular(_size),
          topLeft: Radius.circular(_size),
        );
      case TextSelectionHandleType.right:
        radius = const BorderRadius.only(
          bottomLeft: Radius.circular(_size),
          bottomRight: Radius.circular(_size),
          topRight: Radius.circular(_size),
        );
      case TextSelectionHandleType.collapsed:
        radius = BorderRadius.circular(_size);
    }
    return GestureDetector(
      onTap: onTap,
      child: Container(
        width: _size,
        height: _size,
        decoration: BoxDecoration(color: color, borderRadius: radius),
      ),
    );
  }
}

/// The cut, copy, paste and select all bar shown above a selection.
class _SelectionToolbar extends StatelessWidget {
  final EditableTextState editableTextState;
  final BugReportPalette palette;

  const _SelectionToolbar({
    required this.editableTextState,
    required this.palette,
  });

  static String? _labelFor(ContextMenuButtonItem item) {
    if (item.label != null) return item.label;
    switch (item.type) {
      case ContextMenuButtonType.cut:
        return 'Cut';
      case ContextMenuButtonType.copy:
        return 'Copy';
      case ContextMenuButtonType.paste:
        return 'Paste';
      case ContextMenuButtonType.selectAll:
        return 'Select all';
      default:
        return null;
    }
  }

  @override
  Widget build(BuildContext context) {
    final items = [
      for (final item in editableTextState.contextMenuButtonItems)
        if (_labelFor(item) case final label?) (label, item.onPressed),
    ];
    if (items.isEmpty) return const SizedBox.shrink();

    final anchors = editableTextState.contextMenuAnchors;
    final padding = MediaQuery.paddingOf(context);
    return Padding(
      padding: EdgeInsets.fromLTRB(8, padding.top + 8, 8, 8),
      child: CustomSingleChildLayout(
        delegate: TextSelectionToolbarLayoutDelegate(
          anchorAbove: anchors.primaryAnchor - Offset(8, padding.top + 16),
          anchorBelow: (anchors.secondaryAnchor ?? anchors.primaryAnchor) -
              Offset(8, padding.top - 24),
        ),
        child: Container(
          decoration: BoxDecoration(
            color: palette.toastBackground,
            borderRadius: BorderRadius.circular(8),
          ),
          // The toolbar is shown in an overlay, outside the screen's text
          // style.
          child: DefaultTextStyle(
            style: TextStyle(color: palette.toastText, fontSize: 14),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (final (label, onPressed) in items)
                  GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onTap: onPressed,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                          horizontal: 14, vertical: 10),
                      child: Text(label),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
