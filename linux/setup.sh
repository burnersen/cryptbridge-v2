#!/usr/bin/env bash
# CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
# Copyright (C) 2026 burnersen
# SPDX-License-Identifier: GPL-3.0-only
#
# Turns an Ubuntu or Debian server into a CryptBridge-v2 server: the
# program runs as a service, opens its vaults by itself after every reboot
# (the master password is kept as an encrypted systemd credential), and is
# reached at a host name of your own over HTTPS (Caddy fetches the
# certificate). The page in the browser is the same as on a PC: vaults,
# clouds, accounts, the player; video players such as Infuse use WebDAV.
#
#   browser, Infuse -> https://HOST -> Caddy -> 127.0.0.1:47824 -> cryptbridge-v2.service
#                                                                   -> ~/CryptBridge-v2/NAME (drives)
#
#   sudo bash setup.sh                    set up, or change and update (keeps every answer)
#   sudo cryptbridge-v2-setup             the same once installed
#   sudo cryptbridge-v2-setup update      only the newest program, then a restart
#   sudo cryptbridge-v2-setup master      a new master password for the start after a reboot
#   sudo cryptbridge-v2-setup status      what runs
#   sudo cryptbridge-v2-setup uninstall   remove the service (vaults and clouds stay untouched)
#
# Tested: Ubuntu 24.04 and 26.04, Debian 12 and 13, with or without a desktop.

set -Eeuo pipefail
# Tool output is parsed below; it must not depend on the system language.
export LC_ALL=C

# --- Files and folders ---------------------------------------------------
# CB2_TEST_ROOT moves every system path below a test folder; only the tests
# set it. In real use it is empty.
readonly ROOT="${CB2_TEST_ROOT:-}"
readonly CONF_DIR="$ROOT/etc/cryptbridge-v2"
readonly SETTINGS_FILE="$CONF_DIR/settings"
readonly CREDENTIAL="$CONF_DIR/master.cred"
readonly PAUSED_WEB_SERVERS="$CONF_DIR/paused-web-servers"
readonly PROXY_EXAMPLE_DIR="$CONF_DIR/examples"
readonly BIN="$ROOT/usr/local/bin/cryptbridge-v2"
readonly SELF_INSTALLED="$ROOT/usr/local/sbin/cryptbridge-v2-setup"
readonly UNIT_NAME="cryptbridge-v2.service"
readonly UNIT="$ROOT/etc/systemd/system/$UNIT_NAME"
readonly CADDYFILE="$ROOT/etc/caddy/Caddyfile"
readonly CADDY_SITE="$ROOT/etc/caddy/cryptbridge-v2.caddy"
readonly CADDY_IMPORT="import /etc/caddy/cryptbridge-v2.caddy"
readonly F2B_FILTER="$ROOT/etc/fail2ban/filter.d/cryptbridge-v2.conf"
readonly F2B_JAIL="$ROOT/etc/fail2ban/jail.d/cryptbridge-v2.conf"
readonly LOG_FILE="$ROOT/var/log/cryptbridge-v2-setup.log"
# The server of the first CryptBridge (its own setup.sh).
readonly OLD_CONF_DIR="$ROOT/etc/cryptbridge"
readonly MARKER="# Managed by CryptBridge-v2"

# --- The program ---------------------------------------------------------
readonly RELEASE="${CB2_RELEASE:-https://github.com/burnersen/cryptbridge-v2/releases/latest/download}"
# Where Caddy (or nginx, Apache) hands the requests to: only on this
# computer, never reachable from outside.
readonly REMOTE_ADDR="127.0.0.1:47824"
readonly MIN_MASTER_LENGTH=8 # the same as the program (keyring.MinPasswordLength)
readonly SUPPORTED_SYSTEMS="ubuntu 24.04, ubuntu 26.04, debian 12, debian 13"

# ==========================================================================
# Output and questions
# ==========================================================================

if [[ -t 1 ]]; then
	BOLD=$'\e[1m' GREEN=$'\e[32m' YELLOW=$'\e[33m' RED=$'\e[31m' CYAN=$'\e[36m' RESET=$'\e[0m'
else
	BOLD="" GREEN="" YELLOW="" RED="" CYAN="" RESET=""
fi

step() { printf '\n%s==> %s%s\n' "$BOLD$CYAN" "$*" "$RESET"; }
ok() { printf '%s  ✓ %s%s\n' "$GREEN" "$*" "$RESET"; }
info() { printf '    %s\n' "$*"; }
warn() { printf '%s  ! %s%s\n' "$YELLOW" "$*" "$RESET" >&2; }
die() {
	printf '\n%s  ✗ %s%s\n' "$RED" "$*" "$RESET" >&2
	exit 1
}

trap 'die "Unexpected error in line $LINENO (command: $BASH_COMMAND). Run the setup again: every step can be repeated safely."' ERR

# All questions read from the terminal, so that "curl ... | sudo bash" works.
TTY="${CB2_TTY:-/dev/tty}"

# ask VAR "Question" "default"
ask() {
	local __var="$1" prompt="$2" default="${3:-}" answer
	if [[ -n "$default" ]]; then
		read -r -p "    $prompt [$default]: " answer <"$TTY"
		answer="${answer:-$default}"
	else
		read -r -p "    $prompt: " answer <"$TTY"
	fi
	printf -v "$__var" '%s' "$answer"
}

# ask_secret VAR "Question": the input is not shown
ask_secret() {
	local __var="$1" prompt="$2" answer
	read -r -s -p "    $prompt: " answer <"$TTY"
	printf '\n' >&2
	printf -v "$__var" '%s' "$answer"
}

