import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';

/// Exercise real navigation; service settings open the Applications tab on Home.
Future<void> openSection(WidgetTester tester, String section) async {
  if (section == 'services' || section == 'service-settings') {
    await openSection(tester, 'home');
    if (find.byKey(const ValueKey('routing-tab-apps')).evaluate().isEmpty) {
      final selectedMode = find.byKey(const ValueKey('routing-mode-toggle'));
      if (find.byKey(const ValueKey('planet-connected')).evaluate().isEmpty) {
        await openSection(tester, 'manual-routing');
        return;
      }
      await tester.ensureVisible(selectedMode);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(selectedMode);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
    }
    if (find.byKey(const ValueKey('service-search')).evaluate().isEmpty) {
      final disclosure = find.byKey(const ValueKey('routing-tab-apps'));
      await tester.ensureVisible(disclosure);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(disclosure);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
    }
    return;
  }
  const primary = {'home', 'sources', 'settings', 'account', 'help'};
  Finder locate() {
    final nav = find.byKey(ValueKey('nav-$section'));
    return nav.evaluate().isNotEmpty
        ? nav
        : find.byKey(ValueKey('link-$section'));
  }

  var target = locate();
  if (target.evaluate().isEmpty) {
    if (primary.contains(section)) {
      final toggle = find.byKey(const ValueKey('toggle-navigation'));
      await tester.ensureVisible(toggle);
      await tester.tap(toggle);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      target = locate();
    } else {
      final parent = switch (section) {
        'profiles' ||
        'work' ||
        'dropo_space' ||
        'technical-settings' => 'advanced',
        'logs' || 'stats' || 'about' || 'exit' || 'guided-help' => 'help',
        _ => 'settings',
      };
      await openSection(tester, parent);
      target = locate();
      if (target.evaluate().isEmpty) {
        final desktopBody = find.byKey(const ValueKey('desktop-section-body'));
        final scrollables = desktopBody.evaluate().isEmpty
            ? find.byType(Scrollable)
            : find.descendant(
                of: desktopBody,
                matching: find.byType(Scrollable),
              );
        await tester.scrollUntilVisible(
          target,
          160,
          scrollable: scrollables.last,
        );
      }
    }
  }
  await tester.ensureVisible(target);
  await tester.pump(const Duration(milliseconds: 300));
  await tester.tap(target);
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 600));
}

/// Open a compact service row's inline settings, without leaving Home.
Future<void> openHomeService(WidgetTester tester, String tag) async {
  await openSection(tester, 'services');
  final search = find.byKey(const ValueKey('service-search'));
  await tester.ensureVisible(search);
  await tester.pump(const Duration(milliseconds: 300));
  await tester.enterText(search, tag);
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 300));
  final details = find.byKey(ValueKey('home-service-details-$tag'));
  if (details.evaluate().isEmpty) {
    final row = find.byKey(ValueKey('home-service-row-$tag'));
    await tester.ensureVisible(row);
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(row);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
  }
}
