# Operations guide

## Prerequisites

- A Linux host with systemd and `sudo`/root (installer targets x86_64).
- Packages: `curl`, `tar`, `sha256sum`, `git`, and Go 1.22+ unless you pass
  prebuilt binaries. Python 3 with `cryptography` is needed only for the probe
  tools. Node.js 18+ is needed only for the optional `npx` launcher.
- A public hostname managed by KeenDNS, with the domain's HTTP proxy pointed at
  `<LAN-IP>:8004` on this host (cloud mode). The installer never touches router
  settings.
- Telegram Desktop 7.1+ (or another client implementing WEB proxy) for testing.
- Any ANSI terminal (xterm-compatible, 80×24 recommended) for the optional
  monitoring TUI; no extra packages or root are required for it.

## Install

One command with the `npx` launcher (Node.js 18+ on the target Linux host; the
launcher uses `sudo` automatically):

```bash
npx github:IvanIvanerov/keenetic-tg-webproxy --hostname proxy.example.com
```

Or from a regular git checkout (no Node.js needed):

```bash
git clone https://github.com/IvanIvanerov/keenetic-tg-webproxy.git
cd keenetic-tg-webproxy
sudo ./scripts/install.sh --hostname proxy.example.com
```

The `npx` launcher exposes the same operations:

```bash
npx github:IvanIvanerov/keenetic-tg-webproxy doctor --remote
npx github:IvanIvanerov/keenetic-tg-webproxy link
npx github:IvanIvanerov/keenetic-tg-webproxy uninstall --purge
```

Useful options (see `--help` for the full list):

| Option | Default | Meaning |
|---|---|---|
| `--hostname HOST` | required | public DNS hostname (lowercase ASCII) |
| `--listen ADDR` | `0.0.0.0:8004` | ingress listen address; KeenDNS forwards here |
| `--http-backend ADDR` | `127.0.0.1:8082` | loopback address for `tproxy-server` |
| `--raw-backend ADDR` | `127.0.0.1:18004` | loopback address for `tg-ws-proxy-rs` |
| `--admin-listen ADDR` | `127.0.0.1:8084` | ingress health endpoints (loopback only) |
| `--site-dir DIR` | `examples/site` | static site to copy; must contain `index.html` |
| `--secret HEX` | generated / reused | 32-hex MTProto secret |
| `--tg-ws-proxy-bin PATH` | download | use a prebuilt `tg-ws-proxy` binary |
| `--tproxy-server-bin PATH` | build pinned commit | use a prebuilt `tproxy-server` binary |
| `--ingress-bin PATH` | build from repo | use a prebuilt ingress binary |
| `--tui-bin PATH` | build from repo | use a prebuilt `tg-webproxy-tui` binary |
| `--tg-ws-proxy-version` / `--tg-ws-proxy-sha256` | `2.9.1` + pinned SHA-256 | pin another release (SHA-256 required) |
| `--tproxy-server-commit SHA` | pinned commit | build another upstream commit |
| `--no-start` | off | install files and units without starting |

Re-running the installer upgrades binaries and rewrites config while preserving
an existing MTProto secret, `token.key`, and the installed public site (unless
`--site-dir` is passed). It restarts all three services and waits for health
checks.

## KeenDNS step (manual)

In Keenetic / KeenDNS:

1. Assign the domain (for example `proxy.example.com`) in cloud/KeenDNS mode.
2. Create an HTTP proxy / "ip http proxy" rule for that domain targeting
   `<LAN-IP>:8004` on the host running this stack.
3. Keep the external port at 443; KeenDNS terminates TLS and forwards plain HTTP
   and WebSocket upgrades to port 8004.

The router is not modified by this project. Ensure port 8004 is reachable from
the router over LAN and is **not** forwarded from the internet. The example
static site does not expose the relay: `GET /` returns the site, while the bridge
page appears only with a valid capability derived from the secret.

### Optional: route Telegram traffic through a VPN connection

If the Keenetic router has a VPN client connection and you want all Telegram
traffic from the LAN (including the proxy host's outbound connections to
Telegram DCs) to go through it, import the bundled routes:

1. Open **Network rules → Routing → Static routes** in the Keenetic web UI
   (**Правила сети → Маршрутизация → Статические маршруты**).
2. Upload [`examples/keenetic-telegram-routes.bat`](../examples/keenetic-telegram-routes.bat)
   and choose the VPN interface in the upload dialog.
3. Add the IPv6 prefixes from
   [`examples/keenetic-telegram-routes-ipv6.txt`](../examples/keenetic-telegram-routes-ipv6.txt)
   if you use IPv6.

This is optional and independent of KeenDNS; see
[KEENETIC_ROUTING.md](KEENETIC_ROUTING.md) for the full CIDR list, CLI commands,
verification and caveats.

