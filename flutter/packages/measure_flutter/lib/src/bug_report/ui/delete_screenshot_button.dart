import 'package:flutter/widgets.dart';

import 'bug_report_button.dart';
import 'bug_report_icons.dart';
import 'bug_report_palette.dart';

class DeleteScreenshotButton extends StatelessWidget {
  final VoidCallback onDelete;
  final BugReportPalette palette;

  const DeleteScreenshotButton({
    super.key,
    required this.onDelete,
    required this.palette,
  });

  @override
  Widget build(BuildContext context) {
    return BugReportButton(
      onPressed: onDelete,
      semanticLabel: 'Remove screenshot',
      child: Padding(
        padding: const EdgeInsets.all(8),
        child: Container(
          width: 28,
          height: 28,
          decoration: BoxDecoration(
            color: palette.background.withAlpha(230),
            shape: BoxShape.circle,
            border: Border.all(color: palette.divider),
          ),
          alignment: Alignment.center,
          child: BugReportIcon(
            BugReportIconKind.close,
            color: palette.text,
            size: 16,
          ),
        ),
      ),
    );
  }
}
