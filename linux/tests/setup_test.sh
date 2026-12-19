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
check "service comes back" yes "$(yes_no grep -qx 'Restart=always' <<<"$unit")"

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


# --- the takeover of the first CryptBridge -----------------------------------
old="$CB2_TEST_ROOT/etc/cryptbridge"
cp "$CADDYFILE" "$CB2_TEST_ROOT/own.caddy"
mkdir -p "$old/vaults" "$old/rclone" "$CB2_TEST_ROOT/var/cache/cryptbridge/1/vfsMeta" "$CB2_TEST_ROOT/usr/local/lib/cryptbridge" \
	"$CB2_TEST_ROOT/home/me/CryptBridge/Films" "$CB2_TEST_ROOT/home/me/CryptBridge/Photos" "$CB2_TEST_ROOT/home/me/Desktop" \
	"$CB2_TEST_ROOT/usr/local/bin" "$CB2_TEST_ROOT/usr/local/sbin"
printf '# Managed by CryptBridge: settings\nCB_USER=me\nCB_MOUNT_DIR=/home/me/CryptBridge\nCB_ADDRESS=old.example.org\n' >"$old/settings"
printf 'CB_VAULT_NAME=Films\nCB_SERVICE=pcloud\nCB_VAULT_STATE=on\n' >"$old/vaults/1"
printf 'CB_VAULT_NAME=Photos\nCB_SERVICE=drive\nCB_VAULT_STATE=off\n' >"$old/vaults/2"
printf '[cbcloud]\ntype = pcloud\n\n[cbvault]\ntype = crypt\nremote = cbcloud:/Films\n' >"$old/rclone/1.conf"
printf '[cbcloud]\ntype = drive\n\n[cbvault]\ntype = crypt\nremote = cbcloud:/Photos\n' >"$old/rclone/2.conf"
printf 'nginx.service enabled\n' >"$old/paused-web-servers"
echo '{"Dirty": false}' >"$CB2_TEST_ROOT/var/cache/cryptbridge/1/vfsMeta/a"
for unit in rclone-mount-1.service rclone-mount-2.service rclone-webdav.service cryptbridge-player.service; do
	: >"$CB2_TEST_ROOT/etc/systemd/system/$unit"
done
: >"$CB2_TEST_ROOT/etc/fail2ban/jail.d/cryptbridge-webdav.conf"
: >"$CB2_TEST_ROOT/usr/local/sbin/cryptbridge"
: >"$CB2_TEST_ROOT/usr/local/lib/cryptbridge/tray.py"
: >"$CB2_TEST_ROOT/home/me/Desktop/cryptbridge.desktop"
: >"$CB2_TEST_ROOT/home/me/CryptBridge/Photos/kept.txt" # never removed: not in the vault
printf '# Managed by CryptBridge: rewritten by the CryptBridge setup.\nold.example.org {\n}\n' >"$CADDYFILE"
printf 'www.example.org {\n}\n' >"$CADDYFILE.before-cryptbridge"
# The program: takes what it is given, refuses a vault called Broken.
cat >"$BIN" <<'EOF2'
#!/bin/sh
echo "$*" >>"$CB2_TEST_ROOT/program.calls"
[ "$1" = import ] && cat >>"$CB2_TEST_ROOT/program.input"
[ "$3" = Broken ] && exit 1
exit 0
EOF2
chmod 0755 "$BIN"
getent() { if [[ "$1 $2" == "passwd me" ]]; then echo "me:x:1000:1000::/home/me:/bin/bash"; fi; }
CB2_USER="" CB2_HOST="" TAKE_OVER=no
confirm() { return 0; }
choose_takeover >/dev/null 2>&1
check "takeover: user and host name of the old one" "yes me old.example.org" "$TAKE_OVER $CB2_USER $CB2_HOST"
CB2_WEB=caddy
take_over >/dev/null 2>&1
check "takeover: every vault imported with its name" "import - Films
import - Photos" "$(cat "$CB2_TEST_ROOT/program.calls")"
check "takeover: the keys handed over" 2 "$(grep -c '^\[cbvault\]' "$CB2_TEST_ROOT/program.input")"
check "takeover: old services gone" "no no no no" \
	"$(for u in rclone-mount-1 rclone-mount-2 rclone-webdav cryptbridge-player; do yes_no test -e "$CB2_TEST_ROOT/etc/systemd/system/$u.service"; done | tr '\n' ' ' | sed 's/ $//')"
check "takeover: fail2ban, command, tray, icon gone" "no no no no" \
	"$(yes_no test -e "$CB2_TEST_ROOT/etc/fail2ban/jail.d/cryptbridge-webdav.conf") $(yes_no test -e "$CB2_TEST_ROOT/usr/local/sbin/cryptbridge") $(yes_no test -e "$CB2_TEST_ROOT/usr/local/lib/cryptbridge") $(yes_no test -e "$CB2_TEST_ROOT/home/me/Desktop/cryptbridge.desktop")"
