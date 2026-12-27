from pathlib import Path
import json,hashlib
r=Path(__file__).parent/'profile';p=r/'qualify.py';s=p.read_text();block="""    PHASE = 'native_test_compilation'
    run('go', 'test', '-c', '-o', str(OUT / 'cache/qualified.test'), './cmd/circula')
    source_binding(request, True)
    require(source_manifest() == candidate, 'test compilation changed candidate source')
    input_sdk_binding()
""";assert s.count(block)==1;s=s.replace(block,"    PHASE = 'native_test_compilation'\n    compile_candidate(request, candidate)\n")
old="""    require(sum(record['command'][:2] == ('go', 'test') and '-json' in record['command'] and '-c' not in record['command'] for record in RECEIPTS) == 2 and
            sum(record['command'][:2] == ('go', 'test') and '-c' in record['command'] and '-json' not in record['command'] for record in RECEIPTS) == 1,
            'exactly two selected native normal/race commands required')
""";assert s.count(old)==1;s=s.replace(old,"    validate_test_command_accounting()\n")
helper="""def compile_candidate(request, candidate):
    run('go', 'test', '-c', '-o', str(OUT / 'cache/qualified.test'), './cmd/circula')
    source_binding(request, True)
    require(source_manifest() == candidate, 'test compilation changed candidate source')
    input_sdk_binding()


def validate_test_command_accounting():
    commands = [record['command'] for record in RECEIPTS if record['command'][:2] == ('go', 'test')]
    require(len(commands) == 3 and
            sum('-json' in command and '-c' not in command for command in commands) == 2 and
            sum('-c' in command and '-json' not in command for command in commands) == 1,
            'exactly one native test compilation and two selected normal/race commands required')


"""
s=s.replace('def main():\n',helper+'def main():\n');p.write_text(s)
for n in ['request.json','prepared-request.json']:
 p=r/n;x=json.loads(p.read_text());x['controller_sha256']=hashlib.sha256(s.encode()).hexdigest();p.write_text(json.dumps(x,indent=2)+'\n')
p=r/'test_profile_bindings.py';s=p.read_text();needle="    def test_original_positive_root_is_required_and_skip_fail_remain_fatal(self):"
new="""    def test_explicit_compile_failure_stops_before_postcompile_binding(self):
        source = Path('/synthetic/source')
        output = Path('/synthetic/evidence')
        with mock.patch.object(m, 'OUT', output), mock.patch.object(m, 'run', side_effect=RuntimeError('compile failed')) as run, \\
                mock.patch.object(m, 'source_binding') as binding, mock.patch.object(m, 'source_manifest') as manifest, \\
                mock.patch.object(m, 'input_sdk_binding') as inputs:
            with self.assertRaisesRegex(RuntimeError, 'compile failed'):
                m.compile_candidate({}, {})
            run.assert_called_once_with('go', 'test', '-c', '-o', str(output / 'cache/qualified.test'), './cmd/circula')
            binding.assert_not_called(); manifest.assert_not_called(); inputs.assert_not_called()

    def test_explicit_compile_positive_requires_unchanged_source_and_sdk(self):
        with mock.patch.object(m, 'OUT', Path('/synthetic/evidence')), mock.patch.object(m, 'run') as run, \\
                mock.patch.object(m, 'source_binding') as binding, mock.patch.object(m, 'source_manifest', return_value={'file': 'pin'}), \\
                mock.patch.object(m, 'input_sdk_binding') as inputs:
            m.compile_candidate({}, {'file': 'pin'})
            self.assertEqual(run.call_count, 1); binding.assert_called_once_with({}, True); inputs.assert_called_once()
            with self.assertRaisesRegex(RuntimeError, 'compilation changed'):
                m.compile_candidate({}, {'file': 'other'})

    def test_compile_and_selected_command_accounting_is_exact(self):
        compile_command = ('go', 'test', '-c', '-o', '/private/qualified.test', './cmd/circula')
        normal = ('go', 'test', '-json', './cmd/circula')
        race = ('go', 'test', '-race', '-json', './cmd/circula')
        positive = [compile_command, normal, race]
        with mock.patch.object(m, 'RECEIPTS', [{'command': c} for c in positive]):
            m.validate_test_command_accounting()
        for commands in [positive[1:], positive[:2], positive + [compile_command], positive + [('go', 'test', './cmd/circula')],
                         [compile_command + ('-json',), normal, race]]:
            with self.subTest(commands=commands), mock.patch.object(m, 'RECEIPTS', [{'command': c} for c in commands]), self.assertRaises(RuntimeError):
                m.validate_test_command_accounting()

"""
assert s.count(needle)==1;p.write_text(s.replace(needle,new+needle))
