part of 'main.dart';

// Home-only presentation tokens. Network state stays in the shared core bridge.
const _homeSurface = _atlasSurface;
const _homeBorder = _atlasBorder;
const _homeText = Color(0xFFE8F3EF);
const _homeMuted = Color(0xFFA8BAB5);
const _homeAccent = Color(0xFF75E3AD);

bool _compactDesktopHome(BuildContext context) =>
    MediaQuery.sizeOf(context).width >= 600 &&
    MediaQuery.sizeOf(context).height < 620 &&
    MediaQuery.textScalerOf(context).scale(14) < 20;

class FreePlanBanner extends StatelessWidget {
  const FreePlanBanner({
    super.key,
    required this.signedIn,
    this.turboEntitled = false,
    this.onTurbo,
  });
  final bool signedIn, turboEntitled;
  final VoidCallback? onTurbo;

  @override
  Widget build(BuildContext context) {
    if (turboEntitled) return const SizedBox.shrink();
    final compact = _compactDesktopHome(context);
    return LayoutBuilder(
      builder: (context, constraints) {
        final largeText = MediaQuery.textScalerOf(context).scale(14) > 20;
        final shortAction = constraints.maxWidth < 520;
        final actionLabel = signedIn ? 'Купить Турбо' : 'Войти для Турбо';
        final action = Semantics(
          label: actionLabel,
          button: true,
          enabled: onTurbo != null,
          onTap: onTurbo,
          excludeSemantics: true,
          child: FilledButton(
            key: const ValueKey('free-plan-turbo'),
            onPressed: onTurbo,
            style: FilledButton.styleFrom(
              backgroundColor: const Color(0xFFC1F5DD),
              foregroundColor: const Color(0xFF12281F),
              minimumSize: const Size(72, 48),
              padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 12),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(10),
              ),
              textStyle: const TextStyle(
                fontFamily: 'Inter',
                fontSize: 13,
                fontWeight: FontWeight.w700,
              ),
            ),
            child: Text(
              shortAction ? (signedIn ? 'Турбо' : 'Войти') : actionLabel,
            ),
          ),
        );
        final details = Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            const Text(
              'Бесплатный тариф',
              style: TextStyle(
                color: Color(0xFFE5F2EA),
                fontFamily: 'Inter',
                fontSize: 14,
                fontWeight: FontWeight.w600,
                height: 1.25,
              ),
            ),
            const SizedBox(height: 3),
            Text(
              largeText
                  ? 'Возможны замедления.'
                  : 'Возможны замедления. Турбо — быстрее.',
              style: const TextStyle(
                color: Color(0xFFC3D2CB),
                fontFamily: 'Inter',
                fontSize: 12,
                height: 1.3,
              ),
            ),
          ],
        );
        final content = largeText
            ? details
            : Row(
                children: [
                  Container(
                    width: 32,
                    height: 32,
                    decoration: BoxDecoration(
                      color: const Color(0xFF203F33),
                      borderRadius: BorderRadius.circular(10),
                    ),
                    child: const Icon(
                      Icons.bolt_rounded,
                      color: Color(0xFF9EEBC7),
                      size: 23,
                    ),
                  ),
                  const SizedBox(width: 10),
                  Expanded(child: details),
                ],
              );
        return Container(
          key: const ValueKey('free-plan-banner'),
          width: double.infinity,
          padding: EdgeInsets.symmetric(
            horizontal: 12,
            vertical: compact ? 5 : 10,
          ),
          decoration: BoxDecoration(
            gradient: const LinearGradient(
              colors: [Color(0xFF14251F), Color(0xFF101A1C)],
              begin: Alignment.centerLeft,
              end: Alignment.centerRight,
            ),
            border: Border.all(color: const Color(0xFF30483D)),
            borderRadius: BorderRadius.circular(14),
            boxShadow: [
              BoxShadow(
                color: Colors.black.withValues(alpha: .16),
                blurRadius: 18,
                offset: const Offset(0, 5),
              ),
            ],
          ),
          child: largeText
              ? Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisSize: MainAxisSize.min,
                  children: [content, const SizedBox(height: 10), action],
                )
              : Row(
                  children: [
                    Expanded(child: content),
                    const SizedBox(width: 12),
                    action,
                  ],
                ),
        );
      },
    );
  }
}

