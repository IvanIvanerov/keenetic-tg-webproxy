#!/usr/bin/env bash
# Install / upgrade keenetic-tg-webproxy on a systemd host.
#
# Layout:
#   /opt/keenetic-tg-webproxy/bin/       binaries
#   /etc/keenetic-tg-webproxy/           config, profiles, secrets, env files
#   /var/lib/keenetic-tg-webproxy/site/  public static site (can be replaced)
set -euo pipefail
umask 077

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
readonly REPO_DIR
readonly OPT_DIR="/opt/keenetic-tg-webproxy"
readonly ETC_DIR="/etc/keenetic-tg-webproxy"
readonly STATE_DIR="/var/lib/keenetic-tg-webproxy"
readonly SITE_DIR="$STATE_DIR/site"
readonly UNIT_DIR="/etc/systemd/system"
readonly SERVICE_USER="tgwebproxy"
readonly UNITS=(tg-ws-proxy-rs.service tproxy-server.service tg-webproxy-ingress.service)

readonly VERSION="${VERSION:-0.2.0}"
readonly PINNED_TGWSPROXY_VERSION="2.9.1"
readonly PINNED_TGWSPROXY_SHA256="cb8ec03bf68480239adea15d5abdb52f86d60b3f4049b370ec30ea5f3ce8fc80"
readonly PINNED_TPROXY_COMMIT="c8adb8b7c6b7fc46c12ae3acb68be9070c26a8e8"

HOSTNAME_ARG=""
LISTEN="0.0.0.0:8004"
HTTP_BACKEND="127.0.0.1:8082"
RAW_BACKEND="127.0.0.1:18004"
ADMIN_LISTEN="127.0.0.1:8084"
TPROXY_ADMIN_LISTEN="127.0.0.1:8083"
SITE_SRC=""
SITE_SRC_EXPLICIT=0
SECRET=""
TGWSPROXY_VERSION="$PINNED_TGWSPROXY_VERSION"
TGWSPROXY_SHA256=""
TGWSPROXY_SHA_EXPLICIT=0
TPROXY_COMMIT="$PINNED_TPROXY_COMMIT"
TGWSPROXY_BIN=""
TPROXY_BIN=""
INGRESS_BIN=""
TUI_BIN=""
NO_START=0
TMP_DIR=""

usage() {
	cat <<'EOF'
Usage: sudo ./scripts/install.sh --hostname HOSTNAME [options]

Required:
  --hostname HOST            public DNS hostname (lowercase ASCII, e.g. proxy.example.com)

Ingress and ports:
  --listen ADDR              listen address for HTTP/WebSocket + raw MTProto
                             (default: 0.0.0.0:8004; KeenDNS forwards to this port)
  --http-backend ADDR        loopback address of tproxy-server (default: 127.0.0.1:8082)
  --raw-backend ADDR         loopback address of tg-ws-proxy-rs (default: 127.0.0.1:18004)
  --admin-listen ADDR        loopback address for ingress /healthz and /readyz
                             (default: 127.0.0.1:8084)

Options:
  --site-dir DIR             static site directory to install (must contain index.html)
                             default: examples/site; existing site is kept on reinstall
  --secret HEX               existing 32-hex MTProto secret (default: reuse or generate)
  --tg-ws-proxy-version VER  tg-ws-proxy-rs release version (default: 2.9.1)
  --tg-ws-proxy-sha256 HEX   SHA-256 of the release tarball (required when changing version)
  --tproxy-server-commit SHA upstream tproxy-server commit to build (default: pinned)
  --tg-ws-proxy-bin PATH     use a prebuilt tg-ws-proxy binary instead of downloading
  --tproxy-server-bin PATH   use a prebuilt tproxy-server binary instead of building
  --ingress-bin PATH         use a prebuilt tg-webproxy-ingress binary instead of building
  --tui-bin PATH             use a prebuilt tg-webproxy-tui binary instead of building
  --no-start                 install files and units, but do not enable/start services
  -h, --help                 show this help
EOF
}

die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

note() {
	printf '==> %s\n' "$*"
}

cleanup() {
	if [[ -n "$TMP_DIR" && -d "$TMP_DIR" ]]; then
		rm -rf "$TMP_DIR"
	fi
}
trap cleanup EXIT

