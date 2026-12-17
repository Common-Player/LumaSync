#!/bin/bash
set -e
cd "$(dirname "$0")/../.."
mkdir -p build/icon.iconset bin
NODE_PATH="$PWD/tools/node_modules" node - <<'JS'
const {Resvg}=require('@resvg/resvg-js'), fs=require('fs'),src=fs.readFileSync('src/bridge/web/logo.svg');
for(const size of [16,32,128,256,512]) for(const m of [1,2]) {
let img = new Resvg(src,{fitTo:{mode:'width',value:size*m}}).render().asPng()
fs.writeFileSync('build/icon.iconset/icon_'+size+'x'+size+(m>1?'@2x':'')+'.png',img)
if(size*m===512)fs.writeFileSync('bin/icon.png',img)
}
JS
iconutil -c icns build/icon.iconset -o bin/icon.icns
python3 - <<'PY'
from PIL import Image
Image.open('bin/icon.png').save('bin/icon.ico',sizes=[(i,i) for i in [16,24,32,48,64,128,256]])
PY
