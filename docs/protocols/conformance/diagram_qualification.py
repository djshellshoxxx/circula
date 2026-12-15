"""Generate offline CPS draft views from existing JSON; no policy or runtime change."""
import argparse
import copy
import hashlib
import re
import unittest
from pathlib import Path
from jsonschema import Draft202012Validator, ValidationError
from reference import strict_json, check_model

ROOT = Path(__file__).resolve().parents[1]
NAMES = ('transaction-model', 'workflow-graphs')
OUTPUT = 'GENERATED-DIAGRAMS.md'


def load(name):
    raw = (ROOT / (name + '.json')).read_bytes()
    schema = strict_json((ROOT / (name + '.schema.json')).read_bytes())
    Draft202012Validator.check_schema(schema)
    data = strict_json(raw)
    Draft202012Validator(schema).validate(data)
    return data, hashlib.sha256(raw).hexdigest()


def identifier(value):
    if not re.fullmatch(r'[a-z][a-z0-9_]{0,63}', value):
        raise ValueError('diagram identifier')
    return value


def label(value):
    # Deliberately narrow renderer profile; fail closed instead of silently
    # changing or interpreting labels. No HTML, links, directives or escapes.
    if not re.fullmatch(r'[A-Za-z0-9_ ,/.()-]{1,160}', value):
        raise ValueError('diagram label')
    return value


def graph(gid, nodes, edges):
    identifier(gid)
    ids = set()
    for nid, text in nodes:
        identifier(nid)
        label(text)
        if nid in ids:
            raise ValueError('duplicate node')
        ids.add(nid)
    seen = set()
    for a, b, text in edges:
        if a not in ids or b not in ids:
            raise ValueError('dangling edge')
        label(text)
        if (a, b, text) in seen:
            raise ValueError('duplicate edge')
        seen.add((a, b, text))
    return gid, sorted(nodes), sorted(edges)


def collect(transaction, workflows):
    if transaction['baseline'] != workflows['baseline']:
        raise ValueError('different source baselines')
    check_model(transaction)
    graphs = [graph('transaction',
        [(s, s + (' (initial)' if s == transaction['initial'] else '') +
          (' (terminal)' if s in transaction['terminal'] else '')) for s in transaction['states']],
        [(t['from'], t['to'], t['event'] + ' / ' + t['effect']) for t in transaction['transitions']])]
    for g in workflows['graphs']:
        graphs.append(graph(g['id'], [(n['id'], n['label']) for n in g['nodes']],
                            [(e['from'], e['to'], e['condition']) for e in g['edges']]))
    if len({g[0] for g in graphs}) != len(graphs):
        raise ValueError('duplicate graph')
    return sorted(graphs)


def render(g):
    gid, nodes, edges = g
    mermaid = ['flowchart TD']
    dot = ['digraph ' + gid + ' {', '  rankdir=TB;']
    for nid, text in nodes:
        mermaid.append(f'  n_{nid}["{text}"]')
        dot.append(f'  n_{nid} [label="{text}"];')
    for a, b, text in edges:
        mermaid.append(f'  n_{a} -->|"{text}"| n_{b}')
        dot.append(f'  n_{a} -> n_{b} [label="{text}"];')
    return '\n'.join(mermaid), '\n'.join(dot + ['}'])


def generate():
    (transaction, th), (workflows, wh) = [load(n) for n in NAMES]
    graphs = collect(transaction, workflows)
    sections = ['# Generated CPS draft diagram views', '',
                'Derived only from recovered JSON models; not approval, activation, or a completeness certificate.', '',
                'Source baseline: ' + transaction['baseline'], '',
                'SHA-256 transaction-model.json: ' + th, '',
                'SHA-256 workflow-graphs.json: ' + wh, '']
    for g in graphs:
        m, d = render(g)
        sections += ['## ' + g[0], '', '```mermaid', m, '```', '', '```dot', d, '```', '']
    return '\n'.join(sections) + '\n'


class DiagramTests(unittest.TestCase):
    def setUp(self):
        self.t, self.w = [load(n)[0] for n in NAMES]

    def test_inventory(self):
        graphs = collect(self.t, self.w)
        self.assertEqual([(g[0], len(g[1]), len(g[2])) for g in graphs],
                         [('architecture', 9, 7), ('controller', 11, 14), ('settlement', 6, 7), ('transaction', 8, 10)])
        for g in graphs:
            m, d = render(g)
            self.assertEqual(m.count(' -->|'), len(g[2]))
            self.assertEqual(d.count(' -> '), len(g[2]))
            for a, b, text in g[2]:
                self.assertIn(f'n_{a} -->|"{text}"| n_{b}', m)
                self.assertIn(f'n_{a} -> n_{b} [label="{text}"];', d)
            for nid, text in g[1]:
                self.assertIn(f'n_{nid}["{text}"]', m)
                self.assertIn(f'n_{nid} [label="{text}"];', d)

    def test_order_and_regeneration(self):
        expected = collect(self.t, self.w)
        self.w['graphs'].reverse()
        for g in self.w['graphs']:
            g['nodes'].reverse()
            g['edges'].reverse()
        self.t['states'].reverse()
        self.t['transitions'].reverse()
        self.assertEqual(collect(self.t, self.w), expected)
        self.assertEqual(generate(), generate())
        self.assertEqual((ROOT / OUTPUT).read_bytes(), generate().encode('utf-8'))

    def test_graph_rejections(self):
        for mutate in (
            lambda g: g['nodes'].append(g['nodes'][0]),
            lambda g: g['edges'].append(g['edges'][0]),
            lambda g: g['edges'][0].update(to='missing'),
            lambda g: g['nodes'][0].update(id='x;bad'),
            lambda g: g['nodes'][0].update(label='a"; click x'),
            lambda g: g['edges'][0].update(condition='x|y'),
            lambda g: g['nodes'][0].update(label='x\n```'),
        ):
            w = copy.deepcopy(self.w)
            mutate(w['graphs'][0])
            with self.assertRaises(ValueError):
                collect(self.t, w)
        self.w['graphs'].append(self.w['graphs'][0])
        with self.assertRaises(ValueError):
            collect(self.t, self.w)

    def test_state_rejections(self):
        for mutate in (
            lambda t: t['transitions'].append(t['transitions'][0]),
            lambda t: t['transitions'][0].update(to='missing'),
            lambda t: t['transitions'][0].update(**{'from': 'reversed'}),
            lambda t: t['states'].append('unreachable'),
            lambda t: t.update(baseline='0'*40),
        ):
            t = copy.deepcopy(self.t)
            mutate(t)
            with self.assertRaises(ValueError):
                collect(t, self.w)

    def test_wire_and_schema_rejections(self):
        for raw in (b'{"a":1,"a":2}', b'{"a":1.0}', b'"\\ud800"', b'{} {}'):
            with self.assertRaises(ValueError):
                strict_json(raw)
        for name, data in zip(NAMES, (self.t, self.w)):
            schema = strict_json((ROOT / (name + '.schema.json')).read_bytes())
            data['unexpected'] = True
            with self.assertRaises(ValidationError):
                Draft202012Validator(schema).validate(data)


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--write', action='store_true', help='regenerate the derived Markdown')
    args = parser.parse_args()
    if args.write:
        (ROOT / OUTPUT).write_bytes(generate().encode('utf-8'))
    else:
        unittest.main(argv=[__file__], verbosity=2)