## Verify the installation

```bash
# 1. Services and health
systemctl is-active tg-ws-proxy-rs tproxy-server tg-webproxy-ingress
curl -fsS http://127.0.0.1:8084/healthz
curl -fsS http://127.0.0.1:8084/readyz

# 2. Public site through KeenDNS
curl -fsS -o /dev/null -w '%{http_code}\n' https://proxy.example.com/

# 3. Full WEB proxy E2E through KeenDNS (bridge, session, WebSocket, resPQ)
read -rsp 'Proxy secret (dd...): ' PROXY_SECRET; echo
printf '%s\n' "$PROXY_SECRET" | \
  python3 tools/webproxy_probe.py proxy.example.com - 1 2 3 4 5 -1 -2 -3 -4 -5

# 4. Direct MTProto through the backend (LAN / loopback)
sudo sh -c 'set -a; . /etc/keenetic-tg-webproxy/tg-ws-proxy-rs.env; set +a;
  printf "%s\n" "$TG_SECRET" | python3 tools/mtproto_probe.py 127.0.0.1 18004 - 2 -2'
```

`webproxy_probe.py` expects the full client secret (`dd` + 32 hex) and public
HTTPS on port 443. `mtproto_probe.py` expects the 32-hex backend secret (a `dd`
prefix is also accepted) and any reachable host/port (use `<LAN-IP> 8004` to test
raw passthrough through the ingress). Passing `-` as the secret reads one line
from stdin so the secret is not visible in the process list. A working result
prints `resPQ OK` for each requested DC. Test DC `203` is sometimes slow or
unavailable on Telegram's side; DCs 1–5 and media `-1..-5` are the meaningful
check.

## Monitoring and TUI

The installer deploys `tg-webproxy-tui` alongside the services. It reads only
loopback admin endpoints and needs no root:

```bash
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui            # interactive dashboard
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once     # plain-text snapshot
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once --json
npx github:IvanIvanerov/keenetic-tg-webproxy tui          # via npx launcher
sudo ./scripts/doctor.sh                                  # includes /stats and /metrics checks
```

Tabs: Overview, Sessions, Clients, Traffic, Events, System. Keys: `1-6` or
`Tab` switch tabs, `↑`/`↓` select or scroll, `PgUp`/`PgDn`, `p` pause, `r`
refresh, `q` quit. Use `--ingress URL` and `--tproxy URL` if you changed admin
ports; `--config PATH` points at `config.json` for limits; `--no-color`
disables ANSI colors. See [TUI.md](TUI.md) for data sources, privacy notes,
and remote-access guidance (SSH tunnel to the loopback admin ports).

The raw monitoring endpoints are:

| Endpoint | Default | Purpose |
|---|---|---|
| ingress `/healthz` | `http://127.0.0.1:8084/healthz` | liveness |
| ingress `/readyz` | `http://127.0.0.1:8084/readyz` | both backends reachable |
| ingress `/stats` | `http://127.0.0.1:8084/stats` | JSON snapshot (schema version 1) |
| ingress `/metrics` | `http://127.0.0.1:8084/metrics` | Prometheus text for ingress counters |
| relay `/metrics` | `http://127.0.0.1:8083/metrics` | upstream tproxy-server Prometheus metrics |

## Client link and settings

The installer prints the link and stores it at
`/etc/keenetic-tg-webproxy/tg-webproxy-link.txt` (mode `0600`):

```text
tg://webproxy?server=proxy.example.com&secret=dd<32 hex>
```

Manual Telegram Desktop setup: Settings → Advanced → Connection type → Proxy →
Add proxy → **WEB Proxy**:

```text
Server: proxy.example.com
Secret: dd<32 hex>
Port:   443 (fixed)
```

## Day-to-day commands

```bash
sudo systemctl status tg-ws-proxy-rs tproxy-server tg-webproxy-ingress
sudo journalctl -u tg-ws-proxy-rs -u tproxy-server -u tg-webproxy-ingress -f
sudo systemctl restart tg-ws-proxy-rs tproxy-server tg-webproxy-ingress
sudo ss -tlnp | grep -E ':(8004|8082|8083|8084|18004)\b'
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once

```

The ingress logs lifecycle events (`event=started`, `event=stopped`,
`event=http_proxy_error class=...`, `event=raw_dial_error ...`) without request
paths or tokens. `tproxy-server` logs to the journal as `tproxy-server`.

## Updating the public site

The site lives in `/var/lib/keenetic-tg-webproxy/site/` and is loaded by
`tproxy-server` at startup. Replace its files, keep permissions readable
(directories `0755`, files `0644`), then restart the relay:

