import 'dart:async';
import 'dart:io';
import 'dart:ui' as ui;

import 'package:dropo/main.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

import 'navigation_helpers.dart';

class _HomeBridge extends MockCoreBridge {
  _HomeBridge() : super(initialRoutingMode: 'blocked_only');
  bool connected = false;
  bool failStatus = false;
  String verification = '';
  int switchId = 0;
  bool failStart = false;
  Completer<void>? startup;
  bool failSources = false;
  bool failSettingsSave = false;
  bool error = false;
  String activeSource = 'personal';
  int toggles = 0;
  int policyWrites = 0;
  Completer<List<VpnSourceInfo>>? pendingSources;
  Completer<void>? pendingConnection;

  @override
  Future<void> ensureStarted() async {
    if (startup != null) await startup!.future;
    if (failStart) throw StateError('Ядро недоступно');
  }

  @override
  Future<Map<String, dynamic>> appConfig() async => {
    ...await super.appConfig(),
    'autoStartPrompted': true,
    'checkUpdates': false,
  };

  @override
  Future<Map<String, dynamic>> saveAppConfig(AppConfig config) async {
    if (failSettingsSave) throw StateError('Тест: настройки не сохранены');
    return super.saveAppConfig(config);
  }

  @override
  Future<CoreStatus> status() async {
    if (failStatus) throw StateError('Ядро недоступно');
    return (await super.status()).copyWith(
      connected: connected,
      running: connected,
      hasError: error,
      verification: verification,
      switchId: switchId,
      switchLabel: switchId == 0 ? '' : 'МСК 1 → МСК 2',
      error: error ? 'Не удалось подключиться к серверу' : '',
    );
  }

  @override
  Future<Map<String, dynamic>> setConnected(bool value) async {
    toggles++;
    if (pendingConnection != null) await pendingConnection!.future;
    connected = value;
    return super.setConnected(value);
  }

  @override
  Future<Map<String, dynamic>> setFreeAccessServiceMethod(
    String tag,
    String method,
  ) async {
    policyWrites++;
    return super.setFreeAccessServiceMethod(tag, method);
  }

  @override
  Future<List<VpnSourceInfo>> vpnSources() async {
    if (failSources) throw StateError('Источник недоступен');
    if (pendingSources != null) return pendingSources!.future;
    return [
      for (final id in ['personal', 'public'])
        VpnSourceInfo.fromJson({
          'id': id,
          'name': id == 'personal' ? 'Моя подписка' : 'Публичный каталог',
          'kind': 'subscription',
          'selected_node': 0,
          'node_count': 1,
          'node_names': ['Сервер 1'],
          'active': id == activeSource && connected,
          'public_catalog_id': id == 'public' ? 'catalog' : '',
        }),
    ];
  }
}

class _SupportFilesBridge extends _HomeBridge {
  @override
  Future<Map<String, dynamic>> callMap(
    String method, {
    List<Object?> args = const [],
    Duration timeout = const Duration(seconds: 12),
  }) async {
    if (method == 'ExportLogFile') {
      return {'success': true, 'path': 'actions.txt'};
    }
    if (method == 'PrepareWindowsSupport') {
      return {
        'success': true,
        'path': 'report.zip',
        'summary': 'Проверено',
        'archive': 'UEs=',
      };
    }
    return super.callMap(method, args: args, timeout: timeout);
  }
}

class _ConflictingVpnBridge extends _HomeBridge {
  @override
  Future<VpnConflictInfo> externalVpnConflicts() async =>
      VpnConflictInfo.fromJson({'hasConflicts': true});
}

class _ProtectedSettingsBridge extends _HomeBridge {
  bool enabled = true;
  final custom = <String, Map<String, dynamic>>{};

  @override
  Future<Map<String, dynamic>> appConfig() async => {
    ...await super.appConfig(),
    'protectedRoutingEnabled': enabled,
    'protectedRoutingReady': enabled,
    'customVPNServices': custom.values.toList(),
  };

  @override
  Future<Map<String, dynamic>> callMap(
    String method, {
    List<Object?> args = const [],
    Duration timeout = const Duration(seconds: 12),
  }) async {
    if (method == 'SetProtectedRouting') {
      enabled = args.single as bool;
      return {'success': true};
    }
    if (method == 'SetCustomVPNService') {
      final id = args[0] == '' ? 'fixture' : args[0] as String;
      if (args[3] == true) {
        custom.remove(id);
      } else {
        custom[id] = {
          'id': id,
          'name': args[1],
          'domains': (args[2] as String).split('\n'),
        };
      }
      return {'success': true};
    }
    return super.callMap(method, args: args, timeout: timeout);
  }
}

class _CatalogBridge extends _HomeBridge {
  final kept = <String>[];
  bool recoveryEnabled = true;
  final temporary = <String>['asset.example.org'];
  final queries = <String>[];
  final addresses = <String>[];
  final apps = <Map<String, String>>[];
  @override
  Future<Map<String, dynamic>> callMap(
    String method, {
    List<Object?> args = const [],
    Duration timeout = const Duration(seconds: 12),
  }) async {
    if (method == 'SetPersonalAddress') {
      if (args[1] == true) {
        addresses.remove(args[0]);
      } else {
        addresses.add(args[0] as String);
      }
      return {'success': true};
    }
    if (method == 'RouteRecoverySettings' || method == 'NetworkMemory') {
      return {
        'success': true,
        'enabled': recoveryEnabled,
        'networkView': 'test-network',
        'limits': {
          'domainHours': 24,
          'recheckHours': 12,
          'strategyHours': 24,
          'domains': 256,
          'networks': 4,
          'sourceNetworks': 12,
        },
        'strategies': [],
        'connected': true,
        'items': [
          for (final h in temporary)
            {
              'host': h,
              'confirmed': '2026-11-28T12:00:00Z',
              'expires': '2026-11-29T12:00:00Z',
            },
        ],
      };
    }
    if (method == 'SetRouteRecovery') {
      recoveryEnabled = args.single as bool;
      return {'success': true};
    }
    if (method == 'EditRecoveredRoute') {
      if (args.length != 3 || args[2] != 'test-network') {
        return {'success': false, 'error': 'stale view'};
      }
      if (args[1] == 'keep') kept.add(args.first as String);
      if (args[1] != 'check') temporary.remove(args.first);
      return {'success': true};
    }
    if (method == 'SearchBlockedCatalog') {
      final q = args.single as String;
      queries.add(q);
      return {
        'success': true,
        'total': 99000 + addresses.length,
        'personal': addresses,
        'items': q.isEmpty
            ? [
                ...addresses,
                ...List.generate(10, (i) => 'host$i.example'),
              ].take(10).toList()
            : ['old-match.example'],
      };
    }
    if (method == 'GetApplicationBindings') {
      return {
        'success': true,
        'bindings': List.of(apps),
        'services': {
          'user-app-vpn': 'Через VPN',
          'discord': 'Discord',
          'claude': 'Claude',
        },
      };
    }
    if (method == 'SetApplicationBinding') {
      apps.removeWhere((b) => b['path'] == args[0]);
      if (args[1] != '') {
        apps.add({'path': args[1] as String, 'service': args[2] as String});
      }
      return {'success': true};
    }
    return super.callMap(method, args: args, timeout: timeout);
  }
}

class _SpaceBridge extends _HomeBridge {
  _SpaceBridge({this.canCreate = true});

  final bool canCreate;
  int compatibilityReads = 0;
  int promptWrites = 0;
  int spaceCreates = 0;
  int helpSearches = 0;
  Completer<AndroidCompatibilityInfo>? pendingCompatibility;
  Object? compatibilityFailure;

  AndroidCompatibilityInfo get compatibilityInfo =>
      AndroidCompatibilityInfo.fromJson({
        'supported': true,
        'deviceLabel': 'Poco F5',
        'sdk': 35,
        'dropoSpaceSupported': canCreate,
        'dropoSpaceCanCreate': canCreate,
        'promptDismissed': false,
        'riskApps': const [
          {'packageName': 'ru.oneme.app', 'name': 'MAX', 'installed': true},
        ],
      });

  @override
  Future<AndroidCompatibilityInfo> androidCompatibility() async {
    compatibilityReads++;
    if (pendingCompatibility != null) return pendingCompatibility!.future;
    if (compatibilityFailure != null) throw compatibilityFailure!;
    return compatibilityInfo;
  }

  @override
  Future<Map<String, dynamic>> setAndroidCompatibilityPromptDismissed(
    bool dismissed,
  ) async {
    promptWrites++;
    return super.setAndroidCompatibilityPromptDismissed(dismissed);
  }

  @override
  Future<Map<String, dynamic>> createDropoSpace() async {
    spaceCreates++;
    return super.createDropoSpace();
  }

  @override
  Future<Map<String, dynamic>> openCloneHelpSearch() async {
    helpSearches++;
    return super.openCloneHelpSearch();
  }
}

class _OnboardingBridge extends _HomeBridge {
  String savedSubscription = '';
  int personalTests = 0;
  int personalAdds = 0;

  @override
  Future<SubscriptionInfo> subscription() async => SubscriptionInfo(
    hasSubscription: savedSubscription.isNotEmpty,
    url: savedSubscription,
    proxyCount: savedSubscription.isEmpty ? 0 : 3,
  );

  @override
  Future<List<VpnSourceInfo>> vpnSources() async {
    if (savedSubscription.isEmpty) return const [];
    return [
      VpnSourceInfo.fromJson({
        'id': 'source-1',
        'name': 'Мой VPN 1',
        'kind': 'subscription',
        'selected_node': 0,
        'node_count': 3,
        'node_names': const ['Нидерланды · 1', 'Германия · 1', 'Финляндия · 1'],
        'active': connected,
      }),
    ];
  }

  @override
  Future<Map<String, dynamic>> testSubscription(String value) async {
    personalTests++;
    return {'success': true, 'count': 3, 'proxies': const []};
  }

  @override
  Future<Map<String, dynamic>> addVpnSource(String name, String uri) async {
    personalAdds++;
    savedSubscription = uri.trim();
    return {'success': true, 'sourceCount': 1};
  }
}

class _UnavailableTrafficBridge extends _HomeBridge {
  @override
  Future<TrafficStatsInfo> trafficStats() async => TrafficStatsInfo.fromJson({
    'success': true,
    'trafficAvailable': false,
    'current': {
      'uploaded': 0,
      'downloaded': 0,
      'uploadedStr': '0 B',
      'downloadedStr': '0 B',
      'duration': 321000,
      'durationStr': '5 мин 21 сек',
    },
    'total': {
      'uploadedStr': '0 B',
      'downloadedStr': '0 B',
      'duration': 641000,
      'durationStr': '10 мин 41 сек',
      'sessions': 3,
    },
  });
}

