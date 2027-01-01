#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
: "${CENTAURI_APT_ARCHIVE_FINGERPRINT:?Oppgi fingeravtrykket til den etablerte APT-nøkkelen}"
tag=${1:?Bruk scripts/publish-apt.sh vX.Y.Z}
printf '%s\n' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'
version="${tag#v}-1"
repo=isaksen20/centauri3d-releases
remote="https://github.com/$repo.git"
public="https://isaksen20.github.io/centauri3d-releases/apt"
branch=gh-pages

mkdir -p dist
work=$(mktemp -d "$root/dist/.apt-publish.XXXXXXXX")
trap 'find "$work" -depth -delete' EXIT
git_github() { git -c credential.helper= -c 'credential.helper=!gh auth git-credential' "$@"; }

test "$(gh release view "$tag" --repo "$repo" --json isDraft,isPrerelease --jq '.isDraft or .isPrerelease')" = false
mkdir "$work/assets"
gh release download "$tag" --repo "$repo" --dir "$work/assets" \
    -p "centauri3d_${version}_amd64.deb" -p "centauri3d_${version}_arm64.deb" -p release-signed.json
go run ./scripts/verify-apt-assets.go "$work/assets" "$version"
sh scripts/build-apt.sh "$work/staged" "$CENTAURI_APT_ARCHIVE_FINGERPRINT" \
    "$work/assets/centauri3d_${version}_amd64.deb" "$work/assets/centauri3d_${version}_arm64.deb"

pages="$work/pages"
remote_head=$(git_github ls-remote --heads "$remote" "refs/heads/$branch")
if [ -n "$remote_head" ]; then
    git_github clone --depth 1 --branch "$branch" "$remote" "$pages"
    test -r "$pages/apt/version"
    previous=$(cat "$pages/apt/version")
    if command -v dpkg >/dev/null 2>&1; then
        dpkg --compare-versions "$version" ge "$previous"
    else
        flatpak-spawn --host dpkg --compare-versions "$version" ge "$previous"
    fi
    cmp "$pages/apt/centauri3d-archive-keyring.gpg" "$work/staged/centauri3d-archive-keyring.gpg"
    for arch in amd64 arm64; do
        package="pool/main/c/centauri3d/$arch/centauri3d_${version}_$arch.deb"
        if [ -f "$pages/apt/$package" ]; then
            cmp "$pages/apt/$package" "$work/staged/$package"
        fi
    done
else
    git init -b "$branch" "$pages"
    git -C "$pages" remote add origin "$remote"
fi
mkdir -p "$pages/apt"
cp -a "$work/staged/." "$pages/apt/"
printf '%s\n' "$version" > "$pages/apt/version"
touch "$pages/.nojekyll"
cat > "$pages/apt/centauri3d.sources" <<EOF
Types: deb
URIs: $public/
Suites: centauri3d-trixie
Components: main
Signed-By: /etc/apt/keyrings/centauri3d-archive-keyring.gpg
EOF
fingerprint=$(printf '%s' "$CENTAURI_APT_ARCHIVE_FINGERPRINT" | tr '[:lower:]' '[:upper:]')
cat > "$pages/index.html" <<EOF
<!doctype html>
<html lang="nb">
<meta charset="utf-8">
<title>Centauri3D APT</title>
<h1>Centauri3D APT for Debian 13</h1>
<p>Centauri3D $version for amd64 og arm64.</p>
<p>Last ned <a href="apt/centauri3d-archive-keyring.gpg">arkivnøkkelen</a> og
<a href="apt/centauri3d.sources">APT-kilden</a> til samme mappe. Kontroller nøkkelen før installasjon.</p>
<pre>gpg --show-keys --fingerprint centauri3d-archive-keyring.gpg</pre>
<p>Arkivnøkkelens fingeravtrykk er <code>$fingerprint</code>.</p>
<pre>sudo install -d -m 0755 /etc/apt/keyrings
sudo install -m 0644 centauri3d-archive-keyring.gpg /etc/apt/keyrings/
sudo install -m 0644 centauri3d.sources /etc/apt/sources.list.d/
sudo apt update
sudo apt install -t centauri3d-trixie centauri3d</pre>
<p>Installer når skriverne er ledige. En manuell APT-oppgradering kan starte Centauri3D-tjenesten på nytt.</p>
</html>
EOF
git -C "$pages" add apt/ .nojekyll index.html
if ! git -C "$pages" diff --cached --quiet; then
    git -C "$pages" -c user.name=Centauri3D -c user.email=centauri3d@users.noreply.github.com \
        commit -m "Publiser APT-kanalen for $tag"
    git_github -C "$pages" push origin "HEAD:refs/heads/$branch"
fi
printf '%s\n' "$public/"