# confirm "Question" [y|n]: returns 0 for yes
confirm() {
	local prompt="$1" default="${2:-y}" answer hint="[Y/n]"
	[[ "$default" == "n" ]] && hint="[y/N]"
	read -r -p "    $prompt $hint: " answer <"$TTY"
	answer="${answer:-$default}"
	[[ "$answer" =~ ^[YyJj] ]]
}

# choose VAR "Question" default "option 1" "option 2" ...: VAR gets the number
choose() {
	local __var="$1" prompt="$2" default="$3" answer i
	shift 3
	for i in $(seq 1 $#); do info "  $i) ${!i}"; done
	while true; do
		read -r -p "    $prompt [$default]: " answer <"$TTY"
		answer="${answer:-$default}"
		if [[ "$answer" =~ ^[0-9]+$ ]] && ((answer >= 1 && answer <= $#)); then
			printf -v "$__var" '%s' "$answer"
			return
		fi
		warn "Please type a number from 1 to $#."
	done
}

# run_logged "description" command...: keeps long tool output out of sight
run_logged() {
	local description="$1"
	shift
	info "$description …"
	if ! "$@" >>"$LOG_FILE" 2>&1; then
		die "$description failed. Details: $LOG_FILE"
	fi
}

# ==========================================================================
# Basics: root, system, settings, user
# ==========================================================================

require_root() {
	[[ $EUID -eq 0 || -n "$ROOT" ]] && return
	local self
	self="$(readlink -f "$0" 2>/dev/null || true)"
	[[ -f "$self" ]] || die "Please download the script and run it with:  sudo bash setup.sh"
	# Remember the SSH port before sudo drops the environment.
	local ssh_port=""
	[[ -n "${SSH_CONNECTION:-}" ]] && ssh_port="$(awk '{print $4}' <<<"$SSH_CONNECTION")"
	exec sudo CB2_SSH_PORT="$ssh_port" bash "$self" "$@"
}

check_system() {
	[[ -r "$ROOT/etc/os-release" ]] || die "Cannot identify this system (/etc/os-release missing)."
	local ID="" VERSION_ID=""
	# shellcheck disable=SC1091
	. "$ROOT/etc/os-release"
	local system="${ID:-?} ${VERSION_ID:-?}"
	if [[ ", $SUPPORTED_SYSTEMS," != *", $system,"* ]]; then
		warn "This system ($system) has not been tested. Tested: $SUPPORTED_SYSTEMS."
		confirm "Continue anyway?" n || exit 1
	fi
	command -v systemctl >/dev/null || die "systemd is required."
	case "$(uname -m)" in
	x86_64) ARCH="x86_64" ;;
	aarch64) ARCH="aarch64" ;;
	*) die "Unsupported processor: $(uname -m) (x86_64 and aarch64 are supported)" ;;
	esac
	ok "System: $system ($ARCH)"
}

# The answers of the last run. Read back with ".", so every value is
# written with %q (a name can never run as a command). No secrets here.
CB2_USER=""
CB2_HOST=""
CB2_WEB="" # caddy, nginx, apache or none: who answers on ports 80 and 443

load_settings() {
	if [[ -r "$SETTINGS_FILE" ]]; then
		# shellcheck disable=SC1090
		. "$SETTINGS_FILE"
	fi
}

save_settings() {
	install -d -m 0755 "$CONF_DIR"
	{
		echo "$MARKER: the answers of the last setup run (no secrets here)"
		local name
		for name in CB2_USER CB2_HOST CB2_WEB; do
			printf '%s=%q\n' "$name" "${!name}"
		done
	} >"$SETTINGS_FILE"
	chmod 0644 "$SETTINGS_FILE"
}

choose_user() {
	step "User"
	info "The program runs as a normal user of this server: its vaults are folders in that user's home"
	info "(~/CryptBridge-v2/NAME), its settings and keyring in that user's ~/.config and ~/.local/state."
	local default="${CB2_USER:-${SUDO_USER:-}}"
	while true; do
		ask CB2_USER "Linux user the program runs as" "$default"
		if [[ "$CB2_USER" == "root" ]]; then
			warn "Not as root, please: name your normal user (or make one with: adduser NAME)."
			continue
		fi
		if [[ ! "$CB2_USER" =~ ^[a-z_][a-z0-9_.-]*$ ]]; then
			warn "Please type the user's name."
			continue
		fi
		id "$CB2_USER" >/dev/null 2>&1 && break
		warn "User '$CB2_USER' does not exist."
	done
	load_user
	ok "The program runs as $CB2_USER"
}

# load_user: the group, home and folders of the program of CB2_USER.
load_user() {
	CB2_GROUP="$(id -gn "$CB2_USER")"
	CB2_HOME="$(getent passwd "$CB2_USER" | cut -d: -f6)"
	[[ -n "$CB2_HOME" && -d "$ROOT$CB2_HOME" ]] || die "The home folder of $CB2_USER is missing."
	USER_INI="$ROOT$CB2_HOME/.config/cryptbridge-v2/cryptbridge-v2.ini"
	USER_LOG="$ROOT$CB2_HOME/.local/state/cryptbridge-v2/cryptbridge-v2.log"
	USER_KEYRING="$ROOT$CB2_HOME/.local/state/cryptbridge-v2/keyring.json"
	USER_AUTOSTART="$ROOT$CB2_HOME/.config/autostart/cryptbridge-v2.desktop"
}

