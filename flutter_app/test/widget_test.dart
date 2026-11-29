import 'dart:async';
import 'dart:io';

import 'package:dropo/main.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter_test/flutter_test.dart';

import 'navigation_helpers.dart';

void main() {
  final binding = TestWidgetsFlutterBinding.ensureInitialized();
  setUp(() {
    binding.platformDispatcher.accessibilityFeaturesTestValue =
        const FakeAccessibilityFeatures(disableAnimations: true);
  });
  tearDown(binding.platformDispatcher.clearAccessibilityFeaturesTestValue);
  test('saved theme values map to effective Flutter modes', () {
    expect(themeModeFromSetting('dark'), ThemeMode.dark);
    expect(themeModeFromSetting('light'), ThemeMode.light);
    expect(themeModeFromSetting('system'), ThemeMode.system);
    expect(themeModeFromSetting('invalid'), ThemeMode.system);
  });

  test(
    'Discord realtime health is background work, not connection blocking',
    () {
      expect(isConnectionBlockingBusyTask('vpn-connect'), isTrue);
      expect(isConnectionBlockingBusyTask('vpn-disconnect'), isTrue);
      expect(isConnectionBlockingBusyTask('discord-realtime-connect'), isFalse);
    },
  );

  test(
    'service catalog keeps the saved policy separate from its effective route',
    () {
      final route = RouteService.fromFreeAccessJson(const {
        'tag': 'discord',
        'name': 'Discord',
        'selectedMethod': 'auto',
        'effectiveMethod': 'vpn',
        'effectiveMethodLabel': 'VPN подписка',
        'requiresVpn': false,
      });

      expect(route.selectedMethod, 'auto');
      expect(route.method, 'VPN подписка');
    },
  );

  testWidgets(
    'dropo Flutter shell keeps navigation and a clear connection action',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 860);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(DropoApp(bridge: MockCoreBridge()));
      await tester.pump();

      expect(find.text('Dropo'), findsOneWidget);
      expect(find.byKey(const ValueKey('navigation-brand')), findsOneWidget);
      expect(find.text('Навигация'), findsNothing);
      expect(find.byKey(const ValueKey('navigation-rail')), findsOneWidget);
      expect(find.byKey(const ValueKey('atlas-planet')), findsOneWidget);
      expect(find.byKey(const ValueKey('nav-settings')), findsOneWidget);
      expect(find.text('Главная'), findsWidgets);
      expect(find.text('Настроить сервисы'), findsNothing);
      expect(find.byKey(const ValueKey('nav-services')), findsNothing);
      expect(find.byKey(const ValueKey('nav-sources')), findsOneWidget);
      expect(find.byKey(const ValueKey('nav-logs')), findsNothing);
      expect(find.byKey(const ValueKey('navigation-drawer')), findsNothing);
      expect(find.textContaining('Компоненты готовы:'), findsNothing);
      expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
      expect(find.byKey(const ValueKey('service-search')), findsNothing);
      expect(find.byType(CircularProgressIndicator), findsNothing);
      // Finish the one-shot startup check before disposing this short smoke test.
      await tester.pump(const Duration(seconds: 2));
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets('compact Windows home and settings render without overflow', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 640);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    await tester.pumpWidget(
      MaterialApp(home: DropoHomePage(bridge: MockCoreBridge())),
    );
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));

    expect(tester.takeException(), isNull);
    expect(find.textContaining('Нужны компоненты'), findsNothing);

    await tester.tap(find.byKey(const ValueKey('nav-settings')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 600));

    expect(find.text('Приложение'), findsOneWidget);
    expect(find.text('Встроенный runtime'), findsNothing);
    await openSection(tester, 'technical-settings');
    expect(find.text('Встроенный runtime'), findsOneWidget);
    expect(find.text('Всё кроме России'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'legacy Telegram proxy cleanup stays explicit and clears after acknowledgement',
    (tester) async {
      tester.view.physicalSize = const Size(1100, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final bridge = _LegacyTelegramProxyBridge();
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: DropoHomePage(bridge: bridge),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));

      expect(
        find.byKey(const ValueKey('legacy-telegram-proxy-strip')),
        findsOneWidget,
      );
      expect(bridge.settingsOpened, isFalse);

      final open = find.byKey(const ValueKey('open-telegram-proxy-settings'));
      await tester.ensureVisible(open);
      await tester.tap(open);
      await tester.pump();
      expect(bridge.settingsOpened, isTrue);
      expect(
        find.byKey(const ValueKey('legacy-telegram-proxy-strip')),
        findsOneWidget,
      );

      final acknowledge = find.byKey(
        const ValueKey('ack-telegram-proxy-removed'),
      );
      await tester.ensureVisible(acknowledge);
      await tester.tap(acknowledge);
      await tester.pump();
      expect(bridge.acknowledged, isTrue);
      expect(
        find.byKey(const ValueKey('legacy-telegram-proxy-strip')),
        findsNothing,
      );
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'home routes keep configurable primary services and can pin another',
    (tester) async {
      tester.view.physicalSize = const Size(960, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final bridge = MockCoreBridge();
      await bridge.setConnected(true);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: DropoHomePage(bridge: bridge),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));

      expect(
        find.byKey(const ValueKey<String>('home-route-controls')),
        findsNothing,
      );
      expect(
        find.byKey(const ValueKey<String>('routing-mode-toggle')),
        findsOneWidget,
      );
      await openSection(tester, 'service-settings');
      for (final tag in const ['youtube', 'discord', 'meta']) {
        expect(find.byKey(ValueKey('home-service-row-$tag')), findsOneWidget);
      }
      final allServices = find.byKey(const ValueKey('services-all'));
      await tester.ensureVisible(allServices);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(allServices);
      await tester.pump(const Duration(milliseconds: 300));
      await openHomeService(tester, 'twitch');
      final pinTwitch = find.byKey(const ValueKey('pin-service-twitch'));
      await tester.ensureVisible(pinTwitch);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(pinTwitch);
      await tester.pump(const Duration(milliseconds: 800));
      expect(
        (await bridge.routes())
            .firstWhere((route) => route.tag == 'twitch')
            .homeVisible,
        isTrue,
      );
      await tester.enterText(find.byKey(const ValueKey('service-search')), '');
      final pinned = find.byKey(const ValueKey('services-pinned'));
      await tester.ensureVisible(pinned);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(pinned);
      await tester.pump(const Duration(milliseconds: 300));
      expect(
        find.byKey(const ValueKey('home-service-row-twitch')),
        findsOneWidget,
      );
      await tester.ensureVisible(pinTwitch);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(pinTwitch);
      await tester.pump(const Duration(milliseconds: 800));
      expect(
        find.byKey(const ValueKey('home-service-row-twitch')),
        findsNothing,
      );
      final disclosure = find.byKey(
        const ValueKey<String>('routing-tab-protected'),
      );
      await tester.ensureVisible(disclosure);
      await tester.pump(const Duration(milliseconds: 200));
      await tester.tap(disclosure);
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.byKey(const ValueKey('service-search')), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('home can switch all traffic through VPN immediately', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final bridge = MockCoreBridge(initialRoutingMode: 'blocked_only');
    await bridge.saveSubscription('https://vpn.example/subscription');
    await bridge.setConnected(true);
    await bridge.setFreeAccessServiceMethod('discord', 'vpn');
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: DropoHomePage(bridge: bridge),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));

    await tester.tap(find.byKey(const ValueKey<String>('routing-mode-toggle')));
    await tester.pump(const Duration(milliseconds: 500));

    expect((await bridge.routingMode())['mode'], 'all_traffic');
    expect(find.byKey(const ValueKey('routing-tab-apps')), findsNothing);
    expect(find.byKey(const ValueKey('service-search')), findsNothing);
    expect(
      (await bridge.routes())
          .firstWhere((route) => route.tag == 'discord')
          .selectedMethod,
      'vpn',
    );
    await openHomeService(tester, 'discord');
    expect((await bridge.routingMode())['mode'], 'blocked_only');
    expect(
      (await bridge.routes())
          .firstWhere((route) => route.tag == 'discord')
          .selectedMethod,
      'vpn',
    );
    expect(find.text('Весь трафик идёт через VPN'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('profile switch restores the saved mode on a new home screen', (
    tester,
  ) async {
    final bridge = MockCoreBridge();
    expect((await bridge.routingMode())['mode'], 'all_traffic');
    Future<void> open() async {
      await tester.pumpWidget(MaterialApp(home: DropoHomePage(bridge: bridge)));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
    }

    final toggle = find.byKey(const ValueKey('routing-mode-toggle'));
    await open();
    expect(tester.widget<Semantics>(toggle).properties.toggled, isTrue);
    await tester.tap(toggle);
    await tester.pumpAndSettle();
    expect((await bridge.routingMode())['mode'], 'blocked_only');
    await tester.pumpWidget(const SizedBox());
    await open();
    expect(tester.widget<Semantics>(toggle).properties.toggled, isFalse);
    expect((await bridge.status()).connected, isFalse);
    expect(find.byKey(const ValueKey('routing-tab-protected')), findsNothing);
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('home exposes automatic and manual Zapret strategies', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final bridge = _RoutePolicyRecordingBridge();
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: DropoHomePage(bridge: bridge),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));
    await openHomeService(tester, 'discord');
    final zapret = find.byKey(const ValueKey('service-route-discord-zapret'));
    await tester.ensureVisible(zapret);
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(zapret);
    await tester.pump(const Duration(milliseconds: 800));

    final details = find.byKey(const ValueKey('service-route-details-discord'));
    await tester.ensureVisible(details);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(details);
    await tester.pump(const Duration(milliseconds: 300));
    expect(
      find.byKey(const ValueKey<String>('home-zapret-strategy-discord')),
      findsOneWidget,
    );
    expect(find.text('Повторить (эксп.)'), findsOneWidget);
    expect(find.text('Zapret (эксп.)'), findsOneWidget);
    expect(
      find.textContaining('Обход Discord экспериментальный'),
      findsOneWidget,
    );
    final autoStrategy = find.byKey(
      const ValueKey<String>('zapret-auto-discord'),
    );
    await tester.ensureVisible(autoStrategy);
    await tester.pump(const Duration(milliseconds: 400));
    await tester.tap(autoStrategy);
    await tester.pump(const Duration(milliseconds: 800));
    expect(bridge.lastStrategyMode, 'auto');

    final manualDropdown = find.byKey(
      const ValueKey<String>('zapret-manual-discord'),
    );
    await tester.ensureVisible(manualDropdown);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(manualDropdown);
    await tester.pump(const Duration(milliseconds: 500));
    await tester.tap(find.text('Flowseal 1.10.2 ALT13 — Discord').last);
    await tester.pump(const Duration(milliseconds: 800));
    expect(bridge.lastStrategyMode, 'manual');
    expect(bridge.lastStrategyTag, 'flowseal-1102-discord-alt13');
    expect(
      find.text('Выбрана вручную: Flowseal 1.10.2 ALT13 — Discord'),
      findsOneWidget,
    );
    expect(find.text('Авто (эксп.)'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'Atlas route selection persists once and rolls back a failed write',
    (tester) async {
      tester.view.physicalSize = const Size(1120, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      final bridge = _RoutePolicyRecordingBridge();
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: DropoHomePage(bridge: bridge),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));

      await openHomeService(tester, 'discord');
      Future<void> choose(String next) async {
        final field = find.byKey(ValueKey('service-route-discord-$next'));
        await tester.ensureVisible(field);
        await tester.pump(const Duration(milliseconds: 300));
        await tester.tap(field);
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 600));
      }

      await choose('vpn');
      expect(bridge.currentMethod, 'vpn');
      expect(bridge.policyWrites, 1);
      bridge.failPolicy = true;
      await choose('direct');
      expect(bridge.policyWrites, 2);
      expect(bridge.currentMethod, 'vpn');
      expect(
        tester
            .widget<OutlinedButton>(
              find.descendant(
                of: find.byKey(const ValueKey('service-route-discord-vpn')),
                matching: find.byType(OutlinedButton),
              ),
            )
            .onPressed,
        isNull,
      );
      expect(find.textContaining('Тест: маршрут не сохранён'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('home reports when the complete Zapret catalog has failed', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(960, 900);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final bridge = _RoutePolicyRecordingBridge(strategyNotFound: true)
      ..currentMethod = 'zapret';
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData.dark(),
        home: DropoHomePage(bridge: bridge),
      ),
    );
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));
    await openHomeService(tester, 'discord');
    final details = find.byKey(const ValueKey('service-route-details-discord'));
    await tester.ensureVisible(details);
    await tester.pump(const Duration(milliseconds: 200));
    await tester.tap(details);
    await tester.pump(const Duration(milliseconds: 300));
    expect(
      find.text('Результат: подходящая стратегия не найдена'),
      findsOneWidget,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'Windows service policy is clickable, high contrast, and persists forced VPN',
    (tester) async {
      tester.view.physicalSize = const Size(960, 720);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final bridge = _RoutePolicyRecordingBridge();
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: DropoHomePage(bridge: bridge),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));
      await openSection(tester, 'services');
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));

      await tester.enterText(
        find.byKey(const ValueKey('service-search')),
        'discord',
      );
      await tester.pumpAndSettle();
      await openHomeService(tester, 'discord');
      final routeField = find.byKey(
        const ValueKey<String>('service-route-discord-direct'),
      );
      expect(routeField, findsOneWidget);
      expect(
        tester
            .widget<OutlinedButton>(
              find.descendant(
                of: routeField,
                matching: find.byType(OutlinedButton),
              ),
            )
            .onPressed,
        isNull,
      );
      expect(
        find.byKey(const ValueKey<String>('service-route-discord-direct')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('service-route-discord-vpn')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey<String>('service-route-discord-zapret')),
        findsOneWidget,
      );
      expect(
        find.textContaining('Для звонков Discord рекомендуем VPN'),
        findsOneWidget,
      );
      expect(
        tester
            .widget<Text>(
              find.descendant(
                of: find.byKey(const ValueKey('home-service-row-discord')),
                matching: find.text('Discord'),
              ),
            )
            .style
            ?.color,
        const Color(0xFFEDF5EF),
      );

      final zapretButton = find.byKey(
        const ValueKey<String>('service-route-discord-zapret'),
      );
      expect(
        tester
            .widget<OutlinedButton>(
              find.descendant(
                of: zapretButton,
                matching: find.byType(OutlinedButton),
              ),
            )
            .onPressed,
        isNotNull,
      );
      await tester.ensureVisible(zapretButton);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(zapretButton);
      await tester.pump(const Duration(milliseconds: 800));
      expect(bridge.lastMethod, 'zapret');
      expect(
        tester
            .widget<OutlinedButton>(
              find.descendant(
                of: zapretButton,
                matching: find.byType(OutlinedButton),
              ),
            )
            .onPressed,
        isNull,
      );

      final vpnButton = find.byKey(
        const ValueKey<String>('service-route-discord-vpn'),
      );
      await tester.ensureVisible(vpnButton);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(vpnButton);
      await tester.pump(const Duration(milliseconds: 800));

      expect(bridge.lastTag, 'discord');
      expect(bridge.lastMethod, 'vpn');
      expect(
        find.byKey(const ValueKey<String>('service-route-discord-vpn')),
        findsOneWidget,
      );
      expect(
        find.textContaining('Для звонков Discord рекомендуем VPN'),
        findsOneWidget,
      );
      expect(
        find.textContaining('Сохранено. Применится при подключении.'),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'Windows service policy stays clickable while VPN is active and reports reconnect',
    (tester) async {
      tester.view.physicalSize = const Size(960, 720);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final bridge = _RoutePolicyRecordingBridge(restarted: true);
      await bridge.setConnected(true);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData.dark(),
          home: DropoHomePage(bridge: bridge),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));
      await openSection(tester, 'services');
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));

      await tester.enterText(
        find.byKey(const ValueKey('service-search')),
        'discord',
      );
      await tester.pump(const Duration(milliseconds: 600));
      await openHomeService(tester, 'discord');
      final routeField = find.byKey(
        const ValueKey<String>('service-route-discord-direct'),
      );
      expect(routeField, findsOneWidget);
      final activeVpnButton = find.byKey(
        const ValueKey<String>('service-route-discord-vpn'),
      );
      expect(
        tester
            .widget<OutlinedButton>(
              find.descendant(
                of: activeVpnButton,
                matching: find.byType(OutlinedButton),
              ),
            )
            .onPressed,
        isNotNull,
      );
      expect(
        find.textContaining('При изменении настроек VPN переподключится'),
        findsOneWidget,
      );

      final vpnButton = find.byKey(
        const ValueKey<String>('service-route-discord-vpn'),
      );
      await tester.ensureVisible(vpnButton);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(vpnButton);
      await tester.pump(const Duration(milliseconds: 800));

      expect(bridge.lastMethod, 'vpn');
      expect(
        find.textContaining('Сохранено. VPN переподключён.'),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'Android uses the touch drawer and offers a source before VPN start',
    (tester) async {
      debugMobileShellOverride = true;
      tester.view.physicalSize = const Size(390, 844);
      tester.view.devicePixelRatio = 1;
      addTearDown(() => debugMobileShellOverride = null);
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final bridge = MockCoreBridge();
      await tester.pumpWidget(MaterialApp(home: DropoHomePage(bridge: bridge)));
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));

      expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
      expect(find.byKey(const ValueKey('navigation-rail')), findsNothing);
      expect(find.text('Еще'), findsNothing);
      await tester.tap(find.byKey(const ValueKey('toggle-navigation')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.byKey(const ValueKey('nav-settings')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));

      expect(find.text('Сервисы'), findsNothing);
      expect(find.byKey(const ValueKey('nav-services')), findsNothing);
      await openHomeService(tester, 'discord');
      await tester.enterText(
        find.byKey(const ValueKey('service-search')),
        'discord',
      );
      await tester.pumpAndSettle();
      final vpn = find.byKey(const ValueKey('service-route-discord-vpn'));
      await tester.ensureVisible(vpn);
      await tester.pumpAndSettle();
      expect(find.text('Авто'), findsWidgets);
      expect(find.text('VPN'), findsWidgets);
      expect(find.text('Напрямую'), findsWidgets);
      expect(
        find.byKey(const ValueKey('service-route-discord-zapret')),
        findsNothing,
      );

      await tester.tap(find.byKey(const ValueKey('toggle-navigation')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));

      expect(find.byKey(const ValueKey('navigation-drawer')), findsOneWidget);
      expect(find.byKey(const ValueKey('nav-profiles')), findsNothing);
      expect(find.byKey(const ValueKey('nav-logs')), findsNothing);
      await openSection(tester, 'logs');
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));

      expect(find.text('Android core, VpnService и sing-box.'), findsOneWidget);
      expect(find.text('Копировать всё'), findsOneWidget);
      expect(find.text('Открыть папку с логами'), findsNothing);

      await tester.tap(find.byKey(const ValueKey('toggle-navigation')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.byKey(const ValueKey('nav-home')));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));

      final connect = find.byKey(const ValueKey('home-connect'));
      await tester.ensureVisible(connect);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(connect);
      await tester.pump();
      expect(find.byKey(const ValueKey('full-vpn-onboarding')), findsNothing);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.pump();
      expect(find.byKey(const ValueKey('full-vpn-onboarding')), findsOneWidget);
      expect(
        find.byKey(const ValueKey('onboarding-own-source')),
        findsOneWidget,
      );
      expect((await bridge.status()).connected, isFalse);

      await tester.pump(const Duration(seconds: 5));
    },
  );

  testWidgets('autostart prompt: ОК returns true (enable autostart)', (
    tester,
  ) async {
    bool? decision;
    await tester.pumpWidget(
      MaterialApp(
        home: autoStartPromptDialogForTest(
          onDecision: (value) => decision = value,
        ),
      ),
    );
    await tester.pump();

    expect(find.text('Автозапуск'), findsOneWidget);
    expect(find.text('ОК'), findsOneWidget);
    expect(find.text('Нет, не надо'), findsOneWidget);

    await tester.tap(find.text('ОК'));
    expect(decision, isTrue);
  });

  testWidgets('cold start only announces an installed Windows update', (
    tester,
  ) async {
    tester.view.physicalSize = const Size(1280, 860);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);

    final bridge = _UpdateAvailableBridge();
    await tester.pumpWidget(MaterialApp(home: DropoHomePage(bridge: bridge)));
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));

    final notice = find.byKey(const ValueKey('update-available-notice'));
    expect(notice, findsOneWidget);
    expect(
      find
          .descendant(
            of: notice,
            matching: find.text('Вышла новая версия Dropo 3.0.4'),
          )
          .hitTestable(),
      findsOneWidget,
      reason: 'the published version must be visible in the compact notice',
    );
    final action = find.byKey(const ValueKey('update-available-action'));
    expect(action.hitTestable(), findsOneWidget);
    expect(
      find.descendant(of: action, matching: find.text('Обновиться')),
      findsOneWidget,
    );
    expect(
      find.byType(SnackBar),
      findsNothing,
      reason: 'startup has one persistent notice, not a duplicate popup',
    );
    expect(
      find.byType(Dialog),
      findsNothing,
      reason: 'startup must not open an installation confirmation',
    );
    expect(
      bridge.updateCheckCalls,
      1,
      reason: 'each successful Windows initialization must check once',
    );
    expect(
      bridge.updateInstallCalls,
      0,
      reason: 'startup may check metadata but never install without consent',
    );

    await tester.pump(const Duration(seconds: 12));
    expect(bridge.updateInstallCalls, 0);
    expect(
      action.hitTestable(),
      findsOneWidget,
      reason: 'the update action persists after a toast timeout',
    );
  });

  testWidgets(
    'bundled Windows runtime never shows the legacy component download strip',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 860);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      await tester.pumpWidget(
        MaterialApp(
          home: DropoHomePage(bridge: _BundledRuntimePreparingBridge()),
        ),
      );
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));

      expect(find.textContaining('Нужны компоненты'), findsNothing);
      expect(find.textContaining('Нажмите, чтобы скачать'), findsNothing);
      expect(
        find.textContaining('Встроенный runtime не прошёл проверку'),
        findsNothing,
      );
    },
  );

  testWidgets(
    'bounded background strategy progress is sorted first and reports retries',
    (tester) async {
      tester.view.physicalSize = const Size(1280, 860);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final bridge = _StrategyProgressBridge();
      addTearDown(bridge.close);
      await bridge.setConnected(true);
      await tester.pumpWidget(MaterialApp(home: DropoHomePage(bridge: bridge)));
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));

      bridge.emit('route-probe-start', const {
        'source': 'background-service-strategy',
        'serviceCount': 2,
        'hasSubscription': false,
        'services': [
          {'tag': 'youtube', 'name': 'YouTube'},
          {'tag': 'discord', 'name': 'Discord'},
        ],
      });
      bridge.emit('route-probe-candidate', const {
        'source': 'background-service-strategy',
        'serviceTag': 'discord',
        'serviceName': 'Discord',
        'methodTag': 'discord-native-2',
        'methodLabel': 'Discord strategy 2',
        'status': 'voice-check',
        'attempt': 1,
        'attemptTotal': 4,
        'strategyIndex': 1,
        'strategyTotal': 4,
        'cycle': 1,
        'cycleTotal': 1,
      });
      await tester.pump(const Duration(milliseconds: 300));

      expect(find.textContaining('может занять до часа'), findsNothing);
      expect(find.textContaining('попытка 1/4'), findsWidgets);
      expect(find.textContaining('Discord strategy 2'), findsNothing);
      await tester.tap(find.byKey(const ValueKey('route-probe-details')));
      await tester.pump();
      expect(find.textContaining('проверяем голосовую связь'), findsOneWidget);
      final discordTop = tester
          .getTopLeft(
            find.descendant(
              of: find.byKey(const ValueKey('probe-panel')),
              matching: find.text('Discord'),
            ),
          )
          .dy;
      final youtubeTop = tester
          .getTopLeft(
            find.descendant(
              of: find.byKey(const ValueKey('probe-panel')),
              matching: find.text('YouTube'),
            ),
          )
          .dy;
      expect(discordTop, lessThan(youtubeTop));

      bridge.emit('route-probe-service', const {
        'source': 'background-service-strategy',
        'tag': 'discord',
        'name': 'Discord',
        'methodTag': 'discord-native-2',
        'methodLabel': 'Discord strategy 2',
        'success': false,
        'final': false,
        'retrying': true,
        'status': 'retrying',
        'attempt': 1,
        'attemptTotal': 4,
      });
      bridge.emit('route-probe-candidate', const {
        'source': 'background-service-strategy',
        'serviceTag': 'discord',
        'serviceName': 'Discord',
        'methodLabel': 'Discord strategy 3',
        'status': 'voice-check',
        'attempt': 2,
        'attemptTotal': 4,
      });
      await tester.pump(const Duration(milliseconds: 300));

      expect(
        find.textContaining('Discord strategy 2 не сработала'),
        findsNothing,
      );
      expect(find.textContaining('попытка 1/4'), findsNothing);
      expect(find.textContaining('попытка 2/4'), findsWidgets);

      await tester.tap(find.byKey(const ValueKey('dismiss-notice')));
      await tester.pump();
      bridge.emit('route-probe-candidate', const {
        'serviceTag': 'discord',
        'serviceName': 'Discord',
        'status': 'checking',
        'attempt': 3,
        'attemptTotal': 4,
      });
      await tester.pump(const Duration(milliseconds: 300));
      expect(
        find.byKey(const ValueKey('reopen-notice')),
        findsOneWidget,
        reason: 'New attempts must not reopen a collapsed progress notice',
      );
      bridge.emit('route-probe-start', const {
        'extendedSearch': true,
        'serviceCount': 1,
        'services': [
          {'tag': 'discord', 'name': 'Discord'},
        ],
      });
      await tester.pump(const Duration(milliseconds: 300));
      expect(
        find.byKey(const ValueKey('route-probe-extended-warning')),
        findsOneWidget,
      );
      expect(find.textContaining('может занять до часа'), findsOneWidget);
      expect(
        tester
            .widget<FilledButton>(find.byKey(const ValueKey('home-connect')))
            .onPressed,
        isNotNull,
      );

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  testWidgets('autostart prompt: «Нет, не надо» returns false (decline)', (
    tester,
  ) async {
    bool? decision;
    await tester.pumpWidget(
      MaterialApp(
        home: autoStartPromptDialogForTest(
          onDecision: (value) => decision = value,
        ),
      ),
    );
    await tester.pump();

    await tester.tap(find.text('Нет, не надо'));
    expect(decision, isFalse);
  });

  group('AppConfig.autoStartPrompted controls the first-run prompt', () {
    test('missing field is treated as already answered (no prompt)', () {
      expect(AppConfig.fromJson(const {}).autoStartPrompted, isTrue);
    });

    test('explicit false requests the prompt', () {
      expect(
        AppConfig.fromJson(const {'autoStartPrompted': false})
            .autoStartPrompted,
        isFalse,
      );
    });

    test('explicit true suppresses the prompt', () {
      expect(
        AppConfig.fromJson(const {'autoStartPrompted': true}).autoStartPrompted,
        isTrue,
      );
    });

    test('copyWith carries autoStartPrompted through', () {
      final resolved = AppConfig.defaults.copyWith(
        autoStart: false,
        autoStartPrompted: true,
      );
      expect(resolved.autoStart, isFalse);
      expect(resolved.autoStartPrompted, isTrue);
    });
  });

  test('UpdateInfo keeps fork Android APK asset details', () {
    final info = UpdateInfo.fromJson(const {
      'success': true,
      'hasUpdate': true,
      'currentVersion': '2.1.6',
      'latestVersion': '2.1.7',
      'releaseURL':
          'https://github.com/sunnydjam/dropo-by-sunnydjam/releases/tag/v2.1.7',
      'downloadURL': 'https://github.com/sunnydjam/dropo-by-sunnydjam/releases/download/v2.1.7/dropo-Android-arm64.apk',
      'assetName': 'dropo-Android-arm64.apk',
      'fileSize': 58242990,
      'platform': 'android',
      'selfUpdate': false,
    });

    expect(info.hasUpdate, isTrue);
    expect(info.downloadUrl, contains('dropo-Android-arm64.apk'));
    expect(info.assetName, 'dropo-Android-arm64.apk');
    expect(info.fileSize, 58242990);
    expect(info.platform, 'android');
    expect(info.selfUpdate, isFalse);
  });

  test('DepsStatus preserves Defender degraded-mode diagnostics', () {
    final status = DepsStatus.fromJson(const {
      'managed': true,
      'bundled': true,
      'ready': true,
      'degraded': true,
      'required': 'abc123',
      'installed': 'abc123',
      'sizeMB': 65,
      'blockedComponents': ['legacy-helper.exe'],
      'warning': 'Runtime component unavailable',
    });

    expect(status.bundled, isTrue);
    expect(status.ready, isTrue);
    expect(status.degraded, isTrue);
    expect(status.blockedComponents, ['legacy-helper.exe']);
    expect(status.warning, 'Runtime component unavailable');
  });

  test('UpdateInfo rejects incomplete bridge responses', () {
    final info = UpdateInfo.fromJson(const {});

    expect(info.success, isFalse);
    expect(info.hasUpdate, isFalse);
  });

  test('UpdateInfo preserves manual installer capability', () {
    UpdateInfo info({required bool selfUpdate, bool hasUpdate = true}) {
      return UpdateInfo.fromJson({
        'success': true,
        'hasUpdate': hasUpdate,
        'currentVersion': '3.0.26',
        'latestVersion': '3.0.27',
        'releaseURL': 'https://github.com/example/release',
        'downloadURL': 'https://github.com/example/asset',
        'assetName': selfUpdate
            ? 'dropo-Windows-Setup-x64.exe'
            : 'dropo-Windows-Portable-x64.zip',
        'fileSize': 123456,
        'platform': 'windows',
        'selfUpdate': selfUpdate,
      });
    }

    expect(info(selfUpdate: true).selfUpdate, isTrue);
    expect(info(selfUpdate: false).selfUpdate, isFalse);
    expect(info(selfUpdate: true, hasUpdate: false).hasUpdate, isFalse);
  });

  test('core compatibility rejects a stale build on the local bridge', () {
    const info = <String, dynamic>{
      'bridge': 'dropo-core',
      'version': <String, dynamic>{'version': '3.0.25', 'buildHash': 'b88ccae'},
    };

    expect(
      coreCompatibilityError(
        info,
        expectedVersion: '3.0.25',
        expectedBuildHash: '12ab34cd56ef',
      ),
      contains('b88ccae'),
    );
    expect(
      coreCompatibilityError(
        info,
        expectedVersion: '3.0.25',
        expectedBuildHash: 'b88ccae',
      ),
      isNull,
    );
  });

  test('core compatibility rejects a non-Dropo listener', () {
    expect(
      coreCompatibilityError(
        const <String, dynamic>{'bridge': 'other'},
        expectedVersion: '3.0.25',
        expectedBuildHash: '12ab34cd56ef',
      ),
      contains('другим приложением'),
    );
  });

  group('Windows update hand-off', () {
    const old = {
      'bridge': 'dropo-core',
      'version': {'version': '4.0.13', 'buildHash': 'old'},
    };
    const current = {
      'bridge': 'dropo-core',
      'version': {'version': '4.0.14', 'buildHash': 'new'},
    };
    var launches = 0;
    setUp(() => launches = 0);
    Future<void> attach(
      Map<String, dynamic>? initial,
      List<Map<String, dynamic>?> responses, {
      bool afterUpdate = true,
    }) {
      return waitForMatchingCore(
        initial: initial,
        expectedVersion: '4.0.14',
        expectedBuildHash: 'new',
        afterUpdate: afterUpdate,
        pollInterval: Duration.zero,
        launch: () async {
          launches++;
        },
        probe: () async => responses.removeAt(0),
      );
    }

    test(
      'waits for retiring core, starts replacement once and accepts its build',
      () async {
        await attach(old, [old, null, null, current]);
        expect(launches, 1);
      },
    );
    test('already starting replacement needs no additional launch', () async {
      await attach(old, [current]);
      expect(launches, 0);
    });
    test(
      'foreign listener and normal incompatible launch fail immediately',
      () async {
        await expectLater(
          attach({'bridge': 'other'}, []),
          throwsA(isA<HttpException>()),
        );
        await expectLater(
          attach(old, [], afterUpdate: false),
          throwsA(isA<HttpException>()),
        );
        expect(launches, 0);
      },
    );
    test('permanently stale core times out without elevation', () async {
      await expectLater(
        waitForMatchingCore(
          initial: old,
          probe: () async => old,
          launch: () async {
            launches++;
          },
          expectedVersion: '4.0.14',
          expectedBuildHash: 'new',
          afterUpdate: true,
          timeout: Duration.zero,
        ),
        throwsA(isA<HttpException>()),
      );
      expect(launches, 0);
    });
  });

  test('MockCoreBridge exposes an autonomous Android UI backend', () async {
    final bridge = MockCoreBridge();

    await bridge.ensureStarted();
    expect((await bridge.status()).connected, isFalse);

    final connected = await bridge.setConnected(true);
    expect(connected['success'], isTrue);
    expect((await bridge.status()).connected, isTrue);
    expect(await bridge.logs(), contains('Mock VPN session is connected'));

    final events = await bridge.events(since: 0);
    expect(events.map((event) => event.name), contains('vpn-status-changed'));
  });
}

