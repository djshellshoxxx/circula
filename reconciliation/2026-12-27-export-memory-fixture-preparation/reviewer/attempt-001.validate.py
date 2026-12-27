"""Deny creation, network, native-library loading and signal delivery before review imports."""
import sys,os,signal
denied=[]
def refuse(*args,**kwargs):
    denied.append('direct_signal_or_process_action');raise RuntimeError('passive review forbids signal/process action')
def audit(event,args):
    if event.startswith(('subprocess.','socket.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','os.kill','signal.pthread_kill')) or event in ('ctypes.dlopen','ctypes.dlsym') or event=='import' and args[0] in ('runtime','qualify_macos','native_controls','formatter_fixture','macho_buildinfo'):
        denied.append(event);raise RuntimeError('forbidden passive action: '+event)
sys.addaudithook(audit)
for name in ('kill','killpg','system','fork','forkpty','posix_spawn','posix_spawnp'):
    if hasattr(os,name):setattr(os,name,refuse)
for name in ('pthread_kill','raise_signal','signal','alarm','setitimer'):
    if hasattr(signal,name):setattr(signal,name,refuse)
sys.dont_write_bytecode=True

# Independent, source-only preservation validator. No Go parser/runtime claim.
from pathlib import Path
import hashlib
import json
import re

ROOT = Path(__file__).resolve().parent
BASE = ROOT.parent
PIN = '92e00eb4d805d62d62c84956b86c43b3b71a4350'
TARGET = 'internal/api/export_memory_test.go'
PATHS = [TARGET, 'internal/service/export.go', 'internal/service/service.go',
         'internal/testutil/testutil.go', 'internal/service/fr095_bounds_test.go',
         'internal/api/fr095_export_bounds_test.go']
checks = []

def check(name, condition):
    if not condition:
        raise AssertionError(name)
    checks.append(name)

def sha(data):
    return hashlib.sha256(data).hexdigest()

def blob(data):
    return hashlib.sha1(b'blob ' + str(len(data)).encode('ascii') + b'\0' + data).hexdigest()

def preserve(source, destination):
    data = source.read_bytes()
    destination.parent.mkdir(parents=True, exist_ok=True)
    if destination.exists():
        check('snapshot already present: ' + str(destination.relative_to(ROOT)), destination.read_bytes() == data)
    else:
        destination.write_bytes(data)
    return data

def strict_apply(preimage, patch, expected_sha, reverse=False):
    if sha(preimage) != expected_sha:
        raise ValueError('wrong exact preimage')
    lines = patch.splitlines(keepends=True)
    if lines[:2] != [b'--- a/' + TARGET.encode() + b'\n', b'+++ b/' + TARGET.encode() + b'\n']:
        raise ValueError('unexpected file headers')
    original = preimage.splitlines(keepends=True)
    result, position, index, hunks = [], 0, 2, 0
    while index < len(lines):
        match = re.fullmatch(rb'@@ -(\d+),(\d+) \+(\d+),(\d+) @@\n', lines[index])
        if not match:
            raise ValueError('unsupported or invalid hunk header')
        old_start, old_count, new_start, new_count = map(int, match.groups())
        if reverse:
            old_start, old_count, new_start, new_count = new_start, new_count, old_start, old_count
        start = old_start - 1
        if start < position or start > len(original):
            raise ValueError('invalid source position')
        result.extend(original[position:start])
        if len(result) != new_start - 1:
            raise ValueError('invalid output position')
        position = start
        consumed, produced = 0, 0
        index += 1
        while index < len(lines) and not lines[index].startswith(b'@@ '):
            line = lines[index]
            if not line or line[:1] not in (b' ', b'+', b'-') or not line.endswith(b'\n'):
                raise ValueError('invalid hunk body')
            kind, content = line[:1], line[1:]
            if reverse:
                kind = {b'+': b'-', b'-': b'+', b' ': b' '}[kind]
            if kind in (b' ', b'-'):
                if position >= len(original) or original[position] != content:
                    raise ValueError('context/deletion mismatch')
                position += 1
                consumed += 1
            if kind in (b' ', b'+'):
                result.append(content)
                produced += 1
            index += 1
        if (consumed, produced) != (old_count, new_count):
            raise ValueError('hunk counts mismatch')
        hunks += 1
    if hunks != 1:
        raise ValueError('expected one hunk')
    return b''.join(result + original[position:])

