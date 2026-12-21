#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
: "${ANDROID_HOME:?Sett ANDROID_HOME til Android SDK-mappen}"
: "${1:?Oppgi en fil med utgivelsesnotater}"
notes=$(realpath "$1")
repo=isaksen20/centauri3d-releases
temp=$(mktemp -d)
trap 'find "$temp" -depth -delete' EXIT
git_github() { git -c credential.helper= -c 'credential.helper=!gh auth git-credential' "$@"; }

tag=$(python3 scripts/prepare-release.py "$temp/assets" "${ANDROID_BUILD_TOOLS:-$ANDROID_HOME/build-tools/35.0.0}/apksigner")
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
    gh release upload "$tag" --repo "$repo" --clobber "$temp/assets/"*
fi
mkdir "$temp/verify"
gh release download "$tag" --repo "$repo" --dir "$temp/verify"
(cd "$temp/verify" && sha256sum -c SHA256SUMS)
cmp "$temp/assets/SHA256SUMS" "$temp/verify/SHA256SUMS"
cmp "$temp/assets/release.json" "$temp/verify/release.json"
gh release edit "$tag" --repo "$repo" --draft=false --latest
cp "$temp/assets/release.json" "$temp/repo/release.json"
cp "$temp/assets/SHA256SUMS" "$temp/repo/SHA256SUMS"
git -C "$temp/repo" add release.json SHA256SUMS
if ! git -C "$temp/repo" diff --cached --quiet; then
    git -C "$temp/repo" -c user.name=Centauri3D -c user.email=centauri3d@users.noreply.github.com commit -m "Publiser oppdateringer for $tag"
    git_github -C "$temp/repo" push origin HEAD:main
fi