check "takeover: empty vault folder gone, one with files kept" "no yes" \
	"$(yes_no test -e "$CB2_TEST_ROOT/home/me/CryptBridge/Films") $(yes_no test -e "$CB2_TEST_ROOT/home/me/CryptBridge/Photos/kept.txt")"
check "takeover: the Caddyfile from before is back" "www.example.org {
}" "$(cat "$CADDYFILE")"
check "takeover: paused web server stays paused" "nginx.service enabled" "$(cat "$PAUSED_WEB_SERVERS")"
check "takeover: cache and settings deleted (asked)" "no no no" \
	"$(yes_no test -e "$CB2_TEST_ROOT/var/cache/cryptbridge") $(yes_no test -e "$old") $(yes_no test -e "$TAKEN_OVER")"
# A vault whose keys the program refuses: nothing of the old one changes,
# and the next run goes on after the vaults already in.
mkdir -p "$old/vaults" "$old/rclone"
printf '# Managed by CryptBridge\nCB_USER=me\nCB_ADDRESS=old.example.org\n' >"$old/settings"
printf 'CB_VAULT_NAME=Films\nCB_VAULT_STATE=on\n' >"$old/vaults/1"
printf 'CB_VAULT_NAME=Broken\nCB_VAULT_STATE=on\n' >"$old/vaults/2"
: >"$old/rclone/1.conf"
: >"$old/rclone/2.conf"
: >"$CB2_TEST_ROOT/etc/systemd/system/rclone-mount-1.service"
rm -f "$CB2_TEST_ROOT/program.calls"
(take_over >/dev/null 2>&1)
check "takeover stops at a refused vault" "yes yes" \
	"$(yes_no test -e "$CB2_TEST_ROOT/etc/systemd/system/rclone-mount-1.service") $(yes_no test -e "$old/settings")"
check "takeover: the vaults in are noted" "1" "$(cat "$TAKEN_OVER")"
printf 'CB_VAULT_NAME=Fixed\nCB_VAULT_STATE=on\n' >"$old/vaults/2"
rm -f "$CB2_TEST_ROOT/program.calls"
take_over >/dev/null 2>&1
check "takeover again: only the rest" "import - Fixed" "$(cat "$CB2_TEST_ROOT/program.calls")"
# A vault that did not connect: Enter keeps the keys of the first CryptBridge.
mkdir -p "$old"
confirm() { [[ "$2" == y ]]; }
# shellcheck disable=SC2034 # read by setup.sh
NOT_CONNECTED=1
forget_old_cryptbridge "" >/dev/null 2>&1
check "takeover: a vault not connected, the old keys kept on Enter" "no yes" "$(yes_no test -e "$old") $(yes_no test -d "$old.taken-over")"
rm -rf "$old.taken-over"
# shellcheck disable=SC2034 # read by setup.sh
NOT_CONNECTED=0
confirm() { return 0; }
# Without the takeover, the old host name is refused.
mkdir -p "$old"
printf 'CB_ADDRESS=old.example.org\n' >"$old/settings"
TAKE_OVER=no
check "old host name taken" yes "$(yes_no test "$(old_setting CB_ADDRESS)" == old.example.org)"
rm -rf "$old" "$BIN"
unset -f getent
mv "$CB2_TEST_ROOT/own.caddy" "$CADDYFILE"


# --- moving: packed on the old server, placed on the new one -----------------
USER_KEYRING="$CB2_TEST_ROOT/home/me/.local/state/cryptbridge-v2/keyring.json"
mkdir -p "$CB2_TEST_ROOT/home/me/.local/state/cryptbridge-v2/cache/vfs" "$CB2_TEST_ROOT/home/me/.config/cryptbridge-v2"
echo '{"keyring":1}' >"$USER_KEYRING"
echo big >"$CB2_TEST_ROOT/home/me/.local/state/cryptbridge-v2/cache/vfs/film.mkv"
echo 'port=47824' >"$CB2_TEST_ROOT/home/me/.config/cryptbridge-v2/cryptbridge-v2.ini"
CB2_USER=me CB2_HOST=vault.example.org CB2_WEB=caddy
save_settings
confirm() { return 0; }
stop_tray() { :; }
load_user() { :; }
move_file="$CB2_TEST_ROOT/move.tar"
move_out "$move_file" >/dev/null 2>&1
check "move: packed, for root only" "yes 600" "$(yes_no test -f "$move_file") $(stat -c %a "$move_file" 2>/dev/null)"
check "move: no cache, no log" "no no" \
	"$(yes_no grep -q film.mkv <(tar -tf "$move_file")) $(yes_no grep -q '\.log$' <(tar -tf "$move_file"))"
