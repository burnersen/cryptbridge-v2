#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Turns an Ubuntu or Debian server into a CryptCentral server: the
# program runs as a service, opens its vaults by itself after every reboot
# (the master password is kept as an encrypted systemd credential), and is
# reached at a host name of your own over HTTPS (Caddy fetches the
# certificate). The page in the browser is the same as on a PC: vaults,
# clouds, accounts, the player; video players such as Infuse use WebDAV.
#
#   browser, Infuse -> https://HOST -> Caddy -> 127.0.0.1:47824 -> cryptcentral.service
#                                                                   -> ~/CryptCentral/NAME (drives)
#
# The program carries this script (package linux, setupscript.go), so one
# file sets up a server; downloaded (ARM64: uname -m says aarch64):
#
#   curl -fsSLo cryptcentral https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-linux-$(uname -m)
#   chmod +x cryptcentral && ./cryptcentral setup
#
#   ./cryptcentral setup                set up, or change and update (keeps every answer)
#   sudo bash setup.sh                    the same with this file alone
#   sudo cryptcentral-setup             the same once installed
#   sudo cryptcentral-setup update      only the newest program, then a restart
#   sudo cryptcentral-setup back        the program of before the last update again
#   sudo cryptcentral-setup master      a new master password for the start after a reboot
#   sudo cryptcentral-setup status      what runs
#   sudo cryptcentral-setup uninstall   remove the service (vaults and clouds stay untouched)
#   sudo cryptcentral-setup export      moving: pack keyring and settings, stop here
#   ./cryptcentral setup move FILE      moving: set up a new server with that file
#
#   cryptcentral                        the menu of the running program: status, traffic,
#                                         vaults on and off, streaming, setup (commands.go)
#
# Tested: Ubuntu 24.04 and 26.04, Debian 12 and 13, with or without a desktop.

set -Eeuo pipefail
# Tool output is parsed below; it must not depend on the system language.
export LC_ALL=C

# --- Files and folders ---------------------------------------------------
# CC_TEST_ROOT moves every system path below a test folder; only the tests
# set it. In real use it is empty.
readonly ROOT="${CC_TEST_ROOT:-}"
readonly CONF_DIR="$ROOT/etc/cryptcentral"
readonly SETTINGS_FILE="$CONF_DIR/settings"
readonly CREDENTIAL="$CONF_DIR/master.cred"
readonly PAUSED_WEB_SERVERS="$CONF_DIR/paused-web-servers"
readonly PROXY_EXAMPLE_DIR="$CONF_DIR/examples"
readonly BIN_PATH="/usr/local/bin/cryptcentral" # as written into units and launchers
readonly BIN="$ROOT$BIN_PATH"
readonly SELF_INSTALLED="$ROOT/usr/local/sbin/cryptcentral-setup"
readonly UNIT_NAME="cryptcentral.service"
readonly UNIT="$ROOT/etc/systemd/system/$UNIT_NAME"
readonly CADDYFILE="$ROOT/etc/caddy/Caddyfile"
readonly CADDY_SITE="$ROOT/etc/caddy/cryptcentral.caddy"
readonly CADDY_IMPORT="import /etc/caddy/cryptcentral.caddy"
# The rule of up to 0.64, only to take it away (drop_fail2ban_rule).
readonly F2B_FILTER="$ROOT/etc/fail2ban/filter.d/cryptbridge-v2.conf"
readonly F2B_JAIL="$ROOT/etc/fail2ban/jail.d/cryptbridge-v2.conf"
readonly LOG_FILE="$ROOT/var/log/cryptcentral-setup.log"
# The network settings for streaming (tune_network).
readonly NET_TUNING="$ROOT/etc/sysctl.d/90-cryptcentral.conf"
readonly NET_MODULE="$ROOT/etc/modules-load.d/cryptcentral.conf"
readonly NET_CC="$ROOT/proc/sys/net/ipv4/tcp_available_congestion_control"
readonly UNIT_DIR="$ROOT/etc/systemd/system"
# The update from the page (install_update_helper): the program asks by
# putting a file into REQUESTS, systemd starts this script as root.
readonly HELPER_PATH="/var/lib/cryptcentral" # as written into the units, and known to the program
readonly HELPER_DIR="$ROOT$HELPER_PATH"
readonly HELPER_REQUESTS="$HELPER_DIR/requests"
readonly HELPER_RESULT="$HELPER_DIR/result"
readonly HELPER_UNITS="cryptcentral-update cryptcentral-back"
readonly SELF_NAME="cryptcentral-setup.sh" # the name of this script in a release
readonly MARKER="# Managed by CryptCentral"
# The server of the first CryptBridge (its own setup.sh), for the takeover.
readonly OLD_CONF_DIR="$ROOT/etc/cryptbridge"
readonly OLD_SETTINGS="$OLD_CONF_DIR/settings"
readonly OLD_VAULTS_DIR="$OLD_CONF_DIR/vaults"
readonly OLD_RCLONE_DIR="$OLD_CONF_DIR/rclone"
readonly OLD_CACHE_DIR="$ROOT/var/cache/cryptbridge"
readonly OLD_F2B_FILTER="$ROOT/etc/fail2ban/filter.d/cryptbridge-webdav.conf"
readonly OLD_F2B_JAIL="$ROOT/etc/fail2ban/jail.d/cryptbridge-webdav.conf"
readonly OLD_SELF="$ROOT/usr/local/sbin/cryptbridge"
readonly OLD_LIB="$ROOT/usr/local/lib/cryptbridge"
readonly OLD_TRAY="/usr/local/lib/cryptbridge/tray.py"
readonly OLD_TRAY_AUTOSTART="cryptbridge-tray.desktop"
readonly OLD_LAUNCHERS="cryptbridge-vault.desktop cryptbridge.desktop"
readonly OLD_MARKER="# Managed by CryptBridge"
# The old vaults already in the program, while a takeover runs.
readonly TAKEN_OVER="$CONF_DIR/taken-over"
# The desktop of the program's user (only on a server with a desktop).
readonly LAUNCHERS="cryptcentral-page.desktop cryptcentral-vaults.desktop cryptcentral-menu.desktop"
readonly TRAY_AUTOSTART_NAME="cryptcentral-tray.desktop"
readonly BOOKMARK_NAME="CryptCentral"
# Panels of desktops whose environment the tray icon is started with.
readonly DESKTOP_PANELS="xfce4-panel plasmashell gnome-shell cinnamon mate-panel lxqt-panel"

# --- The program ---------------------------------------------------------
readonly RELEASE="${CC_RELEASE:-https://github.com/burnersen/CryptCentral/releases/latest/download}"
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
TTY="${CC_TTY:-/dev/tty}"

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
	[[ -f "$self" ]] || die "Please download the program and run it with:  ./cryptcentral setup"
	# Remember the SSH port before sudo drops the environment.
	local ssh_port=""
	[[ -n "${SSH_CONNECTION:-}" ]] && ssh_port="$(awk '{print $4}' <<<"$SSH_CONNECTION")"
	exec sudo CC_SSH_PORT="$ssh_port" bash "$self" "$@"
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
CC_USER=""
CC_HOST=""
CC_WEB="" # caddy, nginx, apache or none: who answers on ports 80 and 443
TAKE_OVER=no # yes: this run takes over the first CryptBridge (choose_takeover)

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
		for name in CC_USER CC_HOST CC_WEB; do
			printf '%s=%q\n' "$name" "${!name}"
		done
	} >"$SETTINGS_FILE"
	chmod 0644 "$SETTINGS_FILE"
}

choose_user() {
	step "User"
	info "The program runs as a normal user of this server: its vaults are folders in that user's home"
	info "(~/CryptCentral/NAME), its settings and keyring in that user's ~/.config and ~/.local/state."
	local default="${CC_USER:-${SUDO_USER:-}}"
	while true; do
		ask CC_USER "Linux user the program runs as" "$default"
		if [[ "$CC_USER" == "root" ]]; then
			warn "Not as root, please: name your normal user (or make one with: adduser NAME)."
			continue
		fi
		if [[ ! "$CC_USER" =~ ^[a-z_][a-z0-9_.-]*$ ]]; then
			warn "Please type the user's name."
			continue
		fi
		id "$CC_USER" >/dev/null 2>&1 && break
		warn "User '$CC_USER' does not exist."
	done
	load_user
	ok "The program runs as $CC_USER"
}

# load_user: the group, home and folders of the program of CC_USER.
load_user() {
	CC_GROUP="$(id -gn "$CC_USER")"
	CC_HOME="$(getent passwd "$CC_USER" | cut -d: -f6)"
	[[ -n "$CC_HOME" && -d "$ROOT$CC_HOME" ]] || die "The home folder of $CC_USER is missing."
	USER_INI="$ROOT$CC_HOME/.config/cryptcentral/cryptcentral.ini"
	USER_LOG="$ROOT$CC_HOME/.local/state/cryptcentral/cryptcentral.log"
	USER_KEYRING="$ROOT$CC_HOME/.local/state/cryptcentral/keyring.json"
	USER_AUTOSTART="$ROOT$CC_HOME/.config/autostart/cryptcentral.desktop"
	# The folder of the drives, as the program makes it (paths.go).
	USER_MOUNT_DIR="$CC_HOME/CryptCentral"
	TRAY_AUTOSTART="$ROOT$CC_HOME/.config/autostart/$TRAY_AUTOSTART_NAME"
	BOOKMARKS="$ROOT$CC_HOME/.config/gtk-3.0/bookmarks"
	TUMBLER_RC="$ROOT$CC_HOME/.config/tumbler/tumbler.rc"
}

# give_user FILE...: the files belong to the user of the program (not in
# the tests, whose user does not exist).
give_user() {
	[[ -n "$ROOT" ]] || chown "$CC_USER:$CC_GROUP" "$@"
}

