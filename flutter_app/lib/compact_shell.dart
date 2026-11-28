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

class _AtlasDesktopShell extends StatefulWidget {
  const _AtlasDesktopShell({
    required this.activeSection,
    required this.disabled,
    required this.onSelect,
    this.onBack,
    this.sectionHistory = const [],
    this.onJump,
    required this.onWorkNetworks,
    required this.version,
    this.accountDisplay,
    this.onAbout,
    this.onBoost,
    this.offerBoost = true,
    this.homeTelemetry,
    this.homeSceneReady = true,
    this.visible = true,
    this.motionEnabled = true,
    required this.child,
    this.notice,
    this.updateNotice,
    this.overlay,
  });
  final String activeSection, version;
  final AccountDisplaySnapshot? accountDisplay;
  final VoidCallback? onAbout;
  final VoidCallback? onBoost;
  final bool offerBoost;
  final Widget? homeTelemetry;
  final bool homeSceneReady;
  final bool visible;
  final bool motionEnabled;
  final bool disabled;
  final ValueChanged<String> onSelect;
  final List<String> sectionHistory;
  final ValueChanged<String>? onJump;
  final VoidCallback? onBack;
  final VoidCallback? onWorkNetworks;
  final Widget child;
  final Widget? notice, updateNotice, overlay;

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
  static const _items = <(String, String, IconData)>[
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
    if (_isAndroidPlatform) {
      if (_animateDrawer) {
        _drawerAnimation.animateBack(0, curve: Curves.easeOutCubic);
      } else {
        _drawerAnimation.value = 0;
      }
    }
    if (restoreFocus) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _toggleFocus.requestFocus();
      });
    }
  }

  void _show() {
    if (_open || !_canShowDrawer) return;
    _androidHaptic();
    setState(() => _open = true);
    if (_isAndroidPlatform) {
      if (_animateDrawer) {
        _drawerAnimation.animateTo(1, curve: Curves.easeOutCubic);
      } else {
        _drawerAnimation.value = 1;
      }
    }
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && _open) _drawerFocus.requestFocus();
    });
  }

  String get _parentSection => switch (widget.activeSection) {
    'services' || 'service-settings' || 'android-services' => 'home',
    'profiles' || 'work' || 'dropo_space' || 'technical-settings' => 'advanced',
    'logs' || 'stats' || 'about' || 'guided-help' => 'help',
    _ => 'settings',
  };

  String get _selectedPrimary => switch (widget.activeSection) {
    'services' || 'service-settings' || 'android-services' => 'home',
    'logs' || 'stats' || 'about' || 'guided-help' => 'help',
    final section when _primarySections.contains(section) => section,
    _ => 'settings',
  };

  bool get _hasParent => !_primarySections.contains(widget.activeSection);

  bool get _canNavigateBack =>
      _hasParent || (_isMobileShell && widget.activeSection != 'home');

  static const _settingsParents = {
    'app-settings': 'settings',
    'advanced': 'settings',
    'help': 'settings',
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

  List<String> get _settingsTrail {
    final active = widget.activeSection;
    if (!_settingsParents.containsKey(active)) return const [];
    final history = widget.sectionHistory;
    final root = history.lastIndexOf('settings');
    if (root >= 0 &&
        history.skip(root + 1).every(_settingsParents.containsKey)) {
      return [
        ...history.skip(root).where((section) => section != active),
        active,
      ];
    }
    final trail = [active];
    while (_settingsParents.containsKey(trail.last)) {
      trail.add(_settingsParents[trail.last]!);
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

  Widget _account({bool compact = false, bool phone = false}) {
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
        style: TextButton.styleFrom(
          enabledMouseCursor: SystemMouseCursors.click,
          minimumSize: const Size(48, 48),
          padding: EdgeInsets.symmetric(
            horizontal: compact
                ? 0
                : phone
                ? 8
                : 12,
            vertical: 8,
          ),
          foregroundColor: selected ? _atlasMint : _atlasText,
          backgroundColor: selected
              ? _atlasMint.withValues(alpha: 0.12)
              : Colors.transparent,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(10),
          ),
          alignment: Alignment.centerLeft,
        ),
        child: Row(
          mainAxisAlignment: compact
              ? MainAxisAlignment.center
              : MainAxisAlignment.start,
          children: [
            Container(
              width: phone ? 30 : 36,
              height: phone ? 30 : 36,
              decoration: BoxDecoration(
                shape: BoxShape.circle,
                border: Border.all(
                  color: selected ? _atlasMint : _atlasMuted,
                  width: 1.5,
                ),
              ),
              child: Icon(
                Icons.person_outline_rounded,
                size: phone ? 22 : 26,
                semanticLabel: compact ? label : null,
              ),
            ),
            if (!compact) ...[
              SizedBox(width: phone ? 8 : 10),
              Expanded(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      phone && profile == null && !_isAndroidPlatform
                          ? 'Войти'
                          : label,
                      key: const ValueKey('account-display-name'),
                      maxLines: phone ? 1 : 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: phone ? 13 : 14,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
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
              if (!phone) const Icon(Icons.chevron_right, size: 20),
            ],
          ],
        ),
      ),
    );
  }

  Widget _versionLink({bool besideBrand = false}) => _AccessibleDescription(
    message: 'О приложении',
    child: TextButton(
      key: const ValueKey('app-version'),
      onPressed: widget.onAbout,
      style: TextButton.styleFrom(
        minimumSize: Size(besideBrand ? 0 : 88, 48),
        backgroundColor: Colors.transparent,
        padding: besideBrand
            ? const EdgeInsets.only(left: 8, right: 3, bottom: 7)
            : const EdgeInsets.symmetric(horizontal: 8),
        alignment: besideBrand ? Alignment.bottomLeft : Alignment.centerRight,
      ),
      child: Text(
        'v${widget.version}',
        style: const TextStyle(fontSize: 12, color: _atlasMuted),
      ),
    ),
  );

  Widget _brandWithVersion(Widget brand) => FittedBox(
    fit: BoxFit.scaleDown,
    alignment: Alignment.centerLeft,
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [brand, _versionLink(besideBrand: true)],
    ),
  );

  Widget _drawerPanel({required bool android}) {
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
          color: android ? _atlasSurface : Colors.transparent,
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
                    for (final item in _items)
                      if (_primarySections.contains(item.$1) &&
                          item.$1 != 'account')
                        _item(item),
                    if (!android && _isMobileShell)
                      Padding(
                        padding: const EdgeInsets.only(top: 16),
                        child: Text(
                          widget.version,
                          style: const TextStyle(
                            fontSize: 12,
                            color: _atlasMuted,
                          ),
                        ),
                      ),
                  ],
                ),
              ),
              if (!android) const Divider(height: 1),
              if (!android)
                Padding(
                  key: const ValueKey('account-drawer-footer'),
                  padding: const EdgeInsets.all(12),
                  child: _account(),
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
          child: _drawerPanel(android: true),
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
    final android = _isAndroidPlatform;
    final showRail = !android && screen.width >= 520;
    final navigationTextScale = MediaQuery.textScalerOf(context).scale(15) / 15;
    final expandedRail =
        showRail && screen.width >= 800 && navigationTextScale <= 1.5;
    final railWidth = showRail
        ? (expandedRail
              ? 208.0 + math.max(0.0, navigationTextScale - 1) * 144
              : 56.0)
        : 0.0;
    final contentWidth = screen.width - railWidth;
    final desktop = !_isMobileShell;
    final reserveFooter = desktop
        ? !showRail
        : _isAndroidPlatform ||
              widget.activeSection != 'home' ||
              contentWidth < 960 ||
              navigationTextScale > 1.3;
    final compactTelemetry = contentWidth < 760 || navigationTextScale > 1.5;
    final keyboardVisible = MediaQuery.viewInsetsOf(context).bottom > 0;
    final settingsTrail = _settingsTrail;
    final showCompactBrand =
        settingsTrail.isEmpty &&
        !expandedRail &&
        (!_isMobileShell || widget.activeSection == 'home');
    final title =
        _items
            .where((item) => item.$1 == widget.activeSection)
            .firstOrNull
            ?.$2 ??
        'Главная';
    final page = Column(
      children: [
        _homeChrome(
          Container(
            key: const ValueKey('compact-header'),
            constraints: const BoxConstraints(minHeight: 48),
            padding: EdgeInsets.only(left: showRail ? 16 : 0, right: 16),
            decoration: const BoxDecoration(
              border: Border(bottom: BorderSide(color: _atlasBorder)),
            ),
            child: Row(
              children: [
                if (!showRail) _toggle(),
                if (_canNavigateBack)
                  _AccessibleIconButton(
                    key: const ValueKey('section-back'),
                    tooltip: _uiText(context, 'Назад'),
                    onPressed: widget.disabled ? null : _back,
                    icon: const Icon(Icons.arrow_back),
                  ),
                if (showCompactBrand)
                  if (desktop)
                    Flexible(
                      flex: 2,
                      child: _brandWithVersion(
                        const Text('Dropo', style: _brandStyle),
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
                  child: settingsTrail.isNotEmpty
                      ? _SettingsBreadcrumbs(
                          sections: settingsTrail,
                          labels: {for (final item in _items) item.$1: item.$2},
                          onSelect: widget.disabled
                              ? null
                              : widget.onJump ?? _select,
                        )
                      : Platform.isAndroid || widget.activeSection == 'home'
                      ? Align(
                          alignment: Alignment.centerRight,
                          child: compactTelemetry ? widget.homeTelemetry : null,
                        )
                      : Text(
                          _uiText(context, title),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          textAlign: TextAlign.end,
                          style: const TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                ),
                if (!desktop && !reserveFooter) _versionLink(),
              ],
            ),
          ),
        ),
        Expanded(
          child: Platform.isAndroid || widget.activeSection == 'home'
              ? widget.child
              : Padding(
                  padding: const EdgeInsets.all(12),
                  child: Column(children: [Expanded(child: widget.child)]),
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
                      child: _open && !android
                          ? const SizedBox.shrink()
                          : _account(phone: true),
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
                      (android || !_open) &&
                      widget.homeSceneReady &&
                      widget.overlay == null,
                ),
              ),
              SafeArea(
                child: Stack(
                  children: [
                    Opacity(
                      opacity: !android && _open ? 0 : 1,
                      child: ExcludeFocus(
                        excluding:
                            (!android && _open) ||
                            !widget.homeSceneReady ||
                            widget.overlay != null,
                        child: ExcludeSemantics(
                          excluding:
                              (!android && _open) ||
                              !widget.homeSceneReady ||
                              widget.overlay != null,
                          child: TickerMode(
                            enabled:
                                widget.visible &&
                                (android || !_open) &&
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
                                    child: android
                                        ? _androidPageWithDrawer(
                                            page,
                                            screen.width,
                                          )
                                        : page,
                                  ),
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
                        child: MouseRegion(
                          key: const ValueKey('navigation-rail'),
                          child: DecoratedBox(
                            decoration: const BoxDecoration(
                              border: Border(
                                right: BorderSide(color: _atlasBorder),
                              ),
                            ),
                            child: Column(
                              children: [
                                if (expandedRail)
                                  SizedBox(
                                    height: 48,
                                    child: Padding(
                                      padding: const EdgeInsets.only(left: 18),
                                      child: _brandWithVersion(
                                        const Text(
                                          'Dropo',
                                          key: ValueKey('navigation-brand'),
                                          style: TextStyle(
                                            fontSize: 24,
                                            fontWeight: FontWeight.w800,
                                            letterSpacing: -0.8,
                                          ),
                                        ),
                                      ),
                                    ),
                                  )
                                else
                                  _toggle(),
                                Expanded(
                                  child: ListView(
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 4,
                                      vertical: 8,
                                    ),
                                    children: [
                                      for (final item in _items)
                                        if (_primarySections.contains(
                                              item.$1,
                                            ) &&
                                            item.$1 != 'account')
                                          _item(item, compact: !expandedRail),
                                    ],
                                  ),
                                ),
                                const Padding(
                                  padding: EdgeInsets.symmetric(horizontal: 8),
                                  child: Divider(height: 1),
                                ),
                                Padding(
                                  key: const ValueKey('account-rail-footer'),
                                  padding: const EdgeInsets.fromLTRB(
                                    4,
                                    8,
                                    4,
                                    8,
                                  ),
                                  child: _account(compact: !expandedRail),
                                ),
                              ],
                            ),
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
                    if (!android && _open) ...[
                      Positioned.fill(
                        child: ModalBarrier(
                          key: const ValueKey('navigation-scrim'),
                          dismissible: true,
                          onDismiss: () => _close(restoreFocus: true),
                          color: Colors.black.withValues(alpha: 0.35),
                          semanticsLabel: 'Закрыть меню',
                        ),
                      ),
                      Positioned(
                        left: 0,
                        top: 0,
                        bottom: 0,
                        width: math.min(280, screen.width - 48),
                        child: _drawerPanel(android: false),
                      ),
                    ],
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
