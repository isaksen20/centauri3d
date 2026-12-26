#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
: "${ANDROID_HOME:?Sett ANDROID_HOME til Android SDK-mappen}"
: "${JAVA_HOME:?Sett JAVA_HOME til JDK-mappen}"
tools=${ANDROID_BUILD_TOOLS:-"$ANDROID_HOME/build-tools/35.0.0"}
platform="$ANDROID_HOME/platforms/android-35/android.jar"
cache=${CENTAURI_BUILD_CACHE:-"${XDG_CACHE_HOME:-$HOME/.cache}/centauri3d"}
private_signing="${XDG_DATA_HOME:-$HOME/.local/share}/centauri3d/signing"
signing=${CENTAURI_SIGNING_DIR:-"$cache"}
if [ -z "${CENTAURI_SIGNING_DIR:-}" ] && [ -z "${CENTAURI_BUILD_CACHE:-}" ] && [ -f "$private_signing/android-signing.p12" ]; then
    signing=$private_signing
fi
key=${CENTAURI_KEYSTORE:-"$signing/android-signing.p12"}
version=$(sed -n 's/.*android:versionName="\([0-9][0-9.]*\)".*/\1/p' android/AndroidManifest.xml)
: "${version:?Fant ikke versjonsnummer i AndroidManifest.xml}"
output=${1:-"$root/dist/Centauri3D-$version.apk"}
case "$output" in /*) ;; *) output="$root/$output";; esac
mkdir -p "$cache" "$(dirname "$output")"
umask 077
work=$(mktemp -d "$cache/build.XXXXXXXX")
trap 'rm -rf "$work"' EXIT HUP INT TERM
zxing="$cache/zxing-core-3.5.4.jar"
check_zxing() {
  printf '%s  %s\n' '71de5d89341b5fcf5dd89da7f44e84d825d0e084cdf3ec77c9abe26b0f0ceb13' "$1" | sha256sum -c --status
}
if ! check_zxing "$zxing" 2>/dev/null; then
    curl -fsSL https://repo.maven.apache.org/maven2/com/google/zxing/core/3.5.4/core-3.5.4.jar -o "$work/zxing.jar"
    check_zxing "$work/zxing.jar"
    mv "$work/zxing.jar" "$zxing"
fi
export PATH="$JAVA_HOME/bin:$PATH"
# Go 1.26 aligns cgo callback frames used by the Android JNI bindings (Go issue #46893).
export GOTOOLCHAIN=go1.26.11+auto
mobile_version=$(go list -m -f '{{.Version}}' golang.org/x/mobile)
mkdir "$work/bin" "$work/generated" "$work/classes" "$work/dex" "$work/apk"
GOBIN="$work/bin" go install "golang.org/x/mobile/cmd/gomobile@$mobile_version" "golang.org/x/mobile/cmd/gobind@$mobile_version"
export PATH="$work/bin:$PATH"
gomobile bind -target=android/arm64,android/amd64 -androidapi 24 -o "$work/mobile.aar" ./mobile
unzip -p "$work/mobile.aar" classes.jar > "$work/mobile.jar"
unzip -q "$work/mobile.aar" 'jni/*' -d "$work"
"$tools/aapt2" compile --dir android/res -o "$work/resources.zip"
cp -R android/assets "$work/assets"
cp LICENSE "$work/assets/licenses/Centauri3D-MIT.txt"
"$tools/aapt2" link -I "$platform" --manifest android/AndroidManifest.xml -A "$work/assets" --java "$work/generated" -o "$work/unsigned.apk" "$work/resources.zip"
javac --release 8 -encoding UTF-8 -classpath "$platform:$work/mobile.jar:$zxing" -d "$work/classes" \
  android/src/no/centauri3d/app/*.java "$work/generated/no/centauri3d/app/R.java"
jar cf "$work/ui.jar" -C "$work/classes" .
"$tools/d8" --lib "$platform" --min-api 24 --output "$work/dex" "$work/ui.jar" "$work/mobile.jar" "$zxing"
mv "$work/dex/classes.dex" "$work/apk/"
mv "$work/jni" "$work/apk/lib"
(cd "$work/apk" && zip -q -0 -r "$work/unsigned.apk" classes.dex lib)
"$tools/zipalign" -P 16 -f 4 "$work/unsigned.apk" "$work/aligned.apk"
if [ -z "${CENTAURI_KEYSTORE:-}" ]; then
    if [ ! -f "$key" ]; then
        mkdir -p "$signing"
        openssl rand -hex 24 > "$signing/signing-password"
        keytool -genkeypair -keystore "$key" -storetype PKCS12 -storepass:file "$cache/signing-password" \
          -alias centauri3d -keyalg EC -groupname secp256r1 -validity 3650 -dname "CN=Centauri3D"
    fi
    "$tools/apksigner" sign --v4-signing-enabled false --ks "$key" --ks-pass "file:$signing/signing-password" --out "$output" "$work/aligned.apk"
else
    "$tools/apksigner" sign --v4-signing-enabled false --ks "$key" --out "$output" "$work/aligned.apk"
fi
"$tools/apksigner" verify --verbose "$output"
chmod 0644 "$output"