# as_user command...: runs as the user of the program
as_user() {
	if [[ -n "$ROOT" ]]; then
		"$@"
	else
		runuser -u "$CC_USER" -- "$@"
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
		ask CC_HOST "Host name (for example vault.example.org)" "$CC_HOST"
		CC_HOST="${CC_HOST,,}"
		CC_HOST="${CC_HOST#https://}"
		CC_HOST="${CC_HOST%/}"
		if ! valid_host "$CC_HOST"; then
			warn "Please type only the name, such as vault.example.org (no IP address, no https://, no port)."
		elif [[ "$TAKE_OVER" != yes ]] && old_cryptbridge && [[ "$CC_HOST" == "$(old_setting CB_ADDRESS)" ]]; then
			warn "The first CryptBridge answers at $CC_HOST: without the takeover, please another name."
		else
			break
		fi
	done
	resolved="$(public_dns_ipv4 "$CC_HOST" || true)"
	if [[ -z "$resolved" ]]; then
		info "Could not look up $CC_HOST in the public DNS; the HTTPS check at the end shows whether it works."
	elif [[ -n "$mine" && $'\n'"$resolved"$'\n' != *$'\n'"$mine"$'\n'* ]]; then
		warn "$CC_HOST points to $(tr '\n' ' ' <<<"$resolved")but this server is $mine."
		warn "The certificate fails until the name points to this server (behind a router: forward 80 and 443)."
		confirm "Continue anyway?" n || exit 1
	else
		ok "$CC_HOST points to this server ($mine)"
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
		CC_WEB="caddy"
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
		CC_WEB="none"
		return
	fi
	info "Your $kind keeps serving its websites. Two ways:"
	local default=1
	[[ "$CC_WEB" == caddy ]] && default=2
	choose answer "Which way" "$default" \
		"$kind keeps ports 80 and 443 and forwards $CC_HOST to the program (you add one site to $kind and get its certificate with certbot)" \
		"Pause $kind: Caddy takes the ports (your websites are off until you uninstall CryptCentral)" \
		"Neither for now: the program runs, but only on this server itself"
	case "$answer" in
	1) CC_WEB="$kind" ;;
	2)
		while read -r program unit ports; do
			[[ "$unit" == *.service ]] || die "$program on ports $ports is not a service the setup can pause."
			pause_web_server "$unit"
			ok "$program paused"
		done <<<"$users"
		[[ -z "$(web_port_users)" ]] || die "Ports 80 and 443 are still in use: $(web_port_users | tr '\n' ' ')"
		CC_WEB="caddy"
		;;
	3) CC_WEB="none" ;;
	esac
}

# ==========================================================================
# Packages and the program
# ==========================================================================

apt_update() {
	info "Updating package lists …"
	# A broken source unrelated to CryptCentral must not stop the setup;
	# only a package that cannot be installed does.
	apt-get update >>"$LOG_FILE" 2>&1 || warn "Some package sources could not be updated; continuing."
}

install_packages() {
	step "Packages"
	export DEBIAN_FRONTEND=noninteractive
	apt_update
	local package status packages="ca-certificates curl fuse3 ufw fail2ban"
	[[ "$CC_WEB" == caddy ]] && packages+=" caddy"
	for package in $packages; do
		status="$(dpkg-query -W -f='${Status}' "$package" 2>/dev/null || true)"
		[[ "$status" == "install ok installed" ]] || run_logged "Installing $package" apt-get install -y "$package"
	done
	ok "Packages ready"
}