class _HomeBrand extends StatelessWidget {
  const _HomeBrand();

  @override
  Widget build(BuildContext context) => Semantics(
    label: 'Dropo',
    excludeSemantics: true,
    child: const Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        Text(
          'Dr',
          style: TextStyle(
            color: _homeText,
            fontSize: 36,
            fontWeight: FontWeight.w800,
          ),
        ),
        Text(
          'opo',
          style: TextStyle(
            color: _homeAccent,
            fontSize: 36,
            fontWeight: FontWeight.w800,
          ),
        ),
      ],
    ),
  );
}

class _HomePanel extends StatelessWidget {
  const _HomePanel({required this.child});
  final Widget child;

  @override
  Widget build(BuildContext context) => Container(
    width: double.infinity,
    padding: const EdgeInsets.all(24),
    decoration: BoxDecoration(
      color: _homeSurface,
      borderRadius: BorderRadius.circular(12),
      border: Border.all(color: _homeBorder),
    ),
    child: DefaultTextStyle.merge(
      style: const TextStyle(color: _homeText, fontSize: 14, height: 1.4),
      child: child,
    ),
  );
}

// Shared by connection/source panels: avoid truncating the primary action at
// 200% text scaling or on a narrow native window.
class _HomeAdaptiveAction extends StatelessWidget {
  const _HomeAdaptiveAction({required this.content, required this.action});
  final Widget content;
  final Widget action;

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, constraints) {
      final stacked =
          constraints.maxWidth < 470 ||
          MediaQuery.textScalerOf(context).scale(14) > 21;
      if (stacked) {
        return Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [content, const SizedBox(height: 16), action],
        );
      }
      return Row(
        children: [
          Expanded(child: content),
          const SizedBox(width: 24),
          action,
        ],
      );
    },
  );
}

class _HomeConnectionPanel extends StatelessWidget {
  const _HomeConnectionPanel({
    required this.status,
    required this.online,
    required this.booting,
    required this.busy,
    required this.disconnecting,
    required this.routingMode,
    required this.enabled,
    required this.onPressed,
    this.operationError = false,
    this.motionEnabled = true,
    this.atlas = false,
    this.starting = false,
    this.animatedScene = false,
    this.connectionAttempt = 0,
    this.onLanded,
  });
  final CoreStatus status;
  final bool online, booting, busy, disconnecting, enabled;
  final String routingMode;
  final VoidCallback onPressed;
  final bool atlas;
  final bool operationError;
  final bool motionEnabled;
  final bool starting, animatedScene;
  final int connectionAttempt;
  final VoidCallback? onLanded;

