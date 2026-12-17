"""Browser pairing tests. No external network or system clipboard is used."""
import hashlib
from urllib.parse import quote_plus, urlencode
from cluster import *
from playwright.sync_api import sync_playwright


def qr_reader(base):
    """Decode actual rendered QR pixels using the same ZXing as Android."""
    core = work/'tools/android/core-3.5.3.jar'
    assert core.is_file(), 'Build Android first to obtain the verified ZXing jar'
    java = base/'ReadPairQR.java'
    java.write_text('''
import com.google.zxing.*;
import com.google.zxing.common.HybridBinarizer;
import com.google.zxing.qrcode.QRCodeReader;
import javax.imageio.ImageIO;
class ReadPairQR {
    public static void main(String[] args) throws Exception {
        var im = ImageIO.read(System.in);
        int w = im.getWidth(), h = im.getHeight();
        var source = new RGBLuminanceSource(w, h, im.getRGB(0, 0, w, h, null, 0, w));
        var decoded = new QRCodeReader().decode(new BinaryBitmap(new HybridBinarizer(source)));
        System.out.print(decoded.getText());
    }
}
''')
    subprocess.run(['javac', '-cp', core, java], check=True)
    def read(page):
        page.locator('.bigqr').evaluate('img => img.decode()')
        return subprocess.check_output(['java', '-Djava.awt.headless=true', '-cp',
            os.pathsep.join(map(str, (core,base))), 'ReadPairQR'],
            input=page.locator('.bigqr').screenshot()).decode()
    return read


def page_for(browser, width):
    page = browser.new_page(viewport={'width':width,'height':815}, locale='zh-CN')
    page.set_default_timeout(18000)
    page.add_init_script('''Object.defineProperty(navigator,'clipboard',{
        value:{writeText:async text=>{window.copied=text}}
    })''')
    return page


def copied(page, selector):
    page.evaluate('window.copied=null')
    page.locator(selector).click()
    page.wait_for_function('!!window.copied')
    return page.evaluate('window.copied')


def full_size(node):
    # A display-only fixture, never submitted to a running engine.
    lan = [f'tcp://192.168.1.{i}:22000' for i in range(1,5)]
    wan = ['quic://[2606:4700:4700:'+('abc:' if i==1 else 'abcd:')*4+str(i)+']:22000'
           for i in range(1,4)]
    relay = [f'relay://[2606:4700:4700::{i}]:22067/?id={node.id}' for i in (5,6)]
    raw = 'lumasync://pair?id='+node.id+'&v=3'+''.join('&addr='+quote_plus(x) for x in lan+wan+relay)
    code = raw+'&check='+hashlib.sha256(raw.encode()).hexdigest()[:16]
    assert len(code)==768
    return code


def refresh_test(browser, node, decode):
    page = page_for(browser, 360)
    snap = node.state()
    # Simulate an address change while the QR modal stays open. Use the
    # real local engine QR renderer without sending the fixture to a peer.
    page.route('**/api', lambda route:route.fulfill(json=snap))
    page.goto(node.url)
    page.locator('nav [data-id="1"]').click()
    page.locator('.identity .pair-notice').get_by_text('尚未获取中继地址',exact=False).wait_for()
    page.locator('.qrframe').click()
    page.locator('.pair-details summary').click()
    assert page.locator('#pairValue').input_value()==snap['pairCode']
    code = full_size(node)
    version = hashlib.sha256(code.encode()).hexdigest()[:16]
    png = request(node.rest.removesuffix('rest/')+'qr/?text='+quote_plus(code),
                  **{'X-API-Key':node.key})
    page.route('**/code.png*',lambda route:route.fulfill(body=png,content_type='image/png')
               if route.request.url.endswith('?v='+version) else route.continue_())
    snap.update(pairCode=code,pairVersion=version,pairRoutes={'lan':4,'wan':3,'relay':2})
    page.evaluate('refresh(true)')
    assert page.locator('.bigqr').get_attribute('src')=='code.png?v='+version
    assert page.locator('#pairValue').input_value()==code
    assert '局域网、公网、中继' in page.locator('#pairNotice').inner_text()
    assert '尚未获取' not in page.locator('#pairNotice').inner_text()
    assert copied(page,'#modal [data-act=copyPair]')==code
    assert page.evaluate('pairInput(window.copied).value')==code
    assert decode(page)==code
    assert page.locator('#modal').evaluate('e=>e.scrollWidth<=e.clientWidth')
    page.keyboard.press('Escape')
    assert copied(page,'.identity [data-act=copyPair]')==code
    assert page.locator('body').evaluate('e=>e.scrollWidth<=e.clientWidth')
    page.close()
    print('PASS: refreshed a 768-byte ID in an open QR view, decoded pixels and verified copy')