need_value() {
	[[ $# -ge 2 && -n "$2" ]] || die "option $1 requires a value"
}

while [[ $# -gt 0 ]]; do
	case "$1" in
	--hostname)
		need_value "$@"
		HOSTNAME_ARG="$2"
		shift 2
		;;
	--listen)
		need_value "$@"
		LISTEN="$2"
		shift 2
		;;
	--http-backend)
		need_value "$@"
		HTTP_BACKEND="$2"
		shift 2
		;;
	--raw-backend)
		need_value "$@"
		RAW_BACKEND="$2"
		shift 2
		;;
	--admin-listen)
		need_value "$@"
		ADMIN_LISTEN="$2"
		shift 2
		;;
	--site-dir)
		need_value "$@"
		SITE_SRC="$2"
		SITE_SRC_EXPLICIT=1
		shift 2
		;;
	--secret)
		need_value "$@"
		SECRET="$2"
		shift 2
		;;
	--tg-ws-proxy-version)
		need_value "$@"
		TGWSPROXY_VERSION="$2"
		shift 2
		;;
	--tg-ws-proxy-sha256)
		need_value "$@"
		TGWSPROXY_SHA256="$2"
		TGWSPROXY_SHA_EXPLICIT=1
		shift 2
		;;
	--tproxy-server-commit)
		need_value "$@"
		TPROXY_COMMIT="$2"
		shift 2
		;;
	--tg-ws-proxy-bin)
		need_value "$@"
		TGWSPROXY_BIN="$2"
		shift 2
		;;
	--tproxy-server-bin)
		need_value "$@"
		TPROXY_BIN="$2"
		shift 2
		;;
	--ingress-bin)
		need_value "$@"
		INGRESS_BIN="$2"
		shift 2
		;;
	--tui-bin)
		need_value "$@"
		TUI_BIN="$2"
		shift 2
		;;
	--no-start)
		NO_START=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "unknown option: $1 (try --help)"
		;;
	esac
done

[[ ${EUID} -eq 0 ]] || die "run as root (sudo $0 ...)"
command -v systemctl >/dev/null 2>&1 || die "systemd is required"
command -v curl >/dev/null 2>&1 || die "curl is required"
command -v install >/dev/null 2>&1 || die "install (coreutils) is required"

