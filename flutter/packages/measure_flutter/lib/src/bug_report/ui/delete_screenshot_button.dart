import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_button.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_icon.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';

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
      label: 'Remove screenshot',
      onPressed: onDelete,
      child: Center(
        widthFactor: 1,
        heightFactor: 1,
        child: Container(
          width: 28,
          height: 28,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: palette.closeButtonBackground,
            shape: BoxShape.circle,
          ),
          child: BugReportIcon(BugReportIconType.close, color: palette.text, size: 18),
        ),
      ),
    );
  }
}