class _PolicyContractBridge extends _HomeBridge {
  _PolicyContractBridge(this.mobile);
  final bool mobile;
  String savedPolicy = 'auto';

  @override
  Future<List<RouteService>> routes({bool live = false}) async => [
    for (final route in await super.routes(live: live))
      if (route.tag == 'youtube')
        route.copyWith(selectedMethod: savedPolicy, zapretSupported: true)
      else
        route,
  ];

  @override
  Future<Map<String, dynamic>> setFreeAccessServiceMethod(
    String tag,
    String method,
  ) async {
    policyWrites++;
    savedPolicy = method;
    return {'success': true, 'method': savedPolicy};
  }
}

class _HealthBridge extends _HomeBridge {
  int quickChecks = 0;

  @override
  Future<List<RouteService>> routes({bool live = false}) async => const [
    RouteService(
      tag: 'youtube',
      name: 'YouTube',
      method: 'VPN',
      actualOutbound: 'NL Amsterdam 1',
      selectedMethod: 'vpn',
      requiresVpn: true,
      delayMs: 82,
      homeVisible: true,
    ),
    RouteService(
      tag: 'discord',
      name: 'Discord',
      method: 'Zapret TLS split',
      actualOutbound: 'youtube-discord-tls',
      selectedMethod: 'zapret',
      requiresVpn: false,
      delayMs: 0,
      homeVisible: true,
    ),
  ];

  @override
  Future<Map<String, dynamic>> runConnectionCheck() async {
    quickChecks++;
    return {
      'success': false,
      'checkedAt': '2026-09-21T09:30:00Z',
      'durationMs': 1250,
      'total': 4,
      'okCount': 2,
      'failedCount': 2,
      'services': [
        {
          'serviceTag': 'youtube',
          'name': 'YouTube',
          'url': 'https://www.youtube.com',
          'success': true,
          'statusText': 'VPN_OK',
          'routeVerified': true,
          'expectedRoute': 'vpn',
          'proxyTimeMs': 74,
        },
        {
          'serviceTag': 'youtube',
          'name': 'YouTube API',
          'url': 'https://youtubei.googleapis.com',
          'success': true,
          'statusText': 'VPN_OK',
          'routeVerified': true,
          'expectedRoute': 'vpn',
          'proxyTimeMs': 88,
        },
        {
          'serviceTag': 'discord',
          'name': 'Discord',
          'url': 'https://discord.com',
          'success': false,
          'statusText': 'FAIL',
          'routeVerified': true,
          'expectedRoute': 'zapret',
          'normalTimeMs': 240,
          'normalError': 'connection reset',
        },
        {
          'serviceTag': 'canva',
          'name': 'Canva',
          'success': false,
          'statusText': 'FAIL',
          'routeVerified': true,
          'expectedRoute': 'vpn',
          'proxyStatus': 403,
          'proxyError': '403 Forbidden',
        },
      ],
    };
  }
}

class _UnconfirmedRouteBridge extends _HealthBridge {
  @override
  Future<List<RouteService>> routes({bool live = false}) async {
    throw StateError('route summary unavailable');
  }
}

class _FlakyRouteBridge extends _HealthBridge {
  bool failLiveRoutes = false;

  @override
  Future<List<RouteService>> routes({bool live = false}) async {
    if (live && failLiveRoutes) {
      throw StateError('live route summary unavailable');
    }
    return super.routes(live: live);
  }
}

class _PendingHealthBridge extends _HealthBridge {
  final Completer<Map<String, dynamic>> pendingCheck = Completer();

  @override
  Future<Map<String, dynamic>> runConnectionCheck() {
    quickChecks++;
    return pendingCheck.future;
  }
}

class _ChangingRouteHealthBridge extends _PendingHealthBridge {
  String outbound = 'NL Amsterdam 1';

  @override
  Future<List<RouteService>> routes({bool live = false}) async => [
    RouteService(
      tag: 'youtube',
      name: 'YouTube',
      method: 'VPN',
      actualOutbound: outbound,
      selectedMethod: 'vpn',
      requiresVpn: true,
      delayMs: 0,
      homeVisible: true,
    ),
  ];
}

class _AndroidHealthBridge extends _HealthBridge {
  @override
  Future<Map<String, dynamic>> runConnectionCheck() async {
    quickChecks++;
    return {
      'success': true,
      'android': true,
      'total': 1,
      'okCount': 1,
      'failedCount': 0,
      'routeVerified': false,
      'checkScope': 'endpoint_reachability',
      'services': [
        {
          'serviceTag': 'youtube',
          'name': 'YouTube',
          'success': true,
          'expectedRoute': 'vpn',
          'latencyMs': 64,
          'statusText': 'ENDPOINT_OK',
          'routeVerified': false,
          'checkScope': 'endpoint_reachability',
        },
      ],
    };
  }
}

class _StaleSessionHealthBridge extends _HealthBridge {
  @override
  Future<Map<String, dynamic>> runConnectionCheck() async {
    quickChecks++;
    return {
      'success': true,
      'sessionValid': false,
      'total': 1,
      'okCount': 1,
      'failedCount': 0,
      'services': [
        {
          'serviceTag': 'youtube',
          'name': 'YouTube',
          'success': true,
          'expectedRoute': 'vpn',
        },
      ],
    };
  }
}

Future<void> _pumpHome(
  WidgetTester tester,
  _HomeBridge bridge, {
  Size size = const Size(1120, 800),
  double scale = 1,
  GlobalKey? capture,
  bool motion = false,
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark().copyWith(
        textTheme: ThemeData.dark().textTheme.apply(fontFamily: 'Inter'),
        colorScheme: ColorScheme.fromSeed(
          seedColor: const Color(0xFF36D399),
          brightness: Brightness.dark,
        ),
      ),
      builder: (context, child) => MediaQuery(
        data: MediaQuery.of(context).copyWith(
          textScaler: TextScaler.linear(scale),
          disableAnimations: !motion,
        ),
        child: child!,
      ),
      home: RepaintBoundary(
        key: capture,
        child: DropoHomePage(bridge: bridge),
      ),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 500));
  await tester.pump();
}

