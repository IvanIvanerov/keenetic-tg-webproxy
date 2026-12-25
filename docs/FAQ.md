# FAQ

## Why not use a classic MTProto proxy with the KeenDNS domain?

Classic MTProto proxies speak raw TCP. KeenDNS cloud mode only forwards
HTTP/HTTPS requests and WebSocket upgrades; it rejects `CONNECT` and does not
pass arbitrary raw TCP. A classic `tg://proxy` link pointing at the KeenDNS
hostname therefore cannot work from the internet.

Telegram's **WEB proxy** type keeps the MTProto protocol but carries it inside
HTTPS/WebSocket to the configured hostname, which KeenDNS can forward.

## Does this modify my router or require port forwarding?

No. The installer and scripts only touch this Linux host. You create an HTTP
proxy rule in KeenDNS pointing the hostname at `<LAN-IP>:8004`; the router keeps
its firewall closed to inbound internet traffic. Port `8004` is only reachable
on the LAN (ideally only from the router).

## Does it work behind CGNAT / a grey IP address?

Yes. KeenDNS cloud is an outbound connection maintained by the router, so the
proxy does not need a public IP address or inbound port forwarding on the WAN.
The only requirement is that the KeenDNS HTTP proxy can reach `<LAN-IP>:8004`
on the host inside your LAN.

## Why not run the proxy on the router itself with Entware or OpenWrt?

That is a valid approach and this project was inspired by it: upstream
`tg-ws-proxy-rs` has OpenWrt LuCI packages, a Keenetic Entware guide and a
transparent mode for routers. This project instead keeps the router stock: no
OPKG/Entware, no extra daemons on the router, and no dependence on router CPU,
RAM, or firmware updates. KeenDNS publication works behind CGNAT, whereas a
router-side proxy needs a public IP or a tunnel for inbound access. If your
router already runs Entware/OpenWrt and has spare resources, running
`tg-ws-proxy-rs` there is a fine alternative.

## Should I route Telegram subnets through my VPN on the router?

It is optional but recommended if you already have a VPN client connection on
the Keenetic router and want all LAN Telegram traffic (including the proxy
host's outbound WebSocket connections) to go through that tunnel. Use the
bundled [`examples/keenetic-telegram-routes.bat`](../examples/keenetic-telegram-routes.bat)
and the IPv6 list; full steps are in
[KEENETIC_ROUTING.md](KEENETIC_ROUTING.md). It complements KeenDNS and is not
required for the proxy to work.

## Does it have a monitoring dashboard?

Yes. `tg-webproxy-tui` is a terminal dashboard installed alongside the services
(no root needed; reads loopback admin endpoints only). Start it with
`/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui` or
`npx github:IvanIvanerov/keenetic-tg-webproxy tui`. It has Overview, Sessions,
Clients, Traffic, Events, and System tabs; `--once` prints one plain-text
snapshot and `--once --json` prints machine-readable data. See
[TUI.md](TUI.md).

## Can the dashboard show Telegram users or accounts?

No. The WEB proxy uses one shared MTProto secret and speaks encrypted MTProto;
there is no per-user authentication or Telegram account identity visible to the
server. KeenDNS also masks the real external client IP, so external clients
usually appear under the router's LAN address. The **Clients** tab groups
network activity by remote address and User-Agent; the **Sessions** tab shows
active WebSocket relay sessions with a short hash fingerprint (never the raw
token), client address, age, idle time, and byte counters. Message contents are
never visible.

## How are sessions counted? Why can relay sessions be higher than WebSocket sessions?

The relay live counter comes from upstream `tproxy-server` `/metrics`
(aggregate). Per-session rows come from WebSocket connections observed by the
ingress on `/api/v1/ws`. After a disconnect the relay may keep a logical
session during `reconnect_grace` (2 minutes), so relay live sessions can briefly
exceed active WebSocket rows. Sessions created before the ingress restarted or
non-WebSocket carrier modes are not tracked per session by the ingress.

## Why is there a separate ingress program? Why not patch `tproxy-server`?

KeenDNS rewrites the `Host` header to the upstream IP address. Upstream
`tproxy-server` only accepts requests whose `Host` matches its configured
`public_hostname`, so bridge/session requests coming through KeenDNS get `404`.
The ingress puts the real hostname back. It also downgrades the raw-MTProto
traffic from the LAN onto the same port. Keeping `tproxy-server` unmodified
makes upgrades and auditing much simpler.

## Why is the MTProto backend on port 18004 instead of 8004?

The ingress listens on `0.0.0.0:8004`. A loopback listener on `127.0.0.1:8004`
would conflict with that wildcard bind on Linux, so the default backend uses
`127.0.0.1:18004`. All ports are configurable with installer flags.

## Does KeenDNS see the client IP? Do rate limits work?

KeenDNS does not send `X-Forwarded-For`; from the relay's point of view all
internet clients arrive from the router address. The generated config therefore
sets `max_sessions_per_ip: 0` and `max_bootstraps_per_ip: 0`, while global
limits remain active. The ingress overwrites any client-supplied
`X-Forwarded-For` with the direct peer address.

## Is the router-to-host hop encrypted?

No. TLS is terminated by KeenDNS; the short LAN hop from the router to the host
is plain HTTP/WebSocket. Use this on a trusted LAN, bind the ingress to a LAN
address if desired, and never expose port `8004` to the internet.

## Does it work with Telegram on Android or iOS?

Telegram Desktop 7.1+ supports WEB Proxy and is the tested client. Mobile
clients are rolling out WEB proxy support upstream; try the `tg://webproxy` link
and see whether your build offers the WEB Proxy type. The server side is the
official upstream relay.

## Can I use my own website instead of the bundled one?

Yes, and you should. The bundled `examples/site` is a neutral placeholder; using
the same static site across many deployments gives active probers a shared
signature. Pass `--site-dir /path/to/site` to the installer (it must contain
`index.html`) or copy files into `/var/lib/keenetic-tg-webproxy/site/` and
restart `tproxy-server`. You can also point `public_upstream` at a local web
app.

## Why is there no license file in `tproxy-server` upstream?

At the pinned commit `telegramdesktop/tproxy-server` had no license file. This
repository therefore does not redistribute its source or binaries: the installer
clones it at a pinned commit and builds it locally. Check upstream terms before
redistributing or using it commercially. See
[THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md).

## Where are the secrets stored? How do I rotate them?

Configs and secrets live in `/etc/keenetic-tg-webproxy/` with owner
`tgwebproxy` and mode `0600` for `profiles.json`/`token.key` and root-only env
files. Rotate the client secret with:

```bash
sudo ./scripts/install.sh --hostname proxy.example.com \
  --secret "$(openssl rand -hex 16)"
```

Existing links stop working immediately. See [SECURITY.md](SECURITY.md) and
[OPERATIONS.md](OPERATIONS.md) for details.

## Does this bypass DPI or active probing?

It is a working integration of Telegram's WEB proxy with KeenDNS, not a
censorship-resistance guarantee. `tproxy-server` is a proof-of-concept pinned to
a tested commit. Your choice of public site and hostname still matters.
