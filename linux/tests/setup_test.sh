#!/usr/bin/env bash
# CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2)
# Copyright (C) 2026 burnersen
# SPDX-License-Identifier: GPL-3.0-only
#
# Tests the functions of setup.sh that need no root rights, with every
# system path below a test folder.
#
#   bash linux/tests/setup_test.sh
#
# With caddy and fail2ban installed it also checks the Caddyfile with
# Caddy and the fail2ban filter against log lines of the program.

set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
CB2_TEST_ROOT="$(mktemp -d)"
export CB2_TEST_ROOT
mkdir -p "$CB2_TEST_ROOT/var/log" "$CB2_TEST_ROOT/etc/caddy" "$CB2_TEST_ROOT/etc/fail2ban/filter.d" \
	"$CB2_TEST_ROOT/etc/fail2ban/jail.d" "$CB2_TEST_ROOT/etc/systemd/system" "$CB2_TEST_ROOT/home/me"

# shellcheck source=../setup.sh
. "$here/../setup.sh"
set +e     # the tests check results themselves
trap - ERR # setup.sh's error trap would end the test run
trap 'rm -rf "$CB2_TEST_ROOT"' EXIT

failures=0
check() { # check "name" expected actual
	if [[ "$2" == "$3" ]]; then
		printf 'ok    %s\n' "$1"
	else
		printf 'FAIL  %s\n      expected: %q\n      actual:   %q\n' "$1" "$2" "$3"
		failures=$((failures + 1))
	fi
}
yes_no() { "$@" && echo yes || echo no; }

# The user of the program, without getent and id.
# shellcheck disable=SC2034 # read by setup.sh
CB2_USER=me CB2_GROUP=me CB2_HOME=/home/me
USER_INI="$CB2_TEST_ROOT$CB2_HOME/.config/cryptbridge-v2/cryptbridge-v2.ini"
USER_LOG="$CB2_TEST_ROOT$CB2_HOME/.local/state/cryptbridge-v2/cryptbridge-v2.log"
USER_AUTOSTART="$CB2_TEST_ROOT$CB2_HOME/.config/autostart/cryptbridge-v2.desktop"
CB2_HOST=vault.example.org

# --- host names -----------------------------------------------------------
check "host name" yes "$(yes_no valid_host vault.example.org)"
check "host name with digits and dashes" yes "$(yes_no valid_host my-vault2.duckdns.org)"
check "no IP address" no "$(yes_no valid_host 192.0.2.10)"
check "no single word" no "$(yes_no valid_host localhost)"
check "no port" no "$(yes_no valid_host vault.example.org:443)"
check "no scheme" no "$(yes_no valid_host https://vault.example.org)"
check "no leading dash" no "$(yes_no valid_host -x.example.org)"

# --- the settings of the program: own lines stay -------------------------
mkdir -p "$(dirname "$USER_INI")" "$(dirname "$USER_AUTOSTART")"
printf '# comment\nport=47900\n  openBrowser = true\ncacheMaxGB=50\n' >"$USER_INI"
: >"$USER_AUTOSTART"
as_user() { "$@"; }
write_settings_of_program >/dev/null
check "settings of the program" "# comment
port=47900
openBrowser=false
cacheMaxGB=50
remoteAddress=127.0.0.1:47824
remoteHosts=vault.example.org
trustProxy=true
ownerFromOtherDevices=true" "$(cat "$USER_INI")"
write_settings_of_program >/dev/null
check "settings again: nothing doubled" 8 "$(wc -l <"$USER_INI")"
check "log there for fail2ban" yes "$(yes_no test -f "$USER_LOG")"
check "start with the desktop off" "no yes" "$(yes_no test -e "$USER_AUTOSTART") $(yes_no test -e "$USER_AUTOSTART.off")"

# --- the answers of the setup: read back as values only ----------------------
CB2_WEB='caddy; touch /tmp/never'
save_settings
CB2_USER="" CB2_HOST="" CB2_WEB=""
load_settings
check "settings read back" "me vault.example.org caddy; touch /tmp/never" "$CB2_USER $CB2_HOST $CB2_WEB"
CB2_WEB=caddy