# install_program: the newest release for this processor, checked against
# the checksums of the release. CC_BINARY installs a file of your own: the
# program that started this setup (cryptcentral setup) names itself.
install_program() {
	step "The program"
	local tmp name want got
	tmp="$(mktemp -d)"
	name="cryptcentral-linux-$ARCH"
	if [[ -n "${CC_BINARY:-}" ]]; then
		cp -- "$CC_BINARY" "$tmp/$name"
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
	# The program of before stays for "back" (not when it is the same file again).
	if [[ -f "$BIN" ]] && ! cmp -s "$tmp/$name" "$BIN"; then
		cp -p "$BIN" "$BIN.bak"
	fi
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

# install_self: this script as the command cryptcentral-setup.
install_self() {
	local self
	self="$(readlink -f "$0" 2>/dev/null || true)"
	if [[ -f "$self" && "$self" != "$SELF_INSTALLED" ]]; then
		install -D -m 0755 "$self" "$SELF_INSTALLED"
	fi
}

# refresh_self: the installed copy of this script becomes the one of the
# new program (it carries its setup since 0.31), else the one of the newest
# release (checked like the program), so an update brings the new setup
# too. Started from a downloaded file, that file is installed.
refresh_self() {
	local self tmp want got
	self="$(readlink -f "$0" 2>/dev/null || true)"
	if [[ -f "$self" && "$self" != "$SELF_INSTALLED" ]] || [[ -n "${CC_BINARY:-}" ]]; then
		install_self
		return 0
	fi
	if self_from_program; then
		return 0
	fi
	tmp="$(mktemp -d)"
	if ! curl -fsSL --retry 3 -o "$tmp/$SELF_NAME" "$RELEASE/$SELF_NAME" || ! curl -fsSL --retry 3 -o "$tmp/SHA256SUMS.txt" "$RELEASE/SHA256SUMS.txt"; then
		rm -rf "$tmp"
		warn "The newest setup script could not be downloaded: this one stays."
		return 0
	fi
	want="$(awk -v n="$SELF_NAME" '$2 == n || $2 == "*" n { print $1 }' "$tmp/SHA256SUMS.txt")"
	got="$(sha256sum "$tmp/$SELF_NAME" | awk '{print $1}')"
	if [[ -z "$want" || "$want" != "$got" ]] || ! bash -n "$tmp/$SELF_NAME"; then
		rm -rf "$tmp"
		die "The newest setup script does not match the checksum of the release. The program is updated, the setup script stays."
	fi
	install -D -m 0755 "$tmp/$SELF_NAME" "$SELF_INSTALLED"
	rm -rf "$tmp"
}

# self_from_program: the setup the installed program carries becomes the
# installed one. Fails, changing nothing, for a program without it (before
# 0.31) or a script that bash cannot read.
self_from_program() {
	local tmp
	tmp="$(mktemp -d)"
	if "$BIN" setup-script >"$tmp/$SELF_NAME" 2>/dev/null && [[ -s "$tmp/$SELF_NAME" ]] &&
		head -n1 "$tmp/$SELF_NAME" | grep -qx '#!/usr/bin/env bash' && bash -n "$tmp/$SELF_NAME" 2>/dev/null; then
		install -D -m 0755 "$tmp/$SELF_NAME" "$SELF_INSTALLED"
		rm -rf "$tmp"
		return 0
	fi
	rm -rf "$tmp"
	return 1
}

# ==========================================================================
# The update from the page
# ==========================================================================
#
# The program runs as a normal user and its file belongs to root, so it
# cannot replace itself. The owner's page may still update it: the program
# puts an empty file "update" or "back" into REQUESTS (the one folder there
# that belongs to its user), a systemd path unit sees it and starts this
# script as root with "helper update" or "helper back". The file says only
# that it is there: nothing in it is read, so the program can ask for
# these two things and nothing else. The outcome goes into RESULT.

install_update_helper() {
	local name what
	install -d -m 0755 "$HELPER_DIR" "$UNIT_DIR"
	install -d -m 0700 "$HELPER_REQUESTS"
	[[ -n "$ROOT" ]] || chown "$CC_USER:$CC_GROUP" "$HELPER_REQUESTS"
	for name in $HELPER_UNITS; do
		what="${name#cryptcentral-}"
		cat >"$UNIT_DIR/$name.path" <<EOF
$MARKER
# The page of the program asks for "$what" by putting this file there.
[Unit]
Description=CryptCentral: $what asked for on the page

[Path]
PathExists=$HELPER_PATH/requests/$what
Unit=$name.service

[Install]
WantedBy=multi-user.target
EOF
		cat >"$UNIT_DIR/$name.service" <<EOF
$MARKER
[Unit]
Description=CryptCentral: $what, asked for on the page

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/cryptcentral-setup helper $what
EOF
	done
	[[ -n "$ROOT" ]] && return 0
	systemctl daemon-reload
	for name in $HELPER_UNITS; do
		systemctl enable --now "$name.path" >>"$LOG_FILE" 2>&1 || warn "$name.path did not start: the update from the page stays off (sudo cryptcentral-setup update works)."
	done
}

# helper WHAT: started by systemd for the page. The request goes first (the
# path unit would start this again), then the work runs as a command of
# its own, and its outcome is kept for the page: "TIME ok" or
# "TIME failed REASON".
helper() {
	local what="${1:-}" out state=ok reason=""
	[[ "$what" == update || "$what" == back ]] || die "helper: update or back"
	local requests="$HELPER_REQUESTS" result="$HELPER_RESULT"
	if old_name_here; then # asked for by the units of before 1.0.0
		requests="$V2_HELPER_DIR/requests" result="$V2_HELPER_DIR/result"
	fi
	rm -f "$requests/update" "$requests/back"
	install -d -m 0755 "${result%/*}"
	if ! out="$("${HELPER_SELF:-$0}" "$what" 2>&1)"; then
		state=failed
		# The line of die, without colours.
		reason="$(printf '%s\n' "$out" | grep '✗' | tail -n1 | sed -e 's/\x1b\[[0-9;]*m//g' -e 's/^[[:space:]]*✗[[:space:]]*//' | cut -c1-300 || true)"
	fi
	printf '%s\n' "$out" >>"$LOG_FILE"
	printf '%s %s %s\n' "$(date +%s)" "$state" "$reason" >"$result.new"
	chmod 0644 "$result.new"
	mv -f "$result.new" "$result"
	[[ "$state" == ok ]] || exit 1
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
		info "The program of $CC_USER has a keyring already: type its master password."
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
	set_ini remoteHosts "$CC_HOST"
	set_ini trustProxy true
	set_ini ownerFromOtherDevices true
	[[ -f "$USER_LOG" ]] || as_user touch "$USER_LOG"
	ok "$USER_INI"
	# A start with the desktop of this user would take the same port.
	if [[ -f "$USER_AUTOSTART" ]]; then
		mv -f "$USER_AUTOSTART" "$USER_AUTOSTART.off"
		info "The start with the desktop of $CC_USER is off now: the service runs the program instead."
	fi
}

write_unit() {
	step "Service"
	cat >"$UNIT" <<EOF
$MARKER
# The program of $CC_USER, started at boot and again after any end. It
# opens its vaults with the master password systemd hands over.
[Unit]
Description=CryptCentral (rclone crypt vaults)
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
User=$CC_USER
Group=$CC_GROUP
ExecStart=$BIN_PATH -no-browser -no-tray
LoadCredentialEncrypted=master:$CREDENTIAL
Restart=always
RestartSec=5
# Time to end uploads and unmount the drives.
TimeoutStopSec=90
# A folder in memory only (/run): logins yt-dlp has to read as a file never
# reach the disk (internal/ramdir).
RuntimeDirectory=${UNIT_NAME%.service}
RuntimeDirectoryMode=0700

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
			warn "The kept master password does not open the program's keyring. Run:  sudo cryptcentral-setup master"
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
$CC_HOST {
	reverse_proxy $REMOTE_ADDR {
		# Films and the status of the page go out as they come.
		flush_interval -1
	}
	# No HTTP/3: the firewall opens 443 for TCP only, and Safari, told by
	# Caddy that HTTP/3 is there, kept trying it for every piece of a film
	# (it played with nothing loaded ahead). "clear" also ends what a
	# browser has remembered.
	header Alt-Svc clear
}
EOF
	local import="$CADDY_IMPORT"
	if [[ ! -f "$CADDYFILE" ]] || caddyfile_is_ours || caddyfile_is_default; then
		if [[ -f "$CADDYFILE" && ! -e "$CADDYFILE.before-cryptcentral" ]] && ! caddyfile_is_ours; then
			cp "$CADDYFILE" "$CADDYFILE.before-cryptcentral"
		fi
		printf '%s\n%s\n' "$MARKER" "$import" >"$CADDYFILE"
	elif ! grep -qxF "$import" "$CADDYFILE"; then
		# A Caddyfile of your own (or of the first CryptBridge): one line more.
		[[ -e "$CADDYFILE.before-cryptcentral" ]] || cp "$CADDYFILE" "$CADDYFILE.before-cryptcentral"
		[[ -z "$(tail -c1 "$CADDYFILE")" ]] || echo >>"$CADDYFILE" # its last line without a line break
		printf '%s\n%s\n' "$MARKER" "$import" >>"$CADDYFILE"
		info "Added one line to your Caddyfile: $import"
		if grep -q '# Managed by CryptBridge$\|# Managed by CryptBridge ' "$CADDYFILE"; then
			warn "The Caddyfile belongs to the first CryptBridge: its setup writes it anew and drops this line."
			warn "After running the old setup, run  sudo cryptcentral-setup  once more."
		fi
	fi
	[[ -n "$ROOT" ]] && return
	caddy validate --config "$CADDYFILE" --adapter caddyfile >>"$LOG_FILE" 2>&1 || die "Caddy does not accept the configuration. Details: $LOG_FILE"
	systemctl enable caddy >>"$LOG_FILE" 2>&1
	systemctl reload-or-restart caddy >>"$LOG_FILE" 2>&1 || die "Caddy did not start. See: journalctl -u caddy"
	ok "https://$CC_HOST → the program"
}

# write_proxy_example KIND: the site for nginx or Apache, to add by hand.
write_proxy_example() {
	local kind="$1" file
	install -d -m 0755 "$PROXY_EXAMPLE_DIR"
	step "$kind (HTTPS)"
	if [[ "$kind" == nginx ]]; then
		file="$PROXY_EXAMPLE_DIR/nginx-$CC_HOST.conf"
		cat >"$file" <<EOF
$MARKER: a site for nginx. Copy it to /etc/nginx/sites-available/, link it
# into sites-enabled, then: sudo certbot --nginx -d $CC_HOST
server {
    listen 80;
    server_name $CC_HOST;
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
		info "  sudo cp $file /etc/nginx/sites-available/cryptcentral"
		info "  sudo ln -s /etc/nginx/sites-available/cryptcentral /etc/nginx/sites-enabled/"
		info "  sudo nginx -t && sudo systemctl reload nginx"
		info "  sudo apt install certbot python3-certbot-nginx && sudo certbot --nginx -d $CC_HOST"
	else
		file="$PROXY_EXAMPLE_DIR/apache-$CC_HOST.conf"
		cat >"$file" <<EOF
$MARKER: a site for Apache. Copy it to /etc/apache2/sites-available/, then:
# sudo a2enmod proxy proxy_http headers && sudo a2ensite cryptcentral
# sudo certbot --apache -d $CC_HOST
<VirtualHost *:80>
    ServerName $CC_HOST
    ProxyPreserveHost On
    ProxyPass / http://$REMOTE_ADDR/ flushpackets=on timeout=3600
    ProxyPassReverse / http://$REMOTE_ADDR/
    RequestHeader set X-Forwarded-Proto expr=%{REQUEST_SCHEME}
</VirtualHost>
EOF
		info "Apache keeps its websites. Add this site and get its certificate:"
		info "  sudo cp $file /etc/apache2/sites-available/cryptcentral.conf"
		info "  sudo a2enmod proxy proxy_http headers && sudo a2ensite cryptcentral"
		info "  sudo systemctl reload apache2"
		info "  sudo apt install certbot python3-certbot-apache && sudo certbot --apache -d $CC_HOST"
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
	[[ -n "${CC_SSH_PORT:-}" ]] && ports+=("$CC_SSH_PORT")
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
	if [[ "$CC_WEB" != none ]]; then
		# Allowed first: ufw keeps rules while it is off and applies them
		# once it is switched on, also later by hand.
		ufw allow 80/tcp comment "CryptCentral HTTPS certificate" >>"$LOG_FILE"
		ufw allow 443/tcp comment "CryptCentral HTTPS" >>"$LOG_FILE"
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
	for port in "${ports[@]}"; do ufw allow "$port/tcp" comment "admin access (CryptCentral setup)" >>"$LOG_FILE"; done
	ufw --force enable >>"$LOG_FILE"
	ok "Firewall active"
}

# Up to 0.64 fail2ban shut an address out after 8 wrong passwords, and with it
# everybody behind that router who knew the right one. The program slows wrong
# tries down itself (access/gate.go). fail2ban stays for SSH.
drop_fail2ban_rule() {
	[[ -e "$F2B_JAIL" || -e "$F2B_FILTER" ]] || return 0
	rm -f "$F2B_JAIL" "$F2B_FILTER"
	[[ -n "$ROOT" ]] && return 0
	# The restart takes the jail and its blocks away at once.
	systemctl reload-or-restart fail2ban >>"$LOG_FILE" 2>&1 || warn "fail2ban did not start again. See: journalctl -u fail2ban"
	ok "Wrong passwords at the page no longer block an address; the program slows them down itself"
}

protect_ssh() {
	step "Protection of SSH (fail2ban)"
	drop_fail2ban_rule
	[[ -n "$ROOT" ]] && return
	if systemctl enable --now fail2ban >>"$LOG_FILE" 2>&1 && fail2ban-client status sshd >>"$LOG_FILE" 2>&1; then
		ok "fail2ban watches the SSH sign-in of this server"
	else
		info "fail2ban does not watch SSH here. The page of the program does not need it."
	fi
}

# ==========================================================================
# The end: the HTTPS check and what to do next
# ==========================================================================

# tune_network: two settings of the kernel for what the server sends
# (films to players, uploads to the clouds), never for what it receives:
#   - BBR measures the bandwidth of a connection instead of braking hard at
#     every lost packet (Cubic, the standard). Films to a phone, over Wi-Fi
#     or DSL start and recover faster.
#   - No slow start after a pause: Safari and Infuse ask for a film in
#     pieces with pauses between them, and each piece began slowly again.
# A congestion control set elsewhere by the admin stays. Uninstall takes
# both back.
tune_network() {
	step "Network for streaming"
	local cc_own=""
	cc_own="$(grep -rlsE '^[[:space:]]*net\.ipv4\.tcp_congestion_control' "$ROOT/etc/sysctl.conf" "$ROOT/etc/sysctl.d" | grep -vxF "$NET_TUNING" | head -n1 || true)"
	[[ -n "$ROOT" ]] || modprobe tcp_bbr >>"$LOG_FILE" 2>&1 || true
	local lines="net.ipv4.tcp_slow_start_after_idle = 0" what="No slow start after a pause"
	rm -f "$NET_MODULE"
	if [[ -n "$cc_own" ]]; then
		info "Congestion control kept as set in $cc_own"
	elif grep -qsw bbr "$NET_CC"; then
		lines="net.ipv4.tcp_congestion_control = bbr"$'\n'"$lines"
		what="BBR and no slow start after a pause"
		install -d -m 0755 "$(dirname "$NET_MODULE")"
		printf '%s\ntcp_bbr\n' "$MARKER" >"$NET_MODULE"
	else
		info "This kernel has no BBR: congestion control unchanged."
	fi
	install -d -m 0755 "$(dirname "$NET_TUNING")"
	printf '%s\n# Faster streaming: see tune_network in cryptcentral-setup. Removed on uninstall.\n%s\n' "$MARKER" "$lines" >"$NET_TUNING"
	[[ -z "$ROOT" ]] || return 0
	if sysctl -q -p "$NET_TUNING" >>"$LOG_FILE" 2>&1; then
		ok "$what ($NET_TUNING)"
	else
		warn "The network settings could not be applied here (a container?). Streaming works without them."
	fi
}

# untune_network: the settings of tune_network back to the kernel's.
untune_network() {
	[[ -f "$NET_TUNING" ]] || return 0
	local had_bbr=no
	if grep -qs 'tcp_congestion_control = bbr' "$NET_TUNING"; then had_bbr=yes; fi
	rm -f "$NET_TUNING" "$NET_MODULE"
	[[ -z "$ROOT" ]] || return 0
	sysctl -q -w net.ipv4.tcp_slow_start_after_idle=1 >>"$LOG_FILE" 2>&1 || true
	[[ "$had_bbr" == no ]] || sysctl -q -w net.ipv4.tcp_congestion_control=cubic >>"$LOG_FILE" 2>&1 || true
	sysctl -q --system >>"$LOG_FILE" 2>&1 || true # the admin's own files again
}

check_https() {
	[[ "$CC_WEB" == caddy ]] || return 0
	step "HTTPS check"
	info "Waiting for the certificate of $CC_HOST (up to two minutes) …"
	local i
	for i in $(seq 1 24); do
		if curl -fsS --max-time 10 -o /dev/null "https://$CC_HOST/" 2>/dev/null; then
			ok "https://$CC_HOST/ answers"
			return
		fi
		sleep 5
	done
	warn "https://$CC_HOST/ does not answer yet. Usual causes:"
	warn "  the name does not point to this server ($(public_ipv4 || echo '?')), or not yet (DNS takes time)"
	warn "  ports 80 and 443 are closed at the provider or the router"
	warn "Caddy tries again by itself. Details: journalctl -u caddy"
}

next_steps() {
	step "Done"
	if [[ "$CC_WEB" == none ]]; then
		info "The program runs, for now only on this server itself."
	else
		info "Open https://$CC_HOST/ in your browser and sign in with the master password"
		info "(below the sign-in: Sign in as the owner)."
	fi
	info "There: add your vaults and clouds, make accounts for other devices and video players"
	info "(Infuse: WebDAV, https, port 443, path /dav, with an account)."
	if [[ "$MOVED" == yes ]]; then
		info "Moved: point $CC_HOST to this server ($(public_ipv4 || echo '?')); the certificate comes once it does."
	fi
	if [[ "$TAKE_OVER" == yes ]]; then
		info "Taken over from the first CryptBridge: its vaults are here, its streaming account is not."
		info "Make an account on the page and change the share in Infuse: path /dav, the new name and password."
	fi
	info "Vaults as folders for $CC_USER: Connect as drive, they appear in ~/CryptCentral/."
	info "In a terminal (as $CC_USER or with sudo): cryptcentral opens the menu with the status,"
	info "the traffic, vaults on and off and streaming on and off."
	info "Later: sudo cryptcentral-setup (change), update, master, status, uninstall."
}

# ==========================================================================
# Taking over a server of the first CryptBridge
# ==========================================================================
#
# The first CryptBridge (its own setup.sh) keeps its answers in
# /etc/cryptbridge/settings, one file per vault in vaults/N (name, cloud,
# folder, on or off) and the cloud sign-in and keys of vault N in
# rclone/N.conf ([cbcloud] and [cbvault]). Its services: one mount per
# vault (rclone-mount-N), WebDAV, the web player. The takeover:
#   1. every vault into the running program (cryptcentral import, which
#      checks the keys in the cloud); nothing of the old one changes before
#      all of them are in
#   2. what the old mounts still upload goes up first
#   3. the old services, fail2ban rule, tray, icons and commands go
#   4. the vaults that were on are on here (~/CryptCentral/NAME)
#   5. its Caddyfile goes (write_caddy then serves the same host name:
#      Caddy keeps the certificate and renews it as before)
# Nothing in the clouds is touched. Run again after a stop, it goes on
# where it stopped (TAKEN_OVER).

old_cryptbridge() { [[ -f "$OLD_SETTINGS" ]]; }

# old_setting NAME: a value of the old settings (written with %q, root's).
old_setting() {
	(
		# shellcheck disable=SC1090
		. "$OLD_SETTINGS"
		printf '%s' "${!1:-}"
	)
}

# old_vault_ids: the numbers of the old vaults, in order.
old_vault_ids() {
	local file
	for file in "$OLD_VAULTS_DIR"/*; do
		[[ -f "$file" && "${file##*/}" =~ ^[0-9]+$ ]] && printf '%s\n' "${file##*/}"
	done | sort -n
}

# old_vault ID NAME: a value of the file of old vault ID.
old_vault() {
	(
		# shellcheck disable=SC1090
		. "$OLD_VAULTS_DIR/$1"
		printf '%s' "${!2:-}"
	)
}

# old_pending ID: how many files of old vault ID wait for their upload: as
# the first CryptBridge counts them, every note in the cache that does not
# say "Dirty": false.
old_pending() {
	local notes="$OLD_CACHE_DIR/$1/vfsMeta" total clean
	if [[ ! -d "$notes" ]]; then
		echo 0
		return
	fi
	total="$(find "$notes" -type f 2>/dev/null | wc -l)"
	clean="$({ grep -rlE '"Dirty": *false' "$notes" 2>/dev/null || true; } | wc -l)"
	echo $((total - clean))
}

is_taken_over() { grep -qsx "$1" "$TAKEN_OVER"; }

# choose_takeover: whether the program takes the place of the first
# CryptBridge on this server. Its user and host name are the defaults.
choose_takeover() {
	TAKE_OVER=no
	old_cryptbridge || return 0
	step "The first CryptBridge"
	local id names=""
	for id in $(old_vault_ids); do
		names+="${names:+, }$(old_vault "$id" CB_VAULT_NAME)"
	done
	if [[ -z "$names" && (-f "$OLD_CONF_DIR/rclone.conf" || -f "$OLD_RCLONE_DIR/rclone.conf") ]]; then
		die "The first CryptBridge on this server is older than 0.9. Run its setup once (sudo cryptbridge setup), then this again."
	fi
	info "The first CryptBridge runs on this server${names:+, with the vaults: $names}."
	info "CryptCentral can take its place: the same vaults (their keys checked in the cloud),"
	info "the same host name ($(old_setting CB_ADDRESS)) with its certificate, ports 80 and 443. Its"
	info "services, web player and WebDAV stop; nothing in the clouds is touched. Video players such as"
	info "Infuse get an account of CryptCentral afterwards (path /dav)."
	if confirm "Take over the first CryptBridge?" y; then
		TAKE_OVER=yes
		[[ -n "$CC_USER" ]] || CC_USER="$(old_setting CB_USER)"
		if [[ -z "$CC_HOST" ]] && valid_host "$(old_setting CB_ADDRESS)"; then
			CC_HOST="$(old_setting CB_ADDRESS)"
		fi
		ok "Taken over once CryptCentral runs"
	else
		warn "Both run side by side: CryptCentral needs a host name of its own, and ports 80 and 443"
		warn "stay with the first CryptBridge's Caddy."
	fi
}

# wait_for_program: the service answers at its door (it opens it a moment
# after the start).
wait_for_program() {
	local i
	for i in $(seq 1 30); do
		"$BIN" status >/dev/null 2>&1 && return 0
		sleep 1
	done
	"$BIN" status >/dev/null || die "The program does not answer. See: journalctl -u $UNIT_NAME"
}

take_over() {
	[[ "$TAKE_OVER" == yes ]] || return 0
	step "Taking over the first CryptBridge"
	[[ -n "$ROOT" ]] || wait_for_program
	local id name ids
	ids="$(old_vault_ids)"
	# 1. Every vault in, before anything of the old one changes.
	for id in $ids; do
		name="$(old_vault "$id" CB_VAULT_NAME)"
		if is_taken_over "$id"; then
			ok "$name: in CryptCentral already"
			continue
		fi
		[[ -r "$OLD_RCLONE_DIR/$id.conf" ]] || die "The keys of the vault '$name' are missing ($OLD_RCLONE_DIR/$id.conf). Nothing was changed."
		info "$name …"
		"$BIN" import - "$name" <"$OLD_RCLONE_DIR/$id.conf" ||
			die "The vault '$name' could not be taken over (see above). The first CryptBridge runs on unchanged; run the setup again once that is fixed."
		install -d -m 0755 "$CONF_DIR"
		echo "$id" >>"$TAKEN_OVER"
	done
	# 2. What the old mounts still upload goes up first.
	wait_for_old_uploads "$ids"
	# 3. The old services and everything around them.
	stop_old_cryptbridge "$ids"
	# 4. The vaults that were on are on here.
	for id in $ids; do
		[[ "$(old_vault "$id" CB_VAULT_STATE)" == off ]] && continue
		name="$(old_vault "$id" CB_VAULT_NAME)"
		[[ -n "$ROOT" ]] || "$BIN" vault on "$name" || {
			warn "$name did not connect: switch it on later with  cryptcentral vault on \"$name\""
			NOT_CONNECTED=$((NOT_CONNECTED + 1))
		}
	done
	# 5. Its Caddyfile, its paused web servers.
	release_old_caddyfile
	take_old_paused_web_servers
	forget_old_cryptbridge "$ids"
	ok "The first CryptBridge is taken over"
}

# wait_for_old_uploads IDS: until no file of the old vaults waits for its
# upload; a mount that was off is started for it. Ctrl+C stops (the setup
# goes on there when run again).
wait_for_old_uploads() {
	local id n unit name
	for id in $1; do
		n="$(old_pending "$id")"
		((n > 0)) || continue
		name="$(old_vault "$id" CB_VAULT_NAME)"
		unit="rclone-mount-$id.service"
		info "$n files of '$name' still wait for their upload in the first CryptBridge: waiting (Ctrl+C stops)."
		[[ -n "$ROOT" ]] && continue
		systemctl is-active --quiet "$unit" || systemctl start "$unit" >>"$LOG_FILE" 2>&1 ||
			die "$unit does not start, so its files cannot go up. See: journalctl -u $unit"
		while ((n > 0)); do
			sleep 10
			n="$(old_pending "$id")"
			info "  $n …"
		done
		ok "Every file of '$name' is in its vault"
	done
}

# stop_old_cryptbridge IDS: its services, fail2ban rule, tray icon, desktop
# icons and commands. /var/www/vault-player (the web player's files and
# accounts) and /usr/local/bin/rclone stay.
stop_old_cryptbridge() {
	local id unit units="" mount_dir
	for id in $1; do units+=" rclone-mount-$id.service"; done
	units+=" rclone-mount.service rclone-webdav.service cryptbridge-player.service"
	units+=" cryptbridge-player-tools.timer cryptbridge-player-tools.service"
	for unit in $units; do
		if [[ -z "$ROOT" ]]; then
			systemctl disable --now "$unit" >>"$LOG_FILE" 2>&1 || true
		fi
		rm -f "${UNIT_DIR:?}/$unit"
	done
	[[ -n "$ROOT" ]] || systemctl daemon-reload
	rm -f "$OLD_F2B_FILTER" "$OLD_F2B_JAIL"
	[[ -n "$ROOT" ]] || systemctl reload-or-restart fail2ban >>"$LOG_FILE" 2>&1 || true
	# The empty folders of the old vaults (rmdir: never one that holds files).
	mount_dir="$(old_setting CB_MOUNT_DIR)"
	if [[ -n "$mount_dir" && -d "$ROOT$mount_dir" ]]; then
		for id in $1; do rmdir "$ROOT$mount_dir/$(old_vault "$id" CB_VAULT_NAME)" 2>/dev/null || true; done
		rmdir "$ROOT$mount_dir" 2>/dev/null || true
	fi
	remove_old_desktop
	rm -f "$OLD_SELF"
	rm -rf "${OLD_LIB:?}"
	ok "Services of the first CryptBridge stopped and removed"
}

# remove_old_desktop: the first CryptBridge's icons and tray icon.
remove_old_desktop() {
	local old_user home desktop name
	old_user="$(old_setting CB_USER)"
	[[ -n "$old_user" ]] || return 0
	home="$(getent passwd "$old_user" | cut -d: -f6 || true)"
	[[ -n "$home" ]] || return 0
	[[ -z "$ROOT" ]] && pkill -u "$old_user" -f "$OLD_TRAY" 2>/dev/null || true
	rm -f "$ROOT$home/.config/autostart/$OLD_TRAY_AUTOSTART"
	for desktop in "$ROOT$home"/*/; do
		for name in $OLD_LAUNCHERS; do
			[[ -f "$desktop$name" ]] && rm -f "${desktop:?}${name:?}"
		done
	done
	return 0
}

# release_old_caddyfile: the first CryptBridge wrote the whole Caddyfile.
# The one of before comes back (write_caddy then adds the site), else it
# goes, and write_caddy writes its own.
release_old_caddyfile() {
	[[ -f "$CADDYFILE" ]] || return 0
	[[ "$(head -n1 "$CADDYFILE")" == "$OLD_MARKER"* && "$(head -n1 "$CADDYFILE")" != "$MARKER"* ]] || return 0
	if [[ -f "$CADDYFILE.before-cryptbridge" ]]; then
		mv -f "$CADDYFILE.before-cryptbridge" "$CADDYFILE"
		info "Caddyfile: the one from before the first CryptBridge is back"
		[[ -n "$ROOT" || "$CC_WEB" == caddy ]] || systemctl reload-or-restart caddy >>"$LOG_FILE" 2>&1 || true
	else
		rm -f "$CADDYFILE"
		# write_caddy writes the new one; else Caddy has nothing to serve.
		[[ -n "$ROOT" || "$CC_WEB" == caddy ]] || systemctl disable --now caddy >>"$LOG_FILE" 2>&1 || true
	fi
}

# take_old_paused_web_servers: web servers the first CryptBridge paused
# stay paused for CryptCentral (the same file format); uninstall gives
# them back.
take_old_paused_web_servers() {
	local unit start_at_boot
	[[ -s "$OLD_CONF_DIR/paused-web-servers" ]] || return 0
	install -d -m 0755 "$CONF_DIR"
	while read -r unit start_at_boot; do
		[[ -n "$unit" ]] || continue
		is_paused_web_server "$unit" || printf '%s %s\n' "$unit" "$start_at_boot" >>"$PAUSED_WEB_SERVERS"
	done <"$OLD_CONF_DIR/paused-web-servers"
	rm -f "$OLD_CONF_DIR/paused-web-servers"
}

NOT_CONNECTED=0 # vaults of the first CryptBridge that did not connect here

# forget_old_cryptbridge IDS: its cache, once nothing waits in there, and
# after asking its folder with the cloud sign-ins and keys (it holds them
# in plain rclone form). Kept, it is renamed: the setup does not take it
# over again.
forget_old_cryptbridge() {
	local id pending=0
	for id in $1; do pending=$((pending + $(old_pending "$id"))); done
	if ((pending == 0)); then
		rm -rf "${OLD_CACHE_DIR:?}"
	else
		warn "$pending files still wait in $OLD_CACHE_DIR; it stays."
	fi
	info "$OLD_CONF_DIR holds the cloud sign-ins and vault keys of the first CryptBridge, readable for root."
	info "CryptCentral keeps its own copy in its keyring, protected by the master password."
	# Enter deletes only when every vault connected here; else Enter keeps.
	local default=y
	if ((NOT_CONNECTED > 0)); then
		default=n
		warn "A vault did not connect: better keep $OLD_CONF_DIR until it does."
	fi
	if confirm "Delete $OLD_CONF_DIR?" "$default"; then
		rm -rf "${OLD_CONF_DIR:?}"
		ok "Deleted"
	else
		mv "$OLD_CONF_DIR" "$OLD_CONF_DIR.taken-over"
		info "Kept as $OLD_CONF_DIR.taken-over (delete it once you no longer need it)"
	fi
	rm -f "$TAKEN_OVER"
}

# ==========================================================================
# Moving to a new server
# ==========================================================================
#
#   old server:  sudo cryptcentral-setup export    waits for the uploads, packs, stops the program
#   new server:  ./cryptcentral setup move FILE    the setup, with the keyring and settings of the file
#
# The file holds the keyring (vault keys and cloud sign-ins, encrypted with
# the master password), the settings of the program and the answers of the
# setup; no cache, no log, nothing of the clouds. The master password kept
# for the start after a reboot is bound to the old machine: the new one
# asks for it.

# The parts of the user's home that move (the cache and the log stay).
readonly MOVE_MEMBERS=".config/cryptcentral .local/state/cryptcentral"
MOVE_FILE=""
MOVED=no

move_out() {
	load_settings
	[[ -n "$CC_USER" ]] || die "Not set up yet: there is nothing to move."
	load_user
	step "Moving: packing this server"
	local file="${1:-/root/cryptcentral-move.tar}"
	[[ -f "$USER_KEYRING" ]] || die "The program of $CC_USER has no keyring yet: there is nothing to move."
	if [[ -z "$ROOT" ]]; then
		info "Waiting until every file is in its vault (Ctrl+C stops) …"
		"$BIN" uploads || die "Files still wait for their upload; they would stay behind. Try again when they are up."
	fi
	info "The program on this server stops now: two servers must not work on the same vaults."
	confirm "Stop CryptCentral here and pack?" y || exit 0
	[[ -n "$ROOT" ]] || systemctl disable --now "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || true
	stop_tray
	local -a members
	read -ra members <<<"$MOVE_MEMBERS"
	(
		umask 077
		tar -cf "$file" -C "$ROOT$CC_HOME" --exclude="${members[1]}/cache" --exclude='*.log' --exclude='*.log.*' \
			--exclude=control.sock "${members[@]}" -C "$CONF_DIR" settings
	) || die "Could not write $file"
	ok "Packed: $file (readable for root only)"
	info "It holds the keyring, protected by your master password, and the settings; no files of the vaults."
	info "On the new server (Ubuntu or Debian, with the same user $CC_USER):"
	info "  scp $file NEW-SERVER:"
	# shellcheck disable=SC2016 # $(uname -m) is for the new server's shell
	info '  curl -fsSLo cryptcentral https://github.com/burnersen/CryptCentral/releases/latest/download/cryptcentral-linux-$(uname -m)'
	info "  chmod +x cryptcentral && ./cryptcentral setup move ${file##*/}"
	info "Then point $CC_HOST to the new server. Here it stays off; start it again with:"
	info "  sudo systemctl enable --now $UNIT_NAME"
}

# move_answer FILE NAME: a value of the setup's answers in a moved file,
# read as text (never run: the file comes from elsewhere). NAME without its
# front: CC_, or CB2_ in a file of before 1.0.0.
move_answer() {
	tar -xOf "$1" settings 2>/dev/null | sed -n -e "s/^CC_$2=//p" -e "s/^CB2_$2=//p" | head -n1 | sed "s/^'\\(.*\\)'\$/\\1/"
}

# check_move_file FILE: only the parts a move holds, nothing outside them.
check_move_file() {
	local member
	tar -tf "$1" >/dev/null 2>&1 || die "$1 is no file of a move (sudo cryptcentral-setup export makes one)."
	while read -r member; do
		case "$member" in
		*..*) die "$1 holds a path that leaves its folder: $member" ;;
		settings | .config/ | .config/cryptcentral | .config/cryptcentral/* | .local/ | .local/state/ | \
			.local/state/cryptcentral | .local/state/cryptcentral/*) ;;
		".config/$V2_ID" | ".config/$V2_ID/"* | ".local/state/$V2_ID" | ".local/state/$V2_ID/"*) ;; # before 1.0.0
		*) die "$1 holds more than a move: $member" ;;
		esac
	done < <(tar -tf "$1")
	tar -tf "$1" | grep -qxE '\.local/state/(cryptcentral|cryptbridge-v2)/keyring\.json' || die "$1 holds no keyring."
	# Files and folders only: a link could point anywhere.
	tar -tvf "$1" | cut -c1 | grep -qv '^[-d]$' && die "$1 holds links; a move holds files and folders only."
	return 0
}

move_in() {
	[[ -n "${1:-}" && -r "$1" ]] || die "Usage: ./cryptcentral setup move FILE   (the file of: sudo cryptcentral-setup export)"
	MOVE_FILE="$(readlink -f "$1")"
	check_move_file "$MOVE_FILE"
	load_settings
	local user host
	user="$(move_answer "$MOVE_FILE" USER)"
	host="$(move_answer "$MOVE_FILE" HOST)"
	[[ -z "$CC_USER" && "$user" =~ ^[a-z_][a-z0-9_.-]*$ ]] && CC_USER="$user"
	[[ -z "$CC_HOST" ]] && valid_host "$host" && CC_HOST="$host"
	MOVED=yes
	setup
}

# place_moved_files: the keyring and settings of the file into the home of
# the user, written as that user. A keyring there already is kept aside.
place_moved_files() {
	[[ -n "$MOVE_FILE" ]] || return 0
	step "Moving: the keyring and settings of the old server"
	if [[ -f "$USER_KEYRING" ]]; then
		warn "$CC_USER has a keyring of CryptCentral here already."
		confirm "Replace it with the one of the old server (this one is kept as keyring.json.before-move)?" n || exit 1
		[[ -n "$ROOT" ]] || systemctl stop "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || true
		as_user mv -f "$USER_KEYRING" "$USER_KEYRING.before-move"
	fi
	local -a members
	read -ra members <<<"$MOVE_MEMBERS"
	# Packed before 1.0.0: the old names, which become the ones of today.
	if tar -tf "$MOVE_FILE" | grep -q "^\.local/state/$V2_ID/"; then
		members=("${members[@]//cryptcentral/$V2_ID}")
	fi
	as_user tar -xf - -C "$ROOT$CC_HOME" --transform="s/$V2_ID/cryptcentral/g" "${members[@]}" <"$MOVE_FILE" || die "Could not unpack $MOVE_FILE"
	ok "Keyring and settings in place: the vaults, clouds and accounts of the old server"
	# The credential of the old server cannot be moved: ask anew.
	rm -f "$CREDENTIAL"
}

# ==========================================================================
# Desktop: icons, bookmark, no thumbnails of films, the tray icon
# ==========================================================================

# has_desktop: this server has a graphical desktop (XFCE over remote
# desktop, say): it lists the sessions one can sign in to.
has_desktop() {
	compgen -G "$ROOT/usr/share/xsessions/*.desktop" >/dev/null ||
		compgen -G "$ROOT/usr/share/wayland-sessions/*.desktop" >/dev/null
}

# desktop_dir: the desktop folder of the user (as the desktop names it).
desktop_dir() {
	local dir=""
	[[ -z "$ROOT" ]] && dir="$(runuser -u "$CC_USER" -- xdg-user-dir DESKTOP 2>/dev/null || true)"
	[[ -z "$dir" || "$dir" == "$CC_HOME" ]] && dir="$CC_HOME/Desktop"
	printf '%s' "$ROOT$dir"
}

# write_launcher FILE NAME COMMENT EXEC ICON TERMINAL
write_launcher() {
	cat >"$1" <<EOF
[Desktop Entry]
Version=1.0
Type=Application
Name=$2
Comment=$3
Exec=$4
Icon=$5
Terminal=$6
Categories=Utility;
EOF
	give_user "$1"
	chmod 0755 "$1"
}

setup_desktop() {
	if ! has_desktop; then
		info "No desktop on this server: no icons and no tray icon. The menu: cryptcentral in a terminal."
		return 0
	fi
	step "Desktop"
	local desktop
	desktop="$(desktop_dir)"
	install -d -m 0755 "$desktop"
	give_user "$desktop"
	# The folder of the drives, before the program makes it: the icon and
	# the bookmark point to it.
	install -d -m 0700 "$ROOT$USER_MOUNT_DIR"
	give_user "$ROOT$USER_MOUNT_DIR"
	write_launcher "$desktop/cryptcentral-page.desktop" "CryptCentral" \
		"Your vaults in the browser: player, files, clouds, accounts" "$BIN_PATH open" "security-high" false
	write_launcher "$desktop/cryptcentral-vaults.desktop" "CryptCentral vaults" \
		"Your vaults, a folder each (switched on as drives)" "xdg-open $USER_MOUNT_DIR" "drive-harddisk-encrypted" false
	write_launcher "$desktop/cryptcentral-menu.desktop" "CryptCentral menu" \
		"Status, traffic, vaults on and off, streaming, setup" "$BIN_PATH menu" "utilities-terminal" true
	trust_launchers "$desktop"
	add_bookmark
	exclude_from_thumbnails
	ok "Icons on the desktop, a bookmark in the file manager, no thumbnails of films in $USER_MOUNT_DIR"
	setup_tray
}

# trust_launchers DIR: XFCE runs a launcher of the desktop without asking
# only if it is marked as trusted with the SHA-256 of its content (XFCE
# 4.18 and later). That needs the user's session bus; else XFCE asks once.
trust_launchers() {
	[[ -z "$ROOT" ]] || return 0
	local bus file name
	bus="/run/user/$(id -u "$CC_USER")/bus"
	if [[ ! -S "$bus" ]] || ! command -v gio >/dev/null; then
		info "Not signed in to the desktop right now: XFCE asks once whether to trust the new icons."
		return 0
	fi
	for name in $LAUNCHERS; do
		file="$1/$name"
		runuser -u "$CC_USER" -- env DBUS_SESSION_BUS_ADDRESS="unix:path=$bus" \
			gio set -t string "$file" metadata::xfce-exe-checksum "$(sha256sum "$file" | cut -c1-64)" >>"$LOG_FILE" 2>&1 || true
	done
}

# add_bookmark: the folder of the drives in the side bar of the file
# manager (GTK: Thunar, Nautilus, Nemo, Caja), once.
add_bookmark() {
	install -d -m 0755 "$(dirname "$BOOKMARKS")"
	give_user "$(dirname "$BOOKMARKS")"
	if ! grep -qs "^file://$USER_MOUNT_DIR " "$BOOKMARKS"; then
		echo "file://$USER_MOUNT_DIR $BOOKMARK_NAME" >>"$BOOKMARKS"
		give_user "$BOOKMARKS"
	fi
}

remove_bookmark() {
	[[ -f "$BOOKMARKS" ]] || return 0
	local tmp
	tmp="$(mktemp)"
	grep -vx "file://$USER_MOUNT_DIR $BOOKMARK_NAME" "$BOOKMARKS" >"$tmp" || true
	cat "$tmp" >"$BOOKMARKS"
	rm -f "$tmp"
}

# exclude_from_thumbnails: a thumbnail of a film reads part of every film
# whenever a folder is opened, from the cloud. The video thumbnailers of
# XFCE (tumbler) skip the folder of the drives.
exclude_from_thumbnails() {
	local system_rc="$ROOT/etc/xdg/tumbler/tumbler.rc"
	[[ -r "$system_rc" ]] || return 0
	install -d -m 0755 "$(dirname "$TUMBLER_RC")"
	give_user "$(dirname "$TUMBLER_RC")"
	if [[ ! -f "$TUMBLER_RC" ]]; then
		install -m 0644 "$system_rc" "$TUMBLER_RC"
		give_user "$TUMBLER_RC"
	fi
	# In the video sections, add the folder to "Excludes=" once.
	local tmp
	tmp="$(mktemp)"
	awk -v dir="$USER_MOUNT_DIR" '
		/^\[/ { video = ($0 == "[FfmpegThumbnailer]" || $0 == "[GstThumbnailer]") }
		video && /^Excludes=/ && index($0, dir ";") == 0 { sub(/^Excludes=/, "Excludes=" dir ";") }
		{ print }' "$TUMBLER_RC" >"$tmp"
	cat "$tmp" >"$TUMBLER_RC"
	rm -f "$tmp"
}

# include_in_thumbnails: undoes exclude_from_thumbnails (uninstall).
include_in_thumbnails() {
	[[ -f "$TUMBLER_RC" ]] || return 0
	local tmp
	tmp="$(mktemp)"
	awk -v dir="$USER_MOUNT_DIR;" '
		/^Excludes=/ { i = index($0, dir); if (i) $0 = substr($0, 1, i - 1) substr($0, i + length(dir)) }
		{ print }' "$TUMBLER_RC" >"$tmp"
	cat "$tmp" >"$TUMBLER_RC"
	rm -f "$tmp"
}

# setup_tray: the tray icon starts with every desktop session of the user
# (on the screen, over remote desktop). Switched off in the desktop's
# autostart settings (Hidden=true), it stays off.
setup_tray() {
	if grep -qsx 'Hidden=true' "$TRAY_AUTOSTART"; then
		info "Tray icon: switched off in the desktop's autostart settings, it stays off."
		return 0
	fi
	install -d -m 0755 "$(dirname "$TRAY_AUTOSTART")"
	give_user "$(dirname "$TRAY_AUTOSTART")"
	cat >"$TRAY_AUTOSTART" <<EOF
[Desktop Entry]
Type=Application
Name=CryptCentral tray icon
Comment=The state of the vaults: uploads, drives, problems
Exec=$BIN_PATH tray
Icon=security-high
Terminal=false
X-GNOME-Autostart-enabled=true
EOF
	give_user "$TRAY_AUTOSTART"
	chmod 0644 "$TRAY_AUTOSTART"
	start_tray_in_sessions
	ok "Tray icon: starts with the desktop, its colour shows the state of the vaults"
}

stop_tray() {
	[[ -z "$ROOT" ]] || return 0
	pkill -u "$CC_USER" -xf "$BIN_PATH tray" 2>/dev/null || true
}

# start_tray_in_sessions: the icon in the desktop sessions that run now,
# with the environment of their panel (the new program after an update).
start_tray_in_sessions() {
	[[ -z "$ROOT" ]] || return 0
	stop_tray
	local panel pid name value display wayland xauthority bus runtime
	for panel in $DESKTOP_PANELS; do
		for pid in $(pgrep -u "$CC_USER" -x "$panel" 2>/dev/null || true); do
			[[ -r "/proc/$pid/environ" ]] || continue
			display="" wayland="" xauthority="" bus="" runtime=""
			while IFS='=' read -r -d '' name value; do
				case "$name" in
				DISPLAY) display="$value" ;;
				WAYLAND_DISPLAY) wayland="$value" ;;
				XAUTHORITY) xauthority="$value" ;;
				DBUS_SESSION_BUS_ADDRESS) bus="$value" ;;
				XDG_RUNTIME_DIR) runtime="$value" ;;
				esac
			done <"/proc/$pid/environ"
			[[ -n "$display$wayland" ]] || continue
			runuser -u "$CC_USER" -- env HOME="$CC_HOME" DISPLAY="$display" WAYLAND_DISPLAY="$wayland" \
				XAUTHORITY="$xauthority" DBUS_SESSION_BUS_ADDRESS="$bus" XDG_RUNTIME_DIR="$runtime" LANG="${LANG:-}" \
				setsid -f "$BIN_PATH" tray >/dev/null 2>&1 </dev/null || true
		done
	done
}

# remove_desktop: the icons, the bookmark, the tray icon (uninstall).
remove_desktop() {
	local desktop name
	stop_tray
	desktop="$(desktop_dir)"
	for name in $LAUNCHERS; do
		rm -f "${desktop:?}/${name:?}"
	done
	rm -f "${TRAY_AUTOSTART:?}"
	remove_bookmark
	include_in_thumbnails
}

# ==========================================================================
# The name of before 1.0.0
# ==========================================================================
#
# Until 1.0.0 the program was called CryptBridge-v2. A server set up then
# moves to the name of today with the first update or setup of a new version:
#   1. the new program goes to its place beside the old one
#   2. the old service stops; settings, keyring and the folder of the drives
#      get their new names (renamed, never copied; small files are kept as
#      they were in before-1.0.0 beside the keyring)
#   3. service, update helper, Caddy site are written anew and started
#   4. the vaults must open as before: only then the old names go
# Whatever fails before that, or Ctrl+C: undo_rename puts everything back and
# starts the service of before. V2_KEEP/journal says what was renamed, so a
# run that was cut off (power) goes on, or back, with the next one. A link
# stays at ~/CryptBridge-v2 for programs that save there.
#
# The update from the page is run by the old script under its old name: its
# "update" puts the new program in the old place and starts this script as
# finish-update. That old script still writes its outcome when this one is
# done, so its last files go a little later (sweep_old_name).

readonly V2_ID="cryptbridge-v2" V2_NAME="CryptBridge-v2"
readonly V2_CONF_DIR="$ROOT/etc/cryptbridge-v2"
readonly V2_BIN="$ROOT/usr/local/bin/cryptbridge-v2"
readonly V2_SELF="$ROOT/usr/local/sbin/cryptbridge-v2-setup"
readonly V2_UNIT_NAME="cryptbridge-v2.service"
readonly V2_UNIT="$UNIT_DIR/$V2_UNIT_NAME"
readonly V2_HELPER_DIR="$ROOT/var/lib/cryptbridge-v2"
readonly V2_LOG="$ROOT/var/log/cryptbridge-v2-setup.log"
readonly V2_CADDY_SITE="$ROOT/etc/caddy/cryptbridge-v2.caddy"
readonly V2_NET_TUNING="$ROOT/etc/sysctl.d/90-cryptbridge-v2.conf"
readonly V2_NET_MODULE="$ROOT/etc/modules-load.d/cryptbridge-v2.conf"
readonly V2_MARKER="# Managed by CryptBridge-v2"
readonly V2_KEEP="$ROOT/var/lib/cryptcentral-move" # while the move runs: the journal, files of before
RENAME_RUNS=no                                     # yes: undo_rename has something to put back

# old_name_here: a server of before 1.0.0, or one whose move was cut off.
old_name_here() { [[ -f "$V2_CONF_DIR/settings" || -f "$V2_UNIT" || -f "$V2_KEEP/journal" ]]; }

# is_new_program FILE: a program of 1.0.0 or later, under whatever name.
is_new_program() { [[ -x "$1" ]] && "$1" -version 2>/dev/null | grep -q '^CryptCentral '; }

# moved_to NOW BEFORE: renames BEFORE to NOW, noted in the journal first.
moved_to() {
	printf '%s\t%s\n' "$1" "$2" >>"$V2_KEEP/journal"
	mv -T -- "$2" "$1"
}

# rename_step FROM TO: TO of a start that came to nothing goes aside first.
rename_step() {
	local from="$1" to="$2"
	[[ -e "$from" || -L "$from" ]] || return 0
	[[ ! -e "$to" && ! -L "$to" ]] || moved_to "$to.aside-$(date +%Y%m%d-%H%M%S)" "$to"
	moved_to "$to" "$from"
}

# set_aside FILE: out of the way until the move is done.
set_aside() {
	[[ ! -e "$1" ]] || moved_to "$V2_KEEP/${1##*/}" "$1"
}

