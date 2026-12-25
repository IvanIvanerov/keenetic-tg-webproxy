# Changelog

## 0.2.0 — 2026-12-25

Monitoring release: terminal dashboard and ingress telemetry.

- **New `tg-webproxy-tui` dashboard** (Go standard library only, no external
  TUI dependencies): Overview, Sessions, Clients, Traffic, Events, and System
  tabs; live refresh, pause, scrolling, selection, sparkline history, variable
  terminal sizes, `--no-color` / `NO_COLOR`, and restored terminal state on
  exit.
- **Non-interactive modes**: `tg-webproxy-tui --once` prints a plain-text
  snapshot, `--once --json` prints machine-readable data. Both work without a
  TTY and without root.
- **Ingress monitoring endpoints** on the existing loopback admin listener:
  `/stats` (JSON schema version 1) and `/metrics` (Prometheus text). Tracks
  connection/HTTP route/status/byte counters, active and recently closed
  WebSocket sessions with SHA-256 token fingerprints (never raw tokens),
  bidirectional WebSocket and raw MTProto byte counts, per-client activity
  grouped by remote address + User-Agent, and a sanitized event ring buffer.
- **Session correlation without patching upstream**: the ingress wraps proxied
  HTTP responses and hijacked WebSocket connections, preserving Go's
  `httputil.ReverseProxy` upgrade, flushing and half-close behaviour. Upstream
  `tproxy-server` remains unmodified at its pinned commit; its loopback
  `/metrics` supplies aggregate relay counters.
- **Ingress hardening**: dynamic strings stored/rendered in monitoring data are
  stripped of control characters; request paths, query strings, capabilities,
  bootstrap tokens, and session tokens are never stored in monitoring data.
- **Fixed raw MTProto half-close propagation**: `trackedConn` now forwards
  `CloseWrite` to the underlying TCP connection, so a client closing its side
  promptly finishes the backend copy instead of leaving a goroutine open.
- **Installer / packaging**: installs `/opt/keenetic-tg-webproxy/bin/tg-webproxy-tui`,
  adds `--tui-bin`, bumps service version to 0.2.0; `doctor.sh` checks the TUI
  binary plus ingress `/stats` and `/metrics`; release workflow publishes TUI
  binaries for linux-amd64, linux-arm64, and linux-armv7 next to the ingress
  binaries.
- **npx launcher**: new `tui` (alias `monitor`) command that runs the installed
  TUI without root, or falls back to `go run ./cmd/tg-webproxy-tui` from the
  package checkout; package version 0.2.0.
- **Docs**: new [docs/TUI.md](docs/TUI.md) with tabs, keys, data sources,
  session/client meaning, privacy notes, JSON schema, SSH-tunnel guidance, and
  troubleshooting; updated README, README.ru, architecture, operations,
  security, compatibility, FAQ, troubleshooting, and TUI screenshot/banner.

## 0.1.0 — 2026-12-25

Initial public release.

- Go ingress (`tg-webproxy-ingress`) that shares one port between KeenDNS
  HTTP/WebSocket traffic (Host rewrite to the public hostname) and raw LAN
  MTProto passthrough, with `/healthz` and `/readyz` endpoints.
- `tproxy-server` is now used unmodified upstream at a pinned commit; the
  KeenDNS Host rewrite is handled by the ingress instead of a source patch.
- Installer and uninstaller with pinned `tg-ws-proxy-rs` download (SHA-256
  verified), source build of `tproxy-server`, generated secrets and config,
  hardened systemd units, health checks, and secret/token preservation on
  reinstall.
- Diagnostic tools: `webproxy_probe.py` (end-to-end through KeenDNS) and
  `mtproto_probe.py` (direct backend check), both accepting secrets via stdin.
- Example static public site and documentation (architecture, operations,
  security, compatibility).
- `npx` launcher (`package.json`, `bin/tg-webproxy.js`) for one-command
  install/upgrade, `doctor`, `link`, and `uninstall` straight from GitHub or
  from npm, using `sudo` automatically and requiring no npm dependencies.
- `scripts/doctor.sh`: read-only health check for services, secrets
  permissions, health endpoints, and an optional `--remote` KeenDNS/E2E probe.
- `make ci`, `Makefile`, release workflow with prebuilt ingress binaries for
  linux-amd64, linux-arm64, and linux-armv7.
- Keenetic VPN routing helper: `examples/keenetic-telegram-routes.bat` (IPv4)
  and `examples/keenetic-telegram-routes-ipv6.txt`, documented in
  `docs/KEENETIC_ROUTING.md`. The list uses Telegram's official CIDR source.
- Documentation: architecture background (router-side OpenWrt/Entware
  solutions and why this project keeps the router stock, including CGNAT/grey
  IP operation), FAQ, troubleshooting, contributing, code of conduct, issue and
  PR templates, Russian README and SVG banner.
- GitHub Actions CI: gofmt, `go vet`, `go test -race`, build, shellcheck, Python
  syntax and JSON template checks.
