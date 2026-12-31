import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_button.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';

class SendButton extends StatelessWidget {
  final String text;
  final BugReportPalette palette;
  final VoidCallback? onSend;

  const SendButton({
    super.key,
    required this.text,
    required this.palette,
    required this.onSend,
  });

  @override
  Widget build(BuildContext context) {
    return BugReportButton(
      label: text,
      onPressed: onSend,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: Center(
          widthFactor: 1,
          heightFactor: 1,
          child: Text(
            text,
            maxLines: 1,
            style: TextStyle(
              color: onSend == null ? palette.disabled : palette.button,
              fontSize: 16,
              fontWeight: FontWeight.w600,
            ),
          ),
        ),
      ),
    );
  }
}
