#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
BASE="$PWD"
mkdir -p bin/{android,mac,windows} build
cp downloads/syncthing-windows-amd64-v2.2.0/syncthing.exe bin/windows/
export GOTOOLCHAIN=go1.26.12
cd downloads/syncthing
flags="-s -w -X github.com/syncthing/syncthing/lib/build.Version=v2.2.0"
tags="sqlite_omit_load_extension sqlite_dbstat"
if [ "${1:-all}" != 'android' ]; then
GOOS=darwin GOARCH=amd64 CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0 go build -tags "$tags" -trimpath -ldflags "$flags" -o ../../build/intel ./cmd/syncthing
lipo ../syncthing-macos-universal-v2.2.0/syncthing -thin arm64 -output ../../build/arm
lipo -create ../../build/arm ../../build/intel -output ../../bin/mac/syncthing
codesign -fs - ../../bin/mac/syncthing
fi
if [ "${1:-all}" != 'mac' ]; then
export CC="${NDK_CC:-$BASE/tools/android-ndk-r27d/toolchains/llvm/prebuilt/darwin-x86_64/bin/aarch64-linux-android30-clang}"
GOOS=android GOARCH=arm64 CGO_ENABLED=1 CGO_LDFLAGS="-Wl,-z,max-page-size=16384" go build -tags "$tags" -trimpath -ldflags "-checklinkname=0 $flags" -o ../../bin/android/syncthing ./cmd/syncthing
fi
