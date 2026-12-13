# Changelog

Significant changes in the `Dropo by sunnydjam` fork are documented here.

## 4.0.49 — 2026-12-13

- В Windows авторежим учитывает повторные сбои прямого HTTPS-соединения. После трёх раздельных сбоев за десять минут и успешной проверки VPN новые подключения к этому домену временно идут через VPN. Через 15 минут правило снимается.
- В Windows и Android защищённый DNS для сервисов из каталога учитывает недавние ошибки и время ответа серверов. При задержке резерв начинает проверку раньше.
- После восстановления сети Windows быстрее перепроверяет выбранный вход. Ручной выбор сохраняется при единичном сбое. При переходе на резерв Dropo Free и Turbo сохраняют открытые соединения.
- Журнал Windows теперь отмечает длительное ожидание входящих данных по нескольким TCP-соединениям без записи адресов и содержимого трафика.

## 4.0.48 — 2026-12-12

- В Windows и Android добавлен региональный кеш защищённого DNS для популярных сервисов. Повторные запросы объединяются, резерв подключается при задержке или сбое.
- Добавлены подписанные обновления каталога и ограниченный по времени резерв на случай недоступности DNS.
- В разделе «Сетевая память» появилась статистика DNS.

## 4.0.47 — 2026-12-12

- Windows и Android используют DNS обоих московских входов для всех трёх способов подключения, включая ранее сохранённые профили.
- Добавлен приоритет IPv6 и резервный переход на IPv4. Уточнён выбор самого быстрого доступного входа.
- Обновлены сетевые библиотеки, среда сборки и проверки маршрутов.

## 4.0.46 — Dropo Free и диагностика на Android

- При первом подключении Android объясняет, что сервис выдачи профиля Dropo Free временно недоступен, если запрос настроек получил ошибку сервера. Отчёт для поддержки сохраняет отдельный код причины. Сообщения о подготовке источника отображаются без служебного префикса `Bad state`.
- Диагностика Android учитывает HTTP-код, который вернул сервис. Когда Canva отвечает HTTP 403, приложение показывает, что сайт отклонил проверочный запрос.
- На сервере восстановлена выдача гостевых профилей, подписанного каталога и подписок. Исправление уже действует для установленной версии 4.0.45 из Google Play. На Poco F5 проверены первое и повторное подключение по Wi-Fi в автоматическом и ручном режимах.

## 4.0.42 — Два московских входа

- В Windows и Android управляемый профиль получает один из двух московских входов с равной вероятностью. При отказе клиент может перейти на второй с сохранением региона выхода.
- В разделе «Источники VPN → Ещё» видны обе точки, протоколы, замеры и активный маршрут. Можно вручную выбрать точку и протокол.
- Обновлены адреса Dropo Free после переноса во Францию. У Turbo сохраняется финский выход.

## 4.0.41 — Диагностика Windows и Android

- На Android можно собрать результаты проверки сервисов и скорости в ZIP и отправить его разработчикам из приложения.

- Windows хранит до 50 МиБ последних действий и экспортирует журнал в TXT. Диагностика сохраняет результаты проверки сервисов, скорости и сетевых ошибок в ZIP. Пользователь может отправить его в обсуждение релиза.
- Журнал показывает измеренные задержки вариантов Free/Turbo и выбранное подключение. При автоматическом переключении Windows сообщает прежний и новый источник.

## 4.0.40 — Telegram на Android

- В режиме «Автоматический» Telegram и Telegram X идут через VPN по идентификатору приложения, включая соединения с дата-центрами по IP. В режиме «Ручное» действует выбранный маршрут.

## 4.0.39 — Диагностика Windows и Dropo Free на Android

- Проверка связи с Copilot использует `/_ping`. Для Canva ответ HTTP 403 отображается как ответ сервиса с отказом в доступе.
- Android Preview получает профиль Dropo Free по актуальному адресу API. Значок приложения остаётся на месте, пока открыт экран VPN.

## 4.0.31 — Переключатель режимов Windows

- Подпись выбранного режима расположена под переключателем, за пределами рамки. Её размер уменьшен с 20,8 до 17,3.

## 4.0.30 — Маскот и переключатель режима

- Плащ диагноста доходит до края Земли по всей ширине. Покачивающийся кабель сохраняет фактуру и медные жилы оригинальной иллюстрации.
- Переключатель над профилем увеличен. Обе иконки и подпись выбранного режима центрированы в общей панели.

## 4.0.29 — Полевой диагност и выбор режима

- В ожидании кабель в руке диагноста покачивается и искрит, уши и брови шевелятся. Силуэт обрезается по радиусу Земли.
- Режим можно выбрать до подключения и во время перехода. В автоматическом режиме Земля крупнее и расположена по центру свободной области.

## 4.0.28 — Главный экран

- Диагност выглядывает из-за круглого края Земли, плавно взлетает и возвращается. При подключённом VPN он покачивается, моргает и поправляет очки.
- Переключатель режима расположен над профилем. В ручном режиме Земля поднимается и под ней появляются вкладки маршрутизации.

## 4.0.27 — Полевой диагност

- Новый маскот осматривает Землю стетоскопом, взлетает при подключении, показывает обрыв связи и улыбается после успешного соединения.

## 4.0.26 — Windows

