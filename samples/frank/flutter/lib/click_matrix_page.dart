import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';

/// One of every widget type the SDK detects clicks on, each with its own label, so a
/// test can tap each control and check which target and layout snapshot was captured.
class ClickMatrixPage extends StatefulWidget {
  const ClickMatrixPage({super.key});

  @override
  State<ClickMatrixPage> createState() => _ClickMatrixPageState();
}

class _ClickMatrixPageState extends State<ClickMatrixPage> {
  bool _checkbox = false;
  bool _switch = false;
  bool _cupertinoSwitch = false;
  bool _checkboxTile = false;
  bool _switchTile = false;
  String _radio = 'a';
  String _radioTile = 'a';
  double _slider = 0.5;
  RangeValues _range = const RangeValues(0.2, 0.8);
  double _cupertinoSlider = 0.5;
  bool _filterChip = false;
  bool _choiceChip = false;
  String _dropdown = 'One';
  int _step = 0;
  String _lastAction = 'None';

  void _did(String action) => setState(() => _lastAction = action);

  @override
  Widget build(BuildContext context) {
    return DefaultTabController(
      length: 2,
      child: Scaffold(
        appBar: AppBar(
          title: const Text('Click Matrix'),
          bottom: const TabBar(
            tabs: [
              Tab(text: 'Tab One'),
              Tab(text: 'Tab Two'),
            ],
          ),
        ),
        floatingActionButton: FloatingActionButton(
          tooltip: 'Add FAB',
          onPressed: () => _did('FAB'),
          child: const Icon(Icons.add),
        ),
        body: TabBarView(
          children: [
            ListView(
              padding: const EdgeInsets.all(16),
              children: [
                Text('Last action: $_lastAction'),
                const _Header('Buttons'),
                ElevatedButton(
                  onPressed: () => _did('Elevated'),
                  child: const Text('Elevated Button'),
                ),
                FilledButton(
                  onPressed: () => _did('Filled'),
                  child: const Text('Filled Button'),
                ),
                OutlinedButton(
                  onPressed: () => _did('Outlined'),
                  child: const Text('Outlined Button'),
                ),
                TextButton(
                  onPressed: () => _did('Text'),
                  child: const Text('Text Button'),
                ),
                MaterialButton(
                  onPressed: () => _did('Material'),
                  child: const Text('Material Button'),
                ),
                CupertinoButton(
                  onPressed: () => _did('Cupertino'),
                  child: const Text('Cupertino Button'),
                ),
                IconButton(
                  tooltip: 'Icon Button',
                  onPressed: () => _did('Icon'),
                  icon: const Icon(Icons.favorite),
                ),
                const ElevatedButton(
                  onPressed: null,
                  child: Text('Disabled Button'),
                ),
                const _Header('Tappable areas'),
                InkWell(
                  onTap: () => _did('InkWell'),
                  child: const Padding(
                    padding: EdgeInsets.all(12),
                    child: Text('InkWell Area'),
                  ),
                ),
                InkResponse(
                  onTap: () => _did('InkResponse'),
                  child: const Padding(
                    padding: EdgeInsets.all(12),
                    child: Text('InkResponse Area'),
                  ),
                ),
                GestureDetector(
                  onTap: () => _did('GestureDetector'),
                  child: Container(
                    color: Colors.amber.shade100,
                    padding: const EdgeInsets.all(12),
                    child: const Text('GestureDetector Area'),
                  ),
                ),
                GestureDetector(
                  onLongPress: () => _did('LongPress'),
                  child: Container(
                    color: Colors.blue.shade100,
                    padding: const EdgeInsets.all(12),
                    child: const Text('Long Press Area'),
                  ),
                ),
                Card(
                  child: InkWell(
                    onTap: () => _did('Card'),
                    child: const Padding(
                      padding: EdgeInsets.all(12),
                      child: Text('Tappable Card'),
                    ),
                  ),
                ),
                PromoCard(onTap: () => _did('PromoCard')),
                const _Header('Lists'),
                ListTile(
                  title: const Text('List Tile'),
                  onTap: () => _did('ListTile'),
                ),
                const ExpansionTile(
                  title: Text('Expansion Tile'),
                  children: [ListTile(title: Text('Expanded Child'))],
                ),
                const _Header('Chips'),
                Wrap(
                  spacing: 8,
                  children: [
                    ActionChip(
                      label: const Text('Action Chip'),
                      onPressed: () => _did('ActionChip'),
                    ),
                    InputChip(
                      label: const Text('Input Chip'),
                      onPressed: () => _did('InputChip'),
                    ),
                    FilterChip(
                      label: const Text('Filter Chip'),
                      selected: _filterChip,
                      onSelected: (v) => setState(() => _filterChip = v),
                    ),
                    ChoiceChip(
                      label: const Text('Choice Chip'),
                      selected: _choiceChip,
                      onSelected: (v) => setState(() => _choiceChip = v),
                    ),
                  ],
                ),
                const _Header('Toggles'),
                Row(
                  children: [
                    Semantics(
                      label: 'Checkbox Control',
                      child: Checkbox(
                        value: _checkbox,
                        onChanged: (v) =>
                            setState(() => _checkbox = v ?? false),
                      ),
                    ),
                    const Text('Checkbox'),
                  ],
                ),
                Row(
                  children: [
                    Semantics(
                      label: 'Switch Control',
                      child: Switch(
                        value: _switch,
                        onChanged: (v) => setState(() => _switch = v),
                      ),
                    ),
                    const Text('Switch'),
                  ],
                ),
                Row(
                  children: [
                    Semantics(
                      label: 'Cupertino Switch Control',
                      child: CupertinoSwitch(
                        value: _cupertinoSwitch,
                        onChanged: (v) => setState(() => _cupertinoSwitch = v),
                      ),
                    ),
                    const Text('Cupertino Switch'),
                  ],
                ),
                RadioGroup<String>(
                  groupValue: _radio,
                  onChanged: (v) => setState(() => _radio = v ?? 'a'),
                  child: Row(
                    children: [
                      Semantics(
                        label: 'Radio Control',
                        child: const Radio<String>(value: 'b'),
                      ),
                      const Text('Radio'),
                    ],
                  ),
                ),
                CheckboxListTile(
                  title: const Text('Checkbox Tile'),
                  value: _checkboxTile,
                  onChanged: (v) => setState(() => _checkboxTile = v ?? false),
                ),
                SwitchListTile(
                  title: const Text('Switch Tile'),
                  value: _switchTile,
                  onChanged: (v) => setState(() => _switchTile = v),
                ),
                RadioGroup<String>(
                  groupValue: _radioTile,
                  onChanged: (v) => setState(() => _radioTile = v ?? 'a'),
                  child: const RadioListTile<String>(
                    title: Text('Radio Tile'),
                    value: 'b',
                  ),
                ),
                const _Header('Sliders'),
                Semantics(
                  label: 'Material Slider',
                  child: Slider(
                    value: _slider,
                    onChanged: (v) => setState(() => _slider = v),
                  ),
                ),
                Semantics(
                  label: 'Range Slider',
                  child: RangeSlider(
                    values: _range,
                    onChanged: (v) => setState(() => _range = v),
                  ),
                ),
                Semantics(
                  label: 'Cupertino Slider',
                  child: CupertinoSlider(
                    value: _cupertinoSlider,
                    onChanged: (v) => setState(() => _cupertinoSlider = v),
                  ),
                ),
                const _Header('Inputs'),
                const TextField(
                  decoration: InputDecoration(labelText: 'Text Field'),
                ),
                TextFormField(
                  decoration: const InputDecoration(
                    labelText: 'Text Form Field',
                  ),
                ),
                const CupertinoTextField(placeholder: 'Cupertino Text Field'),
                const _Header('Menus and overlays'),
                PopupMenuButton<String>(
                  tooltip: 'Popup Menu',
                  onSelected: _did,
                  itemBuilder: (_) => const [
                    PopupMenuItem(
                      value: 'Popup Item One',
                      child: Text('Popup Item One'),
                    ),
                    PopupMenuItem(
                      value: 'Popup Item Two',
                      child: Text('Popup Item Two'),
                    ),
                  ],
                ),
                DropdownButton<String>(
                  value: _dropdown,
                  onChanged: (v) => setState(() => _dropdown = v ?? 'One'),
                  items: const [
                    DropdownMenuItem(value: 'One', child: Text('One')),
                    DropdownMenuItem(value: 'Two', child: Text('Two')),
                  ],
                ),
                OutlinedButton(
                  onPressed: () => showDialog<void>(
                    context: context,
                    builder: (context) => AlertDialog(
                      title: const Text('Dialog Title'),
                      actions: [
                        TextButton(
                          onPressed: () => Navigator.pop(context),
                          child: const Text('Dialog OK'),
                        ),
                      ],
                    ),
                  ),
                  child: const Text('Open Dialog'),
                ),
                OutlinedButton(
                  onPressed: () => showModalBottomSheet<void>(
                    context: context,
                    builder: (context) => SizedBox(
                      height: 200,
                      child: Center(
                        child: ElevatedButton(
                          onPressed: () => Navigator.pop(context),
                          child: const Text('Sheet Close'),
                        ),
                      ),
                    ),
                  ),
                  child: const Text('Open Bottom Sheet'),
                ),
                const _Header('Stepper'),
                Stepper(
                  currentStep: _step,
                  physics: const NeverScrollableScrollPhysics(),
                  onStepTapped: (i) => setState(() => _step = i),
                  onStepContinue: () => setState(() => _step = (_step + 1) % 2),
                  steps: const [
                    Step(title: Text('Step One'), content: Text('First step')),
                    Step(title: Text('Step Two'), content: Text('Second step')),
                  ],
                ),
                const SizedBox(height: 80),
              ],
            ),
            Center(
              child: ElevatedButton(
                onPressed: () => _did('Tab Two Button'),
                child: const Text('Tab Two Button'),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _Header extends StatelessWidget {
  final String title;
  const _Header(this.title);

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 16, bottom: 4),
    child: Text(title, style: Theme.of(context).textTheme.titleSmall),
  );
}

/// A widget defined by the app, not the framework. Its name only reaches layout
/// snapshots when the app passes the `widgetFilter` generated by measure_build.
class PromoCard extends StatelessWidget {
  final VoidCallback onTap;
  const PromoCard({super.key, required this.onTap});

  @override
  Widget build(BuildContext context) => GestureDetector(
    onTap: onTap,
    child: Container(
      color: Colors.green.shade100,
      padding: const EdgeInsets.all(12),
      child: const Text('Promo Card'),
    ),
  );
}
