part of 'main.dart';

// Bundled decorative Earth and DrOppo artwork. Neither the city lights nor
// the mascot are telemetry; connection state remains owned by the home panel.
class _AtlasAnimatedPlanet extends StatefulWidget {
  const _AtlasAnimatedPlanet({
    required this.connected,
    required this.size,
    this.busy = false,
    this.connecting = false,
    this.connectionAttempt = 0,
    this.hasError = false,
    this.motionEnabled = true,
    this.textureAvailable = true,
    this.mascotAvailable = true,
    this.onLanded,
    this.desktopComposition = false,
  });
  final bool connected, busy, connecting, hasError, motionEnabled;
  final int connectionAttempt;
  final bool textureAvailable, mascotAvailable;
  final bool desktopComposition;
  final double size;
  final VoidCallback? onLanded;

  @override
  State<_AtlasAnimatedPlanet> createState() => _AtlasAnimatedPlanetState();
}

enum _AtlasFlightStage {
  resting(0),
  launch(0.65),
  orbit(2.7),
  landing(0.58),
  landed(0),
  returning(0.68);

  const _AtlasFlightStage(this.seconds);
  final double seconds;
}

typedef _AtlasFlightFrame = ({_AtlasFlightStage stage, double progress});

typedef _AtlasReturnStart = ({
  double zoom,
  double lights,
  _AtlasPlanetPalette surface,
});

bool _inTakeoff(_AtlasFlightStage stage) =>
    stage == _AtlasFlightStage.launch || stage == _AtlasFlightStage.orbit;

double _surfaceLight(
  _AtlasFlightFrame frame,
  double lights,
  bool connecting,
  double phase,
  bool motion,
) {
  // 48 full pulses per rotation period, about 2.65 seconds each. The brief
  // neutral trough makes the waiting state distinct from an active connection.
  final wave = (0.5 - 0.5 * math.cos(phase * 48 * 2 * math.pi) - .08) / .92;
  final pulse = motion ? .18 * wave.clamp(0.0, 1.0) : 0.0;
  if (connecting || _inTakeoff(frame.stage)) return pulse;
  if (frame.stage == _AtlasFlightStage.landing) {
    return ui.lerpDouble(
      pulse,
      lights,
      Curves.easeInOut.transform(frame.progress),
    )!;
  }
  return lights;
}

double _flightZoom(_AtlasFlightFrame frame, double returnZoom) {
  return switch (frame.stage) {
    _AtlasFlightStage.landing => Curves.easeInOut.transform(frame.progress),
    _AtlasFlightStage.landed => 1,
    _AtlasFlightStage.returning =>
      returnZoom * (1 - Curves.easeInOut.transform(frame.progress)),
    _ => 0,
  };
}