check "move: the answers read as text" "me vault.example.org" "$(move_answer "$move_file" CB2_USER) $(move_answer "$move_file" CB2_HOST)"
check "move file accepted" yes "$( (check_move_file "$move_file" >/dev/null 2>&1) && echo yes || echo no)"
mkdir -p "$CB2_TEST_ROOT/bad/.config" && ln -s /etc "$CB2_TEST_ROOT/bad/.config/cryptbridge-v2"
tar -cf "$CB2_TEST_ROOT/bad.tar" -C "$CB2_TEST_ROOT/bad" .config/cryptbridge-v2 2>/dev/null
check "move file with a link refused" no "$( (check_move_file "$CB2_TEST_ROOT/bad.tar" >/dev/null 2>&1) && echo yes || echo no)"
tar -cf "$CB2_TEST_ROOT/bad2.tar" -C "$CB2_TEST_ROOT" etc/caddy 2>/dev/null
check "move file with other paths refused" no "$( (check_move_file "$CB2_TEST_ROOT/bad2.tar" >/dev/null 2>&1) && echo yes || echo no)"
# The new server: a keyring of its own is kept aside.
echo '{"keyring":"new"}' >"$USER_KEYRING"
rm -rf "$CB2_TEST_ROOT/home/me/.config/cryptbridge-v2"
: >"$CREDENTIAL"
MOVE_FILE="$move_file"
place_moved_files >/dev/null 2>&1
check "move: keyring and settings placed" '{"keyring":1} port=47824' \
	"$(cat "$USER_KEYRING") $(cat "$CB2_TEST_ROOT/home/me/.config/cryptbridge-v2/cryptbridge-v2.ini")"
check "move: the keyring there kept aside" '{"keyring":"new"}' "$(cat "$USER_KEYRING.before-move")"
check "move: the master password asked anew" no "$(yes_no test -e "$CREDENTIAL")"
# shellcheck disable=SC2034 # read by setup.sh
MOVE_FILE=""
unset -f stop_tray load_user

# --- the update from the page: the helper, and the way back ------------------
CB2_USER=me
install_update_helper >/dev/null 2>&1
check "helper: path and service for update and back" "yes yes yes yes" \
	"$(for u in cryptbridge-v2-update.path cryptbridge-v2-update.service cryptbridge-v2-back.path cryptbridge-v2-back.service; do yes_no test -s "$UNIT_DIR/$u"; done | tr '\n' ' ' | sed 's/ $//')"
check "helper: the path unit watches the request of the program" "PathExists=/var/lib/cryptbridge-v2/requests/update" \
	"$(grep '^PathExists=' "$UNIT_DIR/cryptbridge-v2-update.path")"
check "helper: the service runs only this script, as update" "ExecStart=/usr/local/sbin/cryptbridge-v2-setup helper update" \
	"$(grep '^ExecStart=' "$UNIT_DIR/cryptbridge-v2-update.service")"
check "helper: a folder for the requests, for the user only" "700" "$(stat -c %a "$HELPER_REQUESTS")"
# A request is taken away before the work; the outcome is kept for the page.
fake="$CB2_TEST_ROOT/fake-setup"
printf '#!/bin/sh\nif [ "$1" = back ]; then printf "  \\033[31m✗ There is no version from before an update.\\033[0m\\n" >&2; exit 1; fi\necho updated\n' >"$fake"
chmod 0755 "$fake"
: >"$HELPER_REQUESTS/update"
HELPER_SELF="$fake" helper update >/dev/null 2>&1
check "helper: request gone, outcome ok" "no ok" "$(yes_no test -e "$HELPER_REQUESTS/update") $(cut -d' ' -f2 "$HELPER_RESULT")"
: >"$HELPER_REQUESTS/back"
(HELPER_SELF="$fake" helper back >/dev/null 2>&1) || true
check "helper: a failure with its reason, without colours" "failed There is no version from before an update." "$(cut -d' ' -f2- "$HELPER_RESULT")"
check "helper: only update and back" no "$( (helper uninstall >/dev/null 2>&1) && echo yes || echo no)"
# back swaps the program and the one of before; twice is where it began.
mkdir -p "$(dirname "$BIN")"
printf '#!/bin/sh\necho new\n' >"$BIN"
printf '#!/bin/sh\necho old\n' >"$BIN.bak"
chmod 0755 "$BIN" "$BIN.bak"
load_user() { :; }
back >/dev/null 2>&1
check "back: the version of before runs, this one is kept" "old new" "$("$BIN") $("$BIN.bak")"
back >/dev/null 2>&1
check "back twice: as it was" "new old" "$("$BIN") $("$BIN.bak")"
rm -f "$BIN.bak"
check "back without a version of before" no "$( (back >/dev/null 2>&1) && echo yes || echo no)"
# An update renews the unit of an older setup.
sed -i 's/^Restart=always$/Restart=on-failure/' "$UNIT"
install_update_helper() { :; }
finish_update >/dev/null 2>&1
check "update: the service comes back after any end" yes "$(yes_no grep -qx 'Restart=always' "$UNIT")"
unset -f install_update_helper
rm -f "$BIN"
unset -f load_user