systemctl_here() { [[ -n "$ROOT" ]] || systemctl "$@" >>"$LOG_FILE" 2>&1; }

# unlock_line FROM: how the service opened the keyring, in the lines of its
# log after line FROM.
unlock_line() {
	tail -n "+$(($1 + 1))" "$USER_LOG" 2>/dev/null |
		grep -oE 'msg="(unlocked by the service|unattended unlock failed)"' | tail -n1 || true
}

take_new_name() {
	old_name_here || return 0
	step "The new name: $V2_NAME becomes CryptCentral"
	# The answers of before, under their old names.
	local answers="$V2_CONF_DIR/settings" CB2_USER="" CB2_HOST="" CB2_WEB=""
	[[ ! -f "$V2_KEEP/settings" ]] || answers="$V2_KEEP/settings"
	[[ -f "$answers" ]] || die "The settings of $V2_NAME are missing ($answers). Nothing was changed."
	# shellcheck disable=SC1090
	. "$answers"
	CC_USER="$CB2_USER" CC_HOST="$CB2_HOST" CC_WEB="$CB2_WEB"
	[[ -n "$CC_USER" ]] || die "The settings of $V2_NAME name no user ($answers). Nothing was changed."
	load_user
	local home="$ROOT$CC_HOME" state opened=no from i unit
	state="$home/.local/state/$V2_ID"
	if [[ -f "$state/keyring.json" && -f "$USER_KEYRING" ]]; then
		die "$CC_USER has a keyring of $V2_NAME and one of CryptCentral. Nothing was changed: move the one you do not need away ($state or $(dirname "$USER_KEYRING"))."
	fi
	if [[ -f "$V2_CONF_DIR/master.cred" ]] && grep -hoE 'unlocked by the service|unattended unlock failed' "$state/$V2_ID.log" 2>/dev/null | tail -n1 | grep -q unlocked; then
		opened=yes # so it has to open under the new name too
	fi

	# The program first, while the old one still runs.
	install -d -m 0755 "$(dirname "$LOG_FILE")"
	install -d -m 0700 "$V2_KEEP"
	touch "$V2_KEEP/journal"
	[[ -f "$V2_KEEP/settings" ]] || cp -p "$answers" "$V2_KEEP/settings"
	RENAME_RUNS=yes
	trap undo_rename EXIT
	trap 'exit 130' INT TERM HUP
	if is_new_program "$V2_BIN"; then
		install -D -m 0755 "$V2_BIN" "$BIN"
	else
		[[ -n "${ARCH:-}" ]] || check_system
		install_program
	fi

	info "The program stops for a moment …"
	systemctl_here stop "$V2_UNIT_NAME" || true
	if [[ -z "$ROOT" ]]; then
		! systemctl is-active --quiet "$V2_UNIT_NAME" || die "The service $V2_UNIT_NAME does not stop. See: journalctl -u $V2_UNIT_NAME"
		pkill -u "$CC_USER" -xf "/usr/local/bin/$V2_ID tray" 2>/dev/null || true
	fi

	rename_home
	rename_step "$V2_CONF_DIR" "$CONF_DIR"
	save_settings

	# Its services and the site of Caddy.
	systemctl_here disable "$V2_UNIT_NAME" || true
	set_aside "$V2_UNIT"
	for unit in update back; do
		systemctl_here disable --now "$V2_ID-$unit.path" || true
		set_aside "$UNIT_DIR/$V2_ID-$unit.path"
	done
	set_aside "$V2_SELF"
	install_self_from "$V2_KEEP/${V2_SELF##*/}"
	rename_caddy
	from="$(log_lines)"
	write_unit
	if [[ -z "$ROOT" && "$opened" == yes ]]; then
		for i in $(seq 1 40); do # a slow server needs longer than write_unit waits
			[[ -z "$(unlock_line "$from")" ]] || break
			sleep 1
		done
		[[ "$(unlock_line "$from")" == *"unlocked by"* ]] || die "The vaults did not open under the new name. See: $USER_LOG"
	fi
	install_update_helper

	# From here on it holds: the old names go.
	RENAME_RUNS=no
	trap - EXIT INT TERM HUP
	drop_old_files
	if [[ -d "$ROOT$USER_MOUNT_DIR" && ! -e "$home/$V2_NAME" ]]; then
		as_user ln -s "${USER_MOUNT_DIR##*/}" "$home/$V2_NAME" || true # for programs that save there
	fi
	rename_firewall
	rename_desktop
	drop_fail2ban_rule
	tune_network
	ok "$V2_NAME is CryptCentral now: the commands are cryptcentral and cryptcentral-setup"
	info "The settings as they were: $(dirname "$USER_KEYRING")/before-1.0.0"
	if [[ -z "$ROOT" ]] && ! systemd-run --quiet --on-active=120 --unit=cryptcentral-sweep "$SELF_INSTALLED" sweep-old-name >>"$LOG_FILE" 2>&1; then
		info "The last files of the old name go with the next update."
	fi
}

