part of 'main.dart';

// Navigation is presentation-only. The session-aware callbacks still own all
// route/source changes, including mobile restrictions while connected.
// Let child controls and vertical scrolling compete normally for the touch.
class _MenuSwipeRecognizer extends HorizontalDragGestureRecognizer {
  double startLimit = 0;
  @override
  bool isPointerAllowed(PointerEvent event) =>
      event.localPosition.dx <= startLimit && super.isPointerAllowed(event);
}

// Home controls scroll with the globe so they cannot cover the routing lists.
class _HomeSceneControls extends InheritedWidget {
  const _HomeSceneControls({required this.controls, required super.child});
  final Widget? controls;

  static Widget around(BuildContext context, Widget scene) {
    final controls = context
        .dependOnInheritedWidgetOfExactType<_HomeSceneControls>()
        ?.controls;
    // Telemetry may disappear before Stop completes. Keep the scene mounted.
    return Stack(
      fit: StackFit.passthrough,
      children: [
        scene,
        if (controls != null)
          Positioned(top: 0, left: 0, right: 0, child: controls),
      ],
    );
  }

  @override
  bool updateShouldNotify(_HomeSceneControls oldWidget) =>
      controls != oldWidget.controls;
}

const double _desktopSectionHeaderHeight = 56;
const double _sectionHeaderHeight = 48;

bool get _isDesktopNavigation => !_isMobileShell && !_isAndroidPlatform;

const _navigationItems = <(String, String, IconData)>[
  ('home', 'Главная', Icons.home_rounded),
  ('sources', 'Источники VPN', Icons.dns_outlined),
  ('android-services', 'Сервисы', Icons.apps_rounded),
  ('logs', 'Диагностика', Icons.monitor_heart_outlined),
  ('settings', 'Настройки', Icons.settings_outlined),
  ('account', 'Аккаунт', Icons.person_outline_rounded),
  ('profiles', 'Профили', Icons.layers_outlined),
  ('work', 'Рабочие сети', Icons.hub_outlined),
  ('dropo_space', 'Dropo Space', Icons.workspaces_outline),
  ('stats', 'Статистика', Icons.bar_chart_rounded),
  ('about', 'О приложении', Icons.info_outline),
  ('app-settings', 'Приложение', Icons.settings_outlined),
  ('advanced', 'Дополнительно', Icons.tune),
  ('technical-settings', 'Сеть и диагностика', Icons.tune),
  ('network-memory', 'Сетевая память', Icons.history),
  ('manual-routing', 'Списки маршрутизации', Icons.tune),
  ('routing-apps', 'Приложения', Icons.apps_rounded),
  ('blocked-catalog', 'Домены и IP-адреса', Icons.manage_search),
  ('vpn-only-services', 'Защита от блокировок', Icons.public_outlined),
  ('help', 'Помощь', Icons.help_outline),
  ('guided-help', 'Решить проблему', Icons.help_outline),
];

IconData _sectionIcon(String section) =>
    _navigationItems.where((item) => item.$1 == section).firstOrNull?.$3 ??
    Icons.settings_outlined;

class _SectionBreadcrumbScope extends InheritedWidget {
  const _SectionBreadcrumbScope({required super.child});

  static bool isPresent(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<_SectionBreadcrumbScope>() !=
      null;

  @override
  bool updateShouldNotify(_SectionBreadcrumbScope oldWidget) => false;
}

class _NavigationHover extends StatefulWidget {
  const _NavigationHover({required this.builder});
  final Widget Function(bool hovered) builder;
  @override
  State<_NavigationHover> createState() => _NavigationHoverState();
}

class _NavigationHoverState extends State<_NavigationHover> {
  bool hovered = false;
  @override
  Widget build(BuildContext context) {
    if (_isMobileShell) return widget.builder(false);
    return MouseRegion(
      onEnter: (_) => setState(() => hovered = true),
      onExit: (_) => setState(() => hovered = false),
      child: widget.builder(hovered),
    );
  }
}

class _AtlasDesktopShell extends StatefulWidget {
  const _AtlasDesktopShell({
    required this.activeSection,
    required this.automaticMode,
    this.onModeToggle,
    required this.disabled,
    required this.onSelect,
    this.onBack,
    this.onJump,
    required this.onWorkNetworks,
    required this.version,
    this.accountDisplay,
    this.onAbout,
    this.onBoost,
    this.offerBoost = true,
    this.turboOffer,
    this.homeTelemetry,
    this.homeSceneReady = true,
    this.visible = true,
    this.motionEnabled = true,
    required this.child,
    this.notice,
    this.updateNotice,
    this.overlay,
    this.routeNotice,
  });
  final String activeSection, version;
  final bool automaticMode;
  final VoidCallback? onModeToggle;
  final AccountDisplaySnapshot? accountDisplay;
  final VoidCallback? onAbout;
  final VoidCallback? onBoost;
  final bool offerBoost;
  final Widget? turboOffer;
  final Widget? homeTelemetry;
  final bool homeSceneReady;
  final bool visible;
  final bool motionEnabled;
  final bool disabled;
  final ValueChanged<String> onSelect;
  final ValueChanged<String>? onJump;
  final VoidCallback? onBack;
  final VoidCallback? onWorkNetworks;
  final Widget child;
  final Widget? notice, updateNotice, overlay, routeNotice;

