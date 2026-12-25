# Third-party notices

This project integrates with, but does not vendor, the following components.

## telegramdesktop/tproxy-server

- Source: https://github.com/telegramdesktop/tproxy-server
- Pinned commit: `c8adb8b7c6b7fc46c12ae3acb68be9070c26a8e8`
- License: no license file was present in the upstream repository at the pinned
  commit (checked 2026-12-25).
- Usage: `scripts/install.sh` clones the upstream repository at the pinned
  commit and builds the binary locally; this repository does not redistribute
  upstream source or binaries. Review upstream licensing and terms before
  redistributing binaries or using the component commercially.

## valnesfjord/tg-ws-proxy-rs

- Source: https://github.com/valnesfjord/tg-ws-proxy-rs
- Version: v2.9.1
- License: MIT (see upstream `LICENSE`)
- Release asset: `tg-ws-proxy-x86_64-unknown-linux-musl.tar.gz`
- SHA-256: `cb8ec03bf68480239adea15d5abdb52f86d60b3f4049b370ec30ea5f3ce8fc80`
- Usage: downloaded from GitHub Releases by the installer and verified against
  the pinned SHA-256 before installation.

## Keenetic KeenDNS

- External router/cloud service used as the public HTTPS/WebSocket front.
- Not affiliated with or included in this project.

## Go standard library

- `tg-webproxy-ingress` and `tg-webproxy-tui` are built with the Go standard
  library only; the TUI does not depend on Bubble Tea, tcell, ncurses, or any
  external package.
