#!/bin/bash
set -eu
cd "$(dirname "$0")/bridge"
export GOTOOLCHAIN=go1.26.12 CGO_ENABLED=0
mkdir -p ../../bin/{android,windows,mac} ../../build
case "${1:-all}" in
android|all) GOOS=android GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o ../../bin/android/bridge . ;;
esac
case "${1:-all}" in
windows|all) GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ../../bin/windows/bridge.exe . ;;
esac
case "${1:-all}" in
mac|all)
for arch in arm64 amd64; do
 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags="-s -w" -o ../../build/bridge-$arch .
done
lipo -create ../../build/bridge-{arm64,amd64} -output ../../bin/mac/bridge
codesign -fs - ../../bin/mac/bridge ;;
esac
