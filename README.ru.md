<p align="center">
  <img src="docs/assets/banner.svg" alt="keenetic-tg-webproxy — Telegram WEB proxy за KeenDNS" width="100%">
</p>

# keenetic-tg-webproxy

[![CI](https://github.com/IvanIvanerov/keenetic-tg-webproxy/actions/workflows/ci.yml/badge.svg)](https://github.com/IvanIvanerov/keenetic-tg-webproxy/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/IvanIvanerov/keenetic-tg-webproxy?sort=semver)](https://github.com/IvanIvanerov/keenetic-tg-webproxy/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go 1.22+](https://img.shields.io/badge/go-1.22%2B-00ADD8.svg)](go.mod)
[![Node 18+](https://img.shields.io/badge/npx-node%2018%2B-339933.svg)](package.json)

[English](README.md) · **Русский**

Telegram-прокси нового типа (**WEB Proxy**) на домашнем Linux-хосте, чтобы в
качестве прокси в клиенте указывался ваш **домен KeenDNS** на порту 443 — без
изменений на роутере, без проброса портов и без туннеля на клиенте. Работает
даже тогда, когда роутер находится за CGNAT (на «сером» IP-адресе).

```text
Клиент Telegram: WEB Proxy, сервер = proxy.example.com, порт 443
        │  HTTPS-страница моста + WSS-канал (TLS завершается на KeenDNS)
        ▼
KeenDNS / роутер Keenetic
        │  HTTP на <LAN-IP>:8004 (Host заменяется на адрес хоста)
        ▼
tg-webproxy-ingress :8004  (возвращает Host = proxy.example.com)
        ├── HTTP / WebSocket ──► tproxy-server 127.0.0.1:8082
        │                           └── потоки релея ──► tg-ws-proxy-rs 127.0.0.1:18004
        │                                                      └── WSS к дата-центрам Telegram
        └── обычный MTProto (из LAN) ──► tg-ws-proxy-rs 127.0.0.1:18004
```

## Зачем это нужно

KeenDNS в облачном режиме пропускает HTTP/HTTPS и WebSocket, но не пропускает
произвольный TCP и `CONNECT` (отвечает `405`). Обычный MTProto-прокси работает
по TCP, поэтому домен KeenDNS нельзя использовать как сервер классической ссылки
`tg://proxy` из интернета.

В Telegram есть тип **WEB Proxy**: приложение сохраняет обычный MTProto-трафик и
шифрование, но упаковывает его в HTTPS/WebSocket к указанному домену. Этот
репозиторий содержит серверную часть такой схемы для KeenDNS:

- небольшой Go-«привратник» на одном порту: принимает и веб-трафик, и обычный
  MTProto из локальной сети, и исправляет `Host`, который подменяет KeenDNS;
- `tproxy-server` из проекта Telegram Desktop **без изменений**, на закреплённом
  коммите;
- `tg-ws-proxy-rs` закреплённой версии с проверкой SHA-256;
- установщик, службы systemd, работа с секретами, диагностика и документация.

## Почему не на роутере?

Решения «прямо на роутере» существуют и отлично работают: у upstream
`tg-ws-proxy-rs` есть пакеты LuCI для OpenWrt, инструкция для Entware на
Keenetic (OPKG на USB-накопителе или во внутренней памяти) и даже прозрачный
режим, когда мост MTProto→WebSocket запускается прямо на роутере. Именно эти
проекты вдохновили нас.

Но этот репозиторий сознательно выбирает другой компромисс:

| | На роутере (OpenWrt / Entware) | Этот проект |
|---|---|---|
| Прошивка и пакеты роутера | изменяются (OPKG/Entware, init-скрипты, порты) | **штатные**, на роутер ничего не ставится |
| CPU, RAM, накопитель роутера | делятся с прокси и TLS | не используются прокси |
| За CGNAT / «серым» IP | нужен публичный IP или туннель для входящих подключений | **работает**: KeenDNS Cloud — это исходящее подключение, которое инициирует сам роутер |
| TLS-сертификат | настраивается на роутере | завершается на KeenDNS |
| Обновление и откат | связаны с прошивкой роутера и OPKG | обычные службы systemd на Linux-хосте |

Если роутер уже на OpenWrt/Entware и у него есть свободные ресурсы — запуск
`tg-ws-proxy-rs` прямо на нём хороший вариант. Если же хочется оставить роутер
чистым, обойтись без проброса портов с интернета и получить адрес KeenDNS,
работающий за CGNAT, — поставьте стек на небольшой постоянно включённый
Linux-хост и опубликуйте его через KeenDNS.

## Возможности

- **В клиенте — только домен KeenDNS** (порт 443, тип WEB Proxy).
- **Роутер не трогаем** — никаких пробросов, правил NAT и изменений фаервола.
- **Работает за CGNAT** — KeenDNS публикует прокси без публичного IP на роутере.
- **Никаких туннелей на клиенте** — ни VPN-приложения, ни локального `wstunnel`.
- **Один порт в локальной сети** — HTTP/WebSocket для KeenDNS и обычный MTProto
  для LAN-клиентов на порту `8004`.
- **Установка одной командой** — через `npx` или `git clone`: скачивает/собирает
  программы, создаёт секреты, ставит службы, проверяет здоровье и печатает
  готовую ссылку `tg://webproxy`.
- **Безопасная переустановка** — сохраняет секрет, ключ токенов и публичный сайт.
- **Мониторинг в терминале** — `tg-webproxy-tui`: сессии, клиенты, графики
  трафика, события и системная информация; есть `--once` и `--once --json`.
- **Готовый список маршрутов для VPN** — `.bat`-файл с официальными подсетями
  Telegram для Keenetic, чтобы заворачивать трафик Telegram в VPN-подключение.
- **Linux/x86_64, systemd, Go 1.22+** (можно передать готовые бинарники флагами).

## Что нужно

- Linux-хост с systemd и root/sudo (закреплённый релиз `tg-ws-proxy-rs` собран
  под x86_64; для других архитектур есть `--tg-ws-proxy-bin`).
- Go **1.22+**, `git`, `curl`, `tar`, `sha256sum` для сборки из исходников (или
  готовые бинарники через флаги `--*-bin`).
- Node.js **18+** — только если используете запуск через `npx` (самому
  лаунчеру не нужны npm-зависимости, он работает прямо из GitHub).
- Домен KeenDNS, HTTP-прокси которого ведёт на `<LAN-IP>:8004` этого хоста
  (роутер настраивается вручную, установщик его не меняет).
- Telegram Desktop **7.1+** (на момент написания актуальна 7.5.4) или другая
  сборка клиента с поддержкой WEB Proxy.

## Быстрый старт (одна команда)

На Linux-хосте, где будет работать прокси, выполните:

```bash
npx github:IvanIvanerov/keenetic-tg-webproxy --hostname proxy.example.com
```

Всё: лаунчер при необходимости спросит `sudo`, запустит установщик и напечатает
готовую ссылку `tg://webproxy?...`. С Node.js 18+ после публикации пакета в npm
так же работает `npx keenetic-tg-webproxy@latest --hostname proxy.example.com`.

Другие команды `npx`:

```bash
npx github:IvanIvanerov/keenetic-tg-webproxy doctor --remote   # диагностика без изменений
npx github:IvanIvanerov/keenetic-tg-webproxy link              # показать сохранённую ссылку
npx github:IvanIvanerov/keenetic-tg-webproxy uninstall --purge # удалить всё
npx github:IvanIvanerov/keenetic-tg-webproxy help              # все параметры
```

Хотите обычный git-клон (Node.js не нужен)?

```bash
git clone https://github.com/IvanIvanerov/keenetic-tg-webproxy.git
cd keenetic-tg-webproxy
sudo ./scripts/install.sh --hostname proxy.example.com
```

Установщик:

1. создаёт системного пользователя `tgwebproxy` и ставит:
   - `tg-ws-proxy-rs` v2.9.1 (бинарник из релиза, SHA-256 проверяется),
   - `tproxy-server`, собранный из закреплённого коммита upstream,
   - `tg-webproxy-ingress` из этого репозитория;
2. генерирует секрет MTProto, 32-байтовый ключ токенов и конфиги в
   `/etc/keenetic-tg-webproxy/` (при переустановке секрет и ключ сохраняются);
3. кладёт пример публичного сайта в `/var/lib/keenetic-tg-webproxy/site/`;
4. включает и запускает `tg-ws-proxy-rs`, `tproxy-server` и
   `tg-webproxy-ingress`, проверяет health-эндпоинты;
5. печатает готовую ссылку `tg://webproxy?...` и сохраняет её в
   `/etc/keenetic-tg-webproxy/tg-webproxy-link.txt` (права `0600`).

### 1. Направить KeenDNS на хост

В Keenetic / KeenDNS создайте HTTP-прокси для `proxy.example.com` на
`<LAN-IP>:8004` этого хоста в облачном режиме. TLS на порту 443 завершает
KeenDNS; ничего пробрасывать с интернета на роутере не нужно. Порт `8004` должен
быть доступен с роутера по локальной сети и **не** должен смотреть в интернет.

### 2. Добавить прокси в Telegram

Откройте ссылку, которую напечатал установщик (она же лежит в
`/etc/keenetic-tg-webproxy/tg-webproxy-link.txt`), или добавьте вручную:
Настройки → Продвинутые → Тип подключения → Прокси → Добавить прокси →
**WEB Proxy**:

```text
Сервер:  proxy.example.com
Секрет:  dd<32 шестнадцатеричных символа>
Порт:    443 (для WEB Proxy фиксирован)
```

Готово. В локальной сети продолжает работать и обычная ссылка
`tg://proxy?server=<LAN-IP>&port=8004&secret=dd<32 hex>`.

### 3. Необязательно: завернуть трафик Telegram в VPN на роутере

Если на Keenetic уже поднято VPN-подключение и вы хотите, чтобы **весь** трафик
Telegram из локальной сети (включая исходящие WebSocket-соединения хоста с
прокси к дата-центрам Telegram) шёл через этот туннель, импортируйте готовый
список маршрутов в веб-интерфейс роутера. Это не зависит от установки прокси и
совместимо с любым доменом KeenDNS:

- Готовый `.bat` для загрузки через GUI Keenetic (**Правила сети →
  Маршрутизация → Статические маршруты → Загрузить**, выбрать VPN-интерфейс):
  [`examples/keenetic-telegram-routes.bat`](examples/keenetic-telegram-routes.bat)
- IPv6-префиксы и примеры для CLI:
  [`examples/keenetic-telegram-routes-ipv6.txt`](examples/keenetic-telegram-routes-ipv6.txt)
- Подробная инструкция, проверка и предупреждения:
  [docs/KEENETIC_ROUTING.md](docs/KEENETIC_ROUTING.md)

Список подсетей взят из официального источника Telegram
<https://core.telegram.org/resources/cidr.txt>. Маршруты на роутере дополняют
KeenDNS-прокси: KeenDNS отвечает за путь «клиент → прокси» через своё облако, а
VPN — за путь «хост с прокси → дата-центры Telegram».

## Мониторинг в терминале (TUI)

<p align="center">
  <img src="docs/assets/tui.svg" alt="Дашборд tg-webproxy-tui: сервисы, сессии, трафик и тренды" width="100%">
</p>

Установщик ставит `tg-webproxy-tui` — терминальный дашборд без внешних
зависимостей:

```bash
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui          # интерактивно (root не нужен)
npx github:IvanIvanerov/keenetic-tg-webproxy tui       # то же через npx-лаунчер
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once   # текстовый снимок
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once --json
```

- **Overview** — здоровье служб, живые счётчики релея и ingress, скорости и
  объёмы трафика, ошибки, графики трендов за 2 минуты.
- **Sessions** — активные и недавно закрытые WebSocket-сессии: псевдонимный
  отпечаток ID, IP клиента, возраст, простой, байты туда/обратно, User-Agent.
- **Clients** — активность в разрезе адреса и User-Agent (KeenDNS скрывает
  внешние IP, поэтому интернет-клиенты обычно видны как адрес роутера).
- **Traffic** — спарклайны скорости релея/ingress, частоты HTTP-запросов и
  числа сессий, плюс накопительные счётчики.
- **Events** — очищенный журнал: выдача сессии, открытие/закрытие WebSocket,
  ошибки прокси и backend-диала (без путей, query-строк и токенов).
- **System** — load average, память, uptime, настройки ingress, метрики релея
  и настроенные лимиты.

Клавиши: `1–6` или `Tab`/`←`/`→` — вкладки · `↑`/`↓` — выбор или прокрутка ·
`PgUp`/`PgDn` — на десять строк · `p` — пауза · `r` — обновить · `q` — выход.
TUI читает loopback-эндпоинты (`127.0.0.1:8084/stats`, `127.0.0.1:8083/metrics`),
не требует root и принимает другие адреса через `--ingress` / `--tproxy`.
Ingress также отдаёт `/stats` (JSON, схема 1) и `/metrics` (Prometheus) на
loopback admin-порту. Подробнее: [docs/TUI.md](docs/TUI.md).

## Проверка

```bash
# Встроенная диагностика (службы, health, /stats, /metrics, локальный сайт)
sudo ./scripts/doctor.sh

# Публичный сайт через KeenDNS
curl -fsS -o /dev/null -w '%{http_code}\n' https://proxy.example.com/

# Сквозная проверка WEB Proxy: мост -> сессия -> WebSocket -> MTProto resPQ
read -rsp 'Секрет прокси (dd...): ' PROXY_SECRET; echo
printf '%s\n' "$PROXY_SECRET" | \
  python3 tools/webproxy_probe.py proxy.example.com - 1 2 3 4 5 -1 -2 -3 -4 -5
```

Проверочным скриптам нужен Python 3 с пакетом `cryptography` (в Debian/Ubuntu —
`python3-cryptography`). Если указать `-` вместо секрета, он читается из stdin и
не попадает в список процессов. Тестовый DC `203` на стороне Telegram иногда
недоступен; значимые проверки — DC 1–5 и media `-1..-5`.

## Совместимость клиентов

| Клиент | Поддержка |
|---|---|
| Telegram Desktop 7.1+ | тип WEB Proxy и ссылки `tg://webproxy` (проверено). |
| Telegram Android / iOS | экспериментально у Telegram; поддержка зависит от сборки. |
| Старый Desktop / Telegram Web | не поддерживается без WEB Proxy. |
| Классический `tg://proxy` с доменом KeenDNS из интернета | не поддерживается: KeenDNS не пропускает raw TCP и `CONNECT`. |

Подробнее: [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md).

## Что где лежит

| Путь | Назначение |
|---|---|
| `/opt/keenetic-tg-webproxy/bin/tg-ws-proxy` | MTProto → WebSocket (`tg-ws-proxy-rs`) |
| `/opt/keenetic-tg-webproxy/bin/tproxy-server` | релей WEB Proxy из upstream |
| `/opt/keenetic-tg-webproxy/bin/tg-webproxy-ingress` | привратник HTTP/WS + raw MTProto |
| `/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui` | терминальный дашборд мониторинга |
| `/etc/keenetic-tg-webproxy/config.json` | настройки релея (домен, лимиты, таймауты) |
| `/etc/keenetic-tg-webproxy/profiles.json` | профиль релея (`dd` + секрет, backend, carrier) |
| `/etc/keenetic-tg-webproxy/token.key` | 32-байтовый ключ подписи токенов (`0600`) |
| `/etc/keenetic-tg-webproxy/*.env` | переменные окружения для служб |
| `/etc/keenetic-tg-webproxy/tg-webproxy-link.txt` | готовая ссылка для клиента (`0600`) |
| `/var/lib/keenetic-tg-webproxy/site/` | публичный статический сайт (сохраняется при обновлении) |

Порты на хосте: ingress `0.0.0.0:8004`, tproxy-server `127.0.0.1:8082`
(admin `127.0.0.1:8083`), tg-ws-proxy-rs `127.0.0.1:18004`, admin ingress
`127.0.0.1:8084`.

## Обновление, смена секрета, удаление

```bash
# Обновить программы и конфиги; секрет, ключ токенов и сайт сохраняются
sudo ./scripts/install.sh --hostname proxy.example.com

# Сменить секрет и получить новую ссылку
sudo ./scripts/install.sh --hostname proxy.example.com \
  --secret "$(openssl rand -hex 16)"

sudo ./scripts/uninstall.sh          # сайт в /var/lib/... остаётся
sudo ./scripts/uninstall.sh --purge  # удалить и сайт
```

## Документация

- [Архитектура](docs/ARCHITECTURE.md)
- [Эксплуатация](docs/OPERATIONS.md)
- [Мониторинг в терминале (TUI)](docs/TUI.md) — вкладки, клавиши, источники
  данных, JSON-снимок, приватность и удалённый доступ
- [Маршруты Telegram в VPN на Keenetic](docs/KEENETIC_ROUTING.md) — `.bat` для
  импорта, IPv6 и предупреждения
- [Если что-то не работает](docs/TROUBLESHOOTING.md)
- [Частые вопросы](docs/FAQ.md)
- [Безопасность](docs/SECURITY.md) и [политика безопасности](SECURITY.md)
- [Совместимость](docs/COMPATIBILITY.md)
- [Сторонние компоненты](THIRD_PARTY_NOTICES.md) и [изменения](CHANGELOG.md)

## Безопасность

- Ссылка `tg-webproxy-link.txt` и напечатанный секрет дают доступ к релею —
  храните их приватно. Смена секрета: флаг `--secret`.
- KeenDNS не передаёт настоящий IP клиента. В `tproxy-server` стоит
  `max_sessions_per_ip: 0`, а ingress перезаписывает `X-Forwarded-For` адресом
  прямого пира (роутера), иначе лимиты по IP резали бы всех сразу.
- TLS заканчивается на KeenDNS; участок «роутер → хост» идёт по локальной сети
  обычным HTTP/WS. Не открывайте порт `8004` в интернет.
- `examples/site` — только заглушка; замените её своим сайтом, чтобы не иметь
  общей сигнатуры для проверяющих.
- `tproxy-server` — proof-of-concept, закреплён на проверенном коммите. На этом
  коммите у upstream не было файла лицензии; репозиторий не распространяет его
  исходники или бинарники, а собирает локально из upstream. Проверьте условия
  лицензии upstream перед распространением или коммерческим использованием.
- Loopback admin-эндпоинты (`/stats`, `/metrics` у ingress; `/metrics` у
  tproxy-server) отдают операционные данные: IP клиентов, User-Agent и
  хешированные отпечатки WebSocket-сессий — без токенов и путей запросов.
  Держите их только на loopback, а вывод `tg-webproxy-tui --once --json`
  считайте приватными операционными данными.

## Участие

Issues и pull requests приветствуются. См. [CONTRIBUTING.md](CONTRIBUTING.md) и
[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Перед PR запускайте `make ci`.

## Что где в репозитории

```text
bin/tg-webproxy.js         npx-лаунчер (install / doctor / link / uninstall)
package.json               метаданные npm-пакета для npx
cmd/tg-webproxy-ingress/   точка входа Go-ingress
internal/ingress/          реализация ingress, сбор статистики и тесты
cmd/tg-webproxy-tui/       точка входа терминального дашборда
internal/tui/              модель, отрисовка, работа с терминалом, тесты
internal/monitor/          схема снимка, парсер метрик релея, форматирование
deploy/                    systemd-юниты и шаблоны конфигов
scripts/                   install.sh, uninstall.sh, doctor.sh
tools/                     webproxy_probe.py, mtproto_probe.py
examples/site/             нейтральная заглушка публичного сайта (замените!)
examples/keenetic-*.bat    подсети Telegram для VPN-маршрутов на Keenetic
docs/                      архитектура, эксплуатация, безопасность, FAQ, совместимость
```

## Лицензия

MIT — см. [LICENSE](LICENSE).
