"""Independent Python model of pinned InputHash serialization; NOT Go execution.

Synthetic offline inputs only. No database, network, application or policy activation.
"""
import hashlib
import json
import struct

def word(n):
    return struct.pack('>Q', n & ((1 << 64) - 1))

def string(s):
    b = s.encode()
    return word(len(b)) + b

def category_tail(identifier, target, gain):
    # Exact category order: ID,target,direction,gain,lower,upper,guardrail count;
    # prior weight,error,HasPrev,windows; observed-present,value,cohort.
    return string(identifier) + b''.join(map(word, [target, 1, gain, 20, 20, 0,
                                                       20, 0, 0, 0, 0, 0, 0]))

def serial(categories, breached):
    # Policy version; stepcap,deadband,alpha numerator/denominator,minwindows,cohort.
    out = string('econ.input.v2') + b''.join(map(word, [1, 500, 0, 1, 1, 1, 1]))
    out += string('d') + word(0)
    for identifier, target, gain in categories:
        out += category_tail(identifier, target, gain)
    out += word(len(breached))
    for key in sorted(breached):
        out += string(key)
    return out

common = ('\x00', 0, 0)
second = ('\x00\x00', 655360, 88)
# q's remaining category words plus its empty breach map encode p's second key.
key1 = '\x00' * 9 + '\x01'
key2_bytes = b''.join(map(word, [20, 20, 0, 20, 0, 0, 0, 0, 0, 0, 0]))
key2 = key2_bytes.decode('utf-8')
p = serial([common], [key1, key2])
q = serial([common, second], [])
assert key1 < key2 and len(key1.encode()) == 10 and len(key2_bytes) == 88
assert p == q
result = {'scope': 'Python serialization model, not Go/application reproduction',
          'p_categories': 1, 'q_categories': 2, 'p_true_breach_keys': 2,
          'q_true_breach_keys': 0, 'serialized_bytes': len(p),
          'byte_equal': p == q, 'sha256': hashlib.sha256(p).hexdigest(),
          'policy_tuning': {'step_cap_bp': 500, 'deadband_bp': 0,
                            'alpha_num': 1, 'alpha_den': 1, 'min_windows': 1,
                            'min_cohort': 1},
          'bounds': [20, 20], 'category_ids_utf8_hex': ['00', '0000'],
          'second_target_bp': 655360, 'second_gain_bp': 88,
          'p_breach_key_hex': [key1.encode().hex(), key2_bytes.hex()]}
print(json.dumps(result, indent=2))