  @override
  Widget build(BuildContext context) {
    final checking = status.connected && status.sourceVerification == 'pending';
    final failed = status.connected && status.sourceVerification == 'failed';
    final danger =
        !booting &&
        (!online || (status.hasError && !starting) || operationError || failed);
    final connected =
        !booting && online && status.connected && !checking && !danger;
    final stopping = disconnecting || status.disconnecting;
    final title = booting
        ? 'Запуск приложения'
        : !online
        ? 'Нет связи с ядром'
        : failed
        ? 'Не удалось подключиться'
        : checking
        ? 'Проверяем соединение…'
        : danger
        ? 'Требуется внимание'
        : stopping
        ? 'Отключение'
        : starting || status.connecting
        ? 'Подключение'
        : connected
        ? 'Подключено'
        : 'Отключено';
    final accent = danger
        ? const Color(0xFFFFB4AB)
        : busy
        ? const Color(0xFFFFD38B)
        : connected
        ? _homeAccent
        : _homeMuted;
    final description = danger
        ? 'Состояние подключения не подтверждено. Проверьте сообщение ниже.'
        : busy
        ? 'Подождите, пока приложение завершит текущую операцию.'
        : connected
        ? 'Подключение активно. Доступность сервисов проверяется отдельно.'
        : 'Выберите режим и нажмите «Подключить».';
    final mode = routingMode == 'all_traffic' ? 'Автоматический' : 'Ручное';
    if (atlas) {
      return _AtlasConnectionPanel(
        title: title,
        accent: accent,
        connected: connected,
        sessionActive: status.connected,
        checking: checking,
        connecting:
            !booting &&
            !stopping &&
            (starting || status.connecting || checking),
        animatedScene: animatedScene,
        connectionAttempt: connectionAttempt,
        onLanded: onLanded,
        busy: busy,
        stopping: stopping,
        enabled: enabled,
        onPressed: onPressed,
        hasError: danger,
        motionEnabled: motionEnabled,
      );
    }
    return _HomePanel(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          _HomeAdaptiveAction(
            content: Row(
              children: [
                Icon(
                  danger
                      ? Icons.error_outline
                      : connected
                      ? Icons.check_circle_outline
                      : Icons.power_settings_new,
                  size: 42,
                  color: accent,
                ),
                const SizedBox(width: 16),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Semantics(
                        liveRegion: true,
                        child: Text(
                          title,
                          key: const ValueKey('home-connection-state'),
                          style: const TextStyle(
                            fontSize: 26,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                      ),
                      const SizedBox(height: 4),
                      Text(
                        connected ? mode : 'Выбран режим: $mode',
                        style: const TextStyle(color: _homeMuted),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            action: FilledButton.icon(
              key: const ValueKey('home-connect'),
              onPressed: enabled ? onPressed : null,
              style: FilledButton.styleFrom(
                backgroundColor: _homeAccent,
                foregroundColor: const Color(0xFF08140F),
                disabledBackgroundColor: const Color(0xFF30433B),
                disabledForegroundColor: _homeMuted,
                minimumSize: const Size(0, 48),
                padding: const EdgeInsets.symmetric(
                  horizontal: 20,
                  vertical: 14,
                ),
                textStyle: const TextStyle(
                  fontFamily: 'Inter',
                  fontSize: 15,
                  fontWeight: FontWeight.w700,
                ),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(10),
                ),
              ),
              icon: busy
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.power_settings_new, size: 20),
              label: Text(
                busy
                    ? 'Подождите'
                    : status.connected
                    ? 'Отключить'
                    : 'Подключить',
              ),
            ),
          ),
          const Padding(
            padding: EdgeInsets.symmetric(vertical: 16),
            child: Divider(height: 1, color: _homeBorder),
          ),
          Text(
            description,
            style: const TextStyle(color: _homeMuted, fontSize: 13),
          ),
        ],
      ),
    );
  }
}

class _HomeRouteControls extends StatelessWidget {
  const _HomeRouteControls({
    required this.services,
    required this.enabled,
    required this.expanded,
    required this.routingMode,
    required this.hasSubscription,
    required this.connected,
    required this.onExpandedChanged,
    required this.onRoutingModeChanged,
    required this.onPolicyChanged,
    required this.onZapretStrategyChanged,
    required this.onAdd,
    required this.onRemove,
    this.atlas = false,
    this.onAllServices,
    this.summaryOnly = false,
  });

  final List<RouteService> services;
  final bool enabled;
  final bool expanded;
  final String routingMode;
  final bool hasSubscription;
  final bool connected;
  final ValueChanged<bool> onExpandedChanged;
  final ValueChanged<String> onRoutingModeChanged;
  final void Function(RouteService service, String policy) onPolicyChanged;
  final void Function(RouteService service, String mode, String strategyTag)
  onZapretStrategyChanged;
  final VoidCallback? onAdd;
  final void Function(RouteService service, bool visible) onRemove;
  final bool atlas;
  final VoidCallback? onAllServices;
  final bool summaryOnly;

