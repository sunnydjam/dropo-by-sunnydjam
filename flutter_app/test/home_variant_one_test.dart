import 'dart:async';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:dropo/main.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

class _VariantBridge extends MockCoreBridge {
  _VariantBridge({this.connected = false, this.reduceMotion = true});
  final bool reduceMotion;
  bool connected;
  final external = <String>[];

  @override
  Future<Map<String, dynamic>> appConfig() async => {
    ...await super.appConfig(),
    'autoStartPrompted': true,
    'checkUpdates': false,
    'reduceMotion': reduceMotion,
  };

  @override
  Future<CoreStatus> status() async =>
      (await super.status()).copyWith(connected: connected, running: connected);

  @override
  Future<void> openExternal(String url) async => external.add(url);
}

class _ImmediateStopBridge extends _VariantBridge {
  _ImmediateStopBridge() : super(connected: true, reduceMotion: false);
  int stops = 0;
  @override
  Future<Map<String, dynamic>> setConnected(bool value) async {
    connected = value;
    if (!value) stops++;
    return super.setConnected(value);
  }
}

class _DisplayTransport implements AccountTransport {
  String name = 'Джамуха';
  DateTime? turboUntil;
  int profileReads = 0;
  bool failProfile = false;
  Completer<Map<String, dynamic>>? firstProfile;
  final paths = <String>[];

  Map<String, dynamic> get profile => {
    'account': {
      'displayName': name,
      'telegramUsername': 'dropo_owner',
      'id': 'private-account-identifier',
      'maskedPhone': 'private-phone-value',
      'plan': 'Dropo Free',
      if (turboUntil != null)
        'speedBoostUntil': turboUntil!.toUtc().toIso8601String(),
    },
  };

  @override
  Future<Map<String, dynamic>> request(
    String method,
    String path, {
    String? token,
    Map<String, dynamic>? body,
  }) async {
    paths.add(path);
    if (path == '/v1/me') {
      profileReads++;
      if (failProfile) throw StateError('Test account offline');
      if (profileReads == 1 && firstProfile != null) {
        return firstProfile!.future;
      }
      return profile;
    }
    if (path == '/v1/capabilities') {
      return {
        'registrationAvailable': true,
        'phoneRequired': false,
        'authMode': 'telegram_bot',
        'purchasingAvailable': false,
      };
    }
    return {'success': true};
  }

  @override
  void close() {}
}

class _LiveProfileClient extends OwnedVPNClient {
  _LiveProfileClient() : super(endpoint: 'https://api.droponevedimka.ru');
  final applied = <DateTime?>[];
  @override
  Future<Map<String, dynamic>> synchronizeEntitlement(
    CoreBridge bridge,
    String token,
    DateTime? turboUntil, {
    AccountTransport? transport,
    bool Function()? isCurrent,
    bool windowsLive = false,
  }) async {
    expect(isCurrent!(), true);
    final hadTurbo = applied.lastOrNull != null;
    applied.add(turboUntil);
    return {
      'success': true,
      'turboActivated': windowsLive && !hadTurbo && turboUntil != null,
      'turboRemoved': windowsLive && hadTurbo && turboUntil == null,
    };
  }
}

Future<void> _pump(
  WidgetTester tester, {
  required Size size,
  bool mobile = false,
  double scale = 1,
  bool connected = false,
  String mode = 'blocked_only',
  _VariantBridge? providedBridge,
  OwnedVPNClient? ownedVPN,
}) async {
  debugMobileShellOverride = mobile;
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  final bridge = providedBridge ?? _VariantBridge(connected: connected);
  await bridge.setRoutingMode(mode);
  await bridge.saveSubscription('https://example.test/fixture-subscription');
  await tester.pumpWidget(
    RepaintBoundary(
      key: const ValueKey('variant-one-capture'),
      child: MaterialApp(
        debugShowCheckedModeBanner: false,
        theme: ThemeData.dark().copyWith(
          textTheme: ThemeData.dark().textTheme.apply(fontFamily: 'Inter'),
        ),
        builder: (context, child) => MediaQuery(
          data: MediaQuery.of(context).copyWith(
            textScaler: TextScaler.linear(scale),
            disableAnimations: bridge.reduceMotion,
          ),
          child: child!,
        ),
        home: DropoHomePage(bridge: bridge, ownedVPN: ownedVPN),
      ),
    ),
  );
  if (bridge.reduceMotion) {
    await tester.pumpAndSettle();
  } else {
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
  }
}

