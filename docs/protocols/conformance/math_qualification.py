"""Explicit offline model/schema qualification; no reward activation."""
import copy
import random
import unittest
from fractions import Fraction
from pathlib import Path

from jsonschema import Draft202012Validator
from exact_math import evaluate, validate_model
from reference import strict_json, reward

ROOT = Path(__file__).resolve().parents[1]
MAX = 2**63-1


def load(name):
    return strict_json((ROOT / name).read_bytes())


def validator(name):
    schema = load(name)
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def projection(result):
    return {k:v for k,v in result.items() if k != 'binding'}


class ExactMath(unittest.TestCase):
    def setUp(self):
        self.model = load('reward-math.json')
        self.mv = validator('exact-math.schema.json')
        self.mv.validate(self.model)
        validate_model(self.model)

    def test_published_vectors(self):
        count = 0
        for name in ('reward-vectors.json', 'reward-boundary-vectors.json'):
            for v in load(name)['vectors']:
                with self.subTest(id=v['id']):
                    self.assertEqual(evaluate(self.model, {k:int(x) for k,x in v['input'].items()}), projection(v['expected']))
                    self.assertEqual(reward(v['input']), v['expected'])
                count += 1
        self.assertEqual(count, 11)

    def test_generated_fraction_oracle(self):
        rng = random.Random(167701)
        for n in range(3000):
            base = rng.choice([0,1,MAX,MAX//125,rng.randrange(MAX+1),-1])
            w,p,q = (rng.choice([0,1,9999,10000,50000,50001,rng.randrange(50001)]) for _ in range(3))
            caps = [rng.choice([-MAX-1,-1,0,MAX,rng.randrange(MAX+1)]) for _ in range(3)]
            inp = dict(zip(('base','weight_bp','privacy_bp','quality_bp','member_remaining','category_remaining','budget_remaining'), [base,w,p,q,*caps]))
            if base < 0 or max(w,p,q)>50000:
                expected = {'error':'input'}
            else:
                u = int(Fraction(base*w*p*q, 10000**3))
                expected = {'error':'overflow'} if u>MAX else {'uncapped':str(u),'amount':str(min(u,*(max(0,c) for c in caps)))}
            self.assertEqual(evaluate(self.model, inp), expected, n)

    def test_input_order(self):
        v = load('reward-vectors.json')['vectors'][0]
        self.model['inputs'] = dict(reversed(list(self.model['inputs'].items())))
        self.assertEqual(evaluate(self.model, {k:int(x) for k,x in v['input'].items()}), projection(v['expected']))

    def test_schema_rejections(self):
        for node in ({'op':'eval','value':'1'}, {'op':'const','value':'01'}, {'op':'const','value':1}, {'op':'var','name':'base\n'}, {'op':'mul','args':[]}, {'op':'const','value':'1','extra':0}):
            with self.subTest(node=node):
                m = copy.deepcopy(self.model)
                m['definitions'][0]['expression'] = node
                self.assertFalse(self.mv.is_valid(m))

    def test_semantic_rejections(self):
        for change in ('forward','cycle','duplicate','inverted','deep','wide'):
            with self.subTest(change=change):
                m = copy.deepcopy(self.model)
                d = m['definitions'][0]
                if change in ('forward','cycle'):
                    d['expression'] = {'op':'var','name':'amount' if change=='forward' else 'uncapped'}
                elif change=='duplicate':
                    d['name'] = 'base'
                elif change=='inverted':
                    d['range'] = ['1','0']
                else:
                    def branch(depth):
                        if depth == 0:
                            return {'op':'const','value':'1'}
                        return {'op':'mul','args':[branch(depth-1),branch(depth-1) if change=='wide' else {'op':'const','value':'1'}]}
                    d['expression'] = branch(17 if change=='deep' else 7)
                with self.assertRaises(ValueError):
                    validate_model(m)

    def test_mutated_models(self):
        vectors = load('reward-vectors.json')['vectors']
        for label, alter in (
            ('wrong divisor', lambda m: m['definitions'][0]['expression']['args'][1].update(value='100000000000')),
            ('omitted budget', lambda m: m['definitions'][1].update(expression=m['definitions'][1]['expression']['args'][0])),
            ('wrong overflow bound', lambda m: m['definitions'][0]['range'].__setitem__(1,str(MAX*125))),
        ):
            with self.subTest(label=label):
                m = copy.deepcopy(self.model)
                alter(m)
                self.mv.validate(m)
                self.assertTrue(any(evaluate(m,{k:int(x) for k,x in v['input'].items()}) != projection(v['expected']) for v in vectors))

    def test_arithmetic_fail_closed(self):
        for expr in ({'op':'floor_div','args':[{'op':'const','value':'1'},{'op':'const','value':'0'}]}, {'op':'floor_div','args':[{'op':'const','value':'-1'},{'op':'const','value':'2'}]}, {'op':'mul','args':[{'op':'const','value':'9'*39},{'op':'const','value':'9'*39}]}):
            with self.subTest(expr=expr):
                m = copy.deepcopy(self.model)
                m['definitions'][0]['expression'] = expr
                with self.assertRaises(ValueError):
                    evaluate(m, {k:0 for k in m['inputs']})

    def test_coverage_inventory(self):
        data = load('machine-readable-coverage.json')
        rv = validator('machine-readable-coverage.schema.json')
        rv.validate(data)
        self.assertEqual(sorted(v['id'] for v in data['volumes']), [f'CPS-{i:03d}' for i in range(20)])
        rows = {v['id']:set(v['available']) for v in data['volumes']}
        self.assertTrue({'controller-multicategory.schema.json','controller-multicategory-vectors.json','controller-vector.schema.json'} <= rows['CPS-006'])
        self.assertTrue({'exact-math.schema.json','reward-math.json'} <= rows['CPS-007'])
        self.assertTrue({'CPS-003', 'CPS-006', 'CPS-007'} <= {k for k, v in rows.items() if v})
        self.assertGreaterEqual(sum(bool(v) for v in rows.values()), 3)
        for invalid in ('../private.json','unknown.json'):
            m = copy.deepcopy(data)
            m['volumes'][7]['available'].append(invalid)
            self.assertFalse(rv.is_valid(m))


if __name__ == '__main__':
    unittest.main()
