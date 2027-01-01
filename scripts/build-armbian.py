#!/usr/bin/env python3
"""Add Centauri3D to a checksum-pinned Armbian disk image."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
OVERLAY = ROOT / "deploy/armbian"
APT_FILES = ROOT / "deploy/apt"
UNIT = "centauri3d-image-setup.service"
CHUNK_SIZE = 4 * 1024 * 1024


def run(*command, **kwargs):
    return subprocess.run(command, check=True, **kwargs)


def output(*command):
    return run(*command, stdout=subprocess.PIPE, text=True).stdout.strip()


def checksum(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def source_image(cache, board, metadata):
    cached = cache / f"{board}.img.xz"
    if not cached.exists():
        with tempfile.TemporaryDirectory(dir=cache) as tmp:
            downloaded = Path(tmp) / cached.name
            run("curl", "--fail", "--location", "--retry", "3",
                "--proto", "=https", "--output", downloaded, metadata["url"])
            if checksum(downloaded) != metadata["sha256"]:
                raise ValueError(f"Armbian checksum mismatch for {board}")
            downloaded.replace(cached)
    if checksum(cached) != metadata["sha256"]:
        raise ValueError(f"Armbian checksum mismatch for {cached}")
    return cached


def root_partition(raw):
    table = json.loads(output("sfdisk", "--json", raw))["partitiontable"]
    sector_size = table["sectorsize"]
    roots = []
    with raw.open("rb") as disk:
        for partition in table["partitions"]:
            start = partition["start"] * sector_size
            size = partition["size"] * sector_size
            if start + size > raw.stat().st_size:
                raise ValueError("Partition extends past the end of the image")
            disk.seek(start + 1080)
            if disk.read(2) == b"\x53\xef":
                roots.append((start, size))
    if len(roots) != 1:
        raise ValueError("Expected one ext4 root partition in the Armbian image")
    return roots[0]


def transfer(source, target, size):
    remaining = size
    while remaining:
        data = source.read(min(CHUNK_SIZE, remaining))
        if not data:
            raise ValueError("Unexpected end of partition")
        target.write(data)
        remaining -= len(data)


def debugfs(partition, command):
    return output("debugfs", "-R", command, partition)


def packages_for(partition, package, version, work, control, usb):
    status = work / "status"
    debugfs(partition, f'dump /var/lib/dpkg/status "{status}"')
    if not status.stat().st_size:
        raise ValueError("Armbian dpkg status file is empty")
    packages = work / "packages"
    packages.mkdir()
    staged_package = packages / f"centauri3d_{version}_arm64.deb"
    shutil.copyfile(package, staged_package)
    apt = (
        "apt-get", "-o", "APT::Architecture=arm64", "-o", f"Dir::State::status={status}",
        "--no-install-recommends", "--no-remove",
    )
    extra = ["ca-certificates"]
    if control:
        extra.extend((OVERLAY / "control/display-packages").read_text().splitlines())
    local = [staged_package]
    if usb:
        staged_usb = packages / usb.name
        shutil.copyfile(usb, staged_usb)
        local.append(staged_usb)
        extra.extend(("cockpit-ws", "cockpit-system", "sudo"))
    run(*apt, "-o", f"Dir::Cache::archives={packages}", "--download-only", "-y", "install", *local, *extra)
    archives = sorted(packages.glob("*.deb"))
    for archive in archives:
        if output("dpkg-deb", "-f", archive, "Architecture") not in {"arm64", "all"}:
            raise ValueError(f"Unexpected architecture in {archive}")
    # Resolve with the target status and only the local files used during first boot.
    run(*apt, "-o", "Dir::Etc::sourcelist=/dev/null", "-o", "Dir::Etc::sourceparts=-",
        "-o", "Dir::State::lists=/dev/null", "--simulate", "install", *archives)
    sums = packages / "SHA256SUMS"
    sums.write_text("".join(f"{checksum(archive)}  {archive.name}\n" for archive in archives))
    return [*archives, sums]


def add_overlay(partition, archives, work, console_boot, control, boot_config, terminal):
    systemd = "/etc/systemd/system"
    enabled = f"{systemd}/multi-user.target.wants/{UNIT}"
    links = {
        enabled: f"../{UNIT}",
        **{
            f"{systemd}/{unit}": "/dev/null"
            for unit in ("ssh.service", "sshd.service", "ssh.socket", "sshswitch.service",
                         "getty@tty2.service")
        },
    }
    if console_boot:
        links[f"{systemd}/default.target"] = "/usr/lib/systemd/system/multi-user.target"
    lib = "/usr/local/lib/centauri3d-image"
    share = "/usr/local/share/centauri3d-image"
    packages = f"{share}/packages"
    files = {f"{systemd}/{UNIT}": OVERLAY / UNIT, f"{lib}/setup": OVERLAY / "setup"}
    files.update({
        "/etc/apt/keyrings/centauri3d-archive-keyring.gpg": APT_FILES / "centauri3d-archive-keyring.gpg",
        "/etc/apt/sources.list.d/centauri3d.sources": APT_FILES / "centauri3d.sources",
    })
    files.update({f"{packages}/{file.name}": file for file in archives})
    directories = [lib, share, packages, "/etc/apt/keyrings"]
    if boot_config:
        directories.append(f"{systemd}/centauri3d.service.d")
        files[f"{systemd}/centauri3d.service.d/30-first-boot.conf"] = OVERLAY / "first-boot.conf"
        files[f"{share}/usrwificonfig.txt"] = OVERLAY / "usrwificonfig.txt"
        fstab = work / "fstab"
        original = debugfs(partition, "cat /etc/fstab")
        private, count = re.subn(r"(?m)^(\S+\s+/boot/firmware\s+vfat\s+)defaults(\s+.+)$",
                                 r"\1defaults,fmask=0177,dmask=0077\2", original)
        if count != 1:
            raise ValueError("Expected an existing Raspberry Pi FAT mount in fstab")
        fstab.write_text(private + "\n")
        files["/etc/fstab"] = fstab
    if terminal:
        socket_dir = f"{systemd}/cockpit.socket.d"
        directories.extend(("/etc/cockpit", "/etc/centauri3d", socket_dir))
        terminal_dir = ROOT / "deploy/terminal"
        files["/etc/cockpit/cockpit.conf"] = terminal_dir / "cockpit.conf"
        files[f"{socket_dir}/53-centauri3d.conf"] = terminal_dir / "loopback.conf"
        marker = work / "linux-terminal"
        marker.write_text("Cockpit enabled for on-demand Centauri3D terminal sessions\n")
        files["/etc/centauri3d/linux-terminal"] = marker
    if control:
        directories += ["/etc/lightdm", "/etc/lightdm/lightdm.conf.d", "/usr/share/xsessions"]
        control_files = OVERLAY / "control"
        files.update({
            f"{lib}/control-session": control_files / "session",
            "/etc/lightdm/lightdm.conf.d/80-centauri3d-control.conf": control_files / "lightdm.conf",
            "/usr/share/xsessions/centauri3d-control.desktop": control_files / "centauri3d-control.desktop",
        })
    commands = [f"mkdir {directory}" for directory in directories]
    for target, source in files.items():
        if target == "/etc/fstab":
            commands.append("rm /etc/fstab")
        # debugfs command files handle spaces in quoted host paths. Use staged names
        # owned by the container's root user and set the intended ext4 mode explicitly.
        staged = work / f"input-{len(commands)}"
        shutil.copyfile(source, staged)
        mode = "0100755" if source.name in {"setup", "session"} else "0100644"
        commands.extend((
            f'write "{staged}" {target}',
            f"set_inode_field {target} mode {mode}",
            f"set_inode_field {target} uid 0",
            f"set_inode_field {target} gid 0",
        ))
    for target, destination in links.items():
        if debugfs(partition, f"stat {target}"):
            commands.append(f"rm {target}")
        commands.append(f"symlink {target} {destination}")
    command_file = work / "overlay.debugfs"
    command_file.write_text("\n".join(commands) + "\n")
    run("debugfs", "-w", "-f", command_file, partition)
    extracted = work / "verify"
    for target, source in files.items():
        extracted.unlink(missing_ok=True)
        debugfs(partition, f'dump {target} "{extracted}"')
        if checksum(extracted) != checksum(source):
            raise ValueError(f"Failed to verify {target} in the image")
        mode = "0755" if source.name in {"setup", "session"} else "0644"
        if not re.search(rf"Mode:\s+{mode}\b", debugfs(partition, f"stat {target}")):
            raise ValueError(f"Unexpected mode for {target}")
    for target, destination in links.items():
        if f'Fast link dest: "{destination}"' not in debugfs(partition, f"stat {target}"):
            raise ValueError(f"Failed to verify symlink {target}")



def add_boot_config(raw, work):
    table = json.loads(output("sfdisk", "--json", raw))["partitiontable"]
    candidates = [part for part in table["partitions"] if part["type"].lower() in {"b", "c", "e"}]
    if table["label"] != "dos" or len(candidates) != 1:
        raise ValueError("Expected one existing Raspberry Pi FAT boot partition")
    sector_size = table["sectorsize"]
    start = candidates[0]["start"] * sector_size
    size = candidates[0]["size"] * sector_size
    boot = work / "boot.fat"
    template = OVERLAY / "usrwificonfig.txt"
    extracted = work / "boot-config.txt"
    with raw.open("rb") as disk, boot.open("wb") as target:
        disk.seek(start)
        transfer(disk, target, size)
    run("mcopy", "-i", boot, "-o", template, "::usrwificonfig.txt")
    run("mcopy", "-i", boot, "::usrwificonfig.txt", extracted)
    if checksum(template) != checksum(extracted):
        raise ValueError("Failed to verify usrwificonfig.txt on Raspberry Pi FAT")
    run("fsck.fat", "-n", boot)
    with raw.open("r+b") as disk, boot.open("rb") as source:
        disk.seek(start)
        transfer(source, disk, size)
    if json.loads(output("sfdisk", "--json", raw))["partitiontable"] != table:
        raise ValueError("Raspberry Pi partition table changed")


def build(board, metadata, package, version, destination, control, usb):
    print(f"Building Centauri3D OS for {board}", flush=True)
    cache = destination / ".armbian-cache"
    cache.mkdir(exist_ok=True)
    base = source_image(cache, board, metadata)
    edition = "Control" if control else "OS"
    artifact = destination / f"Centauri3D-{edition}-{version}-{board}.img.xz"
    with tempfile.TemporaryDirectory(dir=destination) as tmp:
        work = Path(tmp)
        work.chmod(0o755)  # Allow APT's unprivileged downloader to use the archive cache.
        raw = work / "disk.img"
        partition = work / "rootfs.ext4"
        with raw.open("wb") as target:
            run("xz", "--decompress", "--stdout", base, stdout=target)
        start, size = root_partition(raw)
        with raw.open("rb") as disk, partition.open("wb") as target:
            disk.seek(start)
            transfer(disk, target, size)
        release = debugfs(partition, "cat /etc/armbian-release").splitlines()
        os_release = debugfs(partition, "cat /etc/os-release").splitlines()
        if f"BOARD={board}" not in release or "ARCH=arm64" not in release or "VERSION_CODENAME=trixie" not in os_release:
            raise ValueError(f"Unexpected board, architecture or Debian version for {board}")
        archives = packages_for(partition, package, version, work, control, usb)
        boot_config = metadata.get("boot_config", False)
        add_overlay(partition, archives, work, metadata.get("console_boot", False), control, boot_config, usb is not None)
        run("e2fsck", "-fn", partition)
        with raw.open("r+b") as disk, partition.open("rb") as source:
            disk.seek(start)
            transfer(source, disk, size)
        if root_partition(raw) != (start, size):
            raise ValueError("Root partition layout changed")
        if boot_config:
            add_boot_config(raw, work)
        compressed = work / artifact.name
        with compressed.open("wb") as target:
            run("xz", "-T2", "-1", "--stdout", raw, stdout=target)
        run("xz", "--test", compressed)
        sums = work / (artifact.name + ".sha256")
        sums.write_text(f"{checksum(compressed)}  {artifact.name}\n")
        compressed.replace(artifact)
        sums.replace(artifact.with_suffix(".xz.sha256"))
    print(artifact, flush=True)


def main():
    profiles = json.loads((OVERLAY / "images.json").read_text())
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("board", choices=[*profiles, "all"])
    parser.add_argument("package", type=Path, help="Centauri3D arm64 Debian package")
    parser.add_argument("--output", type=Path, default=ROOT / "dist")
    parser.add_argument("--control", action="store_true", help="Bundle the touch display session for Raspberry Pi 3 and 4")
    parser.add_argument("--usb-package", type=Path, help="Optional centauri3d-usb Debian 13 ARM64 package")
    args = parser.parse_args()
    if args.control and args.board != "rpi4b":
        parser.error("The Control test image is configured for rpi4b")
    usb = None
    if args.usb_package:
        usb = args.usb_package.resolve(strict=True)
        if (args.board != "rpi4b" or output("dpkg-deb", "-f", usb, "Package") != "centauri3d-usb"
                or output("dpkg-deb", "-f", usb, "Architecture") != "arm64"):
            parser.error("Pass an arm64 centauri3d-usb package for rpi4b")
    package = args.package.resolve(strict=True)
    if (output("dpkg-deb", "-f", package, "Package") != "centauri3d"
            or output("dpkg-deb", "-f", package, "Architecture") != "arm64"):
        parser.error("Pass a centauri3d arm64 Debian package")
    version = output("dpkg-deb", "-f", package, "Version")
    if not re.fullmatch(r"[A-Za-z0-9.+~-]+", version):
        parser.error("Unexpected Debian package version")
    print(f"Centauri3D package SHA-256: {checksum(package)}", flush=True)
    destination = args.output.resolve()
    destination.mkdir(parents=True, exist_ok=True)
    boards = profiles if args.board == "all" else [args.board]
    for board in boards:
        build(board, profiles[board], package, version, destination, args.control, usb)


if __name__ == "__main__":
    main()
