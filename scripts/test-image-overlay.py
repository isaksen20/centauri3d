#!/usr/bin/env python3
"""Verify the Armbian APT files and first-boot overlay in a disposable ext4 image."""

import importlib.util
from pathlib import Path
import subprocess
import sys
import tempfile


def main():
    sys.dont_write_bytecode = True
    source = Path(__file__).with_name("build-armbian.py")
    spec = importlib.util.spec_from_file_location("build_armbian", source)
    builder = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(builder)
    fingerprint = "699CBDA51B7758D97EF7DAD653DCAD057666090F"
    for boot_config in (True, False):
        with tempfile.TemporaryDirectory() as temporary:
            work = Path(temporary)
            root = work / "root"
            for directory in ("etc/apt/sources.list.d", "etc/systemd/system/multi-user.target.wants",
                              "usr/local/lib", "usr/local/share"):
                (root / directory).mkdir(parents=True)
            debian_sources = "Types: deb\nURIs: https://deb.debian.org/debian\nSuites: trixie\nComponents: main"
            (root / "etc/apt/sources.list.d/debian.sources").write_text(debian_sources + "\n")
            (root / "etc/fstab").write_text("UUID=fixture /boot/firmware vfat defaults 0 2\n")
            image = work / "rootfs.ext4"
            with image.open("wb") as disk:
                disk.truncate(16 << 20)
            subprocess.run(["mke2fs", "-q", "-F", "-t", "ext4", "-d", root, image], check=True)
            builder.add_overlay(image, [], work, False, False, boot_config, False)
            assert builder.debugfs(image, "cat /etc/apt/sources.list.d/debian.sources") == debian_sources
            definition = builder.debugfs(image, "cat /etc/apt/sources.list.d/centauri3d.sources")
            assert "Suites: centauri3d-trixie" in definition
            expected_key = "/etc/apt/keyrings/centauri3d-archive-keyring.gpg"
            assert f"Signed-By: {expected_key}" in definition
            key = work / "key.gpg"
            builder.debugfs(image, f'dump {expected_key} "{key}"')
            records = subprocess.check_output(["gpg", "--batch", "--with-colons", "--show-keys", key], text=True)
            found = [line.split(":")[9] for line in records.splitlines() if line.startswith("fpr:")]
            assert found == [fingerprint], found
    print("Armbian-overlegg verifisert med og uten FAT-oppsett")


if __name__ == "__main__":
    main()
