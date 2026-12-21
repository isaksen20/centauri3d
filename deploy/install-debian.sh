#!/bin/sh
set -eu
if [ "$(id -u)" -ne 0 ]; then
    echo "Kjør installasjonen med sudo." >&2
    exit 1
fi
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
    echo "Bruk: sudo $0 ./centauri3d-linux-amd64" >&2
    exit 1
fi
case "$(dpkg --print-architecture)" in
    amd64|arm64) ;;
    *) echo "Centauri3D støtter Debian amd64 og arm64." >&2; exit 1 ;;
esac
base=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
if ! getent passwd centauri3d >/dev/null; then
    useradd --system --user-group --home-dir /var/lib/centauri3d --shell /usr/sbin/nologin centauri3d
fi
install -m 0755 "$1" /usr/local/bin/centauri3d
install -m 0644 "$base/centauri3d.service" /etc/systemd/system/centauri3d.service
install -d -m 0700 -o centauri3d -g centauri3d /var/lib/centauri3d
if [ ! -f /var/lib/centauri3d/credentials.json ]; then
    runuser -u centauri3d -- /usr/local/bin/centauri3d init -data /var/lib/centauri3d
fi
systemctl daemon-reload
systemctl enable centauri3d
systemctl restart centauri3d
printf '\n%s\n' 'Lag en engangskode for telefonen med kommandoen under.' \
    'sudo -u centauri3d centauri3d pair-code -data /var/lib/centauri3d'