- Ярлыки, окно и фоновый процесс Windows используют то же сердце-кабель, что и трей. Окно обновляет индикатор подключения при получении состояния ядра.

## 4.0.25 — Windows и Android

- Освещение дневной стороны Земли стало мягче. Ночная сторона сохраняет огни городов.
- Новый знак Dropo — бирюзовое сердце из кабеля. Нижняя зелёная точка показывает активный VPN, красная — ошибку. В отключённом состоянии отображается только сердце.

## 4.0.24 — Windows

- При подключении чёрно-белая Земля плавно проявляет немного цвета и возвращается к серому. После соединения солнечная сторона ярче, океаны синее, а над материками появляются тёплые золотистые блики.

## 4.0.23 — Windows

- Во время подключения Земля сохраняет сдержанный ночной оттенок. После соединения боковой солнечный свет проявляет цвет поверхности, а на теневой стороне остаются огни городов.

## 4.0.22 — Windows

- В подключённом состоянии вернулась ночная Земля с тёплыми огнями городов и приглушённым оттенком поверхности.
- На странице источников убран повтор названия и значка из бокового меню. Кнопка добавления источника остаётся вверху.

## 4.0.21 — Windows

- При успешном подключении Земля показывает океаны и материки в естественных цветах. При отключении Земля плавно возвращается к серому цвету, а маскот садится.
- В левом меню при наведении светлеет текст. Уменьшен верхний отступ разделов, а задержка VPN выделена фирменным мятным цветом.
- В ручном режиме первой открывается вкладка «Защита от блокировок», за ней идут приложения, домены и IP-адреса, затем временные маршруты.

## 4.0.20 — Windows

- На ПК боковое меню открыто при любой ширине. Размер рабочей области меняется с пропорцией 4:3, от 800×600 до 1120×840 при наличии места на мониторе. Земля и маскот масштабируются вместе.
- У разделов и вложенных настроек общие отступы. Мятный цвет выделяет активный раздел, текущую страницу в пути и значки при наведении.
- Обновлены значки приложения, установщика и трея Windows, а также ресурсы Android.

## 4.0.19 — Windows

- У разделов Windows теперь общие отступы и мятный акцент. Названия в боковом меню остаются на одной строке. Название Dropo и номер версии открывают окно «О приложении».
- Баннер Turbo доступен и при переходе между разделами для пользователей бесплатного тарифа.
- После подключения Земля с маскотом уменьшается и поднимается, освобождая место для переключателя режимов. Размер окна ограничивается с учётом масштаба и рабочей области монитора.

## 4.0.18 — Windows

- В боковом меню Windows названия разделов отображаются крупным текстом на звёздном фоне. Текущий раздел выделяется белым текстом и мятной чертой слева. Аккаунт закреплён внизу.
- На главном экране убрана верхняя полоса. После подключения кнопка питания сохраняет круглую форму, снизу появляется стрелка с подписью «Отключить».

## 4.0.17 — Windows

- При запуске Земля вращается в серых тонах, пока Dropo получает состояние VPN.
- При отключении VPN Земля плавно теряет цвет, а маскот возвращается на место. Анимация не задерживает отключение и учитывает настройку уменьшения движения.

## 4.0.16 — Windows

- Исправлен сбой подключения на компьютерах, где Windows резервирует разные порты для TCP и UDP. Теперь каждое реле получает доступный порт для своего протокола.
- После нажатия «Подключить» маскот начинает взлетать до появления предупреждения о другом VPN. При отмене он возвращается в состояние ожидания.
- Исправлен повторный запуск приложения после установки обновления Windows.

## 4.0.14 — Windows и Android

- Windows привязывает временные маршруты, перепроверки и сохранение стратегий к физической сети. Команда «Всегда через VPN» добавляет домен в пассивную защиту.
- Остановка VPN отменяет ручной подбор. Проверка Discord сохраняет стратегию после подтверждения двустороннего медиапотока.
- Во вкладке «Временно через VPN» доступны временные правила, в настройках — их сроки и сетевая память. Уведомления об обновлении появляются плавно.
- Обновлены Flutter, сетевые компоненты и диагностика Telegram Web для Windows.

## 4.0.13 — Windows

- В режимах «Автоматический» и «Ручное» Dropo может временно направлять отдельный HTTPS-сайт через VPN, если прямое соединение оборвалось и независимая проверка подтвердила доступ через VPN. Уже открытые соединения сохраняют свой маршрут.
- Решение запоминается для точного домена и текущей сети. После 12 часов Dropo перепроверяет маршрут при обращении. Без нового подтверждения запись истекает через 24 часа.
- В разделе «Домены и IP-адреса → Временно через VPN» можно посмотреть найденные маршруты, перепроверить или удалить запись, сохранить домен в личном списке и отключить автоматическое восстановление.
- Повторная классификация обычных соединений использует кэш. Обязательные VPN-сервисы и явно выбранные пользователем стратегии сохраняют приоритет.

## 4.0.12 — Windows

- В локальный каталог блокировок Dropo добавлены `pypi.org` и `files.pythonhosted.org`. Индекс PyPI и загрузки пакетов используют VPN в режимах «Автоматический» и «Ручное».

## 4.0.11 — Windows и Android Preview

