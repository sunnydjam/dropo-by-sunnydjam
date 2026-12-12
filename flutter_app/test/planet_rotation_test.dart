import 'dart:io';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:dropo/main.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

class _PlanetFlags extends ChangeNotifier {
  bool connected = false;
  bool error = false;
  bool busy = false;
  bool connecting = false;
  bool enabled = true;
  bool reducedMotion = false;
  bool ticker = true;
  bool textureAvailable = true;
  bool mascotAvailable = true;
  int parentBuilds = 0;
  int buttonPresses = 0;
  int landings = 0;
  int connectionAttempt = 0;
  void update(void Function() change) {
    change();
    notifyListeners();
  }
}

Finder _key(String value) => find.byKey(ValueKey(value));
CustomPainter _painter(WidgetTester tester) =>
    tester.widget<CustomPaint>(_key('atlas-planet-motion')).foregroundPainter!;
double _phase(WidgetTester tester) =>
    atlasPlanetPhaseForTesting(_painter(tester));

Future<void> _pumpPlanet(
  WidgetTester tester,
  _PlanetFlags flags, {
  bool desktopComposition = false,
}) async {
  tester.view.physicalSize = const Size(420, 420);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.resetPhysicalSize);
  addTearDown(tester.view.resetDevicePixelRatio);
  await tester.pumpWidget(
    MaterialApp(
      theme: ThemeData.dark().copyWith(
        scaffoldBackgroundColor: const Color(0xFF05070A),
        textTheme: ThemeData.dark().textTheme.apply(fontFamily: 'Inter'),
      ),
      home: Scaffold(
        body: AnimatedBuilder(
          animation: flags,
          builder: (context, _) {
            flags.parentBuilds++;
            return MediaQuery(
              data: MediaQuery.of(context)
                  .copyWith(disableAnimations: flags.reducedMotion),
              child: TickerMode(
                enabled: flags.ticker,
                child: Center(
                  child: RepaintBoundary(
                    key: const ValueKey('rotation-capture'),
                    child: ColoredBox(
                      color: const Color(0xFF05070A),
                      child: Stack(
                        alignment: Alignment.center,
                        children: [
                          buildAtlasPlanetForTesting(
                            connected: flags.connected,
                            busy: flags.busy,
                            connecting: flags.connecting,
                            connectionAttempt: flags.connectionAttempt,
                            hasError: flags.error,
                            motionEnabled: flags.enabled,
                            textureAvailable: flags.textureAvailable,
                            mascotAvailable: flags.mascotAvailable,
                            desktopComposition: desktopComposition,
                            onLanded: () => flags.landings++,
                            size: 320,
                          ),
                          FilledButton(
                            key: const ValueKey('fixed-button'),
                            onPressed: () => flags.buttonPresses++,
                            style: FilledButton.styleFrom(
                              backgroundColor: const Color(0xEE05070A),
                              foregroundColor: Colors.white,
                            ),
                            child: Text(
                              flags.connected ? 'Отключить' : 'Подключить',
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            );
          },
        ),
      ),
    ),
  );
  await tester.pump();
  await tester.pump(const Duration(milliseconds: 400));
  await tester.pump();
}

Future<void> _capture(
  WidgetTester tester,
  String name, {
  bool planetOnly = false,
  double pixelRatio = 1,
}) async {
  if (!const bool.fromEnvironment('DROPO_UI_CAPTURE')) return;
  const directory = String.fromEnvironment('DROPO_UI_CAPTURE_DIR');
  if (directory.isEmpty) {
    throw StateError(
      'Set DROPO_UI_CAPTURE_DIR to a directory outside the repository.',
    );
  }
  await tester.runAsync(() async {
    final boundary = tester.renderObject<RenderRepaintBoundary>(
      _key(planetOnly ? 'atlas-planet' : 'rotation-capture'),
    );
    final image = await boundary.toImage(pixelRatio: pixelRatio);
    try {
      final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
      await Directory(directory).create(recursive: true);
      await File('$directory/$name.png')
          .writeAsBytes(bytes!.buffer.asUint8List());
    } finally {
      image.dispose();
    }
  });
}

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    await (FontLoader(
      'Inter',
    )..addFont(rootBundle.load('assets/fonts/InterVariable.ttf'))).load();
    expect(
      await preloadAtlasPlanetForTesting(),
      isTrue,
      reason: 'Bundled detailed night texture must decode without a network',
    );
    expect(
      await atlasPlanetMascotAssetCountForTesting(),
      11,
      reason: 'The four poses and their transition frames must decode offline',
    );
  });
  setUp(() {
    debugMobileShellOverride = false;
    TestWidgetsFlutterBinding.instance.handleAppLifecycleStateChanged(
      AppLifecycleState.resumed,
    );
  });
  tearDown(() => debugMobileShellOverride = null);

  testWidgets(
    'only the cable overlaps the resting Earth inside its circular limb',
    (tester) async {
      final flags = _PlanetFlags()..reducedMotion = true;
      await _pumpPlanet(tester, flags, desktopComposition: true);
      const size = Size(320, 320);
      final painter = _painter(tester);
      final globe = atlasPlanetGlobeBoundsForTesting(painter, size);
      final mascot = atlasPlanetMascotBoundsForTesting(painter, size);
      final boundary = tester.renderObject<RenderRepaintBoundary>(
        _key('atlas-planet'),
      );
      Future<Uint8List> pixels() async => (await tester.runAsync(() async {
        final image = await boundary.toImage();
        try {
          return (await image.toByteData())!.buffer.asUint8List();
        } finally {
          image.dispose();
        }
      }))!;
      // Both cape corners must reach below their local horizon before clipping.
      for (final x in [mascot.left, mascot.right]) {
        final radius = globe.width * .432;
        final dx = x - globe.center.dx;
        final rim = globe.center.dy - math.sqrt(radius * radius - dx * dx);
        expect(mascot.top + mascot.height * .89, greaterThan(rim));
      }
      final withMascot = await pixels();
      flags.update(() => flags.mascotAvailable = false);
      await tester.pump();
      final alone = await pixels();
      var cablePixels = 0, otherPixels = 0;
      for (var y = 0; y < globe.center.dy; y++) {
        for (var x = 0; x < 320; x++) {
          if ((Offset(x + .5, y + .5) - globe.center).distance >
              globe.width * .432 - 1.5) {
            continue;
          }
          final i = 4 * (y * 320 + x);
          if (const [
            0,
            1,
            2,
          ].every((k) => (withMascot[i + k] - alone[i + k]).abs() < 3)) {
            continue;
          }
          final u = (x - mascot.left) / mascot.width;
          if (u > .24 && u < .37) {
            cablePixels++;
          } else {
            otherPixels++;
          }
        }
      }
      expect(otherPixels, 0);
      expect(cablePixels, greaterThan(10));
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  testWidgets('Windows rotates the lit surface in every connection palette', (
    tester,
  ) async {
    final flags = _PlanetFlags()..mascotAvailable = false;
    await _pumpPlanet(tester, flags, desktopComposition: true);
    Future<({List<int> pixels, int cityLights})> surface() async =>
        (await tester.runAsync(() async {
          final boundary = tester.renderObject<RenderRepaintBoundary>(
            _key('atlas-planet'),
          );
          final image = await boundary.toImage();
          try {
            final bytes = (await image.toByteData())!.buffer.asUint8List();
            final pixels = <int>[];
            var cityLights = 0;
            for (var y = 92; y < 226; y++) {
              for (var x = 92; x < 226; x++) {
                final i = (y * image.width + x) * 4;
                final red = bytes[i], green = bytes[i + 1], blue = bytes[i + 2];
                pixels.add((red << 16) | (green << 8) | blue);
                if (red > 140 && green > 88 && red > blue + 20) cityLights++;
              }
            }
            return (pixels: pixels, cityLights: cityLights);
          } finally {
            image.dispose();
          }
        }))!;

    for (final (connected, busy, error) in [
      (false, false, false),
      (false, true, false),
      (true, false, false),
      (false, false, true),
    ]) {
      flags.update(() {
        flags.connected = connected;
        flags.busy = busy;
        flags.error = error;
      });
      await tester.pump(const Duration(milliseconds: 700));
      final before = await surface();
      await tester.pump(const Duration(seconds: 2));
      final after = await surface();
      await _capture(
        tester,
        connected
            ? 'windows-sunlit'
            : busy
            ? 'windows-takeoff'
            : error
            ? 'windows-error'
            : 'windows-offline',
      );
      if (connected) {
        await _capture(tester, 'windows-sunlit-2x', pixelRatio: 2);
      }
      if (!connected && !busy && !error) {
        expect(before.cityLights + after.cityLights, 0);
        expect(
          before.pixels.every((pixel) {
            final red = pixel >> 16;
            return red == ((pixel >> 8) & 255) && red == (pixel & 255);
          }),
          isTrue,
        );
      } else if (connected) {
        final colors = after.pixels;
        int count(bool Function(int, int, int) matches) => colors
            .where((c) => matches(c >> 16, (c >> 8) & 255, c & 255))
            .length;
        expect(after.cityLights, greaterThan(20));
        expect(count((r, g, b) => b > r + 15 && g > r + 8), greaterThan(100));
        double brightness(int c) =>
            .21 * (c >> 16) + .72 * ((c >> 8) & 255) + .07 * (c & 255);
        double sampleCorner(bool sunward) {
          var total = 0.0;
          for (var y = 0; y < 47; y++) {
            for (var x = 0; x < 47; x++) {
              total += brightness(
                colors[sunward ? y * 134 + x : (133 - y) * 134 + 133 - x],
              );
            }
          }
          return total / (47 * 47);
        }

        expect(sampleCorner(true), greaterThan(sampleCorner(false) + 9));
      } else if (error) {
        expect(
          after.pixels.where((c) => (c >> 16) > (c & 255) + 10).length,
          greaterThan(1000),
        );
      } else {
        // Sample a complete pulse. A trough must be indistinguishable
        // from grayscale, and its most colorful frame must still read as pending.
        final peaks = <int>[];
        for (var i = 0; i < 40; i++) {
          final frame = await surface();
          var maxChroma = 0;
          for (final c in frame.pixels) {
            final r = c >> 16, g = (c >> 8) & 255, b = c & 255;
            maxChroma = math.max(
              maxChroma,
              math.max(r, math.max(g, b)) - math.min(r, math.min(g, b)),
            );
          }
          peaks.add(maxChroma);
          await _capture(tester, 'connecting-frame-$i', planetOnly: true);
          await tester.pump(const Duration(milliseconds: 66));
        }
        peaks.sort();
        expect(peaks.first, lessThanOrEqualTo(1));
        expect(peaks.last, inInclusiveRange(10, 48));
      }
      final changed = before.pixels.indexed
          .where((entry) => entry.$2 != after.pixels[entry.$1])
          .length;
      expect(changed, greaterThan(before.pixels.length ~/ 10));
    }
    flags.update(() {
      flags.connected = true;
      flags.error = false;
    });
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final activeSurface = await surface();
    flags.update(() => flags.connected = false);
    await tester.pump();
    expect((await surface()).pixels, activeSurface.pixels);
    await tester.pump(const Duration(milliseconds: 320));
    final halfway = await surface();
    expect(halfway.pixels.any((c) => (c >> 16) != (c & 255)), isTrue);
    await tester.pump(const Duration(milliseconds: 450));
    expect(
      (await surface()).pixels.every(
        (c) => (c >> 16) == (c & 255) && ((c >> 8) & 255) == (c & 255),
      ),
      isTrue,
    );
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  testWidgets('fast connection still completes the flight and landing', (
    tester,
  ) async {
    final flags = _PlanetFlags();
    await _pumpPlanet(tester, flags);
    String stage() => atlasPlanetFlightStageForTesting(_painter(tester));
    const size = Size(320, 320);
    Rect bounds() => atlasPlanetMascotBoundsForTesting(_painter(tester), size);
    final seated = bounds();
    final idleGlobe = atlasPlanetGlobeBoundsForTesting(_painter(tester), size);

    flags.update(() => flags.connecting = true);
    await tester.pump();
    expect(stage(), 'launch');
    flags.update(() {
      flags.connecting = false;
      flags.connected = true;
    });
    await tester.pump(const Duration(milliseconds: 300));
    expect(stage(), 'launch');
    expect(bounds().center, isNot(seated.center));
    expect(flags.landings, 0);
    await tester.pump(const Duration(milliseconds: 440));
    expect(stage(), 'orbit');
    final departure = bounds();
    await tester.pump(const Duration(milliseconds: 900));
    expect(bounds().center, isNot(departure.center));
    expect(flags.landings, 0);
    await tester.pump(const Duration(milliseconds: 1850));
    expect(stage(), 'landing');
    await tester.pump(const Duration(milliseconds: 350));
    expect(
      atlasPlanetGlobeBoundsForTesting(_painter(tester), size).width,
      lessThan(idleGlobe.width),
    );
    expect(flags.landings, 0);
    await tester.pump(const Duration(milliseconds: 260));
    expect(stage(), 'landed');
    expect(flags.landings, 1);
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  testWidgets(
    'connected mascot blinks, adjusts goggles and rests with reduced motion',
    (tester) async {
      final flags = _PlanetFlags()..connected = true;
      await _pumpPlanet(tester, flags, desktopComposition: true);
      Map<String, double> weights() =>
          atlasPlanetPaintedPosesForTesting(_painter(tester));
      await tester.pump(const Duration(milliseconds: 2680));
      expect(weights()['blink'], greaterThan(.5));
      await tester.pump(const Duration(milliseconds: 7300));
      expect(weights()['glasses'], greaterThan(.9));
      flags.update(() => flags.reducedMotion = true);
      await tester.pump();
      expect(weights(), {'hovering': 1.0});
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  testWidgets('launch, interrupted flight and recovery use the drawn frames', (
    tester,
  ) async {
    final flags = _PlanetFlags();
    await _pumpPlanet(tester, flags, desktopComposition: true);
    Map<String, double> poses() =>
        atlasPlanetPaintedPosesForTesting(_painter(tester));
    expect(poses(), {'waiting': 1.0});
    flags.update(() => flags.connecting = true);
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 163));
    expect(poses()['peekLift'], greaterThan(.95));
    await tester.pump(const Duration(milliseconds: 325));
    expect(poses()['pushOff'], greaterThan(.95));
    final atInterruption = poses();
    flags.update(() {
      flags.connecting = false;
      flags.error = true;
    });
    await tester.pump();
    expect(poses(), atInterruption);
    await tester.pump(const Duration(milliseconds: 275));
    expect(poses()['recovering'], greaterThan(.95));
    await tester.pump(const Duration(milliseconds: 300));
    expect(poses(), {'puzzled': 1.0});
    flags.update(() {
      flags.error = false;
      flags.reducedMotion = true;
    });
    await tester.pump();
    expect(poses(), {'waiting': 1.0});
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  testWidgets('an immediate disconnect animates back to the resting globe', (
    tester,
  ) async {
    final flags = _PlanetFlags()..connected = true;
    await _pumpPlanet(tester, flags, desktopComposition: true);
    double diameter() => atlasPlanetGlobeBoundsForTesting(
      _painter(tester),
      const Size(320, 320),
    ).width;
    String stage() => atlasPlanetFlightStageForTesting(_painter(tester));
    final active = diameter();
    flags.update(() => flags.connected = false);
    await tester.pump();
    expect(stage(), 'returning');
    expect(diameter(), active);
    await tester.pump(const Duration(milliseconds: 300));
    final halfway = diameter();
    expect(halfway, greaterThan(active));
    await tester.pump(const Duration(milliseconds: 450));
    expect(stage(), 'resting');
    expect(diameter(), greaterThan(halfway));
    expect(atlasPlanetPaintedPosesForTesting(_painter(tester)), {
      'waiting': 1.0,
    });
    flags.update(() => flags.connected = true);
    await tester.pump();
    flags.update(() => flags.connected = false);
    await tester.pump();
    flags.update(() => flags.connecting = true);
    await tester.pump();
    expect(stage(), 'launch');
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  testWidgets('an immediate connection still launches the mascot', (
    tester,
  ) async {
    final flags = _PlanetFlags();
    await _pumpPlanet(tester, flags);
    flags.update(() {
      flags.connectionAttempt++;
      flags.connected = true;
    });
    await tester.pump();
    expect(atlasPlanetFlightStageForTesting(_painter(tester)), 'launch');
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  for (final (state, color) in const [
    ('disconnected', Color(0xFFADADAD)),
    ('connected', Color(0xFF49EFC1)),
    ('error', Color(0xFFFF6969)),
    ('connecting', Color(0xFFFFCF78)),
  ]) {
    testWidgets(
      '$state Earth gently floats and tilts without rebuilding the button',
      (tester) async {
        final flags = _PlanetFlags()
          ..connected = state == 'connected' || state == 'error'
          ..error = state == 'error'
          ..busy = state == 'connecting';
        await _pumpPlanet(tester, flags);
        expect(_key('planet-$state'), findsOneWidget);
        final painter = _painter(tester);
        expect(atlasPlanetColorForTesting(painter), color);
        final first = atlasPlanetGlobeBoundsForTesting(
          painter,
          const Size(320, 320),
        );
        final firstTilt = atlasPlanetTiltForTesting(painter);
        final initialPhase = _phase(tester);
        final button = tester.getRect(_key('fixed-button'));
        final builds = flags.parentBuilds;
        await _capture(tester, '$state-t0');
        await tester.pump(const Duration(seconds: 3));
        final moved = atlasPlanetGlobeBoundsForTesting(
          _painter(tester),
          const Size(320, 320),
        );
        expect(_phase(tester) - initialPhase, closeTo(3 / 127.273, 0.002));
        expect((first.center.dy - moved.center.dy).abs(), greaterThan(0.1));
        expect(
          (firstTilt - atlasPlanetTiltForTesting(_painter(tester))).abs(),
          greaterThan(0.001),
          reason: 'The approved website-like Earth has a restrained tilt',
        );
        expect(identical(_painter(tester), painter), isTrue);
        expect(flags.parentBuilds, builds);
        expect(tester.getRect(_key('fixed-button')), button);
        await _capture(tester, '$state-t3');
        expect(tester.takeException(), isNull);
        await tester.pumpWidget(const SizedBox.shrink());
        expect(tester.binding.transientCallbackCount, 0);
        flags.dispose();
      },
    );
  }

  testWidgets(
    'desktop focus loss preserves the rendered flight and resumes at the same phase',
    (tester) async {
      final flags = _PlanetFlags();
      await _pumpPlanet(tester, flags, desktopComposition: true);
      flags.update(() => flags.connecting = true);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      final phase = _phase(tester);
      final flight = atlasPlanetFlightStageForTesting(_painter(tester));
      final poses = atlasPlanetPaintedPosesForTesting(_painter(tester));
      expect(flight, 'launch');
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await tester.pump();
      await tester.pump(const Duration(seconds: 7));
      expect(_phase(tester), phase);
      expect(atlasPlanetFlightStageForTesting(_painter(tester)), flight);
      expect(atlasPlanetPaintedPosesForTesting(_painter(tester)), poses);
      expect(tester.binding.transientCallbackCount, 0);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
      await tester.pump(const Duration(seconds: 2));
      expect(_phase(tester), phase);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pump();
      expect(_phase(tester), closeTo(phase, 0.001));
      await tester.pump(const Duration(milliseconds: 400));
      expect(atlasPlanetFlightStageForTesting(_painter(tester)), 'orbit');
      expect(_phase(tester) - phase, closeTo(.4 / 127.273, 0.001));
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  for (final gate in ['setting', 'reduced-motion', 'ticker']) {
    testWidgets('$gate pauses and resumes without jumping or leaking tickers', (
      tester,
    ) async {
      final flags = _PlanetFlags();
      await _pumpPlanet(tester, flags);
      await tester.pump(const Duration(seconds: 2));
      flags.update(() {
        if (gate == 'setting') flags.enabled = false;
        if (gate == 'reduced-motion') flags.reducedMotion = true;
        if (gate == 'ticker') flags.ticker = false;
      });
      await tester.pump();
      final stopped = _phase(tester);
      await tester.pump(const Duration(seconds: 4));
      expect(_phase(tester), stopped);
      expect(tester.binding.transientCallbackCount, 0);
      flags.update(() {
        flags.enabled = true;
        flags.reducedMotion = false;
        flags.ticker = true;
      });
      await tester.pump();
      expect(_phase(tester), closeTo(stopped, 0.001));
      await tester.pump(const Duration(seconds: 1));
      expect(_phase(tester), greaterThan(stopped));
      await tester.pumpWidget(const SizedBox.shrink());
      expect(tester.binding.transientCallbackCount, 0);
      flags.dispose();
    });
  }

  testWidgets('modal pauses globe and closing it resumes previous phase', (
    tester,
  ) async {
    final flags = _PlanetFlags();
    await _pumpPlanet(tester, flags);
    await tester.pump(const Duration(seconds: 2));
    final context = tester.element(_key('fixed-button'));
    final dialog = showDialog<void>(
      context: context,
      builder: (context) => const AlertDialog(title: Text('О приложении')),
    );
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    final paused = _phase(tester);
    await tester.pump(const Duration(seconds: 2));
    expect(_phase(tester), paused);
    Navigator.of(context).pop();
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    await dialog;
    await tester.pump(const Duration(seconds: 2));
    expect(_phase(tester), greaterThan(paused));
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  testWidgets(
    'full float cycle stays bounded and 144 Hz does not repaint at 144 fps',
    (tester) async {
      final flags = _PlanetFlags()..connected = true;
      await _pumpPlanet(tester, flags);
      var notifications = 0;
      var previous = _phase(tester);
      for (var frame = 0; frame < 144; frame++) {
        await tester.pump(const Duration(microseconds: 6944));
        if (_phase(tester) != previous) notifications++;
        previous = _phase(tester);
      }
      expect(notifications, inInclusiveRange(29, 31));
      final start = _phase(tester);
      for (var quarter = 1; quarter <= 4; quarter++) {
        await tester.pump(const Duration(microseconds: 31818250));
        final painter = _painter(tester);
        final globe = atlasPlanetGlobeBoundsForTesting(
          painter,
          const Size(320, 320),
        );
        final mascot = atlasPlanetMascotBoundsForTesting(
          painter,
          const Size(320, 320),
        );
        expect(globe.center.dx, 160);
        expect((globe.center.dy - 160).abs(), lessThanOrEqualTo(3));
        expect(
          atlasPlanetTiltForTesting(painter).abs(),
          lessThanOrEqualTo(0.018),
        );
        expect(mascot.left, greaterThanOrEqualTo(0));
        expect(mascot.top, greaterThanOrEqualTo(0));
        expect(mascot.right, lessThanOrEqualTo(320));
        expect(mascot.bottom, lessThanOrEqualTo(320));
        await _capture(tester, 'orbit-quarter-$quarter');
        expect(tester.takeException(), isNull);
      }
      expect(_phase(tester), closeTo(start, 1 / 3818));
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  testWidgets(
    'status changes preserve rotation phase and error overrides connected color',
    (tester) async {
      final flags = _PlanetFlags();
      await _pumpPlanet(tester, flags);
      await tester.pump(const Duration(seconds: 3));
      final before = _phase(tester);
      flags.update(() {
        flags.connected = true;
        flags.error = true;
      });
      await tester.pump();
      expect(_phase(tester), before);
      expect(_key('planet-error'), findsOneWidget);
      expect(
        atlasPlanetColorForTesting(_painter(tester)),
        const Color(0xFFFF6969),
      );
      await tester.pump(const Duration(seconds: 1));
      expect(_phase(tester), greaterThan(before));
      flags.update(() => flags.error = false);
      await tester.pump();
      expect(_key('planet-connected'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  testWidgets('error then busy take precedence over an existing connection', (
    tester,
  ) async {
    final flags = _PlanetFlags()
      ..connected = true
      ..busy = true
      ..error = true;
    await _pumpPlanet(tester, flags);
    final initial = _phase(tester);
    expect(_key('planet-error'), findsOneWidget);
    expect(atlasPlanetMascotPoseForTesting(_painter(tester)), 'puzzled');
    expect(
      atlasPlanetColorForTesting(_painter(tester)),
      const Color(0xFFFF6969),
    );
    flags.update(() => flags.error = false);
    await tester.pump();
    expect(_phase(tester), initial);
    expect(_key('planet-connecting'), findsOneWidget);
    expect(atlasPlanetMascotPoseForTesting(_painter(tester)), 'flying');
    expect(
      atlasPlanetColorForTesting(_painter(tester)),
      const Color(0xFFFFCF78),
    );
    flags.update(() => flags.busy = false);
    await tester.pump();
    expect(_phase(tester), initial);
    expect(_key('planet-connected'), findsOneWidget);
    expect(atlasPlanetMascotPoseForTesting(_painter(tester)), 'hovering');
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });

  testWidgets(
    'reconnecting lights cities gradually without rebuilding controls',
    (tester) async {
      final flags = _PlanetFlags();
      await _pumpPlanet(tester, flags);
      final initial = _phase(tester);
      expect(atlasPlanetLightsForTesting(_painter(tester)), 0);
      flags.update(() => flags.connected = true);
      await tester.pump();
      expect(_phase(tester), initial);
      expect(atlasPlanetLightsForTesting(_painter(tester)), 0);
      final builds = flags.parentBuilds;
      final button = tester.getRect(_key('fixed-button'));
      await tester.pump(const Duration(milliseconds: 300));
      expect(
        atlasPlanetLightsForTesting(_painter(tester)),
        inExclusiveRange(0, 1),
      );
      await tester.pump(const Duration(milliseconds: 400));
      expect(atlasPlanetLightsForTesting(_painter(tester)), 1);
      expect(flags.parentBuilds, builds);
      expect(tester.getRect(_key('fixed-button')), button);
      expect(_phase(tester), greaterThan(initial));
      for (final state in ['error', 'busy', 'disconnected']) {
        flags.update(() {
          flags.error = state == 'error';
          flags.busy = state == 'busy';
          flags.connected = state != 'disconnected';
        });
        await tester.pump();
        expect(atlasPlanetLightsForTesting(_painter(tester)), 0);
      }
      await tester.pumpWidget(const SizedBox.shrink());
      expect(tester.binding.transientCallbackCount, 0);
      flags.dispose();
    },
  );

  testWidgets(
    'reduced motion lights cities immediately with no transition ticker',
    (tester) async {
      final flags = _PlanetFlags()..reducedMotion = true;
      await _pumpPlanet(tester, flags);
      flags.update(() => flags.connected = true);
      await tester.pump();
      expect(atlasPlanetLightsForTesting(_painter(tester)), 1);
      final stopped = _phase(tester);
      await tester.pump(const Duration(seconds: 2));
      expect(_phase(tester), stopped);
      expect(tester.binding.transientCallbackCount, 0);
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  testWidgets('missing decorative texture leaves connection controls usable', (
    tester,
  ) async {
    final flags = _PlanetFlags()
      ..connected = true
      ..enabled = false
      ..textureAvailable = false
      ..mascotAvailable = false;
    await _pumpPlanet(tester, flags);
    expect(_key('planet-connected'), findsOneWidget);
    expect(_key('fixed-button').hitTestable(), findsOneWidget);
    await tester.tap(_key('fixed-button'));
    await tester.pump();
    expect(flags.buttonPresses, 1);
    expect(
      atlasPlanetColorForTesting(_painter(tester)),
      const Color(0xFF49EFC1),
    );
    await _capture(tester, 'connected-texture-fallback');
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox.shrink());
    expect(tester.binding.transientCallbackCount, 0);
    flags.dispose();
  });

  testWidgets(
    'DrOppo waits when disconnected and stays inside a compact scene',
    (tester) async {
      final flags = _PlanetFlags()..enabled = false;
      await _pumpPlanet(tester, flags);
      expect(atlasPlanetMascotPoseForTesting(_painter(tester)), 'waiting');
      for (final state in [
        'disconnected',
        'connected',
        'error',
        'connecting',
      ]) {
        flags.update(() {
          flags.connected = state == 'connected';
          flags.error = state == 'error';
          flags.busy = state == 'connecting';
        });
        await tester.pump();
        for (final side in [156.0, 240.0, 320.0, 600.0]) {
          final bounds = atlasPlanetMascotBoundsForTesting(
            _painter(tester),
            Size.square(side),
          );
          expect(bounds.left, greaterThanOrEqualTo(0));
          expect(bounds.top, greaterThanOrEqualTo(0));
          expect(bounds.right, lessThanOrEqualTo(side));
          expect(
            bounds.bottom,
            lessThan(side * 0.33),
            reason: 'DrOppo must not cover the central connect action',
          );
        }
      }
      await tester.pumpWidget(const SizedBox.shrink());
      flags.dispose();
    },
  );

  testWidgets('mobile inactive pauses both Earth and DrOppo without tickers', (
    tester,
  ) async {
    debugMobileShellOverride = true;
    final flags = _PlanetFlags()..connected = true;
    await _pumpPlanet(tester, flags);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await tester.pump();
    final phase = _phase(tester);
    final bounds = atlasPlanetMascotBoundsForTesting(
      _painter(tester),
      const Size(320, 320),
    );
    await tester.pump(const Duration(seconds: 8));
    expect(_phase(tester), phase);
    expect(
      atlasPlanetMascotBoundsForTesting(_painter(tester), const Size(320, 320)),
      bounds,
    );
    expect(tester.binding.transientCallbackCount, 0);
    await tester.pumpWidget(const SizedBox.shrink());
    flags.dispose();
  });
}