# as_user command...: runs as the user of the program
as_user() {
	if [[ -n "$ROOT" ]]; then
		"$@"
	else
		runuser -u "$CB2_USER" -- "$@"
	fi
}

# ==========================================================================
# Host name and ports 80 and 443
# ==========================================================================

public_ipv4() {
	ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") print $(i + 1)}'
}

# public_dns_ipv4 HOST: the IPv4 addresses of HOST in the PUBLIC DNS, which
# is what Let's Encrypt sees (the server's own /etc/hosts maps its name to
# 127.0.1.1, and the provider's resolver may fail).
public_dns_ipv4() {
	curl -fsS --max-time 10 -H 'accept: application/dns-json' \
		"https://1.1.1.1/dns-query?name=$1&type=A" 2>/dev/null |
		grep -o '"type":1,"TTL":[0-9]*,"data":"[0-9.]*"' | sed 's/.*"data":"//; s/"$//'
}

# valid_host NAME: a host name such as vault.example.org (no IP address,
# no scheme, no port).
valid_host() {
	[[ "$1" =~ ^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$ ]]
}

choose_host() {
	step "Host name of this server"
	info "Browsers and video players reach this server at a name of your own, over HTTPS; the"
	info "certificate comes free from Let's Encrypt. The name must point to this server (an A record"
	info "of your domain, or a free name from duckdns.org set to this server's IP)."
	info "Host names of your provider (…contaboserver.net and the like) often do NOT work: all of its"
	info "customers share one Let's Encrypt limit."
	local mine resolved
	mine="$(public_ipv4 || true)"
	while true; do
		# No suggestion on the first run: every server has its own name.
		ask CB2_HOST "Host name (for example vault.example.org)" "$CB2_HOST"
		CB2_HOST="${CB2_HOST,,}"
		CB2_HOST="${CB2_HOST#https://}"
		CB2_HOST="${CB2_HOST%/}"
		valid_host "$CB2_HOST" && break
		warn "Please type only the name, such as vault.example.org (no IP address, no https://, no port)."
	done
	resolved="$(public_dns_ipv4 "$CB2_HOST" || true)"
	if [[ -z "$resolved" ]]; then
		info "Could not look up $CB2_HOST in the public DNS; the HTTPS check at the end shows whether it works."
	elif [[ -n "$mine" && $'\n'"$resolved"$'\n' != *$'\n'"$mine"$'\n'* ]]; then
		warn "$CB2_HOST points to $(tr '\n' ' ' <<<"$resolved")but this server is $mine."
		warn "The certificate fails until the name points to this server (behind a router: forward 80 and 443)."
		confirm "Continue anyway?" n || exit 1
	else
		ok "$CB2_HOST points to this server ($mine)"
	fi
}

# web_port_users: every program other than Caddy on port 80 or 443, one
# line each: "PROGRAM UNIT PORTS", e.g. "nginx nginx.service 80 and 443".
web_port_users() {
	command -v ss >/dev/null || return 0
	ss -Htlnp '( sport = :80 or sport = :443 )' 2>/dev/null |
		while read -r _ _ _ local_address _ process; do
			local port="${local_address##*:}" pid program unit
			for pid in $(grep -o 'pid=[0-9]*' <<<"$process" | cut -d= -f2 || true); do
				program="$(ps -o comm= -p "$pid" 2>/dev/null || true)"
				unit="$(ps -o unit= -p "$pid" 2>/dev/null || true)"
				printf '%s %s %s\n' "$port" "${program:--}" "${unit:--}"
			done
		done |
		awk '$2 != "caddy"' | sort -u | sort -n |
		# "if", not "?:": mawk creates ports[key] before it looks at the right side.
		awk '{ key = $2 " " $3; if (key in ports) ports[key] = ports[key] " and " $1; else ports[key] = $1 }
			END { for (key in ports) print key, ports[key] }'
}

# web_server_kind PROGRAM UNIT: nginx, apache or nothing
web_server_kind() {
	case "$1 $2" in
	nginx*) echo nginx ;;
	apache2* | httpd*) echo apache ;;
	esac
}

# is_paused_web_server UNIT
is_paused_web_server() {
	[[ -r "$PAUSED_WEB_SERVERS" ]] &&
		awk -v unit="$1" '$1 == unit { found = 1 } END { exit !found }' "$PAUSED_WEB_SERVERS"
}

# pause_web_server UNIT: stops it, also at boot, and notes the state it
# had, so that uninstall gives it back.
pause_web_server() {
	local unit="$1" start_at_boot=disabled
	[[ "$(systemctl is-enabled "$unit" 2>/dev/null || true)" == enabled ]] && start_at_boot=enabled
	install -d -m 0755 "$CONF_DIR"
	is_paused_web_server "$unit" || printf '%s %s\n' "$unit" "$start_at_boot" >>"$PAUSED_WEB_SERVERS"
	if [[ "$start_at_boot" == enabled ]]; then
		systemctl disable --now "$unit" >>"$LOG_FILE" 2>&1 || die "Could not stop $unit. See: journalctl -u $unit"
	else
		systemctl stop "$unit" >>"$LOG_FILE" 2>&1 || die "Could not stop $unit. See: journalctl -u $unit"
	fi
}

