#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
: "${ANDROID_HOME:?Sett ANDROID_HOME til Android SDK-mappen}"
: "${CENTAURI_UPDATE_SIGNING_KEY:?Oppgi stien til oppdateringsnøkkelen}"
stage=
if [ "${1:-}" = "--stage-only" ]; then
    stage=${2:?Oppgi en ny mappe til lokal utgivelsestest}
    if [ -e "$stage" ] || [ -L "$stage" ]; then
        echo "Mappen til lokal utgivelsestest finnes allerede." >&2
        exit 1
    fi
    shift 2
fi
: "${1:?Oppgi en fil med utgivelsesnotater}"
notes=$(realpath "$1")
test -f "$notes"
repo=isaksen20/centauri3d-releases
temp=$(mktemp -d)
trap 'find "$temp" -depth -delete' EXIT
git_github() { git -c credential.helper= -c 'credential.helper=!gh auth git-credential' "$@"; }

tag=$(python3 scripts/prepare-release.py "$temp/assets" "${ANDROID_BUILD_TOOLS:-$ANDROID_HOME/build-tools/35.0.0}/apksigner" "$notes")
python3 scripts/sign-release.py "$temp/assets/release.json" "$temp/assets/release-signed.json" --key "$CENTAURI_UPDATE_SIGNING_KEY"
set -- "$temp/assets/"*
images=
if [ "${CENTAURI_RELEASE_IMAGES:-0}" = 1 ]; then
    boards=$(python3 -c 'import json; print(" ".join(json.load(open("deploy/armbian/images.json"))))')
    for board in $boards; do
        images="$images Centauri3D-OS-${tag#v}-1-$board.img.xz"
    done
elif [ "${CENTAURI_RELEASE_RPI:-0}" = 1 ]; then
    images="Centauri3D-OS-${tag#v}-1-rpi4b.img.xz Centauri3D-Control-${tag#v}-1-rpi4b.img.xz"
fi
if [ -n "$images" ]; then
    cp "$temp/assets/SHA256SUMS" "$temp/assets/SHA256SUMS-all"
    for name in $images; do
        (cd dist && sha256sum -c "$name.sha256")
        cat "dist/$name.sha256" >> "$temp/assets/SHA256SUMS-all"
        set -- "$@" "$root/dist/$name" "$root/dist/$name.sha256"
    done
    set -- "$@" "$temp/assets/SHA256SUMS-all"
fi
if [ -n "$stage" ]; then
    (cd "$temp/assets" && sha256sum -c SHA256SUMS)
    mkdir -- "$stage"
    cp -- "$@" "$stage/"
    cp -- "$notes" "$stage/release-notes.md"
    printf 'Lokal utgivelsestest %s er klar i %s\n' "$tag" "$stage"
    exit 0
fi
git_github clone "https://github.com/$repo.git" "$temp/repo"
if ! git -C "$temp/repo" rev-parse --verify HEAD >/dev/null 2>&1; then
    git -C "$temp/repo" symbolic-ref HEAD refs/heads/main
    cp deploy/desktop/github-release-readme.md "$temp/repo/README.md"
    git -C "$temp/repo" add README.md
    git -C "$temp/repo" -c user.name=Centauri3D -c user.email=centauri3d@users.noreply.github.com commit -m "Legg til Centauri3D-nedlastinger"
    git_github -C "$temp/repo" push -u origin main
fi

if ! gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
    gh release create "$tag" --repo "$repo" --title "Centauri3D ${tag#v}" --target main --draft --notes-file "$notes"
fi
if [ "$(gh release view "$tag" --repo "$repo" --json isDraft --jq .isDraft)" = true ]; then
    if [ -n "$images" ]; then
        gh release view "$tag" --repo "$repo" --json assets --jq '.assets[] | select(.state=="uploaded") | .digest + "  " + .name' > "$temp/existing"
        for file do
            name=${file##*/}
            digest=$(sha256sum "$file" | cut -d' ' -f1)
            if ! grep -Fxq "sha256:$digest  $name" "$temp/existing"; then
                gh release upload "$tag" --repo "$repo" --clobber "$file"
            fi
        done
    else
        gh release upload "$tag" --repo "$repo" --clobber "$@"
    fi
fi
mkdir "$temp/verify"
gh release download "$tag" --repo "$repo" --dir "$temp/verify" \
    --pattern '*.apk' --pattern '*.deb' --pattern 'SHA256SUMS' --pattern 'release.json' --pattern 'release-signed.json'
if [ -n "$images" ]; then
    gh release view "$tag" --repo "$repo" --json assets --jq '.assets[] | select(.state=="uploaded") | .digest + "  " + .name' > "$temp/uploaded"
    for file do
        name=${file##*/}
        digest=$(sha256sum "$file" | cut -d' ' -f1)
        grep -Fxq "sha256:$digest  $name" "$temp/uploaded"
    done
fi
(cd "$temp/verify" && sha256sum -c SHA256SUMS)
cmp "$temp/assets/SHA256SUMS" "$temp/verify/SHA256SUMS"
cmp "$temp/assets/release.json" "$temp/verify/release.json"
cmp "$temp/assets/release-signed.json" "$temp/verify/release-signed.json"
gh release edit "$tag" --repo "$repo" --draft=false --latest
mkdir "$temp/public"
for file in "$temp/assets/"*.deb "$temp/assets/release-signed.json"; do
    name=${file##*/}
    curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
        --retry 5 --retry-all-errors --connect-timeout 10 --max-time 120 \
        --output "$temp/public/$name" "https://github.com/$repo/releases/download/$tag/$name"
    cmp -- "$file" "$temp/public/$name"
done
cp "$temp/assets/release.json" "$temp/assets/release-signed.json" "$temp/repo/"
cp "$temp/assets/SHA256SUMS" "$temp/repo/SHA256SUMS"
git -C "$temp/repo" add release.json release-signed.json SHA256SUMS
if ! git -C "$temp/repo" diff --cached --quiet; then
    git -C "$temp/repo" -c user.name=Centauri3D -c user.email=centauri3d@users.noreply.github.com commit -m "Publiser oppdateringer for $tag"
    git_github -C "$temp/repo" push origin HEAD:main
fi
if [ "${CENTAURI_RELEASE_APT:-0}" = 1 ]; then
    sh scripts/publish-apt.sh "$tag"
fi
