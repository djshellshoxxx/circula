"""Bounded integer expression interpreter for recovered draft CPS models only."""
import re

NAME = re.compile(r'[a-z][a-z0-9_]{0,47}')
DECIMAL = re.compile(r'0|-?[1-9][0-9]{0,38}')
OPS = {'mul', 'min', 'max', 'floor_div'}


def decimal(value):
    if type(value) is not str or not DECIMAL.fullmatch(value):
        raise ValueError('integer literal')
    return int(value)


def bounded(value):
    if type(value) is not int or value.bit_length() > 256:
        raise ValueError('integer bound')
    return value


def interval(values):
    if type(values) is not list or len(values) != 2:
        raise ValueError('interval')
    lo, hi = map(decimal, values)
    if lo > hi:
        raise ValueError('interval order')
    return lo, hi


def check_expression(node, names, depth=0, count=None):
    if count is None:
        count = [0]
    count[0] += 1
    if depth > 16 or count[0] > 128 or type(node) is not dict:
        raise ValueError('expression bound')
    op = node.get('op')
    if op == 'const' and set(node) == {'op', 'value'}:
        decimal(node['value'])
    elif op == 'var' and set(node) == {'op', 'name'}:
        if type(node['name']) is not str or node['name'] not in names:
            raise ValueError('unknown variable')
    elif op in OPS and set(node) == {'op', 'args'} and type(node['args']) is list and len(node['args']) == 2:
        for arg in node['args']:
            check_expression(arg, names, depth+1, count)
    else:
        raise ValueError('expression shape')


def evaluate_expression(node, env):
    op = node['op']
    if op == 'const':
        return decimal(node['value'])
    if op == 'var':
        return env[node['name']]
    a, b = (evaluate_expression(x, env) for x in node['args'])
    if op == 'mul':
        return bounded(a*b)
    if op == 'min':
        return min(a,b)
    if op == 'max':
        return max(a,b)
    if op == 'floor_div' and a >= 0 and b > 0:
        return a//b
    raise ValueError('division domain')


def validate_model(model):
    # Structural JSON Schema validation is separate and must precede this check.
    names = set(model['inputs'])
    for name, limits in model['inputs'].items():
        if not NAME.fullmatch(name):
            raise ValueError('input name')
        interval(limits)
    for item in model['definitions']:
        name = item['name']
        if not NAME.fullmatch(name) or name in names:
            raise ValueError('duplicate definition')
        interval(item['range'])
        check_expression(item['expression'], names)
        names.add(name)


def evaluate(model, inputs):
    validate_model(model)
    if set(inputs) != set(model['inputs']):
        raise ValueError('input fields')
    env = {}
    for name, limits in model['inputs'].items():
        value = bounded(inputs[name])
        lo, hi = interval(limits)
        if not lo <= value <= hi:
            return {'error': 'input'}
        env[name] = value
    result = {}
    for item in model['definitions']:
        value = evaluate_expression(item['expression'], env)
        lo, hi = interval(item['range'])
        if not lo <= value <= hi:
            return {'error': 'overflow'}
        env[item['name']] = value
        result[item['name']] = str(value)
    return result