# resume_web_servers: every paused web server gets back the state it had.
resume_web_servers() {
	local line unit start_at_boot
	[[ -s "$PAUSED_WEB_SERVERS" ]] || return 0
	while read -r unit start_at_boot; do
		# A name starting with "-" would reach systemctl as an option.
		[[ "$unit" =~ ^[[:alnum:]][[:alnum:]@._:-]*\.service$ && "$start_at_boot" =~ ^(enabled|disabled)$ ]] || continue
		if [[ "$start_at_boot" == enabled ]]; then
			systemctl enable --now "$unit" >>"$LOG_FILE" 2>&1 || warn "$unit did not start. See: journalctl -u $unit"
		else
			systemctl start "$unit" >>"$LOG_FILE" 2>&1 || warn "$unit did not start. See: journalctl -u $unit"
		fi
		ok "${unit%.service} started again"
	done <"$PAUSED_WEB_SERVERS"
	rm -f "$PAUSED_WEB_SERVERS"
}

# choose_web: who answers on ports 80 and 443. Caddy when they are free;
# a website on nginx or Apache keeps them and forwards the host name.
choose_web() {
	step "Ports 80 and 443 (HTTPS)"
	local users program unit ports kind answer
	users="$(web_port_users)"
	if [[ -z "$users" ]]; then
		CB2_WEB="caddy"
		ok "Ports 80 and 443 are free: Caddy answers there and fetches the certificate"
		return
	fi
	kind=""
	while read -r program unit ports; do
		if [[ "$ports" == *" and "* ]]; then warn "Ports $ports are used by $program."; else warn "Port $ports is used by $program."; fi
		[[ -z "$kind" ]] && kind="$(web_server_kind "$program" "$unit")"
	done <<<"$users"
	if [[ -z "$kind" ]]; then
		info "That is no web server the setup knows. Free the ports and run the setup again; until then the"
		info "program runs, but only on this server itself."
		CB2_WEB="none"
		return
	fi
	info "Your $kind keeps serving its websites. Two ways:"
	local default=1
	[[ "$CB2_WEB" == caddy ]] && default=2
	choose answer "Which way" "$default" \
		"$kind keeps ports 80 and 443 and forwards $CB2_HOST to the program (you add one site to $kind and get its certificate with certbot)" \
		"Pause $kind: Caddy takes the ports (your websites are off until you uninstall CryptBridge-v2)" \
		"Neither for now: the program runs, but only on this server itself"
	case "$answer" in
	1) CB2_WEB="$kind" ;;
	2)
		while read -r program unit ports; do
			[[ "$unit" == *.service ]] || die "$program on ports $ports is not a service the setup can pause."
			pause_web_server "$unit"
			ok "$program paused"
		done <<<"$users"
		[[ -z "$(web_port_users)" ]] || die "Ports 80 and 443 are still in use: $(web_port_users | tr '\n' ' ')"
		CB2_WEB="caddy"
		;;
	3) CB2_WEB="none" ;;
	esac
}

# ==========================================================================
# Packages and the program
# ==========================================================================

apt_update() {
	info "Updating package lists …"
	# A broken source unrelated to CryptBridge-v2 must not stop the setup;
	# only a package that cannot be installed does.
	apt-get update >>"$LOG_FILE" 2>&1 || warn "Some package sources could not be updated; continuing."
}

install_packages() {
	step "Packages"
	export DEBIAN_FRONTEND=noninteractive
	apt_update
	local package status packages="ca-certificates curl fuse3 ufw fail2ban"
	[[ "$CB2_WEB" == caddy ]] && packages+=" caddy"
	for package in $packages; do
		status="$(dpkg-query -W -f='${Status}' "$package" 2>/dev/null || true)"
		[[ "$status" == "install ok installed" ]] || run_logged "Installing $package" apt-get install -y "$package"
	done
	ok "Packages ready"
}

# install_program: the newest release for this processor, checked against
# the checksums of the release. CB2_BINARY installs a file of your own.
install_program() {
	step "The program"
	local tmp name want got
	tmp="$(mktemp -d)"
	name="cryptbridge-v2-linux-$ARCH"
	if [[ -n "${CB2_BINARY:-}" ]]; then
		cp -- "$CB2_BINARY" "$tmp/$name"
	else
		curl -fsSL --retry 3 -o "$tmp/$name" "$RELEASE/$name" || die "Could not download $RELEASE/$name"
		curl -fsSL --retry 3 -o "$tmp/SHA256SUMS.txt" "$RELEASE/SHA256SUMS.txt" || die "Could not download the checksums of the release"
		want="$(awk -v n="$name" '$2 == n || $2 == "*" n { print $1 }' "$tmp/SHA256SUMS.txt")"
		got="$(sha256sum "$tmp/$name" | awk '{print $1}')"
		[[ -n "$want" && "$want" == "$got" ]] || die "The download does not match the checksum of the release. Nothing was changed."
	fi
	chmod 0755 "$tmp/$name"
	"$tmp/$name" -version >/dev/null 2>&1 || die "The program does not start on this server."
	local old=""
	[[ -x "$BIN" ]] && old="$("$BIN" -version 2>/dev/null || true)"
	install -D -m 0755 "$tmp/$name" "$BIN"
	rm -rf "$tmp"
	local new
	new="$("$BIN" -version)"
	if [[ -n "$old" && "$old" != "$new" ]]; then
		ok "$old → $new"
	else
		ok "$new"
	fi
}

# install_self: this script as the command cryptbridge-v2-setup.
install_self() {
	local self
	self="$(readlink -f "$0" 2>/dev/null || true)"
	if [[ -f "$self" && "$self" != "$SELF_INSTALLED" ]]; then
		install -D -m 0755 "$self" "$SELF_INSTALLED"
	fi
}

