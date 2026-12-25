# Security guide

## Secrets

| Secret | Location | Notes |
|---|---|---|
| MTProto/client secret (`dd` + 32 hex) | `/etc/keenetic-tg-webproxy/profiles.json`, `/etc/keenetic-tg-webproxy/tg-ws-proxy-rs.env`, printed link | Anyone holding it can use the relay. |
| Token key (32 random bytes) | `/etc/keenetic-tg-webproxy/token.key` | Signs bootstrap and session tokens; must be a regular file, mode `0600`, owned by `tgwebproxy`. |
| Client link | `/etc/keenetic-tg-webproxy/tg-webproxy-link.txt` | Mode `0600`; contains the full secret. |
| Env files | `/etc/keenetic-tg-webproxy/ingress.env`, `tg-ws-proxy-rs.env` | Mode `0600` root; systemd reads them before dropping privileges. |

- Do not commit `config.env`, `profiles.json`, `token.key`, `*.env`, or
  `tg-webproxy-link.txt` to a repository or paste the link into public chats.
- The installer prints the link once to stdout so the operator can copy it; it
  never logs the secret to the journal.
- Rotate the client secret with:

  ```bash
  sudo ./scripts/install.sh --hostname proxy.example.com --secret "$(openssl rand -hex 16)"
  ```

  Existing links stop working immediately. Restart the services if you edit
  files manually.
- Rotating `token.key` invalidates all current relay sessions; clients reconnect
  using the bridge capability. Regenerate it only when the host is stopped or
  ready for brief reconnects, keeping mode `0600` and owner `tgwebproxy`.
- Back up `token.key` separately from the public site; losing it is harmless
  (generate a new one) but replacing it drops active sessions.

## Monitoring endpoints and TUI

- The ingress admin listener (`127.0.0.1:8084`) exposes `/healthz`, `/readyz`,
  `/stats`, and `/metrics`; the ingress rejects a non-loopback
  `--admin-listen`. The upstream relay admin listener (`127.0.0.1:8083`)
  exposes `/healthz`, `/readyz`, and `/metrics`. Do not expose either listener
  to untrusted networks.
- `/stats` contains operational metadata: client IP addresses (usually the
  KeenDNS router address), User-Agent strings (printable ASCII, truncated),
  WebSocket session fingerprints, counters, and sanitized events. It never
  contains request paths, query strings, bridge capabilities, bootstrap tokens,
  session tokens, or Authorization headers.
- `tg-webproxy-tui --once --json` includes the same snapshot; treat saved JSON
  reports as private operational data. Use an SSH tunnel to the loopback admin
  ports for remote monitoring instead of opening them.
- The TUI strips control characters and escape sequences from dynamic values
  before rendering, so a malicious User-Agent or event detail cannot inject
  terminal escape sequences. `--no-color` / `NO_COLOR=1` disables styling.
- Monitoring does not reveal Telegram accounts or message content; the shared
  secret and the KeenDNS L7 proxy make those unavailable by design.

## Transport and exposure

```text
client ── TLS (KeenDNS edge) ──► KeenDNS cloud ── HTTP ──► router ── plain HTTP ──► host:8004
```

- External traffic is encrypted by KeenDNS. The LAN segment from the router to
  the host is plain HTTP/WebSocket; do not use this topology across untrusted
  networks without adding TLS on that hop.
- Port `8004` on the host must not be exposed to the internet. Allow it only
  from the router and trusted LAN clients. If you do not need LAN raw-MTProto
  access, pass `--listen <LAN-IP>:8004` or firewall the port accordingly.
- The ingress admin listener (`127.0.0.1:8084`) and `tproxy-server` admin
  listener (`127.0.0.1:8083`) are loopback-only; the ingress rejects a
  non-loopback `--admin-listen`.
- The public site is served on the same origin as the relay bridge. Do not
  install service workers covering `/`, do not host untrusted scripts on it, and
  prefer an operator-owned site. The bundled `examples/site` is a generic
  placeholder, not a production camouflage site.

## Client IP and rate limits

KeenDNS does not send `X-Forwarded-For` and rewrites `Host` to the upstream
address. Consequently:

- `tg-webproxy-ingress` sets `X-Forwarded-For` to the direct TCP peer (the
  router), overriding any client-supplied value.
- `tproxy-server` sees all external clients as the same address. The generated
  config therefore sets `max_sessions_per_ip: 0` and `max_bootstraps_per_ip: 0`
  so per-IP limits do not throttle every user at once.
- Global limits (`max_sessions_global`, `max_streams_global`,
  `max_pending_global`, bootstrap/session rate limits, body/frame limits) remain
  in effect. Tune them in `/etc/keenetic-tg-webproxy/config.json` if needed.
- Direct LAN clients connecting to port `8004` still pass through the ingress and
  are also seen by the relay as loopback with the ingress-supplied LAN IP.

## Threat model

- The relay is **not** an open proxy: it only allocates relay streams to the
  configured loopback `backend` and never dials client-chosen destinations. The
  ingress only forwards HTTP/WS to `tproxy-server` and raw bytes to the single
  raw backend.
- Bridge and session tokens are authenticated with `token.key`; capability URLs
  require knowledge of the MTProto secret.
- Request paths/queries are sensitive in this protocol. The ingress does not log
  them, and its proxy error handler records only a generic error class. Upstream
  `tproxy-server` logs are documented upstream; keep journal access restricted.
- The ingress classifies raw vs HTTP from the first bytes. An MTProto handshake
  whose random prefix collides with an HTTP method would be misrouted; this is
  negligible and only affects direct LAN raw connections.
- This project does not claim to defeat traffic analysis or active probing
  beyond what upstream `tproxy-server` provides. `tproxy-server` is a
  proof-of-concept pinned to a tested commit; review upstream changes before
  updating.
- The installer downloads `tg-ws-proxy-rs` v2.9.1 with a pinned SHA-256 and
  builds `tproxy-server` from a pinned git commit. Verify the constants in
  `scripts/install.sh` if you change them.
- The `npx github:IvanIvanerov/keenetic-tg-webproxy` launcher downloads the
  current repository contents from GitHub and runs the same bash scripts as
  root via `sudo`; it contains no npm dependencies and does not upload
  secrets. For an audited deployment, clone a specific tag, review the diff,
  and run `sudo ./scripts/install.sh` from that checkout instead of tracking
  `main`.
- `scripts/doctor.sh` is read-only and never prints `profiles.json`, `token.key`,
  env files, or the client link; behind `--remote` it reads the link only to
  derive the secret for the probe and passes it through stdin.
- The TUI launcher (`npx github:IvanIvanerov/keenetic-tg-webproxy tui`) runs
  the installed `tg-webproxy-tui` without root, or falls back to `go run` from
  the package checkout if the binary is not installed; it does not modify
  services or configuration.
- `tproxy-server` upstream had no license file at the pinned commit. This
  repository does not redistribute its source or binaries; review upstream
  licensing before redistribution or commercial use.

## Reporting a vulnerability

Please use GitHub's private vulnerability reporting / security advisory for this
repository instead of opening a public issue with exploit details or secrets.
Include affected version, reproduction steps, and impact. Do not include real
proxy secrets, links, or hostnames from production.
