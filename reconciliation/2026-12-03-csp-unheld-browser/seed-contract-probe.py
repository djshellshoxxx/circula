"""Narrow real-HTTP fixture contract probe; no browser/CSP acceptance claim."""
import hashlib
from html.parser import HTMLParser
import http.cookiejar
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parent
BINARY = Path('/home/agent/circula-csp-browser-20261203/circula-app')
assert hashlib.sha256(BINARY.read_bytes()).hexdigest() == '239050abf03b9093e7d2ced7b1e632b61935d9928837e6062e02dd3350fbc2a5'
events = []
class Forms(HTMLParser):
    def __init__(self):
        super().__init__(); self.forms = []; self.current = None; self.button = None
    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag == 'form':
            self.current = {'action': a.get('action', ''), 'values': {}, 'buttons': []}
            self.forms.append(self.current)
        elif self.current is not None and tag == 'input' and a.get('type') == 'hidden' and a.get('name'):
            self.current['values'][a['name']] = a.get('value', '')
        elif self.current is not None and tag == 'button': self.button = ''
    def handle_data(self, data):
        if self.button is not None: self.button += data
    def handle_endtag(self, tag):
        if tag == 'button' and self.current is not None and self.button is not None:
            self.current['buttons'].append(' '.join(self.button.split())); self.button = None
        elif tag == 'form': self.current = None

class Redirects(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        events.append({'kind': 'redirect', 'path': urllib.parse.urlsplit(req.full_url).path, 'status': code,
                       'next_path': urllib.parse.urlsplit(newurl).path})
        return super().redirect_request(req, fp, code, msg, headers, newurl)

def client():
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), Redirects())

def request(c, route, values=None):
    req = urllib.request.Request(base + route, data=None if values is None else urllib.parse.urlencode(values).encode())
    with c.open(req, timeout=10) as r:
        body = r.read().decode(); end = urllib.parse.urlsplit(r.url).path
        events.append({'kind': 'response', 'requested_path': route, 'method': req.get_method(), 'final_path': end, 'status': r.status})
        assert r.status == 200
        return end, body

def post_form(c, route, action, button, values):
    _, body = request(c, route); p = Forms(); p.feed(body)
    f, = [f for f in p.forms if f['action'] == action]
    assert button in f['buttons'], (action, f['buttons'])
    data = dict(f['values']); data.update(values)
    events.append({'kind': 'form-contract', 'action': action, 'button': button, 'hidden_names': sorted(f['values'])})
    return request(c, action, data)

record = {'purpose': 'Validate only the new minimal QA seed contract after two fixture failures; not browser/CSP/13-case acceptance',
          'source': '15733e653554c9d189a1055d4699c44a05ab1b01',
          'prepared_tree': '0377c533f1db4accae936554ff439d76a0f77edb', 'accepted': False, 'events': events}
with tempfile.TemporaryDirectory(prefix='circula-csp-seed-probe-', dir=str(BINARY.parent)) as tmp:
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0)); port = sock.getsockname()[1]
    base = f'http://127.0.0.1:{port}'
    env = {'PATH': os.environ['PATH'], 'CIRCULA_LISTEN': f'127.0.0.1:{port}', 'CIRCULA_PUBLIC_BASE_URL': base,
           'CIRCULA_DATABASE': str(Path(tmp)/'circula.db'), 'CIRCULA_BACKUP_DIR': str(Path(tmp)/'backups'),
           'CIRCULA_BACKUP_INTERVAL': '0', 'CIRCULA_MIGRATE_MODE': 'auto', 'CIRCULA_COOKIE_SECURE': 'false',
           'CIRCULA_SETUP_SECRET': 'e2e-setup-secret-0123456789abcdef', 'CIRCULA_LOG_FORMAT': 'text'}
    with (Path(tmp)/'private-server.log').open('wb') as log:
        child = subprocess.Popen([str(BINARY), 'serve'], env=env, stdout=log, stderr=subprocess.STDOUT)
        try:
            ready = client()
            for _ in range(100):
                assert child.poll() is None, 'app exited before readiness'
                try:
                    with ready.open(base+'/healthz', timeout=1) as r:
                        if r.status == 200: break
                except OSError: time.sleep(.05)
            else: raise AssertionError('app readiness failed')
            admin, alice, anonymous = client(), client(), client()
            for c, login in ((admin, 'admin@example.org'), (alice, 'alice@example.org')):
                post_form(c, '/register', '/register', 'Create account', {'login': login, 'password': 'correct horse battery staple', 'password2': 'correct horse battery staple'})
                post_form(c, '/login', '/login', 'Sign in', {'login': login, 'password': 'correct horse battery staple'})
            end, _ = post_form(admin, '/setup', '/setup', 'Create network', {'setup_secret': env['CIRCULA_SETUP_SECRET'],
                'name': 'Bounded CSP QA', 'slug': 'demo', 'display_name': 'Dana Admin', 'currency_name': 'credit',
                'decimals': '2', 'default_credit_limit': '100.00', 'signup_grant': '0.00', 'join_mode': 'open'})
            assert end == '/n/demo/'
            end, _ = post_form(alice, '/n/demo/join', '/n/demo/join', 'Join', {'display_name': 'Alice Member'})
            assert end == '/n/demo/'
            checks = [(anonymous, '/login'), (anonymous, '/register'), (alice, '/account/password'),
                      (alice, '/account/sessions'), (alice, '/account/time-zone'), (alice, '/n/demo/'), (admin, '/n/demo/')]
            for c, route in checks:
                end, _ = request(c, route); assert end == route
            assert not any('/admin/' in e.get('path', e.get('requested_path', '')) for e in events)
            record['page_role_entries_200'] = len(checks); record['accepted'] = True
        except Exception as e:
            record['failure'] = str(e); raise
        finally:
            child.terminate()
            try: child.wait(timeout=10)
            except subprocess.TimeoutExpired: child.kill(); child.wait(timeout=5)
            record['server_exit'] = child.returncode
            (ROOT/'seed-contract-probe.json').write_text(json.dumps(record, indent=2)+'\n')
print(json.dumps({'accepted': record['accepted'], 'page_role_entries_200': record.get('page_role_entries_200'), 'server_exit': record['server_exit']}))
