part of 'main.dart';

// Adaptive presentation only. Policy changes still go through the existing
// session-aware callbacks; no traffic decisions belong in these widgets.
const _atlasBackground = Color(0xFF05070A);
const _atlasSurface = Color(0xFF0D1217);
const _atlasBorder = Color(0xFF253137);
const _atlasText = Color(0xFFEDF5EF);
const _atlasMuted = Color(0xFFADB8C2);
const _atlasMint = Color(0xFF49EFC1);

class _RoutingReveal extends StatelessWidget {
  const _RoutingReveal({super.key, required this.motion, required this.child});
  final Widget child;
  final bool motion;
  @override
  Widget build(BuildContext context) {
    if (!motion || MediaQuery.disableAnimationsOf(context)) return child;
    return TweenAnimationBuilder<double>(
      duration: const Duration(milliseconds: 250),
      curve: Curves.easeOutCubic,
      tween: Tween(begin: 0, end: 1),
      child: child,
      builder: (context, value, content) => ClipRect(
        child: Align(
          alignment: Alignment.topCenter,
          heightFactor: value,
          child: Opacity(opacity: value, child: content),
        ),
      ),
    );
  }
}

class _TurboOfferSlot extends StatelessWidget {
  const _TurboOfferSlot({required this.child});
  final Widget child;
  @override
  Widget build(BuildContext context) => SafeArea(
    top: false,
    minimum: EdgeInsets.fromLTRB(
      16,
      _compactDesktopHome(context) ? 0 : 6,
      16,
      _isMobileShell ? 12 : 6,
    ),
    child: Center(
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 960),
        child: child,
      ),
    ),
  );
}

class _AtlasHomeLayout extends StatelessWidget {
  const _AtlasHomeLayout({
    this.motion = true,
    required this.connected,
    required this.connection,
    required this.manual,
    required this.notices,
    this.updateNotice,
    this.telemetry,
    required this.catalog,
    this.noticeLabel = 'Сообщения',
    this.turboOffer,
  });
  final bool motion, connected;
  final Widget connection;
  final bool manual;
  final Widget? notices;
  final Widget? updateNotice;
  final Widget? telemetry;
  final Widget catalog;
  final String noticeLabel;
  final Widget? turboOffer;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) => Column(
      children: [
        if (updateNotice != null)
          Padding(
            key: const ValueKey('home-update-slot'),
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 6),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 760),
              child: updateNotice!,
            ),
          ),
        Expanded(child: _body(context)),
        if (turboOffer != null &&
            MediaQuery.viewInsetsOf(context).bottom == 0 &&
            View.of(context).viewInsets.bottom == 0)
          _TurboOfferSlot(child: turboOffer!),
      ],
    ),
  );

  Widget _body(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) => Stack(
      key: const ValueKey('home'),
      children: [
        Positioned.fill(
          child: SingleChildScrollView(
            key: const ValueKey('home-scroll'),
            padding: EdgeInsets.symmetric(
              horizontal: 16,
              vertical: constraints.maxHeight < 460 ? 4 : 12,
            ),
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 760),
                child: TweenAnimationBuilder<Offset>(
                  tween: Tween(
                    end: Offset(connected ? 1 : 0, connected && manual ? 1 : 0),
                  ),
                  duration: motion && !MediaQuery.disableAnimationsOf(context)
                      ? const Duration(milliseconds: 420)
                      : Duration.zero,
                  curve: Curves.easeInOutCubic,
                  child: connection,
                  builder: (context, progress, scene) => _AtlasAdaptiveHomeBody(
                    connectionProgress: progress.dx,
                    manualProgress: progress.dy,
                    viewportHeight: math.max(
                      0,
                      constraints.maxHeight -
                          2 * (constraints.maxHeight < 460 ? 4 : 12),
                    ),
                    minimumConnectionExtent:
                        (_compactDesktopHome(context) ? 156 : 160) *
                        (MediaQuery.textScalerOf(context).scale(17) / 17).clamp(
                          1.0,
                          1.5,
                        ),
                    connection: _HomeSceneControls.around(
                      context,
                      FractionalTranslation(
                        translation: Offset(
                          _isMobileShell ? 0 : -.10 * (1 - progress.dx),
                          0,
                        ),
                        child: scene,
                      ),
                    ),
                    footer: Column(
                      mainAxisSize: MainAxisSize.min,
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        if (!_isMobileShell) const SizedBox(height: 16),
                        if (_isMobileShell) const SizedBox(height: 8),
                      ],
                    ),
                    catalog: catalog,
                    footerReserveExtent: _homeServicesHeaderExtent(context),
                  ),
                ),
              ),
            ),
          ),
        ),
        if (telemetry != null &&
            constraints.maxWidth >= 760 &&
            MediaQuery.textScalerOf(context).scale(12) <= 18)
          Positioned(top: 24, right: 12, width: 160, child: telemetry!),
        if (notices != null)
          Positioned(
            top: 4,
            left: 12,
            right: 12,
            child: _AtlasNoticeOverlay(
              motion: motion,
              identity: notices!.key,
              collapsedLabel: noticeLabel,
              maxHeight:
                  MediaQuery.textScalerOf(context).scale(17) > 23 ||
                      constraints.maxHeight < 460
                  ? 48
                  : _compactDesktopHome(context)
                  ? 48
                  : constraints.maxWidth >= 960 && constraints.maxHeight >= 600
                  ? math.min(220, constraints.maxHeight * .23)
                  : constraints.maxHeight < 460
                  ? 56
                  : 100,
              child: notices!,
            ),
          ),
      ],
    ),
  );
}

