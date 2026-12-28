"""Finalize PREPARED manifest only; passive own qualifier import, no child/network/native."""
import sys
sys.dont_write_bytecode=True
def deny(event,args):
 if event.startswith(('subprocess.Popen','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event in ('os.kill','os.killpg','signal.pthread_kill','ctypes.dlopen'):raise RuntimeError('forbidden preparation action '+event)
sys.addaudithook(deny)
from pathlib import Path
import hashlib,json
import qualify_macos as Q
root=Path(__file__).resolve().parent
Q.R.run=lambda *a,**k: (_ for _ in ()).throw(RuntimeError('no child allowed in finalize'))
def dump(name,obj):(root/name).write_text(json.dumps(obj,indent=2,sort_keys=True)+'\n')
main,union,delta,newer=Q.maps();Q.validate_trace_source_proof(main,union)
ownership=Q.load('ownership.json')
request={'status':'PREPARED_NOT_OPEN','launch_authorized':False,'independent_review_sha256':None,'prefix':Q.PREFIX,'workflow_path':Q.WORKFLOW,'launch_message':Q.MESSAGE,'main':Q.MAIN,'main_tree':Q.MAIN_TREE,'aid_tree':Q.AID_TREE,'prior_selected_tree':Q.PRIOR_TREE,'pretrace_tree':Q.PRETRACE,'final_tree':Q.FINAL_TREE,'final_tree_policy':'SOURCE_PROVED_TRACE_REUSE_ONE_READONLY_FRESHNESS_BEFORE_COMMIT_AND_COMPILE','generated_trace_sha256':Q.TRACE_SHA256,'main_input_paths':list(Q.MAIN_INPUTS),'actual_go_required':'go1.26.12 darwin/amd64','cgo_enabled':'1','race':True,'normal':False,'baseline_leaves':2711,'union_leaves':2729,'packages':Q.load('selection.json')['packages'],'payload_paths':sorted(e['path'] for e in delta),'pins':{},'root_open_mutable_authority_fields':['status','launch_authorized','independent_review_sha256'],'scope':'PREPARED only, native Intel macOS two retained race binaries and exact selected export memory/bounds suite; no native result transferred, fullCI or adoption.',**ownership}
allow={'remote_prefix':Q.PREFIX,'workflow_path':Q.WORKFLOW,'paths':sorted([Q.WORKFLOW]+[Q.PREFIX+'/'+n for n in Q.required_inputs()]+[Q.PREFIX+'/request.json']),'root_only_publication':True,'excluded_local_directories':['attempts'],'authority_fields_only':['status','launch_authorized','independent_review_sha256']}
dump('publication-allowlist.json',allow)
request['pins']={n:hashlib.sha256((root/n).read_bytes()).hexdigest() for n in sorted(Q.required_inputs())};dump('request.json',request)
Q.validate_prepared_contract(request,request['pins'])
print(json.dumps({'status':request['status'],'mandatory_pins':len(request['pins']),'final_tree':request['final_tree'],'native_commands':0}))