class _UpdateAvailableBridge extends MockCoreBridge {
  int updateCheckCalls = 0;
  int updateInstallCalls = 0;

  @override
  Future<UpdateInfo> checkUpdates() async {
    updateCheckCalls += 1;
    return UpdateInfo.fromJson(const {
      'success': true,
      'hasUpdate': true,
      'currentVersion': '3.0.3',
      'latestVersion': '3.0.4',
      'releaseURL':
          'https://github.com/sunnydjam/dropo-by-sunnydjam/releases/tag/v3.0.4',
      'downloadURL': 'https://github.com/sunnydjam/dropo-by-sunnydjam/releases/download/v3.0.4/dropo-Windows-Setup-x64.exe',
      'assetName': 'dropo-Windows-Setup-x64.exe',
      'fileSize': 123456,
      'platform': 'windows',
      'selfUpdate': true,
    });
  }

  @override
  Future<Map<String, dynamic>> installUpdate() async {
    updateInstallCalls += 1;
    return {
      'success': false,
      'error': 'Test bridge stops before replacing the running test process',
    };
  }
}

class _LegacyTelegramProxyBridge extends MockCoreBridge {
  bool settingsOpened = false;
  bool acknowledged = false;

  @override
  Future<TelegramExitInfo> telegramProxyStatus() async {
    return TelegramExitInfo.fromJson({
      'injected': !acknowledged,
      'recommendRemove': !acknowledged,
      'showNotice': false,
    });
  }