# drop_old_files: what nobody needs any more once the move holds. The
# journal goes first: without it there is no way back.
drop_old_files() {
	rm -f "${V2_KEEP:?}/journal"
	rm -rf "${V2_KEEP:?}"
	rm -f "${V2_BIN:?}" "${V2_BIN:?}.bak" "${V2_NET_TUNING:?}" "${V2_NET_MODULE:?}"
}

# rename_home: what the program keeps in the home of its user, as it does
# it itself on a PC (internal/oldname).
rename_home() {
	local home="$ROOT$CC_HOME" state config name
	state="$home/.local/state/$V2_ID" config="$home/.config/$V2_ID"
	keep_small_files "$state" "$config"
	rename_step "$state" "$(dirname "$USER_KEYRING")"
	for name in "" .1 .2 .3; do
		rename_step "$(dirname "$USER_LOG")/$V2_ID.log$name" "$USER_LOG$name"
	done
	rename_step "$config" "$(dirname "$USER_INI")"
	for name in "" .bak; do
		rename_step "$(dirname "$USER_INI")/$V2_ID.ini$name" "$USER_INI$name"
	done
	[[ -L "$home/$V2_NAME" ]] || rename_step "$home/$V2_NAME" "$ROOT$USER_MOUNT_DIR"
}

