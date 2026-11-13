import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:measure_flutter/src/config/measure_config.dart';
import 'package:measure_flutter/src/measure_initializer.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('passes every MeasureConfig field to the config provider', () {
    final initializer = MeasureInitializer(
      const MeasureConfig(
        enableLogging: true,
        autoStart: false,
        enableDiagnosticMode: true,
        widgetFilter: {_CheckoutButton: 'CheckoutButton'},
      ),
    );

    final provider = initializer.configProvider;
    expect(provider.enableLogging, true);
    expect(provider.autoStart, false);
    expect(provider.enableDiagnosticMode, true);
    expect(provider.widgetFilter, {_CheckoutButton: 'CheckoutButton'});
  });
}

class _CheckoutButton extends StatelessWidget {
  const _CheckoutButton();

  @override
  Widget build(BuildContext context) => const SizedBox();
}