class _AtlasAnimatedPlanetState extends State<_AtlasAnimatedPlanet>
    with SingleTickerProviderStateMixin, WidgetsBindingObserver {
  // Two rotations in this period, 55% of the previous 70-second rotation rate.
  static const _rotationPeriod = Duration(milliseconds: 127273);
  static const _periodSeconds = 127.273;
  late final AnimationController _controller;
  final _phase = ValueNotifier<double>(0);
  final _mascotMotion = _MascotMotion();
  final _lights = ValueNotifier<double>(0);
  final _flight = ValueNotifier<_AtlasFlightFrame>((
    stage: _AtlasFlightStage.resting,
    progress: 0,
  ));
  Map<_AtlasPlanetPalette, ui.Image>? _textures;
  Map<_DrOppoPose, _DrOppoSprite>? _mascots;
  ui.FragmentShader? _desktopShader;
  bool _focused = true;
  bool _paintMotion = false;
  int _lastFrame = -1;
  double _previousPhase = 0;
  double _lightElapsed = 0;
  double _flightElapsed = 0;
  _AtlasReturnStart? _returnStart;
  bool get _lit => widget.connected && !widget.hasError && !widget.busy;
  bool get _canLand =>
      widget.connected && !widget.hasError && !widget.connecting;

  @override
  void initState() {
    super.initState();
    _controller = AnimationController(vsync: this, duration: _rotationPeriod)
      ..addListener(_advance);
    WidgetsBinding.instance.addObserver(this);
    _focused = _hasAnimationFocus(WidgetsBinding.instance.lifecycleState);
    _lights.value = _lit ? 1 : 0;
    _mascots = _AtlasMascotAssets.ready;
    _textures = _AtlasGlobeTexture.ready;
    if (widget.desktopComposition) {
      _desktopShader = _DesktopGlobeAssets.ready?.createShader();
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (widget.textureAvailable) unawaited(_loadGlobe());
      if (widget.mascotAvailable && _mascots == null) unawaited(_loadMascots());
    });
  }

  Future<void> _loadMascots() async {
    final sprites = await _AtlasMascotAssets.load();
    if (mounted && _mascots != sprites) setState(() => _mascots = sprites);
  }

  Future<void> _loadGlobe() async {
    if (widget.desktopComposition) {
      if (_desktopShader != null) return;
      final assets = await _DesktopGlobeAssets.load();
      if (!mounted || !widget.desktopComposition) return;
      if (assets != null) {
        if (_desktopShader == null) {
          setState(() => _desktopShader = assets.createShader());
        }
        return;
      }
    }
    if (_textures != null) return;
    final textures = await _AtlasGlobeTexture.load();
    if (mounted && _textures != textures) setState(() => _textures = textures);
  }

  // Decorative painting is capped at 30 fps. It never rebuilds home controls.
  void _advance() {
    final frame = (_controller.value * _periodSeconds * 30).floor();
    if (frame == _lastFrame) return;
    _lastFrame = frame;
    final delta = (_controller.value - _previousPhase) % 1;
    _previousPhase = _controller.value;
    final seconds = delta * _periodSeconds;
    _advanceFlight(seconds);
    if (_lit && _lights.value < 1) {
      _lightElapsed += seconds;
      final progress = (_lightElapsed / 0.6).clamp(0.0, 1.0);
      _lights.value = progress * progress * (3 - 2 * progress);
    }
    _phase.value = _controller.value;
  }

  void _enterFlightStage(_AtlasFlightStage stage) {
    if (_flight.value.stage == stage) return;
    _flightElapsed = 0;
    _flight.value = (stage: stage, progress: 0);
    if (stage == _AtlasFlightStage.landed) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _canLand && _flight.value.stage == stage) {
          widget.onLanded?.call();
        }
      });
    }
  }

  void _advanceFlight(double seconds) {
    final stage = _flight.value.stage;
    if (stage.seconds == 0) return;
    _flightElapsed += seconds;
    if (_flightElapsed >= stage.seconds) {
      switch (stage) {
        case _AtlasFlightStage.launch:
          _enterFlightStage(_AtlasFlightStage.orbit);
          return;
        case _AtlasFlightStage.orbit:
          if (_canLand) {
            _enterFlightStage(_AtlasFlightStage.landing);
            return;
          }
          _flightElapsed %= stage.seconds;
        case _AtlasFlightStage.landing:
          _enterFlightStage(_AtlasFlightStage.landed);
          return;
        case _AtlasFlightStage.returning:
          _enterFlightStage(_AtlasFlightStage.resting);
          return;
        case _AtlasFlightStage.resting:
        case _AtlasFlightStage.landed:
          return;
      }
    }
    _flight.value = (stage: stage, progress: _flightElapsed / stage.seconds);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _updateMotion();
  }

  @override
  void didUpdateWidget(covariant _AtlasAnimatedPlanet oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.desktopComposition && !widget.desktopComposition) {
      _desktopShader?.dispose();
      _desktopShader = null;
    }
    if (widget.textureAvailable &&
        (!oldWidget.textureAvailable ||
            widget.desktopComposition != oldWidget.desktopComposition)) {
      unawaited(_loadGlobe());
    }
    if (widget.mascotAvailable &&
        !oldWidget.mascotAvailable &&
        _mascots == null) {
      unawaited(_loadMascots());
    }
    final wasLit =
        oldWidget.connected && !oldWidget.hasError && !oldWidget.busy;
    if (oldWidget.connected &&
        !widget.connected &&
        !widget.connecting &&
        !widget.hasError) {
      final frame = _flight.value;
      _returnStart = (
        zoom: _flightZoom(frame, 0),
        lights: _surfaceLight(
          frame,
          _lights.value,
          oldWidget.busy,
          _phase.value,
          _paintMotion,
        ),
        surface: _inTakeoff(frame.stage)
            ? _AtlasPlanetPalette.connecting
            : _AtlasPlanetPalette.select(
                connected: true,
                busy: oldWidget.busy,
                hasError: oldWidget.hasError,
              ),
      );
      _enterFlightStage(_AtlasFlightStage.returning);
    }
    if (_lit != wasLit) {
      _lightElapsed = 0;
      _lights.value = 0;
    }
    _updateMotion(
      fastConnect: widget.connectionAttempt != oldWidget.connectionAttempt,
    );
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final focused = _hasAnimationFocus(state);
    if (focused != _focused) setState(() => _focused = focused);
    _updateMotion();
  }

  void _updateMotion({bool fastConnect = false}) {
    final motionAllowed =
        widget.motionEnabled && !MediaQuery.disableAnimationsOf(context);
    final animate =
        motionAllowed &&
        _focused &&
        TickerMode.valuesOf(context).enabled &&
        (widget.connecting || (ModalRoute.isCurrentOf(context) ?? true));
    if (animate && !_controller.isAnimating) {
      _controller.repeat();
    } else if (!animate && _controller.isAnimating) {
      _controller.stop(canceled: false);
    }
    // Keep the last painted pose, lighting and flight progress on blur.
    // The clock resumes at the same phase when the window regains focus.
    if (!_focused && motionAllowed) return;
    _paintMotion = animate;
    if (!animate) _lights.value = _lit ? 1 : 0;
    final stage = _flight.value.stage;
    if (animate &&
        stage == _AtlasFlightStage.returning &&
        !widget.hasError &&
        !widget.connected &&
        !widget.connecting) {
      return;
    }
    if (widget.hasError || (!_canLand && !widget.connecting)) {
      _enterFlightStage(_AtlasFlightStage.resting);
    } else if (!animate) {
      _enterFlightStage(
        _canLand ? _AtlasFlightStage.landed : _AtlasFlightStage.resting,
      );
    } else if ((widget.connecting || fastConnect) &&
        (stage == _AtlasFlightStage.resting ||
            stage == _AtlasFlightStage.returning ||
            stage == _AtlasFlightStage.landed)) {
      _enterFlightStage(_AtlasFlightStage.launch);
    } else if (_canLand &&
        (stage == _AtlasFlightStage.resting ||
            stage == _AtlasFlightStage.returning)) {
      _enterFlightStage(_AtlasFlightStage.landed);
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _controller.dispose();
    _desktopShader?.dispose();
    _phase.dispose();
    _lights.dispose();
    _flight.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final palette = _AtlasPlanetPalette.select(
      connected: widget.connected,
      busy: widget.busy,
      hasError: widget.hasError,
    );
    return IgnorePointer(
      child: ExcludeSemantics(
        child: RepaintBoundary(
          key: const ValueKey('atlas-planet'),
          child: SizedBox.square(
            dimension: widget.size,
            child: KeyedSubtree(
              key: ValueKey('planet-${palette.name}'),
              child: CustomPaint(
                key: const ValueKey('atlas-planet-motion'),
                foregroundPainter: _AtlasGlobePainter(
                  phase: _phase,
                  lights: _lights,
                  flight: _flight,
                  returnStart: _returnStart,
                  mascotMotion: _mascotMotion,
                  animateMascot: _paintMotion,
                  texture: widget.textureAvailable ? _textures : null,
                  mascots: widget.mascotAvailable ? _mascots : null,
                  palette: palette,
                  desktopComposition: widget.desktopComposition,
                  desktopShader: widget.textureAvailable
                      ? _desktopShader
                      : null,
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

// State colors are baked once into each cached raster, including its land,
// ocean and clouds. This avoids renderer-dependent drawVertices tinting.
enum _AtlasPlanetPalette {
  disconnected(0xFFADADAD, 0xFF1A1A1A),
  connected(0xFF49EFC1, 0xFF03251A),
  error(0xFFFF6969, 0xFF321012),
  connecting(0xFFFFCF78, 0xFF322511);

  const _AtlasPlanetPalette(this.toneARGB, this.oceanARGB);
  final int toneARGB, oceanARGB;
  Color get tone => Color(toneARGB);
  Color get ocean => Color(oceanARGB);

  static _AtlasPlanetPalette select({
    required bool connected,
    required bool busy,
    required bool hasError,
  }) => hasError
      ? error
      : busy
      ? connecting
      : connected
      ? _AtlasPlanetPalette.connected
      : disconnected;
}

enum _DrOppoPose {
  flying('assets/mascot/droppo_flying.png', Offset(0.68, 0.30)),
  hovering('assets/mascot/droppo_hovering.png', Offset(0.64, 0.27)),
  waiting('assets/mascot/droppo_waiting.png', Offset(0.53, 0.46)),
  puzzled('assets/mascot/droppo_puzzled.png', Offset(0.59, 0.27)),
  peekLift('assets/mascot/droppo_peek_lift.png', Offset(.68, .38)),
  glide('assets/mascot/droppo_glide.png', Offset(.85, .38)),
  blink('assets/mascot/droppo_blink.png', Offset(.64, .27)),
  glasses('assets/mascot/droppo_glasses.png', Offset(.64, .27)),
  rising('assets/mascot/droppo_rising.png', Offset(0.70, 0.32)),
  pushOff('assets/mascot/droppo_push_off.png', Offset(0.71, 0.31)),
  recovering('assets/mascot/droppo_recovering.png', Offset(0.60, 0.30));

  const _DrOppoPose(this.asset, this.eyes);
  // Eye midpoint within the alpha-trimmed image, for frame registration.
  final Offset eyes;
  final String asset;
  static _DrOppoPose forPalette(_AtlasPlanetPalette palette) =>
      switch (palette) {
        _AtlasPlanetPalette.connected => hovering,
        _AtlasPlanetPalette.connecting => flying,
        _AtlasPlanetPalette.error => puzzled,
        _ => waiting,
      };
}

class _DrOppoSprite {
  _DrOppoSprite(this.image)
    : source = Rect.fromLTWH(
        0,
        0,
        image.width.toDouble(),
        image.height.toDouble(),
      );
  late final shader = ui.ImageShader(
    image,
    TileMode.clamp,
    TileMode.clamp,
    Matrix4.identity().storage,
    filterQuality: FilterQuality.medium,
  );
  final ui.Image image;
  final Rect source;
  late final waitingUV = [
    for (final p in _AtlasGlobePainter._faceGrid)
      Offset(
        source.left + p.u * source.width,
        source.top + p.v * source.height,
      ),
  ];

  static Future<_DrOppoSprite?> load(_DrOppoPose pose) async {
    try {
      final bytes = await rootBundle.load(pose.asset);
      final codec = await ui.instantiateImageCodec(
        bytes.buffer.asUint8List(bytes.offsetInBytes, bytes.lengthInBytes),
      );
      try {
        // Bundled cels are already cropped. Register them in asset space
        // without reading every decoded texture back to the UI isolate.
        return _DrOppoSprite((await codec.getNextFrame()).image);
      } finally {
        codec.dispose();
      }
    } catch (_) {
      return null;
    }
  }
}

class _AtlasMascotAssets {
  static Future<Map<_DrOppoPose, _DrOppoSprite>>? _pending;
  static Map<_DrOppoPose, _DrOppoSprite>? ready;
  static Future<Map<_DrOppoPose, _DrOppoSprite>> load() =>
      _pending ??= _create();

  static Future<Map<_DrOppoPose, _DrOppoSprite>> _create() async {
    final sprites = await Future.wait(
      _DrOppoPose.values.map(_DrOppoSprite.load),
    );
    return ready = Map.unmodifiable({
      for (final (index, pose) in _DrOppoPose.values.indexed)
        if (sprites[index] != null) pose: sprites[index]!,
    });
  }
}

class _DesktopGlobeAssets {
  const _DesktopGlobeAssets(this.program, this.night);
  final ui.FragmentProgram program;
  final ui.Image night;
  static Future<_DesktopGlobeAssets?>? _pending;
  static _DesktopGlobeAssets? ready;
  static Future<_DesktopGlobeAssets?> load() => _pending ??= _create();

  static Future<ui.Image> _image(String filename) async {
    final bytes = await rootBundle.load('assets/maps/$filename');
    final codec = await ui.instantiateImageCodec(
      bytes.buffer.asUint8List(bytes.offsetInBytes, bytes.lengthInBytes),
    );
    try {
      return (await codec.getNextFrame()).image;
    } finally {
      codec.dispose();
    }
  }

  static Future<_DesktopGlobeAssets?> _create() async {
    try {
      final program = await ui.FragmentProgram.fromAsset(
        'shaders/desktop_earth.frag',
      );
      return ready = _DesktopGlobeAssets(
        program,
        await _image('earth_night_atlas.png'),
      );
    } catch (_) {
      return null;
    }
  }

  ui.FragmentShader createShader() =>
      program.fragmentShader()
        ..setImageSampler(0, night, filterQuality: FilterQuality.medium);
}

class _AtlasGlobeTexture {
  // Four 768² fallback images occupy ~9 MiB. The desktop shader skips them.
  static const _side = 768;
  static Future<Map<_AtlasPlanetPalette, ui.Image>>? _pending;
  static Map<_AtlasPlanetPalette, ui.Image>? ready;
  static Future<Map<_AtlasPlanetPalette, ui.Image>> load() =>
      _pending ??= _create();

  static double _luminance(int r, int g, int b) =>
      r * 0.2126 + g * 0.7152 + b * 0.0722;

  static double _emission(int r, int g, int b) =>
      math.min(
        ((r - g * 0.88 - 3) / 20).clamp(0.0, 1.0),
        ((g - b * 1.10 - 2) / 24).clamp(0.0, 1.0),
      ) *
      ((math.max(r, g) - 35) / 35).clamp(0.0, 1.0);

  static double _emissionWithNeighbor(int r, int g, int b, double neighbor) {
    final warm = _emission(r, g, b);
    final luminance = _luminance(r, g, b);
    if (luminance <= 95 || neighbor <= 0.4) return warm;
    return math.max(warm, neighbor * ((luminance - 70) / 60).clamp(0.0, 1.0));
  }

  static double _emissionAt(Uint8List pixels, int x, int y) {
    final i = (y * _side + x) * 4;
    final r = pixels[i], g = pixels[i + 1], b = pixels[i + 2];
    var neighbor = 0.0;
    if (_luminance(r, g, b) > 95 && _emission(r, g, b) < 1) {
      for (final distance in const [1, 2]) {
        for (final dy in [-distance, 0, distance]) {
          for (final dx in [-distance, 0, distance]) {
            if (dx == 0 && dy == 0) continue;
            final n =
                (((y + dy).clamp(0, _side - 1) * _side) +
                    (x + dx).clamp(0, _side - 1)) *
                4;
            neighbor = math.max(
              neighbor,
              _emission(pixels[n], pixels[n + 1], pixels[n + 2]),
            );
          }
        }
      }
    }
    return _emissionWithNeighbor(r, g, b, neighbor);
  }

  static (int, int, int) mapPixel(
    int r,
    int g,
    int b,
    _AtlasPlanetPalette palette, {
    double? unlitLuminance,
    double? emissionAmount,
  }) {
    final light = emissionAmount ?? _emission(r, g, b);
    final luminance = _luminance(r, g, b);
    final terrain =
        luminance * (1 - light) +
        (unlitLuminance ?? math.min(luminance, 28.0)) * light;
    int channel(double value) => value.round().clamp(0, 255);
    switch (palette) {
      case _AtlasPlanetPalette.connected:
        // Broad emerald terrain retains near-mint cloud relief instead of the
        // flat dark-green result of the old projected atlas. Gold stays gold.
        final green = math.min(
          255.0,
          math.max(g.toDouble(), 18 + luminance * 1.12),
        );
        final red = math.min(r.toDouble(), green * 0.74);
        final blue = math.min(b.toDouble(), green * 0.82);
        return (
          channel(red * (1 - light) + r * light),
          channel(green * (1 - light) + g * light),
          channel(blue * (1 - light) + b * light),
        );
      case _AtlasPlanetPalette.disconnected:
        final gray = channel(16 + terrain * 0.92);
        return (gray, gray, gray);
      case _AtlasPlanetPalette.error:
        return (
          channel(22 + terrain * 1.22),
          channel(4 + terrain * 0.38),
          channel(12 + terrain * 0.49),
        );
      case _AtlasPlanetPalette.connecting:
        return (
          channel(23 + terrain * 1.12),
          channel(13 + terrain * 0.75),
          channel(4 + terrain * 0.27),
        );
    }
  }

  static double _unlitNeighborhood(
    Uint8List pixels,
    Float32List emission,
    int x,
    int y,
  ) {
    var sum = 0.0, weight = 0.0;
    for (final dy in const [-4, 0, 4]) {
      for (final dx in const [-4, 0, 4]) {
        final i =
            (((y + dy).clamp(0, _side - 1) * _side) +
                (x + dx).clamp(0, _side - 1)) *
            4;
        final unlit = (1 - emission[i ~/ 4]) * pixels[i + 3] / 255;
        sum += _luminance(pixels[i], pixels[i + 1], pixels[i + 2]) * unlit;
        weight += unlit;
      }
    }
    return weight > 0.2 ? sum / weight : 28;
  }

  static Future<ui.Image> _imageFromPixels(Uint8List pixels) {
    final completer = Completer<ui.Image>();
    ui.decodeImageFromPixels(
      pixels,
      _side,
      _side,
      ui.PixelFormat.rgba8888,
      completer.complete,
    );
    return completer.future;
  }

  static Future<Map<_AtlasPlanetPalette, ui.Image>> _create() async {
    final surfaces = <_AtlasPlanetPalette, ui.Image>{};
    try {
      final source = await rootBundle.load(
        'assets/maps/earth_night_globe.webp',
      );
      final codec = await ui.instantiateImageCodec(
        source.buffer.asUint8List(source.offsetInBytes, source.lengthInBytes),
        targetWidth: _side,
        targetHeight: _side,
      );
      late final Uint8List pixels;
      try {
        final image = (await codec.getNextFrame()).image;
        try {
          final data = await image.toByteData(
            format: ui.ImageByteFormat.rawStraightRgba,
          );
          if (data == null) return {};
          pixels = data.buffer.asUint8List(
            data.offsetInBytes,
            data.lengthInBytes,
          );
        } finally {
          image.dispose();
        }
      } finally {
        codec.dispose();
      }
      final mapped = await compute(
        _mapSurfaces,
        pixels,
        debugLabel: 'Earth palettes',
      );
      for (final entry in mapped.entries) {
        surfaces[entry.key] = await _imageFromPixels(entry.value);
      }
      return ready = Map.unmodifiable(surfaces);
    } catch (_) {
      for (final image in surfaces.values) {
        image.dispose();
      }
      return {};
    }
  }

  static Map<_AtlasPlanetPalette, Uint8List> _mapSurfaces(Uint8List pixels) {
    final emission = Float32List(_side * _side);
    for (var y = 0; y < _side; y++) {
      for (var x = 0; x < _side; x++) {
        emission[y * _side + x] = _emissionAt(pixels, x, y);
      }
    }
    final terrain = Float32List(_side * _side);
    for (var y = 0; y < _side; y++) {
      for (var x = 0; x < _side; x++) {
        final i = (y * _side + x) * 4;
        terrain[y * _side + x] = emission[i ~/ 4] > 0
            ? _unlitNeighborhood(pixels, emission, x, y)
            : _luminance(pixels[i], pixels[i + 1], pixels[i + 2]);
      }
    }
    final surfaces = <_AtlasPlanetPalette, Uint8List>{};
    for (final palette in _AtlasPlanetPalette.values) {
      final mapped = Uint8List(pixels.length);
      for (var i = 0; i < pixels.length; i += 4) {
        final alpha = pixels[i + 3];
        if (alpha == 0) continue;
        final (r, g, b) = mapPixel(
          pixels[i],
          pixels[i + 1],
          pixels[i + 2],
          palette,
          unlitLuminance: terrain[i ~/ 4],
          emissionAmount: emission[i ~/ 4],
        );
        // decodeImageFromPixels expects premultiplied RGBA.
        mapped[i] = (r * alpha / 255).round();
        mapped[i + 1] = (g * alpha / 255).round();
        mapped[i + 2] = (b * alpha / 255).round();
        mapped[i + 3] = alpha;
      }
      surfaces[palette] = mapped;
    }
    return surfaces;
  }
}

typedef _MascotFrame = ({
  Rect bounds,
  double roll,
  Map<_DrOppoPose, double> weights,
});

// Keep the last visible frame so a retry or cancellation starts exactly there.
class _MascotMotion {
  _MascotFrame? last, departure;
  _DrOppoPose? target;
  Size? viewport;
  double started = 0;
  List<_DrOppoPose> via = const [];

  _MascotFrame sample(
    _DrOppoPose next,
    Rect bounds,
    double roll,
    Size size,
    double seconds,
    bool animate,
    Iterable<_DrOppoPose> available,
  ) {
    final end = (bounds: bounds, roll: roll, weights: {next: 1.0});
    // The desktop scene resizes throughout connection transitions. Carry
    // both saved poses into the current coordinate system on each frame.
    final oldSize = viewport;
    if (oldSize != null && oldSize != size && !oldSize.isEmpty) {
      _MascotFrame? rescale(_MascotFrame? frame) {
        if (frame == null) return null;
        final rect = frame.bounds;
        final sx = size.width / oldSize.width,
            sy = size.height / oldSize.height;
        return (
          bounds: Rect.fromLTWH(
            rect.left * sx,
            rect.top * sy,
            rect.width * sx,
            rect.height * sy,
          ),
          roll: frame.roll,
          weights: frame.weights,
        );
      }

      last = rescale(last);
      departure = rescale(departure);
    }
    if (!animate || last == null) {
      departure = null;
    } else if (target != next) {
      departure = last;
      started = seconds;
      via = (switch (next) {
        _DrOppoPose.flying => [
          _DrOppoPose.peekLift,
          _DrOppoPose.rising,
          _DrOppoPose.pushOff,
        ],
        _DrOppoPose.hovering => <_DrOppoPose>[],
        _DrOppoPose.waiting => [
          _DrOppoPose.glide,
          _DrOppoPose.recovering,
          _DrOppoPose.peekLift,
        ],
        _ => [_DrOppoPose.recovering],
      }).where(available.contains).toList();
    }
    target = next;
    viewport = size;
    final from = departure;
    final elapsed =
        (seconds - started) % _AtlasAnimatedPlanetState._periodSeconds;
    final duration = next == _DrOppoPose.flying
        ? _AtlasFlightStage.launch.seconds
        : next == _DrOppoPose.waiting
        ? _AtlasFlightStage.returning.seconds
        : 0.55;
    if (from == null || elapsed >= duration) {
      departure = null;
      return last = end;
    }
    final p = (elapsed / duration).clamp(0.0, 1.0);
    final frames = [
      from.weights,
      for (final pose in via) {pose: 1.0},
      end.weights,
    ];
    final segment = p * (frames.length - 1);
    final index = segment.floor().clamp(0, frames.length - 2);
    final t = Curves.easeInOut.transform((segment - index).clamp(0.0, 1.0));
    final weights = <_DrOppoPose, double>{};
    for (final key in {...frames[index].keys, ...frames[index + 1].keys}) {
      final value = ui.lerpDouble(
        frames[index][key] ?? 0,
        frames[index + 1][key] ?? 0,
        t,
      )!;
      if (value > 0) weights[key] = value;
    }
    final travel = Curves.easeInOut.transform(p);
    return last = (
      bounds: Rect.lerp(from.bounds, bounds, travel)!,
      roll: ui.lerpDouble(from.roll, roll, travel)!,
      weights: weights,
    );
  }
}

class _AtlasGlobePainter extends CustomPainter {
  _AtlasGlobePainter({
    required this.phase,
    required this.lights,
    required this.flight,
    required this.returnStart,
    required this.mascotMotion,
    required this.animateMascot,
    required this.texture,
    required this.mascots,
    required this.palette,
    required this.desktopComposition,
    required this.desktopShader,
  }) : super(repaint: Listenable.merge([phase, lights, flight]));

  final ValueNotifier<double> phase, lights;
  final ValueNotifier<_AtlasFlightFrame> flight;
  final _AtlasReturnStart? returnStart;
  final _MascotMotion mascotMotion;
  final bool animateMascot;
  final Map<_AtlasPlanetPalette, ui.Image>? texture;
  final Map<_DrOppoPose, _DrOppoSprite>? mascots;
  final _AtlasPlanetPalette palette;
  final bool desktopComposition;
  final ui.FragmentShader? desktopShader;
  Color get tone => palette.tone;
  bool get _inFlight => switch (flight.value.stage) {
    _AtlasFlightStage.launch ||
    _AtlasFlightStage.orbit ||
    _AtlasFlightStage.landing => true,
    _ => false,
  };
  _DrOppoPose get pose =>
      _inFlight ? _DrOppoPose.flying : _DrOppoPose.forPalette(palette);
  double get _flightProgress =>
      Curves.easeInOut.transform(flight.value.progress);
  double get _landingZoom => _flightZoom(flight.value, returnStart?.zoom ?? 0);
  _AtlasReturnStart? get _returning =>
      flight.value.stage == _AtlasFlightStage.returning ? returnStart : null;
  double _orbitAngle(double progress) => math.pi * (0.1 + 2 * progress);
  double get tilt => math.sin(phase.value * 2 * math.pi) * math.pi / 180;
  double _float(Size size) {
    final distance =
        math.sin(phase.value * 2 * math.pi) *
        math.min(3.0, size.shortestSide * 0.006);
    if (!desktopComposition || palette != _AtlasPlanetPalette.disconnected) {
      return distance;
    }
    return _returning == null ? 0 : distance * (1 - _flightProgress);
  }

  double get _globeScale => desktopComposition
      ? 0.75 - 0.08 * _landingZoom
      : 0.85 - 0.10 * _landingZoom;

  static double _surfaceRadius(Rect globe) => globe.width * .432;

  Rect globeBounds(Size size) => Rect.fromCenter(
    center: size.center(Offset(0, _float(size))),
    width: size.shortestSide * _globeScale,
    height: size.shortestSide * _globeScale,
  );

  Rect _restingBounds(Size size, _DrOppoPose pose) {
    final d = size.shortestSide;
    final origin = size.center(Offset.zero) - Offset(d / 2, d / 2);
    final box = switch (pose) {
      _DrOppoPose.flying || _DrOppoPose.hovering => Rect.fromLTWH(
        d * 0.595,
        d * 0.025,
        d * 0.33,
        d * 0.235,
      ),
      _DrOppoPose.waiting => Rect.fromLTWH(
        0,
        0,
        d * 0.28,
        d * (desktopComposition ? 0.275 : 0.245),
      ),
      _ => Rect.fromLTWH(d * 0.675, d * 0.015, d * 0.23, d * 0.235),
    };
    final source =
        mascots?[pose]?.source.size ??
        switch (pose) {
          _DrOppoPose.flying => const Size(1.55, 1),
          _DrOppoPose.waiting => const Size(1.125, 1),
          _ => const Size(0.7, 1),
        };
    final fitted = applyBoxFit(BoxFit.contain, source, box.size).destination;
    if (pose == _DrOppoPose.waiting) {
      final globe = globeBounds(size);
      final radius = _surfaceRadius(globe);
      // The bust peeks over the crown. The silver chestpiece is at (.80,.91)
      // in the trimmed sprite; the cable hangs below it on the other side.
      final discX = radius * .18;
      final discY =
          globe.center.dy -
          math.sqrt(radius * radius - discX * discX) +
          radius * .026;
      final height = math.min(
        fitted.height,
        (discY - origin.dy - d * .003) / .925,
      );
      final width = height * source.aspectRatio;
      final left = discX - width * .80;
      // The painted hem is at 89% of the sprite height. Bury even its
      // furthest corner below the sphere; the circle then cuts the whole cape.
      final farX = math.max(left.abs(), (left + width).abs());
      final farRim =
          globe.center.dy -
          math.sqrt(math.max(0.0, radius * radius - farX * farX));
      final top = math.max(discY - height * .925, farRim - height * .88 + 1);
      return Rect.fromLTWH(globe.center.dx + left, top, width, height);
    }
    final centerX = box.center.dx;
    final radius = _surfaceRadius(globeBounds(size));
    final dx = centerX - d * .5;
    final rimY = d * .5 - math.sqrt(math.max(0.0, radius * radius - dx * dx));
    // The airborne poses hover just above the limb. Fit their full silhouettes,
    // including the raised fist, even at the smallest supported scene size.
    final bottom = rimY + _float(size) - d * .012;
    final height = math.min(fitted.height, bottom - d * .006);
    final width = height * source.aspectRatio;
    return Rect.fromLTWH(
      centerX - width / 2,
      bottom - height,
      width,
      height,
    ).shift(origin);
  }

  Rect _orbitBounds(Size size, double progress) {
    final angle = _orbitAngle(progress);
    final depth = math.sin(angle);
    final d = size.shortestSide;
    final base = _restingBounds(size, _DrOppoPose.flying).size;
    final center =
        globeBounds(size).center +
        Offset(
          math.cos(angle) * d * 0.33,
          (-math.cos(angle) * 0.31 + depth * 0.09) * d,
        );
    return Rect.fromCenter(
      center: center,
      width: base.width * (0.84 + depth * 0.14),
      height: base.height * (0.84 + depth * 0.14),
    );
  }

  Rect mascotBounds(Size size) {
    final stage = flight.value.stage;
    if (stage == _AtlasFlightStage.orbit) {
      return _orbitBounds(size, flight.value.progress);
    }
    final hero = _restingBounds(size, pose);
    if (stage == _AtlasFlightStage.landing) {
      return Rect.lerp(_orbitBounds(size, 1), hero, _flightProgress)!;
    }
    if (stage == _AtlasFlightStage.launch) {
      final seated = _restingBounds(size, _DrOppoPose.waiting);
      final target = _orbitBounds(size, 0);
      final lift =
          math.sin(math.pi * _flightProgress) * size.shortestSide * 0.035;
      return Rect.fromCenter(
        center:
            Offset.lerp(seated.center, target.center, _flightProgress)! -
            Offset(0, lift),
        width: target.width,
        height: target.height,
      );
    }
    return hero;
  }

  void _paintMascot(Canvas canvas, Size size) {
    final bounds = mascotBounds(size);
    final roll = switch (flight.value.stage) {
      _AtlasFlightStage.orbit =>
        math.cos(_orbitAngle(flight.value.progress)) * 0.13,
      _AtlasFlightStage.landing => 0.13 * (1 - _flightProgress),
      _AtlasFlightStage.launch => 0.13 * _flightProgress,
      _ => 0.0,
    };
    final sprites = mascots;
    if (sprites == null || sprites.isEmpty) return;
    final frame = mascotMotion.sample(
      pose,
      bounds,
      roll,
      size,
      phase.value * _AtlasAnimatedPlanetState._periodSeconds,
      animateMascot,
      sprites.keys,
    );
    final seconds = phase.value * _AtlasAnimatedPlanetState._periodSeconds;
    var weights = frame.weights;
    final hovering = animateMascot && weights[_DrOppoPose.hovering] == 1;
    if (hovering) {
      // Two extra cels, timed independently of the connection progress.
      final gesture = (seconds + 2) % 12;
      final blink = (seconds + 1) % 4;
      final adjust = gesture < .94;
      final amount = adjust
          ? math.min(gesture / .24, (.94 - gesture) / .26).clamp(0.0, 1.0)
          : blink < .18
          ? math.sin(math.pi * blink / .18)
          : 0.0;
      final cel = adjust ? _DrOppoPose.glasses : _DrOppoPose.blink;
      if (amount > 0 && sprites.containsKey(cel)) {
        weights = {_DrOppoPose.hovering: 1 - amount, cel: amount};
      }
    }
    final height = frame.bounds.height;
    final layers = [
      for (final entry in weights.entries)
        if (sprites[entry.key] case final sprite?)
          (
            kind: entry.key,
            sprite: sprite,
            weight: entry.value,
            eyes: entry.key.eyes,
            width: height * sprite.source.width / sprite.source.height,
          ),
    ];
    var eyeCenter = Offset.zero;
    for (final layer in layers) {
      eyeCenter +=
          Offset(
            (layer.eyes.dx - .5) * layer.width,
            (layer.eyes.dy - .5) * height,
          ) *
          layer.weight;
    }
    canvas.save();
    final returning = flight.value.stage == _AtlasFlightStage.returning;
    final dip = returning
        ? math.pow(math.sin(math.pi * _flightProgress), 2) *
              size.shortestSide *
              .14
        : 0.0;
    final center =
        frame.bounds.center +
        Offset(0, dip + (hovering ? math.sin(seconds * 2) * height * .044 : 0));
    mascotMotion.last = (
      bounds: Rect.fromCenter(
        center: center,
        width: frame.bounds.width,
        height: height,
      ),
      roll: frame.roll,
      weights: weights,
    );
    canvas.translate(center.dx, center.dy);
    canvas.rotate(frame.roll);
    final blending = layers.length > 1;
    if (blending) {
      // Sum premultiplied sprite colors on a transparent layer. Overlapping
      // faces stay opaque even halfway between two hand-drawn poses.
      canvas.saveLayer(
        Rect.fromCircle(center: Offset.zero, radius: height * 1.5),
        Paint(),
      );
    }
    for (final layer in layers) {
      final rect = Rect.fromLTWH(
        eyeCenter.dx - layer.eyes.dx * layer.width,
        eyeCenter.dy - layer.eyes.dy * height,
        layer.width,
        height,
      );
      canvas.save();
      if (layer.kind == _DrOppoPose.waiting ||
          (returning && dip > .01) ||
          layer.kind == _DrOppoPose.peekLift) {
        final globe = globeBounds(size);
        final delta = globe.center - center;
        final local = Offset(
          delta.dx * math.cos(frame.roll) + delta.dy * math.sin(frame.roll),
          delta.dy * math.cos(frame.roll) - delta.dx * math.sin(frame.roll),
        );
        final hidden = Path()
          ..addOval(
            Rect.fromCircle(center: local, radius: _surfaceRadius(globe)),
          );
        canvas.clipPath(
          Path.combine(
            PathOperation.difference,
            Path()..addRect(rect.inflate(1)),
            hidden,
          ),
        );
      }
      final paint = Paint()
        ..filterQuality = FilterQuality.medium
        ..blendMode = blending ? BlendMode.plus : BlendMode.srcOver
        ..color = Colors.white.withValues(alpha: layer.weight);
      if (layer.kind == _DrOppoPose.waiting && animateMascot) {
        _paintWaitingFace(canvas, layer.sprite, rect, seconds, paint);
      } else if (hovering) {
        _paintCape(canvas, layer.sprite, rect, seconds, paint);
      } else {
        canvas.drawImageRect(
          layer.sprite.image,
          layer.sprite.source,
          rect,
          paint,
        );
      }
      canvas.restore();
      if (layer.kind == _DrOppoPose.waiting) {
        _paintLooseCable(
          canvas,
          layer.sprite,
          rect,
          animateMascot ? seconds : 0,
          animateMascot,
          layer.weight,
        );
      }
    }
    if (blending) canvas.restore();
    canvas.restore();
  }

  // Deform the original painting only around the ears and inner brows.
  static const _faceCols = 22, _faceRows = 18;
  static final _faceGrid = [
    for (var y = 0; y <= _faceRows; y++)
      for (var x = 0; x <= _faceCols; x++)
        _faceVertex(x / _faceCols, y / _faceRows),
  ];
  static ({double u, double v, double ear, double brow, double inward})
  _faceVertex(double u, double v) {
    double influence(double x, double y, double rx, double ry) {
      final a = (u - x) / rx, b = (v - y) / ry;
      final k = (1 - a * a - b * b).clamp(0.0, 1.0);
      return k * k;
    }

    final ear = influence(.115, .35, .22, .22) - influence(.895, .29, .22, .21);
    final left = influence(.48, .402, .115, .075);
    final right = influence(.595, .35, .085, .07);
    return (u: u, v: v, ear: ear, brow: left + right, inward: left - right);
  }

  static final _faceIndices = [
    for (var y = 0; y < _faceRows; y++)
      for (var x = 0; x < _faceCols; x++)
        for (final k in [0, 1, _faceCols + 1, 1, _faceCols + 2, _faceCols + 1])
          y * (_faceCols + 1) + x + k,
  ];
  void _paintWaitingFace(
    Canvas canvas,
    _DrOppoSprite sprite,
    Rect rect,
    double t,
    Paint paint,
  ) {
    final cycle = t % 3.8;
    final twitch = cycle < .65
        ? math.sin(cycle * math.pi / .65) * math.sin(cycle * 14)
        : 0.0;
    final frown = math.pow(math.max(0.0, math.sin(t * 1.5)), 3).toDouble();
    final positions = [
      for (final p in _faceGrid)
        Offset(
          rect.left + rect.width * (p.u + .009 * p.inward * frown),
          rect.top +
              rect.height *
                  (p.v + .050 * p.ear * twitch + .026 * p.brow * frown),
        ),
    ];
    final mesh = ui.Vertices(
      ui.VertexMode.triangles,
      positions,
      textureCoordinates: sprite.waitingUV,
      indices: _faceIndices,
    );
    canvas.drawVertices(mesh, BlendMode.srcOver, paint..shader = sprite.shader);
    mesh.dispose();
  }

  // The painted sleeve and fingers sit behind the sphere. Only the cable
  // emerging from the grip continues down the front of the globe.
  // Cross sections traced from the blue jacket and exposed copper in the
  // original 640 × 488 waiting pose: source y, left, right and hanging y.
  static const _cableRows = <(double, double, double, double)>[
    (373, 187, 203, 373),
    (383, 188, 205, 386),
    (393, 189, 207, 412),
    (400, 190, 208, 449),
    (407, 191, 209, 490),
    (415, 192, 210, 535),
    (420, 193, 209, 558),
    (430, 193, 212, 571),
    (441, 191, 217, 585),
    (449, 189, 220, 595),
    (463, 186, 224, 610),
    (487, 183, 226, 635),
  ];

  void _paintLooseCable(
    Canvas canvas,
    _DrOppoSprite sprite,
    Rect rect,
    double t,
    bool animated,
    double opacity,
  ) {
    final sway = animated
        ? .048 * math.sin(t * 2.25) + .016 * math.sin(t * 3.4)
        : 0.0;
    final vertices = <Offset>[];
    final uv = <Offset>[];
    var tip = Offset.zero;
    for (final (sy, left, right, dy) in _cableRows) {
      final p = (dy - 373) / (635 - 373);
      final bend = (.020 * math.sin(math.pi * p) - .032 * p + sway * p) * p;
      for (final x in [left, right]) {
        vertices.add(
          Offset(
            rect.left + (x / 640 + bend) * rect.width,
            rect.top + dy / 488 * rect.height,
          ),
        );
        uv.add(
          Offset(x / 640 * sprite.image.width, sy / 488 * sprite.image.height),
        );
      }
      tip = Offset((left + right) / 12.8 + bend * 100, dy / 4.88);
    }
    final strip = ui.Vertices(
      ui.VertexMode.triangleStrip,
      vertices,
      textureCoordinates: uv,
    );
    canvas.drawVertices(
      strip,
      BlendMode.srcOver,
      Paint()
        ..shader = sprite.shader
        ..color = Colors.white.withValues(alpha: opacity),
    );
    strip.dispose();
    canvas.save();
    canvas.translate(rect.left, rect.top);
    canvas.scale(rect.width / 100, rect.height / 100);
    final burst = t % 2.75;
    if (animated && burst < .24) {
      final phase = burst / .24;
      final spark = Paint()
        ..strokeCap = StrokeCap.round
        ..strokeWidth = 1.25
        ..color = const Color(0xFFC6FFF0)
            .withValues(alpha: opacity * (1 - phase));
      for (var i = 0; i < 3; i++) {
        final dir = Offset.fromDirection(-.65 + i * 1.97);
        canvas.drawLine(
          tip + dir * (3 + 6 * phase),
          tip + dir * (6 + 9 * phase),
          spark,
        );
      }
    }
    canvas.restore();
  }

  // A small textured grid bends only the free edge of the cape.
  static final _capeIndices = <int>[
    for (var y = 0; y < 6; y++)
      for (var x = 0; x < 5; x++) ...[
        y * 6 + x,
        y * 6 + x + 1,
        y * 6 + x + 6,
        y * 6 + x + 1,
        y * 6 + x + 7,
        y * 6 + x + 6,
      ],
  ];
  void _paintCape(
    Canvas canvas,
    _DrOppoSprite sprite,
    Rect rect,
    double t,
    Paint paint,
  ) {
    final positions = <Offset>[], texture = <Offset>[];
    for (var y = 0; y <= 6; y++) {
      for (var x = 0; x <= 5; x++) {
        final u = x / 5, v = y / 6;
        final edge =
            (1 - u / .53).clamp(0.0, 1.0) * ((v - .32) / .22).clamp(0.0, 1.0);
        final wave = edge * math.sin(t * 3.1 + u * 7 - v * 3);
        positions.add(
          Offset(
            rect.left + (u + .013 * wave) * rect.width,
            rect.top + (v + .037 * wave) * rect.height,
          ),
        );
        texture.add(
          Offset(
            sprite.source.left + u * sprite.source.width,
            sprite.source.top + v * sprite.source.height,
          ),
        );
      }
    }
    final mesh = ui.Vertices(
      ui.VertexMode.triangles,
      positions,
      textureCoordinates: texture,
      indices: _capeIndices,
    );
    canvas.drawVertices(mesh, BlendMode.srcOver, paint..shader = sprite.shader);
    mesh.dispose();
  }

  void _paintDesktopGlobe(
    Canvas canvas,
    Rect globe,
    ui.FragmentShader shader,
    _AtlasPlanetPalette surface,
  ) {
    final radius = _surfaceRadius(globe);
    if (radius <= 0) return;
    final from = _returning;
    final tint = from?.surface ?? surface;
    final light =
        from?.lights ??
        _surfaceLight(
          flight.value,
          lights.value,
          surface == _AtlasPlanetPalette.connecting,
          phase.value,
          animateMascot,
        );
    shader
      ..setFloat(0, radius)
      // The shared controller wraps after exactly two revolutions.
      ..setFloat(1, .04 - phase.value * 2)
      ..setFloat(2, tint == _AtlasPlanetPalette.error ? 1 : 0)
      ..setFloat(3, light)
      ..setFloat(
        4,
        tint == _AtlasPlanetPalette.disconnected
            ? 1
            : from != null
            ? _flightProgress
            : 0,
      );
    canvas.save();
    canvas.translate(globe.center.dx, globe.center.dy);
    canvas.drawRect(
      Rect.fromCircle(center: Offset.zero, radius: radius * 1.01),
      Paint()..shader = shader,
    );
    canvas.restore();
  }

  Paint _texturePaint(_AtlasPlanetPalette surface, double light) {
    final paint = Paint()..filterQuality = FilterQuality.medium;
    if ((desktopComposition || Platform.isAndroid) &&
        (surface == _AtlasPlanetPalette.connected ||
            surface == _AtlasPlanetPalette.connecting)) {
      const saturation = .37;
      final r = .2126 * (1 - saturation);
      final g = .7152 * (1 - saturation);
      final b = .0722 * (1 - saturation);
      paint.colorFilter = ColorFilter.matrix([
        r + saturation,
        g,
        b,
        0,
        0,
        r,
        g + saturation,
        b,
        0,
        0,
        r,
        g,
        b + saturation,
        0,
        0,
        0,
        0,
        0,
        1,
        0,
      ]);
    } else if (!desktopComposition &&
        surface == _AtlasPlanetPalette.connected &&
        light < 1) {
      final dim = 1 - light;
      paint.colorFilter = ColorFilter.matrix([
        1 - 0.75 * dim,
        0,
        0,
        0,
        0,
        -0.45 * dim,
        1,
        0,
        0,
        0,
        0,
        0,
        1 - 0.60 * dim,
        0,
        0,
        0,
        0,
        0,
        1,
        0,
      ]);
    }
    return paint;
  }

  @override
  void paint(Canvas canvas, Size size) {
    final center = size.center(Offset.zero);
    final globe = globeBounds(size);
    final orbiting = flight.value.stage == _AtlasFlightStage.orbit;
    final behind = orbiting && math.sin(_orbitAngle(flight.value.progress)) < 0;
    final surface = _inTakeoff(flight.value.stage)
        ? _AtlasPlanetPalette.connecting
        : palette;
    final tintedFallback = desktopComposition || Platform.isAndroid;
    ui.Image? imageFor(_AtlasPlanetPalette state) =>
        texture?[tintedFallback && state == _AtlasPlanetPalette.connecting
            ? _AtlasPlanetPalette.connected
            : state];
    final image = imageFor(surface);
    if (behind) _paintMascot(canvas, size);
    if (desktopShader case final shader?) {
      _paintDesktopGlobe(canvas, globe, shader, surface);
      if (!behind) _paintMascot(canvas, size);
      return;
    }
    canvas.save();
    canvas.translate(center.dx, center.dy + _float(size));
    canvas.rotate(tilt);
    canvas.translate(-center.dx, -center.dy - _float(size));
    if (image != null) {
      final light = _surfaceLight(
        flight.value,
        lights.value,
        surface == _AtlasPlanetPalette.connecting,
        phase.value,
        animateMascot,
      );
      final paint = _texturePaint(surface, light);
      if (orbiting && !tintedFallback) {
        paint.color = Colors.white.withValues(
          alpha: 0.90 + math.sin(flight.value.progress * math.pi * 4) * 0.07,
        );
      }
      // The bundled raster has transparent margins and a slightly elliptical
      // limb. Map its opaque surface to the same circle as the GPU globe.
      final src = Rect.fromLTRB(
        image.width * .074,
        image.height * .084,
        image.width * .926,
        image.height * .916,
      );
      final disk = Rect.fromCircle(
        center: globe.center,
        radius: _surfaceRadius(globe),
      );
      canvas.clipPath(Path()..addOval(disk));
      void drawSurface(
        ui.Image raster,
        _AtlasPlanetPalette state,
        double sunlight,
        Paint brush,
        double opacity,
      ) {
        if (tintedFallback &&
            (state == _AtlasPlanetPalette.connected ||
                state == _AtlasPlanetPalette.connecting)) {
          final gray = texture?[_AtlasPlanetPalette.disconnected];
          canvas.saveLayer(
            globe,
            Paint()..color = Colors.white.withValues(alpha: opacity),
          );
          if (gray != null && sunlight < 1) {
            canvas.drawImageRect(
              gray,
              src,
              disk,
              Paint()..filterQuality = FilterQuality.medium,
            );
          }
          if (sunlight > 0) {
            canvas.saveLayer(
              globe,
              Paint()..color = Colors.white.withValues(alpha: sunlight),
            );
            canvas.drawImageRect(raster, src, disk, brush);
            canvas.drawRect(
              globe,
              Paint()
                ..blendMode = BlendMode.srcATop
                ..shader = ui.Gradient.linear(
                  globe.topLeft,
                  globe.bottomRight,
                  [
                    const Color(0xA6EDCA91),
                    const Color(0x834E81BD),
                    const Color(0x32244575),
                  ],
                  [0.06, 0.48, 0.85],
                ),
            );
            canvas.restore();
          }
          canvas.restore();
        } else {
          if (opacity < 1) {
            brush.color = Colors.white.withValues(alpha: opacity);
          }
          canvas.drawImageRect(raster, src, disk, brush);
        }
      }

      drawSurface(image, surface, light, paint, 1);
      if (_returning case final from?) {
        final previous = imageFor(from.surface);
        if (previous != null && previous != image) {
          drawSurface(
            previous,
            from.surface,
            from.lights,
            _texturePaint(from.surface, from.lights),
            1 - _flightProgress,
          );
        }
      }
    } else {
      // Optional artwork never replaces or blocks the actual connect action.
      final radius = _surfaceRadius(globe);
      canvas.drawCircle(globe.center, radius, Paint()..color = palette.ocean);
      canvas.drawCircle(
        globe.center,
        radius,
        Paint()
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1
          ..color = tone.withValues(alpha: 0.75),
      );
    }
    canvas.restore();
    if (!behind) _paintMascot(canvas, size);
  }

  @override
  bool shouldRepaint(covariant _AtlasGlobePainter oldDelegate) =>
      oldDelegate.phase != phase ||
      oldDelegate.lights != lights ||
      oldDelegate.flight != flight ||
      oldDelegate.animateMascot != animateMascot ||
      oldDelegate.texture != texture ||
      oldDelegate.returnStart != returnStart ||
      oldDelegate.mascots != mascots ||
      oldDelegate.desktopComposition != desktopComposition ||
      oldDelegate.desktopShader != desktopShader ||
      oldDelegate.palette != palette;
}

@visibleForTesting
Widget buildAtlasPlanetForTesting({
  bool connected = false,
  bool busy = false,
  bool connecting = false,
  int connectionAttempt = 0,
  bool hasError = false,
  bool motionEnabled = true,
  bool textureAvailable = true,
  bool mascotAvailable = true,
  bool desktopComposition = false,
  VoidCallback? onLanded,
  double size = 280,
}) => _AtlasAnimatedPlanet(
  connected: connected,
  busy: busy,
  connecting: connecting,
  connectionAttempt: connectionAttempt,
  hasError: hasError,
  motionEnabled: motionEnabled,
  textureAvailable: textureAvailable,
  mascotAvailable: mascotAvailable,
  desktopComposition: desktopComposition,
  onLanded: onLanded,
  size: size,
);

@visibleForTesting
Future<bool> preloadAtlasPlanetForTesting() async {
  final desktop = await _DesktopGlobeAssets.load();
  final textures = await _AtlasGlobeTexture.load();
  await _AtlasMascotAssets.load();
  return desktop != null &&
      textures.length == _AtlasPlanetPalette.values.length;
}

// Borrowed cached image: test callers must not dispose it.
@visibleForTesting
Future<ui.Image?> atlasPlanetTextureForTesting({
  bool connected = false,
  bool busy = false,
  bool hasError = false,
}) async =>
    (await _AtlasGlobeTexture.load())[_AtlasPlanetPalette.select(
      connected: connected,
      busy: busy,
      hasError: hasError,
    )];

@visibleForTesting
Future<int> atlasPlanetMascotAssetCountForTesting() async =>
    (await _AtlasMascotAssets.load()).length;

@visibleForTesting
Map<String, double> atlasPlanetPaintedPosesForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).mascotMotion.last!.weights.map(
      (pose, weight) => MapEntry(pose.name, weight),
    );

@visibleForTesting
double atlasPlanetPhaseForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).phase.value;

@visibleForTesting
double atlasPlanetLightsForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).lights.value;

@visibleForTesting
Color atlasPlanetColorForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).tone;

@visibleForTesting
double atlasPlanetTiltForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).tilt;

@visibleForTesting
Rect atlasPlanetGlobeBoundsForTesting(CustomPainter painter, Size size) =>
    (painter as _AtlasGlobePainter).globeBounds(size);

@visibleForTesting
String atlasPlanetMascotPoseForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).pose.name;

@visibleForTesting
String atlasPlanetFlightStageForTesting(CustomPainter painter) =>
    (painter as _AtlasGlobePainter).flight.value.stage.name;

@visibleForTesting
Rect atlasPlanetMascotBoundsForTesting(CustomPainter painter, Size size) =>
    (painter as _AtlasGlobePainter).mascotBounds(size);

@visibleForTesting
Color atlasPlanetMappedPixelForTesting(
  Color source, {
  bool connected = false,
  bool busy = false,
  bool hasError = false,
  List<Color> neighbors = const [],
}) {
  final argb = source.toARGB32();
  final (r, g, b) = _AtlasGlobeTexture.mapPixel(
    (argb >> 16) & 255,
    (argb >> 8) & 255,
    argb & 255,
    _AtlasPlanetPalette.select(
      connected: connected,
      busy: busy,
      hasError: hasError,
    ),
    emissionAmount: atlasPlanetEmissionForTesting(source, neighbors: neighbors),
  );
  return Color.fromARGB((argb >> 24) & 255, r, g, b);
}

@visibleForTesting
double atlasPlanetEmissionForTesting(
  Color source, {
  List<Color> neighbors = const [],
}) {
  var warmNeighbor = 0.0;
  for (final neighbor in neighbors.take(16)) {
    final argb = neighbor.toARGB32();
    warmNeighbor = math.max(
      warmNeighbor,
      _AtlasGlobeTexture._emission(
        (argb >> 16) & 255,
        (argb >> 8) & 255,
        argb & 255,
      ),
    );
  }
  final argb = source.toARGB32();
  return _AtlasGlobeTexture._emissionWithNeighbor(
    (argb >> 16) & 255,
    (argb >> 8) & 255,
    argb & 255,
    warmNeighbor,
  );
}
