"""One side initiates. The other only accepts the authenticated pending device.

Both discovery paths are disabled. No manual REST address injection is used.
"""
from cluster import *
from urllib.parse import urlencode, urlsplit,parse_qs
def single_invite():
    with ExitStack() as stack:
        base=pathlib.Path(stack.enter_context(tempfile.TemporaryDirectory(dir=work/'build')))
        a,b=[Node(base/n,stack) for n in ['Phone','Mac']]
        initial=b.state()
        code=initial.get('pairCode') or b.id
        try:b.act('acceptDevice',id=a.id)
        except ValueError as error:assert error.args[0]==400
        else:raise AssertionError('must reject a nonexistent invitation')
        a.act('addDevice',id=code,name='Mac')
        if not any(b.state().get('pending',{}).get(a.id) or time.sleep(.25) for _ in range(28)):
            raise AssertionError('No invitation appeared after the first device added the other.')
        assert not b.state()['connections'].get(a.id,{}).get('connected')
        assert len(b.state()['devices'])==1
        print('Invitation shown before trust, no folder or reverse add.')
        b.act('acceptDevice',id=a.id)
        until(lambda:a.state()['connections'][b.id]['connected'] and b.state()['connections'][a.id]['connected'],limit=18)
        time.sleep(1.5)
        assert a.state()['connections'][b.id]['connected']
        assert b.state()['connections'][a.id]['connected']
        assert not a.state()['folders'] and not b.state()['folders']
        assert a.state()['id']==a.id and b.state()['id']==b.id
        assert parse_qs(urlsplit(code).query)['addr']==[b.addr]
        a.act('addDevice',id=code,name='Duplicate')
        assert len(a.state()['devices'])==2
        print('PASS: connected with one initiation and one confirmation')
if __name__=='__main__':single_invite()