  @override
  Future<Map<String, dynamic>> openTelegramProxySettings() async {
    settingsOpened = true;
    return {'success': true};
  }

  @override
  Future<Map<String, dynamic>> acknowledgeTelegramProxyRemoved() async {
    acknowledged = true;
    return {'success': true};
  }
}

class _BundledRuntimePreparingBridge extends MockCoreBridge {
  @override
  Future<CoreStatus> status() async {
    return CoreStatus.fromJson(const {
      'success': true,
      'connected': false,
      'running': false,
      'connecting': false,
      'hasError': false,
      'configExists': true,
      'singboxExists': false,
      'networkMode': 'auto',
      'networkModeLabel': 'Авто',
      'networkModeDescription': 'Подготовка встроенного runtime.',
      'dependencies': {
        'managed': true,
        'bundled': true,
        'ready': false,
        'degraded': false,
        'required': 'runtime-test',
        'installed': '',
        'sizeMB': 86,
        'warning': 'Встроенный runtime не прошёл проверку целостности; переустановите приложение из официального пакета',
      },
      'version': {
        'version': '3.0.14',
        'fullVersion': '3.0.14-test',
        'singboxVersion': '1.13.14',
      },
    });
  }
}

class _StrategyProgressBridge extends MockCoreBridge {
  _StrategyProgressBridge() : super(initialRoutingMode: 'blocked_only');
  final StreamController<BridgeEvent> _controller =
      StreamController<BridgeEvent>.broadcast();
  int _eventID = 100;

