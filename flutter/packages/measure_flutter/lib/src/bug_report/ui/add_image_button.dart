import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_button.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_icon.dart';
import 'package:measure_flutter/src/bug_report/ui/bug_report_palette.dart';

class AddImageButton extends StatelessWidget {
  final String text;
  final BugReportPalette palette;
  final VoidCallback onPressed;
  final bool isLoading;

  const AddImageButton({
    super.key,
    required this.text,
    required this.palette,
    required this.onPressed,
    this.isLoading = false,
  });

  @override
  Widget build(BuildContext context) {
    final label = isLoading ? 'Loading...' : text;
    final color = isLoading ? palette.disabled : palette.button;
    return Padding(
      padding: const EdgeInsets.all(16),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 480),
        child: BugReportButton(
          label: label,
          onPressed: isLoading ? null : onPressed,
          child: Container(
            padding: const EdgeInsets.symmetric(vertical: 12, horizontal: 16),
            decoration: BoxDecoration(
              border: Border.all(color: palette.outline),
              borderRadius: BorderRadius.circular(24),
            ),
            child: Row(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                BugReportIcon(BugReportIconType.image, color: color, size: 20),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    label,
                    style: TextStyle(
                      color: color,
                      fontSize: 16,
                      fontWeight: FontWeight.w600,
                    ),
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