- В Windows привязка браузера «Через VPN» сохраняет приоритет, когда для сайта выбран Zapret.
- Каталог находит кириллические домены по полному имени и по его части, в том числе в личном списке.
- На Android карточка сервиса и список его доменов корректно раскрываются после прокрутки.

## 4.0.10 — Windows

- Режим «Автоматический» отправляет через VPN заблокированные сервисы и сервисы с ограничениями для РФ. Обычные сайты открываются напрямую. Защита от блокировок включена по умолчанию, ручное отключение сохраняется.
- Защита Windows заранее запускает резервный Wintun. При остановке основного маршрутизатора резерв применяет те же правила для защищённых приложений и доменов, пока Dropo восстанавливает основной процесс.
- Удаление Dropo очищает запись автозапуска после остановки ядра, в том числе сразу после обновления.
- Каталог защиты расширен для Cursor, Antigravity и Copilot CLI. Голосовые соединения ChatGPT распознаются по клиенту, порту и выделенному адресу OpenAI.
- Диагностика проверяет доступность OpenAI, Claude, Gemini и HTTP/2 у Cursor через активный VPN.

## 4.0.9 — Windows

- Dropo распознаёт встроенный процесс Claude Code `claude.exe` без учёта регистра и направляет его соединения через VPN, включая соединения по IP без видимого домена.
- Диагностика проверяет доступность Claude Code API через VPN и показывает сетевые ошибки и неожиданные ответы Anthropic.

## 4.0.8 — Windows

- На главном экране выбор «Ручное» или «Всё через VPN» плавно появляется после успешного подключения. В настройках все три списка маршрутизации доступны и без подключения.
- Во вкладках «Приложения», «Защита от блокировок» и «Домены и IP-адреса» используется единое оформление строк и разделителей. У защищённых сервисов появились иконки и пояснение о пассивной защите при потере VPN.
- Кнопка добавления в каждой вкладке сохраняет запись на устройстве. Для приложений по умолчанию выбран VPN, ранее сохранённый ручной выбор сохраняется.

## 4.0.6 — Windows

- Windows дожидается завершения сетевых процессов при выходе из трея и сохраняет настройки системного прокси другого клиента.
- В «Ручном» режиме привязки приложений учитываются при подключении через системный прокси. Защищённое приложение использует VPN при обращении к домену с методом Zapret.
- Сохраняются IPv6-исключения рабочих сетей. Исправлено определение владельца общего UDP-порта. Повторное сохранение привязки EXE сохраняет активное соединение.
- DNS-запросы для адресов серверов подписки выполняются параллельно с общим тайм-аутом. Сжатый каталог доменов переиспользуется при обновлении PAC. Поиск показывает точное совпадение первым.

## 4.0.3

- В режиме «По сервисам» YouTube и Discord изначально используют VPN, остальные настраиваемые сервисы подключаются напрямую. При обновлении сохраняется ручной выбор VPN, Zapret или прямого маршрута.
- Windows x64: установщик и исполняемые файлы Dropo подписаны самоподписанным сертификатом проекта. Windows может показать предупреждение о неизвестном издателе.

## 4.0.2

- В Windows оба режима направляют в VPN сайты из каталога блокировок. Обычные сайты и их DNS используют прямой маршрут. В режиме «По сервисам» сохраняется выбранный метод для конкретного сервиса.
- ChatGPT, Claude и остальные сервисы с обязательным VPN перечислены в настройках. Редактировать их маршрут или переключать их на Direct при сбое нельзя.
- Исправлено применение старых настроек и отчёт о проверке подключения при недоступности VPN.

## 4.0.1

- Android now shows a full-height green space background with passing meteor showers on tall phones.
- A rightward swipe starting in the left half of the page opens the menu, including on the interactive globe.
- The globe, mascot and connection hint render at higher resolution on dense Android displays.

## 4.0.0

- Managed Free and Turbo now try three Moscow methods, three direct regional methods and a residential XHTTP gateway. The app obtains the gateway address through a signed, encrypted assignment scoped to the installation and plan. See the [reserve design and acceptance results](docs/architecture/RESIDENTIAL_RESERVE.md).
- Windows selective routing handles Telegram Desktop connections to its data centers on their assigned TCP ports. Android applies the Telegram policy to Telegram X as well as the Play and telegram.org clients.
- Preserve confirmed account access during a transient or incomplete refresh and defer changes to the active managed profile while connected.
- Updated the home screen, globe and Droppo transition animations on Android and Windows.

## 3.1.27

- Windows diagnostics now validate the public identity services of EA, Epic Games, Battle.net and Riot alongside the Steam Store check.
- Windows selective routing keeps unrelated launcher traffic on its direct route when a CDN address or transport signature is shared with a selected service. Existing reflected connections retain their exit when policy changes.
- Direct destinations use the current network's DNS on Windows and Android. Selected VPN destinations use Dropo's encrypted resolver. Work-network DNS retains priority.
- See the [3.1.27 tester notes](docs/release/3.1.27-testing.md) for the Windows results, Android coverage and checks to run on a real device.

## 3.1.26

- Rotate the Windows globe in every connection state and brighten its city
  lights when connected. Centre the disconnect button and allow clicking the
  globe to disconnect on Windows.
- Move the Windows version to the Dropo brand header and keep the Free plan
  offer close to the bottom with padding around its button in compact windows.

## 3.1.25

