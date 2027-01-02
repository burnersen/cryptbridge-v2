#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# Tests how setup.sh gives a server of before 1.0.0 (CryptBridge-v2) its
# names of today: the whole move, a move that fails at each of its steps (the
# server has to be as it was, file by file), one cut off in the middle, and
# the file of a move to a new server packed before. Below a test folder,
# without root rights; the real thing with systemd runs in the CI
# (.github/ci/server-move.sh).
#
#   bash linux/tests/rename_test.sh

set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
CC_TEST_ROOT="$(mktemp -d)"
export CC_TEST_ROOT
trap 'rm -rf "${CC_TEST_ROOT:?}"' EXIT

# shellcheck source=../setup.sh
. "$here/../setup.sh"
set +e
trap - ERR
trap 'rm -rf "${CC_TEST_ROOT:?}" "${before:-/nonexistent}"' EXIT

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

id() { if [[ "$*" == "-gn me" ]]; then echo me; else command id "$@"; fi; }
getent() { echo "me:x:1000:1000::/home/me:/bin/bash"; }
as_user() { "$@"; }
# shellcheck disable=SC2034 # read by setup.sh
ARCH=x86_64
home="$CC_TEST_ROOT/home/me"

# program FILE VERSION-LINE SETUP-LINE: a program with a setup in it.
program() {
	mkdir -p "$(dirname "$1")"
	printf '#!/bin/sh\ncase "$1" in\n-version) echo "%s" ;;\nsetup-script) printf "#!/usr/bin/env bash\\n%s\\n" ;;\nesac\n' "$2" "$3" >"$1"
	chmod 0755 "$1"
}

# old_server: as the setup of 0.73.2 leaves a server with Caddy and a desktop.
old_server() {
	local d
	find "$CC_TEST_ROOT" -mindepth 1 -delete
	for d in var/log var/lib/cryptbridge-v2/requests etc/caddy etc/cryptbridge-v2 etc/systemd/system etc/sysctl.d \
		etc/modules-load.d usr/local/sbin home/me/.config/cryptbridge-v2 home/me/.config/autostart home/me/.config/gtk-3.0 \
		home/me/.config/tumbler home/me/.local/state/cryptbridge-v2/thumbs/2 home/me/.local/state/cryptbridge-v2/cache/vfs \
		home/me/CryptBridge-v2/Films home/me/Desktop; do mkdir -p "$CC_TEST_ROOT/$d"; done
	printf '# Managed by CryptBridge-v2: the answers\nCB2_USER=me\nCB2_HOST=vault.example.org\nCB2_WEB=caddy\n' >"$CC_TEST_ROOT/etc/cryptbridge-v2/settings"
	echo sealed >"$CC_TEST_ROOT/etc/cryptbridge-v2/master.cred"
	printf '[Service]\nExecStart=/usr/local/bin/cryptbridge-v2 -no-browser -no-tray\n' >"$CC_TEST_ROOT/etc/systemd/system/cryptbridge-v2.service"
	for d in update back; do
		echo "path $d" >"$CC_TEST_ROOT/etc/systemd/system/cryptbridge-v2-$d.path"
		echo "service $d" >"$CC_TEST_ROOT/etc/systemd/system/cryptbridge-v2-$d.service"
	done
	program "$CC_TEST_ROOT/usr/local/bin/cryptbridge-v2" "CryptBridge-v2 0.73.2" "echo old setup"
	"$CC_TEST_ROOT/usr/local/bin/cryptbridge-v2" setup-script >"$CC_TEST_ROOT/usr/local/sbin/cryptbridge-v2-setup"
	chmod 0755 "$CC_TEST_ROOT/usr/local/sbin/cryptbridge-v2-setup"
	printf '# Managed by CryptBridge-v2\nvault.example.org {\n\treverse_proxy 127.0.0.1:47824\n}\n' >"$CC_TEST_ROOT/etc/caddy/cryptbridge-v2.caddy"
	printf 'www.example.org {\n}\n# Managed by CryptBridge-v2\nimport /etc/caddy/cryptbridge-v2.caddy\n' >"$CC_TEST_ROOT/etc/caddy/Caddyfile"
	printf 'www.example.org {\n}\n' >"$CC_TEST_ROOT/etc/caddy/Caddyfile.before-cryptbridge-v2"
	echo bbr >"$CC_TEST_ROOT/etc/sysctl.d/90-cryptbridge-v2.conf"
	echo tcp_bbr >"$CC_TEST_ROOT/etc/modules-load.d/cryptbridge-v2.conf"
	echo log >"$CC_TEST_ROOT/var/log/cryptbridge-v2-setup.log"
	echo '{"keyring":1}' >"$home/.local/state/cryptbridge-v2/keyring.json"
	echo 'msg="unlocked by the service"' >"$home/.local/state/cryptbridge-v2/cryptbridge-v2.log"
	echo older >"$home/.local/state/cryptbridge-v2/cryptbridge-v2.log.1"
	echo picture >"$home/.local/state/cryptbridge-v2/thumbs/2/a"
	echo film >"$home/.local/state/cryptbridge-v2/cache/vfs/film.mkv"
	echo 'port=47824' >"$home/.config/cryptbridge-v2/cryptbridge-v2.ini"
	printf '[Desktop Entry]\nName=CryptBridge-v2\nExec=/usr/local/bin/cryptbridge-v2 open\n' >"$home/Desktop/cryptbridge-v2-page.desktop"
	printf '[Desktop Entry]\nExec=/usr/local/bin/cryptbridge-v2 tray\nHidden=true\n' >"$home/.config/autostart/cryptbridge-v2-tray.desktop"
	printf 'file:///home/me/Music\nfile:///home/me/CryptBridge-v2 CryptBridge-v2\n' >"$home/.config/gtk-3.0/bookmarks"
	printf '[FfmpegThumbnailer]\nExcludes=/home/me/CryptBridge-v2;/srv\n' >"$home/.config/tumbler/tumbler.rc"
	program "$CC_TEST_ROOT/new-program" "CryptCentral 1.0.0" "echo new setup"
	export CC_BINARY="$CC_TEST_ROOT/new-program"
}

