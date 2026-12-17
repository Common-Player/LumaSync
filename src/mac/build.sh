#!/bin/bash
# Build the universal, locally ad-hoc signed macOS 13+ client on macOS.
# Prerequisites: Apple's Command Line Tools (Swift 5.10+) and Python 3 + pip.
# BIN_DIR must contain mac/{bridge,syncthing}, icon.icns and Notices.txt.
set -euo pipefail

src="$(cd "$(dirname "$0")" && pwd)"
work="$(cd "$src/../.." && pwd)"
bin="${BIN_DIR:-$work/bin}"
out="${OUTPUT_DIR:-${LUMA_OUT:-$work/outputs}}"
package_only="${LUMA_PACKAGE_ONLY:-0}"
build="$work/build/mac"
mkdir -p "$out" "$build/cache" "$build/tmp"
export TMPDIR="$build/tmp" PIP_CACHE_DIR="$build/cache" PYTHONDONTWRITEBYTECODE=1
export COPYFILE_DISABLE=1
stage="$(mktemp -d "$build/tmp/build.XXXXXX")"
app="$stage/LumaSync.app"
bundle="$app/Contents"
volume="$stage/mount"
mounted=0
cleanup() {
    if [[ "$mounted" == 1 ]] && ! hdiutil detach -quiet "$volume"; then
        echo "Please eject the image at $volume" >&2
        return
    fi
    rm -rf "$stage"
}
trap cleanup EXIT

if [[ "$package_only" != 1 ]]; then
    for input in mac/bridge mac/syncthing icon.icns Notices.txt; do
        [[ -s "$bin/$input" ]] || { echo "Missing input $bin/$input" >&2; exit 1; }
    done
fi
mkdir -p "$bundle/MacOS" "$bundle/Resources" "$bundle/Helpers"
install -m 644 "$src/Info.plist" "$bundle/Info.plist"
if [[ "$package_only" != 1 ]]; then plutil -lint "$bundle/Info.plist"; fi
install -m 644 "$bin/icon.icns" "$bin/Notices.txt" "$bundle/Resources/"
for helper in bridge syncthing; do
    install -m 755 "$bin/mac/$helper" "$bundle/Helpers/$helper"
    if [[ "$package_only" != 1 ]]; then lipo "$bundle/Helpers/$helper" -verify_arch x86_64 arm64; fi
    codesign --force --sign - --timestamp=none --identifier "app.lumasync.$helper" "$bundle/Helpers/$helper"
done

sdk="$(xcrun --sdk macosx --show-sdk-path)"
compile() {
    xcrun swiftc -swift-version 5 -Osize -sdk "$sdk" -module-cache-path "$build/cache" \
        -file-prefix-map "$work=/LumaSync" "$@"
}
for arch in arm64 x86_64; do
    compile -target "$arch-apple-macosx13.0" -o "$stage/$arch" "$src/main.swift"
done
lipo -create "$stage/arm64" "$stage/x86_64" -output "$bundle/MacOS/LumaSync"
codesign --force --sign - --timestamp=none --options runtime "$app"
if [[ "$package_only" != 1 ]]; then
    codesign --verify --deep --strict --all-architectures --verbose "$app"
fi

# Installer instructions and icon layout. Dependencies stay in the build tree.
if ! PYTHONPATH="$build/deps" python3 -S -c 'import ds_store, mac_alias' 2>/dev/null; then
    python3 -m pip install --disable-pip-version-check --only-binary=:all: --require-hashes \
        --no-compile --target "$build/deps" -r "$src/requirements.txt"
fi
compile -target "$(uname -m)-apple-macosx13.0" -o "$stage/draw" "$src/Background.swift"
"$stage/draw" "$stage"
tiffutil -cathidpicheck "$stage/installer-1.png" "$stage/installer-2.png" -out "$stage/installer.tiff"

mount_image() {
    mkdir -p "$volume"
    hdiutil attach -quiet -nobrowse -noautoopen -owners off -mountpoint "$volume" "$@"
    mounted=1
}
unmount_image() {
    hdiutil detach -quiet "$volume"
    mounted=0
}
hdiutil create -quiet -size 152m -fs HFS+ -volname LumaSync -nospotlight "$stage/writable.dmg"
mount_image "$stage/writable.dmg"
ditto --noextattr --norsrc "$app" "$volume/LumaSync.app"
ln -s /Applications "$volume/Applications"
install -m 644 "$stage/installer.tiff" "$volume/.background.tiff"
install -m 644 "$bin/icon.icns" "$volume/.VolumeIcon.icns"
xcrun SetFile -a C "$volume"
PYTHONPATH="$build/deps" python3 -S "$src/layout.py" "$volume"
unmount_image
final="$stage/LumaSync-macOS-Universal.dmg"
hdiutil convert "$stage/writable.dmg" -quiet -format UDZO -imagekey zlib-level=9 -o "$final"
if [[ "$package_only" != 1 ]]; then
    hdiutil verify -quiet "$final"
    mount_image -readonly "$final"
    [[ "$(readlink "$volume/Applications")" == /Applications ]]
    [[ -s "$volume/.DS_Store" && -s "$volume/.background.tiff" ]]
    codesign --verify --deep --strict --all-architectures --verbose "$volume/LumaSync.app"
    for file in MacOS/LumaSync Helpers/bridge Helpers/syncthing; do
        path="$volume/LumaSync.app/Contents/$file"
        [[ -x "$path" ]]
        lipo "$path" -verify_arch x86_64 arm64
    done
    unmount_image
fi
mv -f "$final" "$out/LumaSync-macOS-Universal.dmg"
shasum -a 256 "$out/LumaSync-macOS-Universal.dmg"