- Use the Android-style Windows connect control and animate mascot takeoff,
  orbit, and landing. Keep both routing modes on the Windows home screen.
- Remove the duplicate routing selector and the legacy RU traffic setting from
  Network & Diagnostics on Windows and Android.
- Reveal the Android routing controls after the connection animation lands,
  including connections that become ready during takeoff.
- Preserve the connect control and animation in the Android native fallback
  if WebView fails to start or its renderer exits.

- Show one entry for Dropo Free and one for Dropo Turbo, with direct XHTTP,
  VLESS TCP/REALITY and Hysteria 2 in Latvia and Finland, respectively.
- Rank managed connection methods by verified HTTPS latency at connection
  start and keep the active route until it fails. More shows the active route
  and allows a manual choice.

## 3.1.23 — 2026-11-23

- Migrate cached configurations to the current managed DNS bootstrap address while preserving their routing and custom resolvers.
- Refresh Windows and Android configurations that predate the current managed VPN ingress layout.

## 3.1.22 — 2026-11-23

- Windows release assets are tied to the specific build run and attempt that passed validation.
- Android builds isolate the toolchain mappings of different working copies.
- Documentation links, Windows packaging and bootstrap checks run in CI.

## 3.1.13 — 2026-11-19

- Android opens service routing from the home screen before connecting and supports live route edits.
- Connection feedback follows verified outbound health. The Android scene shows controls immediately after verification and reduces background rendering.
- Managed Free and Boost Finland TCP connections use the bundled Xray transport on Windows and Android. Cached profiles migrate automatically.

## 3.1.12 — 2026-11-19

- Apply Android routing mode and service policy changes while the VPN service
  is active. Preserve the selected source, including an active reserve, and
  restore the previous configuration if reloading fails.
- Keep all independent Windows VPN sources in the runtime selector, including
  when the cached service probe only recorded the primary source.
- Remove the retired VPN Checker catalog and invalidate configurations that
  still reference it. Keep custom subscriptions and managed Dropo reserves.
- Windows VM testing verified Free failover to the HTTPS relay and LV QUIC
  with HTTPS and UDP DNS. The primary XHTTP and FI REALITY traffic checks
  failed from the test network.

## 3.1.11 — 2026-11-18

- Show Dropo Free and Turbo as one connection each. Use each profile's own
  reserves automatically and keep personal subscriptions independently selectable.
- Check every managed reserve in the Windows source monitor and retain the
  active profile label when either client switches to an internal route.
- Ship the updated Android VPN scene and launcher icon, connection widget,
  clearer account sign-in, system language selection and optional haptics.

## 3.1.10 — 2026-11-18

- Add independent Finnish TCP/REALITY and Latvian Hysteria 2 reserves for
  Dropo Free and Boost, after the primary ingress and existing HTTPS relay.
- Fail over encrypted public DNS from Moscow DoH to Finnish DoH and Latvian
  DoT while preserving local and work-network DNS routing.

## 3.1.5 — 2026-11-07

- Keep Android adaptive direct routing in service mode and fence stale-session
  probe scheduling; full VPN never acquires adaptive direct exceptions.
- Bound managed profile downloads, clean managed credentials on account deletion,
  and prevent stale profiles from crossing account/logout transitions.
- Keep ordinary guest Free available after password sign-in, with separate
  deletion and no shared-account installation binding or hidden privilege grants.
- Enforce the exact Flutter lockfile in CI and release builds; pin nested cache
  actions without weakening the repository SHA requirement.
- Run the Windows package gate before pull-request merge; preserve the existing
  public-signature requirement and pilot channel until publication prerequisites.
- Update privacy/release documentation for individual profiles, own DoH and backups;
  refresh bundled blocked catalogs to 07112026.

## 3.1.4 — 2026-11-06

- Use the official Google Play In-App Review API automatically in the Play build,
  without a preliminary dialog, forced store fallback or repeat launches. Preserve
  the existing three-cycle/24-hour thresholds and one-time flag across updates.
- Add a manual review link in About; open the Google Play app first, with a browser
  fallback when the store is unavailable. Keep the documented listing URL.

## 3.1.3 — 2026-11-06

- Ask Android users for a Google Play review once, after three completed successful
  VPN cycles or one uninterrupted 24-hour session. Failed starts and interrupted
  sessions do not count; background eligibility waits for the foreground home screen.
- Persist the one-time decision before showing the optional dialog, including
  dismissal, Back and unsuccessful store navigation. No account or review SDK is required.

## 3.0.47 — 2026-10-12

- support VLESS XHTTP and the `splithttp` alias on Android with bundled
  in-process Xray, verified TLS and session-scoped transport cleanup;
- retain provider transport options, manual node selection, independent-source
  fallback and both routing modes; Windows traffic handling is unchanged;
- remove the automatic Android cloning suggestion while keeping Dropo Space
  available through Settings > Advanced;
- include Xray's full license and corresponding modified transport source in
  the APK; no first-run executable downloads are introduced.
- fix XHTTP upload byte accounting before buffer ownership transfer and retain
  full client/session race coverage with an isolated synthetic test server.

## 3.0.46 — 2026-10-12

- open Android account approval in Telegram first, using the same issued login
  challenge; fall back to its validated HTTPS link only when no Telegram handler exists;
- bound approval waiting, show actionable timeout and launch errors, and offer
  explicit retry without silently creating a second login request;