// Measure the real routing controls first: text scaling must not be guessed
// from the monitor's height. The scroll view
// supplies unbounded height; only genuinely insufficient space causes overflow.
class _AtlasAdaptiveHomeBody extends MultiChildRenderObjectWidget {
  _AtlasAdaptiveHomeBody({
    required this.viewportHeight,
    required this.connectionProgress,
    required this.manualProgress,
    required this.minimumConnectionExtent,
    required Widget catalog,
    required this.footerReserveExtent,
    required Widget connection,
    required Widget footer,
  }) : super(children: [connection, footer, catalog]);

  final double viewportHeight;
  final double minimumConnectionExtent;
  final double footerReserveExtent;

  final double connectionProgress, manualProgress;
  @override
  RenderObject createRenderObject(BuildContext context) =>
      _RenderAtlasAdaptiveHomeBody(
        viewportHeight,
        minimumConnectionExtent,
        footerReserveExtent,
        connectionProgress,
        manualProgress,
      );

  @override
  void updateRenderObject(
    BuildContext context,
    covariant _RenderAtlasAdaptiveHomeBody renderObject,
  ) {
    renderObject.manualProgress = manualProgress;
    renderObject.connectionProgress = connectionProgress;
    renderObject.viewportHeight = viewportHeight;
    renderObject.minimumConnectionExtent = minimumConnectionExtent;
    renderObject.footerReserveExtent = footerReserveExtent;
  }
}

class _AtlasHomeParentData extends ContainerBoxParentData<RenderBox> {}

