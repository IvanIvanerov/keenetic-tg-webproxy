# Troubleshooting

Start with the built-in diagnostic script (read-only, never prints secrets):

```bash
sudo ./scripts/doctor.sh            # local checks
sudo ./scripts/doctor.sh --remote   # also https://<hostname>/ and E2E probe
```

Useful logs and state:

```bash
sudo systemctl status tg-ws-proxy-rs tproxy-server tg-webproxy-ingress
sudo journalctl -u tg-ws-proxy-rs -u tproxy-server -u tg-webproxy-ingress -n 100 --no-pager
sudo ss -tlnp | grep -E ':(8004|8082|8083|8084|18004)\b'
sudo cat /etc/keenetic-tg-webproxy/config.json
# never paste ingress.env, profiles.json, token.key, or the link into issues
```

## Symptom → check → fix

### Installer fails early

- `run as root` — run with `sudo`.
- `systemd is required` / missing `curl` / `install` — install prerequisites.
- `go (1.22 or newer) is required` — install Go 1.22+ or pass prebuilt
  binaries with `--tg-ws-proxy-bin`, `--tproxy-server-bin`, `--ingress-bin`.
- `port conflict` — two listeners share a port; use different `--listen`,
  `--http-backend`, `--raw-backend`, or `--admin-listen` values.
- `the pinned tg-ws-proxy-rs release is x86_64 only` — build/download the
  binary for your architecture and pass `--tg-ws-proxy-bin`.
- `SHA-256 mismatch` — the download was corrupted or upstream changed the
  asset; verify the checksum in `scripts/install.sh` against the release page.

### Services do not start

```bash
sudo journalctl -u tproxy-server -u tg-webproxy-ingress -u tg-ws-proxy-rs -n 100 --no-pager
```

Common causes:

- `token.key` is not 32 bytes or is accessible by group/other — reinstall
  (reuses a valid key) or recreate it as described in
  [OPERATIONS.md](OPERATIONS.md#rotating-the-client-secret).
- `profiles.json` permissions are not `0600` owned by `tgwebproxy` — reinstall
  or `sudo chown tgwebproxy:tgwebproxy ... && sudo chmod 0600 ...`.
- Another process already uses `8004`, `8082`, `8083`, `8084`, or `18004` —
  `ss -tlnp` and adjust flags in `install.sh`.
- `tproxy-server rejected config.json` — run
  `/opt/keenetic-tg-webproxy/bin/tproxy-server -config /etc/keenetic-tg-webproxy/config.json -check`
  and inspect the error. Unknown fields are rejected; do not add `upstream_host`
  (not supported). Re-run the installer to regenerate a valid config.

### `readyz` returns 503

One of the loopback backends is unreachable. `doctor.sh` checks services and
permissions; check `ss -tlnp` for `127.0.0.1:8082` (`tproxy-server`) and
`127.0.0.1:18004` (`tg-ws-proxy-rs`). If you changed one port manually, update
`ingress.env` to match and restart `tg-webproxy-ingress`.

### Public site works, but the client cannot connect

1. Check the public site through KeenDNS:
   `curl -fsS -o /dev/null -w '%{http_code}\n' https://<hostname>/` should be
   `200`. If it is not, KeenDNS is not forwarding to `<LAN-IP>:8004` or the
   ingress is down.
2. Run the E2E probe from the repository:

   ```bash
   read -rsp 'Proxy secret (dd...): ' PROXY_SECRET; echo
   printf '%s\n' "$PROXY_SECRET" | \
     python3 tools/webproxy_probe.py <hostname> - 1 2 3 4 5 -1 -2 -3 -4 -5
   ```

   - `bridge page` fails / 404: the hostname must match exactly (ASCII/IDNA
     lowercase) and the secret must be the full `dd<32 hex>` value. Check that
     the ingress rewrites `Host` to `public_hostname`.
   - `session` fails: check the system clock and `token.key`; re-run
     `doctor.sh`.
   - `websocket carrier` fails: KeenDNS must forward WebSocket upgrades; check
     that the rule is an HTTP proxy (cloud mode), not a redirect or static rule.
   - bridge/session/WS succeed but DC probes fail: `tg-ws-proxy-rs` cannot reach
     Telegram DC WebSocket endpoints. Check its journal and outbound access.
3. If the probe passes but Telegram stays offline, update Telegram Desktop
   (WEB Proxy requires 7.1+) and verify the entry is type **WEB Proxy**, port
   **443**, with the server being the KeenDNS hostname (no scheme, path, or
   port).

### Public site returns 404 or 502

- 404: `/var/lib/keenetic-tg-webproxy/site/index.html` missing, or KeenDNS
  forwards to the wrong port. Reinstall or pass `--site-dir`.
- 502 from `public_upstream`: the local upstream web app is down.
- `config.json` validation fails: regenerate with the installer.

### TUI

| Symptom | Check / fix |
|---|---|
| `error: stdout is not a terminal` | Run the TUI in a real terminal or use `tg-webproxy-tui --once` / `--once --json` for pipes/scripts. |
| `Terminal too small` | Resize to at least 58×14 (80×24 recommended). |
| `status: offline` and connection refused | Check `systemctl status tg-webproxy-ingress tproxy-server tg-ws-proxy-rs`; compare `--ingress` / `--tproxy` values with `LISTEN`/admin ports in `/etc/keenetic-tg-webproxy/ingress.env` (ingress admin `ADMIN_LISTEN`, default `127.0.0.1:8084`; tproxy admin default `127.0.0.1:8083`). |
| `status: degraded`, values marked stale | One data source failed; last good values are kept. Check the error lines on Overview and `journalctl -u tg-webproxy-ingress -n 50`. |
| Sessions tab empty but relay shows live sessions | No WebSocket is currently connected (relay keeps the logical session during reconnect grace), the ingress restarted after the session was created, or a non-WebSocket carrier is configured. Check `tg-webproxy-ingress` uptime and `ss -tnp | grep 8082`. |
| No configured limits in System tab | Pass `--config /etc/keenetic-tg-webproxy/config.json` or make sure the file is readable; `config.json` is root-owned `0644` by default. |
| `tg-webproxy-tui: command not found` | It is installed in `/opt/keenetic-tg-webproxy/bin/` (not in `PATH`). Use the full path or `npx github:IvanIvanerov/keenetic-tg-webproxy tui`. |
| `tg-webproxy-tui` missing after upgrade | Re-run the installer (it builds and installs the TUI), or pass `--tui-bin` with a prebuilt binary. |
| `tg-webproxy-ingress` fails `/stats` check in doctor | The running ingress binary is older than the installed release; re-run `sudo ./scripts/install.sh --hostname ...` to upgrade it. |

### KeenDNS returns 405 / timeout on a classic `tg://proxy` link

Expected. KeenDNS does not pass raw TCP or `CONNECT` from the internet. Use the
WEB Proxy link (`tg://webproxy?...`). On the LAN, `tg://proxy` with the host's
LAN IP and port `8004` still works.

### Direct LAN MTProto probe fails

```bash
sudo sh -c 'set -a; . /etc/keenetic-tg-webproxy/tg-ws-proxy-rs.env; set +a;
  printf "%s\n" "$TG_SECRET" | python3 tools/mtproto_probe.py 127.0.0.1 18004 - 2'
```

- Fails on `18004`: `tg-ws-proxy-rs` is not running, `TG_SECRET` in
  `tg-ws-proxy-rs.env` differs from the client secret, or the process cannot
  reach Telegram DCs.
- Works on `18004` but fails on `<LAN-IP>:8004`: the ingress listen address is
  loopback-only or a firewall blocks port `8004` from the LAN.

### Installer fails health check after restart

The installer waits for `/healthz`, `/readyz`, and `GET /` with the correct
`Host` header. Inspect the journal; usual causes are invalid permissions or a
port already in use. Re-running the installer is safe and preserves the secret,
token key, and public site.

### Secret leaked or link posted publicly

Rotate it immediately:

```bash
sudo ./scripts/install.sh --hostname <hostname> \
  --secret "$(openssl rand -hex 16)"
```

Distribute the new link privately. Rotating `token.key` additionally drops
existing relay sessions.