- retain the existing Android Preview package, profile build and signing identity
  so the compatible universal ARM APK updates the installed Preview in place;
- preserve both routing modes, saved sources, Direct/private-network precedence,
  the traffic engine and user-confirmed updates; purchases remain disabled.

## 3.0.45 — 2026-10-11

- offer Android the shared first-connection source wizard in both routing modes,
  with explicit Free consent, optional registration and no silent mode changes;
- add guided help for internet, service and update issues; use bounded read-only
  checks that never restore engines, retune strategies or change saved routes;
- preview an allowlisted local support summary before copying, without raw logs,
  subscription addresses, keys, account identifiers or automatic uploads;
- clarify pending, failed and stale HTTP source observations without turning a
  background measurement into a connection-wide error or gaming-ping claim;
- keep Android status and shutdown responsive during manual network checks;
- prevent service edits and duplicate starts while preparing a VPN source;
- refresh bundled blocked catalogs to 11102026 with existing scoped IP guards;
- document a voluntary, manually reported beta without analytics or telemetry.

## 3.0.44 — 2026-10-11

- anchor the optional account control at the bottom-left of the desktop rail
  and mobile footer; show only a safe public profile name outside Account;
- make the connected Earth action transparent, enlarge the planet and keep
  its size stable when switching routing modes or expanding Services;
- use equal-sized routing segments and a stable service summary without
  changing saved policies, sources or the two routing modes;
- replace Android's browser-only APK update link with a user-confirmed native
  download, byte progress, integrity checks and the system package installer;
- keep Preview updates within the existing package and signer, handle the
  per-app installation permission and retain the VPN during download;
- preserve manual update confirmation on both platforms; Android installation
  still requires system approval and does not promise an automatic restart.

## 3.0.43 — 2026-10-09

- replace the clipped, nested update notification with a responsive overlay:
  readable version, explicit update/download action and accessible dismissal;
  preserve the dashboard layout and user-confirmed Windows installation;
- connect both Windows and Android builds to the live HTTPS Telegram account
  service; register without a phone number and keep all purchases disabled;
- protect device sessions with Windows DPAPI and Android Keystore, bind saved
  credentials to their account-service origin and retain sessions on temporary
  server failures without a plaintext storage fallback;
- replace the offered public VPN aggregators with the optional managed Dropo Free
  source, fetched after consent; preserve personal subscriptions and existing
  saved sources without silently deleting user data;
- publish a compatible universal ARM Android Preview with the existing Preview
  package and signing identity; Android installation remains user-confirmed;
- verify account build origins, Android version overrides and offline builds;
  configure the public account origin in the clean Windows packaging workflow
  and require a fresh reproducible Flutter rebuild;
- reserve 3.0.42 for the local test builds; publish 3.0.43 so those clients also
  receive the update through the normal version check.

## 3.0.41 — 2026-10-08

- move service routing to one expandable section on Home, visible only in
  selective mode; keep saved policies and pins when switching to full VPN;
- add service search, Quick/All lists and bundled local icons for every service;
  remove duplicate Services navigation without changing the two routing modes;
- preserve desktop Zapret controls and safe reconnect feedback, and keep Android
  route editing locked during an active VPN session;
- bring Android source management to the shared interface: independent saved
  subscriptions, optional public-source consent, automatic source selection,
  priorities and session-bound truthful health measurements;
- strengthen Android session cancellation, native logging and protection-state
  reporting; retain private/work-network precedence and manual subscription nodes;
- keep Android updates within the installed stable/Preview package family and
  offer universal ARM builds before architecture-specific compatible packages;
- add the Dropo account section with Telegram passwordless authentication,
  recovery, session management and Telegram Stars purchase confirmation;
- keep the account backend in the separate private `DropoVPN-Backend`
  repository and make its endpoint configurable at build time;
- add widget coverage for the login, approval, purchase and entitlement flow;
- do not collect VPN traffic, DNS queries or browsing history as account audit
  data.

## 3.0.40 — 2026-09-29

- pin the VPN-source add action above long lists and expose automatic/manual
  selection as an explicit mode switch;
- make source rows more compact, with selected server, HTTP response and distinct
  connected/selected/disabled states; expose server selection directly in the row;
- move fallback ordering into a separate manual-mode section and keep enable,
  removal and diagnostic details under the labelled More action;
- offer personal subscriptions and the optional public catalog through one add
  flow; empty profiles start with two clear choices, without an unsolicited form;
- retain explicit public-source consent, input validation, failure recovery and
  truthful stale/offline measurements; keep Boost secondary and unavailable;
- preserve the shared star field, both routing modes, independent-source fallback,
  user-selected subscription nodes and user-confirmed application updates;
- cover selection failure, disabled priorities, actual fallback status, cancellation,
  long-list access, Android onboarding and narrow/enlarged-text layouts in UI tests.

## 3.0.39 — 2026-09-28

- put saved VPN sources first, with selected server, active status, real HTTP
  response and explicit source selection; expose automatic/manual selection mode;
- reuse existing session/profile/node-bound measurements without extra probes;
  hide latency for expired, failed, disabled and disconnected sources;
- collapse server selection, priority and removal controls under source settings;
  keep public sources optional and move the upcoming Boost offer below the list;