class _RenderAtlasAdaptiveHomeBody extends RenderBox
    with
        ContainerRenderObjectMixin<
          RenderBox,
          ContainerBoxParentData<RenderBox>
        >,
        RenderBoxContainerDefaultsMixin<
          RenderBox,
          ContainerBoxParentData<RenderBox>
        > {
  _RenderAtlasAdaptiveHomeBody(
    this._viewportHeight,
    this._minimumConnectionExtent,
    this._footerReserveExtent,
    this._connectionProgress,
    this._manualProgress,
  );
  double _manualProgress;
  set manualProgress(double value) {
    if (value == _manualProgress) return;
    _manualProgress = value;
    markNeedsLayout();
  }

  double _connectionProgress;
  set connectionProgress(double value) {
    if (value == _connectionProgress) return;
    _connectionProgress = value;
    markNeedsLayout();
  }

  double _viewportHeight;
  double _minimumConnectionExtent;
  double _footerReserveExtent;
  set footerReserveExtent(double value) {
    if (value == _footerReserveExtent) return;
    _footerReserveExtent = value;
    markNeedsLayout();
  }

  set viewportHeight(double value) {
    if (value == _viewportHeight) return;
    _viewportHeight = value;
    markNeedsLayout();
  }

  set minimumConnectionExtent(double value) {
    if (value == _minimumConnectionExtent) return;
    _minimumConnectionExtent = value;
    markNeedsLayout();
  }

  @override
  void setupParentData(RenderBox child) {
    if (child.parentData is! ContainerBoxParentData<RenderBox>) {
      child.parentData = _AtlasHomeParentData();
    }
  }

  @override
  void performLayout() {
    final connection = firstChild!;
    final footer = childAfter(connection)!;
    final catalog = lastChild!;
    catalog.layout(
      BoxConstraints.tightFor(width: constraints.maxWidth),
      parentUsesSize: true,
    );
    final width = constraints.maxWidth;
    footer.layout(BoxConstraints.tightFor(width: width), parentUsesSize: true);
    final summaryHeight = footer.size.height + _footerReserveExtent;
    // Windows scales one square composition (Earth, mascot and controls)
    // with the content column. Wrapped labels and banners cannot resize it.
    final planetExtent = _isMobileShell
        ? math.min(
            width,
            math.max(
              _minimumConnectionExtent,
              math.min(600.0, _viewportHeight - summaryHeight - 8),
            ),
          )
        : math.min(600.0, width * (600 / 760));
    connection.layout(
      BoxConstraints.tightFor(
        width: width,
        height:
            planetExtent *
            (1 -
                (_isMobileShell ? .04 : .16) * _connectionProgress -
                (_isMobileShell ? 0 : .14) * _manualProgress),
      ),
      parentUsesSize: true,
    );
    final contentHeight = connection.size.height + 8 + footer.size.height;
    // With no catalog, centre the Earth in the usable page between notices
    // and the fixed footer. Interpolate to the catalog's top inset on selection.
    final centered = math.max(
      0.0,
      (_viewportHeight - connection.size.height) / 2,
    );
    final catalogInset = _isMobileShell ? 0.0 : (320 - width).clamp(0.0, 56.0);
    final top =
        centered * (1 - _manualProgress) + catalogInset * _manualProgress;
    // A shorter tab must still let the tab bar stay at the top of the viewport.
    final catalogHeight = catalog.size.height > 0
        ? math.max(catalog.size.height, _viewportHeight)
        : 0.0;
    size = constraints.constrain(
      Size(
        width,
        math.max(top + contentHeight + catalogHeight, _viewportHeight),
      ),
    );
    (connection.parentData! as ContainerBoxParentData<RenderBox>).offset =
        Offset(0, top);
    (footer.parentData! as ContainerBoxParentData<RenderBox>).offset = Offset(
      0,
      top + connection.size.height + 8,
    );
    (catalog.parentData! as ContainerBoxParentData<RenderBox>).offset = Offset(
      0,
      top + contentHeight,
    );
  }

  @override
  void paint(PaintingContext context, Offset offset) =>
      defaultPaint(context, offset);

  @override
  bool hitTestChildren(BoxHitTestResult result, {required Offset position}) =>
      defaultHitTestChildren(result, position: position);
}

class _AtlasConnectionPanel extends StatelessWidget {
  const _AtlasConnectionPanel({
    required this.title,
    required this.accent,
    required this.connected,
    required this.sessionActive,
    required this.checking,
    required this.busy,
    required this.stopping,
    required this.enabled,
    required this.onPressed,
    this.hasError = false,
    this.motionEnabled = true,
    this.connecting = false,
    this.animatedScene = false,
    this.connectionAttempt = 0,
    this.onLanded,
  });
  final String title;
  final Color accent;
  final bool connected, sessionActive, busy, stopping, enabled;
  final bool motionEnabled;
  final bool hasError;
  final VoidCallback onPressed;

