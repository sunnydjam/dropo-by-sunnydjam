part of 'main.dart';

/// Scrollable native section; long catalogs are built lazily.
class _FeaturePage extends StatefulWidget {
  const _FeaturePage({
    super.key,
    required this.title,
    required this.icon,
    this.child,
    this.headerAction,
    this.showTitle = true,
    this.slivers = const [],
  });
  final String title;
  final bool showTitle;
  final IconData icon;
  final Widget? child;
  final Widget? headerAction;
  final List<Widget> slivers;

  @override
  State<_FeaturePage> createState() => _FeaturePageState();
}

class _FeaturePageState extends State<_FeaturePage> {
  final scroll = ScrollController();
  @override
  void dispose() {
    scroll.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => LayoutBuilder(
    builder: (context, pageConstraints) {
      final compact =
          pageConstraints.maxWidth < 500 ||
          MediaQuery.textScalerOf(context).scale(1) > 1.4;
      final pinHeader =
          widget.headerAction != null &&
          pageConstraints.maxHeight >= 160 &&
          MediaQuery.viewInsetsOf(context).bottom == 0;
      final compactAction = Padding(
        padding: const EdgeInsets.fromLTRB(20, 8, 20, 8),
        child: Align(
          alignment: Alignment.centerRight,
          child: widget.headerAction,
        ),
      );
      final heading = !widget.showTitle
          ? compactAction
          : Padding(
              padding: EdgeInsets.fromLTRB(
                20,
                _isMobileShell ? 20 : _desktopSectionTopInset,
                20,
                20,
              ),
              child: LayoutBuilder(
                builder: (context, constraints) {
                  final title = Row(
                    children: [
                      Icon(
                        context
                                .dependOnInheritedWidgetOfExactType<
                                  _SectionIconScope
                                >()
                                ?.icon ??
                            widget.icon,
                        color: _homeAccent,
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Text(
                          widget.title,
                          style: TextStyle(
                            fontSize: pageConstraints.maxWidth < 330
                                ? 18
                                : pageConstraints.maxWidth < 500
                                ? 20
                                : 24,
                            fontWeight: FontWeight.w700,
                            color: _homeText,
                          ),
                        ),
                      ),
                    ],
                  );
                  if (widget.headerAction == null ||
                      (compact && _isMobileShell)) {
                    return title;
                  }
                  if (compact) {
                    return Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        title,
                        const SizedBox(height: 8),
                        Align(
                          alignment: Alignment.centerRight,
                          child: widget.headerAction!,
                        ),
                      ],
                    );
                  }
                  return Row(
                    children: [
                      Expanded(child: title),
                      const SizedBox(width: 12),
                      widget.headerAction!,
                    ],
                  );
                },
              ),
            );
      final body = Scrollbar(
        controller: scroll,
        child: CustomScrollView(
          controller: scroll,
          slivers: [
            if (widget.headerAction != null &&
                compact &&
                _isMobileShell &&
                !pinHeader)
              SliverToBoxAdapter(child: compactAction),
            if (widget.headerAction == null ||
                (compact && _isMobileShell) ||
                !pinHeader)
              SliverToBoxAdapter(child: heading),
            if (widget.child != null)
              SliverPadding(
                padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
                sliver: SliverToBoxAdapter(child: widget.child),
              ),
            ...widget.slivers,
          ],
        ),
      );
      return Material(
        key: const ValueKey('flat-feature-page'),
        color: Colors.transparent,
        child: !pinHeader
            ? body
            : Column(
                children: [
                  if (compact && _isMobileShell) compactAction else heading,
                  Expanded(child: body),
                ],
              ),
      );
    },
  );
}

class ServiceRoutesPage extends StatefulWidget {
  const ServiceRoutesPage({
    super.key,
    required this.bridge,
    required this.connected,
    required this.enabled,
    required this.routingMode,
    this.onChanged,
    this.onBusyChanged,
    this.routeSnapshot,
  });
  final CoreBridge bridge;
  final bool connected, enabled;
  final String routingMode;
  final VoidCallback? onChanged;
  final ValueChanged<bool>? onBusyChanged;
  final List<RouteService>? routeSnapshot;
  @override
  State<ServiceRoutesPage> createState() => _ServiceRoutesPageState();
}

class _ServiceRoutesPageState extends State<ServiceRoutesPage> {
  final search = TextEditingController();
  List<RouteService> services = const [];
  bool loading = true, busy = false, pinnedOnly = false;
  String loadError = '', feedback = '';
  int loadGeneration = 0;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void dispose() {
    search.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(covariant ServiceRoutesPage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!busy &&
        !loading &&
        widget.routeSnapshot != null &&
        !identical(oldWidget.routeSnapshot, widget.routeSnapshot)) {
      services = widget.routeSnapshot!.where((s) => !s.vpnOnly).toList();
      loadError = '';
    }
    if (!busy &&
        (oldWidget.connected != widget.connected ||
            (!oldWidget.enabled && widget.enabled))) {
      unawaited(_load());
    }
  }