Future<void> _tap(WidgetTester tester, String key) async {
  if (key.startsWith('nav-')) {
    await openSection(tester, key.substring(4));
    return;
  }
  final finder = find.byKey(ValueKey(key));
  if (key.startsWith('nav-') && finder.evaluate().isEmpty) {
    await tester.tap(find.byKey(const ValueKey('toggle-navigation')));
    await tester.pump();
  }
  await tester.ensureVisible(finder);
  await tester.pump(const Duration(milliseconds: 300));
  await tester.tap(finder);
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 500));
}

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    WidgetController.hitTestWarningShouldBeFatal = true;
    // Compact-layout geometry must use the shipped font, not Ahem's square
    // test glyphs, even when screenshots are not being captured.
    await (FontLoader(
      'Inter',
    )..addFont(rootBundle.load('assets/fonts/InterVariable.ttf'))).load();
    await (FontLoader(
      'MaterialIcons',
    )..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'))).load();
    expect(await preloadAtlasPlanetForTesting(), isTrue);
  });

  // These dashboard tests model an existing user's saved VPN disclosure.
  // First-time acceptance, refusal and storage failures are tested separately
  // in vpn_disclosure_test.dart without bypassing the production consent gate.
  setUp(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(const MethodChannel('dropo/core'), (
          call,
        ) async {
          if (call.method == 'getVpnDisclosureConsent') {
            return {
              'accepted': true,
              'version': VpnDisclosureConsentStore.version,
            };
          }
          throw MissingPluginException('Unexpected method: ${call.method}');
        });
  });
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(const MethodChannel('dropo/core'), null);
  });

  for (final connected in [false, true]) {
    testWidgets(
      'Windows window restores the tray mark and follows status changes',
      (tester) async {
        const channel = MethodChannel('dropo/window_icon');
        final messenger =
            TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
        final marks = <String>[];
        messenger.setMockMethodCallHandler(channel, (call) async {
          expect(call.method, 'setState');
          marks.add(call.arguments as String);
          return null;
        });
        addTearDown(() => messenger.setMockMethodCallHandler(channel, null));

        final bridge = _HomeBridge()..connected = true;
        await _pumpHome(tester, bridge);
        await tester.pump(const Duration(seconds: 2));
        expect(marks, ['connected']);
        bridge.error = true;
        await tester.pump(const Duration(seconds: 2));
        bridge.error = false;
        bridge.connected = false;
        await tester.pump(const Duration(seconds: 2));
        expect(marks, ['connected', 'error', 'idle']);
        await tester.pumpWidget(const SizedBox());
      },
      skip: !Platform.isWindows,
    );

    testWidgets(
      'startup globe stays gray and rotates until core reports connected=$connected',
      (tester) async {
        final bridge = _HomeBridge()
          ..startup = Completer<void>()
          ..connected = connected;
        await _pumpHome(tester, bridge, motion: true);
        CustomPainter painter() => tester
            .widget<CustomPaint>(
              find.byKey(const ValueKey('atlas-planet-motion')),
            )
            .foregroundPainter!;
        final phase = atlasPlanetPhaseForTesting(painter());
        expect(atlasPlanetColorForTesting(painter()), const Color(0xFFADADAD));
        await tester.pump(const Duration(milliseconds: 350));
        expect(atlasPlanetPhaseForTesting(painter()), greaterThan(phase));
        expect(atlasPlanetLightsForTesting(painter()), 0);
        expect(atlasPlanetFlightStageForTesting(painter()), 'resting');
        bridge.startup!.complete();
        await tester.pump();
        await tester.pump(const Duration(seconds: 1));
        expect(
          find.byKey(
            ValueKey(connected ? 'planet-connected' : 'planet-disconnected'),
          ),
          findsOneWidget,
        );
        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  }

  testWidgets(
    'mascot takes off before conflict prompt and can retry after cancel',
    (tester) async {
      final bridge = _ConflictingVpnBridge();
      await _pumpHome(tester, bridge, motion: true);
      final button = find.byKey(const ValueKey('home-connect'));
      final dialog = find.text('Работает другой VPN или packet-filter');
      String stage() => atlasPlanetFlightStageForTesting(
        tester
            .widget<CustomPaint>(
              find.byKey(const ValueKey('atlas-planet-motion')),
            )
            .foregroundPainter!,
      );
      await tester.tap(button);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 150));
      expect(stage(), 'launch');
      expect(dialog, findsNothing);
      expect(bridge.toggles, 0);
      await tester.pump(const Duration(milliseconds: 200));
      await tester.pump(const Duration(milliseconds: 300));
      expect(dialog, findsOneWidget);
      expect(stage(), isIn(['launch', 'orbit']));
      await tester.tap(find.text('Отмена'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(stage(), 'resting');
      expect(bridge.toggles, 0);
      await _tap(tester, 'home-connect');
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(find.text('Понятно, включить'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 400));
      expect(bridge.toggles, 1);
      expect(bridge.connected, isTrue);
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  test('traffic capability keeps unavailable counters distinct from zero', () {
    final unavailable = TrafficDataInfo.fromJson({
      'trafficAvailable': false,
      'uploadedStr': '0 B',
      'downloadedStr': '0 B',
      'duration': 321000,
      'durationStr': '5 мин 21 сек',
    });
    expect(unavailable.trafficAvailable, isFalse);
    expect(unavailable.uploadedStr, 'Нет данных');
    expect(unavailable.downloadedStr, 'Нет данных');
    expect(unavailable.duration, 321000);
    expect(unavailable.durationStr, '5 мин 21 сек');
    final desktop = TrafficStatsInfo.fromJson({
      'current': {'uploadedStr': '8 MB', 'downloadedStr': '32 MB'},
    });
    expect(desktop.trafficAvailable, isTrue);
    expect(desktop.current.trafficAvailable, isTrue);
    expect(desktop.current.uploadedStr, '8 MB');
    expect(TrafficStatsInfo.empty.trafficAvailable, isFalse);
  });

  testWidgets(
    'Android statistics preserve duration without fabricated traffic',
    (tester) async {
      debugMobileShellOverride = true;
      addTearDown(() => debugMobileShellOverride = null);
      await _pumpHome(
        tester,
        _UnavailableTrafficBridge(),
        size: const Size(320, 568),
        scale: 2,
      );
      await _tap(tester, 'nav-stats');
      expect(find.text('Счётчики трафика недоступны'), findsOneWidget);
      expect(find.text('0 B'), findsNothing);
      expect(find.text('Нет данных'), findsNWidgets(4));
      expect(find.text('Скорость (последние 30 сек)'), findsNothing);
      expect(find.text('Трафик за сессию'), findsNothing);
      expect(find.text('5 мин 21 сек'), findsOneWidget);
      expect(find.text('10 мин 41 сек'), findsOneWidget);
      expect(find.text('3'), findsOneWidget);
      await tester.ensureVisible(find.text('10 мин 41 сек'));
      await tester.pump(const Duration(seconds: 2));
      expect(find.text('0 B'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  test('health report normalizes Windows and Android result payloads', () {
    final route = RouteService.fromBypassSummaryJson({
      'tag': 'youtube',
      'name': 'YouTube',
      'method': 'VPN',
      'outbound': 'NL Amsterdam 1',
      'selectedMethod': 'vpn',
    });
    final report = ConnectionHealthReport.fromJson({
      'success': false,
      'totalCount': 2,
      'failedCount': 1,
      'services': [
        {
          'serviceTag': 'youtube',
          'name': 'YouTube',
          'url': 'https://youtube.com',
          'success': true,
          'expectedRoute': 'vpn',
          'proxyTimeMs': 91,
          'routeVerified': true,
        },
        {
          'tag': 'discord',
          'name': 'Discord',
          'target': 'https://discord.com',
          'success': false,
          'methodTag': 'zapret',
          'latencyMs': 204,
          'error': 'timeout',
          'routeVerified': false,
        },
      ],
    });

    expect(route.actualOutbound, 'NL Amsterdam 1');
    expect(report.total, 2);
    expect(report.okCount, 1);
    expect(report.failedCount, 1);
    expect(report.results.first.serviceTag, 'youtube');
    expect(report.results.first.latencyMs, 91);
    expect(report.results.first.routeVerified, isTrue);
    expect(report.results.last.serviceTag, 'discord');
    expect(report.results.last.target, 'https://discord.com');
    expect(report.results.last.expectedRoute, 'zapret');
    expect(report.results.last.latencyMs, 204);
    expect(report.results.last.error, 'timeout');
    expect(report.results.last.routeVerified, isFalse);
    expect(report.routesVerified, isFalse);
    expect(report.sessionValid, isTrue);
    expect(
      ConnectionHealthReport.fromJson({'success': true, 'sessionValid': false})
          .sessionValid,
      isFalse,
    );

    final ruRoute = ConnectionHealthResult.fromJson({
      'name': 'Yandex',
      'success': false,
      'expectedRoute': 'ru-route',
      'normalTimeMs': 9,
      'proxyTimeMs': 81,
      'normalError': 'wrong transport error',
      'proxyError': 'RU route unavailable',
    });
    expect(ruRoute.latencyMs, 81);
    expect(ruRoute.error, 'RU route unavailable');
  });

  test('health results retain the Android HTTP status and prefer the Windows scoped status', () {
    final android = ConnectionHealthResult.fromJson({
      'serviceTag': 'canva',
      'expectedRoute': 'vpn',
      'success': false,
      'status': 403,
    });
    expect(android.httpStatus, 403);
    expect(android.success, isFalse);
    expect(android.routeVerified, isFalse);
    final windows = ConnectionHealthResult.fromJson({
      'expectedRoute': 'vpn',
      'proxyStatus': 503,
      'status': 200,
    });
    expect(windows.httpStatus, 503);
  });

  test('live route payload never falls back to catalog data', () {
    expect(
      () => routeServicesFromPayload({
        'success': false,
        'error': 'Clash API unavailable',
      }, live: true),
      throwsStateError,
    );
    expect(
      () => routeServicesFromPayload({'success': true}, live: true),
      throwsStateError,
    );
    expect(
      routeServicesFromPayload({'success': true}, live: false),
      same(fallbackRoutes),
    );
  });

  testWidgets(
    'home omits source details and connects without a source selection',
    (tester) async {
      final bridge = _HomeBridge();
      await bridge.saveSubscription('https://example.test/private-token');
      await _pumpHome(tester, bridge);
      expect(find.byKey(const ValueKey('planet-disconnected')), findsOneWidget);
      expect(find.textContaining('первый по приоритету'), findsNothing);
      expect(find.textContaining('используется сейчас'), findsNothing);
      expect(find.textContaining('private-token'), findsNothing);
      expect(find.text('Стратегии обхода'), findsNothing);
      expect(find.text('Рабочие сети не добавлены'), findsNothing);
      await _tap(tester, 'home-connect');
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
      expect(bridge.toggles, 1);
      expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
      expect(find.byType(Tooltip), findsNothing);
      await _tap(tester, 'nav-logs');
      expect(
        find.text(
          Platform.isWindows ? 'Получить файл логов' : 'Копировать всё',
        ),
        findsOneWidget,
      );
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'Windows exports logs and offers to send only a prepared report',
    (tester) async {
      await _pumpHome(tester, _SupportFilesBridge());
      await _tap(tester, 'nav-logs');
      final send = find.text('Отправить разработчикам');
      expect(send, findsNothing);
      final export = find.text('Получить файл логов');
      await tester.ensureVisible(export);
      await tester.tap(export);
      await tester.pumpAndSettle();
      expect(find.text('actions.txt'), findsOneWidget);
      expect(send, findsNothing);
      final report = find.text('Проверить сеть и собрать ZIP');
      await tester.ensureVisible(report);
      await tester.tap(report);
      await tester.pumpAndSettle();
      expect(find.textContaining('report.zip'), findsOneWidget);
      expect(send, findsOneWidget);
    },
    skip: !Platform.isWindows,
  );

  testWidgets(
    'diagnostics separates active routes from explicit route health',
    (tester) async {
      final bridge = _HealthBridge()..connected = true;
      await _pumpHome(tester, bridge, size: const Size(700, 500));

      await _tap(tester, 'nav-logs');
      expect(find.text('Проверяемое подключение'), findsOneWidget);
      expect(find.text('Фактические маршруты ядра'), findsOneWidget);
      expect(find.text('Узел: NL Amsterdam 1'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('diagnostics-route-youtube')),
        findsOneWidget,
      );
      expect(find.text('82 мс'), findsNothing);

      final check = find.byKey(const ValueKey('diagnostics-run-check'));
      await tester.ensureVisible(check);
      await tester.tap(check);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      expect(bridge.quickChecks, 1);
      expect(
        find.textContaining('Некоторые маршруты не ответили'),
        findsOneWidget,
      );
      expect(find.textContaining('2 из 4 проверок успешны'), findsOneWidget);
      expect(
        find.byKey(const ValueKey('diagnostics-health-youtube')),
        findsOneWidget,
      );
      expect(
        find.byKey(const ValueKey('diagnostics-health-discord')),
        findsOneWidget,
      );
      expect(find.textContaining('Нет ответа через: обход'), findsOneWidget);
      expect(find.text('connection reset'), findsOneWidget);
      final canva = find.byKey(const ValueKey('diagnostics-health-canva'));
      expect(
        find.descendant(
          of: canva,
          matching: find.textContaining('Сайт отклонил тестовый запрос'),
        ),
        findsOneWidget,
      );
      expect(find.text('403 Forbidden'), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('diagnostics never presents fallback routes as live facts', (
    tester,
  ) async {
    final bridge = _UnconfirmedRouteBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));

    await _tap(tester, 'nav-logs');
    expect(
      find.textContaining('Ядро ещё не подтвердило активные маршруты'),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('diagnostics-route-youtube')),
      findsNothing,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('all-traffic diagnostics waits for a live core summary', (
    tester,
  ) async {
    final bridge = _UnconfirmedRouteBridge()..connected = true;
    await bridge.setRoutingMode('all_traffic');
    await _pumpHome(tester, bridge, size: const Size(700, 500));

    await _tap(tester, 'nav-logs');
    expect(
      find.textContaining('Актуальные маршруты ядра пока не подтверждены'),
      findsOneWidget,
    );
    expect(find.byKey(const ValueKey('diagnostics-route-all')), findsNothing);
    expect(
      find.textContaining('Весь публичный трафик направлен через VPN'),
      findsNothing,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('a failed refresh revokes an earlier live route confirmation', (
    tester,
  ) async {
    final bridge = _FlakyRouteBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'nav-logs');
    expect(
      find.byKey(const ValueKey('diagnostics-route-youtube')),
      findsOneWidget,
    );

    bridge.failLiveRoutes = true;
    await tester.pump(const Duration(seconds: 2));
    await tester.pump();

    expect(
      find.textContaining('Ядро ещё не подтвердило активные маршруты'),
      findsOneWidget,
    );
    expect(
      find.byKey(const ValueKey('diagnostics-route-youtube')),
      findsNothing,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('loss of core status revokes live diagnostics', (tester) async {
    final bridge = _HealthBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'nav-logs');
    expect(
      find.byKey(const ValueKey('diagnostics-route-youtube')),
      findsOneWidget,
    );

    bridge.failStatus = true;
    for (var index = 0; index < 4; index++) {
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
    }

    expect(
      find.byKey(const ValueKey('diagnostics-route-youtube')),
      findsNothing,
    );
    expect(find.text('Отключено'), findsWidgets);
    expect(find.textContaining('Нет активной сессии'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('diagnostics discards a check completed after disconnect', (
    tester,
  ) async {
    final bridge = _PendingHealthBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'nav-logs');

    final check = find.byKey(const ValueKey('diagnostics-run-check'));
    await tester.tap(check);
    await tester.pump();
    expect(find.text('Проверяем...'), findsOneWidget);

    bridge.connected = false;
    await tester.pump(const Duration(seconds: 2));
    await tester.pump();
    bridge.pendingCheck.complete({
      'success': true,
      'total': 1,
      'okCount': 1,
      'failedCount': 0,
      'services': [
        {
          'serviceTag': 'youtube',
          'name': 'YouTube',
          'success': true,
          'expectedRoute': 'vpn',
        },
      ],
    });
    await tester.pump();

    expect(find.text('Проверяем...'), findsNothing);
    expect(find.textContaining('Проверка маршрутов пройдена'), findsNothing);
    expect(find.text('Отключено'), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('diagnostics discards a check after the active node changes', (
    tester,
  ) async {
    final bridge = _ChangingRouteHealthBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'nav-logs');
    await tester.tap(find.byKey(const ValueKey('diagnostics-run-check')));
    await tester.pump();
    expect(find.text('Проверяем...'), findsOneWidget);

    bridge.outbound = 'DE Frankfurt 2';
    await tester.pump(const Duration(seconds: 2));
    await tester.pump();
    bridge.pendingCheck.complete({
      'success': true,
      'total': 1,
      'okCount': 1,
      'failedCount': 0,
      'services': [
        {
          'serviceTag': 'youtube',
          'name': 'YouTube',
          'success': true,
          'expectedRoute': 'vpn',
        },
      ],
    });
    await tester.pump();

    expect(find.textContaining('Проверка маршрутов пройдена'), findsNothing);
    expect(find.text('Проверяем...'), findsNothing);
    expect(find.text('Узел: DE Frankfurt 2'), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('diagnostics rejects a result from an older VPN session', (
    tester,
  ) async {
    final bridge = _StaleSessionHealthBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'nav-logs');
    await tester.tap(find.byKey(const ValueKey('diagnostics-run-check')));
    await tester.pump();

    expect(
      find.textContaining('Подключение изменилось во время проверки'),
      findsOneWidget,
    );
    expect(find.textContaining('Проверка маршрутов пройдена'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Android diagnostics does not claim that HTTP proved VPN use', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    addTearDown(() => debugMobileShellOverride = null);
    final bridge = _AndroidHealthBridge()..connected = true;
    await _pumpHome(tester, bridge, size: const Size(390, 844));
    await _tap(tester, 'nav-logs');

    expect(find.text('Проверка адресов'), findsOneWidget);
    expect(
      find.textContaining('Транспорт этой HTTP-проверкой не подтверждается'),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const ValueKey('diagnostics-run-check')));
    await tester.pump();

    expect(find.textContaining('Адреса ответили'), findsOneWidget);
    expect(
      find.textContaining('путь этой проверкой не подтверждён'),
      findsOneWidget,
    );
    expect(find.textContaining('Проверка маршрутов пройдена'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('source editor remains reachable from the new home', (
    tester,
  ) async {
    await _pumpHome(tester, _HomeBridge());
    await _tap(tester, 'nav-sources');
    expect(find.byType(VpnSourcesDialog), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'first Android subscription refreshes home and unlocks connection',
    (tester) async {
      debugMobileShellOverride = true;
      addTearDown(() => debugMobileShellOverride = null);
      final bridge = _OnboardingBridge();
      await _pumpHome(tester, bridge, size: const Size(390, 844));

      final initialConnect = tester.widget<FilledButton>(
        find.byKey(const ValueKey('home-connect')),
      );
      expect(initialConnect.onPressed, isNotNull);
      await _tap(tester, 'home-connect');
      expect(bridge.toggles, 0);
      expect(find.byKey(const ValueKey('full-vpn-onboarding')), findsOneWidget);
      await _tap(tester, 'onboarding-own-source');
      await _tap(tester, 'add-personal-vpn');
      expect(find.byKey(const ValueKey('personal-vpn-uri')), findsOneWidget);
      await tester.enterText(
        find.byKey(const ValueKey('personal-vpn-uri')),
        'https://example.test/subscription',
      );
      await _tap(tester, 'submit-personal-vpn');
      expect(
        find.text('3 сервера добавлено. Можно подключаться.'),
        findsNothing,
      );
      expect(bridge.personalTests, 1);
      expect(bridge.personalAdds, 1);

      await _tap(tester, 'onboarding-ready-connect');
      expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
      expect(find.text('Нидерланды · 1'), findsNothing);
      final readyConnect = tester.widget<FilledButton>(
        find.byKey(const ValueKey('home-connect')),
      );
      expect(readyConnect.onPressed, isNotNull);

      await _tap(tester, 'home-connect');
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
      expect(bridge.toggles, 1);
      expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
      expect(find.textContaining('используется сейчас'), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('startup core error retains an actionable explanation', (
    tester,
  ) async {
    await _pumpHome(tester, _HomeBridge()..error = true);
    expect(find.text('Не удалось подключиться к серверу'), findsNothing);
    await _tap(tester, 'expand-notice');
    final details = find.descendant(
      of: find.byType(Dialog),
      matching: find.byKey(const ValueKey('connection-error-details')),
    );
    await tester.ensureVisible(details);
    await tester.tap(details);
    await tester.pumpAndSettle();
    expect(find.text('Не удалось подключиться к серверу'), findsOneWidget);
    expect(find.text('Подключено'), findsNothing);
    expect(find.byKey(const ValueKey('nav-settings')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'missing active source never presents the first subscription as live',
    (tester) async {
      await _pumpHome(
        tester,
        _HomeBridge()
          ..connected = true
          ..activeSource = '',
      );
      expect(find.text('VPN-источник не подтверждён'), findsNothing);
      expect(find.textContaining('используется сейчас'), findsNothing);
      expect(find.text('Моя подписка'), findsNothing);
    },
  );

  testWidgets(
    'source fetch timeout is optional and does not hold the ready gate',
    (tester) async {
      final bridge = _HomeBridge()
        ..pendingSources = Completer<List<VpnSourceInfo>>();
      await _pumpHome(tester, bridge);
      expect(
        tester
            .widget<FilledButton>(find.byKey(const ValueKey('home-connect')))
            .onPressed,
        isNotNull,
      );
      expect(find.byKey(const ValueKey('planet-disconnected')), findsOneWidget);
      await tester.pump(const Duration(seconds: 4));
      await tester.pump();
      expect(find.text('Источник не подтверждён'), findsNothing);
      expect(find.text('Нет связи с ядром'), findsNothing);
      bridge.pendingSources!.complete([]);
      await tester.pump();
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'verified VPN recovers without a red frame and announces a committed switch once',
    (tester) async {
      final bridge = _HomeBridge()
        ..connected = true
        ..verification = 'ok';
      await _pumpHome(tester, bridge);
      Future<void> refresh() async {
        await tester.pump(const Duration(seconds: 2));
        await tester.pump();
      }

      bridge.verification = 'recovering';
      await refresh();
      expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
      expect(find.byKey(const ValueKey('planet-error')), findsNothing);
      expect(find.byKey(const ValueKey('route-switch')), findsNothing);
      bridge.verification = 'ok';
      bridge.switchId = 1;
      await refresh();
      expect(find.byKey(const ValueKey('route-switch')), findsOneWidget);
      expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
      await tester.pump(const Duration(seconds: 7));
      await refresh();
      expect(find.byKey(const ValueKey('route-switch')), findsNothing);
      bridge.verification = 'failed';
      await refresh();
      expect(find.byKey(const ValueKey('planet-error')), findsOneWidget);
    },
  );

  testWidgets('offline state suppresses stale active source and offers retry', (
    tester,
  ) async {
    final bridge = _HomeBridge()..connected = true;
    await _pumpHome(tester, bridge);
    expect(find.textContaining('используется сейчас'), findsNothing);
    bridge.failStatus = true;
    for (var i = 0; i < 4; i++) {
      await tester.pump(const Duration(seconds: 2));
      await tester.pump();
    }
    expect(find.byKey(const ValueKey('planet-error')), findsNothing);
    expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
    expect(find.textContaining('используется сейчас'), findsNothing);
    expect(find.byKey(const ValueKey('home-retry-core')), findsOneWidget);
    bridge.failStatus = false;
    await tester.ensureVisible(find.byKey(const ValueKey('home-retry-core')));
    await _tap(tester, 'home-retry-core');
    expect(find.byKey(const ValueKey('planet-connected')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets('public source details stay off the home before and after stop', (
    tester,
  ) async {
    final bridge = _HomeBridge()
      ..connected = true
      ..activeSource = 'public';
    await _pumpHome(tester, bridge);
    expect(
      find.text('Бесплатный публичный источник · скорость зависит от нагрузки'),
      findsNothing,
    );
    bridge.connected = false;
    await tester.pump(const Duration(seconds: 2));
    await tester.pump();
    expect(
      find.text('Бесплатный публичный источник · скорость зависит от нагрузки'),
      findsNothing,
    );
    expect(find.textContaining('используется сейчас'), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('keyboard can activate the connection button', (tester) async {
    final bridge = _HomeBridge();
    await _pumpHome(tester, bridge);
    var focused = false;
    for (var i = 0; i < 25; i++) {
      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pump();
      final context = FocusManager.instance.primaryFocus?.context;
      if (context != null &&
          context.findAncestorWidgetOfExactType<FilledButton>()?.key ==
              const ValueKey('home-connect')) {
        focused = true;
        break;
      }
    }
    expect(focused, isTrue);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));
    expect(bridge.toggles, 1);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Atlas retains advanced navigation in Settings', (tester) async {
    await _pumpHome(tester, _HomeBridge());
    await _tap(tester, 'nav-settings');
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text('Профили'), findsNothing);
    expect(find.text('Дополнительно'), findsOneWidget);
    await _tap(tester, 'nav-advanced');
    expect(find.text('Профили'), findsOneWidget);
    expect(find.byKey(const ValueKey('link-work')), findsOneWidget);
    await _tap(tester, 'nav-help');
    expect(find.text('Статистика'), findsOneWidget);
    expect(find.text('Выход'), findsNothing);
    expect(find.text('О приложении'), findsOneWidget);
    await _tap(tester, 'nav-home');
    expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'Automatic routing defaults to Windows offline protection and respects the switch',
    (tester) async {
      final bridge = _ProtectedSettingsBridge();
      await bridge.setRoutingMode('all_traffic');
      await _pumpHome(tester, bridge, size: const Size(760, 560));
      await openSection(tester, 'settings');
      await _tap(tester, 'link-manual-routing');
      await _tap(tester, 'routing-tab-protected');

      const key = 'protect-vpn-only-when-off';
      final control = find.byKey(const ValueKey(key));
      expect(tester.widget<SwitchListTile>(control).value, isTrue);
      await _tap(tester, key);
      expect(bridge.enabled, isFalse);
      expect(tester.widget<SwitchListTile>(control).value, isFalse);
      await _tap(tester, key);
      expect(bridge.enabled, isTrue);
      expect(tester.widget<SwitchListTile>(control).value, isTrue);
    },
    variant: TargetPlatformVariant.only(TargetPlatform.windows),
  );

  for (final mobile in [false, true]) {
    for (final scale in [1.0, 1.5, 2.0]) {
      testWidgets(
        'home layout ${mobile ? 'mobile' : 'desktop'} at $scale text scale',
        (tester) async {
          debugMobileShellOverride = mobile;
          addTearDown(() => debugMobileShellOverride = null);
          await _pumpHome(
            tester,
            _HomeBridge(),
            size: mobile ? const Size(390, 844) : const Size(960, 640),
            scale: scale,
          );
          expect(tester.takeException(), isNull);
          await _tap(tester, 'nav-service-settings');
          await _tap(tester, 'routing-tab-protected');
          await _tap(tester, 'routing-tab-apps');
          expect(tester.takeException(), isNull);
          await _tap(tester, 'add-local-app');
          expect(find.text('Добавить приложение'), findsWidgets);
          expect(tester.takeException(), isNull);
        },
      );
    }
  }

  testWidgets('render isolated home states when explicitly requested', (
    tester,
  ) async {
    if (!const bool.fromEnvironment('DROPO_UI_CAPTURE')) return;
    for (final state in [
      'connected',
      'disconnected',
      'error',
      'public',
      'compact',
      'large-text',
      'all-vpn',
      'zapret',
    ]) {
      final bridge = _HomeBridge()
        ..connected = state != 'disconnected' && state != 'error'
        ..error = state == 'error'
        ..activeSource = state == 'public' ? 'public' : 'personal';
      if (state == 'all-vpn') await bridge.setRoutingMode('all_traffic');
      if (state == 'zapret') {
        await bridge.setFreeAccessServiceMethod('youtube', 'zapret');
      }
      final key = GlobalKey();
      await _pumpHome(
        tester,
        bridge,
        capture: key,
        size: state == 'compact' || state == 'large-text'
            ? const Size(960, 640)
            : const Size(1484, 1016),
        scale: state == 'large-text' ? 2 : 1,
      );
      await tester.runAsync(() async {
        await precacheImage(
          const AssetImage('assets/atlas-earth.png'),
          key.currentContext!,
        );
      });
      await tester.pump(const Duration(milliseconds: 500));
      expect(tester.takeException(), isNull);
      await tester.runAsync(() async {
        final boundary =
            key.currentContext!.findRenderObject()! as RenderRepaintBoundary;
        final image = await boundary.toImage(pixelRatio: 1);
        final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
        await Directory('build/ui-review').create(recursive: true);
        await File('build/ui-review/home-$state.png')
            .writeAsBytes(bytes!.buffer.asUint8List());
        image.dispose();
      });
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    }
  });

  for (final size in [
    const Size(700, 500),
    const Size(684, 461),
    const Size(390, 844),
    const Size(320, 568),
  ]) {
    for (final scale in [1.0, 2.0]) {
      testWidgets(
        'compact shell ${size.width}x${size.height} at $scale remains usable',
        (tester) async {
          await _pumpHome(
            tester,
            _HomeBridge()..connected = true,
            size: size,
            scale: scale,
          );
          final connect = find.byKey(const ValueKey('home-connect'));
          if (scale == 1) {
            expect(
              tester.getRect(connect).bottom,
              lessThanOrEqualTo(size.height),
              reason: 'Primary action must be in the first viewport',
            );
          }
          expect(find.byKey(const ValueKey('toggle-navigation')), findsNothing);
          expect(find.byKey(const ValueKey('navigation-rail')), findsOneWidget);
          expect(find.byKey(const ValueKey('nav-services')), findsNothing);
          await _tap(tester, 'nav-settings');
          expect(
            find.byKey(const ValueKey('link-service-settings')),
            findsNothing,
          );
          expect(find.byKey(const ValueKey('navigation-drawer')), findsNothing);
          await _tap(tester, 'nav-home');
          await _tap(tester, 'routing-mode-toggle');
          expect(tester.takeException(), isNull);
          await tester.pumpWidget(const SizedBox.shrink());
        },
      );
    }
  }

  testWidgets(
    '700x500 keeps planet, modes and service entry on screen without dropdowns',
    (tester) async {
      await _pumpHome(
        tester,
        _HomeBridge()..connected = true,
        size: const Size(700, 500),
      );
      for (final key in [
        'atlas-planet',
        'home-connect',
        'routing-mode-toggle',
        'routing-tab-apps',
      ]) {
        final rect = tester.getRect(find.byKey(ValueKey(key)));
        expect(rect.top, greaterThanOrEqualTo(0));
        expect(
          rect.bottom,
          lessThanOrEqualTo(500),
          reason: '$key must fit the compact first viewport',
        );
        expect(rect.right, lessThanOrEqualTo(700));
      }
      expect(find.byType(DropdownButton<String>), findsNothing);
      expect(find.byKey(const ValueKey('toggle-navigation')), findsNothing);
    },
  );

  testWidgets(
    'mouse hover does not interrupt the screen; click and outside tap work',
    (tester) async {
      await _pumpHome(tester, _HomeBridge(), size: const Size(700, 500));
      final mouse = await tester.createGesture(
        kind: ui.PointerDeviceKind.mouse,
      );
      await mouse.addPointer(location: const Offset(600, 480));
      await mouse.moveTo(const Offset(26, 100));
      await tester.pump(const Duration(milliseconds: 220));
      expect(find.byKey(const ValueKey('navigation-drawer')), findsNothing);
      await mouse.moveTo(const Offset(600, 480));
      await tester.pump(const Duration(milliseconds: 220));
      expect(find.byKey(const ValueKey('navigation-drawer')), findsNothing);
      await _tap(tester, 'nav-help');
      await tester.tapAt(const Offset(600, 480));
      await tester.pump();
      expect(find.byKey(const ValueKey('navigation-drawer')), findsNothing);
      await mouse.removePointer();
      await tester.pumpWidget(const SizedBox.shrink());
    },
  );

  for (final size in [const Size(700, 500), const Size(390, 844)]) {
    for (final scale in [1.0, 2.0]) {
      testWidgets(
        'Windows centres both actions and the globe disconnects at $size / $scale',
        (tester) async {
          final bridge = _HomeBridge();
          await bridge.saveSubscription('https://example.test/subscription');
          await _pumpHome(tester, bridge, size: size, scale: scale);
          void expectActionPlacement() {
            final planet = tester.getRect(
              find.byKey(const ValueKey('atlas-planet')),
            );
            final action = tester.getRect(
              find.byKey(const ValueKey('home-connect')),
            );
            final button = tester.widget<FilledButton>(
              find.byKey(const ValueKey('home-connect')),
            );
            expect(button.style!.shape!.resolve({}), isA<CircleBorder>());
            expect(action.width, closeTo(action.height, .1));
            final caption = find.text(
              bridge.connected ? 'Отключить' : 'Подключиться',
            );
            expect(
              tester.getRect(caption).center.dy,
              greaterThan(action.bottom),
            );
            expect(action.center.dx, closeTo(planet.center.dx, 0.1));
            expect(action.center.dy, closeTo(planet.center.dy, 0.1));
            expect(action.height, greaterThanOrEqualTo(48));
            expect(action.left, greaterThanOrEqualTo(planet.left));
            expect(action.right, lessThanOrEqualTo(planet.right));
            expect(action.bottom, lessThanOrEqualTo(planet.bottom));
            expect(find.text('Отключено'), findsNothing);
            final semantics = tester.widget<Semantics>(
              find.byKey(const ValueKey('home-connection-state')),
            );
            expect(semantics.properties.liveRegion, isTrue);
            expect(
              semantics.properties.label,
              bridge.connected ? 'Подключено' : 'Отключено',
            );
            expect(tester.takeException(), isNull);
          }

          expectActionPlacement();
          expect(find.text('Подключиться'), findsOneWidget);
          await _tap(tester, 'home-connect');
          await tester.pump(const Duration(seconds: 2));
          await tester.pump();
          expect(bridge.toggles, 1);
          expect(
            find.byKey(const ValueKey('planet-connected')),
            findsOneWidget,
          );
          expect(find.text('Отключить'), findsOneWidget);
          expectActionPlacement();
          final globeFinder = find.byKey(const ValueKey('atlas-planet'));
          await tester.ensureVisible(globeFinder);
          await tester.pump();
          final globe = tester.getRect(globeFinder);
          await tester.tapAt(globe.center + Offset(0, globe.height * .24));
          await tester.pump();
          await tester.pump(const Duration(seconds: 2));
          await tester.pump();
          expect(bridge.toggles, 2);
          expect(
            find.byKey(const ValueKey('planet-disconnected')),
            findsOneWidget,
          );
          expectActionPlacement();
        },
      );
    }
  }

  testWidgets('planet action cannot submit a second connection while busy', (
    tester,
  ) async {
    final bridge = _HomeBridge()..pendingConnection = Completer<void>();
    await bridge.saveSubscription('https://example.test/subscription');
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'home-connect');
    final action = find.byKey(const ValueKey('home-connect'));
    expect(bridge.toggles, 1);
    expect(tester.widget<FilledButton>(action).onPressed, isNull);
    expect(
      find.descendant(of: action, matching: find.text('Проверяем соединение…')),
      findsOneWidget,
    );
    await tester.tap(action);
    await tester.pump();
    expect(bridge.toggles, 1);
    bridge.pendingConnection!.complete();
    await tester.pump(const Duration(seconds: 2));
    await tester.pump();
    expect(tester.widget<FilledButton>(action).onPressed, isNotNull);
    expect(find.text('Отключить'), findsOneWidget);
  });

  testWidgets(
    'compact service row has a touch target and locks ChatGPT to VPN',
    (tester) async {
      final bridge = _HomeBridge();
      await bridge.saveSubscription('https://example.test/subscription');
      await _pumpHome(tester, bridge, size: const Size(700, 500));
      await openSection(tester, 'services');
      final row = find.byKey(const ValueKey('home-service-row-youtube'));
      expect(tester.getSize(row).height, greaterThanOrEqualTo(48));
      await _tap(tester, 'services-all');
      for (final tag in ['openai', 'claude', 'ai-other']) {
        expect(find.byKey(ValueKey('home-service-row-$tag')), findsNothing);
      }
      expect(bridge.policyWrites, 0);
      await _tap(tester, 'routing-tab-protected');
      expect(find.byKey(const ValueKey('service-search')), findsNothing);
      await _tap(tester, 'routing-tab-apps');
      await tester.enterText(
        find.byKey(const ValueKey('service-search')),
        'twitch',
      );
      await tester.pump();
      await _tap(tester, 'home-service-row-twitch');
      expect(find.byKey(const ValueKey('pin-service-twitch')), findsOneWidget);
      await openSection(tester, 'settings');
      await _tap(tester, 'link-manual-routing');
      await _tap(tester, 'routing-tab-protected');
      for (final tag in ['openai', 'claude', 'ai-other']) {
        expect(find.byKey(ValueKey('vpn-only-$tag')), findsOneWidget);
      }
      expect(find.byKey(const ValueKey('vpn-only-youtube')), findsNothing);
      expect(tester.takeException(), isNull);
    },
  );

  for (final mobile in [false, true]) {
    testWidgets(
      'route choices match the ${mobile ? 'Android' : 'Windows'} API contract',
      (tester) async {
        debugMobileShellOverride = mobile;
        addTearDown(() => debugMobileShellOverride = null);
        final bridge = _PolicyContractBridge(mobile);
        await _pumpHome(tester, bridge, size: const Size(700, 500));
        await openHomeService(tester, 'youtube');
        for (final policy
            in mobile
                ? ['auto', 'direct', 'vpn']
                : ['direct', 'vpn', 'zapret']) {
          expect(
            find.byKey(ValueKey('service-route-youtube-$policy')),
            findsOneWidget,
          );
        }
        expect(
          find.byKey(const ValueKey('service-route-youtube-auto')),
          findsOneWidget,
        );
        expect(
          find.byKey(const ValueKey('service-route-youtube-zapret')),
          mobile ? findsNothing : findsOneWidget,
        );
        expect(
          bridge.policyWrites,
          0,
          reason: 'Navigation never rewrites saved routes',
        );
        await _tap(tester, 'service-route-youtube-vpn');
        expect(bridge.policyWrites, 1);
        expect(
          find.byKey(const ValueKey('service-route-youtube-vpn')),
          findsOneWidget,
        );
        await _tap(tester, 'nav-home');
        await openHomeService(tester, 'youtube');
        expect(
          find.byKey(const ValueKey('service-route-youtube-vpn')),
          findsOneWidget,
        );
        expect(bridge.policyWrites, 1);
      },
    );
  }

  for (final mode in ['all_traffic', 'blocked_only']) {
    testWidgets('Android $mode connects without promoting cloning', (
      tester,
    ) async {
      debugMobileShellOverride = true;
      debugAndroidPlatformOverride = true;
      addTearDown(() {
        debugMobileShellOverride = null;
        debugAndroidPlatformOverride = null;
      });
      final bridge = _SpaceBridge();
      await bridge.saveSubscription('https://example.test/subscription');
      await bridge.saveAppConfig(
        AppConfig.defaults.copyWith(routingMode: mode),
      );
      await _pumpHome(tester, bridge, size: const Size(390, 844));
      expect(bridge.compatibilityReads, 0);
      expect(bridge.spaceCreates, 0);

      for (final connected in [true, false, true]) {
        await _tap(tester, 'home-connect');
        await tester.pump(const Duration(seconds: 9));
        await tester.pump();
        expect(bridge.connected, connected);
        expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
        expect(find.text('Совместимость приложений'), findsNothing);
        expect(find.text('В Dropo Space'), findsNothing);
        expect(find.text('Используйте клон приложения'), findsNothing);
        expect(find.byKey(const ValueKey('dropo-space-section')), findsNothing);
        expect(bridge.compatibilityReads, 0);
        expect(bridge.promptWrites, 0);
        expect(bridge.spaceCreates, 0);
        expect(bridge.helpSearches, 0);
        expect(bridge.policyWrites, 0);
        expect((await bridge.appConfig())['routingMode'], mode);
        expect(tester.takeException(), isNull);
      }
      expect(bridge.toggles, 3);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  }

  testWidgets('Android Space is available only after manual navigation', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    debugAndroidPlatformOverride = true;
    addTearDown(() {
      debugMobileShellOverride = null;
      debugAndroidPlatformOverride = null;
    });
    final bridge = _SpaceBridge()..connected = true;
    await bridge.saveSubscription('https://example.test/subscription');
    await _pumpHome(tester, bridge, size: const Size(390, 844));
    expect(bridge.compatibilityReads, 0);
    await _tap(tester, 'nav-dropo_space');
    expect(find.byKey(const ValueKey('dropo-space-section')), findsOneWidget);
    expect(find.text('Проверить совместимость'), findsOneWidget);
    expect(
      find.textContaining('не отправляется автоматически на сервер'),
      findsOneWidget,
    );
    expect(find.text('Создать Dropo Space'), findsNothing);
    expect(bridge.compatibilityReads, 0);
    await _tap(tester, 'android-compatibility-check');
    expect(find.text('Создать Dropo Space'), findsOneWidget);
    expect(find.text('MAX'), findsOneWidget);
    expect(bridge.compatibilityReads, 1);
    expect(bridge.spaceCreates, 0);
    expect(bridge.promptWrites, 0);
    expect(bridge.connected, isTrue);
    expect(bridge.toggles, 0);
    expect(bridge.policyWrites, 0);

    final create = find.text('Создать Dropo Space');
    await tester.ensureVisible(create);
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(create);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 500));
    expect(bridge.spaceCreates, 1);
    expect(find.text('Завершите мастер Android'), findsOneWidget);
    expect(bridge.promptWrites, 0);
    expect(bridge.connected, isTrue);
    expect(bridge.toggles, 0);
    expect(bridge.policyWrites, 0);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets('Android manual clone help remains available without Space', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    debugAndroidPlatformOverride = true;
    addTearDown(() {
      debugMobileShellOverride = null;
      debugAndroidPlatformOverride = null;
    });
    final bridge = _SpaceBridge(canCreate: false);
    await _pumpHome(tester, bridge, size: const Size(390, 844));
    expect(bridge.compatibilityReads, 0);
    await _tap(tester, 'nav-dropo_space');
    expect(bridge.compatibilityReads, 0);
    await _tap(tester, 'android-compatibility-check');
    expect(find.text('Dropo Space недоступен'), findsOneWidget);
    expect(find.text('Создать Dropo Space'), findsNothing);
    expect(bridge.compatibilityReads, 1);
    expect(bridge.helpSearches, 0);
    final help = find.text('Искать инструкцию');
    await tester.ensureVisible(help);
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(help);
    await tester.pump();
    expect(bridge.helpSearches, 1);
    expect(bridge.spaceCreates, 0);
    expect(bridge.promptWrites, 0);
    expect(bridge.toggles, 0);
    expect(bridge.policyWrites, 0);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
  });

  testWidgets(
    'Android Space stays private when the user leaves without checking',
    (tester) async {
      debugMobileShellOverride = true;
      debugAndroidPlatformOverride = true;
      addTearDown(() {
        debugMobileShellOverride = null;
        debugAndroidPlatformOverride = null;
      });
      final bridge = _SpaceBridge();
      await _pumpHome(tester, bridge, size: const Size(390, 844));
      await _tap(tester, 'nav-dropo_space');
      await tester.pump(const Duration(seconds: 10));
      expect(find.text('Проверить совместимость'), findsOneWidget);
      expect(bridge.compatibilityReads, 0);
      expect(bridge.spaceCreates, 0);
      await _tap(tester, 'nav-home');
      await _tap(tester, 'nav-dropo_space');
      expect(bridge.compatibilityReads, 0);
      expect(bridge.promptWrites, 0);
      expect(bridge.helpSearches, 0);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  testWidgets(
    'Android Space coalesces repeated explicit compatibility checks',
    (tester) async {
      debugMobileShellOverride = true;
      debugAndroidPlatformOverride = true;
      addTearDown(() {
        debugMobileShellOverride = null;
        debugAndroidPlatformOverride = null;
      });
      final pending = Completer<AndroidCompatibilityInfo>();
      final bridge = _SpaceBridge()..pendingCompatibility = pending;
      await _pumpHome(tester, bridge, size: const Size(390, 844));
      await _tap(tester, 'nav-dropo_space');
      final check = find.byKey(const ValueKey('android-compatibility-check'));
      await tester.ensureVisible(check);
      final callback = tester.widget<FilledButton>(check).onPressed!;
      callback();
      callback();
      await tester.pump();
      expect(bridge.compatibilityReads, 1);
      expect(tester.widget<FilledButton>(check).onPressed, isNull);
      expect(find.text('Проверяем совместимость…'), findsOneWidget);
      pending.complete(bridge.compatibilityInfo);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.text('MAX'), findsOneWidget);
      expect(bridge.compatibilityReads, 1);
      expect(bridge.spaceCreates, 0);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  testWidgets(
    'Android Space timed-out check can retry and ignores late result',
    (tester) async {
      debugMobileShellOverride = true;
      debugAndroidPlatformOverride = true;
      addTearDown(() {
        debugMobileShellOverride = null;
        debugAndroidPlatformOverride = null;
      });
      final pending = Completer<AndroidCompatibilityInfo>();
      final bridge = _SpaceBridge()..pendingCompatibility = pending;
      await _pumpHome(tester, bridge, size: const Size(390, 844));
      await _tap(tester, 'nav-dropo_space');
      await _tap(tester, 'android-compatibility-check');
      expect(bridge.compatibilityReads, 1);
      await tester.pump(const Duration(seconds: 9));
      expect(
        find.textContaining('Android не ответил вовремя.'),
        findsOneWidget,
      );
      expect(find.text('Проверить совместимость'), findsOneWidget);
      pending.complete(bridge.compatibilityInfo);
      await tester.pump();
      expect(find.text('MAX'), findsNothing);
      expect(find.text('Создать Dropo Space'), findsNothing);
      bridge.pendingCompatibility = null;
      await _tap(tester, 'android-compatibility-check');
      expect(bridge.compatibilityReads, 2);
      expect(find.text('MAX'), findsOneWidget);
      expect(bridge.spaceCreates, 0);
      expect(tester.takeException(), isNull);
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    },
  );

  for (final failure in [false, true]) {
    testWidgets(
      'Android Space disclosure and ${failure ? 'failed' : 'successful'} check fit 200 percent text',
      (tester) async {
        debugMobileShellOverride = true;
        debugAndroidPlatformOverride = true;
        addTearDown(() {
          debugMobileShellOverride = null;
          debugAndroidPlatformOverride = null;
        });
        final bridge = _SpaceBridge()
          ..compatibilityFailure = failure
              ? StateError('Проверка недоступна')
              : null;
        await _pumpHome(tester, bridge, size: const Size(320, 568), scale: 2);
        await _tap(tester, 'nav-dropo_space');
        expect(bridge.compatibilityReads, 0);
        expect(tester.takeException(), isNull);
        await _tap(tester, 'android-compatibility-check');
        expect(bridge.compatibilityReads, 1);
        expect(tester.takeException(), isNull);
        if (failure) {
          expect(
            find.text('Не удалось проверить совместимость'),
            findsOneWidget,
          );
          expect(find.text('Создать Dropo Space'), findsNothing);
          bridge.compatibilityFailure = null;
          await _tap(tester, 'android-compatibility-check');
          expect(bridge.compatibilityReads, 2);
        }
        await tester.ensureVisible(find.text('MAX'));
        await tester.pump();
        expect(find.text('MAX'), findsOneWidget);
        expect(tester.takeException(), isNull);
        expect(bridge.spaceCreates, 0);
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.pump();
      },
    );
  }

  testWidgets('Android drawer preserves Space and connected routing controls', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    addTearDown(() => debugMobileShellOverride = null);
    final bridge = _HomeBridge()..connected = true;
    await bridge.saveSubscription('https://example.test/subscription');
    await _pumpHome(tester, bridge, size: const Size(390, 844));
    await openHomeService(tester, 'youtube');
    for (final policy in ['auto', 'direct', 'vpn']) {
      expect(
        tester
            .widget<OutlinedButton>(
              find.descendant(
                of: find.byKey(ValueKey('service-route-youtube-$policy')),
                matching: find.byType(OutlinedButton),
              ),
            )
            .onPressed,
        policy == 'vpn' ? isNull : isNotNull,
      );
    }
    expect(
      tester
          .widget<Semantics>(find.byKey(const ValueKey('routing-mode-toggle')))
          .properties
          .onTap,
      isNotNull,
    );
    await _tap(tester, 'service-route-youtube-direct');
    expect(bridge.policyWrites, 1);
    await _tap(tester, 'routing-mode-toggle');
    expect((await bridge.routingMode())['mode'], 'all_traffic');
    expect(bridge.connected, isTrue);
    expect(bridge.toggles, 0);
    await _tap(tester, 'nav-advanced');
    expect(find.byKey(const ValueKey('link-work')), findsNothing);
    expect(find.byKey(const ValueKey('link-profiles')), findsNothing);
    await _tap(tester, 'nav-dropo_space');
    expect(find.byKey(const ValueKey('dropo-space-section')), findsOneWidget);
    await _tap(tester, 'toggle-navigation');
    await tester.binding.handlePopRoute();
    await tester.pump();
    expect(find.byKey(const ValueKey('navigation-drawer')), findsNothing);
    expect(find.byKey(const ValueKey('dropo-space-section')), findsOneWidget);
    expect(bridge.policyWrites, 1);
    expect(bridge.toggles, 0);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Back returns to the entry screen without changing policies', (
    tester,
  ) async {
    final bridge = _HomeBridge();
    await _pumpHome(
      tester,
      bridge..connected = true,
      size: const Size(700, 500),
    );
    await _tap(tester, 'routing-tab-protected');
    await _tap(tester, 'routing-tab-apps');
    expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
    await _tap(tester, 'nav-settings');
    await _tap(tester, 'nav-app-settings');
    await tester.binding.handlePopRoute();
    await tester.pump();
    expect(find.byKey(const ValueKey('settings-section')), findsOneWidget);
    expect(bridge.policyWrites, 0);
  });

  testWidgets(
    'Settings breadcrumbs jump to earlier sections on wide and narrow screens',
    (tester) async {
      final bridge = _HomeBridge();
      await _pumpHome(tester, bridge, size: const Size(1000, 640));
      await _tap(tester, 'nav-settings');
      await _tap(tester, 'link-advanced');
      await _tap(tester, 'link-technical-settings');
      await _tap(tester, 'breadcrumb-advanced');
      expect(find.byKey(const ValueKey('advanced-section')), findsOneWidget);
      await _tap(tester, 'link-technical-settings');
      tester.view.physicalSize = const Size(320, 640);
      await tester.pump();
      expect(find.byKey(const ValueKey('breadcrumb-settings')), findsOneWidget);
      await _tap(tester, 'breadcrumb-overflow');
      await tester.tap(find.text('Дополнительно').last);
      await tester.pump(const Duration(milliseconds: 300));
      expect(find.byKey(const ValueKey('advanced-section')), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets(
    'Network memory uses the current backend snapshot without edit actions',
    (tester) async {
      final bridge = _CatalogBridge();
      await _pumpHome(tester, bridge, size: const Size(900, 720));
      await _tap(tester, 'nav-settings');
      await _tap(tester, 'link-network-memory');
      expect(find.text('asset.example.org'), findsOneWidget);
      expect(find.textContaining('24 ч'), findsWidgets);
      expect(find.byType(SwitchListTile), findsNothing);
      expect(find.byType(PopupMenuButton<String>), findsNothing);
      bridge.temporary.clear();
      await tester.pump(const Duration(seconds: 15));
      await tester.pump();
      expect(find.text('Для этой сети записей пока нет'), findsOneWidget);
    },
    skip: !Platform.isWindows,
  );

  testWidgets('Home routing tabs add local entries inline', (tester) async {
    final bridge = _CatalogBridge();
    await _pumpHome(tester, bridge, size: const Size(684, 461));
    await openSection(tester, 'services');
    await _tap(tester, 'add-local-app');
    final dialog = find.byType(AlertDialog);
    await tester.enterText(
      find.descendant(of: dialog, matching: find.byType(TextField)),
      r'C:\Programs\demo.exe',
    );
    await tester.pump();
    await tester.tap(find.widgetWithText(FilledButton, 'Сохранить'));
    await tester.pumpAndSettle();
    expect(bridge.apps.single['service'], 'user-app-vpn');
    expect(find.text(r'C:\Programs\demo.exe'), findsOneWidget);
    await _tap(tester, 'routing-tab-protected');
    expect(find.text('Добавить сервис'), findsOneWidget);
    await _tap(tester, 'routing-tab-domains');
    expect(find.text('Записей в каталоге: 99000'), findsOneWidget);
    await _tap(tester, 'add-personal-address');
    await tester.enterText(
      find.byKey(const ValueKey('personal-address-input')),
      'example.org',
    );
    await _tap(tester, 'save-personal-address');
    expect(find.text('example.org'), findsOneWidget);
    expect(find.text('Записей в каталоге: 99001'), findsOneWidget);
    final remove = find.byTooltip('Удалить адрес');
    await tester.ensureVisible(remove);
    await tester.tap(remove);
    await tester.pumpAndSettle();
    await _tap(tester, 'save-personal-address');
    expect(bridge.addresses, isEmpty);
    expect(find.text('Записей в каталоге: 99000'), findsOneWidget);
    if (Platform.isWindows) {
      final entry = find.text('Временно через VPN');
      await tester.ensureVisible(entry);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(entry);
      await tester.pumpAndSettle();
      expect(find.text('asset.example.org'), findsOneWidget);
      final toggle = find.widgetWithText(
        SwitchListTile,
        'Автоматически восстанавливать доступ',
      );
      await tester.ensureVisible(toggle);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(toggle);
      await tester.pumpAndSettle();
      expect(bridge.recoveryEnabled, isFalse);
      final actions = find.descendant(
        of: find.byKey(const ValueKey('temporary-asset.example.org')),
        matching: find.byType(PopupMenuButton<String>),
      );
      await tester.ensureVisible(actions);
      await tester.pump(const Duration(milliseconds: 300));
      await tester.tap(actions);
      await tester.pumpAndSettle();
      await tester.tap(find.text('Всегда через VPN').last);
      await tester.pumpAndSettle();
      expect(bridge.kept, contains('asset.example.org'));
      expect(bridge.addresses, isNot(contains('asset.example.org')));
      expect(bridge.temporary, isEmpty);
      expect(
        find.text('Для этой сети временных маршрутов нет'),
        findsOneWidget,
      );
    }
  });

  testWidgets(
    'Manual lists search the whole catalog and edit an executable binding',
    (tester) async {
      final bridge = _CatalogBridge();
      await bridge.setRoutingMode('all_traffic');
      await _pumpHome(tester, bridge, size: const Size(1000, 800));
      await openSection(tester, 'settings');
      await _tap(tester, 'link-manual-routing');
      for (final tab in ['apps', 'protected', 'domains']) {
        expect(find.byKey(ValueKey('routing-tab-$tab')), findsOneWidget);
      }
      await _tap(tester, 'routing-tab-domains');
      expect(find.text('Записей в каталоге: 99000'), findsOneWidget);
      await tester.enterText(find.byType(TextField), 'old-match');
      await tester.pump(const Duration(milliseconds: 350));
      await tester.pump();
      expect(bridge.queries, ['', 'old-match']);
      expect(find.text('old-match.example'), findsOneWidget);
      await _tap(tester, 'routing-tab-apps');
      await tester.scrollUntilVisible(
        find.byKey(const ValueKey('add-local-app')),
        300,
        scrollable: find.byType(Scrollable).first,
      );
      await _tap(tester, 'add-local-app');
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      const path = r'C:\Programs\alternative.exe';
      await tester.enterText(
        find.descendant(
          of: find.byType(AlertDialog),
          matching: find.byType(TextField),
        ),
        path,
      );
      await tester.tap(find.byType(DropdownButtonFormField<String>));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.text('Discord').last);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.widgetWithText(FilledButton, 'Сохранить'));
      await tester.pump(const Duration(milliseconds: 350));
      await tester.pump();
      expect(bridge.apps.single, {'path': path, 'service': 'discord'});
      await tester.ensureVisible(find.byTooltip('Удалить привязку'));
      await tester.tap(find.byTooltip('Удалить привязку'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));
      await tester.tap(find.widgetWithText(FilledButton, 'Удалить'));
      await tester.pump(const Duration(milliseconds: 350));
      expect(bridge.apps, isEmpty);
    },
  );

  testWidgets('Only custom VPN services can be added, edited and deleted', (
    tester,
  ) async {
    final bridge = _ProtectedSettingsBridge();
    await _pumpHome(tester, bridge, size: const Size(900, 650));
    await _tap(tester, 'nav-settings');
    await _tap(tester, 'link-manual-routing');
    await _tap(tester, 'routing-tab-protected');
    await _tap(tester, 'add-custom-vpn-service');
    await tester.enterText(
      find.byKey(const ValueKey('custom-vpn-name')),
      'Мой сервис',
    );
    await tester.enterText(
      find.byKey(const ValueKey('custom-vpn-domains')),
      'example.org',
    );
    await _tap(tester, 'save-custom-vpn-service');
    expect(find.byKey(const ValueKey('custom-vpn-fixture')), findsOneWidget);
    await tester.tap(find.byTooltip('Редактировать'));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.enterText(
      find.byKey(const ValueKey('custom-vpn-domains')),
      'api.example.org',
    );
    await _tap(tester, 'save-custom-vpn-service');
    expect(find.text('api.example.org'), findsOneWidget);
    await tester.tap(find.byTooltip('Удалить'));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(find.widgetWithText(FilledButton, 'Удалить'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.byKey(const ValueKey('custom-vpn-fixture')), findsNothing);
    expect(tester.takeException(), isNull);
  });

  testWidgets('Android Back navigates primary pages and leaves VPN running', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    addTearDown(() => debugMobileShellOverride = null);
    final bridge = _HomeBridge()..connected = true;
    await bridge.saveSubscription('https://example.test/subscription');
    await _pumpHome(tester, bridge, size: const Size(390, 844));
    for (final section in ['sources', 'settings', 'account', 'help']) {
      await _tap(tester, 'nav-$section');
      expect(find.byKey(const ValueKey('section-back')), findsOneWidget);
      await tester.binding.handlePopRoute();
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.byKey(const ValueKey('home-connect')), findsOneWidget);
      expect(bridge.connected, isTrue);
      expect(bridge.toggles, 0);
    }
    expect(bridge.policyWrites, 0);
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'Android can edit all three lists offline without adding a source',
    (tester) async {
      debugMobileShellOverride = true;
      addTearDown(() => debugMobileShellOverride = null);
      final bridge = _OnboardingBridge();
      await _pumpHome(tester, bridge, size: const Size(390, 844));
      expect(find.byKey(const ValueKey('routing-mode-toggle')), findsOneWidget);
      await openSection(tester, 'manual-routing');
      for (final tab in ['apps', 'protected', 'domains']) {
        await _tap(tester, 'routing-tab-$tab');
      }
      expect(find.byType(VpnSourcesDialog), findsNothing);
      expect(bridge.personalAdds, 0);
      expect(bridge.toggles, 0);
      expect(tester.takeException(), isNull);
    },
  );

  testWidgets('Android add form remains usable with keyboard and large text', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    addTearDown(() => debugMobileShellOverride = null);
    addTearDown(tester.view.resetViewInsets);
    final bridge = _OnboardingBridge();
    await _pumpHome(tester, bridge, size: const Size(320, 568), scale: 2);
    await _tap(tester, 'nav-sources');
    await _tap(tester, 'add-personal-vpn');
    final uri = find.byKey(const ValueKey('personal-vpn-uri'));
    await tester.ensureVisible(uri);
    await tester.enterText(uri, 'https://example.test/subscription');
    tester.view.viewInsets = const FakeViewPadding(bottom: 280);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.byKey(const ValueKey('personal-vpn-name')), findsNothing);
    // A name is optional. The main action remains reachable while the URL
    // keyboard is open, even at the largest supported text scale.
    await _tap(tester, 'submit-personal-vpn');
    expect(bridge.personalTests, 1);
    expect(bridge.personalAdds, 1);
    expect(
      find.byKey(const ValueKey('onboarding-ready-connect')),
      findsOneWidget,
    );
    expect(tester.takeException(), isNull);
  });

  testWidgets('simple settings recover after a transport error', (
    tester,
  ) async {
    final bridge = _HomeBridge()..failSettingsSave = true;
    await _pumpHome(tester, bridge, size: const Size(700, 500));
    await _tap(tester, 'nav-app-settings');
    final row = find.ancestor(
      of: find.text('Автозапуск'),
      matching: find.byWidgetPredicate(
        (w) => w.runtimeType.toString() == '_SwitchSetting',
      ),
    );
    final toggle = find.descendant(of: row, matching: find.byType(Switch));
    final original = tester.widget<Switch>(toggle).value;
    await tester.tap(toggle);
    await tester.pump();
    expect(tester.widget<Switch>(toggle).value, original);
    expect(tester.widget<Switch>(toggle).onChanged, isNotNull);
    expect(find.textContaining('Тест: настройки не сохранены'), findsOneWidget);
    bridge.failSettingsSave = false;
    await tester.tap(toggle);
    await tester.pump();
    expect(tester.widget<Switch>(toggle).value, !original);
    expect(tester.takeException(), isNull);
  });

  testWidgets('planet moves, freezes in background and honors reduced motion', (
    tester,
  ) async {
    await _pumpHome(
      tester,
      _HomeBridge()..connected = true,
      motion: true,
      size: const Size(700, 500),
    );
    double phase() => atlasPlanetPhaseForTesting(
      tester
          .widget<CustomPaint>(
            find.byKey(const ValueKey('atlas-planet-motion')),
          )
          .foregroundPainter!,
    );
    final first = phase();
    await tester.pump(const Duration(seconds: 1));
    final moved = phase();
    expect(moved, greaterThan(first));
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    await tester.pump(const Duration(seconds: 1));
    final paused = phase();
    await tester.pump(const Duration(seconds: 2));
    expect(phase(), paused);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(phase(), greaterThan(paused));
    await _pumpHome(
      tester,
      _HomeBridge()..connected = true,
      motion: false,
      size: const Size(700, 500),
    );
    final still = phase();
    await tester.pump(const Duration(seconds: 2));
    expect(phase(), still);
    await tester.pumpWidget(const SizedBox.shrink());
    expect(tester.binding.transientCallbackCount, 0);
  });

  testWidgets(
    'minimal home and settings have labelled 48px targets and readable contrast',
    (tester) async {
      final semantics = tester.ensureSemantics();
      try {
        await _pumpHome(tester, _HomeBridge(), size: const Size(700, 500));
        for (final section in ['home', 'settings']) {
          if (section != 'home') await _tap(tester, 'nav-settings');
          await expectLater(tester, meetsGuideline(androidTapTargetGuideline));
          await expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
          await expectLater(tester, meetsGuideline(textContrastGuideline));
        }
      } finally {
        semantics.dispose();
      }
    },
  );

  testWidgets('capture compact shell, drawer and portrait', (tester) async {
    if (!const bool.fromEnvironment('DROPO_UI_CAPTURE')) return;
    const captureDir = String.fromEnvironment(
      'DROPO_UI_CAPTURE_DIR',
      defaultValue: 'build/ui-review',
    );
    for (final state in [
      'compact-700',
      'disconnected-700',
      'drawer-700',
      'settings-700',
      'services-700',
      'diagnostics-700',
      'portrait',
      'text-200',
      'motion-a',
      'motion-b',
    ]) {
      final _HomeBridge bridge = state == 'diagnostics-700'
          ? (_HealthBridge()..connected = true)
          : (_HomeBridge()..connected = state != 'disconnected-700');
      await bridge.saveSubscription('https://example.test/subscription');
      for (final tag in ['youtube', 'discord', 'meta', 'openai']) {
        await bridge.setFreeAccessServiceMethod(tag, 'vpn');
      }
      final key = GlobalKey();
      await _pumpHome(
        tester,
        bridge,
        capture: key,
        size: state == 'portrait' ? const Size(390, 844) : const Size(700, 500),
        scale: state == 'text-200' ? 2 : 1,
        motion: state.startsWith('motion-'),
      );
      await tester.runAsync(
        () => precacheImage(
          const AssetImage('assets/atlas-earth.png'),
          key.currentContext!,
        ),
      );
      await tester.pump(const Duration(milliseconds: 300));
      if (state == 'drawer-700') {
        expect(find.byKey(const ValueKey('navigation-rail')), findsOneWidget);
      }
      if (state == 'settings-700') await _tap(tester, 'nav-settings');
      if (state == 'services-700') await _tap(tester, 'nav-service-settings');
      if (state == 'diagnostics-700') {
        await _tap(tester, 'nav-logs');
        final check = find.byKey(const ValueKey('diagnostics-run-check'));
        await tester.tap(check);
        await tester.pump(const Duration(milliseconds: 100));
      }
      if (state == 'motion-b') await tester.pump(const Duration(seconds: 4));
      expect(tester.takeException(), isNull);
      await tester.runAsync(() async {
        final boundary =
            key.currentContext!.findRenderObject()! as RenderRepaintBoundary;
        final image = await boundary.toImage(pixelRatio: 1);
        final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
        await Directory(captureDir).create(recursive: true);
        await File('$captureDir/$state.png')
            .writeAsBytes(bytes!.buffer.asUint8List());
        image.dispose();
      });
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    }
  });
}