  @override
  State<_AtlasDesktopShell> createState() => _AtlasDesktopShellState();
}

class _AtlasDesktopShellState extends State<_AtlasDesktopShell>
    with SingleTickerProviderStateMixin {
  static const _brandStyle = TextStyle(
    fontSize: 24,
    fontWeight: FontWeight.w800,
    letterSpacing: -0.8,
  );
  static const _primarySections = {
    'home',
    'sources',
    'settings',
    'account',
    'help',
  };
  bool _open = false;
  double _edgeDistance = 0;
  static const _menuGesture = MethodChannel('dropo/menu-gesture');
  Rect? _edgeArea;

  void _syncEdgeArea(Size screen) {
    if (!Platform.isAndroid) return;
    Rect? area;
    if (_canShowDrawer &&
        widget.visible &&
        !_open &&
        (ModalRoute.isCurrentOf(context) ?? true)) {
      final density = MediaQuery.devicePixelRatioOf(context);
      final height = math.min(160.0, screen.height * .4);
      area = Rect.fromLTWH(
        0,
        (screen.height - height) * density / 2,
        32 * density,
        height * density,
      );
    }
    if (area == _edgeArea) return;
    _edgeArea = area;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _edgeArea == area) {
        unawaited(
          _menuGesture.invokeMethod<void>(
            'setEdgeArea',
            area == null
                ? null
                : [area.width.round(), area.top.round(), area.bottom.round()],
          ),
        );
      }
    });
  }

  late final AnimationController _drawerAnimation;

  bool get _animateDrawer =>
      widget.motionEnabled && !MediaQuery.disableAnimationsOf(context);

  bool get _canShowDrawer => widget.homeSceneReady && widget.overlay == null;
  final _toggleFocus = FocusNode(debugLabel: 'navigation-toggle');
  final _drawerFocus = FocusScopeNode(debugLabel: 'navigation-drawer');

  @override
  void initState() {
    super.initState();
    _drawerAnimation = AnimationController(
      vsync: this,
      duration: const Duration(milliseconds: 300),
      reverseDuration: const Duration(milliseconds: 220),
    );
  }

  @override
  void dispose() {
    if (Platform.isAndroid && _edgeArea != null) {
      unawaited(_menuGesture.invokeMethod<void>('setEdgeArea'));
    }
    _drawerAnimation.dispose();
    _toggleFocus.dispose();
    _drawerFocus.dispose();
    super.dispose();
  }

  void _close({bool restoreFocus = false}) {
    if (!_open) return;
    setState(() {
      _open = false;
    });
    if (_animateDrawer) {
      _drawerAnimation.animateBack(0, curve: Curves.easeOutCubic);
    } else {
      _drawerAnimation.value = 0;
    }
    if (restoreFocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _toggleFocus.requestFocus();
      });
    }
  }

  void _show() {
    if ((!_isMobileShell && !_isAndroidPlatform) || _open || !_canShowDrawer) {
      return;
    }
    _androidHaptic();
    setState(() => _open = true);
    if (_animateDrawer) {
      _drawerAnimation.animateTo(1, curve: Curves.easeOutCubic);
    } else {
      _drawerAnimation.value = 1;
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _open) _drawerFocus.requestFocus();
    });
  }

  String get _parentSection => _sectionParents[widget.activeSection] ?? 'home';

  String get _selectedPrimary => switch (widget.activeSection) {
    'services' || 'service-settings' || 'android-services' => 'home',
    'logs' || 'stats' || 'about' || 'guided-help' => 'help',
    final section when _primarySections.contains(section) => section,
    _ => 'settings',
  };

  bool get _hasParent => !_primarySections.contains(widget.activeSection);

  bool get _canNavigateBack =>
      _hasParent || (_isMobileShell && widget.activeSection != 'home');

  static const _sectionParents = {
    'app-settings': 'settings',
    'advanced': 'settings',
    'manual-routing': 'settings',
    'network-memory': 'settings',
    'routing-apps': 'manual-routing',
    'blocked-catalog': 'manual-routing',
    'vpn-only-services': 'manual-routing',
    'profiles': 'advanced',
    'work': 'advanced',
    'dropo_space': 'advanced',
    'technical-settings': 'advanced',
    'logs': 'help',
    'stats': 'help',
    'about': 'help',
    'guided-help': 'help',
  };

  List<String> get _sectionTrail {
    var parent = _sectionParents[widget.activeSection];
    if (parent == null) return const [];
    final trail = [widget.activeSection];
    while (parent != null) {
      trail.add(parent);
      parent = _sectionParents[parent];
    }
    return trail.reversed.toList();
  }

  void _back() {
    if (widget.disabled) return;
    if (widget.onBack != null) {
      widget.onBack!();
    } else {
      widget.onSelect(_hasParent ? _parentSection : 'home');
    }
  }

  void _select(String section) {
    if (widget.disabled) return;
    _close();
    if (section != widget.activeSection) _androidHaptic();
    if (section == 'work') {
      widget.onWorkNetworks?.call();
    } else {
      widget.onSelect(section);
    }
  }

  Widget _sectionBack({bool desktop = false}) => _AccessibleIconButton(
    key: const ValueKey('section-back'),
    tooltip: _uiText(context, 'Назад'),
    onPressed: widget.disabled ? null : _back,
    icon: const Icon(Icons.arrow_back),
    constraints: desktop
        ? const BoxConstraints.tightFor(width: 40, height: 40)
        : null,
  );

  Widget _breadcrumbs(List<String> trail, {bool desktop = false}) =>
      _SettingsBreadcrumbs(
        sections: trail,
        currentIcon: desktop ? _sectionIcon(trail.last) : null,
        labels: {for (final item in _navigationItems) item.$1: item.$2},
        onSelect: widget.disabled ? null : widget.onJump ?? _select,
      );

  Widget _toggle({bool close = false}) => _AccessibleIconButton(
    key: ValueKey(close ? 'close-navigation' : 'toggle-navigation'),
    focusNode: close ? null : _toggleFocus,
    tooltip: close
        ? _tr(context, 'Закрыть меню', 'Close menu')
        : _tr(context, 'Открыть меню', 'Open menu'),
    constraints: const BoxConstraints(minWidth: 48, minHeight: 48),
    icon: Icon(close ? Icons.close : Icons.menu_rounded),
    mouseCursor: SystemMouseCursors.click,
    onPressed: () => close ? _close(restoreFocus: true) : _show(),
  );

  Widget _textNavigation({Widget? telemetry}) => LayoutBuilder(
    builder: (context, bounds) {
      final inset = (bounds.maxWidth * .075).clamp(8.0, 32.0);
      final font = (bounds.maxWidth * .112).clamp(17.0, 54.0);
      final scale = MediaQuery.textScalerOf(context).scale(font) / font;
      final brand = Text(
        'Dropo',
        key: const ValueKey('navigation-brand'),
        style: _brandStyle.copyWith(fontSize: (font * .72).clamp(21.0, 32.0)),
      );
      return Padding(
        padding: EdgeInsets.fromLTRB(
          inset,
          (bounds.maxHeight * .035).clamp(4.0, 28.0),
          inset,
          inset,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            _brandWithVersion(brand),
            Expanded(
              child: SingleChildScrollView(
                primary: false,
                padding: EdgeInsets.only(
                  top: (bounds.maxHeight * .105 / scale).clamp(8.0, 110.0),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    for (final item in _navigationItems)
                      if (_primarySections.contains(item.$1) &&
                          item.$1 != 'account')
                        Padding(
                          padding: EdgeInsets.only(
                            bottom: (bounds.maxHeight * .015).clamp(3.0, 15.0),
                          ),
                          child: _navigationLabel(item, font),
                        ),
                  ],
                ),
              ),
            ),
            if (telemetry != null)
              Align(
                alignment: Alignment.centerLeft,
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  child: SizedBox(width: 156, child: telemetry),
                ),
              ),
            _modeSwitch(),
            Padding(
              key: const ValueKey('account-rail-footer'),
              padding: EdgeInsets.only(
                top: 40 + (bounds.maxHeight * .028).clamp(10.0, 24.0),
              ),
              child: _account(navigation: true),
            ),
          ],
        ),
      );
    },
  );

  Widget _navigationLabel((String, String, IconData) item, double font) {
    final selected = _selectedPrimary == item.$1;
    return _NavigationHover(
      builder: (hovered) => Semantics(
        selected: selected,
        child: TextButton(
          key: ValueKey('nav-${item.$1}'),
          onPressed: widget.disabled ? null : () => _select(item.$1),
          style:
              TextButton.styleFrom(
                alignment: Alignment.centerLeft,
                minimumSize: const Size(48, 48),
                padding: const EdgeInsets.symmetric(vertical: 5),
                foregroundColor: hovered
                    ? Colors.white
                    : selected
                    ? _atlasMint
                    : const Color(0xFFB6B6BE),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(4),
                ),
              ).copyWith(
                overlayColor: WidgetStateProperty.resolveWith(
                  (states) => states.contains(WidgetState.focused)
                      ? const Color(0x2249EFC1)
                      : Colors.transparent,
                ),
              ),
          child: Row(
            children: [
              if (selected) ...[
                Container(
                  key: ValueKey('navigation-marker-${item.$1}'),
                  width: (font * .08).clamp(3.0, 5.0),
                  height: MediaQuery.textScalerOf(context).scale(font) * .91,
                  decoration: BoxDecoration(
                    color: _atlasMint,
                    borderRadius: BorderRadius.circular(3),
                  ),
                ),
                SizedBox(width: font * .27),
              ],
              Flexible(
                child: FittedBox(
                  fit: BoxFit.scaleDown,
                  alignment: Alignment.centerLeft,
                  child: Text(
                    _uiText(context, item.$2),
                    maxLines: 1,
                    softWrap: false,
                    style: TextStyle(
                      fontSize: font,
                      fontWeight: FontWeight.w800,
                      letterSpacing: -font * .045,
                      height: 1.08,
                    ),
                  ),
                ),
              ),
              if (!selected)
                SizedBox(width: (font * .08).clamp(3.0, 5.0) + font * .27),
            ],
          ),
        ),
      ),
    );
  }

  Widget _item((String, String, IconData) item, {bool compact = false}) {
    final (section, label, icon) = item;
    final selected = _selectedPrimary == section;
    final enabled =
        !widget.disabled &&
        (section != 'work' || widget.onWorkNetworks != null);
    return Semantics(
      selected: selected,
      child: _AccessibleDescription(
        message: compact ? label : '',
        excludeFromSemantics: compact,
        child: TextButton(
          key: ValueKey('nav-$section'),
          onPressed: enabled ? () => _select(section) : null,
          style: TextButton.styleFrom(
            enabledMouseCursor: SystemMouseCursors.click,
            disabledMouseCursor: SystemMouseCursors.basic,
            minimumSize: const Size(48, 48),
            padding: EdgeInsets.symmetric(
              horizontal: compact ? 0 : 14,
              vertical: 12,
            ),
            foregroundColor: selected ? _atlasMint : _atlasMuted,
            backgroundColor: selected
                ? _atlasMint.withValues(alpha: 0.12)
                : Colors.transparent,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(10),
            ),
          ),
          child: compact
              ? Icon(icon, size: 24, semanticLabel: _uiText(context, label))
              : Row(
                  children: [
                    Icon(icon, size: 22),
                    const SizedBox(width: 14),
                    Expanded(
                      child: Text(
                        _uiText(context, label),
                        style: const TextStyle(fontSize: 15),
                      ),
                    ),
                  ],
                ),
        ),
      ),
    );
  }

  Widget _homeChrome(Widget child) => AnimatedOpacity(
    opacity: widget.homeSceneReady ? 1 : 0,
    duration: widget.motionEnabled && !MediaQuery.disableAnimationsOf(context)
        ? const Duration(milliseconds: 350)
        : Duration.zero,
    curve: Curves.easeOutCubic,
    child: child,
  );

  Widget _modeSwitch() {
    final compactPhone =
        _isMobileShell && MediaQuery.sizeOf(context).height < 640;
    final automatic = widget.automaticMode;
    final label = automatic
        ? _tr(context, 'Автоматический', 'Automatic')
        : _tr(context, 'Ручной', 'Manual');
    final callback = widget.onModeToggle;
    final duration =
        widget.motionEnabled && !MediaQuery.disableAnimationsOf(context)
        ? const Duration(milliseconds: 180)
        : Duration.zero;
    return Semantics(
      key: const ValueKey('routing-mode-toggle'),
      toggled: automatic,
      label: _tr(context, 'Режим маршрутизации', 'Routing mode'),
      value: label,
      enabled: callback != null,
      onTap: callback,
      child: ExcludeSemantics(
        child: TextButton(
          onPressed: callback,
          style: TextButton.styleFrom(
            alignment: Alignment.centerLeft,
            padding: const EdgeInsets.symmetric(vertical: 4),
            minimumSize: const Size(48, 48),
            foregroundColor: _atlasMint,
          ),
          child: SizedBox(
            width: compactPhone ? 145 : 176,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                DecoratedBox(
                  decoration: BoxDecoration(
                    color: const Color(0xFF0C1416),
                    borderRadius: BorderRadius.circular(18),
                    border: Border.all(color: const Color(0xFF314C45)),
                  ),
                  child: Padding(
                    padding: EdgeInsets.all(compactPhone ? 2 : 5),
                    child: SizedBox(
                      key: const ValueKey('routing-mode-track'),
                      height: compactPhone ? 29 : 38,
                      child: Stack(
                        fit: StackFit.expand,
                        children: [
                          AnimatedAlign(
                            duration: duration,
                            curve: Curves.easeOutCubic,
                            alignment: automatic
                                ? Alignment.centerLeft
                                : Alignment.centerRight,
                            child: FractionallySizedBox(
                              widthFactor: .5,
                              heightFactor: 1,
                              child: DecoratedBox(
                                decoration: BoxDecoration(
                                  color: _atlasMint,
                                  borderRadius: BorderRadius.circular(13),
                                ),
                              ),
                            ),
                          ),
                          Row(
                            children: [
                              for (final option in [
                                (true, Icons.auto_awesome),
                                (false, Icons.tune_rounded),
                              ])
                                Expanded(
                                  child: Center(
                                    child: Icon(
                                      option.$2,
                                      key: ValueKey(
                                        'routing-mode-icon-${option.$1}',
                                      ),
                                      size: 22,
                                      color: automatic == option.$1
                                          ? _atlasBackground
                                          : _atlasMuted,
                                    ),
                                  ),
                                ),
                            ],
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
                SizedBox(height: compactPhone ? 3 : 7),
                FittedBox(
                  fit: BoxFit.scaleDown,
                  child: Text(
                    label,
                    key: const ValueKey('routing-mode-caption'),
                    maxLines: 1,
                    textAlign: TextAlign.center,
                    style: const TextStyle(
                      color: _atlasMint,
                      fontSize: 20.8 / 1.2,
                      fontWeight: FontWeight.w800,
                      letterSpacing: -.80,
                      height: 1.08,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }

  Widget _account({bool navigation = false, bool phone = false}) {
    final profile = widget.accountDisplay;
    final selected = widget.activeSection == 'account';
    final label = _isAndroidPlatform && profile?.registered != true
        ? _uiText(context, 'Гость')
        : profile?.displayName ?? 'Войти через Telegram';
    final subtitle = _isAndroidPlatform && profile?.registered != true
        ? _uiText(context, 'Бесплатный тариф')
        : profile == null
        ? phone
              ? 'Telegram'
              : 'Аккаунт Dropo'
        : profile.telegramUsername.isNotEmpty
        ? '@${profile.telegramUsername}'
        : 'Telegram';
    return Semantics(
      selected: selected,
      label: label,
      button: true,
      child: TextButton(
        key: const ValueKey('nav-account'),
        onPressed: widget.disabled ? null : () => _select('account'),
        style:
            TextButton.styleFrom(
              enabledMouseCursor: SystemMouseCursors.click,
              minimumSize: const Size(48, 48),
              padding: EdgeInsets.symmetric(
                horizontal: navigation
                    ? 0
                    : phone
                    ? 8
                    : 12,
                vertical: 8,
              ),
              foregroundColor: selected ? _atlasMint : _atlasText,
              backgroundColor: selected && !navigation
                  ? _atlasMint.withValues(alpha: 0.12)
                  : Colors.transparent,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(10),
              ),
              alignment: Alignment.centerLeft,
            ).copyWith(
              foregroundColor: navigation
                  ? WidgetStateProperty.resolveWith(
                      (states) => states.contains(WidgetState.hovered)
                          ? Colors.white
                          : selected
                          ? _atlasMint
                          : const Color(0xFFB6B6BE),
                    )
                  : null,
              overlayColor: navigation
                  ? WidgetStateProperty.resolveWith(
                      (states) => states.contains(WidgetState.focused)
                          ? const Color(0x2249EFC1)
                          : Colors.transparent,
                    )
                  : null,
            ),
        child: Row(
          mainAxisAlignment: MainAxisAlignment.start,
          children: [
            Container(
              width: navigation
                  ? 40
                  : phone
                  ? 30
                  : 36,
              height: navigation
                  ? 40
                  : phone
                  ? 30
                  : 36,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                color: navigation ? const Color(0xFF32353A) : null,
                border: navigation
                    ? null
                    : Border.all(
                        color: selected ? _atlasMint : _atlasMuted,
                        width: 1.5,
                      ),
              ),
              child: Icon(
                navigation
                    ? Icons.person_rounded
                    : Icons.person_outline_rounded,
                size: phone ? 22 : 26,
              ),
            ),
            SizedBox(width: phone ? 8 : 10),
            Expanded(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    navigation && profile == null
                        ? _uiText(context, 'Аккаунт')
                        : phone && profile == null && !_isAndroidPlatform
                        ? 'Войти'
                        : label,
                    key: const ValueKey('account-display-name'),
                    maxLines: phone ? 1 : 2,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                      fontSize: navigation
                          ? 17
                          : phone
                          ? 13
                          : 14,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  if (!navigation ||
                      profile?.telegramUsername.isNotEmpty == true)
                    Text(
                      subtitle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: _atlasMuted,
                        fontSize: phone ? 11 : 12,
                      ),
                    ),
                ],
              ),
            ),
            if (!phone && !navigation)
              const Icon(Icons.chevron_right, size: 20),
          ],
        ),
      ),
    );
  }

  Widget _versionLink() => _AccessibleDescription(
    message: 'О приложении',
    child: TextButton(
      key: const ValueKey('app-version'),
      onPressed: widget.onAbout,
      child: Text(
        'v${widget.version}',
        style: const TextStyle(fontSize: 12, color: _atlasMuted),
      ),
    ),
  );

  Widget _brandWithVersion(Widget brand) => _AccessibleDescription(
    message: 'О приложении',
    child: TextButton(
      onPressed: widget.onAbout,
      style: TextButton.styleFrom(
        padding: EdgeInsets.zero,
        minimumSize: const Size(48, 48),
        foregroundColor: _atlasText,
        alignment: Alignment.centerLeft,
      ),
      child: FittedBox(
        fit: BoxFit.scaleDown,
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            brand,
            const SizedBox(width: 8),
            Transform.translate(
              offset: const Offset(0, 2),
              child: Text(
                'v${widget.version}',
                key: const ValueKey('app-version'),
                style: const TextStyle(
                  fontSize: 12,
                  height: 1,
                  color: _atlasMuted,
                ),
              ),
            ),
          ],
        ),
      ),
    ),
  );

  Widget _drawerPanel() {
    return MouseRegion(
      child: FocusScope(
        node: _drawerFocus,
        autofocus: true,
        onKeyEvent: (_, event) {
          if (event is KeyDownEvent &&
              event.logicalKey == LogicalKeyboardKey.escape) {
            _close(restoreFocus: true);
            return KeyEventResult.handled;
          }
          return KeyEventResult.ignored;
        },
        child: Material(
          key: const ValueKey('navigation-drawer'),
          color: _atlasSurface,
          elevation: 0,
          child: Column(
            children: [
              Row(
                children: [
                  _toggle(close: true),
                  const Expanded(
                    child: Text(
                      'Dropo',
                      style: _brandStyle,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                ],
              ),
              const Divider(height: 1),
              Expanded(
                child: ListView(
                  padding: const EdgeInsets.all(12),
                  children: [
                    for (final item in _navigationItems)
                      if (_primarySections.contains(item.$1) &&
                          item.$1 != 'account')
                        _item(item),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _androidPageWithDrawer(Widget page, double width) {
    return Stack(
      fit: StackFit.expand,
      children: [
        RawGestureDetector(
          behavior: HitTestBehavior.translucent,
          gestures: {
            if (!_open && _canShowDrawer)
              _MenuSwipeRecognizer:
                  GestureRecognizerFactoryWithHandlers<_MenuSwipeRecognizer>(
                    _MenuSwipeRecognizer.new,
                    (recognizer) {
                      recognizer.startLimit = math.min(width / 2, 200.0);
                      recognizer.dragStartBehavior = DragStartBehavior.down;
                      recognizer.onStart = (_) => _edgeDistance = 0;
                      recognizer.onUpdate = (event) =>
                          _edgeDistance += event.primaryDelta ?? 0;
                      recognizer.onEnd = (event) {
                        if (_edgeDistance >= 48 ||
                            (_edgeDistance > 16 &&
                                (event.primaryVelocity ?? 0) > 320)) {
                          _show();
                        }
                      };
                    },
                  ),
          },
          child: ExcludeFocus(
            excluding: _open,
            child: ExcludeSemantics(excluding: _open, child: page),
          ),
        ),
        AnimatedBuilder(
          animation: _drawerAnimation,
          child: _drawerPanel(),
          builder: (context, panel) {
            final progress = _drawerAnimation.value;
            if (progress == 0 && !_open) return const SizedBox.shrink();
            return Stack(
              fit: StackFit.expand,
              children: [
                ModalBarrier(
                  key: const ValueKey('navigation-scrim'),
                  color: Colors.black.withValues(alpha: .44 * progress),
                  dismissible: _open,
                  onDismiss: () => _close(restoreFocus: true),
                  semanticsLabel: _tr(context, 'Закрыть меню', 'Close menu'),
                ),
                Align(
                  alignment: Alignment.centerLeft,
                  child: FractionalTranslation(
                    translation: Offset(progress - 1, 0),
                    child: SizedBox(
                      width: math.min(280, width - 48),
                      height: double.infinity,
                      child: IgnorePointer(
                        ignoring: !_open,
                        child: ExcludeSemantics(
                          excluding: !_open,
                          child: panel,
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            );
          },
        ),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final screen = MediaQuery.sizeOf(context);
    _syncEdgeArea(screen);
    final desktop = _isDesktopNavigation;
    final showRail = desktop;
    final navigationTextScale = MediaQuery.textScalerOf(context).scale(15) / 15;
    final railWidth = desktop ? screen.width * .255 : 0.0;
    final contentWidth = screen.width - railWidth;
    final reserveFooter = !desktop;
    final compactTelemetry = contentWidth < 760 || navigationTextScale > 1.5;
    final railTelemetry =
        desktop &&
        compactTelemetry &&
        widget.activeSection == 'home' &&
        contentWidth < 340;
    final keyboardVisible = MediaQuery.viewInsetsOf(context).bottom > 0;
    final sectionTrail = _sectionTrail;
    final desktopSectionNavigation = desktop && sectionTrail.isNotEmpty
        ? Padding(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 2),
            child: Align(
              alignment: Alignment.bottomLeft,
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 944),
                child: Row(
                  key: const ValueKey('desktop-section-navigation'),
                  children: [
                    _sectionBack(desktop: true),
                    const SizedBox(width: 4),
                    Expanded(child: _breadcrumbs(sectionTrail, desktop: true)),
                  ],
                ),
              ),
            ),
          )
        : null;
    final showCompactBrand =
        !showRail &&
        sectionTrail.isEmpty &&
        (!_isMobileShell || widget.activeSection == 'home');
    final isHome = widget.activeSection == 'home';
    final navigationControls = _homeChrome(
      Container(
        key: isHome ? null : const ValueKey('compact-header'),
        constraints: const BoxConstraints(minHeight: _sectionHeaderHeight),
        padding: EdgeInsets.only(left: showRail ? 16 : 0, right: 16),
        child: Row(
          children: [
            if (!showRail) _toggle(),
            if (_canNavigateBack) _sectionBack(),
            if (showCompactBrand)
              if (desktop)
                Flexible(
                  flex: 2,
                  child: _brandWithVersion(
                    const Text(
                      'Dropo',
                      key: ValueKey('navigation-brand'),
                      style: _brandStyle,
                    ),
                  ),
                )
              else
                const Text('Dropo', style: _brandStyle),
            if (showCompactBrand &&
                screen.width >= 600 &&
                MediaQuery.textScalerOf(context).scale(14) <= 20) ...[
              const SizedBox(width: 8),
              const Text(
                'by sunnydjam',
                style: TextStyle(fontSize: 12, color: _atlasMuted),
              ),
            ],
            const SizedBox(width: 16),
            Expanded(
              child: sectionTrail.isNotEmpty
                  ? _breadcrumbs(sectionTrail)
                  : Align(
                      alignment: Alignment.centerRight,
                      child: isHome && compactTelemetry
                          ? widget.homeTelemetry
                          : null,
                    ),
            ),
            if (!desktop && !reserveFooter) _versionLink(),
          ],
        ),
      ),
    );
    final page = isHome
        ? _HomeSceneControls(
            controls:
                !showRail ||
                    showCompactBrand ||
                    (compactTelemetry &&
                        !railTelemetry &&
                        widget.homeTelemetry != null)
                ? navigationControls
                : null,
            child: widget.child,
          )
        : Column(
            children: [
              if (!desktop)
                navigationControls
              else
                SizedBox(
                  height: _desktopSectionHeaderHeight,
                  child: desktopSectionNavigation,
                ),
              Expanded(
                child: Platform.isAndroid
                    ? widget.child
                    : Padding(
                        padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
                        child: Align(
                          alignment: Alignment.topLeft,
                          child: ConstrainedBox(
                            constraints: const BoxConstraints(maxWidth: 960),
                            child: SizedBox.expand(
                              key: const ValueKey('desktop-section-body'),
                              child: desktopSectionNavigation != null
                                  ? _SectionBreadcrumbScope(child: widget.child)
                                  : widget.child,
                            ),
                          ),
                        ),
                      ),
              ),
            ],
          );
    final footer = reserveFooter && !keyboardVisible
        ? _homeChrome(
            ColoredBox(
              color: Colors.transparent,
              child: Row(
                children: [
                  if (!showRail)
                    Expanded(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Padding(
                            padding: const EdgeInsets.only(left: 8),
                            child: _modeSwitch(),
                          ),
                          _account(phone: true),
                        ],
                      ),
                    )
                  else
                    const Spacer(),
                  if (_isAndroidPlatform) ...[
                    if (widget.offerBoost)
                      Padding(
                        padding: const EdgeInsets.only(left: 5, right: 12),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Text(
                              _uiText(context, 'Купить'),
                              style: const TextStyle(
                                fontSize: 12,
                                color: _atlasMuted,
                              ),
                            ),
                            const SizedBox(width: 8),
                            FilledButton(
                              key: const ValueKey('android-buy-boost'),
                              onPressed:
                                  widget.disabled || widget.onBoost == null
                                  ? null
                                  : () {
                                      _close();
                                      widget.onBoost!();
                                    },
                              style: FilledButton.styleFrom(
                                backgroundColor: _atlasMint,
                                foregroundColor: _atlasBackground,
                                minimumSize: const Size(80, 44),
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 16,
                                ),
                                shape: RoundedRectangleBorder(
                                  borderRadius: BorderRadius.circular(12),
                                ),
                              ),
                              child: const Text(
                                'Boost',
                                style: TextStyle(fontWeight: FontWeight.w600),
                              ),
                            ),
                          ],
                        ),
                      ),
                  ] else if (!desktop)
                    _versionLink(),
                ],
              ),
            ),
          )
        : const SizedBox.shrink();
    return Theme(
      data: theme.copyWith(
        brightness: Brightness.dark,
        colorScheme:
            ColorScheme.fromSeed(
              seedColor: _atlasMint,
              brightness: Brightness.dark,
            ).copyWith(
              primary: _atlasMint,
              surface: _atlasSurface,
              onSurface: _atlasText,
            ),
        textTheme: ThemeData.dark().textTheme.apply(
          fontFamily: 'Inter',
          bodyColor: _atlasText,
          displayColor: _atlasText,
        ),
        dividerColor: _atlasBorder,
        textButtonTheme: TextButtonThemeData(
          style: TextButton.styleFrom(
            enabledMouseCursor: SystemMouseCursors.click,
            disabledMouseCursor: SystemMouseCursors.basic,
            textStyle: const TextStyle(fontFamily: 'Inter', fontSize: 14),
          ),
        ),
        popupMenuTheme: const PopupMenuThemeData(color: _atlasSurface),
      ),
      child: PopScope(
        canPop: !_open && !_canNavigateBack,
        onPopInvokedWithResult: (didPop, _) {
          if (!didPop) {
            if (_open) {
              _close(restoreFocus: true);
            } else if (_canNavigateBack && !widget.disabled) {
              _back();
            }
          }
        },
        child: Scaffold(
          backgroundColor: _atlasBackground,
          body: Stack(
            fit: StackFit.expand,
            children: [
              Positioned.fill(
                child: _AtlasSpaceBackground(
                  desktop: !_isMobileShell,
                  motionEnabled:
                      widget.motionEnabled &&
                      widget.visible &&
                      (desktop || !_open) &&
                      widget.homeSceneReady &&
                      widget.overlay == null,
                ),
              ),
              SafeArea(
                child: Stack(
                  children: [
                    Opacity(
                      opacity: 1,
                      child: ExcludeFocus(
                        excluding:
                            !widget.homeSceneReady || widget.overlay != null,
                        child: ExcludeSemantics(
                          excluding:
                              !widget.homeSceneReady || widget.overlay != null,
                          child: TickerMode(
                            enabled:
                                widget.visible &&
                                (desktop || !_open) &&
                                widget.overlay == null,
                            child: Padding(
                              padding: EdgeInsets.only(left: railWidth),
                              child: Column(
                                children: [
                                  if (widget.updateNotice != null)
                                    Padding(
                                      padding: const EdgeInsets.fromLTRB(
                                        8,
                                        4,
                                        8,
                                        6,
                                      ),
                                      child: ConstrainedBox(
                                        constraints: const BoxConstraints(
                                          maxWidth: 760,
                                        ),
                                        child: widget.updateNotice!,
                                      ),
                                    ),
                                  Expanded(
                                    child: !desktop
                                        ? _androidPageWithDrawer(
                                            page,
                                            screen.width,
                                          )
                                        : page,
                                  ),
                                  if (widget.turboOffer != null &&
                                      !keyboardVisible &&
                                      View.of(context).viewInsets.bottom == 0)
                                    _TurboOfferSlot(child: widget.turboOffer!),
                                  if (reserveFooter && !keyboardVisible) footer,
                                ],
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                    if (showRail && !_open)
                      Positioned(
                        left: 0,
                        top: 0,
                        bottom: 0,
                        width: railWidth,
                        child: KeyedSubtree(
                          key: const ValueKey('navigation-rail'),
                          child: _textNavigation(
                            telemetry: railTelemetry
                                ? widget.homeTelemetry
                                : null,
                          ),
                        ),
                      ),
                    if (widget.notice != null && !_open)
                      Positioned(
                        top: 4,
                        left: railWidth + 8,
                        right: 8,
                        child: _AtlasNoticeOverlay(
                          motion: widget.motionEnabled,
                          identity: widget.notice!.key,
                          maxHeight: 96,
                          collapsedLabel: 'Сообщения',
                          child: widget.notice!,
                        ),
                      ),
                    if (!widget.homeSceneReady)
                      Positioned.fill(
                        child: AbsorbPointer(
                          child: ColoredBox(
                            key: const ValueKey('android-home-loading-space'),
                            color: _atlasBackground,
                            child: _AtlasSpaceBackground(
                              motionEnabled:
                                  widget.motionEnabled && widget.visible,
                            ),
                          ),
                        ),
                      ),
                    Positioned(
                      right: 16,
                      bottom: widget.turboOffer != null ? 92 : 20,
                      child: SafeArea(
                        child: ConstrainedBox(
                          constraints: BoxConstraints(
                            maxWidth: math.min(
                              420.0,
                              math.max(0.0, screen.width - 32),
                            ),
                          ),
                          child: AnimatedSwitcher(
                            duration: widget.motionEnabled
                                ? const Duration(milliseconds: 180)
                                : Duration.zero,
                            child: widget.routeNotice,
                          ),
                        ),
                      ),
                    ),
                    if (widget.overlay != null)
                      Positioned.fill(child: widget.overlay!),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

// Overlay messages never become layout children of the page. Closing only
// collapses the presentation: errors and ongoing probes can still be opened.
class _AtlasNoticeOverlay extends StatefulWidget {
  const _AtlasNoticeOverlay({
    required this.motion,
    required this.child,
    required this.maxHeight,
    this.identity,
    this.collapsedLabel = 'Сообщения',
  });

  final Widget child;
  final bool motion;
  final double maxHeight;
  final Key? identity;
  final String collapsedLabel;

  @override
  State<_AtlasNoticeOverlay> createState() => _AtlasNoticeOverlayState();
}

class _AtlasNoticeOverlayState extends State<_AtlasNoticeOverlay> {
  bool _collapsed = false;

  @override
  void didUpdateWidget(covariant _AtlasNoticeOverlay oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.identity != widget.identity) _collapsed = false;
  }

  void _showDetails() {
    showDialog<void>(
      context: context,
      builder: (context) => Dialog(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 760),
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    const Expanded(child: Text('Сообщения Dropo')),
                    _AccessibleIconButton(
                      tooltip: 'Закрыть',
                      mouseCursor: SystemMouseCursors.click,
                      onPressed: () => Navigator.pop(context),
                      icon: const Icon(Icons.close),
                    ),
                  ],
                ),
                Flexible(child: SingleChildScrollView(child: widget.child)),
              ],
            ),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => _RoutingReveal(
    key: widget.identity,
    motion: widget.motion,
    child: Align(
      alignment: Alignment.topRight,
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 640),
        child: Material(
          key: const ValueKey('notice-overlay'),
          elevation: 6,
          color: _atlasSurface,
          borderRadius: BorderRadius.circular(10),
          clipBehavior: Clip.antiAlias,
          child: _collapsed
              ? TextButton.icon(
                  key: const ValueKey('reopen-notice'),
                  onPressed: _showDetails,
                  icon: const Icon(Icons.notifications_none, size: 18),
                  label: Text(widget.collapsedLabel),
                )
              : Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(
                      child: Semantics(
                        liveRegion: true,
                        child: ConstrainedBox(
                          constraints: BoxConstraints(
                            maxHeight: widget.maxHeight,
                          ),
                          child: SingleChildScrollView(child: widget.child),
                        ),
                      ),
                    ),
                    _AccessibleIconButton(
                      key: const ValueKey('expand-notice'),
                      tooltip: 'Открыть сообщение полностью',
                      mouseCursor: SystemMouseCursors.click,
                      onPressed: _showDetails,
                      icon: const Icon(Icons.open_in_full, size: 16),
                    ),
                    _AccessibleIconButton(
                      key: const ValueKey('dismiss-notice'),
                      tooltip: 'Свернуть сообщение',
                      mouseCursor: SystemMouseCursors.click,
                      onPressed: () => setState(() => _collapsed = true),
                      icon: const Icon(Icons.close, size: 18),
                    ),
                  ],
                ),
        ),
      ),
    ),
  );
}
