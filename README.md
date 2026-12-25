<p align="center">
  <img src="docs/assets/banner.svg" alt="keenetic-tg-webproxy — Telegram WEB proxy behind KeenDNS" width="100%">
</p>

# keenetic-tg-webproxy

[![CI](https://github.com/IvanIvanerov/keenetic-tg-webproxy/actions/workflows/ci.yml/badge.svg)](https://github.com/IvanIvanerov/keenetic-tg-webproxy/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/IvanIvanerov/keenetic-tg-webproxy?sort=semver)](https://github.com/IvanIvanerov/keenetic-tg-webproxy/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go 1.22+](https://img.shields.io/badge/go-1.22%2B-00ADD8.svg)](go.mod)
[![Node 18+](https://img.shields.io/badge/npx-node%2018%2B-339933.svg)](package.json)

**English** · [Русский](README.ru.md)

Run a Telegram **WEB proxy** on a home Linux host so that clients use your
**KeenDNS domain** as the proxy server on port 443 — with no router changes, no
inbound port forwarding, and no tunnel app on the client. Works even when your
router is behind CGNAT (a private "grey" IP address).

```text
Telegram client: WEB Proxy, server = proxy.example.com, port 443
        │  HTTPS bridge + WSS carrier (TLS terminated by KeenDNS)
        ▼
KeenDNS cloud / Keenetic router
        │  HTTP to <LAN-IP>:8004 (Host is rewritten to the upstream address)
        ▼
tg-webproxy-ingress :8004  (rewrites Host back to proxy.example.com)
        ├── HTTP / WebSocket ──► tproxy-server 127.0.0.1:8082
        │                           └── relay streams ──► tg-ws-proxy-rs 127.0.0.1:18004
        │                                                      └── WSS to Telegram DC
        └── raw MTProto (LAN) ──► tg-ws-proxy-rs 127.0.0.1:18004
```

## Why this exists

KeenDNS in cloud mode forwards HTTP/HTTPS requests and WebSocket upgrades, but
not raw TCP and not HTTP `CONNECT` (`405`). A classic MTProto proxy speaks raw
TCP, so a KeenDNS domain cannot be used as a `tg://proxy` server from the
internet.

Telegram's **WEB proxy** type solves that on the protocol level: the client keeps
normal MTProto framing and encryption, but carries it over HTTPS/WebSocket to the
configured hostname. This repository packages the server side of that setup for
KeenDNS:

- a small, tested Go ingress that handles both web and raw LAN traffic on one port
  and fixes the `Host` header that KeenDNS rewrites;
- upstream `tproxy-server` used **unmodified** at a pinned commit;
- pinned `tg-ws-proxy-rs` release with SHA-256 verification;
- installer, hardened systemd units, secrets management, diagnostics, and docs.

## Why not run it on the router?

Router-side setups exist and work well: upstream `tg-ws-proxy-rs` ships OpenWrt
LuCI packages, an Entware guide for Keenetic (OPKG on a USB drive or internal
storage), and even a transparent mode that runs the MTProto→WebSocket bridge
directly on the router. Those projects inspired this one.

This repository deliberately takes a different trade-off:

| | Router-side (OpenWrt / Entware) | This project |
|---|---|---|
| Router firmware and packages | modified (OPKG/Entware, init scripts, ports) | **stock**, nothing installed on the router |
| Router CPU, RAM, storage | shared with the proxy and TLS work | not used by the proxy |
| Behind CGNAT / grey IP | needs a public IP or a tunnel for inbound access | **works**: KeenDNS cloud is an outbound connection initiated by the router |
| TLS certificate | managed on the router | terminated by KeenDNS |
| Updates and rollback | tied to router firmware and OPKG | normal systemd services on a Linux host |

If your router already runs Entware/OpenWrt and has spare resources, running
`tg-ws-proxy-rs` there is a great option. If you want to keep the router clean,
avoid inbound port forwarding and still have a KeenDNS address that works behind
CGNAT, put the stack on a small always-on Linux host and publish it through
KeenDNS.

## Features

- **One domain in the client** — the KeenDNS hostname, port 443, WEB Proxy type.
- **Router untouched** — no port forwarding, firewall changes, or NAT rules.
- **Works behind CGNAT** — KeenDNS cloud publishes the proxy without a public
  IP address on the router.
- **No client tunnel** — no VPN app, no local `wstunnel`, no extra apps.
- **One LAN port** — HTTP/WebSocket for KeenDNS and raw MTProto for LAN clients
  share port `8004`.
- **Install in one command** — `npx` launcher or `git clone`: builds/downloads
  binaries, generates secrets, installs services, runs health checks, and prints
  a ready `tg://webproxy` link.
- **Safe reinstall** — keeps the existing secret, token key, and public site.
- **Monitoring dashboard** — `tg-webproxy-tui`: sessions, clients, traffic
  charts, sanitized events, and system tabs; also `--once` / `--once --json`.
- **Ready VPN routing list** — a Keenetic `.bat` file with Telegram's official
  CIDR subnets for routing Telegram traffic into a VPN connection.
- **Linux/x86_64, systemd, Go 1.22+** (prebuilt binaries supported via flags).

## Requirements

- A Linux host with systemd and root/sudo (the pinned `tg-ws-proxy-rs` release
  asset targets x86_64; other architectures can use `--tg-ws-proxy-bin`).
- Go **1.22+**, `git`, `curl`, `tar`, `sha256sum` for source builds (or pass
  prebuilt binaries with `--*-bin` flags).
- Node.js **18+** only if you use the `npx` launcher (the launcher itself needs
  no npm dependencies and works straight from GitHub).
- A KeenDNS domain whose HTTP proxy points to `<LAN-IP>:8004` on this host
  (the router configuration stays manual; the installer does not touch it).
- Telegram Desktop **7.1+** (current at the time of writing: 7.5.4) or another
  client build with the WEB proxy type.

## Quick start (one command)

On the Linux host that will run the proxy, run:

```bash
npx github:IvanIvanerov/keenetic-tg-webproxy --hostname proxy.example.com
```

That's it: the launcher asks for `sudo` if needed, runs the installer, and
prints a ready `tg://webproxy?...` link. With Node.js 18+ the same works as
`npx keenetic-tg-webproxy@latest --hostname proxy.example.com` once the package
is published to npm.

More `npx` commands:

```bash
npx github:IvanIvanerov/keenetic-tg-webproxy doctor --remote   # read-only health check
npx github:IvanIvanerov/keenetic-tg-webproxy link              # print the saved link
npx github:IvanIvanerov/keenetic-tg-webproxy uninstall --purge # remove everything
npx github:IvanIvanerov/keenetic-tg-webproxy help              # all options
```

Prefer a regular checkout (no Node.js needed)?

```bash
git clone https://github.com/IvanIvanerov/keenetic-tg-webproxy.git
cd keenetic-tg-webproxy
sudo ./scripts/install.sh --hostname proxy.example.com
```

The installer:

1. creates the `tgwebproxy` system user and installs:
   - `tg-ws-proxy-rs` v2.9.1 release binary (SHA-256 verified),
   - `tproxy-server` built from the pinned upstream commit,
   - `tg-webproxy-ingress` built from this repository;
2. generates the MTProto secret, the 32-byte token key, and config files under
   `/etc/keenetic-tg-webproxy/` (reusing the secret and token key on reinstall);
3. installs the example public site into `/var/lib/keenetic-tg-webproxy/site/`;
4. enables and starts `tg-ws-proxy-rs`, `tproxy-server`, and
   `tg-webproxy-ingress`, then checks health endpoints;
5. prints the ready `tg://webproxy?...` link and saves it to
   `/etc/keenetic-tg-webproxy/tg-webproxy-link.txt` (mode `0600`).

### 1. Point KeenDNS to the host

In Keenetic / KeenDNS, create an HTTP proxy for `proxy.example.com` pointing to
`<LAN-IP>:8004` on this host in cloud mode. TLS on port 443 is terminated by
KeenDNS; nothing on the router needs to be forwarded from the internet. Port
`8004` should be reachable from the router over LAN and **not** exposed publicly.

### 2. Add the proxy in Telegram

Open the link printed by the installer (also stored in
`/etc/keenetic-tg-webproxy/tg-webproxy-link.txt`), or add it manually: Settings →
Advanced → Connection type → Proxy → Add proxy → **WEB Proxy**:

```text
Server: proxy.example.com
Secret: dd<32 hex characters>
Port:   443 (fixed for WEB proxy)
```

That's it. On the LAN, the classic direct MTProto link keeps working too:
`tg://proxy?server=<LAN-IP>&port=8004&secret=dd<32 hex>`.

### 3. Optional: route Telegram traffic through a VPN on the router

If your Keenetic router has a VPN client connection and you want **all**
Telegram traffic from your LAN (including the proxy host's outbound WebSocket
connections to Telegram DCs) to go through that tunnel, import the bundled
routes into the router GUI. This is independent of the proxy installation and
works with any KeenDNS setup:

- Ready-to-upload batch file for the Keenetic web UI (**Network rules →
  Routing → Static routes → Upload**, choose the VPN interface):
  [`examples/keenetic-telegram-routes.bat`](examples/keenetic-telegram-routes.bat)
- IPv6 prefixes and CLI examples:
  [`examples/keenetic-telegram-routes-ipv6.txt`](examples/keenetic-telegram-routes-ipv6.txt)
- Full instructions, verification, and caveats:
  [docs/KEENETIC_ROUTING.md](docs/KEENETIC_ROUTING.md)

The subnet list is taken from Telegram's official
<https://core.telegram.org/resources/cidr.txt>. Routing these CIDRs through the
VPN on the router complements the KeenDNS proxy: KeenDNS keeps handling the
client → proxy path via its cloud, while the VPN carries the host → Telegram
path.

## Monitoring dashboard (TUI)

<p align="center">
  <img src="docs/assets/tui.svg" alt="tg-webproxy-tui dashboard with services, sessions, traffic and trends" width="100%">
</p>

The installer deploys `tg-webproxy-tui`, a dependency-free terminal dashboard:

```bash
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui          # interactive (no root needed)
npx github:IvanIvanerov/keenetic-tg-webproxy tui       # same via the npx launcher
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once   # plain-text snapshot
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once --json
```

- **Overview** — service health, live relay and ingress counters, traffic
  rates/totals, errors, and 2-minute trend charts.
- **Sessions** — active and recently closed WebSocket relay sessions:
  pseudonymous ID fingerprint, client IP, age, idle time, bytes up/down,
  User-Agent.
- **Clients** — activity grouped by remote address and User-Agent (KeenDNS
  masks external IPs, so internet clients usually appear as the router
  address).
- **Traffic** — rolling sparklines for relay/ingress throughput, HTTP request
  rate and session counts, plus cumulative counters.
- **Events** — sanitized log of session issue, WebSocket open/close, proxy
  errors and backend dial errors (no paths, queries, or tokens).
- **System** — host load, memory, uptime, ingress config, relay metrics and
  configured limits.

Keys: `1-6` or `Tab`/`←`/`→` switch tabs · `↑`/`↓` select or scroll ·
`PgUp`/`PgDn` move by ten · `p` pause · `r` refresh · `q` quit. The TUI reads
loopback admin endpoints (`127.0.0.1:8084/stats`, `127.0.0.1:8083/metrics`),
needs no root, and accepts custom admin URLs with `--ingress` / `--tproxy`.
The ingress also exposes `/stats` (JSON schema 1) and `/metrics` (Prometheus)
on its loopback admin listener. See [docs/TUI.md](docs/TUI.md).

## Verify

```bash
# Use the built-in diagnostics (services, health, /stats, /metrics, local site)
sudo ./scripts/doctor.sh

# Public site through KeenDNS
curl -fsS -o /dev/null -w '%{http_code}\n' https://proxy.example.com/

# End-to-end WEB proxy probe: bridge -> session -> WebSocket -> MTProto resPQ
read -rsp 'Proxy secret (dd...): ' PROXY_SECRET; echo
printf '%s\n' "$PROXY_SECRET" | \
  python3 tools/webproxy_probe.py proxy.example.com - 1 2 3 4 5 -1 -2 -3 -4 -5

# Direct MTProto through the backend (loopback check)
sudo sh -c 'set -a; . /etc/keenetic-tg-webproxy/tg-ws-proxy-rs.env; set +a;
  printf "%s\n" "$TG_SECRET" | python3 tools/mtproto_probe.py 127.0.0.1 18004 - 2'
```

The probes need Python 3 with the `cryptography` package (for example
`python3-cryptography` on Debian/Ubuntu). Passing `-` as the secret reads one line
from stdin so it does not appear in the process list. Test DC `203` is a test
endpoint and may be slow on Telegram's side; DCs 1–5 and media `-1..-5` are the
meaningful check.

## Client compatibility

| Client | Support |
|---|---|
| Telegram Desktop 7.1+ | WEB Proxy type and `tg://webproxy` links (tested). |
| Telegram Android / iOS | Experimental upstream; try the link, support varies by build. |
| Older desktop / Telegram Web | Not supported without WEB proxy support. |
| Classic `tg://proxy` with the KeenDNS domain from the internet | Not supported (KeenDNS does not pass raw TCP or `CONNECT`). |

See [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md) for details.

## Installed layout

| Path | Purpose |
|---|---|
| `/opt/keenetic-tg-webproxy/bin/tg-ws-proxy` | MTProto → WebSocket bridge (`tg-ws-proxy-rs`) |
| `/opt/keenetic-tg-webproxy/bin/tproxy-server` | upstream Telegram WEB proxy relay |
| `/opt/keenetic-tg-webproxy/bin/tg-webproxy-ingress` | HTTP/WS + raw MTProto ingress |
| `/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui` | terminal monitoring dashboard |
| `/etc/keenetic-tg-webproxy/config.json` | relay config (public hostname, limits, timeouts) |
| `/etc/keenetic-tg-webproxy/profiles.json` | relay profile (`dd` + secret, backend, carrier) |
| `/etc/keenetic-tg-webproxy/token.key` | 32-byte token signing key (mode `0600`) |
| `/etc/keenetic-tg-webproxy/*.env` | ingress and backend environment files |
| `/etc/keenetic-tg-webproxy/tg-webproxy-link.txt` | generated client link (mode `0600`) |
| `/var/lib/keenetic-tg-webproxy/site/` | public static site (preserved on reinstall) |

Ports on the host: ingress `0.0.0.0:8004`, tproxy-server `127.0.0.1:8082`
(admin `127.0.0.1:8083`), tg-ws-proxy-rs `127.0.0.1:18004`, ingress admin
`127.0.0.1:8084`.

## Upgrade, rotate, uninstall

```bash
# Upgrade binaries/config; keeps secret, token key, and public site
sudo ./scripts/install.sh --hostname proxy.example.com

# Rotate the client secret and get a new link
sudo ./scripts/install.sh --hostname proxy.example.com \
  --secret "$(openssl rand -hex 16)"

sudo ./scripts/uninstall.sh          # keeps /var/lib/keenetic-tg-webproxy/site
sudo ./scripts/uninstall.sh --purge  # removes the site too
```

## Documentation

- [Architecture](docs/ARCHITECTURE.md) — components, ports, protocol flow, design
  decisions.
- [Operations](docs/OPERATIONS.md) — install options, KeenDNS, verification, secret
  rotation, updates, backup.
- [Monitoring TUI](docs/TUI.md) — tabs, keys, data sources, JSON snapshot,
  what "sessions" and "clients" mean, privacy and remote access.
- [Keenetic routing](docs/KEENETIC_ROUTING.md) — import Telegram CIDR routes
  into a VPN connection on the Keenetic router (`.bat` file, IPv6, caveats).
- [Troubleshooting](docs/TROUBLESHOOTING.md) — symptom → check → fix.
- [FAQ](docs/FAQ.md) — common questions about KeenDNS, clients, ports, security.
- [Security](docs/SECURITY.md) and [security policy](SECURITY.md).
- [Compatibility](docs/COMPATIBILITY.md) — clients, KeenDNS, pinned versions.
- [Third-party notices](THIRD_PARTY_NOTICES.md) and [changelog](CHANGELOG.md).

## Security notes

- `tg-webproxy-link.txt` and the printed secret grant access to the relay; keep
  them private. Rotate with `--secret` and restart the services.
- KeenDNS does not pass the real client IP. `tproxy-server` uses
  `max_sessions_per_ip: 0`; the ingress overwrites `X-Forwarded-For` with the
  direct peer (the router), so per-IP limits would throttle everyone.
- TLS ends at KeenDNS; the router-to-host hop is plain HTTP/WS on the LAN. Do not
  expose port `8004` to the internet or untrusted networks.
- The bundled `examples/site` is only a placeholder — replace it with your own
  website to avoid a shared probing signature.
- `tproxy-server` is a proof-of-concept pinned to a tested commit. It had no
  license file upstream at the pinned commit; this repository does not
  redistribute its source or binaries and builds it locally from upstream. Review
  upstream licensing before redistribution or commercial use.
- The loopback admin endpoints (`/stats`, `/metrics` on ingress; `/metrics` on
  tproxy-server) expose operational data such as client IPs, User-Agents and
  hashed WebSocket session fingerprints — never tokens or request paths. Keep
  them loopback-only and treat `tg-webproxy-tui --once --json` output as private
  operational data.

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) and
[CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md). Run `make ci` before opening a PR.

## Repository layout

```text
bin/tg-webproxy.js         npx launcher (install / doctor / link / uninstall)
package.json               npm package metadata for npx
cmd/tg-webproxy-ingress/   Go ingress entry point
internal/ingress/          ingress implementation, stats collector, and tests
cmd/tg-webproxy-tui/       terminal monitoring dashboard entry point
internal/tui/              dashboard model, renderer, terminal handling, tests
internal/monitor/          snapshot schema, relay metrics parser, formatting
deploy/                    systemd units and config templates
scripts/                   install.sh, uninstall.sh, doctor.sh
tools/                     webproxy_probe.py, mtproto_probe.py
examples/site/             neutral placeholder public site (replace it!)
examples/keenetic-*.bat    Telegram CIDR routes for Keenetic VPN routing
docs/                      architecture, operations, security, FAQ, compatibility
```

## Third-party components

- [telegramdesktop/tproxy-server](https://github.com/telegramdesktop/tproxy-server)
  — upstream relay, built from a pinned commit; not redistributed here.
- [valnesfjord/tg-ws-proxy-rs](https://github.com/valnesfjord/tg-ws-proxy-rs)
  v2.9.1 — MIT license; release tarball downloaded with SHA-256 verification.
- [Keenetic KeenDNS](https://support.keenetic.com/) — external service, not part
  of this repository.

See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

MIT — see [LICENSE](LICENSE).