validate_hostname() {
	local host=$1
	[[ -n "$host" && ${#host} -le 253 ]] || return 1
	[[ "$host" != *.* || "$host" == *. ]] && return 1
	[[ "$host" =~ ^[0-9.]+$ ]] && return 1
	[[ "$host" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$ ]] || return 1
	return 0
}

validate_host_port() {
	local name=$1 value=$2 host port
	[[ "$value" == *:* ]] || die "$name: expected host:port, got '$value'"
	host="${value%:*}"
	port="${value##*:}"
	[[ "$port" =~ ^[0-9]{1,5}$ ]] || die "$name: invalid port in '$value'"
	port=$((10#$port))
	((port >= 1024 && port <= 65535)) || die "$name: port must be between 1024 and 65535"
	if [[ "$host" =~ ^\[[0-9A-Fa-f:]+\]$ ]]; then
		host="${host:1:${#host}-2}"
		[[ "$host" == *:* ]] || die "$name: invalid IPv6 address in '$value'"
	elif [[ "$host" =~ ^[0-9.]+$ ]]; then
		[[ "$host" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || die "$name: invalid IPv4 address in '$value'"
	else
		die "$name: expected an IP address or [IPv6]:port, got '$value'"
	fi
}

require_loopback() {
	local name=$1 value=$2 host
	host="${value%:*}"
	[[ "$host" == "127.0.0.1" ]] || die "$name: must use loopback 127.0.0.1, got '$value'"
}

port_of() {
	local value=$1 port
	port="${value##*:}"
	printf '%s\n' "$((10#$port))"
}

validate_hostname "$HOSTNAME_ARG" || die "--hostname must be a lowercase ASCII DNS name with at least two labels (e.g. proxy.example.com)"
validate_host_port "--listen" "$LISTEN"
validate_host_port "--http-backend" "$HTTP_BACKEND"
validate_host_port "--raw-backend" "$RAW_BACKEND"
validate_host_port "--admin-listen" "$ADMIN_LISTEN"
validate_host_port "tproxy admin listen" "$TPROXY_ADMIN_LISTEN"
require_loopback "--http-backend" "$HTTP_BACKEND"
require_loopback "--raw-backend" "$RAW_BACKEND"
require_loopback "--admin-listen" "$ADMIN_LISTEN"

declare -A seen_ports=()
for item in "listen:$LISTEN" "http-backend:$HTTP_BACKEND" "raw-backend:$RAW_BACKEND" \
	"tproxy-admin:$TPROXY_ADMIN_LISTEN" "ingress-admin:$ADMIN_LISTEN"; do
	name="${item%%:*}"
	value="${item#*:}"
	port="$(port_of "$value")"
	[[ -z "${seen_ports[$port]:-}" ]] || die "port conflict: $name and ${seen_ports[$port]} both use port $port"
	seen_ports[$port]="$name"
done
unset seen_ports

if [[ -n "$SECRET" ]]; then
	SECRET="$(printf '%s' "$SECRET" | tr '[:upper:]' '[:lower:]')"
	[[ "$SECRET" =~ ^[0-9a-f]{32}$ ]] || die "--secret must be exactly 32 hexadecimal characters"
fi

if [[ "$TGWSPROXY_SHA_EXPLICIT" -eq 0 ]]; then
	if [[ "$TGWSPROXY_VERSION" == "$PINNED_TGWSPROXY_VERSION" ]]; then
		TGWSPROXY_SHA256="$PINNED_TGWSPROXY_SHA256"
	else
		[[ -n "$TGWSPROXY_BIN" ]] || die "--tg-ws-proxy-sha256 is required when changing --tg-ws-proxy-version (or pass --tg-ws-proxy-bin)"
	fi
fi
if [[ -n "$TGWSPROXY_SHA256" ]]; then
	TGWSPROXY_SHA256="$(printf '%s' "$TGWSPROXY_SHA256" | tr '[:upper:]' '[:lower:]')"
	[[ "$TGWSPROXY_SHA256" =~ ^[0-9a-f]{64}$ ]] || die "--tg-ws-proxy-sha256 must be 64 hexadecimal characters"
fi
[[ "$TPROXY_COMMIT" =~ ^[0-9a-f]{40}$ ]] || die "--tproxy-server-commit must be a full 40-hex git commit"

if [[ "$SITE_SRC_EXPLICIT" -eq 1 ]]; then
	[[ -d "$SITE_SRC" ]] || die "site directory not found: $SITE_SRC"
else
	SITE_SRC="$REPO_DIR/examples/site"
fi
[[ -f "$SITE_SRC/index.html" ]] || die "site directory must contain index.html: $SITE_SRC"

for binary_opt in "$TGWSPROXY_BIN" "$TPROXY_BIN" "$INGRESS_BIN" "$TUI_BIN"; do
	if [[ -n "$binary_opt" ]]; then
		[[ -f "$binary_opt" && -x "$binary_opt" ]] || die "prebuilt binary is not executable: $binary_opt"
	fi
done

need_go() {
	command -v go >/dev/null 2>&1 || die "go (1.22 or newer) is required to build $1; install Go or pass a prebuilt binary"
}

RAW_HOST="${RAW_BACKEND%:*}"
RAW_PORT="${RAW_BACKEND##*:}"
LISTEN_HOST="${LISTEN%:*}"
LISTEN_PORT="$(port_of "$LISTEN")"
if [[ "$LISTEN_HOST" == "0.0.0.0" || "$LISTEN_HOST" == "" ]]; then
	LOCAL_PROBE_HOST="127.0.0.1"
elif [[ "$LISTEN_HOST" == "[::]" || "$LISTEN_HOST" == "::" ]]; then
	LOCAL_PROBE_HOST="[::1]"
elif [[ "$LISTEN_HOST" == \[*\] ]]; then
	LOCAL_PROBE_HOST="$LISTEN_HOST"
else
	LOCAL_PROBE_HOST="$LISTEN_HOST"
fi

TMP_DIR="$(mktemp -d /tmp/keenetic-tg-webproxy.XXXXXX)"
chmod 0700 "$TMP_DIR"

if ! getent group "$SERVICE_USER" >/dev/null 2>&1; then
	groupadd --system "$SERVICE_USER"
fi
if ! id -u "$SERVICE_USER" >/dev/null 2>&1; then
	NOLOGIN="$(command -v nologin || true)"
	[[ -n "$NOLOGIN" ]] || NOLOGIN="/usr/sbin/nologin"
	useradd --system --gid "$SERVICE_USER" --home-dir "$STATE_DIR" --no-create-home --shell "$NOLOGIN" "$SERVICE_USER"
fi

install -d -m 0755 -o root -g root "$OPT_DIR" "$OPT_DIR/bin" "$ETC_DIR" "$STATE_DIR"

# --- tg-ws-proxy-rs (MTProto over WebSocket backend) -------------------------
note "Installing tg-ws-proxy-rs"
if [[ -n "$TGWSPROXY_BIN" ]]; then
	TGWSPROXY_SRC="$TGWSPROXY_BIN"
else
	[[ "$(uname -m)" == "x86_64" ]] || die "the pinned tg-ws-proxy-rs release is x86_64 only; pass --tg-ws-proxy-bin for this architecture"
	command -v tar >/dev/null 2>&1 || die "tar is required"
	command -v sha256sum >/dev/null 2>&1 || die "sha256sum is required"
	TGWSPROXY_URL="https://github.com/valnesfjord/tg-ws-proxy-rs/releases/download/v${TGWSPROXY_VERSION}/tg-ws-proxy-x86_64-unknown-linux-musl.tar.gz"
	curl -fsSL --retry 3 --proto '=https' -o "$TMP_DIR/tg-ws-proxy.tar.gz" "$TGWSPROXY_URL" ||
		die "failed to download $TGWSPROXY_URL"
	printf '%s  %s\n' "$TGWSPROXY_SHA256" "$TMP_DIR/tg-ws-proxy.tar.gz" | sha256sum -c - >/dev/null ||
		die "SHA-256 mismatch for tg-ws-proxy-rs release tarball"
	mkdir -p "$TMP_DIR/tgws"
	tar --no-same-owner -xzf "$TMP_DIR/tg-ws-proxy.tar.gz" -C "$TMP_DIR/tgws"
	[[ -f "$TMP_DIR/tgws/tg-ws-proxy" ]] || die "tg-ws-proxy binary not found in release tarball"
	TGWSPROXY_SRC="$TMP_DIR/tgws/tg-ws-proxy"
fi
install -m 0755 -o root -g root "$TGWSPROXY_SRC" "$OPT_DIR/bin/tg-ws-proxy"

# --- tproxy-server (upstream WEB proxy relay) --------------------------------
note "Installing tproxy-server"
if [[ -n "$TPROXY_BIN" ]]; then
	TPROXY_SRC="$TPROXY_BIN"
else
	need_go "tproxy-server"
	command -v git >/dev/null 2>&1 || die "git is required to fetch tproxy-server; install git or pass --tproxy-server-bin"
	git clone --quiet https://github.com/telegramdesktop/tproxy-server.git "$TMP_DIR/tproxy-src" ||
		die "failed to clone tproxy-server"
	git -C "$TMP_DIR/tproxy-src" -c advice.detachedHead=false checkout --quiet "$TPROXY_COMMIT" ||
		die "failed to checkout tproxy-server commit $TPROXY_COMMIT"
	ACTUAL_COMMIT="$(git -C "$TMP_DIR/tproxy-src" rev-parse HEAD)"
	[[ "$ACTUAL_COMMIT" == "$TPROXY_COMMIT" ]] || die "tproxy-server commit mismatch: got $ACTUAL_COMMIT"
	(
		cd "$TMP_DIR/tproxy-src"
		CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags "-s -w" -o "$TMP_DIR/tproxy-server" ./cmd/tproxy-server
	) || die "failed to build tproxy-server (Go 1.22+ is required)"
	TPROXY_SRC="$TMP_DIR/tproxy-server"
fi
install -m 0755 -o root -g root "$TPROXY_SRC" "$OPT_DIR/bin/tproxy-server"

# --- tg-webproxy-ingress (HTTP/WS + raw MTProto demultiplexer) ---------------
note "Installing tg-webproxy-ingress"
if [[ -n "$INGRESS_BIN" ]]; then
	INGRESS_SRC="$INGRESS_BIN"
else
	need_go "tg-webproxy-ingress"
	(
		cd "$REPO_DIR"
		CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
			-o "$TMP_DIR/tg-webproxy-ingress" ./cmd/tg-webproxy-ingress
	) || die "failed to build tg-webproxy-ingress (Go 1.22+ is required)"
	INGRESS_SRC="$TMP_DIR/tg-webproxy-ingress"
fi
install -m 0755 -o root -g root "$INGRESS_SRC" "$OPT_DIR/bin/tg-webproxy-ingress"

# --- tg-webproxy-tui (terminal monitoring dashboard) --------------------------
note "Installing tg-webproxy-tui"
if [[ -n "$TUI_BIN" ]]; then
	TUI_SRC="$TUI_BIN"
else
	need_go "tg-webproxy-tui"
	(
		cd "$REPO_DIR"
		CGO_ENABLED=0 GOTOOLCHAIN=local go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
			-o "$TMP_DIR/tg-webproxy-tui" ./cmd/tg-webproxy-tui
	) || die "failed to build tg-webproxy-tui (Go 1.22+ is required)"
	TUI_SRC="$TMP_DIR/tg-webproxy-tui"
fi
install -m 0755 -o root -g root "$TUI_SRC" "$OPT_DIR/bin/tg-webproxy-tui"

# --- secrets ------------------------------------------------------------------
gen_hex() {
	local bytes=$1
	head -c "$bytes" /dev/urandom | od -An -tx1 | tr -d ' \n'
}

ENV_FILE="$ETC_DIR/tg-ws-proxy-rs.env"
if [[ -z "$SECRET" ]]; then
	if [[ -f "$ENV_FILE" ]]; then
		EXISTING_SECRET="$(sed -n 's/^TG_SECRET=//p' "$ENV_FILE" | head -n 1 | tr '[:upper:]' '[:lower:]')"
		if [[ "$EXISTING_SECRET" =~ ^[0-9a-f]{32}$ ]]; then
			SECRET="$EXISTING_SECRET"
			note "Reusing existing MTProto secret"
		fi
	fi
fi
if [[ -z "$SECRET" ]]; then
	SECRET="$(gen_hex 16)"
	note "Generated a new MTProto secret"
fi

TOKEN_KEY="$ETC_DIR/token.key"
if [[ -f "$TOKEN_KEY" && "$(stat -c %s "$TOKEN_KEY" 2>/dev/null || echo 0)" -eq 32 ]]; then
	chown "$SERVICE_USER:$SERVICE_USER" "$TOKEN_KEY"
	chmod 0600 "$TOKEN_KEY"
else
	head -c 32 /dev/urandom >"$TMP_DIR/token.key"
	install -m 0600 -o "$SERVICE_USER" -g "$SERVICE_USER" "$TMP_DIR/token.key" "$TOKEN_KEY"
fi

render_template() {
	local src=$1 dest=$2 mode=$3 owner=$4 group=$5
	shift 5
	local tmp pair key value
	tmp="$TMP_DIR/template.$(basename "$dest")"
	cp "$src" "$tmp"
	for pair in "$@"; do
		key="${pair%%=*}"
		value="${pair#*=}"
		sed -i "s|__${key}__|${value}|g" "$tmp"
	done
	if grep -q '__[A-Z_]*__' "$tmp"; then
		die "unreplaced placeholder in template for $(basename "$dest")"
	fi
	install -m "$mode" -o "$owner" -g "$group" "$tmp" "$dest"
}

# --- public site --------------------------------------------------------------
if [[ "$SITE_SRC_EXPLICIT" -eq 1 || ! -f "$SITE_DIR/index.html" ]]; then
	rm -rf "$SITE_DIR"
	install -d -m 0755 -o root -g root "$SITE_DIR"
	cp -a "$SITE_SRC/." "$SITE_DIR/"
	find "$SITE_DIR" -type d -exec chmod 0755 {} +
	find "$SITE_DIR" -type f -exec chmod 0644 {} +
	chown -R root:root "$SITE_DIR"
	note "Installed public site into $SITE_DIR"
else
	note "Keeping existing public site in $SITE_DIR"
	chmod -R u=rwX,go=rX "$SITE_DIR"
fi

# --- configuration ------------------------------------------------------------
note "Writing configuration"
render_template "$REPO_DIR/deploy/config.json.tmpl" "$ETC_DIR/config.json" 0644 root root \
	"PUBLIC_HOSTNAME=$HOSTNAME_ARG" \
	"TPROXY_LISTEN=$HTTP_BACKEND" \
	"TPROXY_ADMIN_LISTEN=$TPROXY_ADMIN_LISTEN" \
	"PUBLIC_DIR=$SITE_DIR" \
	"TOKEN_KEY=$TOKEN_KEY" \
	"PROFILES_FILE=$ETC_DIR/profiles.json"

render_template "$REPO_DIR/deploy/profiles.json.tmpl" "$ETC_DIR/profiles.json" 0600 "$SERVICE_USER" "$SERVICE_USER" \
	"PROFILE_SECRET=dd${SECRET}" \
	"RAW_BACKEND=$RAW_BACKEND"

render_template "$REPO_DIR/deploy/ingress.env.tmpl" "$ETC_DIR/ingress.env" 0600 root root \
	"LISTEN=$LISTEN" \
	"PUBLIC_HOSTNAME=$HOSTNAME_ARG" \
	"HTTP_BACKEND=$HTTP_BACKEND" \
	"RAW_BACKEND=$RAW_BACKEND" \
	"ADMIN_LISTEN=$ADMIN_LISTEN"

render_template "$REPO_DIR/deploy/tg-ws-proxy-rs.env.tmpl" "$ENV_FILE" 0600 root root \
	"TG_SECRET=$SECRET" \
	"RAW_HOST=$RAW_HOST" \
	"RAW_PORT=$RAW_PORT"

"$OPT_DIR/bin/tproxy-server" -config "$ETC_DIR/config.json" -check ||
	die "tproxy-server rejected the generated configuration"

# --- systemd units ------------------------------------------------------------
note "Installing systemd units"
for unit in "${UNITS[@]}"; do
	install -m 0644 -o root -g root "$REPO_DIR/deploy/$unit" "$UNIT_DIR/$unit"
done
systemctl daemon-reload

LINK="tg://webproxy?server=${HOSTNAME_ARG}&secret=dd${SECRET}"
LINK_FILE="$ETC_DIR/tg-webproxy-link.txt"
printf '%s\n' "$LINK" >"$TMP_DIR/link.txt"
install -m 0600 -o root -g root "$TMP_DIR/link.txt" "$LINK_FILE"

if [[ "$NO_START" -eq 0 ]]; then
	note "Enabling and starting services"
	systemctl enable "${UNITS[@]}" >/dev/null
	systemctl restart "${UNITS[@]}"

	wait_ok=0
	for ((attempt = 0; attempt < 40; attempt++)); do
		if curl -fsS --max-time 2 -o /dev/null "http://$ADMIN_LISTEN/healthz" &&
			curl -fsS --max-time 2 -o /dev/null "http://$ADMIN_LISTEN/readyz" &&
			curl -fsS --max-time 3 -H "Host: $HOSTNAME_ARG" -o /dev/null "http://$LOCAL_PROBE_HOST:$LISTEN_PORT/"; then
			wait_ok=1
			break
		fi
		sleep 0.25
	done
	if [[ "$wait_ok" -ne 1 ]]; then
		printf 'error: services did not become healthy\n' >&2
		printf 'Check: journalctl -u tg-ws-proxy-rs -u tproxy-server -u tg-webproxy-ingress -n 100\n' >&2
		exit 1
	fi
fi

cat <<EOF

Installed successfully.

Proxy link:   $LINK
Proxy server: $HOSTNAME_ARG
Proxy secret: dd$SECRET
Link file:    $LINK_FILE

Monitoring TUI: $OPT_DIR/bin/tg-webproxy-tui
  (or: npx github:IvanIvanerov/keenetic-tg-webproxy tui; snapshot: tg-webproxy-tui --once)

Services: ${UNITS[*]}
  ingress listens on $LISTEN; KeenDNS HTTP proxy for $HOSTNAME_ARG must forward
  https://$HOSTNAME_ARG (port 443, terminated by KeenDNS) to this host's LAN
  address on port $LISTEN_PORT.

Keep the secret private: anyone with it can use your relay.
EOF