- remove tinted nested-window panels from embedded pages. Sources and services
  use flat divider-separated rows over the same black star field as the home page;
- preserve readable neutral modal surfaces, reduced-motion behavior and source
  fallback semantics. Improve diagnostics/statistics layout at enlarged text sizes;
- retain both VPN modes, saved subscriptions/routes and user-confirmed updates.

## 3.0.38 — 2026-09-28

- remove visual tooltips while retaining accessible control names; move Dropo
  into the left navigation header and extend the star field throughout the shell;
- remove the home VPN-source card and duplicate settings link; retain source
  management in primary navigation;
- add bounded, session-cancellable lowest-HTTP-latency selection between independent
  Windows VPN sources. Preserve chosen subscription nodes, manual priorities and
  existing multi-source profile order; expose an explicit return to automatic mode.
- keep healthy sessions stable and use the ranked source chain for failure recovery.
  The larger source-page/Boost redesign is deferred.

## 3.0.37 — 2026-09-27

### Visible, verifiable Windows updates

- show a dedicated update overlay across all pages with download percentage and
  bytes, verification, VPN shutdown and installer hand-off stages; failures stay
  visible and do not trigger automatic retries or close the UI;
- show the native installer progress and errors, including progress and failure
  notices for older clients that still request very-silent installation;
- register Flutter DLLs and AOT snapshots with Restart Manager, and reject a
  locked runtime before copying application payload files. This prevents the
  observed partial update with new version metadata and the old interface;
- keep exactly one post-install launcher invocation, preserve user settings,
  and serialize update requests. Download events are rate-limited;
- use Windows command-line quoting for the autostart entry instead of Go string
  escaping, and verify the resolved launcher path after the core starts;
- strengthen the clean-Windows gate to upgrade a running UI and compare every
  installed payload file against the verified portable package after both passes.

## 3.0.36 — 2026-09-27

### Cosmic dashboard and night Earth

- replaced the dark-green background with a near-black star field, slow subtle
  twinkling and an occasional warm sunrise at the lower edge of the home screen;
- added a detailed rotating night Earth with a bundled artistic texture,
  terrain, clouds and warm city lights while connected. The complete globe
  remains green online, gray offline, red on error and amber while connecting;
- city lights fade in on connection and turn off immediately on disconnect or
  error. Status textures are cached once; no network texture downloads are used;
- decorative animations pause when hidden or covered, respect reduced motion
  and the existing preference, now named "Анимации интерфейса";
- added rendering, status-transition, animation and responsive-layout tests.
  VPN modes, routing, source priorities and user-controlled updates are unchanged.

## 3.0.35 — 2026-09-23

### Planet surface color hotfix

- the globe now uses separate precolored geographic textures: green land and
  ocean while connected, neutral gray while disconnected, red on error and
  amber during a connection operation. Surface color no longer depends on a
  color filter applied to a grayscale mesh;
- the base sphere follows the same palette, with lighter shading so the state
  remains visible across the globe. Rotation, reduced motion and fixed-button
  behavior are preserved; all four textures are cached once, not regenerated
  on animation frames or VPN status refreshes;
- added pixel-level texture and rendered-surface regressions, including state
  transitions. VPN routing, subscriptions and user-controlled updates are
  unchanged from 3.0.34.

## 3.0.34 — 2026-09-23

### Windows dashboard and user-controlled updates

- removed the redundant home heading; added a compact monospace VPN response
  indicator with measurement age and an explanation of what it measures;
- response data reuses the existing background HTTP probe, is fenced to the
  current source/node/profile/session and never substitutes a stale or failed
  result for a live latency. This is not ICMP or per-game latency;
- the planet now rotates its geographic surface, with gray idle, green online,
  red error and amber busy states. Decorative repaint is capped at 30 fps;
  hidden/modal/reduced-motion states pause it without resetting the rotation;
- a per-user animation preference persists without restarting or reconfiguring
  the VPN. Existing network settings, modes, source order and routing stay intact;
- the bottom-right metadata version opens a shared About dialog with developer
  attribution, upstream credit, repository, release, issue and license links;
- background update checks only notify. Download and installation require an
  explicit user action and confirmation; the dialog warns about interruption
  of an active VPN connection. Older clients retain their old update policy
  until this version is installed;
- regression coverage includes small windows, 200% text, animation lifecycle,
  source/session freshness, presentation preference persistence, and every
  manual update entry point. Android APK is not part of this Windows release.

## 3.0.33 — 2026-09-23

### Windows interface and first connection

- persistent adaptive navigation for connection, services, VPN sources, settings
  and help; overlays no longer shift page layout and remain accessible;
- DPI-aware client window sizing and per-user normal placement restoration,
  with work-area clamping and compact/large-text layout regression tests;
- the connection button and planet now distinguish idle, connecting, connected
  and failed states without a duplicate large status heading; click cursors and
  accessible state announcements are retained;
- one VPN source page with optional public sources, personal subscriptions,
  editable shared priority and a non-purchasable Boost coming-soon section;
- public sources no longer override saved order. Failover remains between
  independent sources, never an automatic ladder of nodes within a subscription;
- fresh Windows installations default to full VPN and offer an explicit-consent
  public-source onboarding path. Existing, legacy and recovery settings keep
  their routing mode; no public source is enabled without consent;