# take_old_home: the folders of an old program without a server setup (taken
# back with its uninstall, or a desktop): the new one goes on with them.
take_old_home() {
	local old="$ROOT$CC_HOME/.local/state/$V2_ID"
	[[ -f "$old/keyring.json" && ! -f "$USER_KEYRING" ]] || return 0
	if [[ -z "$ROOT" ]] && pgrep -u "$CC_USER" "^$V2_ID" >/dev/null; then
		die "$V2_NAME still runs as $CC_USER. End it there first, then run the setup again. Nothing was changed."
	fi
	install -d -m 0700 "$V2_KEEP"
	rename_home
	rm -rf "${V2_KEEP:?}"
	ok "The keyring and settings of $V2_NAME of $CC_USER go on as those of CryptCentral"
}

# keep_small_files STATE CONFIG: as they were before this version writes
# anything: one before 1.0.0 cannot read that. undo_rename puts them back.
keep_small_files() {
	local to="$1/before-1.0.0"
	[[ -d "$1" && ! -f "$to/keyring.json" ]] || return 0
	as_user mkdir -p -m 0700 "$to"
	as_user find "$1" -maxdepth 1 -type f -size -32M -exec cp -p -t "$to" {} + || die "The small files could not be copied first. Nothing was changed."
	[[ ! -f "$2/$V2_ID.ini" ]] || as_user cp -p "$2/$V2_ID.ini" "$to/"
}

