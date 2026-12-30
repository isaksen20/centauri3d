#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
version=${1:?Oppgi Debian-versjon}
wheelhouse=${2:?Oppgi mappe med ARM64-wheels}
case "$version" in
    *[!a-zA-Z0-9.+~-]*) echo "Ugyldig Debian-versjon" >&2; exit 1 ;;
esac
if command -v dpkg-deb >/dev/null; then
    set -- dpkg-deb
else
    set -- flatpak-spawn --host dpkg-deb
fi

mkdir -p dist
work=$(mktemp -d "$root/dist/.usb-debian.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
engine="$work/usr/lib/centauri3d-usb"
docs="$work/usr/share/doc/centauri3d-usb"
install -d "$work/DEBIAN" "$engine/wheels" "$docs"
install -m 0644 deploy/usb/requirements-arm64.txt "$engine/"
python3 - "$wheelhouse" "$engine" <<'PY'
from hashlib import file_digest
from pathlib import Path
import shutil
import sys

source, target = map(Path, sys.argv[1:])
lock = target / "requirements-arm64.txt"
required = {line.rsplit(":", 1)[1] for line in lock.read_text().splitlines() if line}
found = set()
for wheel in source.glob("*.whl"):
    with wheel.open("rb") as stream:
        digest = file_digest(stream, "sha256").hexdigest()
    if digest in required:
        shutil.copyfile(wheel, target / "wheels" / wheel.name)
        found.add(digest)
if required != found:
    raise SystemExit("Mangler låste ARM64-wheels.")
PY
for script in postinst prerm postrm; do
    install -m 0755 "deploy/usb/$script" "$work/DEBIAN/$script"
done
install -D -m 0644 deploy/usb/centauri3d-usb.service "$work/usr/lib/systemd/system/centauri3d-usb.service"
install -m 0644 deploy/usb/copyright "$docs/copyright"
size=$(du -sk "$work/usr" | cut -f1)
cat > "$work/DEBIAN/control" <<CONTROL
Package: centauri3d-usb
Version: $version
Architecture: arm64
Section: net
Priority: optional
Maintainer: Centauri3D <build@centauri3d.invalid>
Installed-Size: $size
Depends: adduser, init-system-helpers (>= 1.54), python3 (>= 3.13), python3 (<< 3.14), python3-venv
Description: local OctoPrint USB engine for Centauri3D on Debian 13
 Provides the optional Marlin serial and print engine, listening on loopback.
 Centauri3D exposes access through the authenticated USB node role.
CONTROL
"$@" --build --root-owner-group "$work" "$root/dist/centauri3d-usb_${version}_arm64.deb"
