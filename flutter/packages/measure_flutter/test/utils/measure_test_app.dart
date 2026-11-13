import 'package:flutter/widgets.dart';
import 'package:measure_flutter/src/gestures/msr_gesture_detector.dart';

import 'widgets_app_host.dart';

Widget measureApp({Key? detectorKey, Widget child = const SizedBox()}) {
  return widgetsAppHost(
    MsrGestureDetector(
      key: detectorKey,
      layoutSnapshotWidgetFilter: const {},
      onClick: (data, snapshot, timestamp) async {},
      onLongClick: (data, snapshot, timestamp) async {},
      onScroll: (data) async {},
      child: child,
    ),
  );
}