# picture: every file of the server with its content, without logs.
picture() {
	(cd "$CC_TEST_ROOT" && find . \( -type f -o -type l \) ! -path './var/log/*' ! -name new-program -printf '%p %m %l ' -exec sh -c '[ -L "$1" ] && echo || cksum <"$1"' _ {} \; | sort)
}

# --- the whole move -----------------------------------------------------------
old_server
# shellcheck disable=SC2034 # read by setup.sh
CC_USER=me
load_user # the paths of today, for the checks
(take_new_name) >"$CC_TEST_ROOT/out" 2>&1
check "move: ended well" 0 $?
check "move: nothing of the old name but the link and what the old script still uses" \
	"./etc/systemd/system/cryptbridge-v2-back.service
./etc/systemd/system/cryptbridge-v2-update.service
./home/me/.local/state/cryptcentral/before-1.0.0/cryptbridge-v2.ini
./home/me/.local/state/cryptcentral/before-1.0.0/cryptbridge-v2.log
./home/me/.local/state/cryptcentral/before-1.0.0/cryptbridge-v2.log.1
./home/me/CryptBridge-v2
./var/lib/cryptbridge-v2
./var/log/cryptbridge-v2-setup.log" "$(cd "$CC_TEST_ROOT" && find . -iname '*cryptbridge-v2*' | sort)"
check "move: nothing says the old name inside" "" \
	"$(cd "$CC_TEST_ROOT" && grep -rIil 'cryptbridge-v2' --exclude-dir=before-1.0.0 --exclude-dir=log --exclude=cryptcentral-setup etc usr home | grep -v 'cryptbridge-v2-' || true)"
check "move: keyring, pictures, cache, settings" '{"keyring":1} picture film port=47824' \
	"$(cat "$home/.local/state/cryptcentral/"{keyring.json,thumbs/2/a,cache/vfs/film.mkv} "$home/.config/cryptcentral/cryptcentral.ini" | tr '\n' ' ' | sed 's/ $//')"
