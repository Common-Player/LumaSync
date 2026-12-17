"""Real relay-only pairing and sync. Nothing registers with a public relay pool.

Use Go >=1.26.2 in an unpacked Syncthing v2.2.0 source archive to prepare:
  GOPROXY=off GOTOOLCHAIN=local go build -mod=vendor -o /path/to/strelaysrv ./cmd/strelaysrv
Run with BRIDGE=/path/to/bridge STRELAYSRV=/path/to/strelaysrv python3 -B relay.py
Add --settled to test outside the engine's first-minute aggressive redial window.
For comparisons only, STRELAYSRV_GOMAXPROCS=1 limits server parallelism.
"""
import argparse
from contextlib import contextmanager, ExitStack
import os
from pathlib import Path
import re
import secrets
import socket
import subprocess
import tempfile
import time
from urllib.parse import parse_qs, urlsplit
from xml.etree import ElementTree as ET

from cluster import Node, request, until, work

BUILD = work / 'build' / 'relay03'
SERVER = Path(os.environ.get('STRELAYSRV', BUILD / 'strelaysrv')).resolve()


@contextmanager
def private_relay(folder):
    folder.mkdir()
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        endpoint = '127.0.0.1:' + str(sock.getsockname()[1])
    log = folder / 'server.log'
    cmd = [SERVER, '-debug', '-protocol=tcp4', '-listen=' + endpoint, '-keys=.',
           '-pools=', '-nat=false', '-status-srv=']
    env = dict(HOME=str(folder), TMPDIR=str(folder), PATH=os.defpath)
    if os.environ.get('STRELAYSRV_GOMAXPROCS'):
        env['GOMAXPROCS'] = os.environ['STRELAYSRV_GOMAXPROCS']
    with log.open('wb') as output:
        proc = subprocess.Popen(cmd, cwd=folder, env=env, stdout=output, stderr=output)
        try:
            def ready():
                if proc.poll() is not None:
                    raise RuntimeError('Local strelaysrv exited before startup')
                return re.search(r'URI: (relay://\S+)', log.read_text())

            url = urlsplit(until(ready, 10)[1])
            assert url.netloc == endpoint
            # Only the receiver starts here. The sender has to learn the route
            # from the real invitation, without any test configuration changes.
            yield 'relay://' + endpoint + '/?id=' + parse_qs(url.query)['id'][0]
        except Exception:
            print('Local relay log:', *log.read_text().splitlines()[-20:], sep='\n')
            raise
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()


def isolated(node, learned_relay=None):
    config = ET.parse(node.path / 'config/config.xml')
    options = config.find('options')
    for flag in ('localAnnounceEnabled', 'globalAnnounceEnabled', 'natEnabled',
                 'crashReportingEnabled'):
        assert options.findtext(flag) == 'false', flag
    assert options.findtext('relaysEnabled') == 'true'
    listeners = {a.text for a in options.findall('listenAddress')}
    expected = {node.addr}
    if learned_relay:
        expected.add(learned_relay)
    assert listeners == expected, listeners
    for addr in config.findall('device/address'):
        if addr.text != 'dynamic':
            assert urlsplit(addr.text).hostname == '127.0.0.1'


def connected(sender, receiver, endpoint):
    types = set()
    for node, other in ((sender, receiver), (receiver, sender)):
        conn = node.state()['connections'].get(other.id, {})
        if not conn.get('connected'):
            return False
        assert conn['type'] in ('relay-client', 'relay-server') and conn['address'] == endpoint, conn
        assert not conn.get('secondary'), 'Unexpected direct connection'
        types.add(conn['type'])
    return types == {'relay-client', 'relay-server'}


def transferred(path, expected):
    return path.is_file() and path.read_bytes() == expected


def inspect(node, endpoint):
    """Observe the isolated engine's status without ever changing a peer."""
    return request(node.rest + endpoint, **{'X-API-Key': node.key})


def relay_ready(node, relay):
    services = inspect(node, 'system/status')['connectionServiceStatus']
    status = services.get(relay) or {}
    return not status.get('error') and status.get('wanAddresses') == [relay]


