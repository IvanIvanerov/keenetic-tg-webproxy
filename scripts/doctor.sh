#!/usr/bin/env bash
# Read-only health check for an installed keenetic-tg-webproxy stack.
#
# Usage:
#   sudo ./scripts/doctor.sh            # local checks
#   sudo ./scripts/doctor.sh --remote   # also check the public KeenDNS hostname
set -euo pipefail

readonly OPT_DIR="/opt/keenetic-tg-webproxy"
readonly ETC_DIR="/etc/keenetic-tg-webproxy"
readonly STATE_DIR="/var/lib/keenetic-tg-webproxy"
readonly SERVICE_USER="tgwebproxy"
readonly UNITS=(tg-ws-proxy-rs.service tproxy-server.service tg-webproxy-ingress.service)

REMOTE=0
while [[ $# -gt 0 ]]; do
	case "$1" in
	--remote)
		REMOTE=1
		shift
		;;
	-h | --help)
		cat <<'EOF'
Usage: sudo ./scripts/doctor.sh [--remote]

Checks binaries, configuration, secrets permissions, systemd services,
loopback health endpoints (including /stats and /metrics), and the local
public site. With --remote it also
checks https://<hostname>/ and runs the end-to-end WEB proxy probe using the
stored client link.

The script is read-only and never prints the proxy secret.
EOF
		exit 0
		;;
	*)
		printf 'error: unknown option: %s (try --help)\n' "$1" >&2
		exit 2
		;;
	esac
done

FAIL=0
WARN=0
ok() {
	printf '  [OK]   %s\n' "$*"
}
warn() {
	printf '  [WARN] %s\n' "$*"
	WARN=$((WARN + 1))
}
fail() {
	printf '  [FAIL] %s\n' "$*"
	FAIL=$((FAIL + 1))
}

section() {
	printf '\n== %s ==\n' "$*"
}

section "Binaries and configuration"
for bin in tg-ws-proxy tproxy-server tg-webproxy-ingress tg-webproxy-tui; do
	if [[ -x "$OPT_DIR/bin/$bin" ]]; then
		ok "$OPT_DIR/bin/$bin"
	else
		fail "missing or not executable: $OPT_DIR/bin/$bin"
	fi
done

for f in config.json profiles.json ingress.env tg-ws-proxy-rs.env token.key; do
	if [[ -f "$ETC_DIR/$f" ]]; then
		ok "$ETC_DIR/$f"
	else
		fail "missing: $ETC_DIR/$f"
	fi
done

if [[ -f "$ETC_DIR/config.json" && -x "$OPT_DIR/bin/tproxy-server" ]]; then
	if "$OPT_DIR/bin/tproxy-server" -config "$ETC_DIR/config.json" -check >/dev/null 2>&1; then
		ok "tproxy-server accepts config.json"
	else
		fail "tproxy-server rejected config.json"
	fi
fi

section "Secrets and permissions"
if [[ -f "$ETC_DIR/token.key" ]]; then
	size="$(stat -c %s "$ETC_DIR/token.key")"
	mode="$(stat -c %a "$ETC_DIR/token.key")"
	owner="$(stat -c %U:%G "$ETC_DIR/token.key")"
	if [[ "$size" -eq 32 ]]; then
		ok "token.key is 32 bytes"
	else
		fail "token.key is $size bytes (expected 32)"
	fi
	if [[ "$mode" == "600" ]]; then
		ok "token.key mode is 600"
	else
		fail "token.key mode is $mode (expected 600)"
	fi
	if [[ "$owner" == "$SERVICE_USER:$SERVICE_USER" ]]; then
		ok "token.key owner is $owner"
	else
		warn "token.key owner is $owner (expected $SERVICE_USER:$SERVICE_USER)"
	fi
fi

if [[ -f "$ETC_DIR/profiles.json" ]]; then
	mode="$(stat -c %a "$ETC_DIR/profiles.json")"
	owner="$(stat -c %U:%G "$ETC_DIR/profiles.json")"
	if [[ "$mode" == "600" ]]; then
		ok "profiles.json mode is 600"
	else
		fail "profiles.json mode is $mode (expected 600)"
	fi
	if [[ "$owner" == "$SERVICE_USER:$SERVICE_USER" ]]; then
		ok "profiles.json owner is $owner"
	else
		warn "profiles.json owner is $owner (expected $SERVICE_USER:$SERVICE_USER)"
	fi
fi

for f in ingress.env tg-ws-proxy-rs.env tg-webproxy-link.txt; do
	if [[ -f "$ETC_DIR/$f" ]]; then
		mode="$(stat -c %a "$ETC_DIR/$f")"
		if [[ "$mode" == "600" ]]; then
			ok "$f mode is 600"
		else
			fail "$f mode is $mode (expected 600)"
		fi
	fi
done

section "Systemd services"
if command -v systemctl >/dev/null 2>&1; then
	for unit in "${UNITS[@]}"; do
		if systemctl is-active --quiet "$unit"; then
			ok "$unit is active"
		else
			fail "$unit is not active"
		fi
		enabled="$(systemctl is-enabled "$unit" 2>/dev/null || true)"
		if [[ "$enabled" == "enabled" ]]; then
			ok "$unit is enabled"
		else
			warn "$unit is not enabled (state: ${enabled:-unknown})"
		fi
	done
