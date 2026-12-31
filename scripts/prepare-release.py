#!/usr/bin/env python3
"""Stage the three public packages and their update manifest."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
REPO = "isaksen20/centauri3d-releases"
SIGNER = "0b638d8ef66fdb6b8cb052e4304ba36f11e607bd49e4c52d5a900dd955a83476"


def digest(path):
    with path.open("rb") as handle:
        return hashlib.file_digest(handle, "sha256").hexdigest()


def main():
    stage, apksigner = map(Path, sys.argv[1:3])
    if shutil.which("dpkg-deb"):
        deb_tool = ["dpkg-deb"]
    elif shutil.which("flatpak-spawn"):
        deb_tool = ["flatpak-spawn", "--host", "dpkg-deb"]
    else:
        raise SystemExit("Fant ikke dpkg-deb.")
    version = re.search(r'android:versionName="(\d+\.\d+\.\d+)"',
                        (ROOT / "android" / "AndroidManifest.xml").read_text()).group(1)
    tag = f"v{version}"
    debian = f"{version}-1"
    base = f"https://github.com/{REPO}/releases"
    files = {
        "android": (version, f"Centauri3D-{version}.apk"),
        **{f"server_{arch}": (debian, f"centauri3d_{debian}_{arch}.deb") for arch in ("amd64", "arm64")},
    }
    usb_file = os.environ.get("CENTAURI_USB_RELEASE_DEB")
    if usb_file:
        usb_path = Path(usb_file)
        usb_version = subprocess.check_output([*deb_tool, "-f", usb_path, "Version"], text=True).strip()
        usb_name = f"centauri3d-usb_{usb_version}_arm64.deb"
        if usb_path.name != usb_name or not re.fullmatch(r"[0-9]{1,8}\.[0-9]{1,8}\.[0-9]{1,8}(?:-[0-9]{1,8})?", usb_version):
            raise SystemExit("USB-pakken har ugyldig navn eller versjon.")
        files["usb_arm64"] = (usb_version, usb_name)

    stage.mkdir(parents=True, exist_ok=True)
    components = {}
    sums = []
    for component, (release, name) in files.items():
        source = usb_path if component == "usb_arm64" else ROOT / "dist" / name
        if component == "android":
            certs = subprocess.check_output([apksigner, "verify", "--print-certs", source], text=True)
            if re.findall(r"certificate SHA-256 digest: ([0-9a-f]+)", certs) != [SIGNER]:
                raise SystemExit("APK-en må bruke samme Centauri3D-signatur som tidligere versjoner.")
        else:
            package = "centauri3d-usb" if component == "usb_arm64" else "centauri3d"
            arch = "arm64" if component == "usb_arm64" else component.removeprefix("server_")
            for key, value in (("Package", package), ("Version", release), ("Architecture", arch)):
                if subprocess.check_output([*deb_tool, "-f", source, key], text=True).strip() != value:
                    raise SystemExit(f"Uventet {key} i {name}")
        shutil.copyfile(source, stage / name)
        sha256 = digest(stage / name)
        components[component] = {"version": release, "file": name, "size": (stage / name).stat().st_size,
                                 "sha256": sha256, "url": f"{base}/download/{tag}/{name}"}
        sums.append(f"{sha256}  {name}\n")
    manifest = {"schema_version": 1, "repository": REPO, "release_tag": tag,
                "release_url": f"{base}/tag/{tag}", "components": components}
    if len(sys.argv) > 3:
        notes = Path(sys.argv[3]).read_text(encoding="utf-8").strip()
        if len(notes.encode("utf-8")) > 8000:
            raise SystemExit("Utgivelsesnotater i oppdateringslisten kan være på høyst 8000 byte.")
        manifest["notes"] = notes
    (stage / "release.json").write_text(json.dumps(manifest, indent=2) + "\n")
    (stage / "SHA256SUMS").write_text("".join(sums))
    print(tag)


if __name__ == "__main__":
    main()