  final bool checking;
  final bool connecting, animatedScene;
  final int connectionAttempt;
  final VoidCallback? onLanded;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      final largeText = MediaQuery.textScalerOf(context).scale(17) > 23;
      final desktopComposition = animatedScene && !_isMobileShell;
      final planetSize = math.min(
        constraints.maxWidth,
        constraints.hasBoundedHeight ? constraints.maxHeight : 240.0,
      );
      final widePlanet = planetSize >= 480;
      final actionIcon = busy || checking
          ? SizedBox(
              width: 20,
              height: 20,
              child: CircularProgressIndicator(
                strokeWidth: 2,
                value: !motionEnabled || MediaQuery.disableAnimationsOf(context)
                    ? 0.65
                    : null,
              ),
            )
          : Icon(
              hasError && !sessionActive
                  ? Icons.refresh
                  : connected
                  ? Icons.power_settings_new
                  : Icons.power_settings_new,
              size: 24,
            );
      final actionLabel = Text(
        checking && !stopping
            ? 'Проверяем соединение…'
            : busy
            ? (stopping ? 'Отключаем…' : 'Подключаем…')
            : sessionActive
            ? 'Отключить'
            : hasError
            ? 'Повторить'
            : 'Подключить',
        textAlign: TextAlign.center,
        style: connected
            ? const TextStyle(
                shadows: [
                  Shadow(color: Colors.black, blurRadius: 6),
                  Shadow(color: Colors.black, blurRadius: 2),
                ],
              )
            : null,
      );
      return Semantics(
        key: const ValueKey('home-connection-state'),
        label: title,
        liveRegion: true,
        child: _AccessibleDescription(
          message: connected
              ? 'Доступность сервисов проверяется отдельно.'
              : title,
          child: Center(
            child: SizedBox.square(
              dimension: planetSize,
              child: Stack(
                alignment: Alignment.center,
                children: [
                  IgnorePointer(
                    child: _AtlasAnimatedPlanet(
                      connected: connected && !stopping,
                      busy: connecting,
                      connecting: animatedScene && connecting,
                      connectionAttempt: animatedScene ? connectionAttempt : 0,
                      onLanded: onLanded,
                      desktopComposition: desktopComposition,
                      hasError: hasError,
                      motionEnabled: motionEnabled,
                      size: planetSize,
                    ),
                  ),
                  if (animatedScene)
                    _PlanetAction(
                      size: planetSize,
                      accent: accent,
                      connecting: connecting || checking,
                      stopping: stopping,
                      sessionActive: sessionActive,
                      hasError: hasError,
                      onPressed: enabled ? onPressed : null,
                      desktopComposition: desktopComposition,
                    )
                  else
                    SizedBox(
                      width: largeText
                          ? planetSize
                          : math.min(
                              math.max(244.0, planetSize * 0.56),
                              planetSize,
                            ),
                      child: FilledButton(
                        key: const ValueKey('home-connect'),
                        onPressed: enabled ? onPressed : null,
                        style: FilledButton.styleFrom(
                          enabledMouseCursor: SystemMouseCursors.click,
                          disabledMouseCursor: SystemMouseCursors.basic,
                          minimumSize: Size(48, widePlanet ? 60 : 52),
                          backgroundColor: connected
                              ? Colors.transparent
                              : hasError
                              ? const Color(0xFFFFB4AB)
                              : _atlasMint,
                          foregroundColor: connected
                              ? _atlasText
                              : _atlasBackground,
                          disabledBackgroundColor: _atlasSurface,
                          disabledForegroundColor: _atlasMuted,
                          side: BorderSide(
                            color: hasError
                                ? const Color(0xFFFFB4AB)
                                : enabled
                                ? _atlasMint
                                : _atlasBorder,
                            width: 1.5,
                          ),
                          padding: const EdgeInsets.symmetric(
                            horizontal: 8,
                            vertical: 14,
                          ),
                          textStyle: TextStyle(
                            fontFamily: 'Inter',
                            fontSize: widePlanet ? 19 : 17,
                            fontWeight: FontWeight.w600,
                          ),
                          shape: const StadiumBorder(),
                        ),
                        child: largeText
                            ? Column(
                                mainAxisSize: MainAxisSize.min,
                                children: [
                                  actionIcon,
                                  const SizedBox(height: 8),
                                  actionLabel,
                                ],
                              )
                            : Row(
                                mainAxisSize: MainAxisSize.min,
                                mainAxisAlignment: MainAxisAlignment.center,
                                children: [
                                  actionIcon,
                                  const SizedBox(width: 8),
                                  Flexible(child: actionLabel),
                                ],
                              ),
                      ),
                    ),
                ],
              ),
            ),
          ),
        ),
      );
    },
  );
}

class _PlanetAction extends StatelessWidget {
  const _PlanetAction({
    required this.size,
    required this.accent,
    required this.connecting,
    required this.stopping,
    required this.sessionActive,
    required this.hasError,
    required this.onPressed,
    required this.desktopComposition,
  });