  @override
  Widget build(BuildContext context) {
    final ordered = List<RouteService>.from(services);
    final primaryOrder = primaryHomeRouteServiceTags.toList();
    ordered.sort((left, right) {
      final leftIndex = primaryOrder.indexOf(left.tag);
      final rightIndex = primaryOrder.indexOf(right.tag);
      if (leftIndex >= 0 || rightIndex >= 0) {
        if (leftIndex < 0) return 1;
        if (rightIndex < 0) return -1;
        return leftIndex.compareTo(rightIndex);
      }
      return left.name.compareTo(right.name);
    });

    if (atlas) return _AtlasRouteControls(controls: this, services: ordered);
    return Container(
      key: const ValueKey('home-route-controls'),
      width: double.infinity,
      padding: const EdgeInsets.all(24),
      decoration: BoxDecoration(
        color: _homeSurface,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: _homeBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const Text(
            'Режим подключения',
            style: TextStyle(
              color: Color(0xFFE8F3EF),
              fontSize: 14,
              fontWeight: FontWeight.w800,
            ),
          ),
          const SizedBox(height: 8),
          Flex(
            direction: MediaQuery.textScalerOf(context).scale(14) > 21
                ? Axis.vertical
                : Axis.horizontal,
            mainAxisSize: MainAxisSize.min,
            children: [
              Flexible(
                fit: FlexFit.loose,
                child: _HomeRoutingModeButton(
                  key: const ValueKey('home-routing-selected'),
                  icon: Icons.account_tree_outlined,
                  label: 'Ручное',
                  selected: routingMode != 'all_traffic',
                  enabled: enabled,
                  onPressed: () => onRoutingModeChanged('blocked_only'),
                ),
              ),
              const SizedBox(width: 8, height: 8),
              Flexible(
                fit: FlexFit.loose,
                child: _AccessibleDescription(
                  message: hasSubscription
                      ? 'Направить сервисы из списка блокировок и ИИ-сервисы через VPN'
                      : _isMobileShell
                      ? 'Сначала добавьте VPN-подписку'
                      : 'Бесплатный публичный источник или своя подписка',
                  child: _HomeRoutingModeButton(
                    key: const ValueKey('home-routing-all-vpn'),
                    icon: Icons.shield_outlined,
                    label: 'Автоматический',
                    selected: routingMode == 'all_traffic',
                    enabled: enabled,
                    onPressed: () => onRoutingModeChanged('all_traffic'),
                  ),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Text(
            routingMode == 'all_traffic'
                ? 'Заблокированные сервисы и сервисы с ограничениями для РФ идут через VPN. Остальные сайты открываются напрямую.'
                : 'Маршруты сервисов и каталоги блокировок. Остальное — напрямую.',
            style: const TextStyle(
              color: _homeMuted,
              fontSize: 13,
              height: 1.4,
            ),
          ),
          const SizedBox(height: 16),
          const Divider(height: 1, color: _homeBorder),
          const SizedBox(height: 4),
          Row(
            children: [
              const Icon(Icons.alt_route, size: 16, color: Color(0xFF75E3AD)),
              const SizedBox(width: 7),
              const Expanded(
                child: Text(
                  'Маршруты сервисов',
                  style: TextStyle(
                    color: Color(0xFFE8F3EF),
                    fontSize: 13,
                    fontWeight: FontWeight.w800,
                  ),
                ),
              ),
              TextButton(
                key: const ValueKey('toggle-home-route-services'),
                onPressed: () => onExpandedChanged(!expanded),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(expanded ? 'Скрыть' : 'Показать'),
                    const SizedBox(width: 3),
                    Icon(
                      expanded ? Icons.expand_less : Icons.expand_more,
                      size: 18,
                    ),
                  ],
                ),
              ),
            ],
          ),
          if (expanded) ...[
            if (routingMode == 'all_traffic')
              const Padding(
                padding: EdgeInsets.fromLTRB(4, 5, 4, 2),
                child: Text(
                  'Политики ниже сохранены для режима «Ручное».',
                  style: TextStyle(color: Color(0xFFA8BAB5), fontSize: 11),
                ),
              ),
            Align(
              alignment: Alignment.centerRight,
              child: TextButton.icon(
                key: const ValueKey('add-home-route-service'),
                onPressed: onAdd,
                icon: const Icon(Icons.add, size: 16),
                label: const Text('Добавить сервис'),
              ),
            ),
            ...ordered.map(
              (service) => _HomeRouteServiceRow(
                service: service,
                connected: connected,
                allTraffic: routingMode == 'all_traffic',
                enabled: enabled,
                onPolicyChanged: (policy) => onPolicyChanged(service, policy),
                onZapretStrategyChanged: (mode, strategyTag) =>
                    onZapretStrategyChanged(service, mode, strategyTag),
                onRemove: isPrimaryHomeRouteService(service.tag)
                    ? null
                    : () => onRemove(service, false),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _HomeRoutingModeButton extends StatelessWidget {
  const _HomeRoutingModeButton({
    super.key,
    required this.icon,
    required this.label,
    required this.selected,
    required this.enabled,
    required this.onPressed,
  });

  final IconData icon;
  final String label;
  final bool selected;
  final bool enabled;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return OutlinedButton.icon(
      onPressed: enabled ? onPressed : null,
      icon: Icon(icon, size: 16),
      label: Text(label, textAlign: TextAlign.center),
      style: OutlinedButton.styleFrom(
        minimumSize: const Size(double.infinity, 48),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 14),
        textStyle: const TextStyle(
          fontFamily: 'Inter',
          fontSize: 14,
          fontWeight: FontWeight.w700,
        ),
        foregroundColor: selected
            ? const Color(0xFF08140F)
            : const Color(0xFFD8E4E0),
        backgroundColor: selected
            ? const Color(0xFF75E3AD)
            : Colors.transparent,
        side: BorderSide(
          color: selected ? const Color(0xFF75E3AD) : const Color(0xFF3C554E),
        ),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(8)),
      ),
    );
  }
}

String _homeServiceConnectionCaption(String method) {
  final value = method.trim().toLowerCase();
  if (value == 'no route') return 'Для сервиса нет подключения';
  if (value.contains('no vpn')) {
    return 'Сейчас: напрямую · VPN недоступен';
  }
  if (value == 'vpn' || value.contains('через vpn')) {
    return 'Сейчас: через VPN';
  }
  if (value == 'direct' ||
      value.contains('напрямую') ||
      value == 'прямое подключение') {
    return 'Сейчас: напрямую';
  }
  if (value.contains('zapret') || value.contains('обход')) {
    return 'Сейчас: обход блокировки';
  }
  return 'Способ подключения уточняется';
}

class _HomeRouteServiceRow extends StatelessWidget {
  const _HomeRouteServiceRow({
    required this.service,
    required this.connected,
    required this.allTraffic,
    required this.enabled,
    required this.onPolicyChanged,
    required this.onZapretStrategyChanged,
    required this.onRemove,
    this.keyPrefix = 'home',
    this.headerAction,
    this.statusKnown = true,
  });

  final RouteService service;
  final bool connected, allTraffic;
  final bool enabled;
  final ValueChanged<String> onPolicyChanged;
  final void Function(String mode, String strategyTag) onZapretStrategyChanged;
  final VoidCallback? onRemove;
  final String keyPrefix;
  final Widget? headerAction;
  final bool statusKnown;

  @override
  Widget build(BuildContext context) {
    final selected = _normalizedHomeRoutePolicy(service);
    return Padding(
      padding: const EdgeInsets.only(top: 6),
      child: Container(
        padding: const EdgeInsets.fromLTRB(9, 8, 7, 8),
        decoration: const BoxDecoration(
          border: Border(bottom: BorderSide(color: _atlasBorder)),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    _homeRouteName(service),
                    style: const TextStyle(
                      color: Color(0xFFE8F3EF),
                      fontSize: 15,
                      fontWeight: FontWeight.w800,
                    ),
                  ),
                ),
                ?headerAction,
                if (onRemove != null)
                  _AccessibleIconButton(
                    key: ValueKey('remove-home-route-${service.tag}'),
                    tooltip: 'Убрать из быстрого списка',
                    onPressed: enabled ? onRemove : null,
                    visualDensity: VisualDensity.compact,
                    constraints: const BoxConstraints.tightFor(
                      width: 44,
                      height: 44,
                    ),
                    padding: EdgeInsets.zero,
                    icon: const Icon(Icons.close, size: 15),
                  ),
              ],
            ),
            const SizedBox(height: 5),
            LayoutBuilder(
              builder: (context, bounds) {
                final options = [
                  for (final method in _homeRoutePolicyOptions(
                    service,
                    showUnavailable: true,
                  ))
                    if (method == 'zapret')
                      _AccessibleDescription(
                        message: service.zapretSupported
                            ? service.tag == 'discord'
                                  ? 'Эксперимент: web/API могут работать, voice/video не гарантируются'
                                  : 'Встроенный обход блокировки'
                            : 'Zapret недоступен для этого сервиса',
                        child: _homeRouteButton(
                          service,
                          'zapret',
                          service.tag == 'discord'
                              ? 'Zapret (эксп.)'
                              : 'Zapret',
                          selected,
                          supported: service.zapretSupported,
                        ),
                      )
                    else
                      _homeRouteButton(service, method, switch (method) {
                        'vpn' => 'VPN',
                        'direct' => 'Напрямую',
                        'auto' => 'Авто',
                        _ => method,
                      }, selected),
                ];
                final stacked =
                    bounds.maxWidth < 340 ||
                    MediaQuery.textScalerOf(context).scale(13) > 18;
                return Container(
                  padding: const EdgeInsets.all(3),
                  decoration: BoxDecoration(
                    color: _atlasSurface,
                    borderRadius: BorderRadius.circular(10),
                  ),
                  child: stacked
                      ? Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: options,
                        )
                      : Row(
                          children: [
                            for (final option in options)
                              Expanded(child: option),
                          ],
                        ),
                );
              },
            ),
            const SizedBox(height: 8),
            Text(
              !statusKnown
                  ? 'Текущее подключение уточняется'
                  : !connected
                  ? 'Применится при подключении'
                  : allTraffic
                  ? 'Сейчас действует режим «Автоматический»'
                  : _homeServiceConnectionCaption(service.method),
              style: const TextStyle(
                color: _homeMuted,
                fontSize: 12,
                height: 1.4,
              ),
            ),
            if (selected == 'zapret' &&
                service.zapretStrategyOptions.isNotEmpty) ...[
              Material(
                color: Colors.transparent,
                child: ExpansionTile(
                  key: ValueKey('$keyPrefix-route-details-${service.tag}'),
                  tilePadding: EdgeInsets.zero,
                  childrenPadding: const EdgeInsets.only(bottom: 8),
                  title: const Text(
                    'Стратегия и ограничения',
                    style: TextStyle(color: _homeText, fontSize: 13),
                  ),
                  children: [
                    _HomeZapretStrategyControls(
                      service: service,
                      enabled: enabled,
                      onChanged: onZapretStrategyChanged,
                    ),
                  ],
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  Widget _homeRouteButton(
    RouteService service,
    String policy,
    String label,
    String selected, {
    bool supported = true,
  }) {
    return _ServiceRoutePolicyButton(
      key: ValueKey('$keyPrefix-route-${service.tag}-$policy'),
      comfortable: true,
      label: label,
      selected: selected == policy,
      enabled: enabled && supported,
      onPressed: () => onPolicyChanged(policy),
    );
  }
}

class _HomeZapretStrategyControls extends StatelessWidget {
  const _HomeZapretStrategyControls({
    required this.service,
    required this.enabled,
    required this.onChanged,
  });

  final RouteService service;
  final bool enabled;
  final void Function(String mode, String strategyTag) onChanged;

  @override
  Widget build(BuildContext context) {
    final manual = service.zapretStrategyMode == 'manual';
    final experimentalAuto = service.tag == 'discord';
    final options = service.zapretStrategyOptions;
    final selectedTag =
        options.any((option) => option.tag == service.zapretSelectedStrategy)
        ? service.zapretSelectedStrategy
        : options.first.tag;
    final effective = service.zapretEffectiveStrategyLabel.isEmpty
        ? 'ещё не определена'
        : service.zapretEffectiveStrategyLabel;

    return Container(
      key: ValueKey('home-zapret-strategy-${service.tag}'),
      padding: const EdgeInsets.all(8),
      decoration: BoxDecoration(
        color: _atlasSurface,
        borderRadius: BorderRadius.circular(7),
        border: Border.all(color: _atlasBorder),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              const Expanded(
                child: Text(
                  'Стратегия Zapret',
                  style: TextStyle(
                    color: Color(0xFFDDEBE6),
                    fontSize: 14,
                    fontWeight: FontWeight.w700,
                  ),
                ),
              ),
              Flexible(
                child: TextButton.icon(
                  key: ValueKey('zapret-auto-${service.tag}'),
                  onPressed: enabled ? () => onChanged('auto', '') : null,
                  icon: const Icon(Icons.auto_fix_high, size: 15),
                  label: Text(
                    experimentalAuto
                        ? manual
                              ? 'Авто (эксп.)'
                              : 'Повторить (эксп.)'
                        : manual
                        ? 'Авто'
                        : 'Подобрать заново',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
              ),
            ],
          ),
          Text(
            manual
                ? 'Выбрана вручную: $effective'
                : service.zapretStrategyNotFound
                ? 'Результат: подходящая стратегия не найдена'
                : experimentalAuto
                ? 'Авто (эксперимент): проверяется $effective'
                : 'Стратегия по данным ядра: $effective',
            style: TextStyle(
              color: !manual && service.zapretStrategyNotFound
                  ? const Color(0xFFFF9C92)
                  : const Color(0xFFA8BAB5),
              fontSize: 13,
            ),
          ),
          if (experimentalAuto) ...[
            const SizedBox(height: 3),
            const Text(
              'Обход Discord экспериментальный: сайт может работать, а звонки — нет. Для звонков рекомендуем VPN.',
              style: TextStyle(
                color: Color(0xFFFFC979),
                fontSize: 13,
                height: 1.4,
              ),
            ),
          ],
          const SizedBox(height: 5),
          DropdownButtonFormField<String>(
            key: ValueKey('zapret-manual-${service.tag}'),
            initialValue: manual ? selectedTag : null,
            isExpanded: true,
            decoration: const InputDecoration(
              labelText: 'Выбрать вручную',
              isDense: true,
              border: OutlineInputBorder(),
              contentPadding: EdgeInsets.symmetric(horizontal: 9, vertical: 8),
            ),
            items: options
                .map(
                  (option) => DropdownMenuItem<String>(
                    value: option.tag,
                    child: Text(
                      option.label,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(fontSize: 11),
                    ),
                  ),
                )
                .toList(growable: false),
            onChanged: enabled
                ? (value) {
                    if (value != null) onChanged('manual', value);
                  }
                : null,
          ),
        ],
      ),
    );
  }
}

class _AddHomeRouteServiceSheet extends StatelessWidget {
  const _AddHomeRouteServiceSheet({required this.services});

  final List<RouteService> services;

  @override
  Widget build(BuildContext context) {
    return SafeArea(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * 0.72,
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const Padding(
              padding: EdgeInsets.fromLTRB(18, 4, 18, 12),
              child: Text(
                'Добавить сервис',
                style: TextStyle(
                  color: Color(0xFFE8F3EF),
                  fontSize: 16,
                  fontWeight: FontWeight.w800,
                ),
              ),
            ),
            Expanded(
              child: ListView.separated(
                padding: const EdgeInsets.fromLTRB(10, 0, 10, 16),
                itemCount: services.length,
                separatorBuilder: (_, _) => const SizedBox(height: 4),
                itemBuilder: (context, index) {
                  final service = services[index];
                  return ListTile(
                    key: ValueKey('add-home-route-${service.tag}'),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(8),
                    ),
                    tileColor: const Color(0xFF172824),
                    title: Text(
                      _homeRouteName(service),
                      style: const TextStyle(color: Color(0xFFE8F3EF)),
                    ),
                    trailing: const Icon(Icons.add_circle_outline),
                    onTap: () => Navigator.of(context).pop(service),
                  );
                },
              ),
            ),
          ],
        ),
      ),
    );
  }
}
