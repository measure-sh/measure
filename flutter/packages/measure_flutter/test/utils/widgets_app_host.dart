import 'package:flutter/widgets.dart';

/// Hosts [home] in a [WidgetsApp] with no Material or Cupertino ancestors.
Widget widgetsAppHost(
  Widget home, {
  List<NavigatorObserver> navigatorObservers = const [],
}) {
  return WidgetsApp(
    color: const Color(0xFF000000),
    home: home,
    navigatorObservers: navigatorObservers,
    pageRouteBuilder: <T>(RouteSettings settings, WidgetBuilder builder) =>
        PageRouteBuilder<T>(
      settings: settings,
      pageBuilder: (context, _, __) => builder(context),
    ),
  );
}
