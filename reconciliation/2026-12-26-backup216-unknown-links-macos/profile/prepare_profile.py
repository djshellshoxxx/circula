"""Create isolated macOS draft from frozen templates; Python standard library only."""
import ast
import hashlib
import json
from pathlib import Path
import shutil
import sys

ROOT = Path(__file__).resolve().parent
BASE = ROOT.parents[1]
LINUX = BASE / 'circula-backup216-unknown-links-linux-20261226/profile'
MAC = BASE / 'circula-backup216-singlelink-repair-20261226/macos-profile'

def segment(text, name):
    node = next(n for n in ast.parse(text).body if isinstance(n, (ast.FunctionDef, ast.ClassDef)) and n.name == name)
    return ''.join(text.splitlines(keepends=True)[node.lineno-1:node.end_lineno])

def replace_definition(text, name, replacement):
    return text.replace(segment(text, name), replacement)

def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

assert sys.version_info[:3] == (3, 12, 16)
assert not (ROOT / 'request.json').exists(), 'draft already created; never overwrite'
spec = json.loads((LINUX / 'candidate.json').read_text())
for name in spec['payloads']:
    shutil.copyfile(LINUX / name, ROOT / name)
shutil.copytree(LINUX / 'preimages', ROOT / 'preimages')
for name in ['native_controls.py', 'test_native_controls.py', 'test_candidate_inventory.py', 'prior-linux-v1-23.stdout.raw']:
    shutil.copyfile(LINUX / name, ROOT / name)
controller = (LINUX / 'qualify.py').read_text()
oldmac = (MAC / 'qualify.py').read_text()
controller = replace_definition(controller, 'parse_meminfo', segment(oldmac, 'parse_vm_stat'))
controller = replace_definition(controller, 'sample_capacity', segment(oldmac, 'sample_capacity'))
replacements = {
    'native Linux amd64': 'native macOS Intel', 'native Linux': 'native macOS',
    'native_linux': 'native_macos', 'NATIVE_LINUX': 'NATIVE_MACOS',
    'circula_linux': 'circula_macos', 'linux/amd64': 'darwin/amd64',
    'linux_amd64': 'darwin_amd64', "== 'linux'": "== 'darwin'",
    'unknown-links-linux': 'unknown-links-macos', 'repair Linux 20261226': 'repair macOS 20261226',
    'Linux MemAvailable kernel estimate': 'free+inactive page-count heuristic',
    'meminfo observed': 'vm_stat observed',
    'Capacity observations read bounded /proc/meminfo bytes and output disk availability; no observation subprocess is launched.':
        'The bounded native vm_stat capacity query is an explicitly separate observation subprocess.',
    'Import-safe request/input admission; only bounded /proc/meminfo and disk observations occur here.':
        'Import-safe request/input admission; only bounded vm_stat is executed here.',
    "'system': platform.system()": "'mac_ver': platform.mac_ver()",
}
for before, after in replacements.items():
    controller = controller.replace(before, after)
controller = controller.replace("'host_platform': platform.platform(), 'mac_ver': platform.mac_ver(),", "'host_uname': dict(zip(('sysname', 'nodename', 'release', 'version', 'machine'), os.uname())),")
(ROOT / 'qualify.py').write_text(controller)
workflow = (MAC / 'workflow.yml').read_text()
for before, after in {
    'confirmed link caller qualification': 'unknown link repair qualification',
    'backup216-singlelink-macos-native': 'backup216-unknown-links-macos',
    'reconciliation/2026-12-26-backup216-singlelink-repair/macos-profile':
        'reconciliation/2026-12-26-backup216-unknown-links-macos/profile',
    'Qualify isolated PR216 confirmed link callers macOS 20261226':
        'Qualify isolated PR216 unknown-link repair macOS 20261226',
}.items():
    workflow = workflow.replace(before, after)