check "move: the log goes on" yes "$(yes_no grep -q unlocked "$home/.local/state/cryptcentral/cryptcentral.log")"
check "move: answers and master password" "sealed CC_USER=me CC_HOST=vault.example.org CC_WEB=caddy" \
	"$(cat "$CC_TEST_ROOT/etc/cryptcentral/master.cred") $(grep ^CC_ "$SETTINGS_FILE" | tr '\n' ' ' | sed 's/ $//')"
check "move: the service" "ExecStart=/usr/local/bin/cryptcentral -no-browser -no-tray" "$(grep ^ExecStart= "$UNIT")"
check "move: the program" "CryptCentral 1.0.0" "$("$BIN" -version)"
check "move: a Caddyfile of one's own keeps the rest" "www.example.org {
}
$MARKER
$CADDY_IMPORT" "$(cat "$CADDYFILE")"
check "move: the site" "$MARKER" "$(head -n1 "$CADDY_SITE")"
check "move: a link for programs that save there" "CryptCentral yes" "$(readlink "$home/CryptBridge-v2") $(yes_no test -d "$home/CryptBridge-v2/Films")"
check "move: icon" "Exec=/usr/local/bin/cryptcentral open" "$(grep ^Exec= "$home/Desktop/cryptcentral-page.desktop")"
check "move: icons taken away stay away" no "$(yes_no test -e "$home/Desktop/cryptcentral-menu.desktop")"
check "move: a tray icon switched off stays off" yes "$(yes_no grep -qx Hidden=true "$home/.config/autostart/cryptcentral-tray.desktop")"
check "move: bookmark" "file:///home/me/CryptCentral CryptCentral" "$(tail -n1 "$home/.config/gtk-3.0/bookmarks")"
check "move: no thumbnails" "Excludes=/home/me/CryptCentral;/srv" "$(tail -n1 "$home/.config/tumbler/tumbler.rc")"
check "move: no second time" no "$(yes_no old_name_here)"
sweep_old_name
check "sweep: only the link and the copies are left" "./home/me/.local/state/cryptcentral/before-1.0.0/cryptbridge-v2.ini
./home/me/.local/state/cryptcentral/before-1.0.0/cryptbridge-v2.log
./home/me/.local/state/cryptcentral/before-1.0.0/cryptbridge-v2.log.1
./home/me/CryptBridge-v2" "$(cd "$CC_TEST_ROOT" && find . -iname '*cryptbridge-v2*' | sort)"
check "sweep: the old log is kept in the new one" yes "$(yes_no grep -qx log "$LOG_FILE")"

# --- a failure at every step: as it was before ---------------------------------
before="$(mktemp)"
for at in install_program keep_small_files save_settings install_self_from rename_caddy write_unit install_update_helper; do
	old_server
	picture >"$before"
	# "after" the step itself: what it did has to be undone too.
	out="$(
		eval "real_$(declare -f "$at")"
		eval "$at() { real_$at \"\$@\"; echo '{\"keyring\":\"written by the new one\"}' >\"\$USER_KEYRING\" 2>/dev/null; die 'made to fail'; }"
		take_new_name 2>&1
	)"
	check "fails after $at: says so" "1 yes" "$? $(yes_no grep -q 'made to fail' <<<"$out")"
	check "fails after $at: everything as it was" "" "$(picture | diff "$before" -)"
done

# A command that fails by itself, and Ctrl+C.
old_server
picture >"$before"
(
	set -Eeuo pipefail
	save_settings() { false; }
	take_new_name
) >/dev/null 2>&1
check "an error nobody caught: everything as it was" "1 " "$? $(picture | diff "$before" -)"
old_server
(
	write_unit() { kill -INT "$BASHPID"; sleep 1; }
	take_new_name
) >/dev/null 2>&1
check "stopped by hand: everything as it was" "130 " "$? $(picture | diff "$before" -)"

