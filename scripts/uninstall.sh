#!/usr/bin/env bash
# Stop and remove keenetic-tg-webproxy services, binaries, config, and user.
# The public site under /var/lib/keenetic-tg-webproxy is kept unless --purge.
set -euo pipefail
umask 077

readonly OPT_DIR="/opt/keenetic-tg-webproxy"
readonly ETC_DIR="/etc/keenetic-tg-webproxy"
readonly STATE_DIR="/var/lib/keenetic-tg-webproxy"
readonly UNIT_DIR="/etc/systemd/system"
readonly SERVICE_USER="tgwebproxy"
readonly UNITS=(tg-ws-proxy-rs.service tproxy-server.service tg-webproxy-ingress.service)

PURGE=0

usage() {
	cat <<'EOF'
Usage: sudo ./scripts/uninstall.sh [--purge]

Stops and disables the services, removes systemd units, binaries, and
configuration (including secrets). The public site directory is preserved
unless --purge is given. With --purge the service user is removed as well.
EOF
}

while [[ $# -gt 0 ]]; do
	case "$1" in
	--purge)
		PURGE=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		printf 'error: unknown option: %s (try --help)\n' "$1" >&2
		exit 2
		;;
	esac
done

[[ ${EUID} -eq 0 ]] || {
	printf 'error: run as root (sudo %s)\n' "$0" >&2
	exit 1
}

if command -v systemctl >/dev/null 2>&1; then
	systemctl disable --now "${UNITS[@]}" >/dev/null 2>&1 || true
fi

for unit in "${UNITS[@]}"; do
	rm -f "$UNIT_DIR/$unit"
done
if command -v systemctl >/dev/null 2>&1; then
	systemctl daemon-reload >/dev/null 2>&1 || true
fi

rm -rf "$OPT_DIR" "$ETC_DIR"

if [[ "$PURGE" -eq 1 ]]; then
	rm -rf "$STATE_DIR"
fi

if id -u "$SERVICE_USER" >/dev/null 2>&1; then
	userdel "$SERVICE_USER" >/dev/null 2>&1 || true
fi
if getent group "$SERVICE_USER" >/dev/null 2>&1; then
	groupdel "$SERVICE_USER" >/dev/null 2>&1 || true
fi

printf 'Removed keenetic-tg-webproxy services, binaries, and configuration.\n'
if [[ "$PURGE" -eq 0 && -d "$STATE_DIR" ]]; then
	printf 'Kept public site directory: %s (use --purge to remove it)\n' "$STATE_DIR"
fi
