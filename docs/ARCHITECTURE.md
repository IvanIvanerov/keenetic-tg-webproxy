# Architecture

## Goal

Let a Telegram client use the **KeenDNS domain name itself** as its proxy server,
without opening raw TCP ports on the router and without a local tunnel on the
client.

## Background and design choice

Router-side Telegram proxies are a mature approach: `tg-ws-proxy-rs` upstream
provides OpenWrt LuCI packages, an Entware guide for Keenetic routers and a
transparent bridge mode that runs directly on the router. This project is
inspired by those solutions but deliberately does not install anything on the
router:

- the router firmware, OPKG/Entware packages and CPU/RAM/storage stay untouched;
- the proxy runs as ordinary systemd services on a Linux LAN host;
- public access is provided only through KeenDNS cloud publishing, which is an
  outbound connection initiated by the router. That makes the setup work even
  when the router is behind CGNAT / has a private "grey" IP address and cannot
  accept inbound connections.

The trade-off is that you need an always-on Linux host on the LAN. In exchange,
router updates cannot break the proxy, resource use is isolated from routing,
and no public IP or port forwarding is required.

## Optional: Telegram routing through a VPN on the router

The proxy works without any router routing changes. As a complementary step,
the router can send Telegram's published CIDR subnets into an existing VPN
client connection (for example WireGuard). That affects outbound traffic from
LAN devices to Telegram DCs, including the `tg-ws-proxy-rs` host's WebSocket
connections, while traffic to the KeenDNS hostname itself keeps using the
normal WAN path (KeenDNS cloud addresses are not in Telegram's CIDR list). A
ready-to-import Keenetic `.bat` file and instructions are in
[KEENETIC_ROUTING.md](KEENETIC_ROUTING.md).

KeenDNS in cloud mode is an L7 reverse proxy: it forwards HTTP/HTTPS requests and
WebSocket upgrades to an upstream host, but it does not pass arbitrary raw TCP or
HTTP `CONNECT`. Standard MTProto proxies speak raw TCP, so a KeenDNS domain cannot
be used as a classic `tg://proxy?server=...` endpoint from the internet.

Telegram's **WEB proxy** type solves this on the protocol level: the client keeps
the MTProto framing and encryption, but carries it over an HTTPS/WebSocket
session to the configured hostname. The server side is the official
`telegramdesktop/tproxy-server` relay, which terminates that session and connects
each logical stream to a normal MTProto backend.

## Topology and ports

```text
Telegram client (WEB proxy)
  server = proxy.example.com, port = 443
  bridge: GET /?bridge=<capability>   carrier: WSS /api/v1/ws
        │
        │ HTTPS / WSS (TLS terminated by KeenDNS cloud)
        ▼
KeenDNS cloud + Keenetic router
  HTTP proxy for proxy.example.com -> <LAN-IP>:8004
  Host header is rewritten to the upstream address (no X-Forwarded-For)
        │
        │ plain HTTP / WebSocket on the LAN
        ▼
tg-webproxy-ingress  <LAN-IP>:8004  (0.0.0.0:8004 by default)
  first 4 bytes are an HTTP method?
    ├── yes: reverse proxy to 127.0.0.1:8082 with
    │        Host = proxy.example.com
    │        X-Forwarded-For = direct peer address
    │        X-Forwarded-Proto = https
    │        ▼
    │    tproxy-server 127.0.0.1:8082 (admin 127.0.0.1:8083)
    │      ├── public site (no valid bridge/session token)
    │      └── WEB proxy relay
    │            └── logical streams ──► tg-ws-proxy-rs 127.0.0.1:18004
    │                                        └── WSS to Telegram DCs
    └── no: raw TCP passthrough to 127.0.0.1:18004
             (LAN MTProto clients can keep using tg://proxy)
```

| Component | Listen address | Role |
|---|---|---|
| `tg-webproxy-ingress` | `0.0.0.0:8004` | protocol demux, Host rewrite, admin `/healthz` + `/readyz` on `127.0.0.1:8084` |
| `tproxy-server` | `127.0.0.1:8082` | upstream WEB proxy relay: public site, bridge page, relay sessions |
| `tproxy-server` admin | `127.0.0.1:8083` | upstream admin endpoints |
| `tg-ws-proxy-rs` | `127.0.0.1:18004` | MTProto → WebSocket bridge to Telegram DCs |

The default raw backend port is `18004` (not `8004`) so the ingress can bind
`0.0.0.0:8004` without conflicting with the loopback-only backend. All ports are
configurable via the installer; the public site still expects KeenDNS to forward
to the chosen ingress port.

## Why a separate ingress exists

KeenDNS rewrites the `Host` header to the upstream IP address before forwarding
the request. Upstream `tproxy-server` accepts only requests whose `Host` equals
its configured `public_hostname`, so it returns `404 page not found` for bridge
and session requests coming through KeenDNS.

Rather than patching `tproxy-server`, the ingress reverse-proxies HTTP requests
and sets `Host: <public_hostname>` before forwarding to the loopback relay. This
keeps the relay **unmodified upstream code** and allows the ingress to also
preserve LAN raw-MTProto access on the same public port. It also means a
spoofed `X-Forwarded-For` from a client is overwritten with the direct peer
address instead of being trusted.

`tproxy-server` additionally requires that requests reach it over loopback; the
ingress connects to `127.0.0.1:8082`, satisfying that requirement. Since
KeenDNS does not supply the real client IP, the upstream config sets
`max_sessions_per_ip: 0` and `max_bootstraps_per_ip: 0` (global limits remain
active).

## Protocol flow

1. **Bridge capability.** The client derives
   `base64url(HMAC-SHA256(secret, "tdesktop-web-proxy-bridge-v1\n" + host))`,
   where `secret` is the full client secret (`dd` + 16 random bytes). It opens
   `GET /?bridge=<capability>` on the public hostname.
2. **Bootstrap.** `tproxy-server` renders a one-shot bridge page containing a
   signed bootstrap token. It requires a valid capability, which only the holder
   of the secret can compute.
3. **Session.** The client exchanges the bootstrap token via
   `POST /api/v1/session` for a session token and carrier mode. The profile uses
   `carrier_mode: "websocket"`.
4. **Carrier.** The client opens `wss://<host>/api/v1/ws` with subprotocol
   `tproxy-v1.<session-token>` and multiplexes logical streams (`OPEN`, `DATA`,
   `WINDOW`, `CLOSE` frames).
5. **Backend.** Each stream is dialed to the profile `backend`
   (`127.0.0.1:18004`, `tg-ws-proxy-rs`), which accepts the MTProto secret
   (`TG_SECRET`, 32 hex characters; equivalent to the profile secret without the
   `dd` prefix) and relays MTProto over WebSocket to Telegram DCs.
6. **Public site.** Requests without authentic relay credentials are served by
   `tproxy-server` from `public_dir` (`/var/lib/keenetic-tg-webproxy/site`) or an
   operator `public_upstream`, so the hostname looks like an ordinary website.

The full WEB proxy wire protocol is documented upstream in
[`telegramdesktop/tproxy-server`](https://github.com/telegramdesktop/tproxy-server).

## Ingress behaviour

- Classification reads the first 4 bytes with a 5-second deadline and matches
  HTTP method prefixes (`GET `, `HEAD `, `POST `, `PUT `, `DELETE `, `OPTIONS `,
  `PATCH `, `CONNECT `, `TRACE `, `PRI `). Prefetched bytes are replayed to the
  chosen backend.
- HTTP requests are forwarded through Go's `httputil.ReverseProxy` with full
  WebSocket/Upgrade support. Request paths and query strings are never logged by
  the ingress (they can contain capabilities, bootstrap tokens, and session
  tokens); upstream errors are logged only as a sanitized class.
- The admin listener also exposes `/stats` (JSON monitoring snapshot, schema
  version 1) and `/metrics` (Prometheus text) alongside `/healthz` and
  `/readyz`.
- Raw connections are copied bi-directionally to `raw_backend` with half-close
  propagation and keepalive.
- Connection slots are bounded by `-max-conns` (default 4096).
- `/healthz` reports process liveness; `/readyz` dials both backends and returns
  `503` if either is unreachable.
- On shutdown, new connections are refused, active HTTP requests get the shutdown
  timeout, and hijacked WebSockets and raw connections are closed.

## Monitoring

The ingress tracks monitoring data in-process without changing upstream
`tproxy-server`:

- An HTTP wrapper around the reverse proxy classifies requests by route
  (`site`, `bridge`, `session`, `ws`, `carrier`, `other`), counts status
  classes and response bytes, and records proxy errors as sanitized classes.
- On a successful WebSocket upgrade (`/api/v1/ws`), the hijacked connection is
  wrapped in a byte-counting connection that stays registered until close. The
  session ID shown in the dashboard is `hex(sha256(token)[:4])` of the
  `tproxy-v1.<token>` subprotocol value; the raw token never enters the stats
  collector, snapshot, or event log.
- Raw LAN MTProto connections are counted separately with bytes in both
  directions; client activity is aggregated by remote address and User-Agent.
- The collector keeps bounded rings of recent closed sessions and sanitized
  events. Request paths, query strings, headers other than User-Agent, and
  tokens are never stored.
- `/stats` returns the snapshot as JSON; `/metrics` renders ingress counters in
  Prometheus text format. Both are served only on the loopback admin listener.

`tg-webproxy-tui` (in `internal/tui`) polls the ingress `/stats` and `/readyz`
endpoints and the upstream relay `/metrics` endpoint, reads local `/proc`
statistics for host info and the `limits` block from `config.json`, and renders
an interactive dashboard using only the Go standard library and ANSI terminal
escapes. The upstream relay only exposes aggregate metrics, so per-session rows
come from the ingress WebSocket layer; see [TUI.md](TUI.md) for what is and is
not observable.

## Design constraints and limits

- `tproxy-server` is a proof-of-concept from Telegram Desktop; its configuration
  format rejects unknown fields (`upstream_host` is **not** supported here).
- The ingress intentionally trusts only its direct peer for `X-Forwarded-For`;
  behind KeenDNS that peer is the router, not the end client.
- The external HTTP hop between router and host is unencrypted. Bind the ingress
  to the LAN address only, or firewall port `8004` to the router/LAN.
- KeenDNS terminates TLS for the public domain, so the relay's own TLS options
  (if any) are not used in this topology.
- Monitoring knows no Telegram identity: the WEB proxy uses a shared secret and
  KeenDNS does not forward the real client IP. "Clients" are network sources
  (address + User-Agent) and "sessions" are WebSocket carriers, not Telegram
  accounts. Non-WebSocket carrier modes are not tracked per session by the
  ingress; the relay live counter from upstream `/metrics` still works.
- The static example site is only a placeholder; upstream recommends each
  operator use their own website to avoid a shared active-probing signature.
