#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
{
cat <<'TEXT'
轻同步 LumaSync 0.3.1 • 独立开发的试用版，与 Syncthing 项目无隶属关系。
Includes Syncthing v2.2.0, Copyright The Syncthing Authors. Mozilla Public License 2.0.
Original, unmodified source including vendored dependencies:
https://github.com/syncthing/syncthing/releases/download/v2.2.0/syncthing-source-v2.2.0.tar.gz
https://github.com/syncthing/syncthing/tree/v2.2.0
Windows x64 and macOS arm64 engines are from official builds. macOS x64 and Android arm64 engines are compiled from the same source release.
The LumaSync UI and process manager communicate with Syncthing via its local REST API.
TEXT
# Read the verified archives directly so bridge-only releases also include all
# notices after the unpacked upstream sources have been cleaned up.
unzip -p downloads/syncthing-macos-universal-v2.2.0.zip '*/LICENSE.txt' '*/AUTHORS.txt'
echo 'Lucide Icons 0.468.0 • https://lucide.dev'
cat src/assets/Lucide-LICENSE.txt
echo 'Go runtime • https://go.dev/'
cat "$(GOTOOLCHAIN=go1.26.12 go env GOROOT)/LICENSE"
} > bin/Notices.txt
python3 - <<'PY' >> bin/Notices.txt
from pathlib import PurePosixPath
import tarfile
names = {'license','license.md','license.txt','copying','notice','copyright','license-mit','license-apache'}
notices = {}
with tarfile.open('downloads/syncthing-source-v2.2.0.tar.gz', 'r|gz') as archive:
    for entry in archive:
        if not entry.isfile() or not entry.name.startswith('syncthing/vendor/'):
            continue
        relative = PurePosixPath(entry.name).relative_to('syncthing/vendor')
        if relative.name.lower() in names:
            notices[relative] = archive.extractfile(entry).read().decode(errors='replace').replace('\r\n', '\n')
if not notices:
    raise SystemExit('No Syncthing vendor notices found')
for relative, text in sorted(notices.items()):
    print('\n\n---- Syncthing vendor /',relative,'----\n')
    print(text)
PY
