import base64,importlib.util,json
from pathlib import Path
root=Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('cps_reference',root/'source/reference.py')
reference=importlib.util.module_from_spec(spec);spec.loader.exec_module(reference)
assert Path(reference.__file__).resolve()==root/'source/reference.py'
cases=json.loads((root/'cases.json').read_text());actual=json.loads((root/'raw/cross-node.stdout').read_text())
assert len(cases)==len(actual)
divergences=[]
for c,a in zip(cases,actual):
    assert c['id']==a['id'] and a['accepted']==c['accept']
    accepted=False
    try:value=reference.strict_json(base64.b64decode(c['raw'],validate=True));accepted=True
    except ValueError:pass
    assert accepted==c['python_accept'],c['id']
    if accepted and a['accepted']: assert type(value)==type(a['value']) and value==a['value'],c['id']
    if accepted!=a['accepted']: divergences.append(c['id'])
assert len(divergences)==3 and all(s.startswith('unsafe-') for s in divergences)
print(json.dumps(dict(cases=len(cases),matching_profiles=len(cases)-len(divergences),js_accepted=sum(x['accepted'] for x in actual),js_rejected=sum(not x['accepted'] for x in actual),declared_unsafe_divergences=divergences,reference_import_binding=True,seed=167715)))
