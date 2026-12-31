import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';
import 'package:measure_flutter/src/bug_report/ui/text_selection.dart';

/// The description field of the bug report screen.
class BugReportInput extends StatefulWidget {
  final TextEditingController controller;
  final String placeholder;
  final int maxLength;
  final BugReportPalette palette;

  const BugReportInput({
    super.key,
    required this.controller,
    required this.placeholder,
    required this.maxLength,
    required this.palette,
  });

  @override
  State<BugReportInput> createState() => _BugReportInputState();
}

class _BugReportInputState extends State<BugReportInput>
    implements TextSelectionGestureDetectorBuilderDelegate {
  final FocusNode _focusNode = FocusNode();
  late final _gestures = TextSelectionGestureDetectorBuilder(delegate: this);
  bool _showSelectionHandles = false;

  @override
  final GlobalKey<EditableTextState> editableTextKey = GlobalKey<EditableTextState>();

  @override
  bool get forcePressEnabled => defaultTargetPlatform == TargetPlatform.iOS;

  @override
  bool get selectionEnabled => true;

  @override
  void dispose() {
    _focusNode.dispose();
    super.dispose();
  }

  void _onSelectionChanged(TextSelection selection, SelectionChangedCause? cause) {
    final showHandles = _gestures.shouldShowSelectionToolbar &&
        cause != SelectionChangedCause.keyboard &&
        (cause == SelectionChangedCause.longPress || widget.controller.text.isNotEmpty);
    if (showHandles != _showSelectionHandles) {
      setState(() => _showSelectionHandles = showHandles);
    }
    if (cause == SelectionChangedCause.longPress) {
      editableTextKey.currentState?.bringIntoView(selection.extent);
    }
  }

  void _onSelectionHandleTapped() {
    if (widget.controller.selection.isCollapsed) {
      editableTextKey.currentState?.toggleToolbar();
    }
  }

  // Screen readers send this action in place of a touch, so the gesture
  // detector does not see it.
  void _onSemanticsTap() {
    final controller = widget.controller;
    if (!controller.selection.isValid) {
      controller.selection = TextSelection.collapsed(offset: controller.text.length);
    }
    editableTextKey.currentState?.requestKeyboard();
  }

  // A method and not a closure in build, because EditableText drops the
  // selection handles when it gets a new builder.
  Widget _buildContextMenu(BuildContext context, EditableTextState state) {
    return BugReportContextMenu(editableTextState: state, palette: widget.palette);
  }

  @override
  Widget build(BuildContext context) {
    final palette = widget.palette;
    const style = TextStyle(fontSize: 16, height: 1.4);
    final field = Stack(
      children: [
        ValueListenableBuilder(
          valueListenable: widget.controller,
          builder: (context, value, child) =>
              value.text.isEmpty ? child! : const SizedBox.shrink(),
          child: ExcludeSemantics(
            child: Text(
              widget.placeholder,
              style: style.copyWith(color: palette.secondaryText),
            ),
          ),
        ),
        EditableText(
          key: editableTextKey,
          controller: widget.controller,
          focusNode: _focusNode,
          style: style.copyWith(color: palette.text),
          cursorColor: palette.button,
          backgroundCursorColor: palette.disabled,
          selectionColor: palette.button.withAlpha(0x40),
          selectionControls: BugReportSelectionHandles(palette.button),
          showSelectionHandles: _showSelectionHandles,
          onSelectionChanged: _onSelectionChanged,
          onSelectionHandleTapped: _onSelectionHandleTapped,
          contextMenuBuilder: _buildContextMenu,
          inputFormatters: [LengthLimitingTextInputFormatter(widget.maxLength)],
          keyboardAppearance: palette.brightness,
          textCapitalization: TextCapitalization.sentences,
          maxLines: null,
          expands: true,
          // The gesture detector below handles taps and drags.
          rendererIgnoresPointer: true,
        ),
      ],
    );
    return Semantics(
      container: true,
      label: widget.placeholder,
      onTap: _onSemanticsTap,
      child: _gestures.buildGestureDetector(
        behavior: HitTestBehavior.translucent,
        child: Padding(padding: const EdgeInsets.all(24), child: field),
      ),
    );
  }
}