with ExitStack() as stack:
    base=pathlib.Path(stack.enter_context(tempfile.TemporaryDirectory(dir=work/'build')))
    a,b=[Node(base/n,stack) for n in ['手机','电脑']]
    pw=stack.enter_context(sync_playwright())
    br=pw.chromium.launch(headless=True,executable_path='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome')
    stack.callback(br.close)
    decode=qr_reader(base)
    refresh_test(br,b,decode)
    sender=page_for(br,390)
    receiver=page_for(br,980)
    for page,n in [(sender,a),(receiver,b)]:
        page.goto(n.url)
        page.wait_for_selector('.hero')
    receiver.locator('#me button').click()
    receiver.locator('.bigqr').wait_for()
    code=copied(receiver,'#modal [data-act=copyPair]')
    assert code==b.state()['pairCode']==decode(receiver)
    assert '&v=3&' in code and '&check=' in code
    receiver.locator('.pair-details summary').click()
    assert copied(receiver,'#modal [data-act=copy]')==b.id
    receiver.locator('.pair-details summary').click()

    sender.locator('[data-act=pair]').click()
    sender.locator('#otherID').fill(b.id[:7])
    sender.locator('#modal button[type=submit]').click()
    sender.locator('.err').get_by_text('仅供核对',exact=False).wait_for()
    old='lumasync://pair?'+urlencode({'addr':b.addr,'id':b.id})
    sender.evaluate('code=>window.onScanResult(code)',old)
    assert sender.locator('#otherID').input_value()==old
    sender.locator('#otherID').fill(b.id)
    sender.locator('#modal button[type=submit]').click()
    sender.locator('.hero h2').get_by_text('设备尚未连通').wait_for()
    assert not b.state()['pending']
    sender.locator('[data-act=devices]').click()
    sender.locator('.dev[data-id="'+b.id+'"]').click()
    sender.locator('#modal [data-act=updateAddress]').click()
    sender.evaluate('code=>window.onScanResult(code)',code)
    assert sender.locator('#otherID').input_value()==code
    sender.locator('#otherID').fill(' '+code+' ')
    sender.locator('#modal button[type=submit]').click()
    accept=receiver.locator('#modal [data-act=acceptDevice]')
    accept.wait_for()
    assert len(b.state()['devices'])==1
    accept.click()
    sender.locator('nav [data-id="0"]').click()
    for page in [sender,receiver]:
        page.locator('.hero h2').get_by_text('设备已连接').wait_for()
    for n,remote in [(a,b),(b,a)]:
        s=n.state()
        assert s['connections'][remote.id]['connected'] and not s['folders']
        assert len(s['devices'])==2
    sender.locator('nav [data-id="1"]').click()
    sender.locator('.dev[data-id="'+a.id+'"]').click()
    assert copied(sender,'#modal [data-act=copyPair]')==a.state()['pairCode']
    sender.keyboard.press('Escape')
    sender.locator('.dev[data-id="'+b.id+'"]').click()
    sender.locator('#modal [data-act=updateAddress]').click()
    sender.locator('#otherID').fill(a.state()['pairCode'])
    sender.locator('#modal button[type=submit]').click()
    sender.locator('.err').get_by_text('不符',exact=False).wait_for()
    assert len(a.state()['devices'])==2
    print('PASS: pure ID, previous QR, scan callback, paste to update, single consent and peer guard')
