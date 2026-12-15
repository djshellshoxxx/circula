import ctypes,hashlib,json
from pathlib import Path
r=Path(__file__).resolve().parent
d=json.loads((r/'inputs.json').read_text());lib=Path(d['library']['path'])
assert hashlib.sha256(lib.read_bytes()).hexdigest()==d['library']['sha256']
z=ctypes.CDLL(str(lib));z.Z3_get_full_version.restype=ctypes.c_char_p
version=z.Z3_get_full_version().decode();assert version==d['library']['version']
z.Z3_mk_config.restype=ctypes.c_void_p
z.Z3_set_param_value.argtypes=[ctypes.c_void_p,ctypes.c_char_p,ctypes.c_char_p]
z.Z3_mk_context_rc.argtypes=[ctypes.c_void_p];z.Z3_mk_context_rc.restype=ctypes.c_void_p
z.Z3_del_config.argtypes=[ctypes.c_void_p];z.Z3_del_context.argtypes=[ctypes.c_void_p]
z.Z3_eval_smtlib2_string.argtypes=[ctypes.c_void_p,ctypes.c_char_p];z.Z3_eval_smtlib2_string.restype=ctypes.c_char_p
cfg=z.Z3_mk_config();z.Z3_set_param_value(cfg,b'timeout',b'10000');ctx=z.Z3_mk_context_rc(cfg);z.Z3_del_config(cfg)
try:
 data=(r/'source/docs/protocols/money-invariants.smt2').read_bytes()
 assert hashlib.sha256(data).hexdigest()==d['files'][0]['sha256']
 out=z.Z3_eval_smtlib2_string(ctx,data)
 assert out is not None
 print(json.dumps({'version':version,'output':out.decode()}))
finally:z.Z3_del_context(ctx)