  Future<void> _load() async {
    final generation = ++loadGeneration;
    setState(() {
      loading = true;
      loadError = '';
    });
    try {
      final result = await widget.bridge
          .routes(live: widget.connected)
          .timeout(const Duration(seconds: 10));
      if (mounted && generation == loadGeneration) {
        setState(() => services = result.where((s) => !s.vpnOnly).toList());
      }
    } catch (error) {
      if (mounted && generation == loadGeneration) {
        setState(() => loadError = _cleanError(error));
      }
    } finally {
      if (mounted && generation == loadGeneration) {
        setState(() => loading = false);
      }
    }
  }

  Future<void> _change(
    Future<Map<String, dynamic>> Function() action, {
    bool routeChange = true,
  }) async {
    if (busy || loading || !widget.enabled || loadError.isNotEmpty) return;
    widget.onBusyChanged?.call(true);
    setState(() {
      busy = true;
      feedback = 'Сохраняем…';
    });
    try {
      final result = await action();
      if (result['success'] != true) {
        throw StateError(result['error']?.toString() ?? 'Не удалось сохранить');
      }
      widget.onChanged?.call();
      if (!mounted) return;
      setState(
        () => feedback = !routeChange
            ? 'Быстрый список сохранён.'
            : widget.routingMode == 'all_traffic'
            ? 'Маршрут сохранён. Применится в режиме «Ручное».'
            : result['applied'] == true
            ? 'Маршрут применён.'
            : result['restarted'] == true
            ? 'Маршрут сохранён, VPN автоматически переподключён.'
            : 'Маршрут сохранён. Настройка применяется ядром при следующем подключении.',
      );
      await _load();
    } catch (error) {
      if (mounted) {
        setState(
          () => feedback = 'Не удалось сохранить: ${_cleanError(error)}',
        );
      }
    } finally {
      widget.onBusyChanged?.call(false);
      if (mounted) setState(() => busy = false);
    }
  }

  bool _pinned(RouteService service) =>
      service.homeVisible || isPrimaryHomeRouteService(service.tag);

