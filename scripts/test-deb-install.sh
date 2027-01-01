#!/bin/sh
set -eu
if [ ! -e /.dockerenv ] && [ ! -e /run/.containerenv ]; then
    echo "Kjør pakketesten i en disponibel Debian 13-container." >&2
    exit 2
fi
candidate=${1:?Oppgi Centauri3D-pakken som skal testes}
baseline=${2:-}
version=$(dpkg-deb -f "$candidate" Version)
arch=$(dpkg --print-architecture)
test "$(dpkg-deb -f "$candidate" Package)" = centauri3d
test "$(dpkg-deb -f "$candidate" Architecture)" = "$arch"
export DEBIAN_FRONTEND=noninteractive CENTAURI_IMAGE_DEFER_START=true
apt-get -o Acquire::Retries=2 update

state=/var/lib/centauri3d
if [ -n "$baseline" ]; then
    previous=$(dpkg-deb -f "$baseline" Version)
    dpkg --compare-versions "$previous" le "$version"
    apt-get -y --no-remove --no-install-recommends install "$baseline"
    printf '%s' centauri3d-testbruker-passord |
        runuser -u centauri3d -- centauri3d image-credentials -user smoketest -data "$state"
    runuser -u centauri3d -- sh -c '
        printf "%s\n" "[{\"id\":\"fixture\",\"kind\":\"moonraker\",\"name\":\"Testskriver\",\"address\":\"192.0.2.12:7125\"}]" > "$1/printers.json"
        printf "%s\n" "{}" > "$1/sessions.json"
    ' sh "$state"
    (cd "$state" && sha256sum credentials.json tls.crt tls.key printers.json sessions.json server-settings.json) > /tmp/centauri3d-before
fi

apt-get -y --no-remove --no-install-recommends install "$candidate"
test "$(centauri3d version)" = "$version"
test "$(dpkg-query -W -f='${db:Status-Status}' centauri3d)" = installed
test -f /usr/lib/systemd/system/centauri3d.service
test -f /usr/lib/systemd/system/centauri3d-updater.socket
test -f /usr/lib/systemd/system/centauri3d-updater@.service
test -r "$state/credentials.json"
if [ -n "$baseline" ]; then
    (cd "$state" && sha256sum -c /tmp/centauri3d-before)
fi
printf 'Pakketest bestod for %s (%s)\n' "$version" "$arch"
