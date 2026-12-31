#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
version=$(sed -n 's/.*android:versionName="\([0-9][0-9.]*\)".*/\1/p' android/AndroidManifest.xml)
version=${1:-"${version:?Fant ikke versjonsnummer i AndroidManifest.xml}-1"}

if command -v dpkg-deb >/dev/null; then
    set -- dpkg-deb
elif command -v flatpak-spawn >/dev/null; then
    set -- flatpak-spawn --host dpkg-deb
else
    echo "Fant ikke dpkg-deb." >&2
    exit 1
fi

"$root/scripts/build-server.sh" "$version"
work=$(mktemp -d "$root/dist/.debian.XXXXXXXX")
trap 'rm -rf "$work"' EXIT

for arch in amd64 arm64; do
    staging="$work/$arch"
    doc="$staging/usr/share/doc/centauri3d"
    install -d "$staging/DEBIAN" "$staging/usr/bin" "$staging/usr/lib/systemd/system" \
        "$staging/usr/share/centauri3d" "$staging/usr/share/lintian/overrides" "$doc" "$staging/usr/share/man/man1"
    install -m 0755 "dist/centauri3d-linux-$arch" "$staging/usr/bin/centauri3d"
    install -m 0644 deploy/armbian/usrwificonfig.txt "$doc/usrwificonfig.txt"
    install -m 0755 deploy/desktop/centauri3d-panel "$staging/usr/bin/centauri3d-panel"
    install -D -m 0755 deploy/failure/install "$staging/usr/lib/centauri3d/install-failure-detection"
    install -D -m 0755 deploy/terminal/enable "$staging/usr/lib/centauri3d/terminal/enable"
    install -m 0644 deploy/terminal/cockpit.conf deploy/terminal/loopback.conf "$staging/usr/lib/centauri3d/terminal/"
    install -D -m 0644 deploy/failure/score.py "$staging/usr/lib/centauri3d/score-failure.py"
    install -D -m 0755 deploy/desktop/show-setup-code "$staging/usr/lib/centauri3d/show-setup-code"
    install -D -m 0644 deploy/desktop/no.centauri3d.Panel.desktop "$staging/usr/share/applications/no.centauri3d.Panel.desktop"
    install -D -m 0644 deploy/desktop/no.centauri3d.Panel.metainfo.xml "$staging/usr/share/metainfo/no.centauri3d.Panel.metainfo.xml"
    install -D -m 0644 server/admin/logo.png "$staging/usr/share/pixmaps/no.centauri3d.Panel.png"

    install -m 0644 deploy/centauri3d.service "$staging/usr/share/centauri3d/legacy.service"
    sed -e 's|/usr/local/bin/centauri3d|/usr/bin/centauri3d|' \
        -e 's/^Wants=network-online.target$/Wants=avahi-daemon.service/' \
        -e 's/^After=network-online.target$/After=network.target avahi-daemon.service/' \
        -e '/^StateDirectoryMode=/a RuntimeDirectory=centauri3d' deploy/centauri3d.service \
        > "$staging/usr/lib/systemd/system/centauri3d.service"
    install -m 0644 deploy/camera/centauri3d-camera.service "$staging/usr/lib/systemd/system/centauri3d-camera.service"
    install -D -m 0755 deploy/power/host-power "$staging/usr/lib/centauri3d/host-power"
    install -m 0644 deploy/power/centauri3d-host-power.socket deploy/power/centauri3d-host-power@.service "$staging/usr/lib/systemd/system/"
    install -m 0644 deploy/updater/centauri3d-updater.socket deploy/updater/centauri3d-updater@.service "$staging/usr/lib/systemd/system/"
    if [ "$arch" = arm64 ]; then
        install -m 0644 deploy/camera/centauri3d-camera-csi.service "$staging/usr/lib/systemd/system/centauri3d-camera-csi.service"
        install -D -m 0644 deploy/camera/csi-stream.py "$staging/usr/lib/centauri3d/csi-stream.py"
        install -m 0644 deploy/camera/rpi3-unicam-upstream.dts "$staging/usr/share/centauri3d/"
    fi
    for script in postinst prerm postrm; do
        install -m 0755 "deploy/debian/$script" "$staging/DEBIAN/$script"
    done
    install -m 0644 deploy/debian/lintian-overrides "$staging/usr/share/lintian/overrides/centauri3d"
    gzip -9n -c deploy/debian/centauri3d.1 > "$staging/usr/share/man/man1/centauri3d.1.gz"
    {
        cat LICENSE
        printf '\n'
        printf '%s\n\n' 'Third-party notices for Centauri3D' 'github.com/gorilla/websocket'
        cat deploy/licenses/gorilla-websocket.txt
        printf '\n%s\n\n' 'github.com/skip2/go-qrcode'
        cat deploy/licenses/go-qrcode.txt
    } > "$doc/copyright"
    printf '%s\n\n%s\n\n%s\n' \
        "centauri3d ($version) stable; urgency=medium" \
        '  * Add configurable local PrintSheriff detection and Centauri3D Control.' \
        ' -- Centauri3D <build@centauri3d.invalid>  Sat, 26 Dec 2026 00:00:00 +0000' | gzip -9n > "$doc/changelog.Debian.gz"
    size=$(du -sk "$staging/usr" | cut -f1)
    cat > "$staging/DEBIAN/control" <<CONTROL
Package: centauri3d
Version: $version
Architecture: $arch
Section: net
Priority: optional
Maintainer: Centauri3D <build@centauri3d.invalid>
Installed-Size: $size
Depends: adduser, init-system-helpers (>= 1.54), avahi-utils
Recommends: xdg-utils
Suggests: pkexec, kdialog | zenity, bubblewrap, ustreamer
Description: local network gateway for 3D printers
 Runs the Centauri3D API for Elegoo Centauri Carbon, Moonraker and
 OctoPrint printers. Includes TLS pairing, LAN server discovery and a
 browser-based administration panel.
CONTROL
    (cd "$staging" && find usr -type f -print0 | sort -z | xargs -0 md5sum > DEBIAN/md5sums)
    output="$root/dist/centauri3d_${version}_$arch.deb"
    candidate="$work/$(basename "$output")"
    "$@" --build --root-owner-group "$staging" "$candidate"
    mv -f "$candidate" "$output"
done