# --- the service ---------------------------------------------------------
write_unit >/dev/null
unit="$(cat "$UNIT")"
check "service user" yes "$(yes_no grep -qx 'User=me' <<<"$unit")"
check "service start" yes "$(yes_no grep -qx "ExecStart=/usr/local/bin/cryptbridge-v2 -no-browser -no-tray" <<<"$unit")"
check "service credential" yes "$(yes_no grep -qx "LoadCredentialEncrypted=master:$CREDENTIAL" <<<"$unit")"
check "service comes back" yes "$(yes_no grep -qx 'Restart=on-failure' <<<"$unit")"

# --- Caddy ------------------------------------------------------------------
site="import /etc/caddy/cryptbridge-v2.caddy"
# The Caddyfile of the package: replaced, kept as a copy.
printf ':80 {\n\troot * /usr/share/caddy\n\tfile_server\n}\n' >"$CADDYFILE"
write_caddy >/dev/null 2>&1
check "package Caddyfile replaced" "$MARKER
$site" "$(cat "$CADDYFILE")"
check "package Caddyfile kept" yes "$(yes_no grep -q /usr/share/caddy "$CADDYFILE.before-cryptbridge-v2")"
check "site" yes "$(yes_no grep -qx 'vault.example.org {' "$CADDY_SITE")"
write_caddy >/dev/null 2>&1
check "ours again: the same" "$MARKER
$site" "$(cat "$CADDYFILE")"
# A Caddyfile of one's own: one line more, once.
rm -f "$CADDYFILE.before-cryptbridge-v2"
printf 'www.example.org {\n\troot * /var/www\n\tfile_server\n}\n' >"$CADDYFILE"
write_caddy >/dev/null 2>&1
write_caddy >/dev/null 2>&1
check "own Caddyfile: site added once" 1 "$(grep -cxF "$site" "$CADDYFILE")"
check "own Caddyfile: its site stays" yes "$(yes_no grep -qx 'www.example.org {' "$CADDYFILE")"
if command -v caddy >/dev/null; then
	sed "s#^$site\$#import $CADDY_SITE#" "$CADDYFILE" >"$CB2_TEST_ROOT/check.caddy"
	valid() { caddy validate --config "$CB2_TEST_ROOT/check.caddy" --adapter caddyfile >/dev/null 2>&1; }
	check "Caddy accepts it" yes "$(yes_no valid)"
fi

# --- fail2ban -----------------------------------------------------------------
setup_fail2ban >/dev/null
check "jail reads the log of the program" yes "$(yes_no grep -qx 'logpath  = /home/me/.local/state/cryptbridge-v2/cryptbridge-v2.log' "$F2B_JAIL")"
if command -v fail2ban-regex >/dev/null; then
	cat >"$CB2_TEST_ROOT/sample.log" <<'EOF'
time=2026-12-07T10:00:00.123+01:00 level=WARN msg="WebDAV sign-in refused" client=198.51.100.9
time=2026-12-07T10:00:01.123+01:00 level=WARN msg="sign-in from another device refused" client=198.51.100.10
time=2026-12-07T10:00:02.123+01:00 level=WARN msg="owner sign-in from another device refused" client=2001:db8::5
time=2026-12-07T10:00:03.123+01:00 level=INFO msg="signed in from another device" account=abc client=198.51.100.11
time=2026-12-07T10:00:04.123+01:00 level=WARN msg="door: a form from another site was refused" origin=http://x
EOF
	out="$(fail2ban-regex "$CB2_TEST_ROOT/sample.log" "$F2B_FILTER" 2>&1)"
	check "fail2ban counts the refusals only" "Lines: 5 lines, 0 ignored, 3 matched, 2 missed" "$(grep -o 'Lines: .* missed' <<<"$out")"
fi
# The program writes exactly these messages (internal/server).
for msg in "WebDAV sign-in refused" "sign-in from another device refused" "owner sign-in from another device refused"; do
	check "the program logs: $msg" yes "$(yes_no grep -rqF "\"$msg\"" "$here/../../internal/server")"
done

