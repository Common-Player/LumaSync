#!/usr/bin/env bash
# Builds the Android shell from Java sources, resources, and two local Android PIE executables.
set -euo pipefail
SRC="$(cd "$(dirname "$0")" && pwd)"
WORK="$(cd "$SRC/../.." && pwd)"
BIN="$WORK/bin"
TOOLS="$WORK/tools/android"
BUILD="$WORK/build/android"
KEYS="$WORK/keys"
OUT="${LUMA_OUT:-$WORK/outputs}"
PACKAGE_ONLY="${LUMA_PACKAGE_ONLY:-0}"
mkdir -p "$BUILD" "$TOOLS" "$OUT" "$KEYS"
cd "$TOOLS"
get_verified() {
    local url="$1" file="$2" sha="$3"
    if [ ! -e "$file" ]; then
        curl -fsSL --retry 2 --max-time 300 "$url" -o "$file.part"
        mv "$file.part" "$file"
    fi
    printf '%s  %s\n' "$sha" "$file" | shasum -a 256 --check
}
if [ -n "${ANDROID_HOME:-}" ] && [ -e "$ANDROID_HOME/platforms/android-35/android.jar" ] && [ -x "$ANDROID_HOME/build-tools/35.0.1/aapt2" ]; then
    JAR="$ANDROID_HOME/platforms/android-35/android.jar"
    BT="$ANDROID_HOME/build-tools/35.0.1"
else
    if [ "$(uname -s)" != Darwin ]; then
        echo 'Set ANDROID_HOME to an SDK with platform android-35 and build-tools 35.0.1.' >&2
        exit 1
    fi
    get_verified https://dl.google.com/android/repository/platform-35_r02.zip platform-35_r02.zip 0988cacad01b38a18a47bac14a0695f246bc76c1b06c0eeb8eb0dc825ab0c8e0
    get_verified https://dl.google.com/android/repository/build-tools_r35.0.1_macosx.zip build-tools_r35.0.1_macosx.zip c01e4b763da96ae5ef67e8bdf2abc94fb6cb3e73a42209581feb6a7019a51b9c
    BT="$TOOLS/android-15"
    JAR="$TOOLS/android-35/android.jar"
    [ -e "$JAR" ] || unzip -oq platform-35_r02.zip
    [ -x "$BT/aapt2" ] || unzip -oq build-tools_r35.0.1_macosx.zip
fi
ZX="$TOOLS/core-3.5.3.jar"
get_verified https://repo.maven.apache.org/maven2/com/google/zxing/core/3.5.3/core-3.5.3.jar "$ZX" 8d8064c1636fdaef7189dd9055c7d59950a8940a12f2293956446ec3c109fd82

TMP="$(mktemp -d "$BUILD/pack.XXXXXXXX")"
trap 'rm -rf "$TMP"' EXIT
cd "$TMP"
mkdir -p res/drawable-xxxhdpi assets gen classes dex lib/arm64-v8a
cp -R "$SRC/res/." res/
cp "$BIN/icon.png" res/drawable-xxxhdpi/luma.png
cp "$BIN/Notices.txt" "$SRC"/licenses/*.txt assets/
"$BT/aapt2" compile --dir res -o resources.zip
"$BT/aapt2" link -I "$JAR" --manifest "$SRC/AndroidManifest.xml" -A assets --java gen -o unsigned.apk resources.zip
javac -encoding UTF-8 -source 8 -target 8 -bootclasspath "$JAR" -classpath "$ZX:$BT/core-lambda-stubs.jar" -d classes \
    gen/app/lumasync/android/R.java "$SRC"/src/app/lumasync/android/*.java
if [[ "$PACKAGE_ONLY" != 1 ]]; then
    javac -encoding UTF-8 -classpath "classes:$ZX" -d tests "$SRC/test/PairQrTest.java"
    java -classpath "tests:classes:$ZX" app.lumasync.android.PairQrTest
fi
jar cf app.jar -C classes .
"$BT/d8" --release --min-api 30 --lib "$JAR" --output dex app.jar "$ZX"
cp dex/classes.dex .
for name in bridge syncthing; do cp "$BIN/android/$name" "lib/arm64-v8a/lib$name.so"; done
if [[ "$PACKAGE_ONLY" != 1 ]]; then
python3 - <<'PY'
from pathlib import Path
import struct
for file in Path('lib/arm64-v8a').glob('*.so'):
    buf=file.read_bytes()
    assert buf[:6]==b'\x7fELF\x02\x01' and struct.unpack_from('<HH',buf,16)==(3,183),file
    off=struct.unpack_from('<Q',buf,32)[0]
    width,count=struct.unpack_from('<HH',buf,54)
    segments=[struct.unpack_from('<2I6Q',buf,off+i*width) for i in range(count)]
    assert any(s[0]==3 and buf[s[2]:s[2]+s[5]]==b'/system/bin/linker64\0' for s in segments),file
    assert all(s[7]>=16384 and (s[2]-s[3])%16384==0 for s in segments if s[0]==1),file
PY
fi
zip -q unsigned.apk classes.dex lib/arm64-v8a/*.so
"$BT/zipalign" -f -P 16 4 unsigned.apk aligned.apk
(
    umask 077
    if [ ! -f "$KEYS/luma-test.p12" ]; then
        openssl rand -hex 32 > "$KEYS/luma-test.pass"
        keytool -genkeypair -storetype PKCS12 -alias luma-test \
            -keystore "$KEYS/luma-test.p12" -storepass:file "$KEYS/luma-test.pass" \
            -keypass:file "$KEYS/luma-test.pass" -keyalg RSA -keysize 3072 -validity 10000 \
            -dname 'CN=LumaSync Local Test, O=LumaSync'
    fi
)
"$BT/apksigner" sign --ks "$KEYS/luma-test.p12" --ks-key-alias luma-test --ks-pass "file:$KEYS/luma-test.pass" \
    --v4-signing-enabled false --out app.apk aligned.apk
if [[ "$PACKAGE_ONLY" != 1 ]]; then
    "$BT/zipalign" -c -P 16 4 app.apk
    "$BT/apksigner" verify --verbose --print-certs app.apk
    "$BT/aapt" dump badging app.apk | grep -E '^(package|application-label|sdkVersion|targetSdkVersion|native-code|launchable-activity):'
fi
cp app.apk "$OUT/LumaSync-Android-arm64.apk"