# --- the update put the new program in the old place already --------------------
updated_server() {
	old_server
	mv "$V2_BIN" "$V2_BIN.bak"
	cp "$CC_TEST_ROOT/new-program" "$V2_BIN"
	"$V2_BIN" setup-script >"$V2_SELF"
	unset CC_BINARY
}
old_server
picture >"$before"
updated_server
(
	write_unit() { die "made to fail"; }
	finish_update
) >/dev/null 2>&1
check "update that fails: the version of before is back, with its setup" "1 " "$? $(picture | diff "$before" -)"
updated_server
(finish_update) >/dev/null 2>&1
check "update: moved" "0 CryptCentral 1.0.0 no no" "$? $("$BIN" -version) $(yes_no test -e "$V2_BIN") $(yes_no test -e "$V2_BIN.bak")"

# The units of before start this script once it is there: request and outcome
# are in the folder of before, or the same request would start it for ever.
updated_server
: >"$V2_HELPER_DIR/requests/update"
program "$CC_TEST_ROOT/fake-setup" x y
(HELPER_SELF="$CC_TEST_ROOT/fake-setup" helper update) >/dev/null 2>&1
check "asked by the units of before" "no ok" "$(yes_no test -e "$V2_HELPER_DIR/requests/update") $(cut -d' ' -f2 "$V2_HELPER_DIR/result")"

# --- cut off in the middle (power) -----------------------------------------------
for at in rename_home save_settings rename_caddy write_unit install_update_helper drop_old_files; do
	updated_server
	(
		eval "$at() { kill -9 \"\$BASHPID\"; }"
		take_new_name
	) >/dev/null 2>&1
	(take_new_name) >"$CC_TEST_ROOT/out" 2>&1
	check "cut off at $at: the next run ends it" "0 no {\"keyring\":1} yes" \
		"$? $(yes_no old_name_here) $(cat "$USER_KEYRING") $(yes_no test -d "$home/CryptBridge-v2/Films")"
	updated_server
	(
		eval "$at() { kill -9 \"\$BASHPID\"; }"
		take_new_name
	) >/dev/null 2>&1
	(
		write_unit() { die "made to fail"; }
		take_new_name
	) >/dev/null 2>&1
	check "cut off at $at, then a failure: as it was before" "1 " "$? $(picture | diff "$before" -)"
done

# --- two keyrings: nothing is touched --------------------------------------------
old_server
mkdir -p "$home/.local/state/cryptcentral"
echo other >"$home/.local/state/cryptcentral/keyring.json"
picture >"$before"
(take_new_name) >/dev/null 2>&1
check "two keyrings: nothing touched" "1 " "$? $(picture | diff "$before" -)"

# --- an old program without a server setup ----------------------------------------
old_server
rm -rf "${V2_CONF_DIR:?}" "${V2_UNIT:?}"
take_old_home >/dev/null 2>&1
check "old folders without a setup: taken over" '{"keyring":1} no' "$(cat "$USER_KEYRING") $(yes_no test -e "$V2_KEEP")"

# --- the file of a move to a new server, packed before 1.0.0 ------------------------
old_server
file="$CC_TEST_ROOT/cryptbridge-v2-move.tar"
tar -cf "$file" -C "$home" --exclude=.local/state/cryptbridge-v2/cache --exclude='*.log' --exclude='*.log.*' \
	.config/cryptbridge-v2 .local/state/cryptbridge-v2 -C "$V2_CONF_DIR" settings
check "old move file accepted" yes "$( (check_move_file "$file" >/dev/null 2>&1) && echo yes || echo no)"
check "old move file: the answers" "me vault.example.org" "$(move_answer "$file" USER) $(move_answer "$file" HOST)"
rm -rf "${home:?}/.local" "${home:?}/.config"
# shellcheck disable=SC2034 # read by setup.sh
MOVE_FILE="$file"
place_moved_files >/dev/null 2>&1
check "old move file: in the folders of today" '{"keyring":1} port=47824 no' \
	"$(cat "$USER_KEYRING" "$USER_INI" | tr '\n' ' ')$(yes_no test -e "$home/.config/cryptbridge-v2")"

if ((failures)); then
	printf '\n%d test(s) failed\n' "$failures"
	exit 1
fi
printf '\nall tests passed\n'
