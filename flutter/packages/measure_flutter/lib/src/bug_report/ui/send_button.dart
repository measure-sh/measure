import 'package:flutter/widgets.dart';

import 'bug_report_button.dart';
import 'bug_report_palette.dart';

class SendButton extends StatelessWidget {
  final String label;
  final BugReportPalette palette;
  final VoidCallback onSend;
  final bool enabled;

  const SendButton({
    super.key,
    required this.label,
    required this.palette,
    required this.onSend,
    required this.enabled,
  });

  @override
  Widget build(BuildContext context) {
    return BugReportButton(
      onPressed: enabled ? onSend : null,
      semanticLabel: label,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
        child: Text(
          label,
          style: TextStyle(
            color: palette.primary,
            fontSize: 17,
            fontWeight: FontWeight.w600,
          ),
        ),
      ),
    );
  }
}
