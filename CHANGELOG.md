# Changelog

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