# install_self_from FILE: this script as cryptcentral-setup. The file it was
# started from may have been set aside already, to FILE.
install_self_from() {
	local self
	self="$(readlink -f "$0" 2>/dev/null || true)"
	[[ -f "$self" ]] || self="$1"
	[[ -f "$self" && "$self" != "$SELF_INSTALLED" ]] || return 0
	install -D -m 0755 "$self" "$SELF_INSTALLED"
}

# rename_caddy: the site and the line in the Caddyfile. Caddy reloads, so
# nobody is cut off, and the certificate stays.
rename_caddy() {
	[[ -f "$V2_CADDY_SITE" || -f "$V2_KEEP/Caddyfile" ]] || return 0
	[[ -f "$V2_KEEP/Caddyfile" ]] || cp -p "$CADDYFILE" "$V2_KEEP/Caddyfile"
	rename_step "$V2_CADDY_SITE" "$CADDY_SITE"
	rename_step "$CADDYFILE.before-$V2_ID" "$CADDYFILE.before-cryptcentral"
	sed -i --follow-symlinks -e "s|^$V2_MARKER\$|$MARKER|" -e "s|^import /etc/caddy/$V2_ID\.caddy\$|$CADDY_IMPORT|" "$CADDYFILE"
	sed -i "s|^$V2_MARKER\$|$MARKER|" "$CADDY_SITE"
	[[ -n "$ROOT" ]] && return 0
	caddy validate --config "$CADDYFILE" --adapter caddyfile >>"$LOG_FILE" 2>&1 || die "Caddy does not accept the renamed configuration. Details: $LOG_FILE"
	systemctl_here reload-or-restart caddy || die "Caddy did not take the renamed configuration. See: journalctl -u caddy"
}