  final double size;
  final Color accent;
  final bool connecting, stopping, sessionActive, hasError;
  final bool desktopComposition;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final waiting = connecting || stopping;
    final start = !sessionActive && !waiting;
    final roundAction = start || (desktopComposition && !connecting);
    final powerSize = (size * .31).clamp(48.0, 78.0);
    final hintFontSize = desktopComposition
        ? (size * .11).clamp(20.0, 36.0)
        : (size * .13).clamp(22.0, 34.0);
    final arrowTop = size / 2 + powerSize * .25;
    final arrowHeight = desktopComposition
        ? math.max(
            size * .15,
            size -
                arrowTop -
                MediaQuery.textScalerOf(context).scale(hintFontSize) -
                7,
          )
        : size * .27;
    final hint = stopping
        ? 'Отключаем…'
        : sessionActive
        ? 'Отключить'
        : hasError
        ? 'Попробовать снова'
        : 'Подключиться';
    final label = stopping
        ? 'Отключаем…'
        : connecting
        ? 'Проверяем соединение…'
        : 'Отключить';
    final power = FilledButton(
      key: const ValueKey('home-connect'),
      onPressed: waiting ? null : onPressed,
      style: FilledButton.styleFrom(
        enabledMouseCursor: SystemMouseCursors.click,
        backgroundColor: roundAction
            ? (hasError && !sessionActive
                  ? const Color(0x20FF566C)
                  : const Color(0x20FFFFFF))
            : const Color(0xED102019),
        disabledBackgroundColor: const Color(0xED102019),
        foregroundColor: Colors.white,
        disabledForegroundColor: _atlasText,
        padding: roundAction
            ? EdgeInsets.zero
            : const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
        minimumSize: roundAction ? Size.square(powerSize) : const Size(48, 48),
        side: BorderSide(
          color: roundAction
              ? (hasError && !sessionActive
                    ? const Color(0x99FF9BA8)
                    : const Color(0x66FFFFFF))
              : const Color(0x558CAF9D),
        ),
        shape: roundAction
            ? const CircleBorder()
            : RoundedRectangleBorder(borderRadius: BorderRadius.circular(13)),
      ),
      child: roundAction
          ? Icon(
              hasError && !sessionActive
                  ? Icons.refresh
                  : Icons.power_settings_new,
              size: 32,
              semanticLabel: _uiText(context, hint),
            )
          : Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (waiting)
                  SizedBox.square(
                    dimension: 12,
                    child: DecoratedBox(
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: accent,
                      ),
                    ),
                  )
                else
                  const Icon(Icons.power_settings_new, size: 17),
                const SizedBox(width: 8),
                Flexible(child: Text(_uiText(context, label))),
              ],
            ),
    );

    final controls = Stack(
      alignment: Alignment.center,
      children: [
        if (roundAction && !waiting && onPressed != null)
          ClipOval(
            child: MouseRegion(
              cursor: SystemMouseCursors.click,
              child: GestureDetector(
                excludeFromSemantics: true,
                behavior: HitTestBehavior.opaque,
                onTap: onPressed,
                child: SizedBox.square(
                  dimension:
                      size * (desktopComposition ? (start ? .75 : .67) : .85),
                ),
              ),
            ),
          ),
        if (roundAction) ...[
          power,
          Positioned(
            top: arrowTop,
            left: size / 2 + powerSize * .43,
            child: IgnorePointer(
              child: CustomPaint(
                size: Size(size * .22, arrowHeight),
                painter: _ConnectArrow(compactHead: desktopComposition),
              ),
            ),
          ),
          Positioned(
            bottom: 0,
            left: 0,
            right: desktopComposition ? size * .08 : 0,
            child: IgnorePointer(
              child: ExcludeSemantics(
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  child: Transform.rotate(
                    angle: -.10,
                    child: Text(
                      _uiText(context, hint),
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        color: Colors.white,
                        fontFamily: 'Caveat',
                        fontWeight: FontWeight.w600,
                        fontSize: hintFontSize,
                        height: desktopComposition ? 1 : null,
                        shadows: const [
                          Shadow(color: Colors.black, blurRadius: 8),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ),
          ),
        ] else
          Align(
            alignment: Alignment.bottomCenter,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 5),
              child: power,
            ),
          ),
      ],
    );
    return desktopComposition
        ? SizedBox.square(dimension: size, child: controls)
        : controls;
  }
}

class _ConnectArrow extends CustomPainter {
  const _ConnectArrow({required this.compactHead});

  final bool compactHead;

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.width;
    final h = size.height;
    final headWidth = compactHead ? math.min(w * .33, 17.0) : w * .33;
    final headHeight = compactHead ? math.min(h * .24, 18.0) : h * .24;
    final arrow = Path()
      ..moveTo(w * .52, h)
      ..cubicTo(w * .99, h * .80, w * 1.04, h * .27, 0, 0)
      ..moveTo(headWidth, h * .006)
      ..lineTo(0, 0)
      ..lineTo(headWidth * (.14 / .33), headHeight);
    canvas.drawPath(
      arrow,
      Paint()
        ..color = Colors.white
        ..style = PaintingStyle.stroke
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round
        ..strokeWidth = 2,
    );
  }

  @override
  bool shouldRepaint(covariant _ConnectArrow oldDelegate) =>
      oldDelegate.compactHead != compactHead;
}