(ROOT / 'workflow.yml').write_text(workflow)
spec.update(bounds='Exact unchanged801b unknown-platform source repair; native macOS Intel normal+race selected qualification pending. Unknown fallback and Windows files excluded; no actual unknownOS/Windows/Linux/fullsuite qualification.',
    additive_baseline_candidate_tree='5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de', additive_baseline_tracked_paths=2711)
(ROOT / 'candidate.json').write_text(json.dumps(spec, indent=2)+'\n')
request = json.loads((LINUX / 'prepared-request.json').read_text())
request.update(status='PREPARED_NOT_OPEN', launch_authorized=False,
    prefix='reconciliation/2026-12-26-backup216-unknown-links-macos/profile',
    workflow_path='.github/workflows/circula-backup216-unknown-links-macos.yml',
    launch_message='Qualify isolated PR216 unknown-link repair macOS 20261226',
    actual_go_required='go1.26.12 darwin/amd64',
    test_scope=request['test_scope'].replace('Linux amd64', 'macOS Intel'),
    blockers=['Prepared source-bound macOS profile; independent prelaunch review and root OPEN authorization required. Native builds serialized. No native execution authorized. Unknown fallback, Windows, Linux and full suite excluded.'])
for name, key in [('qualify.py', 'controller_sha256'), ('workflow.yml', 'workflow_sha256'), ('native_controls.py', 'native_controls_sha256'), ('candidate.json', 'candidate_sha256')]:
    request[key] = sha(ROOT / name)
for name in ['request.json', 'prepared-request.json']:
    (ROOT / name).write_text(json.dumps(request, indent=2)+'\n')
# Current scope tests plus precisely the prior Mac capacity cases.
test = (LINUX / 'test_controller.py').read_text()
oldtest = (MAC / 'test_controller.py').read_text()
start = test.index('    def test_memavailable_estimate_and_bounded_read')
end = test.index('    def test_low_capacity_child_abort_precedes_popen')
oldstart = oldtest.index('    def test_memory_estimate_excludes_purgeable')
oldend = oldtest.index('    def test_exact_oracle_positive')
test = test[:start] + oldtest[oldstart:oldend] + test[end:]
test = test.replace("MEM = b'MemTotal:       8000000 kB\\nMemAvailable:   4000000 kB\\nMemFree: 100 kB\\n'", next(l for l in oldtest.splitlines() if l.startswith('VM = ')))
test = test.replace('native Linux', 'native macOS').replace('linux_controller', 'macos_controller')
test = test.replace("'platform', 'darwin'", "'platform', 'WRONG_PLATFORM'").replace("'platform', 'linux'", "'platform', 'darwin'").replace("'platform', 'WRONG_PLATFORM'", "'platform', 'linux'")
test = test.replace("'platform', 'linux'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m.subprocess, 'run', side_effect=subprocess.TimeoutExpired", "'platform', 'darwin'), mock.patch.object(m.platform, 'machine', return_value='x86_64'), mock.patch.object(m.subprocess, 'run', side_effect=subprocess.TimeoutExpired")
(ROOT / 'test_controller.py').write_text(test)
binding = (LINUX / 'test_profile_bindings.py').read_text().replace('Linux', 'macOS').replace("'platform', 'linux'", "'platform', 'darwin'").replace('linux/amd64', 'darwin/amd64')
binding = binding.replace('ROOT\n', 'ROOT, VM\n')
binding += '\n\n' + segment((MAC / 'test_profile_bindings.py').read_text(), 'MacCapacityControls') + '\n'
binding = binding.replace('import json\n', 'import json\nimport subprocess\n')
(ROOT / 'test_profile_bindings.py').write_text(binding)
(ROOT / 'preparation-environment.json').write_text(json.dumps({'python':sys.version,'requirements':'Python3.12.16 standard library only; Git2.56.1 only for separate private synthetic fixture. No libraries to install.','Go_native_SDK_browser_probes':False},indent=2)+'\n')
print('Prepared isolated macOS draft; Python3.12.16 stdlib environment ready.')