  @override
  Widget build(BuildContext context) {
    final query = search.text.trim().toLowerCase();
    final filtered =
        services
            .where(
              (s) =>
                  (!pinnedOnly || _pinned(s)) &&
                  '${_homeRouteName(s)} ${s.tag} ${s.domainSuffixes.join(' ')} ${s.processNames.join(' ')}'
                      .toLowerCase()
                      .contains(query),
            )
            .toList()
          ..sort((a, b) {
            final order = primaryHomeRouteServiceTags.toList();
            final aIndex = order.indexOf(a.tag);
            final bIndex = order.indexOf(b.tag);
            final primary =
                (aIndex < 0 ? order.length : aIndex) -
                (bIndex < 0 ? order.length : bIndex);
            return primary != 0
                ? primary
                : _homeRouteName(a).compareTo(_homeRouteName(b));
          });
    final enabled = widget.enabled && !busy && !loading && loadError.isEmpty;
    return _FeaturePage(
      title: 'Приложения',
      icon: Icons.apps_outlined,
      slivers: [
        SliverPadding(
          padding: const EdgeInsets.symmetric(horizontal: 20),
          sliver: SliverToBoxAdapter(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Text(
                  'Выберите маршрут для сервиса. Звёздочка добавляет его в быстрый список.',
                  style: TextStyle(color: _homeMuted, height: 1.5),
                ),
                const SizedBox(height: 12),
                Text(
                  widget.routingMode == 'all_traffic'
                      ? 'Сейчас выбран режим «Автоматический». Индивидуальные маршруты сохраняются для режима выбранных сервисов.'
                      : 'В режиме выбранных сервисов остальные сайты и игры идут напрямую, если не заданы дополнительные правила.',
                  style: const TextStyle(color: _homeText, height: 1.5),
                ),
                const SizedBox(height: 8),
                Text(
                  _isMobileShell
                      ? 'На Android доступны Авто, Напрямую и VPN. Перед изменением маршрута отключите VPN.'
                      : 'При смене маршрута dropo безопасно переподключит VPN автоматически. Связь может кратковременно прерваться.',
                  style: const TextStyle(color: _homeMuted, height: 1.5),
                ),
                const SizedBox(height: 16),
                TextField(
                  key: const ValueKey('service-search'),
                  controller: search,
                  onChanged: (_) => setState(() {}),
                  decoration: InputDecoration(
                    labelText: 'Поиск сервиса или домена',
                    prefixIcon: const Icon(Icons.search),
                    suffixIcon: search.text.isEmpty
                        ? null
                        : _AccessibleIconButton(
                            tooltip: 'Очистить поиск',
                            onPressed: () => setState(search.clear),
                            icon: const Icon(Icons.close),
                          ),
                  ),
                ),
                const SizedBox(height: 10),
                Wrap(
                  spacing: 12,
                  crossAxisAlignment: WrapCrossAlignment.center,
                  children: [
                    FilterChip(
                      key: const ValueKey('services-pinned'),
                      label: const Text('Быстрый список'),
                      selected: pinnedOnly,
                      onSelected: (value) => setState(() => pinnedOnly = value),
                    ),
                    Text(
                      'Найдено: ${filtered.length}',
                      style: const TextStyle(color: _homeMuted),
                    ),
                  ],
                ),
                if (loading || busy) const LinearProgressIndicator(),
                if (!widget.enabled)
                  const Text(
                    'Управление временно недоступно. Дождитесь связи с ядром и завершения подключения.',
                    style: TextStyle(color: _homeMuted),
                  ),
                if (feedback.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 8),
                    child: Text(
                      feedback,
                      key: const ValueKey('service-feedback'),
                      style: const TextStyle(color: _homeText),
                    ),
                  ),
                if (loadError.isNotEmpty) ...[
                  Text(
                    'Не удалось обновить каталог: $loadError. Показанные данные могут быть устаревшими.',
                    style: const TextStyle(color: Colors.orangeAccent),
                  ),
                  TextButton(
                    onPressed: busy ? null : _load,
                    child: const Text('Повторить загрузку'),
                  ),
                ],
                if (!loading && loadError.isEmpty && filtered.isEmpty)
                  const Padding(
                    padding: EdgeInsets.all(20),
                    child: Text(
                      'Сервисы не найдены. Измените поиск или добавьте приложение.',
                    ),
                  ),
              ],
            ),
          ),
        ),
        SliverPadding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 20),
          sliver: SliverList.builder(
            itemCount: filtered.length,
            itemBuilder: (context, index) {
              final service = filtered[index];
              final primary = isPrimaryHomeRouteService(service.tag);
              return Column(
                key: ValueKey('service-card-${service.tag}'),
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  _HomeRouteServiceRow(
                    service: service,
                    keyPrefix: 'service',
                    statusKnown:
                        widget.enabled && loadError.isEmpty && !loading,
                    connected:
                        widget.connected &&
                        widget.enabled &&
                        loadError.isEmpty &&
                        !loading,
                    allTraffic: widget.routingMode == 'all_traffic',
                    enabled: enabled,
                    onRemove: null,
                    headerAction: _AccessibleIconButton(
                      key: ValueKey('pin-service-${service.tag}'),
                      tooltip: primary
                          ? 'Основной сервис'
                          : _pinned(service)
                          ? 'Убрать из быстрого списка'
                          : 'Добавить в быстрый список',
                      onPressed: enabled && !primary
                          ? () => _change(
                              () => widget.bridge.setHomeRouteServiceVisible(
                                service.tag,
                                !service.homeVisible,
                              ),
                              routeChange: false,
                            )
                          : null,
                      icon: Icon(
                        _pinned(service) ? Icons.star : Icons.star_border,
                        color: _pinned(service) ? _homeAccent : _homeMuted,
                      ),
                    ),
                    onPolicyChanged: (policy) => unawaited(
                      _change(
                        () => widget.bridge.setFreeAccessServiceMethod(
                          service.tag,
                          policy,
                        ),
                      ),
                    ),
                    onZapretStrategyChanged: (mode, tag) => unawaited(
                      _change(
                        () => widget.bridge.setZapretServiceStrategy(
                          service.tag,
                          mode,
                          tag,
                        ),
                      ),
                    ),
                  ),
                  if (service.processNames.isNotEmpty)
                    SelectableText(service.processNames.join(', ')),
                  if (service.tag == 'discord' && !_isMobileShell)
                    const Padding(
                      padding: EdgeInsets.only(top: 6),
                      child: Text(
                        'Для звонков и стримов Discord рекомендуется VPN. В браузере Dropo узнаёт Discord по доменам. Если WebRTC соединяется по IP без имени, можно привязать отдельный браузер к Discord. Это охватит все вкладки этого браузера.',
                        style: TextStyle(
                          color: _homeMuted,
                          fontSize: 12,
                          height: 1.4,
                        ),
                      ),
                    ),
                  if (service.domainSuffixes.isNotEmpty)
                    ExpansionTile(
                      tilePadding: EdgeInsets.zero,
                      title: const Text(
                        'Домены сервиса',
                        style: TextStyle(color: _homeMuted, fontSize: 12),
                      ),
                      children: [
                        Align(
                          alignment: Alignment.centerLeft,
                          child: SelectableText(
                            service.domainSuffixes.join(', '),
                            style: const TextStyle(
                              color: _homeMuted,
                              fontSize: 12,
                            ),
                          ),
                        ),
                      ],
                    ),
                ],
              );
            },
          ),
        ),
        SliverPadding(
          padding: const EdgeInsets.symmetric(horizontal: 20),
          sliver: SliverToBoxAdapter(
            child: _ApplicationBindingsEditor(
              bridge: widget.bridge,
              enabled: enabled,
              onBusyChanged: widget.onBusyChanged,
            ),
          ),
        ),
      ],
    );
  }
}