# --- the network for streaming (0.38.4) -------------------------------------
mkdir -p "$(dirname "$NET_CC")"
echo "reno cubic bbr" >"$NET_CC"
tune_network >/dev/null 2>&1
check "network: BBR and no slow start" "$MARKER
# Faster streaming: see tune_network in cryptbridge-v2-setup. Removed on uninstall.
net.ipv4.tcp_congestion_control = bbr
net.ipv4.tcp_slow_start_after_idle = 0" "$(cat "$NET_TUNING")"
check "network: BBR loaded at boot" "$MARKER
tcp_bbr" "$(cat "$NET_MODULE")"
tune_network >/dev/null 2>&1
check "network again: nothing doubled" 4 "$(wc -l <"$NET_TUNING")"
printf 'net.ipv4.tcp_congestion_control=cubic\n' >"$CB2_TEST_ROOT/etc/sysctl.d/99-own.conf"
tune_network >/dev/null 2>&1
check "network: the admin's congestion control stays" "no no" \
	"$(yes_no grep -q bbr "$NET_TUNING") $(yes_no test -e "$NET_MODULE")"
rm -f "$CB2_TEST_ROOT/etc/sysctl.d/99-own.conf"
echo "reno cubic" >"$NET_CC"
tune_network >/dev/null 2>&1
check "network: a kernel without BBR keeps its own" "no yes" \
	"$(yes_no grep -q bbr "$NET_TUNING") $(yes_no grep -q 'slow_start_after_idle = 0' "$NET_TUNING")"
echo "reno cubic bbr" >"$NET_CC"
untune_network
check "network: taken back" "no no" "$(yes_no test -e "$NET_TUNING") $(yes_no test -e "$NET_MODULE")"
tune_network >/dev/null 2>&1

# --- the uninstall leaves a Caddyfile of one's own as it was -----------------
confirm() { [[ "$1" == "Uninstall CryptBridge-v2?" ]]; }
systemctl() { :; }
ufw() { :; }
install -d "$CONF_DIR"
# --- the setup the program carries (since 0.31) -------------------------------
mkdir -p "$(dirname "$BIN")" "$(dirname "$SELF_INSTALLED")"
printf '#!/usr/bin/env bash\ncase "$1" in setup-script) printf "#!/usr/bin/env bash\\necho new setup\\n" ;; esac\n' >"$BIN"
chmod +x "$BIN"
echo old >"$SELF_INSTALLED"
check "setup taken from the program" "yes #!/usr/bin/env bash
echo new setup" "$(yes_no self_from_program) $(cat "$SELF_INSTALLED")"
printf '#!/usr/bin/env bash\nexit 2\n' >"$BIN"
echo old >"$SELF_INSTALLED"
check "a program without the setup changes nothing" "no old" "$(yes_no self_from_program) $(cat "$SELF_INSTALLED")"
printf '#!/usr/bin/env bash\nprintf "#!/usr/bin/env bash\\nif then\\n"\n' >"$BIN"
check "a broken setup is not installed" "no old" "$(yes_no self_from_program) $(cat "$SELF_INSTALLED")"
rm -f "$BIN" "$SELF_INSTALLED"

uninstall >/dev/null 2>&1
check "own Caddyfile after uninstall" "www.example.org {
	root * /var/www
	file_server
}
" "$(cat "$CADDYFILE")
"
check "everything of the setup gone" "no no no no no no no" \
	"$(yes_no test -e "$CADDY_SITE") $(yes_no test -e "$UNIT") $(yes_no test -e "$F2B_JAIL") $(yes_no test -e "$F2B_FILTER") $(yes_no test -e "$CONF_DIR") $(yes_no test -e "$UNIT_DIR/cryptbridge-v2-update.path") $(yes_no test -e "$HELPER_DIR")"
check "network settings gone with the uninstall" "no no" "$(yes_no test -e "$NET_TUNING") $(yes_no test -e "$NET_MODULE")"

if ((failures)); then
	printf '\n%d test(s) failed\n' "$failures"
	exit 1
fi
printf '\nall tests passed\n'