# --- the desktop: icons, bookmark, thumbnails, tray icon -------------------
USER_MOUNT_DIR="$CB2_HOME/CryptBridge-v2"
TRAY_AUTOSTART="$CB2_TEST_ROOT$CB2_HOME/.config/autostart/$TRAY_AUTOSTART_NAME"
BOOKMARKS="$CB2_TEST_ROOT$CB2_HOME/.config/gtk-3.0/bookmarks"
TUMBLER_RC="$CB2_TEST_ROOT$CB2_HOME/.config/tumbler/tumbler.rc"
out="$(setup_desktop)"
check "no desktop: nothing made" "no no" "$(yes_no test -e "$TRAY_AUTOSTART") $(yes_no test -e "$CB2_TEST_ROOT$CB2_HOME/Desktop")"
mkdir -p "$CB2_TEST_ROOT/usr/share/xsessions" "$CB2_TEST_ROOT/etc/xdg/tumbler"
: >"$CB2_TEST_ROOT/usr/share/xsessions/xfce.desktop"
printf '[JPEGThumbnailer]\nExcludes=\n[FfmpegThumbnailer]\nDisabled=false\nExcludes=\n[GstThumbnailer]\nExcludes=/media;\n' \
	>"$CB2_TEST_ROOT/etc/xdg/tumbler/tumbler.rc"
mkdir -p "$(dirname "$BOOKMARKS")"
echo "file:///home/me/Music Music" >"$BOOKMARKS"
setup_desktop >/dev/null
setup_desktop >/dev/null # a second run changes nothing
desk="$CB2_TEST_ROOT$CB2_HOME/Desktop"
check "three icons, runnable" "yes yes yes" \
	"$(yes_no test -x "$desk/cryptbridge-v2-page.desktop") $(yes_no test -x "$desk/cryptbridge-v2-vaults.desktop") $(yes_no test -x "$desk/cryptbridge-v2-menu.desktop")"
check "page icon opens the page" yes "$(yes_no grep -qx 'Exec=/usr/local/bin/cryptbridge-v2 open' "$desk/cryptbridge-v2-page.desktop")"
check "menu icon in a terminal" "yes yes" \
	"$(yes_no grep -qx 'Exec=/usr/local/bin/cryptbridge-v2 menu' "$desk/cryptbridge-v2-menu.desktop") $(yes_no grep -qx 'Terminal=true' "$desk/cryptbridge-v2-menu.desktop")"
check "folder of the drives made" yes "$(yes_no test -d "$CB2_TEST_ROOT$USER_MOUNT_DIR")"
check "bookmark once, own ones kept" "file:///home/me/Music Music
file:///home/me/CryptBridge-v2 CryptBridge-v2" "$(cat "$BOOKMARKS")"
check "no thumbnails of films, once" "[JPEGThumbnailer]
Excludes=
[FfmpegThumbnailer]
Disabled=false
Excludes=/home/me/CryptBridge-v2;
[GstThumbnailer]
Excludes=/home/me/CryptBridge-v2;/media;" "$(cat "$TUMBLER_RC")"
check "tray icon with the desktop" yes "$(yes_no grep -qx 'Exec=/usr/local/bin/cryptbridge-v2 tray' "$TRAY_AUTOSTART")"
# Switched off in the desktop's settings, it stays off.
printf '[Desktop Entry]\nHidden=true\n' >"$TRAY_AUTOSTART"
setup_desktop >/dev/null
check "tray icon switched off stays off" yes "$(yes_no grep -qx 'Hidden=true' "$TRAY_AUTOSTART")"
remove_desktop
check "icons and tray icon gone" "no no no no" \
	"$(yes_no test -e "$desk/cryptbridge-v2-page.desktop") $(yes_no test -e "$desk/cryptbridge-v2-vaults.desktop") $(yes_no test -e "$desk/cryptbridge-v2-menu.desktop") $(yes_no test -e "$TRAY_AUTOSTART")"
check "bookmark gone, own ones kept" "file:///home/me/Music Music" "$(cat "$BOOKMARKS")"
check "thumbnails as before" "Excludes=
Excludes=
Excludes=/media;" "$(grep '^Excludes=' "$TUMBLER_RC")"

# --- the uninstall leaves a Caddyfile of one's own as it was -----------------
confirm() { [[ "$1" == "Uninstall CryptBridge-v2?" ]]; }
systemctl() { :; }
ufw() { :; }
install -d "$CONF_DIR"
uninstall >/dev/null 2>&1
check "own Caddyfile after uninstall" "www.example.org {
	root * /var/www
	file_server
}
" "$(cat "$CADDYFILE")
"
check "everything of the setup gone" "no no no no no" \
	"$(yes_no test -e "$CADDY_SITE") $(yes_no test -e "$UNIT") $(yes_no test -e "$F2B_JAIL") $(yes_no test -e "$F2B_FILTER") $(yes_no test -e "$CONF_DIR")"

if ((failures)); then
	printf '\n%d test(s) failed\n' "$failures"
	exit 1
fi
printf '\nall tests passed\n'