- disconnected full-VPN preferences can be saved without a source, with cached
  configs invalidated. Start/build still reject a missing source; failed active
  changes restore the previous state rather than falling back to direct traffic;
- malformed direct keys lacking server/port are rejected before persistence.
  Android network parity and actual Boost purchasing remain separate work.

## 3.0.32 — 2026-09-23

### Windows update hotfix

- fixed VPN startup after an installed update when the saved sing-box profile
  still referenced filter files in the previous protected runtime directory;
- startup now detects Dropo-owned local rule-set paths from another runtime and
  rewrites only those references to the current signed bundle before launching
  the selective proxy, without contacting the subscription provider;
- subscriptions, source order, selected nodes, profiles, routing modes and
  per-service Direct/VPN/Zapret policies are preserved during the migration;
- routing behavior is otherwise unchanged from 3.0.31. Android remains outside
  this Windows release.

## 3.0.31 — 2026-09-23

### Full VPN and Windows routing

- repaired `Everything through VPN`: the final Internet route and remote DoH
  now use the selected VPN source, with no hidden Direct candidate in the
  selector or stale selective-mode cache;
- full VPN now refuses to start without a usable VPN source, while local/private
  destinations and work-network WireGuard overlays keep their higher-priority
  routes across every mode;
- route diagnostics separate endpoint reachability from a confirmed effective
  route and no longer present fallback/catalog data as a live route;
- VPN start, stop, reconnect, source, subscription and route changes are
  serialized and transactional; stale background work cannot revive or mutate
  a disconnected session.

### Telegram and Discord

- Windows no longer bundles, starts or opens the legacy `tg-ws-proxy` sidecar;
  Telegram follows the same explicit Direct/VPN service policy as other apps;
- upgrades remove the obsolete sidecar binary and show a non-modal, explicit
  migration action when an older Dropo version may have left a localhost proxy
  saved in Telegram; Dropo never edits Telegram settings automatically;
- Discord strategy selection and media health run in the background, are fenced
  to the active VPN session, and mark voice/video working only after sustained
  bidirectional evidence; explicit Direct/VPN policy remains authoritative.

### Release reliability

- Windows UI now uses the static MSVC runtime, fixing startup error
  `0x0000135` on clean systems without a machine-wide Visual C++ runtime;
- runtime manifest, SBOM and provenance checks reject the removed Telegram
  sidecar and cover the self-contained Windows package;
- WFP kill-switch code remains an inactive architecture prototype: it is not
  installed, does not create filters and is not advertised as active protection;
- Android source changes remain behind a separate Android release gate; no APK
  is included in this Windows release.

## 3.0.30 — 2026-09-21

### Minimal Atlas interface

- compact 700×500 Windows window with an animated globe and a centred connection
  action; Home shows only connection state, source, mode and the service shortcut;
- two primary destinations: Connection and Settings; subscriptions, services,
  app options, advanced tools and help are grouped without removing features;
- click-to-open side navigation, correct Back history, keyboard focus recovery
  and layouts tested at 100/150/200% text scale;
- service policies remain saved while full VPN is active; failed writes restore
  the confirmed value and settings recover after bridge errors;
- Windows no longer offers a misleading Auto service route that the core stores
  as Direct; strategy auto-selection is separate, Android retains its own Auto;
- animation respects reduced motion and pauses behind overlays/inactive views.

### Release checks

- publication now requires both general CI and the Windows package gate to pass
  for the exact commit, with 24 offline readiness fixtures;
- 93 Flutter tests cover navigation, accessibility, route editing and failures;
- routing, packet strategies and VPN sources are unchanged; saved subscriptions
  and policies are retained. Discord Zapret remains experimental;
- Windows packages remain unsigned. Android is not part of this release; live
  network acceptance after updating is separate from automated package checks.

## 3.0.29 — 2026-09-17

### Atlas desktop interface

- forest-green desktop theme with a decorative globe, one connection button,
  horizontal navigation, and a collapsible favourites list;
- modes and per-service dropdowns remain on Home; advanced strategy details,
  profiles, work networks and diagnostics remain available;
- responsive layouts keep the connection action visible in compact windows;
  source priority is distinct from confirmed active-source state;
- rejected route writes restore the last confirmed policy, and full-VPN mode
  clearly marks service policies as saved for selective mode;
- fixed the diagnostics scrollbar; routing and packet-engine logic unchanged.

### Reopen after installed updates

- silent updates directly launch the newly installed app instead of passing
  the executable to Explorer; no Finish-page action is required;
- disabled competing Restart Manager relaunch; the installer owns one launch;
- added installer-contract tests and a clean-Windows smoke check requiring one
  visible UI after the same `--from-update` hand-off used by older clients;
- saved settings and autostart choices are preserved. Portable remains a manual
  archive update; reopening the window does not force a VPN connection.

## 3.0.28 — 2026-09-17

### Interface and navigation

- clear connection states and one source panel distinguishing saved priority
  from the active session; collapsible quick routes remain on Home;
- separate Services and VPN Sources pages, domain/name search, pinned services,
  and a single route editor instead of duplicate settings;
- stale/offline states no longer claim an active route; writes lock conflicting
  navigation and recover controls on failure;
- accessible layouts tested at 100/150/200% text scale; native widget screenshots
  and 67 Flutter regression tests, without starting another VPN core.

