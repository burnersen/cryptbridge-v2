#!/usr/bin/env bash
# CryptCentral (https://github.com/burnersen/CryptCentral)
# Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
# SPDX-License-Identifier: AGPL-3.0-only
#
# The move of a real server to the name of today, as the user's update does
# it: the setup of 0.73.2 (CryptBridge-v2) sets this computer up, with a
# vault, a drive, accounts of Caddy and the firewall; then the update is
# asked for as its page asks for it. First with a program that does not
# start: everything has to be back and work as before. Then with this one.
# Wants systemd, sudo and Caddy and changes the computer, so only on GitHub.
set -euo pipefail
[[ "${GITHUB_ACTIONS:-}" == true ]] || { echo "only on a computer of GitHub"; exit 1; }

work="$(mktemp -d)"
chmod 755 "$work"
here="$(cd "$(dirname "$0")/../.." && pwd)"
user=films home=/home/films
page=http://127.0.0.1:47823
password="only for this test"
declare -i failures=0
say() { printf '\n== %s\n' "$*"; }
check() { # check "what" command...
	local what="$1"
	shift
	if "$@" >"$work/check.out" 2>&1; then echo "ok    $what"; else
		echo "::error::$what"
		tail -n 5 "$work/check.out" | cut -c1-300
		failures+=1
	fi
}
there() { sudo test -e "$1"; }
gone() { ! sudo test -e "$1" && ! sudo test -L "$1"; }
says() { grep -q -- "$1"; } # its input
# as_films command...: as the user of the program
as_films() { sudo -u "$user" -H "$@"; }
api() { curl -fsS --max-time 60 -b "$work/cookies" -c "$work/cookies" "$@"; }
post() { api -X POST -H 'Content-Type: application/json' -d "$2" "$page$1"; }
wait_for() { # wait_for SECONDS command...
	local i seconds="$1"
	shift
	for ((i = 0; i < seconds; i++)); do
		"$@" >/dev/null 2>&1 && return 0
		sleep 1
	done
	return 1
}
logs() {
	local code=$?
	[[ $code == 0 && $failures == 0 ]] && return
	for f in /var/log/cryptbridge-v2-setup.log /var/log/cryptcentral-setup.log "$home"/.local/state/*/crypt*.log; do
		echo "::group::$f"
		sudo tail -n 120 "$f" 2>/dev/null || true
		echo "::endgroup::"
	done
	sudo journalctl --no-pager -n 120 -u 'cryptbridge-v2*' -u 'cryptcentral*' -u caddy || true
}
trap logs EXIT

say "the programs"
bash "$here/.github/ci/old-release.sh" "$work/old" cryptbridge-v2-linux-x86_64 cryptbridge-v2-setup.sh
mkdir "$work/new" "$work/broken"
(cd "$here" && go build -trimpath -ldflags "-s -w -X main.version=1.0.0-test" -o "$work/new/cryptcentral-linux-x86_64" .)
cp "$work/new/cryptcentral-linux-x86_64" "$work/new/cryptbridge-v2-linux-x86_64"
# One that says its name and carries the setup, and then does not start.
cat >"$work/broken/cryptbridge-v2-linux-x86_64" <<END
#!/bin/sh
case "\$1" in -version | setup-script) exec "$work/new/cryptcentral-linux-x86_64" "\$@" ;; esac
exit 1
END
# The helper of 0.73.2 takes the setup from the release: started by systemd,
# the program had no home folder and did not give out the one it carries.
for dir in new broken; do cp "$here/linux/setup.sh" "$work/$dir/cryptbridge-v2-setup.sh"; done
for dir in new broken; do (cd "$work/$dir" && chmod 755 -- * && sha256sum -- * >SHA256SUMS.txt); done

say "a server of 0.73.2"
sudo useradd -m -s /bin/bash "$user"
# Somebody else on port 80: the setup asks nothing about certificates.
sudo systemctl stop caddy nginx apache2 2>/dev/null || true
sudo python3 -m http.server 80 --directory "$work/old" >/dev/null 2>&1 &
sleep 1
# The questions are read line by line from here.
mkfifo "$work/answers"
exec 7<>"$work/answers"
printf '%s\n' "$user" vault.example.org "$password" "$password" y y >&7
sudo timeout 400 env CB2_TTY="$work/answers" CB2_BINARY="$work/old/cryptbridge-v2-linux-x86_64" bash "$work/old/cryptbridge-v2-setup.sh" setup | tail -n 30
sudo pkill -f 'http.server 80 ' || true

key="$(sudo cat "$home/.local/state/cryptbridge-v2/page.key")"
api -o /dev/null "$page/?t=$key"
post /api/unlock "{\"password\":\"$password\"}" >/dev/null
as_films mkdir "$home/Cloud"
post /api/vaults/create "{\"name\":\"Films\",\"location\":{\"path\":\"$home/Cloud/Vault\"},\"keys\":{\"password\":\"vault password\",\"salt\":\"salt\"}}" >"$work/made.json"
id="$(jq -er .vault.id "$work/made.json")"
head -c 300000 /dev/urandom >"$work/film.mp4"
api -X PUT -H 'Content-Type: application/octet-stream' --data-binary "@$work/film.mp4" "$page/api/upload?mode=keep&vault=$id&path=Film.mp4" >/dev/null
post /api/drives/connect "{\"id\":\"$id\"}" >/dev/null
post /api/drives/auto "{\"id\":\"$id\",\"on\":true}" >/dev/null
# same_film FOLDER: the drive there shows the film as it was sent.
same_film() { as_films timeout 15 cat "$1/Films/Film.mp4" | cmp - "$work/film.mp4"; }
check "before: the film through the drive" wait_for 30 same_film "$home/CryptBridge-v2"

# Caddy in front, in a Caddyfile of one's own; without a certificate.
printf '# Managed by CryptBridge-v2\n:8099 {\n\treverse_proxy 127.0.0.1:47824\n}\n' | sudo tee /etc/caddy/cryptbridge-v2.caddy >/dev/null
printf '{\n\tauto_https off\n}\n:8098 {\n\trespond "my own site"\n}\n# Managed by CryptBridge-v2\nimport /etc/caddy/cryptbridge-v2.caddy\n' | sudo tee /etc/caddy/Caddyfile >/dev/null
sudo sed -i 's/^CB2_WEB=.*/CB2_WEB=caddy/' /etc/cryptbridge-v2/settings
sudo systemctl restart caddy
sudo ufw allow 443/tcp comment "CryptBridge-v2 HTTPS" >/dev/null
own_site() { curl -fsS http://127.0.0.1:8098/ | says "my own site"; }
through_caddy() { [[ "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8099/favicon.ico)" != 502 ]]; }
check "before: Caddy" wait_for 10 own_site

# release DIR UNIT VARIABLE: where the update gets its files from.
release() {
	sudo pkill -f 'http.server 8097' || true
	python3 -m http.server 8097 --bind 127.0.0.1 --directory "$1" >/dev/null 2>&1 &
	sudo mkdir -p "/etc/systemd/system/$2.service.d"
	printf '[Service]\nEnvironment=%s=http://127.0.0.1:8097\n' "$3" | sudo tee "/etc/systemd/system/$2.service.d/test.conf" >/dev/null
	sudo systemctl daemon-reload
	sleep 1
}
# ask_update FOLDER: what the button of the page does.
ask_update() {
	sudo rm -f "$1/result"
	as_films touch "$1/requests/update"
	wait_for 240 there "$1/result" || echo "::error::no outcome of the update"
	sudo cat "$1/result" || true
}
unlocked() { post /api/unlock "{\"password\":\"$password\"}" && api "$page/api/vaults" | says "$id"; }

say "an update that fails"
release "$work/broken" cryptbridge-v2-update CB2_RELEASE
ask_update /var/lib/cryptbridge-v2 | tee "$work/outcome"
check "failed: the page is told" says ' failed ' <"$work/outcome"
check "failed: the version of before runs" bash -c '/usr/local/bin/cryptbridge-v2 -version | grep -qx "CryptBridge-v2 0.73.2" && systemctl is-active --quiet cryptbridge-v2'
check "failed: its page, the browser still signed in" wait_for 30 api -o /dev/null "$page/"
check "failed: the vault" wait_for 30 unlocked
check "failed: the film through the drive" wait_for 30 same_film "$home/CryptBridge-v2"
check "failed: Caddy" own_site
check "failed: Caddy reaches the program" wait_for 10 through_caddy
check "failed: the update can be asked for again" systemctl is-active --quiet cryptbridge-v2-update.path
for f in /usr/local/bin/cryptcentral /usr/local/sbin/cryptcentral-setup /etc/cryptcentral /etc/systemd/system/cryptcentral.service \
	/var/lib/cryptcentral /var/lib/cryptcentral-move "$home/.local/state/cryptcentral" "$home/CryptCentral"; do
	check "failed: nothing left at $f" gone "$f"
done

say "the update"
release "$work/new" cryptbridge-v2-update CB2_RELEASE
ask_update /var/lib/cryptbridge-v2 | tee "$work/outcome"
check "the page is told" says ' ok' <"$work/outcome"
check "the program" bash -c '/usr/local/bin/cryptcentral -version | grep -qx "CryptCentral 1.0.0-test" && systemctl is-active --quiet cryptcentral'
check "starts with the server" systemctl is-enabled --quiet cryptcentral
check "its page, with the cookies of before" wait_for 30 api -o /dev/null "$page/"
check "the vault" wait_for 30 unlocked
check "the film through the drive" wait_for 30 same_film "$home/CryptCentral"
check "and through the folder of before" same_film "$home/CryptBridge-v2"
check "opened by the service, not by hand" sudo grep -q 'unlocked by the service' "$home/.local/state/cryptcentral/cryptcentral.log"
check "no errors in the log" bash -c "! sudo grep 'level=ERROR' '$home/.local/state/cryptcentral/cryptcentral.log'"
check "the site beside it" own_site
check "Caddy reaches the program" wait_for 10 through_caddy
check "the rule of the firewall" bash -c 'sudo ufw show added | grep -q "443/tcp comment .CryptCentral HTTPS"'
check "the command" bash -c "sudo -u $user -H cryptcentral status | grep -q Films"
sudo systemctl stop cryptcentral-sweep.timer
check "the last files of the old name go" sudo /usr/local/sbin/cryptcentral-setup sweep-old-name
sudo rm -rf /etc/systemd/system/cryptbridge-v2-update.service.d
# The drive itself is closed even to root, find says so and ends with an error.
{ sudo find /etc /usr/local /var/lib /var/log "$home" -xdev -iname "*cryptbridge-v2*" ! -path "*/before-1.0.0/*" ! -path "/var/lib/systemd/*" || true; } | tee "$work/left"
check "nothing of it is left but the link" diff "$work/left" <(echo "$home/CryptBridge-v2")
check "nor inside a file of the system" bash -c '! sudo grep -rIl cryptbridge-v2 /etc --exclude-dir=ssl'

say "a start of the server, and the next update"
sudo systemctl restart cryptcentral
check "opens by itself" wait_for 60 same_film "$home/CryptCentral"
release "$work/new" cryptcentral-update CC_RELEASE
ask_update /var/lib/cryptcentral | tee "$work/outcome"
check "the next update" says ' ok' <"$work/outcome"
check "the film after it" wait_for 60 same_film "$home/CryptCentral"

sudo pkill -f 'http.server 8097' || true
((failures == 0)) || { echo "$failures failed"; exit 1; }
echo "all passed"