def wait_connected(sender, receiver, endpoint):
    try:
        # Allow one normal retry if the initial relay session failed.
        until(lambda: connected(sender, receiver, endpoint), 85)
    except TimeoutError:
        for node, other in ((sender, receiver), (receiver, sender)):
            conn = node.state()['connections'].get(other.id, {})
            status = inspect(node, 'system/status')
            print(node.path.name, 'connected:', conn.get('connected'), 'type:', conn.get('type'),
                  'address:', conn.get('address'), 'last dial:', status['lastDialStatus'], flush=True)
        raise


def wait_pending(sender, receiver):
    started = time.monotonic()
    try:
        # Unlike a direct route, relay redials are measured in minutes. Leave
        # time for one automatic retry after a lost initial invitation.
        until(lambda: sender.id in (receiver.state()['pending'] or {}), 85)
    except TimeoutError:
        print('Sender dial results:', inspect(sender, 'system/status')['lastDialStatus'])
        print('Receiver listener:', inspect(receiver, 'system/status')['connectionServiceStatus'])
        raise
    print(f'Invitation delivered in {time.monotonic()-started:.1f} s.', flush=True)


def relay_test(settled=False):
    BUILD.mkdir(exist_ok=True, parents=True)
    with ExitStack() as stack:
        base = Path(stack.enter_context(tempfile.TemporaryDirectory(dir=BUILD)))
        relay = stack.enter_context(private_relay(base / 'server'))
        endpoint = urlsplit(relay).netloc
        receiver = Node(base / 'Receiver', stack, allow_relay=True, relay_listener=relay)
        sender = Node(base / 'Sender', stack, allow_relay=True)
        for node in (receiver, sender):
            isolated(node)
            assert len(node.state()['devices']) == 1
        print('Two isolated nodes. Receiver has no direct listener.', flush=True)
        if settled:
            time.sleep(75)

        def invitation():
            state = receiver.state()
            if state.get('pairRoutes', {}).get('relay', 0) > 0:
                return state['pairCode']

        until(lambda: relay_ready(receiver, relay), 12)
        print('Verified listener status and relay ID at', endpoint, flush=True)
        code = until(invitation, 20)
        fields = parse_qs(urlsplit(code).query)
        assert fields['id'] == [receiver.id] and fields['addr'] == [relay]
        sender.act('addDevice', id=code, name='Receiver')
        wait_pending(sender, receiver)
        remote = inspect(receiver, 'cluster/pending/devices')[sender.id]['address']
        print('Observed pending address:', remote, flush=True)
        assert remote == endpoint
        print('Pending via the unmodified code. Waiting 13 s before confirmation.', flush=True)
        time.sleep(13)
        before = receiver.state()
        assert sender.id in before['pending'] and len(before['devices']) == 1
        assert not before['connections'].get(sender.id, {}).get('connected')
        assert relay_ready(sender, relay), 'Sender did not join the verified relay for a callback'
        started = time.monotonic()
        receiver.act('acceptDevice', id=sender.id)
        wait_connected(sender, receiver, endpoint)
        print(f'Confirmed once, connected through the relay in {time.monotonic()-started:.1f} s.', flush=True)
        assert not receiver.state()['pending'] and not sender.state()['folders']

        payload = secrets.token_bytes(350_123)
        name = '照片 01.bin'
        (sender.folder / name).write_bytes(payload)
        fid = sender.act('addFolder', name='照片', path=str(sender.folder), peers=[receiver.id])['id']
        until(lambda: fid in (receiver.state()['offers'] or {}))
        receiver.act('accept', id=fid, name='照片', path=str(receiver.folder), **{'from': sender.id})
        until(lambda: transferred(receiver.folder / name, payload))
        assert connected(sender, receiver, endpoint)
        print('First transfer verified byte for byte. Restarting both clients.', flush=True)

        ids = sender.id, receiver.id
        sender.close()
        receiver.close()
        isolated(receiver)
        isolated(sender, learned_relay=relay)
        receiver.start()
        until(invitation, 20)
        sender.start()
        assert (sender.id, receiver.id) == ids
        wait_connected(sender, receiver, endpoint)
        reply = secrets.token_bytes(192_311)
        name = '重启后.bin'
        (receiver.folder / name).write_bytes(reply)
        receiver.act('scan', id=fid)
        until(lambda: transferred(sender.folder / name, reply))
        assert connected(sender, receiver, endpoint)
        print('PASS. Reconnected without re-pairing and verified the reverse transfer.', flush=True)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--settled', action='store_true')
    relay_test(parser.parse_args().settled)
