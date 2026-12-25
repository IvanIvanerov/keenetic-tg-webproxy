# Monitoring TUI

`tg-webproxy-tui` is a dependency-free terminal dashboard for a running
`keenetic-tg-webproxy` installation. It shows live relay sessions, WebSocket
session tracking, client activity, traffic charts, sanitized events, host
metrics, and configured relay limits.

```bash
# Interactive dashboard (no root required; reads loopback admin endpoints)
sudo -u tgwebproxy /opt/keenetic-tg-webproxy/bin/tg-webproxy-tui
# or simply:
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui

# One-shot report for scripts, logs, or issue reports
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once

# Machine-readable JSON snapshot
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui --once --json

# Through the npx launcher (runs the installed binary, or `go run` from source)
npx github:IvanIvanerov/keenetic-tg-webproxy tui
npx github:IvanIvanerov/keenetic-tg-webproxy tui --once
```

The TUI does not need root: it only talks to loopback admin endpoints
(`127.0.0.1:8084` and `127.0.0.1:8083`) and reads the world-readable
`/etc/keenetic-tg-webproxy/config.json` for limits.

## Tabs

| Tab | Key | Contents |
|---|---|---|
| Overview | `1` | Service health, live relay/ingress counters, traffic rates and totals, request/error counters, 2-minute trend charts. |
| Sessions | `2` | Active WebSocket relay sessions tracked by the ingress (ID fingerprint, client IP, age, idle time, bytes up/down, User-Agent), recently closed sessions, and selected-session details. |
| Clients | `3` | Activity grouped by remote address and User-Agent: active WS/raw connections, HTTP, bridge, session and stream counts, bytes, last seen. |
| Traffic | `4` | Rolling sparklines for relay throughput, ingress throughput, HTTP request rate, session counts, plus cumulative counters. |
| Events | `5` | Sanitized event log: session issue, WebSocket open/close, proxy errors, raw backend dial errors, service start/stop. |
| System | `6` | Host uptime/load/CPU/memory, ingress configuration, relay metrics, configured limits, dashboard settings. |

### Keys

```text
1-6, Tab, ← / →     switch tab
↑ / ↓, j / k        select a row, or scroll the tab
PgUp / PgDn         move ten rows
Home / End          jump to start/end
p                   pause / resume automatic updates
r                   refresh immediately
q or Ctrl-C         quit
```

The TUI enters the alternate screen; your terminal is restored on exit. It
works best in a terminal of at least 80×24; the minimum supported size is
58×14. `NO_COLOR=1` or `--no-color` disables ANSI colors.

## Options

```text
--ingress URL    ingress admin base (default http://127.0.0.1:8084)
--tproxy URL     tproxy-server admin base (default http://127.0.0.1:8083)
--config PATH    tproxy-server config.json for limits
                 (default /etc/keenetic-tg-webproxy/config.json)
--refresh DUR    refresh interval, e.g. 1s or 2s (default 1s)
--once           print one plain-text report and exit (no TTY needed)
--json           with --once, print JSON
--no-color       disable ANSI colors
--version        print version
```

If you changed ports with `install.sh`, pass the matching admin URLs, for
example:

```bash
/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui \
  --ingress http://127.0.0.1:9094 --tproxy http://127.0.0.1:9093
```

## Where the data comes from

The upstream `tproxy-server` only exposes aggregate Prometheus metrics at its
loopback `/metrics` endpoint; it does not expose a per-session list and this
project deliberately does not patch it. The dashboard combines two sources:

1. **Ingress admin `/stats` (JSON, schema version 1) and `/metrics`
   (Prometheus text)** — served only on the loopback ingress admin listener
   (default `127.0.0.1:8084`).
   - The ingress reverse proxy records HTTP request classes (public site,
     bridge, session, WebSocket, carrier, other), response status classes,
     response bytes, and proxy errors.
   - For WebSocket upgrades (`/api/v1/ws`) it tracks each upgraded connection
     through the full lifetime of the relay stream: open/close time, last
     activity, bytes in both directions, and client metadata.
   - The WebSocket session ID is a short SHA-256 fingerprint of the
     `tproxy-v1.<session-token>` subprotocol value. The raw token is never
     stored, returned in JSON, logged, or rendered.
   - Raw LAN MTProto connections are counted separately with bytes in both
     directions and their LAN source address.
   - Connection sources are grouped by `(remote IP, User-Agent)`.
   - A capped ring buffer keeps the most recent sanitized events and closed
     sessions.
2. **Upstream relay `/metrics`** — live relay sessions, streams, pending
   buffers, backend dial failures, session/stream counters, bytes up/down, and
   limit hits from `tproxy-server` (`127.0.0.1:8083` by default).

The TUI also reads local `/proc` statistics for the System tab and optionally
the `limits` block from `/etc/keenetic-tg-webproxy/config.json` to show
denominators such as `3 / 128` sessions.

### What "sessions" and "users" mean here

- A **relay session** is an authenticated WebSocket carrier session created by
  `tproxy-server`. The ingress sees one such WebSocket connection per session
  in the configured `carrier_mode: "websocket"` profile. Relay live session
  count comes from upstream metrics; per-session rows come from the ingress
  WebSocket tracking.
