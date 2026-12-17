"""Fetch a pinned upstream release and optionally the macOS Android NDK."""
from pathlib import Path
from concurrent.futures import ThreadPoolExecutor
from hashlib import sha256
import os,sys,subprocess,shutil
root=Path(__file__).resolve().parents[1]
downloads=root/'downloads'
tools=root/'tools'
for path in (downloads,tools,root/'build',root/'bin'):
    path.mkdir(parents=True,exist_ok=True)
version='v2.2.0'
assets={
    'syncthing-source-v2.2.0.tar.gz':'52c5d17cb293e491485f284f4148cb9d0379c68c087179d350ee7bbb993b5540',
    'syncthing-windows-amd64-v2.2.0.zip':'b1d231de3656f3f0160f0cac88c6652da8e568827971a7b418b2c07de3184315',
    'syncthing-macos-universal-v2.2.0.zip':'1bba6d628e0a5598aa24422ab9ccd0045f2bbfdd136468995991848085e3ea08'
}
def check(file,digest):
    if not file.is_file():return False
    h=sha256()
    with file.open('rb') as f:
        for b in iter(lambda:f.read(1048576),b''):h.update(b)
    return h.hexdigest()==digest
def fetch(file,digest,urls):
    if check(file,digest):return
    part=file.with_suffix(file.suffix+'.part')
    for url in urls:
        r=subprocess.run(['curl','--max-time','800','--retry','2','-fsSL',url,'-o',part])
        if r.returncode==0 and check(part,digest):
            os.replace(part,file)
            return
    raise RuntimeError(f'Download or digest mismatch: {file.name}')
def unpack(name):
    file=downloads/name
    fetch(file,assets[name],[f'https://release.syncthingcdn.net/{version}/{name}',f'https://github.com/syncthing/syncthing/releases/download/{version}/{name}'])
    if name.endswith('zip'):
        subprocess.run(['unzip','-oq',name],cwd=downloads,check=True)
    else:
        subprocess.run(['tar','xf',name],cwd=downloads,check=True)
with ThreadPoolExecutor(max_workers=3) as pool:
    list(pool.map(unpack,assets))
if '--android' in sys.argv and not os.environ.get('NDK_CC'):
    ndk=tools/'ndk.zip'
    fetch(ndk,'e69092f9d2bfa5d1199039980a14eb91c03cc971ab5c6968fc08a8e6b84e7bb7',['https://dl.google.com/android/repository/android-ndk-r27d-darwin.zip'])
    subprocess.run(['unzip','-oq',ndk.name,'android-ndk-r27d/toolchains/llvm/prebuilt/darwin-x86_64/*'],cwd=tools,check=True)
for asset in (root/'src/assets/compiled').glob('icon.*'):
    shutil.copy2(asset,root/'bin'/asset.name)
print('Syncthing release hashes verified')