  @override
  bool get prefersPushEvents => true;

  @override
  Stream<BridgeEvent> watchEvents() => _controller.stream;

  void emit(String name, Map<String, dynamic> payload) {
    _controller.add(BridgeEvent(id: _eventID++, name: name, payload: payload));
  }

  Future<void> close() => _controller.close();

  @override
  Future<List<RouteService>> routes({bool live = false}) async {
    return const [
      RouteService(
        tag: 'youtube',
        name: 'YouTube',
        method: 'Direct strategy',
        selectedMethod: 'auto',
        requiresVpn: false,
        delayMs: 40,
        domainSuffixes: ['youtube.com'],
      ),
      RouteService(
        tag: 'discord',
        name: 'Discord',
        method: 'Direct strategy',
        selectedMethod: 'auto',
        requiresVpn: false,
        delayMs: 55,
        domainSuffixes: ['discord.com'],
      ),
    ];
  }
}

class _RoutePolicyRecordingBridge extends MockCoreBridge {
  _RoutePolicyRecordingBridge({
    this.restarted = false,
    this.strategyNotFound = false,
  }) : super(initialRoutingMode: 'blocked_only');

  final bool restarted;
  final bool strategyNotFound;
  String lastTag = '';
  String lastMethod = '';
  bool failPolicy = false;
  int policyWrites = 0;
  String currentMethod = 'direct';
  String strategyMode = 'auto';
  String selectedStrategy = '';
  String lastStrategyMode = '';
  String lastStrategyTag = '';

