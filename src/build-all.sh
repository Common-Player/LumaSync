#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
python3 src/prepare.py --android
bash src/engines.sh
bash src/notices.sh
bash src/bridge.sh
if [[ "${LUMA_PACKAGE_ONLY:-0}" != 1 ]]; then
    (cd src/bridge && GOTOOLCHAIN=go1.26.12 go test ./...)
fi
bash src/mac/build.sh
bash src/windows/build.sh
bash src/android/build.sh