# ==========================================================================
# Master password, settings of the program, service
# ==========================================================================

# store_master: the master password as a systemd credential. systemd-creds
# encrypts it with the TPM of the machine, else with a key only root can
# read (/var/lib/systemd/credential.secret); only the service gets it, and
# a copy of the disk cannot open it.
store_master() {
	step "Master password"
	command -v systemd-creds >/dev/null || die "systemd-creds is missing (systemd 250 or newer is needed)."
	if [[ -f "$USER_KEYRING" ]]; then
		info "The program of $CB2_USER has a keyring already: type its master password."
	else
		info "The master password protects every vault key and cloud sign-in of this server. You type it"
		info "again in the browser to manage the server. At least $MIN_MASTER_LENGTH characters; a sentence is good."
	fi
	local one two
	while true; do
		ask_secret one "Master password"
		if ((${#one} < MIN_MASTER_LENGTH)); then
			warn "At least $MIN_MASTER_LENGTH characters, please."
			continue
		fi
		ask_secret two "The same again"
		[[ "$one" == "$two" ]] && break
		warn "The two were not the same."
	done
	install -d -m 0755 "$CONF_DIR"
	local tmp="$CREDENTIAL.new"
	if ! printf '%s' "$one" | systemd-creds encrypt --name=master - "$tmp" >>"$LOG_FILE" 2>&1; then
		rm -f "$tmp"
		die "systemd-creds could not encrypt the master password. Details: $LOG_FILE"
	fi
	chmod 0600 "$tmp"
	mv -f "$tmp" "$CREDENTIAL"
	one="" two=""
	ok "Kept encrypted for the start after a reboot ($CREDENTIAL)"
}

# set_ini KEY VALUE: one line of the program's settings file, the others
# stay as they are (the program adds what is missing with its comments).
set_ini() {
	local key="$1" value="$2" tmp
	if [[ -f "$USER_INI" ]] && grep -q "^[[:space:]]*${key}[[:space:]]*=" "$USER_INI"; then
		tmp="$(mktemp)"
		awk -v k="$key" -v v="$value" '
			{ line = $0; sub(/^[ \t]+/, "", line) }
			index(line, k) == 1 && line ~ ("^" k "[ \t]*=") { print k "=" v; next }
			{ print }' "$USER_INI" >"$tmp"
		cat "$tmp" >"$USER_INI"
		rm -f "$tmp"
	else
		printf '%s=%s\n' "$key" "$value" >>"$USER_INI"
	fi
}

write_settings_of_program() {
	step "Settings of the program"
	as_user mkdir -p "$(dirname "$USER_INI")" "$(dirname "$USER_LOG")"
	[[ -f "$USER_INI" ]] || as_user touch "$USER_INI"
	set_ini openBrowser false
	set_ini remoteAddress "$REMOTE_ADDR"
	set_ini remoteHosts "$CB2_HOST"
	set_ini trustProxy true
	set_ini ownerFromOtherDevices true
	# fail2ban reads the log: it must be there before fail2ban starts.
	[[ -f "$USER_LOG" ]] || as_user touch "$USER_LOG"
	ok "$USER_INI"
	# A start with the desktop of this user would take the same port.
	if [[ -f "$USER_AUTOSTART" ]]; then
		mv -f "$USER_AUTOSTART" "$USER_AUTOSTART.off"
		info "The start with the desktop of $CB2_USER is off now: the service runs the program instead."
	fi
}

write_unit() {
	step "Service"
	cat >"$UNIT" <<EOF
$MARKER
# The program of $CB2_USER, started at boot and again after a crash. It
# opens its vaults with the master password systemd hands over.
[Unit]
Description=CryptBridge-v2 (rclone crypt vaults)
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
User=$CB2_USER
Group=$CB2_GROUP
ExecStart=$BIN -no-browser -no-tray
LoadCredentialEncrypted=master:$CREDENTIAL
Restart=on-failure
RestartSec=5
# Time to end uploads and unmount the drives.
TimeoutStopSec=90

[Install]
WantedBy=multi-user.target
EOF
	[[ -n "$ROOT" ]] && return
	systemctl daemon-reload
	systemctl enable "$UNIT_NAME" >>"$LOG_FILE" 2>&1
	local from
	from="$(log_lines)"
	systemctl restart "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || die "The service did not start. See: journalctl -u $UNIT_NAME"
	check_unlocked "$from"
	ok "Runs as $UNIT_NAME and starts with the server"
}

log_lines() { wc -l <"$USER_LOG" 2>/dev/null || echo 0; }

# check_unlocked: after a start, whether the master password opened the
# keyring (the program logs one of two lines).
# FROM is the number of lines the log had before.
check_unlocked() {
	local from="$1" i line
	for i in $(seq 1 20); do
		sleep 1
		systemctl is-active --quiet "$UNIT_NAME" || die "The service stopped right after the start. See: journalctl -u $UNIT_NAME and $USER_LOG"
		line="$(tail -n "+$((from + 1))" "$USER_LOG" 2>/dev/null | grep -E 'msg="(unlocked by the service|unattended unlock failed)"' | tail -n1 || true)"
		case "$line" in
		*"unattended unlock failed"*)
			warn "The kept master password does not open the program's keyring. Run:  sudo cryptbridge-v2-setup master"
			return
			;;
		*"unlocked by the service"*) return ;;
		esac
	done
}

# ==========================================================================
# Caddy, nginx, Apache
# ==========================================================================

# caddyfile_is_default: the Caddyfile the package brings (a page on :80).
caddyfile_is_default() {
	grep -q '/usr/share/caddy' "$CADDYFILE" && ! grep -qE '^[^#[:space:]][^{]*\.[a-z]+[[:space:]]*\{' "$CADDYFILE"
}

# caddyfile_is_ours: a Caddyfile the setup wrote whole (its first line is
# the marker; in a Caddyfile of one's own the marker is further down).
caddyfile_is_ours() { [[ "$(head -n1 "$CADDYFILE" 2>/dev/null)" == "$MARKER" ]]; }

write_caddy() {
	step "Caddy (HTTPS)"
	cat >"$CADDY_SITE" <<EOF
$MARKER
$CB2_HOST {
	reverse_proxy $REMOTE_ADDR {
		# Films and the status of the page go out as they come.
		flush_interval -1
	}
}
EOF
	local import="$CADDY_IMPORT"
	if [[ ! -f "$CADDYFILE" ]] || caddyfile_is_ours || caddyfile_is_default; then
		if [[ -f "$CADDYFILE" && ! -e "$CADDYFILE.before-cryptbridge-v2" ]] && ! caddyfile_is_ours; then
			cp "$CADDYFILE" "$CADDYFILE.before-cryptbridge-v2"
		fi
		printf '%s\n%s\n' "$MARKER" "$import" >"$CADDYFILE"
	elif ! grep -qxF "$import" "$CADDYFILE"; then
		# A Caddyfile of your own (or of the first CryptBridge): one line more.
		[[ -e "$CADDYFILE.before-cryptbridge-v2" ]] || cp "$CADDYFILE" "$CADDYFILE.before-cryptbridge-v2"
		[[ -z "$(tail -c1 "$CADDYFILE")" ]] || echo >>"$CADDYFILE" # its last line without a line break
		printf '%s\n%s\n' "$MARKER" "$import" >>"$CADDYFILE"
		info "Added one line to your Caddyfile: $import"
		if grep -q '# Managed by CryptBridge$\|# Managed by CryptBridge ' "$CADDYFILE"; then
			warn "The Caddyfile belongs to the first CryptBridge: its setup writes it anew and drops this line."
			warn "After running the old setup, run  sudo cryptbridge-v2-setup  once more."
		fi
	fi
	[[ -n "$ROOT" ]] && return
	caddy validate --config "$CADDYFILE" --adapter caddyfile >>"$LOG_FILE" 2>&1 || die "Caddy does not accept the configuration. Details: $LOG_FILE"
	systemctl enable caddy >>"$LOG_FILE" 2>&1
	systemctl reload-or-restart caddy >>"$LOG_FILE" 2>&1 || die "Caddy did not start. See: journalctl -u caddy"
	ok "https://$CB2_HOST → the program"
}

# write_proxy_example KIND: the site for nginx or Apache, to add by hand.
write_proxy_example() {
	local kind="$1" file
	install -d -m 0755 "$PROXY_EXAMPLE_DIR"
	step "$kind (HTTPS)"
	if [[ "$kind" == nginx ]]; then
		file="$PROXY_EXAMPLE_DIR/nginx-$CB2_HOST.conf"
		cat >"$file" <<EOF
$MARKER: a site for nginx. Copy it to /etc/nginx/sites-available/, link it
# into sites-enabled, then: sudo certbot --nginx -d $CB2_HOST
server {
    listen 80;
    server_name $CB2_HOST;
    client_max_body_size 0;
    location / {
        proxy_pass http://$REMOTE_ADDR;
        proxy_http_version 1.1;
        proxy_set_header Host \$host;
        proxy_set_header X-Forwarded-For \$remote_addr;
        proxy_set_header X-Forwarded-Proto \$scheme;
        proxy_buffering off;
        proxy_request_buffering off;
        proxy_read_timeout 1h;
    }
}
EOF
		info "nginx keeps its websites. Add this site and get its certificate:"
		info "  sudo cp $file /etc/nginx/sites-available/cryptbridge-v2"
		info "  sudo ln -s /etc/nginx/sites-available/cryptbridge-v2 /etc/nginx/sites-enabled/"
		info "  sudo nginx -t && sudo systemctl reload nginx"
		info "  sudo apt install certbot python3-certbot-nginx && sudo certbot --nginx -d $CB2_HOST"
	else
		file="$PROXY_EXAMPLE_DIR/apache-$CB2_HOST.conf"
		cat >"$file" <<EOF
$MARKER: a site for Apache. Copy it to /etc/apache2/sites-available/, then:
# sudo a2enmod proxy proxy_http headers && sudo a2ensite cryptbridge-v2
# sudo certbot --apache -d $CB2_HOST
<VirtualHost *:80>
    ServerName $CB2_HOST
    ProxyPreserveHost On
    ProxyPass / http://$REMOTE_ADDR/ flushpackets=on timeout=3600
    ProxyPassReverse / http://$REMOTE_ADDR/
    RequestHeader set X-Forwarded-Proto expr=%{REQUEST_SCHEME}
</VirtualHost>
EOF
		info "Apache keeps its websites. Add this site and get its certificate:"
		info "  sudo cp $file /etc/apache2/sites-available/cryptbridge-v2.conf"
		info "  sudo a2enmod proxy proxy_http headers && sudo a2ensite cryptbridge-v2"
		info "  sudo systemctl reload apache2"
		info "  sudo apt install certbot python3-certbot-apache && sudo certbot --apache -d $CB2_HOST"
	fi
	info "Only once certbot made it HTTPS can you manage the server in the browser (the master password"
	info "is never sent without HTTPS)."
	ok "Example: $file"
}

# ==========================================================================
# Firewall and fail2ban
# ==========================================================================

# admin_ports: SSH and remote desktop ports, which must stay open.
admin_ports() {
	local ports=() line
	[[ -n "${CB2_SSH_PORT:-}" ]] && ports+=("$CB2_SSH_PORT")
	# SSH by socket activation (Ubuntu 22.10 and later).
	while read -r line; do
		[[ "$line" =~ :([0-9]+)\ \(Stream\) ]] && ports+=("${BASH_REMATCH[1]}")
	done < <(systemctl show ssh.socket -p Listen --value 2>/dev/null || true)
	while read -r line; do
		[[ "$line" =~ :([0-9]+)[[:space:]].*\"(sshd|xrdp|Xvnc|x11vnc)\" ]] && ports+=("${BASH_REMATCH[1]}")
	done < <(ss -Htlnp 2>/dev/null || true)
	((${#ports[@]})) && printf '%s\n' "${ports[@]}" | sort -un
	return 0
}

setup_firewall() {
	step "Firewall (ufw)"
	local ports port status
	mapfile -t ports < <(admin_ports)
	if [[ "$CB2_WEB" != none ]]; then
		# Allowed first: ufw keeps rules while it is off and applies them
		# once it is switched on, also later by hand.
		ufw allow 80/tcp comment "CryptBridge-v2 HTTPS certificate" >>"$LOG_FILE"
		ufw allow 443/tcp comment "CryptBridge-v2 HTTPS" >>"$LOG_FILE"
		info "Open: 80 and 443 (HTTPS). The program itself is reachable only through them."
	fi
	status="$(ufw status 2>/dev/null | head -n1 || true)"
	if [[ "$status" == *"active"* && "$status" != *"inactive"* ]]; then
		ok "Firewall active"
		return
	fi
	if ((${#ports[@]} == 0)); then
		warn "No SSH or remote desktop port found. Switching on the firewall could lock you out."
		confirm "Leave the firewall off (recommended in this case)?" y && return
	else
		info "ufw is off. Before switching it on, these ports for your own access stay open:"
		for port in "${ports[@]}"; do info "  $port/tcp"; done
		confirm "Switch on the firewall with these rules?" y || {
			warn "Firewall left off."
			return
		}
	fi
	for port in "${ports[@]}"; do ufw allow "$port/tcp" comment "admin access (CryptBridge-v2 setup)" >>"$LOG_FILE"; done
	ufw --force enable >>"$LOG_FILE"
	ok "Firewall active"
}

write_fail2ban_filter() {
	cat >"$F2B_FILTER" <<'EOF'
# Managed by CryptBridge-v2
# Counts refused sign-ins in the log of the program: accounts on the page,
# video players over WebDAV and the owner's master password. A WebDAV
# request without a password (the usual first one of a player) is no
# refusal, so a video player never bans itself.
[Definition]
failregex = level=WARN msg="(?:WebDAV sign-in|sign-in from another device|owner sign-in from another device) refused" client=<HOST>(?:\s|$)
datepattern = ^time=%%Y-%%m-%%dT%%H:%%M:%%S
EOF
}

setup_fail2ban() {
	step "Protection against password guessing (fail2ban)"
	write_fail2ban_filter
	cat >"$F2B_JAIL" <<EOF
$MARKER
[cryptbridge-v2]
enabled  = true
port     = http,https
filter   = cryptbridge-v2
backend  = auto
logpath  = ${USER_LOG#"$ROOT"}
maxretry = 8
findtime = 10m
bantime  = 1h
EOF
	[[ -n "$ROOT" ]] && return
	systemctl enable fail2ban >>"$LOG_FILE" 2>&1
	systemctl reload-or-restart fail2ban >>"$LOG_FILE" 2>&1 || die "fail2ban did not accept the rules. See: journalctl -u fail2ban"
	ok "8 refused sign-ins within 10 minutes block an address for 1 hour"
}

# ==========================================================================
# The end: the HTTPS check and what to do next
# ==========================================================================

check_https() {
	[[ "$CB2_WEB" == caddy ]] || return 0
	step "HTTPS check"
	info "Waiting for the certificate of $CB2_HOST (up to two minutes) …"
	local i
	for i in $(seq 1 24); do
		if curl -fsS --max-time 10 -o /dev/null "https://$CB2_HOST/" 2>/dev/null; then
			ok "https://$CB2_HOST/ answers"
			return
		fi
		sleep 5
	done
	warn "https://$CB2_HOST/ does not answer yet. Usual causes:"
	warn "  the name does not point to this server ($(public_ipv4 || echo '?')), or not yet (DNS takes time)"
	warn "  ports 80 and 443 are closed at the provider or the router"
	warn "Caddy tries again by itself. Details: journalctl -u caddy"
}

next_steps() {
	step "Done"
	if [[ "$CB2_WEB" == none ]]; then
		info "The program runs, for now only on this server itself."
	else
		info "Open https://$CB2_HOST/ in your browser and sign in with the master password"
		info "(below the sign-in: Sign in as the owner)."
	fi
	info "There: add your vaults and clouds, make accounts for other devices and video players"
	info "(Infuse: WebDAV, https, port 443, path /dav, with an account)."
	info "Vaults as folders for $CB2_USER: Connect as drive, they appear in ~/CryptBridge-v2/."
	info "Later: sudo cryptbridge-v2-setup (change), update, master, status, uninstall."
}

# ==========================================================================
# Commands
# ==========================================================================

setup() {
	install -d -m 0755 "$(dirname "$LOG_FILE")"
	check_system
	load_settings
	if [[ -d "$OLD_CONF_DIR" ]]; then
		warn "The first CryptBridge runs on this server. Both can run side by side with different host names;"
		warn "taking over its vaults comes with a later version. Nothing of it is changed here."
	fi
	choose_user
	choose_host
	choose_web
	save_settings
	install_packages
	install_program
	install_self
	if [[ ! -f "$CREDENTIAL" ]]; then
		store_master
	else
		ok "Master password kept (a new one: sudo cryptbridge-v2-setup master)"
	fi
	write_settings_of_program
	setup_fail2ban
	write_unit
	case "$CB2_WEB" in
	caddy) write_caddy ;;
	nginx | apache) write_proxy_example "$CB2_WEB" ;;
	esac
	setup_firewall
	check_https
	next_steps
}

update() {
	load_settings
	[[ -n "$CB2_USER" ]] || die "Not set up yet. Run:  sudo cryptbridge-v2-setup"
	check_system
	load_user
	install_program
	install_self
	systemctl restart "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || die "The service did not start. See: journalctl -u $UNIT_NAME"
	ok "Restarted"
}

master() {
	load_settings
	[[ -n "$CB2_USER" ]] || die "Not set up yet. Run:  sudo cryptbridge-v2-setup"
	load_user
	info "Type the master password the program has now (after changing it on the page: the new one)."
	store_master
	if [[ -z "$ROOT" ]] && confirm "Restart the program now (connected drives close for a moment)?" y; then
		local from
		from="$(log_lines)"
		systemctl restart "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || die "The service did not start. See: journalctl -u $UNIT_NAME"
		check_unlocked "$from"
		ok "Restarted"
	fi
}

status() {
	load_settings
	[[ -n "$CB2_USER" ]] || die "Not set up yet. Run:  sudo cryptbridge-v2-setup"
	load_user
	printf '%s\n' "$("$BIN" -version 2>/dev/null || echo 'CryptBridge-v2: program missing')"
	printf 'Service:   %s\n' "$(systemctl is-active "$UNIT_NAME" 2>/dev/null || true)"
	printf 'User:      %s\n' "$CB2_USER"
	printf 'Address:   https://%s/ (%s)\n' "$CB2_HOST" "$CB2_WEB"
	[[ "$CB2_WEB" == caddy ]] && printf 'Caddy:     %s\n' "$(systemctl is-active caddy 2>/dev/null || true)"
	printf 'fail2ban:  %s\n' "$(fail2ban-client status cryptbridge-v2 2>/dev/null | awk -F: '/Currently banned/ {gsub(/[ \t]/, "", $2); print $2 " blocked"}' || true)"
	printf 'Log:       %s\n' "$USER_LOG"
}

uninstall() {
	load_settings
	step "Uninstall"
	info "Removes the service, the program, its Caddy site, fail2ban rule and kept master password."
	info "Stays: your vaults in the clouds and on disk, and the keyring, settings and log of the program"
	info "in the home of ${CB2_USER:-its user} (~/.config/cryptbridge-v2, ~/.local/state/cryptbridge-v2)."
	confirm "Uninstall CryptBridge-v2?" n || exit 0
	systemctl disable --now "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || true
	rm -f "$UNIT"
	systemctl daemon-reload || true
	rm -f "$F2B_FILTER" "$F2B_JAIL"
	systemctl reload-or-restart fail2ban >>"$LOG_FILE" 2>&1 || true
	if [[ -f "$CADDY_SITE" ]]; then
		rm -f "$CADDY_SITE"
		if grep -qx "$MARKER" "$CADDYFILE" 2>/dev/null; then
			if caddyfile_is_ours; then
				if [[ -f "$CADDYFILE.before-cryptbridge-v2" ]]; then
					mv -f "$CADDYFILE.before-cryptbridge-v2" "$CADDYFILE"
				else
					printf '# Caddy has nothing to serve.\n' >"$CADDYFILE"
				fi
				systemctl disable --now caddy >>"$LOG_FILE" 2>&1 || true
			else
				local tmp
				tmp="$(mktemp)"
				grep -vxF -e "$MARKER" -e "$CADDY_IMPORT" "$CADDYFILE" >"$tmp" || true
				cat "$tmp" >"$CADDYFILE"
				rm -f "$tmp"
				systemctl reload caddy >>"$LOG_FILE" 2>&1 || true
			fi
		fi
	fi
	resume_web_servers
	if command -v ufw >/dev/null && confirm "Close ports 80 and 443 in the firewall?" n; then
		ufw delete allow 80/tcp >>"$LOG_FILE" 2>&1 || true
		ufw delete allow 443/tcp >>"$LOG_FILE" 2>&1 || true
	fi
	rm -rf "$CONF_DIR"
	rm -f "$BIN" "$SELF_INSTALLED"
	ok "CryptBridge-v2 removed"
}

usage() {
	sed -n '/^#   sudo/p' "$0" | sed 's/^#//'
}

main() {
	local command="${1:-setup}"
	case "$command" in
	setup | update | master | status | uninstall) ;;
	-h | --help | help)
		usage
		return
		;;
	*)
		usage >&2
		exit 2
		;;
	esac
	require_root "$@"
	"$command"
}

# Sourced by the tests: only the functions.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	main "$@"
fi
