import ctypes,hashlib,json,sys
from pathlib import Path
r=Path(__file__).resolve().parent
inputs=json.loads((r/'inputs.json').read_text())
lib=Path(inputs['library']['path'])
assert hashlib.sha256(lib.read_bytes()).hexdigest()==inputs['library']['sha256']
z=ctypes.CDLL(str(lib))
z.Z3_get_full_version.restype=ctypes.c_char_p
assert z.Z3_get_full_version().decode()==inputs['library']['version']
z.Z3_mk_config.argtypes=[];z.Z3_mk_config.restype=ctypes.c_void_p
z.Z3_set_param_value.argtypes=[ctypes.c_void_p,ctypes.c_char_p,ctypes.c_char_p]
z.Z3_mk_context_rc.argtypes=[ctypes.c_void_p];z.Z3_mk_context_rc.restype=ctypes.c_void_p
z.Z3_del_config.argtypes=[ctypes.c_void_p]
z.Z3_del_context.argtypes=[ctypes.c_void_p]
z.Z3_eval_smtlib2_string.argtypes=[ctypes.c_void_p,ctypes.c_char_p];z.Z3_eval_smtlib2_string.restype=ctypes.c_char_p
cfg=z.Z3_mk_config();z.Z3_set_param_value(cfg,b'timeout',b'10000');ctx=z.Z3_mk_context_rc(cfg);z.Z3_del_config(cfg)
try:
 p=r/'source/docs/protocols'/sys.argv[1]
 assert p.name in ['budget-invariants.smt2','reward-invariants.smt2']
 data=p.read_bytes();assert hashlib.sha256(data).hexdigest()==inputs['files']['docs/protocols/'+p.name]['sha256']
 output=z.Z3_eval_smtlib2_string(ctx,data)
 if output is None:raise RuntimeError('no solver output')
 print(json.dumps({'version':inputs['library']['version'],'output':output.decode()}))
finally:z.Z3_del_context(ctx)
