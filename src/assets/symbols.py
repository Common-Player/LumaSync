from pathlib import Path
import json,re
base=Path(__file__).resolve().parents[2]
icons='layout-grid monitor-smartphone history circle-help qr-code check circle-check refresh-cw folder-plus plus monitor laptop smartphone copy x arrow-up-right chevron-right chevron-down arrow-right network shield-check arrow-down arrow-up folder folder-open folders folder-sync folder-clock globe hard-drive pause play trash-2 ellipsis link-2 pencil wifi scan-line search alert-circle triangle-alert file-text info clock-3 radio radar arrow-up-down user-round settings-2 share-2 link-2-off hand mouse-pointer-click file-check-2 inbox power lock-keyhole'.split()
out={}
for i in icons:
 p=base/'tools/node_modules/lucide-static/icons'/(i+'.svg')
 if not p.exists():print('Missing',i);continue
 out[i]=re.search(r'<svg[^>]*>(.+?)</svg>',p.read_text(),re.S).group(1).strip()
(base/'src/bridge/web/icons.js').write_text('// Lucide Icons 0.468.0 – ISC. See Notices.txt\nconst symbols='+json.dumps(out)+';\n')