```bash
sudo ./scripts/install.sh --hostname proxy.example.com --site-dir /path/to/my-site
# or copy files manually into /var/lib/keenetic-tg-webproxy/site and:
sudo systemctl restart tproxy-server
```

To use a separate web application instead of the static directory, replace
`"public_dir"` in `/etc/keenetic-tg-webproxy/config.json` with
`"public_upstream": "http://127.0.0.1:3000"`, validate with
`tproxy-server -config ... -check`, and restart `tproxy-server`. See upstream
`PUBLIC_SITE.md` for details.

## Rotating the client secret

```bash
sudo ./scripts/install.sh --hostname proxy.example.com \
  --secret "$(openssl rand -hex 16)"
```

This rewrites `profiles.json` and `tg-ws-proxy-rs.env`, restarts services, and
prints a new link. The old link stops working; distribute the new one privately.
To rotate `token.key`, stop `tproxy-server`, replace the file with 32 random
bytes owned by `tgwebproxy` mode `0600`, and start it again:

```bash
sudo systemctl stop tproxy-server
sudo dd if=/dev/urandom of=/etc/keenetic-tg-webproxy/token.key bs=32 count=1 status=none
sudo chown tgwebproxy:tgwebproxy /etc/keenetic-tg-webproxy/token.key
sudo chmod 0600 /etc/keenetic-tg-webproxy/token.key
sudo systemctl start tproxy-server
```

## Changing ports, hostname, or backend

Pass the desired values to `install.sh` (or edit files under
`/etc/keenetic-tg-webproxy/` and restart). For example, binding only one LAN
interface:

```bash
sudo ./scripts/install.sh --hostname proxy.example.com --listen 192.168.1.10:8004
```

If you change the ingress listen port, update the KeenDNS HTTP proxy target to
match. After any manual config edit, validate before restarting:

```bash
sudo /opt/keenetic-tg-webproxy/bin/tproxy-server \
  -config /etc/keenetic-tg-webproxy/config.json -check
```

## Upgrading components

- Default `install.sh` reuses the pinned `tproxy-server` commit and `tg-ws-proxy-rs`
  v2.9.1 checksum.
- To test a newer `tg-ws-proxy-rs` release, pass
  `--tg-ws-proxy-version X.Y.Z --tg-ws-proxy-sha256 <sha256>` (or
  `--tg-ws-proxy-bin`). Verify the checksum against the upstream release notes.
- To build a newer `tproxy-server`, pass `--tproxy-server-commit <40-hex>` after
  reviewing upstream changes (especially any Host/trusted-proxy behaviour).
- For non-x86_64 hosts or offline installs, build the binaries elsewhere and
  pass `--tg-ws-proxy-bin`, `--tproxy-server-bin`, `--ingress-bin`, and
  `--tui-bin`.

## Backup and restore

Back up `/etc/keenetic-tg-webproxy/` (secrets and config) and
`/var/lib/keenetic-tg-webproxy/site/` if you customized the site. Losing the
secret requires generating a new link; restoring `token.key` keeps existing
sessions valid after a host rebuild. Keep backups private (they contain the
secret and token key).

## Troubleshooting

| Symptom | Checks |
|---|---|
| `https://host/` returns 404 or upstream error | `systemctl status tproxy-server`; `tproxy-server -config ... -check`; confirm site `index.html` exists; confirm KeenDNS forwards to `<LAN-IP>:8004`. |
| Public site works, `/?bridge=...` returns 404 | Bridge request needs valid capability from `PUBLIC_HOSTNAME` + `dd` secret; confirm KeenDNS rewrote Host to the LAN IP (expected) and ingress is running (it rewrites Host to public hostname). |
| `readyz` returns 503 | One backend is down: check `tg-ws-proxy-rs` and `tproxy-server`; verify ports in `ingress.env` match services (`ss -tlnp`). |
| Client connects but Telegram stays offline | Use `webproxy_probe.py`: if bridge/session/WS succeed but DC probes fail, check `tg-ws-proxy-rs` logs and outbound access to Telegram DC WebSocket endpoints; if probes succeed, client version may lack WEB proxy support. |
| Services fail at startup | `journalctl -u ... -n 100`; check `token.key` is 32 bytes, mode `0600`, owner `tgwebproxy`; check `profiles.json` mode `0600` owner `tgwebproxy`; port conflicts. |
| TUI says offline or stale | Check `--ingress`/`--tproxy` match admin ports in `ingress.env`; run `tg-webproxy-tui --once`; see [TROUBLESHOOTING.md](TROUBLESHOOTING.md#tui). |
| Installer cannot reach Go/git/GitHub | Install prerequisites or pass `--*-bin` prebuilt binaries. |

Uninstall:

```bash
sudo ./scripts/uninstall.sh          # keeps the site directory
sudo ./scripts/uninstall.sh --purge  # removes the site directory as well
```
