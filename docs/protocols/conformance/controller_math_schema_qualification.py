"""Offline structural and semantic preflight of the recovered CPS-006 math model."""
import copy
import unittest
from pathlib import Path
from jsonschema import Draft202012Validator
from reference import strict_json, integer

ROOT = Path(__file__).resolve().parents[1]


def load(name):
    return strict_json((ROOT / name).read_bytes())


def validator(name):
    schema = load(name)
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def preflight(model, schema):
    schema.validate(model)
    for stage in model['stages']:
        names = set(stage['inputs'])
        for definition in stage['definitions']:
            count = 0
            def visit(node, depth=0):
                nonlocal count
                count += 1
                if depth > 16 or count > 128:
                    raise ValueError('expression bound')
                if node['op'] == 'var':
                    if node['name'] not in names:
                        raise ValueError('unknown or forward reference')
                elif node['op'] == 'const':
                    integer(node['value'])
                else:
                    for child in node['args']:
                        visit(child, depth + 1)
            visit(definition['expression'])
            if definition['name'] in names:
                raise ValueError('duplicate definition')
            names.add(definition['name'])


class ControllerMathSchema(unittest.TestCase):
    def setUp(self):
        self.model = load('controller-math.json')
        self.schema = validator('controller-math.schema.json')

    def test_published_model(self):
        preflight(self.model, self.schema)

    def test_structure(self):
        for path, value in [
            (('protocol',), 'CPS-007'),
            (('baseline',), 'a'*40+'\n'),
            (('source_blobs','controller'), 'f'*39),
            (('source_blobs','arith'), 'f'*40+'\n'),
            (('stages',), []),
            (('stages',0,'name'), 'smooth'),
            (('stages',0,'inputs'), ['direction','target','target']),
            (('stages',0,'definitions'), []),
            (('stages',0,'definitions',0,'name'), 'target'),
            (('stages',0,'definitions',0,'expression'), {'op':'floor_div','args':[]}),
            (('stages',0,'definitions',0,'expression'), {'op':'add','args':[]}),
            (('stages',0,'definitions',0,'expression'), {'op':'var','name':'direction\n'}),
            (('stages',0,'definitions',0,'expression'), {'op':'const','value':'-0'}),
            (('stages',0,'definitions',0,'expression'), {'op':'const','value':'01'}),
            (('stages',0,'definitions',0,'expression'), {'op':'const','value':1}),
            (('stages',0,'definitions',0,'expression'), {'op':'const','value':'1\n'}),
            (('stages',0,'definitions',0,'expression'), {'op':'var','name':'direction','extra':True}),
        ]:
            with self.subTest(path=path,value=value):
                model = copy.deepcopy(self.model)
                target = model
                for key in path[:-1]:
                    target = target[key]
                target[path[-1]] = value
                self.assertFalse(self.schema.is_valid(model))

    def test_semantics(self):
        deep = {'op':'var','name':'direction'}
        for _ in range(17):
            deep = {'op':'add','args':[deep,{'op':'const','value':'0'}]}
        def tree(n):
            if n == 0:
                return {'op':'const','value':'0'}
            return {'op':'add','args':[tree(n-1),tree(n-1)]}
        for expr in [{'op':'var','name':'error'}, {'op':'var','name':'unknown'},
                     {'op':'const','value':'9223372036854775808'},
                     {'op':'const','value':'-9223372036854775809'}, deep, tree(7)]:
            with self.subTest(op=expr['op']):
                model = copy.deepcopy(self.model)
                model['stages'][0]['definitions'][0]['expression'] = expr
                self.schema.validate(model)
                with self.assertRaises(ValueError):
                    preflight(model,self.schema)

    def test_strict_wire(self):
        for raw in [b'{"x":1,"x":2}',b'\xff',b'"\\ud800"',b'{"x":NaN}',b'{"x":1.0}',b'{} {}']:
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                strict_json(raw)

    def test_registry(self):
        reg = load('machine-readable-coverage.json')
        schema = validator('machine-readable-coverage.schema.json')
        schema.validate(reg)
        self.assertEqual(sorted(v['id'] for v in reg['volumes']),[f'CPS-{i:03d}' for i in range(20)])
        entry = next(v for v in reg['volumes'] if v['id']=='CPS-006')
        self.assertEqual(entry['status'],'partial-machine-model')
        for name in ('controller-math.json','controller-math.schema.json'):
            self.assertIn(name,entry['available'])
        self.assertTrue({'CPS-003', 'CPS-006', 'CPS-007'} <= {v['id'] for v in reg['volumes'] if v['status'] == 'partial-machine-model'})
        self.assertGreaterEqual(sum(v['status']=='partial-machine-model' for v in reg['volumes']),3)
        for value in ('../private.json','unknown.json'):
            bad = copy.deepcopy(reg)
            bad['volumes'][6]['available'].append(value)
            self.assertFalse(schema.is_valid(bad))


if __name__ == '__main__':
    unittest.main()
