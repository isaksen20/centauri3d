#!/bin/sh
set -eu

if [ "$#" -ne 4 ]; then
    printf '%s\n' "Bruk: $0 <ny målmappe> <GPG-fingeravtrykk> <amd64.deb> <arm64.deb>" >&2
    exit 2
fi

destination=$(realpath -m -- "$1")
fingerprint=$(printf '%s' "$2" | tr '[:lower:]' '[:upper:]')
amd64=$(realpath -- "$3")
arm64=$(realpath -- "$4")
suite=centauri3d-trixie
passphrase_file=${CENTAURI_APT_PASSPHRASE_FILE:-}
if [ -n "$passphrase_file" ]; then
    passphrase_file=$(realpath -- "$passphrase_file")
fi

case "$fingerprint" in
    *[!0-9A-F]*) printf '%s\n' "Oppgi hele fingeravtrykket til APT-nøkkelen." >&2; exit 2 ;;
esac
case "${#fingerprint}" in
    40|64) ;;
    *) printf '%s\n' "Oppgi hele fingeravtrykket til APT-nøkkelen." >&2; exit 2 ;;
esac

archive_tool() {
    tool=$1
    shift
    if command -v "$tool" >/dev/null 2>&1; then
        "$tool" "$@"
    elif command -v flatpak-spawn >/dev/null 2>&1; then
        flatpak-spawn --host "$tool" "$@"
    else
        printf '%s\n' "Mangler $tool. Installer apt-utils og dpkg." >&2
        return 1
    fi
}

check_package() {
    test "$(archive_tool dpkg-deb -f "$1" Package)" = centauri3d &&
        test "$(archive_tool dpkg-deb -f "$1" Architecture)" = "$2"
}

sign_metadata() {
    if [ -n "$passphrase_file" ]; then
        set -- --pinentry-mode loopback --passphrase-file "$passphrase_file" "$@"
    fi
    gpg --batch --local-user "$fingerprint" --digest-algo SHA256 "$@"
}

if ! check_package "$amd64" amd64 || ! check_package "$arm64" arm64; then
    printf '%s\n' "Oppgi Centauri3D-pakkene for amd64 og arm64 i riktig rekkefølge." >&2
    exit 1
fi
version=$(archive_tool dpkg-deb -f "$amd64" Version)
if [ "$version" != "$(archive_tool dpkg-deb -f "$arm64" Version)" ]; then
    printf '%s\n' "Begge pakker må ha samme versjon." >&2
    exit 1
fi
test ! -e "$destination" && test ! -L "$destination"

umask 022
parent=$(dirname -- "$destination")
mkdir -p -- "$parent"
work=$(mktemp -d "$parent/.apt-stage.XXXXXXXX")
trap '[ ! -d "$work" ] || find "$work" -depth -delete' EXIT
index="dists/$suite"
pool=pool/main/c/centauri3d

(
    cd "$work"
    for arch in amd64 arm64; do
        directory="$index/main/binary-$arch"
        mkdir -p "$directory" "$pool/$arch"
        if [ "$arch" = amd64 ]; then package=$amd64; else package=$arm64; fi
        install -m 0644 "$package" "$pool/$arch/centauri3d_${version}_$arch.deb"
        archive_tool apt-ftparchive packages "$pool/$arch" > "$directory/Packages"
        gzip -n -9 -c "$directory/Packages" > "$directory/Packages.gz"
    done
    # Generate the checksums before placing Release files in the suite.
    archive_tool apt-ftparchive \
        -o APT::FTPArchive::Release::Origin=Centauri3D \
        -o APT::FTPArchive::Release::Label=Centauri3D \
        -o "APT::FTPArchive::Release::Suite=$suite" \
        -o "APT::FTPArchive::Release::Codename=$suite" \
        -o 'APT::FTPArchive::Release::Architectures=amd64 arm64' \
        -o APT::FTPArchive::Release::Components=main \
        -o APT::FTPArchive::Release::NotAutomatic=yes \
        -o APT::FTPArchive::Release::Acquire-By-Hash=yes \
        release "$index" > checksums
    for arch in amd64 arm64; do
        directory="$index/main/binary-$arch"
        for algorithm in SHA256 SHA512; do
            mkdir -p "$directory/by-hash/$algorithm"
            for metadata in "$directory/Packages" "$directory/Packages.gz"; do
                utility=$(printf '%s' "$algorithm" | tr '[:upper:]' '[:lower:]')sum
                checksum=$("$utility" "$metadata" | cut -d ' ' -f 1)
                ln "$metadata" "$directory/by-hash/$algorithm/$checksum"
            done
        done
    done
    {
        printf 'Valid-Until: %s\n' "$(LC_ALL=C date -u -d '+90 days' -R)"
        cat checksums
    } > "$index/Release"
    unlink checksums
    sign_metadata --output "$index/InRelease" --clearsign "$index/Release"
    sign_metadata --output "$index/Release.gpg" --armor --detach-sign "$index/Release"
    gpg --batch --export "$fingerprint" > centauri3d-archive-keyring.gpg
    test -s centauri3d-archive-keyring.gpg
)
chmod 0755 "$work"
mv -T --no-clobber -- "$work" "$destination"
test ! -d "$work"
printf '%s\n' "Signert APT-utgave $version klar i $destination"