def rejects(name, callback):
    try:
        callback()
    except ValueError as error:
        checks.append(name)
        return str(error)
    raise AssertionError('did not reject: ' + name)

def section(data, begin, end):
    start = data.index(begin)
    stop = data.index(end, start)
    return data[start:stop]

def require_all(name, data, tokens):
    check(name, all(token in data for token in tokens))

def run():
    sources = {}
    origins = {}
    for name in PATHS:
        sources[name] = preserve(BASE / 'inputs' / name, ROOT / 'inputs' / name)
        origin_bytes = preserve(BASE / 'inputs' / (name + '.origin.json'), ROOT / 'inputs' / (name + '.origin.json'))
        origin = json.loads(origin_bytes)
        check('origin path/ref and exact Git blob: ' + name,
              origin['path'] == name and origin['ref'] == PIN and origin['blob'] == blob(sources[name]))
        origins[name] = {'bytes': len(sources[name]), 'sha256': sha(sources[name]), 'git_blob': blob(sources[name])}
    patch = preserve(BASE / 'writer/fixture.patch', ROOT / 'inputs/fixture.patch')
    candidate = preserve(BASE / 'writer' / TARGET, ROOT / 'inputs/candidate' / TARGET)
    old = sources[TARGET]
    applied = strict_apply(old, patch, sha(old))
    check('strict forward patch equals writer candidate', applied == candidate)
    check('strict reverse patch recovers exact source', strict_apply(candidate, patch, sha(candidate), True) == old)
    rejection = {
        'wrong_preimage': rejects('reject changed preimage without fuzzy matching', lambda: strict_apply(old + b'\n', patch, sha(old))),
        'wrong_context': rejects('reject altered deletion even with correct preimage hash', lambda: strict_apply(old, patch.replace(b'-\tenv := testutil.NewEnvWith', b'-\tenv := testutil.BadEnvWith', 1), sha(old))),
        'wrong_count': rejects('reject incorrect hunk count', lambda: strict_apply(old, patch.replace(b'@@ -128,7 +128,12 @@', b'@@ -128,8 +128,12 @@', 1), sha(old))),
    }
    before = b'\tenv := testutil.NewEnvWith(t, func(s store.Store) store.Store { return &bigLedger{Store: s, n: rows} })\n'
    after = b'\t// This fixture measures heap growth under race instrumentation, not the\n\t// production export deadline. Keep a finite budget for its 150,000 rows;\n\t// FR-095 duration refusal is covered separately by the bounds tests.\n\tenv := testutil.NewEnvConfig(t, func(s store.Store) store.Store { return &bigLedger{Store: s, n: rows} }, func(cfg *service.Config) {\n\t\tcfg.ExportMaxDuration = 2 * time.Minute\n\t})\n'
    check('only the exact existing fixture setup and comment changed', old.count(before) == 1 and candidate.count(after) == 1 and old.replace(before, after, 1) == candidate)
    prefix, suffix = old.split(before)
    check('all bytes before setup preserved', candidate.split(after)[0] == prefix)
    check('all bytes after setup preserved (every assertion and export body)', candidate.split(after)[1] == suffix)
    assertion_lines = [line.decode() for line in old.splitlines() if re.search(rb'\b(?:wantStatus\(|t\.(?:Error|Fatal|Skip))', line)]
    check('all assertion/skip call lines preserved exactly', assertion_lines == [line.decode() for line in candidate.splitlines() if re.search(rb'\b(?:wantStatus\(|t\.(?:Error|Fatal|Skip))', line)])
    protected = {}
    for name, begin, end in [
        ('synthetic_rows', b'func (t bigTx) StreamTable(', b'// peakHeap runs fn'),
        ('sampler', b'func peakHeap(', b'// hashingWriter is'),
        ('digest_writer', b'type hashingWriter struct', b'// FR-095: the API'),
        ('export_download_buffered_assertions', b'\tadmin := env.Person', b'\nfunc mib('),
    ]:
        region = section(old, begin, end)
        check('protected region byte identical: ' + name, region == section(candidate, begin, end))
        protected[name] = sha(region)
    require_all('150000 rows, archive floor, digest, buffered control and structural bounds retained', candidate,
                [b'const rows = 150_000', b'ex.Bytes < 4<<20', b'hex.EncodeToString(dl.h.Sum(nil)) != *ex.SHA256',
                 b'sink := &service.MemSink{}', b'runtime.KeepAlive(sink)', b'buffered < uint64(held)/2',
                 b'create >= limit || download >= limit', b'case <-time.After(time.Millisecond):'])
    hook = sources['internal/testutil/testutil.go']
    require_all('existing fixture hook accepts service.Config modifier and applies before service.New', hook,
                [b'func NewEnvConfig(t *testing.T, wrap func(store.Store) store.Store, mod func(*service.Config)) *Env {',
                 b'return NewEnvConfig(t, wrap, nil)', b'if mod != nil {\n\t\tmod(&cfg)\n\t}\n\tsvc, err := service.New(s, cfg)'])
    require_all('production default remains 30 seconds with zero-only defaulting', sources['internal/service/export.go'],
                [b'DefaultExportMaxDuration = 30 * time.Second', b'if applyBounds && s.cfg.ExportMaxDuration > 0 {',
                 b'context.WithTimeout(ctx, s.cfg.ExportMaxDuration)'])
    require_all('service config zero defaulting intact', sources['internal/service/service.go'],
                [b'ExportMaxDuration time.Duration', b'if cfg.ExportMaxDuration == 0 {\n\t\tcfg.ExportMaxDuration = DefaultExportMaxDuration\n\t}'])
    require_all('service duration refusal coverage intact', sources['internal/service/fr095_bounds_test.go'],
                [b'func TestFR095ExportDurationLimitFailsHonestly(t *testing.T)', b'cfg.ExportMaxDuration = 10 * time.Millisecond',
                 b'errors.Is(err, service.ErrExportTimedOut)', b'!domain.IsRetryable(err)', b'sink.Bytes("manifest.json") != nil',
                 b'events[0].outcome != "duration_limit"', b'<-t.ctx.Done()'])
    require_all('API duration 503 cleanup and privacy coverage intact', sources['internal/api/fr095_export_bounds_test.go'],
                [b't.Run("duration_limit"', b'c.ExportMaxDuration = 10 * time.Millisecond', b'http.StatusServiceUnavailable, "unavailable"',
                 b'rec.Header().Get("Retry-After")', b'dirEntries(t, dir) != 0 || len(h.jobs.exps) != 0 || h.jobs.bytes != 0',
                 b'assertIdle(t, h.jobs)', b'`"outcome":"duration_limit"`', b'PII leaked into duration_limit log', b'<-t.ctx.Done()'])
    check('candidate remains test-only; duration is positive and finite; no added imports', candidate[:candidate.index(b'// bigLedger')] == old[:old.index(b'// bigLedger')] and after.count(b'cfg.') == 1)
    check('passive guard observed no forbidden actions', denied == [])
    result = {'status': 'FINISHED_SOURCE_ONLY_PRESERVATION_PASS', 'formal_review': False, 'baseline_main': PIN,
              'checks': checks, 'preimages': origins, 'patch_sha256': sha(patch), 'candidate_sha256': sha(candidate),
              'candidate_git_blob': blob(candidate), 'prefix_sha256': sha(prefix), 'suffix_sha256': sha(suffix),
              'protected_region_sha256': protected, 'assertion_call_lines': assertion_lines, 'rejection_results': rejection,
              'native_go_format_compile_runtime_executed': False, '120_seconds_measured_sufficient': False,
              'denied_actions': denied, 'scope': 'new reviewer directory only; no product adoption or integration authority'}
    result_path = ROOT / 'results' / 'attempt-001.json'
    result_path.parent.mkdir(exist_ok=True)
    if result_path.exists():
        raise RuntimeError('refusing to overwrite a previous validation attempt')
    result_path.write_text(json.dumps(result, indent=2) + '\n')
    print(json.dumps({'status': result['status'], 'check_count': len(checks), 'patch_sha256': sha(patch), 'candidate_sha256': sha(candidate)}, indent=2))

if __name__ == '__main__':
    run()