### Optional public VPN fallback

- public VPN Checker RU catalog requires opt-in consent and stays after personal
  sources, including when its URL was imported manually;
- exactly one selected node per source; no automatic sweep of sibling nodes;
- manual node selection survives updated labels; cached lists retain their
  original update time and show an offline warning;
- removing the final source no longer restores an obsolete subscription URL;
- public providers are third parties: reachability, privacy and speed are not
  guaranteed. Existing service policies and direct-first traffic rules remain.

Installed Windows 3.0.27 can obtain this release through the existing updater.
Discord Zapret remains experimental; selective VPN is recommended for voice.

## 3.0.27 — 2026-09-03

### VPN compatibility and diagnostics

- added desktop support for VLESS HTTPUpgrade transports and preserved their
  host/path parameters when importing links and subscriptions;
- direct input now accepts a newline-delimited bundle of proxy links and keeps
  every supported node available for explicit selection;
- exposed VPN-source health in the application status instead of reporting a
  configured but unreachable source as healthy;
- kept the active VPN route online while an update is downloaded and verified,
  so users who need Dropo to reach GitHub do not lose the transfer midway.

### Automatic Windows updates

- installed Windows builds automatically download stable updates from this
  repository when update checks are enabled;
- the exact release asset is validated by declared size and GitHub SHA-256
  before the active connection is stopped;
- verified updates run through a silent in-place installer and relaunch Dropo;
- portable Windows and Android builds remain download-notification only and
  never overwrite their own files automatically;
- release CI and the Windows package gate now follow `Dzhamuha-develop`, the
  actual release branch.

### Build reliability

- added explicit offline switches for the pinned blocked-list bundle and cached
  Flutter packages without weakening the normal publication gate;
- updated the inherited Android bridge to gRPC `1.83.1`, which contains the
  upstream fix for HTTP/2 DATA-frame fragmentation memory exhaustion;
- expanded transport, subscription and updater regression coverage.

## 3.0.26 — 2026-08-30

### Stable routing profile

- fresh Windows installations start with YouTube on scoped Zapret, Discord,
  Instagram and ChatGPT on selective VPN, and all unrelated traffic on Direct;
- upgrades preserve every explicit per-service policy already selected by the
  user;
- Discord VPN remains the recommended release route for web, the desktop app,
  voice, video and Go Live;
- Steam, games and unknown/shared-CDN traffic keep the direct-first fail-safe.

### Zapret development

- adapted all 22 Flowseal 1.10.2 strategy profiles to bounded, typed in-process
  packet actions without an external executable, Lua runtime or shell command;
- restored the live-tested General ALT recipe and scoped CONNECT probes;
- added alternative Discord TLS discovery ports `2053`, `2083`, `2087`,
  `2096` and `8443`, guarded by process identity and initial TLS evidence;
- kept YouTube strategy selection available in automatic and manual modes;
- marked Discord Zapret and its automatic selector as experimental because a
  successful web/API probe cannot prove a bidirectional voice/media session;
- never persists a Discord candidate as fully working without sustained live
  media evidence.

### Release engineering and documentation

- documented the recommended per-service profile, experimental-mode contract,
  provider/DPI variability and Discord voice limitations;
- added regression coverage for shared Cloudflare addresses, Steam/game Direct,
  bounded WinDivert filters and preservation of saved user policies;
- Windows installer and portable artifacts are validated by tests, runtime
  manifest/SBOM checks, MOTW simulation and Microsoft Defender scanning.

### Known limitations

- Discord Zapret may open web/API while the desktop app or voice remains
  unavailable; use the selective VPN route for stable Discord operation;
- YouTube Zapret depends on the ISP's current DPI behavior and may require a
  different strategy on another network;
- Windows binaries are unsigned until a publicly trusted Authenticode identity
  is available;
- Android is not included in this Windows release.

## 3.0.26-rc.1 — 2026-08-29

### Added

- per-service policies for Direct, VPN and experimental local bypass;
- primary service routes for YouTube, Discord, Instagram and ChatGPT;
- collapsible service-route controls and support for adding services;
- immediate `Всё через VPN` mode;
- in-process Windows traffic orchestrator with one WinDivert owner;
- service-aware TLS/QUIC/process classification and direct-first fail-safe;
- background strategy selection state and diagnostics;
- external `DROPO_TOOLCHAIN_ROOT` support for developer SDKs.

### Improved

- unselected games, Steam traffic and unrelated sites remain on the direct path;
- application traffic classification, including Discord gateway and media;
- route-aware quick checks for selected VPN services and direct/game guards;
- Discord idle diagnostics without ten-second log spam from control-only TCP
  connections;
- cleanup of stale Dropo processes, proxy state and temporary host mappings;
- reproducible Windows packaging, runtime manifest, SBOM and Defender gate;
- Android transitive security dependencies updated to `grpc 1.82.1` and
  `edwards25519 1.1.1`.

### Known limitations

- the built-in Zapret-style bypass is experimental and is not yet the stable
  connection method for Discord and YouTube;
- the Windows release candidate is unsigned until a publicly trusted
  Authenticode identity is available;
- the Android release workflow still requires a validated Android SDK setup.

## Upstream history

History before this fork is available in the upstream repository:
[Droponevedimka/dropo](https://github.com/Droponevedimka/dropo).