# rename_firewall: the comments of the rules; ufw changes the comment of a
# rule that is there already.
rename_firewall() {
	if [[ -n "$ROOT" ]] || ! command -v ufw >/dev/null; then return 0; fi
	local line
	while read -r line; do
		[[ "$line" =~ ^ufw\ allow\ ([0-9]+/tcp)\ comment\ \'([^\']*${V2_NAME}[^\']*)\'$ ]] || continue
		ufw allow "${BASH_REMATCH[1]}" comment "${BASH_REMATCH[2]//$V2_NAME/CryptCentral}" >>"$LOG_FILE" 2>&1 || true
	done < <(ufw show added 2>/dev/null || true)
}

# rename_desktop: icons, tray icon, bookmark and the folder without
# thumbnails. What the user has taken away or switched off stays so.
rename_desktop() {
	local desktop name had=no autostart="$ROOT$CC_HOME/.config/autostart"
	desktop="$(desktop_dir)"
	for name in page vaults menu; do
		if rename_entry "$desktop/$V2_ID-$name.desktop" "$desktop/cryptcentral-$name.desktop"; then had=yes; fi
	done
	[[ "$had" == no ]] || trust_launchers "$desktop"
	for name in -tray.desktop .desktop .desktop.off; do
		rename_entry "$autostart/$V2_ID$name" "$autostart/cryptcentral$name" || true
	done
	for name in "$BOOKMARKS" "$TUMBLER_RC"; do
		[[ -f "$name" ]] || continue
		sed -i --follow-symlinks -e "s|$CC_HOME/$V2_NAME|$USER_MOUNT_DIR|g" -e "s| $V2_NAME\$| $BOOKMARK_NAME|" "$name"
		give_user "$name"
	done
	if [[ -f "$TRAY_AUTOSTART" ]] && ! grep -qsx 'Hidden=true' "$TRAY_AUTOSTART"; then
		start_tray_in_sessions
	fi
}

# rename_entry FROM TO: an icon or an autostart entry, in words and commands
# too. Fails when there is none.
rename_entry() {
	[[ -f "$1" ]] || return 1
	sed -i -e "s/$V2_ID/cryptcentral/g" -e "s/$V2_NAME/CryptCentral/g" "$1"
	mv -f -T -- "$1" "$2"
	give_user "$2"
}

# undo_rename: everything back in its place, the service of before runs.
# It is the EXIT trap while the move runs, so whatever ends it comes here.
undo_rename() {
	local code=$? i now before whole=yes kept="$ROOT$CC_HOME/.local/state/$V2_ID/before-1.0.0"
	trap - EXIT ERR
	trap '' INT TERM HUP
	set +e
	[[ "$RENAME_RUNS" == yes ]] || exit "$code"
	RENAME_RUNS=no
	info "Everything goes back to where it was …"
	systemctl_here disable --now "$UNIT_NAME"
	for i in $HELPER_UNITS; do
		systemctl_here disable --now "$i.path"
		rm -f "${UNIT_DIR:?}/${i:?}.path" "${UNIT_DIR:?}/${i:?}.service"
	done
	rm -f "${UNIT:?}"
	rm -rf "${HELPER_DIR:?}"
	while IFS=$'\t' read -r now before; do
		[[ -e "$now" || -L "$now" ]] || continue
		if [[ -e "$before" || -L "$before" ]] || ! mv -T -- "$now" "$before"; then
			whole=no
			warn "Could not put $before back: it is $now now"
		fi
	done < <(tac "$V2_KEEP/journal")
	# What the new program wrote in the meantime the old one cannot read. The
	# copies go with it: the next move has to make new ones.
	if [[ -f "$kept/keyring.json" ]]; then
		as_user find "$kept" -maxdepth 1 -type f ! -name '*.log*' ! -name '*.ini' -exec cp -p -t "${kept%/*}" {} + &&
			rm -rf "${kept:?}"
	fi
	[[ ! -d "$V2_CONF_DIR" ]] || cp -p "$V2_KEEP/settings" "$V2_CONF_DIR/settings"
	if [[ -f "$V2_KEEP/Caddyfile" ]]; then
		cat "$V2_KEEP/Caddyfile" >"$CADDYFILE"
		sed -i "s|^$MARKER\$|$V2_MARKER|" "$V2_CADDY_SITE"
		systemctl_here reload-or-restart caddy
	fi
	rm -f "${BIN:?}" "${SELF_INSTALLED:?}"
	# The update had put the new program in the old place: the one of before
	# comes back, and with it the setup it carries.
	if [[ -f "$V2_BIN.bak" ]] && is_new_program "$V2_BIN" && ! is_new_program "$V2_BIN.bak"; then
		mv -f "$V2_BIN.bak" "$V2_BIN"
		# It wants a home folder for that; started by systemd there is none.
		if HOME=/root "$V2_BIN" setup-script >"$V2_KEEP/old-setup" 2>/dev/null && [[ -s "$V2_KEEP/old-setup" ]]; then
			install -D -m 0755 "$V2_KEEP/old-setup" "$V2_SELF"
		fi
	fi
	systemctl_here daemon-reload
	systemctl_here enable --now "$V2_UNIT_NAME"
	for i in update back; do
		[[ ! -f "$UNIT_DIR/$V2_ID-$i.path" ]] || systemctl_here enable --now "$V2_ID-$i.path"
	done
	[[ "$whole" == no ]] || rm -rf "${V2_KEEP:?}" # else the next run tries again
	warn "The program runs under its old name as before; nothing was lost. Try again later."
	((code)) || code=1
	exit "$code"
}

# sweep_old_name: what the old script was still using when the move ended.
sweep_old_name() {
	if old_name_here; then return 0; fi
	[[ -e "$V2_HELPER_DIR" || -e "$V2_LOG" || -e "$V2_BIN" || -e "$V2_KEEP" ]] || return 0
	drop_old_files
	rm -f "${UNIT_DIR:?}/cryptbridge-v2-update.service" "${UNIT_DIR:?}/cryptbridge-v2-back.service"
	rm -rf "${V2_HELPER_DIR:?}"
	if [[ -f "$V2_LOG" ]]; then
		cat "$V2_LOG" >>"$LOG_FILE"
		rm -f "${V2_LOG:?}"
	fi
	[[ -n "$ROOT" ]] && return 0
	systemctl daemon-reload
	systemctl reset-failed "$V2_ID*" >/dev/null 2>&1 || true
}

# ==========================================================================
# Commands
# ==========================================================================

setup() {
	install -d -m 0755 "$(dirname "$LOG_FILE")"
	check_system
	take_new_name
	load_settings
	[[ "$MOVED" == yes ]] || choose_takeover
	choose_user
	take_old_home
	place_moved_files
	choose_host
	choose_web
	save_settings
	install_packages
	install_program
	install_self
	if [[ ! -f "$CREDENTIAL" ]]; then
		store_master
	else
		ok "Master password kept (a new one: sudo cryptcentral-setup master)"
	fi
	write_settings_of_program
	protect_ssh
	write_unit
	install_update_helper
	take_over
	case "$CC_WEB" in
	caddy) write_caddy ;;
	nginx | apache) write_proxy_example "$CC_WEB" ;;
	esac
	setup_firewall
	tune_network
	setup_desktop
	check_https
	next_steps
}

update() {
	if old_name_here; then
		take_new_name
		return 0
	fi
	load_settings
	[[ -n "$CC_USER" ]] || die "Not set up yet. Run:  ./cryptcentral setup"
	check_system
	load_user
	install_program
	refresh_self
	# The rest is done by the setup script that is installed now: a new
	# release may bring steps this one does not know.
	if [[ -z "$ROOT" && -x "$SELF_INSTALLED" ]]; then
		exec "$SELF_INSTALLED" finish-update
	fi
	finish_update
}

# finish_update: after the new program and setup script are in place.
finish_update() {
	if old_name_here; then
		take_new_name # the first update to 1.0.0 or later
		return 0
	fi
	sweep_old_name
	load_settings
	[[ -n "$CC_USER" ]] || die "Not set up yet. Run:  ./cryptcentral setup"
	load_user
	drop_fail2ban_rule
	# The unit of an older setup (Restart=on-failure before 0.23.2).
	write_unit
	install_update_helper
	tune_network # since 0.38.4
	restart_program
}

# back: the program of before the last update again; the one of now is
# kept in its place, so "back" once more undoes it.
back() {
	load_settings
	[[ -n "$CC_USER" ]] || die "Not set up yet. Run:  ./cryptcentral setup"
	load_user
	[[ -f "$BIN.bak" ]] || die "There is no version from before an update."
	local old
	old="$("$BIN.bak" -version 2>/dev/null)" || die "The version from before does not start on this server. Nothing was changed."
	mv -f "$BIN" "$BIN.swap"
	mv -f "$BIN.bak" "$BIN"
	mv -f "$BIN.swap" "$BIN.bak"
	ok "Back to $old"
	restart_program
}

restart_program() {
	[[ -n "$ROOT" ]] && return 0
	systemctl restart "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || die "The service did not start. See: journalctl -u $UNIT_NAME"
	ok "Restarted"
	# The tray icons run the old program: start them anew.
	if [[ -f "$TRAY_AUTOSTART" ]] && ! grep -qsx 'Hidden=true' "$TRAY_AUTOSTART"; then
		start_tray_in_sessions
	fi
}

master() {
	load_settings
	[[ -n "$CC_USER" ]] || die "Not set up yet. Run:  ./cryptcentral setup"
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
	[[ -n "$CC_USER" ]] || die "Not set up yet. Run:  ./cryptcentral setup"
	load_user
	printf '%s\n' "$("$BIN" -version 2>/dev/null || echo 'CryptCentral: program missing')"
	printf 'Service:   %s\n' "$(systemctl is-active "$UNIT_NAME" 2>/dev/null || true)"
	printf 'User:      %s\n' "$CC_USER"
	printf 'Address:   https://%s/ (%s)\n' "$CC_HOST" "$CC_WEB"
	[[ "$CC_WEB" == caddy ]] && printf 'Caddy:     %s\n' "$(systemctl is-active caddy 2>/dev/null || true)"
	printf 'Log:       %s\n' "$USER_LOG"
}

uninstall() {
	! old_name_here || die "This server still has the names of before 1.0.0. Run  ./cryptcentral setup  once, then uninstall."
	load_settings
	step "Uninstall"
	info "Removes the service, the program, its Caddy site, network settings and kept master password."
	info "Stays: your vaults in the clouds and on disk, and the keyring, settings and log of the program"
	info "in the home of ${CC_USER:-its user} (~/.config/cryptcentral, ~/.local/state/cryptcentral)."
	confirm "Uninstall CryptCentral?" n || exit 0
	if [[ -n "$CC_USER" ]] && id "$CC_USER" >/dev/null 2>&1; then
		load_user
		remove_desktop
	fi
	systemctl disable --now "$UNIT_NAME" >>"$LOG_FILE" 2>&1 || true
	rm -f "$UNIT"
	local helper_unit
	for helper_unit in $HELPER_UNITS; do
		systemctl disable --now "$helper_unit.path" >>"$LOG_FILE" 2>&1 || true
		rm -f "$UNIT_DIR/$helper_unit.path" "$UNIT_DIR/$helper_unit.service"
	done
	rm -rf "${HELPER_DIR:?}"
	systemctl daemon-reload || true
	untune_network
	drop_fail2ban_rule
	if [[ -f "$CADDY_SITE" ]]; then
		rm -f "$CADDY_SITE"
		if grep -qx "$MARKER" "$CADDYFILE" 2>/dev/null; then
			if caddyfile_is_ours; then
				if [[ -f "$CADDYFILE.before-cryptcentral" ]]; then
					mv -f "$CADDYFILE.before-cryptcentral" "$CADDYFILE"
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
	rm -f "$BIN" "$BIN.bak" "$SELF_INSTALLED"
	ok "CryptCentral removed"
}

usage() {
	sed -n -e '/^#   sudo/p' -e '/^#   \.\/cryptcentral setup/p' "$0" | sed 's/^#//'
}

main() {
	local command="${1:-setup}"
	case "$command" in
	setup | update | back | helper | master | status | uninstall) ;;
	finish-update) command=finish_update ;;
	sweep-old-name) command=sweep_old_name ;;
	export) command=move_out ;;
	move) command=move_in ;;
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
	shift || true
	"$command" "$@"
}

# Sourced by the tests: only the functions.
if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	main "$@"
fi