  @override
  Future<List<RouteService>> routes({bool live = false}) async {
    return [
      RouteService(
        tag: 'discord',
        name: 'Discord',
        method: 'Discord active decoys x3',
        selectedMethod: currentMethod,
        zapretSupported: true,
        zapretStrategyMode: strategyMode,
        zapretSelectedStrategy: selectedStrategy,
        zapretEffectiveStrategy: 'flowseal-1102-discord-alt13',
        zapretEffectiveStrategyLabel: 'Flowseal 1.10.2 ALT13 — Discord',
        zapretStrategySource: 'auto-saved',
        zapretStrategyNotFound: strategyNotFound,
        zapretStrategyOptions: [
          ZapretStrategyOption(
            tag: 'flowseal-1102-discord-alt13',
            label: 'Flowseal 1.10.2 ALT13 — Discord',
          ),
          ZapretStrategyOption(
            tag: 'discord-zero-v2',
            label: 'Discord zero + SNI split',
          ),
        ],
        requiresVpn: false,
        delayMs: 0,
        domainSuffixes: ['discord.com', 'discord.gg'],
      ),
    ];
  }

  @override
  Future<Map<String, dynamic>> setFreeAccessServiceMethod(
    String tag,
    String method,
  ) async {
    lastTag = tag;
    lastMethod = method;
    policyWrites++;
    if (failPolicy) {
      return {'success': false, 'error': 'Тест: маршрут не сохранён'};
    }
    currentMethod = method;
    return {
      'success': true,
      'tag': tag,
      'method': method,
      'restarted': restarted,
    };
  }

  @override
  Future<Map<String, dynamic>> setZapretServiceStrategy(
    String tag,
    String mode,
    String strategyTag,
  ) async {
    lastStrategyMode = mode;
    lastStrategyTag = strategyTag;
    strategyMode = mode;
    selectedStrategy = mode == 'manual' ? strategyTag : '';
    return {
      'success': true,
      'tag': tag,
      'mode': mode,
      'zapretSelectedStrategy': selectedStrategy,
    };
  }
}
