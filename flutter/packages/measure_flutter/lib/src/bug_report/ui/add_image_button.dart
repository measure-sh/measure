import 'package:flutter/widgets.dart';

import 'bug_report_button.dart';
import 'bug_report_icons.dart';
import 'bug_report_palette.dart';

class AddImageButton extends StatelessWidget {
  final String label;
  final BugReportPalette palette;
  final VoidCallback onPressed;
  final bool isLoading;

  const AddImageButton({
    super.key,
    required this.label,
    required this.palette,
    required this.onPressed,
    this.isLoading = false,
  });

  @override
  Widget build(BuildContext context) {
    final text = isLoading ? 'Loading...' : label;
    return Padding(
      padding: const EdgeInsets.all(16),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 480),
        child: BugReportButton(
          onPressed: isLoading ? null : onPressed,
          semanticLabel: text,
          child: Container(
            height: 44,
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(22),
              border: Border.all(color: palette.primary),
            ),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                if (isLoading)
                  BugReportSpinner(color: palette.primary)
                else
                  BugReportIcon(BugReportIconKind.photo,
                      color: palette.primary),
                const SizedBox(width: 8),
                Text(
                  text,
                  style: TextStyle(
                    color: palette.primary,
                    fontSize: 16,
                    fontWeight: FontWeight.w500,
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
