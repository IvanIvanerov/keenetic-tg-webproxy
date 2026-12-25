# Compatibility

## Clients

| Client | Support |
|---|---|
| Telegram Desktop 7.1+ (Linux/Windows/macOS) | WEB proxy type and `tg://webproxy` links. Current version at the time of writing is 7.5.4. This is the tested client type. |
| Telegram Android | Experimental / gradually rolled out upstream. Try opening the `tg://webproxy` link; if the installed build has no WEB Proxy type, the link will not configure a proxy. |
| Telegram iOS | Experimental upstream; same caveat as Android. |
| Telegram Web / older desktop builds | Not supported unless the build implements the WEB proxy bridge. |

Client settings:

```text
Type:   WEB Proxy
Server: proxy.example.com        (the KeenDNS hostname, lowercase ASCII / IDNA A-label)
Secret: dd<32 hex characters>
Port:   443                      (fixed for WEB proxy; no separate port setting is used)
Link:   tg://webproxy?server=proxy.example.com&secret=dd<32 hex>
```

Notes:

- The secret includes the `dd` prefix derived from the MTProto secret; Telegram
  Desktop accepts it directly in `tg://webproxy` and in the manual WEB Proxy form.
- The hostname must be the ASCII/IDNA form (for example `xn--...` for
  internationalized domains) and must match the KeenDNS name exactly; the bridge
  capability is derived from the hostname string.
- WEB proxy always talks to port 443 on the public hostname. KeenDNS terminates
  TLS there and forwards to port 8004 on the host.
- Classic MTProto proxy entries (`tg://proxy?...`) using the KeenDNS domain from
  the internet are **not** supported: KeenDNS cloud mode does not forward raw TCP
  or `CONNECT`. On the LAN, a classic link to the host IP and port 8004 still
  works because the ingress passes raw TCP through to `tg-ws-proxy-rs`.

## KeenDNS / Keenetic

- KeenDNS cloud mode proxies HTTP/HTTPS requests and WebSocket upgrades. It does
  not pass arbitrary raw TCP and rejects `CONNECT` (`405`).
- KeenDNS rewrites `Host` to the upstream address and does not send
  `X-Forwarded-For`; the ingress accounts for both behaviours.
- The domain's HTTP proxy must target the host's LAN address and ingress port
  (default `8004`). TLS certificates and port 443 are handled by KeenDNS; no
  certificate setup is needed on the host.
- Raw TCP to Telegram DCs is only needed outbound from `tg-ws-proxy-rs` to
  Telegram WebSocket endpoints (`kws*.web.telegram.org` IPs listed in the systemd
  unit). It does not require inbound port forwarding.
- KeenDNS cloud publishing works when the router is behind CGNAT / has a grey IP
  address, because the router initiates the connection to KeenDNS.
- Optional: Telegram CIDR routes for an existing VPN connection on the router
  are provided in `examples/keenetic-telegram-routes.bat` for KeeneticOS
  (classic `route ADD ... MASK ... 0.0.0.0` batch syntax exported/imported via
  **Network rules → Routing → Static routes**). IPv6 prefixes are in
  `examples/keenetic-telegram-routes-ipv6.txt`; see
  [KEENETIC_ROUTING.md](KEENETIC_ROUTING.md).

## Server host

- Linux with systemd; installer paths and units assume x86_64 for the pinned
  `tg-ws-proxy-rs` tarball. On other architectures pass prebuilt binaries.
- Build prerequisites (when not using prebuilt binaries): Go 1.22+, git, curl,
  tar, sha256sum, make-free build using `go build`.
- Ports used: ingress `<listen>` default `0.0.0.0:8004`; `tproxy-server`
  `127.0.0.1:8082`; `tproxy-server` admin `127.0.0.1:8083`; ingress admin
  `127.0.0.1:8084`; `tg-ws-proxy-rs` `127.0.0.1:18004` (configurable via
  installer options).
- Python probes require Python 3 and `cryptography`.
- `tg-webproxy-tui` targets Linux and ANSI-compatible terminals (xterm, kitty,
  alacritty, tmux, ssh, Windows Terminal via SSH, etc.); minimum size 58×14,
  recommended 80×24 or larger. Interactive mode requires a TTY and Linux;
  `--once` / `--once --json` work without a TTY. The `/stats` JSON schema is
  version 1.

## Pinned upstream versions

| Component | Version / commit | Notes |
|---|---|---|
| `tg-ws-proxy-rs` | v2.9.1, SHA-256 `cb8ec03bf68480239adea15d5abdb52f86d60b3f4049b370ec30ea5f3ce8fc80` | MIT; x86_64 musl tarball |
| `tproxy-server` | commit `c8adb8b7c6b7fc46c12ae3acb68be9070c26a8e8` | built from upstream source, unmodified; no license file present upstream at that commit |
| `tg-webproxy-ingress` | this repository, v0.1.0 | MIT |

## What is not supported

- Changing the router to forward raw TCP so that a KeenDNS domain works as a
  classic MTProto proxy from the internet.
- Serving WEB proxy over plain HTTP to external clients (KeenDNS terminates TLS;
  Telegram requires HTTPS).
- Running the public endpoint on a port other than 443 for WEB proxy clients.
- Using a hostname with uppercase letters, scheme, path, port, or trailing dot as
  `--hostname`.
- Preventing all DPI or active probing; this is a working protocol integration,
  not a censorship-resistance guarantee.
