sh <<'CENTAURI3D_ORCA'
set -eu

as_root() {
  if [ "$(id -u)" -eq 0 ]; then "$@"; else sudo "$@"; fi
}

case "$(dpkg --print-architecture)" in
  arm64)
    suffix="_aarch64"
    checksum="e776090e702561546c2efb37f87de89622e966005c461285238417a09b072ec1"
    ;;
  amd64)
    suffix=""
    checksum="aea86c5739040cec064a9e39b60ed3ac2eaa9e8955d2f5a72a2dc021cb91f594"
    ;;
  *) echo "Bruk Centauri3D OS eller Debian 13 på arm64 eller amd64." >&2; exit 1 ;;
esac

as_root apt-get update
as_root apt-get install -y bubblewrap curl ca-certificates \
  libgl1 libglu1-mesa libegl1 libgtk-3-0t64 libwebkit2gtk-4.1-0

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"

version=2.5.4
file="OrcaSlicer_Linux_AppImage_Ubuntu2404${suffix}_V${version}.AppImage"
curl -fL --retry 3 \
  "https://github.com/OrcaSlicer/OrcaSlicer/releases/download/v${version}/${file}" \
  -o "$file"
printf '%s  %s\n' "$checksum" "$file" | sha256sum -c -
chmod +x "$file"
"./$file" --appimage-extract >/dev/null
test -x squashfs-root/AppRun

as_root install -d -m 0755 /opt/centauri3d-orca
as_root cp -a --no-preserve=ownership squashfs-root/. /opt/centauri3d-orca/
as_root chmod -R a+rX /opt/centauri3d-orca
printf '%s\n' "$version" | as_root tee /opt/centauri3d-orca/.centauri3d-version >/dev/null
echo "Ferdig. Last Slicer-siden på nytt og aktiver sliceren."
CENTAURI3D_ORCA