Future<void> _tap(WidgetTester tester, String key) async {
  final finder = find.byKey(ValueKey(key));
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
  await tester.pumpAndSettle();
}

Future<void> _capture(WidgetTester tester, String name) async {
  if (!const bool.fromEnvironment('DROPO_UI_CAPTURE')) return;
  const directory = String.fromEnvironment('DROPO_UI_CAPTURE_DIR');
  if (directory.isEmpty) throw StateError('A capture directory is required.');
  await tester.runAsync(() async {
    final boundary = tester.renderObject<RenderRepaintBoundary>(
      find.byKey(const ValueKey('variant-one-capture')),
    );
    final image = await boundary.toImage();
    try {
      final data = await image.toByteData(format: ui.ImageByteFormat.png);
      await Directory(directory).create(recursive: true);
      await File('$directory/$name.png')
          .writeAsBytes(data!.buffer.asUint8List());
    } finally {
      image.dispose();
    }
  });
}

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    WidgetController.hitTestWarningShouldBeFatal = true;
    await (FontLoader(
      'Inter',
    )..addFont(rootBundle.load('assets/fonts/InterVariable.ttf'))).load();
    await (FontLoader('Caveat')
          ..addFont(rootBundle.load('assets/android_home/vendor/Caveat.ttf')))
        .load();
    await (FontLoader(
      'MaterialIcons',
    )..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'))).load();
    expect(await preloadAtlasPlanetForTesting(), isTrue);
    if (const bool.fromEnvironment('DROPO_UI_CAPTURE') && Platform.isWindows) {
      for (final family in ['Consolas', 'monospace']) {
        await (FontLoader(family)..addFont(
              File('C:/Windows/Fonts/consola.ttf')
                  .readAsBytes()
                  .then((bytes) => ByteData.sublistView(bytes)),
            ))
            .load();
      }
    }
  });

  tearDown(() {
    debugMobileShellOverride = null;
    debugAndroidPlatformOverride = null;
    debugAccountTransport = null;
    debugAccountSessionToken = null;
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
        .resetPhysicalSize();
    TestWidgetsFlutterBinding.instance.platformDispatcher.views.first
        .resetDevicePixelRatio();
  });

  for (final tier in ['free', 'turbo', 'expired']) {
    testWidgets('Turbo offer before connection follows $tier entitlement', (
      tester,
    ) async {
      final api = _DisplayTransport()
        ..firstProfile = Completer<Map<String, dynamic>>();
      if (tier != 'free') {
        api.turboUntil = DateTime.now().add(
          Duration(days: tier == 'turbo' ? 1 : -1),
        );
      }
      debugAccountTransport = api;
      debugAccountSessionToken = 'fixture-restored-session';
      await _pump(tester, size: const Size(1200, 820), mode: 'all_traffic');
      expect(api.profileReads, 1);
      expect(find.byKey(const ValueKey('free-plan-banner')), findsNothing);
      api.firstProfile!.complete(api.profile);
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('free-plan-banner')),
        tier == 'turbo' ? findsNothing : findsOneWidget,
      );
      expect(find.text('Отключить'), findsNothing);
      if (tier != 'turbo') {
        expect(find.text('Купить Турбо'), findsOneWidget);
        await _tap(tester, 'free-plan-turbo');
        expect(find.byKey(const ValueKey('turbo-section')), findsOneWidget);
      }
      expect(tester.takeException(), isNull);
    });
  }

  testWidgets('Android purchase button stays hidden while Turbo restores', (
    tester,
  ) async {
    debugAndroidPlatformOverride = true;
    final api = _DisplayTransport()
      ..firstProfile = Completer<Map<String, dynamic>>()
      ..turboUntil = DateTime.now().add(const Duration(days: 1));
    debugAccountTransport = api;
    debugAccountSessionToken = 'fixture-restored-session';
    await _pump(tester, size: const Size(390, 844), mobile: true);
    final purchase = find.byKey(const ValueKey('android-buy-boost'));
    expect(api.profileReads, 1);
    expect(purchase, findsNothing);
    api.firstProfile!.complete(api.profile);
    await tester.pumpAndSettle();
    expect(purchase, findsNothing);
    expect(find.text(api.name), findsOneWidget);
  });

  testWidgets('an external Turbo grant and revocation update the open home', (
    tester,
  ) async {
    final api = _DisplayTransport();
    debugAccountTransport = api;
    debugAccountSessionToken = 'fixture-restored-session';
    await _pump(tester, size: const Size(1200, 820));
    final offer = find.byKey(const ValueKey('free-plan-banner'));
    expect(offer, findsOneWidget);
    api.turboUntil = DateTime.now().add(const Duration(days: 1));
    await tester.pump(const Duration(seconds: 30));
    await tester.pumpAndSettle();
    expect(offer, findsNothing);
    api.turboUntil = null;
    api.failProfile = true;
    await tester.pump(const Duration(seconds: 30));
    await tester.pumpAndSettle();
    expect(offer, findsNothing);
    api.failProfile = false;
    await tester.pump(const Duration(seconds: 60));
    await tester.pumpAndSettle();
    expect(offer, findsOneWidget);
    expect(api.paths.where((p) => p == '/v1/capabilities'), hasLength(1));
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets(
    'Windows applies a grant and revoke during VPN and displays both notices',
    (tester) async {
      final api = _DisplayTransport();
      final profiles = _LiveProfileClient();
      final bridge = _VariantBridge(connected: true);
      debugAccountTransport = api;
      debugAccountSessionToken = 'fixture-restored-session';
      await _pump(
        tester,
        size: const Size(1200, 820),
        providedBridge: bridge,
        ownedVPN: profiles,
      );
      final until = DateTime.now().toUtc().add(const Duration(days: 2));
      api.turboUntil = until;
      await tester.pump(const Duration(seconds: 30));
      await tester.pumpAndSettle();
      expect(find.byKey(const ValueKey('free-plan-banner')), findsNothing);
      expect(profiles.applied.where((expiry) => expiry == until), hasLength(1));
      expect(find.text('Dropo Turbo активирован'), findsOneWidget);
      api.turboUntil = null;
      await tester.pump(const Duration(seconds: 30));
      await tester.pumpAndSettle();
      expect(profiles.applied, [null, until, null]);
      expect(find.text('Dropo Turbo отключён'), findsOneWidget);
      expect(find.byKey(const ValueKey('free-plan-banner')), findsOneWidget);
      expect(bridge.connected, true);
      await tester.pumpWidget(const SizedBox.shrink());
    },
    skip: !Platform.isWindows,
  );

  testWidgets('returning from a gift link checks Turbo before the next timer', (
    tester,
  ) async {
    final api = _DisplayTransport();
    debugAccountTransport = api;
    debugAccountSessionToken = 'fixture-restored-session';
    await _pump(tester, size: const Size(390, 844), mobile: true);
    expect(find.byKey(const ValueKey('free-plan-banner')), findsOneWidget);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    api.turboUntil = DateTime.now().add(const Duration(days: 1));
    await tester.pump(const Duration(minutes: 2));
    expect(api.profileReads, 1);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pumpAndSettle();
    expect(api.profileReads, 2);
    expect(find.byKey(const ValueKey('free-plan-banner')), findsNothing);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  for (final (name, size, mobile, scale) in [
    ('windows', const Size(1200, 820), false, 1.0),
    ('compact', const Size(684, 461), false, 1.0),
    ('android', const Size(390, 844), true, 1.0),
    ('android-small', const Size(320, 568), true, 1.0),
    ('android-large-text', const Size(320, 568), true, 2.0),
  ]) {
    testWidgets(
      'bottom Turbo card fits $name and keeps the primary action reachable',
      (tester) async {
        debugAccountTransport = _DisplayTransport();
        await _pump(
          tester,
          size: size,
          mobile: mobile,
          scale: scale,
          mode: 'all_traffic',
        );
        final offer = find.byKey(const ValueKey('free-plan-banner'));
        final card = tester.getRect(offer),
            action = tester.getRect(find.byKey(const ValueKey('home-connect')));
        expect(card.bottom, lessThanOrEqualTo(size.height));
        expect(card.bottom, greaterThan(size.height * .6));
        expect(card.overlaps(action), false);
        if (!mobile) {
          final turbo = tester.getRect(
            find.byKey(const ValueKey('free-plan-turbo')),
          );
          final version = tester.getRect(
            find.byKey(const ValueKey('app-version')),
          );
          final brand = tester.getRect(find.text('Dropo').first);
          expect(size.height - card.bottom, closeTo(6, .1));
          expect(turbo.top - card.top, greaterThanOrEqualTo(5));
          expect(card.bottom - turbo.bottom, greaterThanOrEqualTo(5));
          expect(version.left, greaterThanOrEqualTo(brand.right));
          expect(version.center.dy, closeTo(brand.center.dy, 8));
        }
        expect(tester.takeException(), isNull);
        await _capture(tester, 'bottom-turbo-$name');
        await _tap(tester, 'free-plan-turbo');
        expect(find.byKey(const ValueKey('account-section')), findsOneWidget);
      },
    );
  }

  test('account display strips controls, bounds public name and rejects bad username', () {
    final snapshot = AccountDisplaySnapshot.fromJson({
      'displayName': '\u202eДжамуха\n\t${'я' * 100}',
      'telegramUsername': 'https://untrusted.example/avatar.png',
    });
    expect(snapshot.displayName.runes.length, 80);
    expect(snapshot.displayName, startsWith('Джамуха'));
    expect(snapshot.displayName, isNot(contains('\u202e')));
    expect(snapshot.telegramUsername, isEmpty);
    expect(AccountDisplaySnapshot.fromJson({}).displayName, 'Аккаунт');
  });

  for (final (size, mobile, scale) in [
    (const Size(684, 461), false, 1.0),
    (const Size(820, 560), false, 1.0),
    (const Size(1536, 1024), false, 1.0),
    (const Size(390, 844), true, 1.0),
    (const Size(320, 568), true, 2.0),
  ]) {
    testWidgets(
      'mode switch stays above the profile and reveals the manual catalog at $size $scale',
      (tester) async {
        await _pump(
          tester,
          size: size,
          mobile: mobile,
          scale: scale,
          connected: true,
        );
        final planet = find.byKey(const ValueKey('atlas-planet'));
        final connect = find.byKey(const ValueKey('home-connect'));
        final selected = find.byKey(const ValueKey('routing-mode-toggle'));
        void checkModeAlignment() {
          final track = tester.getRect(
            find.byKey(const ValueKey('routing-mode-track')),
          );
          for (final option in [true, false]) {
            final icon = tester.getCenter(
              find.byKey(ValueKey('routing-mode-icon-$option')),
            );
            expect(
              icon.dx,
              closeTo(track.left + track.width * (option ? .25 : .75), .5),
            );
            expect(icon.dy, closeTo(track.center.dy, .5));
          }
          final caption = tester.getCenter(
            find.byKey(const ValueKey('routing-mode-caption')),
          );
          expect(caption.dx, closeTo(track.center.dx, .5));
        }

        checkModeAlignment();
        final planetRect = tester.getRect(planet);
        final profile = find.byKey(const ValueKey('nav-account'));
        expect(
          tester.getRect(selected).bottom,
          lessThanOrEqualTo(tester.getRect(profile).top),
        );
        expect(connect.hitTestable(), findsOneWidget);
        await _capture(
          tester,
          'variant-one-${size.width.toInt()}-$scale-services',
        );
        await _tap(tester, 'routing-mode-toggle');
        expect(find.byKey(const ValueKey('routing-tab-apps')), findsNothing);
        checkModeAlignment();
        if (!mobile) {
          expect(
            tester.getRect(profile).top - tester.getRect(selected).bottom,
            greaterThanOrEqualTo(40),
          );
          await _capture(tester, 'auto-${size.width.toInt()}');
          final home = tester.getRect(
            find.byKey(const ValueKey('home-scroll')),
          );
          expect(tester.getCenter(planet).dy, closeTo(home.center.dy, 1));
          expect(tester.getSize(planet).height, greaterThan(planetRect.height));
          expect(
            tester.getCenter(planet).dy,
            greaterThan(planetRect.center.dy),
          );
        }
        await _tap(tester, 'routing-mode-toggle');
        final currentTab = tester
            .widget<TabBar>(find.byType(TabBar))
            .controller!
            .index;
        expect(
          tester.widget<TabBar>(find.byType(TabBar)).tabs[currentTab].key,
          ValueKey(mobile ? 'routing-tab-apps' : 'routing-tab-protected'),
        );
        expect(tester.getCenter(planet).dy, closeTo(planetRect.center.dy, 1));
        final manualTabs = find.byType(TabBar);
        await tester.ensureVisible(manualTabs);
        await tester.pumpAndSettle();
        if (scale == 1) {
          final tabBarRect = tester.getRect(manualTabs);
          double previousLeft = -1;
          for (final tab in [
            if (mobile) 'apps',
            'protected',
            if (!mobile) 'apps',
            'domains',
            if (Platform.isWindows) 'temporary',
          ]) {
            final rect = tester.getRect(
              find.byKey(ValueKey('routing-tab-$tab')),
            );
            expect(rect.left, greaterThan(previousLeft));
            previousLeft = rect.left;
            expect(rect.left, greaterThanOrEqualTo(tabBarRect.left));
            expect(rect.right, lessThanOrEqualTo(tabBarRect.right));
          }
        }
        await _capture(
          tester,
          'variant-one-${size.width.toInt()}-$scale-services-expanded',
        );
        expect(tester.takeException(), isNull);
        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  }

  testWidgets(
    'Windows keeps the mode switch active before, during and after a session',
    (tester) async {
      final bridge = _VariantBridge(reduceMotion: false);
      await _pump(
        tester,
        size: const Size(960, 640),
        providedBridge: bridge,
        mode: 'all_traffic',
      );
      final selector = find.byKey(const ValueKey('routing-mode-toggle'));
      expect(selector.hitTestable(), findsOneWidget);
      bridge.connected = true;
      await tester.pump(const Duration(seconds: 3));
      await tester.pump();
      expect(selector.hitTestable(), findsOneWidget);
      await tester.pump(const Duration(milliseconds: 370));
      bridge.connected = false;
      await tester.pump(const Duration(seconds: 3));
      await tester.pump();
      expect(selector.hitTestable(), findsOneWidget);
      final scene = find.byKey(const ValueKey('atlas-planet-motion'));
      CustomPainter painter() =>
          tester.widget<CustomPaint>(scene).foregroundPainter!;
      expect(atlasPlanetFlightStageForTesting(painter()), 'returning');
      final planet = find.byKey(const ValueKey('atlas-planet'));
      final start = tester.getSize(planet).width;
      await tester.pump(const Duration(milliseconds: 210));
      expect(tester.getSize(planet).width, greaterThan(start));
      expect(atlasPlanetFlightStageForTesting(painter()), 'returning');
      await tester.pump(const Duration(milliseconds: 500));
      expect(atlasPlanetFlightStageForTesting(painter()), 'resting');
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'desktop Stop keeps the mascot transition while the scene grows',
    (tester) async {
      final bridge = _ImmediateStopBridge();
      await _pump(tester, size: const Size(960, 720), providedBridge: bridge);
      final scene = find.byKey(const ValueKey('atlas-planet-motion'));
      CustomPainter painter() =>
          tester.widget<CustomPaint>(scene).foregroundPainter!;
      expect(atlasPlanetFlightStageForTesting(painter()), 'landed');
      await tester.tap(find.byKey(const ValueKey('home-connect')));
      await tester.pump();
      expect(bridge.stops, 1);
      expect(atlasPlanetFlightStageForTesting(painter()), 'returning');
      for (var i = 0; i < 5; i++) {
        await tester.pump(const Duration(milliseconds: 40));
      }
      expect(
        atlasPlanetPaintedPosesForTesting(painter()).keys,
        isNot(contains('waiting')),
      );
      await tester.pump(const Duration(milliseconds: 540));
      expect(atlasPlanetFlightStageForTesting(painter()), 'resting');
      expect(atlasPlanetPaintedPosesForTesting(painter()), {'waiting': 1.0});
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets('Android reveals routing while keeping the planet centered', (
    tester,
  ) async {
    final bridge = _VariantBridge();
    await _pump(
      tester,
      size: const Size(390, 844),
      mobile: true,
      mode: 'all_traffic',
      providedBridge: bridge,
    );
    final planet = find.byKey(const ValueKey('atlas-planet'));
    final selected = find.byKey(const ValueKey('routing-mode-toggle'));
    expect(selected, findsOneWidget);
    expect(find.byKey(const ValueKey('home-update-slot')), findsNothing);
    bridge.connected = true;
    await tester.pump(const Duration(seconds: 3));
    await tester.pump();
    expect(selected, findsOneWidget);
    expect(planet, findsOneWidget);
    await tester.ensureVisible(selected);
    await tester.tap(selected);
    await tester.pumpAndSettle();
    expect((await bridge.appConfig())['routingMode'], 'blocked_only');
    expect(bridge.connected, isTrue);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  for (final (size, mobile, scale) in [
    (const Size(684, 461), false, 1.0),
    (const Size(820, 560), false, 1.0),
    (const Size(1536, 1024), false, 1.0),
    (const Size(390, 844), true, 1.0),
    (const Size(320, 568), true, 2.0),
  ]) {
    testWidgets(
      'connected variant keeps account and controls reachable at $size $scale',
      (tester) async {
        debugAccountTransport = _DisplayTransport();
        debugAccountSessionToken = 'test-only-profile-session';
        await _pump(
          tester,
          size: size,
          mobile: mobile,
          scale: scale,
          connected: true,
        );
        expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
        final account = find.byKey(const ValueKey('nav-account'));
        expect(account.hitTestable(), findsOneWidget);
        expect(tester.getRect(account).height, greaterThanOrEqualTo(48));
        expect(
          find.byKey(const ValueKey('app-version')).hitTestable(),
          findsOneWidget,
        );
        await _capture(
          tester,
          'variant-one-${size.width.toInt()}-$scale-connected',
        );
        expect(tester.takeException(), isNull);
        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  }

  testWidgets('disabled guest capability never creates a background profile', (
    tester,
  ) async {
    final service = _DisplayTransport();
    debugAccountTransport = service;
    await _pump(tester, size: const Size(820, 560));
    expect(service.paths, ['/v1/capabilities']);
    expect(
      service.paths.where((path) => path.startsWith('/v1/auth/')),
      isEmpty,
    );
    expect(find.byKey(const ValueKey('account-display-name')), findsOneWidget);
    expect(find.text('Аккаунт'), findsWidgets);
    expect(
      find.byKey(const ValueKey('home-connect')).hitTestable(),
      findsOneWidget,
    );
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets(
    'offline profile leaves stored-account presentation and VPN independent',
    (tester) async {
      final service = _DisplayTransport()..failProfile = true;
      debugAccountTransport = service;
      debugAccountSessionToken = 'test-only-profile-session';
      await _pump(tester, size: const Size(820, 560), connected: true);
      expect(find.text('Аккаунт'), findsWidgets);
      expect(service.paths, ['/v1/capabilities', '/v1/me']);
      expect(find.byKey(const ValueKey('free-plan-banner')), findsNothing);
      expect(
        find.byKey(const ValueKey('home-connect')).hitTestable(),
        findsOneWidget,
      );
      expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'connected desktop action uses the same circular control as connect',
    (tester) async {
      await _pump(tester, size: const Size(1536, 1024), connected: true);
      final action = tester.widget<FilledButton>(
        find.byKey(const ValueKey('home-connect')),
      );
      expect(action.style!.shape!.resolve({}), isA<CircleBorder>());
      expect(
        action.style!.backgroundColor!.resolve({}),
        const Color(0x20FFFFFF),
      );
      expect(action.style!.side!.resolve({})!.color, const Color(0x66FFFFFF));
      expect(find.text('Отключить'), findsOneWidget);
      expect(
        tester.getSize(find.byKey(const ValueKey('atlas-planet'))).width,
        420,
      );
      await _capture(tester, 'variant-one-desktop-connected-1536');
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  for (final turbo in [false, true]) {
    testWidgets(
      'Windows primary pages keep content aligned and show the correct Turbo offer: $turbo',
      (tester) async {
        final api = _DisplayTransport();
        if (turbo) api.turboUntil = DateTime.now().add(const Duration(days: 1));
        debugAccountTransport = api;
        debugAccountSessionToken = 'fixture-menu-layout';
        await _pump(tester, size: const Size(960, 680));
        Rect? frame;
        for (final section in ['sources', 'settings', 'help', 'account']) {
          await _tap(tester, 'nav-$section');
          final bounds = tester.getRect(
            find.byKey(const ValueKey('desktop-section-body')),
          );
          frame ??= bounds;
          expect(bounds, frame);
          expect(find.byKey(const ValueKey('compact-header')), findsNothing);
          expect(
            find.byKey(const ValueKey('free-plan-banner')),
            turbo ? findsNothing : findsOneWidget,
          );
          final label = tester.widget<Text>(
            find.descendant(
              of: find.byKey(const ValueKey('nav-sources')),
              matching: find.text('Источники VPN'),
            ),
          );
          expect(label.softWrap, isFalse);
          expect(label.maxLines, 1);
        }
        for (final key in ['navigation-brand', 'app-version']) {
          await _tap(tester, key);
          expect(find.byType(Dialog), findsOneWidget);
          Navigator.of(tester.element(find.byType(Dialog))).pop();
          await tester.pumpAndSettle();
        }
        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  }

  testWidgets(
    'Windows text menu tracks the selected section with a mint line',
    (tester) async {
      await _pump(tester, size: const Size(1024, 720));
      final home = find.byKey(const ValueKey('nav-home'));
      final settings = find.byKey(const ValueKey('nav-settings'));
      final marker = find.byKey(const ValueKey('navigation-marker-home'));
      expect(marker, findsOneWidget);
      expect(
        tester.getRect(marker).right,
        lessThan(
          tester
              .getRect(
                find.descendant(of: home, matching: find.text('Главная')),
              )
              .left,
        ),
      );
      expect(
        find.descendant(of: settings, matching: find.byType(Icon)),
        findsNothing,
      );
      await _capture(tester, 'windows-text-navigation');
      await tester.tap(settings);
      await tester.pumpAndSettle();
      expect(marker, findsNothing);
      expect(
        find.byKey(const ValueKey('navigation-marker-settings')),
        findsOneWidget,
      );
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Desktop hover and destination share icons, mint and the same page inset',
    (tester) async {
      await _pump(tester, size: const Size(960, 720));
      await _capture(tester, 'windows-4x3-home');
      final mouse = await tester.createGesture(
        kind: ui.PointerDeviceKind.mouse,
      );
      await mouse.addPointer(location: Offset.zero);
      final sources = find.byKey(const ValueKey('nav-sources'));
      await mouse.moveTo(tester.getCenter(sources));
      await tester.pump();
      expect(
        find.descendant(of: sources, matching: find.byType(Icon)),
        findsNothing,
      );
      expect(
        tester.widget<TextButton>(sources).style!.foregroundColor!.resolve({
          WidgetState.hovered,
        }),
        Colors.white,
      );
      await _tap(tester, 'nav-sources');
      final body = find.byKey(const ValueKey('desktop-section-body'));
      final origin = tester.getTopLeft(body);
      expect(find.text('Источники VPN'), findsOneWidget);
      final add = find.byKey(const ValueKey('add-personal-vpn'));
      expect(add.hitTestable(), findsOneWidget);
      expect(tester.getTopLeft(add), origin + const Offset(20, 0));
      expect(
        find.descendant(of: body, matching: find.byIcon(Icons.dns_outlined)),
        findsNothing,
      );
      await _capture(tester, 'windows-vpn-sources');
      await _tap(tester, 'nav-settings');
      final advanced = find.byKey(const ValueKey('link-advanced'));
      await mouse.moveTo(tester.getCenter(advanced));
      await tester.pump();
      for (final icon in tester.widgetList<Icon>(
        find.descendant(of: advanced, matching: find.byType(Icon)),
      )) {
        expect(icon.color, const Color(0xFF49EFC1));
      }
      await _tap(tester, 'link-advanced');
      expect(tester.getTopLeft(body), origin);
      final breadcrumb = tester.widget<TextButton>(
        find.byKey(const ValueKey('breadcrumb-advanced')),
      );
      expect(
        breadcrumb.style!.foregroundColor!.resolve({WidgetState.disabled}),
        const Color(0xFF49EFC1),
      );
      await _capture(tester, 'windows-4x3-settings');
      await _tap(tester, 'nav-help');
      expect(tester.getTopLeft(body), origin);
      await _tap(tester, 'link-guided-help');
      expect(tester.getTopLeft(body), origin);
      await mouse.removePointer();
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Windows breadcrumbs follow section parents and share the Settings inset',
    (tester) async {
      Finder key(String value) => find.byKey(ValueKey(value));

      await _pump(tester, size: const Size(960, 720));
      await _tap(tester, 'nav-settings');
      expect(key('link-help'), findsNothing);
      final settingsTop = tester.getTopLeft(key('link-app-settings')).dy;
      await _tap(tester, 'link-app-settings');

      final header = key('desktop-section-navigation');
      final headerBounds = tester.getRect(header);
      final appCrumb = key('breadcrumb-app-settings');
      expect(find.text('Приложение'), findsOneWidget);
      expect(
        find.descendant(
          of: appCrumb,
          matching: find.byIcon(Icons.settings_outlined),
        ),
        findsOneWidget,
      );
      expect(headerBounds.bottom, lessThan(settingsTop));
      expect(
        tester.getTopLeft(find.text('КОНФИДЕНЦИАЛЬНОСТЬ')).dy,
        settingsTop,
      );
      expect(
        find.descendant(of: header, matching: find.text('Приложение')),
        findsOneWidget,
      );
      await _capture(tester, 'windows-app-settings-breadcrumb');
      await _tap(tester, 'breadcrumb-settings');
      await _tap(tester, 'link-advanced');
      expect(tester.getRect(header), headerBounds);
      expect(tester.getTopLeft(key('link-profiles')).dy, settingsTop);

      await _tap(tester, 'nav-help');
      expect(header, findsNothing);
      expect(tester.getTopLeft(key('link-guided-help')).dy, settingsTop);
      await _capture(tester, 'windows-help-hub');
      await _tap(tester, 'link-guided-help');
      expect(key('breadcrumb-help'), findsOneWidget);
      expect(key('breadcrumb-guided-help'), findsOneWidget);
      expect(key('breadcrumb-settings'), findsNothing);
      expect(key('breadcrumb-app-settings'), findsNothing);
      expect(tester.getTopLeft(find.text('С чем помочь?')).dy, settingsTop);
      expect(tester.getRect(header), headerBounds);
      await _capture(tester, 'windows-help-breadcrumb');
      await _tap(tester, 'section-back');
      expect(key('help-section'), findsOneWidget);
      expect(header, findsNothing);
      await _tap(tester, 'link-guided-help');
      await _tap(tester, 'breadcrumb-help');
      expect(key('help-section'), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'Windows keeps its text rail while resizing across the old mobile breakpoint',
    (tester) async {
      await _pump(tester, size: const Size(820, 615));
      final planet = find.byKey(const ValueKey('atlas-planet'));
      final initial = tester.getSize(planet).width;
      for (final w in [810.0, 799.0, 790.0, 520.0]) {
        tester.view.physicalSize = Size(w, w * .75);
        await tester.pumpAndSettle();
        expect(find.byKey(const ValueKey('toggle-navigation')), findsNothing);
        expect(
          find.byKey(const ValueKey('nav-sources')).hitTestable(),
          findsOneWidget,
        );
        expect(tester.getSize(planet).width, lessThan(initial));
      }
      await _tap(tester, 'nav-sources');
      expect(
        find.byKey(const ValueKey('navigation-marker-sources')),
        findsOneWidget,
      );
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets('anonymous account is anchored below the desktop navigation', (
    tester,
  ) async {
    await _pump(tester, size: const Size(820, 560));
    final account = find.byKey(const ValueKey('nav-account'));
    expect(account, findsOneWidget);
    final accountRect = tester.getRect(account);
    expect(accountRect.left, lessThan(208));
    expect(accountRect.bottom, lessThan(560));
    expect(
      tester.getRect(find.byKey(const ValueKey('nav-help'))).bottom,
      lessThan(accountRect.top),
    );
    expect(find.byKey(const ValueKey('account-display-name')), findsOneWidget);
    expect(find.text('Аккаунт'), findsWidgets);
    expect(account.hitTestable(), findsOneWidget);
    await _tap(tester, 'nav-account');
    expect(find.byKey(const ValueKey('account-section')), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
  });

  testWidgets(
    'phone account stays bottom-left and drawer has one account link',
    (tester) async {
      await _pump(tester, size: const Size(390, 844), mobile: true);
      final account = find.byKey(const ValueKey('nav-account'));
      final version = find.byKey(const ValueKey('app-version'));
      expect(tester.getRect(account).bottom, 844);
      expect(
        tester.getRect(account).right,
        lessThanOrEqualTo(tester.getRect(version).left),
      );
      await _tap(tester, 'toggle-navigation');
      expect(account, findsOneWidget);
      expect(find.byKey(const ValueKey('navigation-drawer')), findsOneWidget);
      await _tap(tester, 'nav-account');
      expect(find.byKey(const ValueKey('account-section')), findsOneWidget);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets(
    'saved public account name restores independently and updates after logout',
    (tester) async {
      final service = _DisplayTransport();
      debugAccountTransport = service;
      debugAccountSessionToken = 'test-only-profile-session';
      await _pump(tester, size: const Size(820, 560));
      expect(find.text('Джамуха'), findsOneWidget);
      expect(find.text('@dropo_owner'), findsOneWidget);
      expect(find.text('private-phone-value'), findsNothing);
      expect(service.paths, ['/v1/capabilities', '/v1/me']);
      service.name = 'Новое имя';
      await _tap(tester, 'nav-account');
      expect(find.text('Новое имя'), findsNWidgets(2));
      await tester.tap(find.widgetWithText(OutlinedButton, 'Выйти'));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('account-display-name')),
        findsOneWidget,
      );
      expect(find.text('Аккаунт'), findsWidgets);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  testWidgets('late background profile cannot restore a signed-out name', (
    tester,
  ) async {
    final service = _DisplayTransport()
      ..firstProfile = Completer<Map<String, dynamic>>();
    debugAccountTransport = service;
    debugAccountSessionToken = 'test-only-profile-session';
    await _pump(tester, size: const Size(820, 560));
    await _tap(tester, 'nav-account');
    await tester.tap(find.widgetWithText(OutlinedButton, 'Выйти'));
    await tester.pumpAndSettle();
    service.firstProfile!.complete(service.profile);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('account-display-name')), findsOneWidget);
    expect(find.text('Аккаунт'), findsWidgets);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
  });
}
