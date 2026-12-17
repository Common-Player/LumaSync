#!/bin/sh
set -eu
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.26.12}"

SRC=$(cd "$(dirname "$0")" && pwd)
WORK=$(cd "$SRC/../.." && pwd)
BIN=${BIN:-"$WORK/bin"}
DEST="${DEST:-${LUMA_OUT:-$WORK/outputs}}"
PACKAGE_ONLY="${LUMA_PACKAGE_ONLY:-0}"
STAGE="$WORK/build/windows"
PACKAGE="LumaSync-Windows-x64-Setup.exe"
mkdir -p "$STAGE" "$DEST"
cd "$SRC"
if [ "$PACKAGE_ONLY" != 1 ]; then
  for input in "$BIN/icon.ico" "$BIN/Notices.txt" "$BIN/windows/syncthing.exe" "$BIN/windows/bridge.exe"; do
    if ! test -s "$input"; then echo "Missing package input: $input" >&2; exit 1; fi
  done
  go test ./...
  GOOS=windows GOARCH=amd64 go vet ./...
fi
cp *.go go.mod go.sum app.rc app.manifest setup.nsi "$BIN/icon.ico" "$STAGE/"
cd "$STAGE"

RC=${RC:-llvm-windres}
if ! command -v "$RC" >/dev/null 2>&1 && test -x /opt/homebrew/opt/llvm/bin/llvm-windres; then
  RC=/opt/homebrew/opt/llvm/bin/llvm-windres
fi
"$RC" --target=pe-x86-64 --codepage=65001 -i app.rc -o app_windows_amd64.syso -O coff
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags="-H windowsgui -s -w" -o LumaSync.exe .

cp "$BIN/windows/bridge.exe" "$BIN/windows/syncthing.exe" .
cp "$BIN/Notices.txt" Notices.txt
wvmod=$(go list -m -f '{{.Dir}}' github.com/wailsapp/go-webview2)
winloader=$(go list -m -f '{{.Dir}}' github.com/jchv/go-winloader)
sysmod=$(go list -m -f '{{.Dir}}' golang.org/x/sys)
{
  printf '\n\nWindows client · Go and golang.org/x/sys\n\n'
  cat "$sysmod/LICENSE"
  printf '\n\nWindows client · https://github.com/wailsapp/go-webview2\n\n'
  cat "$wvmod/LICENSE" "$wvmod/webviewloader/LICENSE"
  printf '\n\nWindows client · https://github.com/jchv/go-winloader\n\n'
  cat "$winloader/LICENSE.md"
} >> Notices.txt

NSIS=${NSIS:-makensis}
if ! command -v "$NSIS" >/dev/null 2>&1 && test -x "$WORK/tools/windows/makensis/3.13/bin/makensis"; then
  NSIS="$WORK/tools/windows/makensis/3.13/bin/makensis"
  export NSISDIR="$WORK/tools/windows/makensis/3.13/share/nsis"
fi
"$NSIS" -INPUTCHARSET UTF8 -V3 setup.nsi

# If 7-Zip is available, compare the actual payload in the installer to
# the input files, including the exact Syncthing and bridge binaries.
if [ "$PACKAGE_ONLY" != 1 ]; then
  SEVEN=${SEVEN:-7zz}
  if ! command -v "$SEVEN" >/dev/null 2>&1; then
    for tool in "$WORK"/tools/windows/sevenzip/*/libexec/7zz; do
      if test -x "$tool"; then SEVEN="$tool"; fi
    done
  fi
  if command -v "$SEVEN" >/dev/null 2>&1; then
    "$SEVEN" t "$PACKAGE"
    CHECK=$(mktemp -d "$STAGE/verify.XXXXXX")
    "$SEVEN" x -y -o"$CHECK" "$PACKAGE" LumaSync.exe syncthing.exe bridge.exe Notices.txt
    for f in LumaSync.exe syncthing.exe bridge.exe Notices.txt; do
      cmp "$CHECK/$f" "$f"
      rm "$CHECK/$f"
    done
    rmdir "$CHECK"
  fi
fi
cp "$PACKAGE" "$DEST/"