- A **WebSocket session** row exists while the client keeps the WSS connection
  open. After a disconnect `tproxy-server` may keep the logical session alive
  during `reconnect_grace` (2 minutes), so the relay live count can briefly be
  higher than the active WebSocket rows. A reconnect creates a new WebSocket
  row (same fingerprint if the same session token is reused).
- The service uses a **shared MTProto secret**: there is no per-user login,
  username, or Telegram account identity anywhere in this protocol. The
  **Clients** tab groups traffic by source address and User-Agent, which is
  the most the network layer can tell us.
- KeenDNS in cloud mode rewrites `Host` and does not forward the real client
  IP. External clients therefore all appear under the router's LAN address.
  LAN raw-MTProto clients and direct LAN requests show their own IP addresses.
- Telegram message contents, MTProto payloads, and endpoint destinations are
  never visible to the ingress; it only sees the TLS/WebSocket/TCP envelope
  sizes and timing as described above.

### Privacy and sanitization

- Request paths, query strings, bridge capabilities, bootstrap tokens, relay
  session tokens, and request headers other than the User-Agent are never
  included in snapshots or events.
- The User-Agent, event details, client fields, and all dynamic values are
  sanitized to printable text before the TUI renders them, preventing terminal
  escape sequence injection. The ingress also stores User-Agent as printable
  ASCII, truncated to 96 characters.
- `/stats` and `/metrics` are served only on the ingress loopback admin
  listener; the ingress rejects a non-loopback `--admin-listen`. They contain
  client IPs, User-Agents, and session fingerprints, so treat `--once --json`
  output and copied snapshots as operational data, not public data.
- To monitor remotely, use an SSH tunnel to the loopback admin ports instead
  of exposing them:

  ```bash
  ssh -N -L 8084:127.0.0.1:8084 -L 8083:127.0.0.1:8083 user@host
  tg-webproxy-tui   # on your workstation, using the forwarded ports
  ```

## JSON snapshot

`tg-webproxy-tui --once --json` prints one object with:

- `collected_at`
- `ingress` (the full `/stats` snapshot, or omitted if unavailable) and
  `ingress_error` / `ingress_stale`
- `relay` (parsed `/metrics` values) and `relay_error` / `relay_stale`
- `ready`, `ready_status`, `ready_error`
- `limits`, `limits_source`, `limits_error`
- `system` (host, OS, kernel, uptime, load, CPUs, memory)

The same JSON is available directly from the ingress at
`http://127.0.0.1:8084/stats`. Prometheus scrapers can use
`http://127.0.0.1:8084/metrics` (ingress) together with
`http://127.0.0.1:8083/metrics` (upstream relay).

Schema version 1 fields are defined in `internal/monitor/monitor.go`. Future
incompatible changes will bump `schema_version`; the TUI shows an explicit
error if it sees an unsupported schema instead of misrendering data.

## Plain-text `--once` example

```text
keenetic-tg-webproxy 0.2.0 — monitoring snapshot (2026-12-25 12:32:25 MSK)
status: online

Services:
  ingress        healthy · proxy.example.com · listen 0.0.0.0:8004 · uptime 2h14m · version 0.2.0
  tproxy-server  healthy · sessions 1 · streams 3 · version upstream
  backends       ready (HTTP 200)

Active WebSocket sessions (1):
  ID        CLIENT       AGE    IDLE  UP       DOWN     USER-AGENT
  a1b2c3d4  192.168.1.50 2m10s  1s    1.2 MiB  8.4 MiB  TelegramDesktop/7.5.4
```

## Troubleshooting

| Symptom | Check / fix |
|---|---|
| `stdout is not a terminal` | Run `--once` for non-interactive output or run the TUI in a real terminal. |
| `Terminal too small` | Resize to at least 58 columns × 14 rows (80×24 recommended). |
| `status: offline`, connection refused | Check `systemctl status tg-webproxy-ingress tproxy-server`; verify `--ingress` / `--tproxy` match the admin ports in `/etc/keenetic-tg-webproxy/ingress.env`. |
| `degraded` / `stale` | One source failed; the last good snapshot is still shown. Check the error lines on the Overview tab and `journalctl -u tg-webproxy-ingress -n 50`. |
| Sessions tab empty while relay live sessions are non-zero | Either no client is connected over WebSocket at the moment (reconnect grace keeps the relay session alive), the relay sessions existed before the ingress restarted, or a non-WebSocket carrier is configured. |
| No limits shown in System tab | `config.json` not readable at the `--config` path; pass the correct path or run with access to `/etc/keenetic-tg-webproxy/config.json`. |
| TUI binary missing | Re-run `sudo ./scripts/install.sh --hostname ...` (or pass `--tui-bin`); `npx ... tui` can also fall back to `go run` when Go is installed. |
| `tg-webproxy-tui: command not found` | The binary is installed at `/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui` (not added to `PATH`). Use the full path or `npx github:IvanIvanerov/keenetic-tg-webproxy tui`. |