else
	warn "systemctl not found; skipping service checks"
fi

LISTEN="0.0.0.0:8004"
ADMIN_LISTEN="127.0.0.1:8084"
PUBLIC_HOST=""
if [[ -f "$ETC_DIR/ingress.env" ]]; then
	# shellcheck disable=SC1091
	source "$ETC_DIR/ingress.env"
	LISTEN="${LISTEN:-0.0.0.0:8004}"
	ADMIN_LISTEN="${ADMIN_LISTEN:-127.0.0.1:8084}"
	PUBLIC_HOST="${PUBLIC_HOSTNAME:-}"
fi

section "Health endpoints"
if curl -fsS --max-time 3 "http://$ADMIN_LISTEN/healthz" >/dev/null 2>&1; then
	ok "ingress /healthz at $ADMIN_LISTEN"
else
	fail "ingress /healthz is not answering at $ADMIN_LISTEN"
fi
if curl -fsS --max-time 3 "http://$ADMIN_LISTEN/readyz" >/dev/null 2>&1; then
	ok "ingress /readyz at $ADMIN_LISTEN"
else
	fail "ingress /readyz returns not ready (check tproxy-server and tg-ws-proxy-rs)"
fi
if curl -fsS --max-time 3 "http://$ADMIN_LISTEN/stats" 2>/dev/null | grep -q '"schema_version":1'; then
	ok "ingress /stats at $ADMIN_LISTEN (monitoring schema 1)"
else
	fail "ingress /stats is not returning a valid monitoring snapshot"
fi
if curl -fsS --max-time 3 -o /dev/null "http://$ADMIN_LISTEN/metrics" 2>/dev/null; then
	ok "ingress /metrics at $ADMIN_LISTEN"
else
	fail "ingress /metrics is not answering"
fi

listen_port="${LISTEN##*:}"
listen_host="${LISTEN%:*}"
if [[ "$listen_host" == "0.0.0.0" || -z "$listen_host" ]]; then
	probe_host="127.0.0.1"
elif [[ "$listen_host" == "[::]" || "$listen_host" == "::" ]]; then
	probe_host="[::1]"
else
	probe_host="$listen_host"
fi

section "Local public site"
if [[ -n "$PUBLIC_HOST" ]]; then
	code="$(curl -sS --max-time 5 -H "Host: $PUBLIC_HOST" -o /dev/null -w '%{http_code}' \
		"http://$probe_host:$listen_port/" 2>/dev/null || true)"
	if [[ "$code" == "200" ]]; then
		ok "GET / with Host: $PUBLIC_HOST returns 200"
	else
		fail "GET / with Host: $PUBLIC_HOST returns ${code:-no response}"
	fi
else
	warn "PUBLIC_HOSTNAME not found in $ETC_DIR/ingress.env"
fi

if [[ -f "$STATE_DIR/site/index.html" ]]; then
	ok "public site exists at $STATE_DIR/site"
else
	warn "public site missing at $STATE_DIR/site"
fi

if [[ "$REMOTE" -eq 1 ]]; then
	section "Remote checks through KeenDNS"
	LINK_FILE="$ETC_DIR/tg-webproxy-link.txt"
	if [[ -z "$PUBLIC_HOST" && -f "$LINK_FILE" ]]; then
		PUBLIC_HOST="$(sed -n 's/.*server=\([^&]*\).*/\1/p' "$LINK_FILE" | head -n 1)"
	fi
	if [[ -n "$PUBLIC_HOST" ]]; then
		code="$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "https://$PUBLIC_HOST/" 2>/dev/null || true)"
		if [[ "$code" == "200" ]]; then
			ok "https://$PUBLIC_HOST/ returns 200"
		else
			fail "https://$PUBLIC_HOST/ returns ${code:-no response}"
		fi

		if [[ -f "$LINK_FILE" && -f "$(dirname "$0")/../tools/webproxy_probe.py" ]]; then
			if python3 -c 'import cryptography' >/dev/null 2>&1; then
				secret="$(sed -n 's/.*secret=\([^&]*\).*/\1/p' "$LINK_FILE" | head -n 1)"
				if [[ -n "$secret" ]]; then
					if printf '%s\n' "$secret" | python3 "$(dirname "$0")/../tools/webproxy_probe.py" \
						"$PUBLIC_HOST" - 1 2 3 4 5 -1 -2 -3 -4 -5 >/dev/null 2>&1; then
						ok "WEB proxy E2E probe passed (DCs 1-5 and media -1..-5)"
					else
						fail "WEB proxy E2E probe failed (run tools/webproxy_probe.py manually for details)"
					fi
				fi
			else
				warn "python3 cryptography is not installed; skipping E2E probe"
			fi
		else
			warn "tools/webproxy_probe.py not found next to scripts/; run it from the repository"
		fi
	else
		warn "could not determine public hostname; skipping remote checks"
	fi
fi

printf '\nSummary: %d failed, %d warning(s)\n' "$FAIL" "$WARN"
if [[ "$FAIL" -gt 0 ]]; then
	exit 1
fi
