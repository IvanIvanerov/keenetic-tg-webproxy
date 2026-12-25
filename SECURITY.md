# Security policy

## Reporting a vulnerability

Please report security issues privately through GitHub's security advisory /
private vulnerability reporting for this repository. Do not open a public issue
with exploit details, real proxy secrets, live `tg://webproxy` links, or
production hostnames.

Include the affected version or commit, reproduction steps, and impact. You can
expect an initial response within a reasonable best-effort timeframe for a
community-maintained project.

## Scope

Security-relevant areas include:

- `tg-webproxy-ingress` (`cmd/`, `internal/ingress/`): protocol demultiplexing,
  Host header rewrite, X-Forwarded-For handling, request logging, resource
  limits, graceful shutdown, monitoring stats collection, and the loopback
  `/stats` and `/metrics` admin endpoints.
- `tg-webproxy-tui` (`cmd/tg-webproxy-tui/`, `internal/tui/`,
  `internal/monitor/`): terminal escape sanitization, WebSocket session
  fingerprinting, loopback-only data collection, and non-interactive output.
- Installer and uninstaller scripts: file permissions, secret handling, pinned
  download/build integrity, systemd unit hardening.
- Configuration templates and documentation that could lead operators to expose
  secrets or listeners unsafely.

Upstream components (`telegramdesktop/tproxy-server` and
`valnesfjord/tg-ws-proxy-rs`) should be reported to their respective projects;
this repository pins known versions/commits.

## Operational security summary

The full threat model, secret storage, KeenDNS caveats, and exposure guidance are
in [docs/SECURITY.md](docs/SECURITY.md). In short:

- Keep `/etc/keenetic-tg-webproxy/` and the printed proxy link private.
- Do not expose port `8004` to the internet; it is meant for the KeenDNS router
  and trusted LAN clients only, and the router-to-host hop is plain HTTP/WS.
- The example public site is a placeholder; replace it with your own site.
- The installer verifies the `tg-ws-proxy-rs` release SHA-256 and builds
  `tproxy-server` from a pinned git commit.
- Monitoring endpoints (`/stats`, `/metrics`) are loopback-only. They expose
  client IPs, User-Agents, and hashed WebSocket session IDs, but never tokens
  or request paths; treat JSON snapshots from `tg-webproxy-tui --once --json`
  as private operational data.

See [docs/TUI.md](docs/TUI.md) for the monitoring data model and limitations.
