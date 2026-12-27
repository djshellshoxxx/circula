"""Offline stdlib preparation only. No Go, Node, browser, wrappers, or children."""
import hashlib
import json
from pathlib import Path
import shutil
import sys
import importlib.util

P = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('prepared_source_slice', P/'qualify.py')
q = importlib.util.module_from_spec(spec);spec.loader.exec_module(q)
S=P/'source-inputs'; M=P/'module'
run_root=P/'preparation-runs';run_root.mkdir(exist_ok=True)
n=1
while (run_root/('%03d'%n)).exists():n+=1
run=run_root/('%03d'%n);run.mkdir()
for name in ('fileident_link_unknown.go','zz_singlelink_unknown_test.go')+q.IGNORED:
    shutil.copyfile(S/name,M/name)
shutil.copyfile(P/'reference/fileident_other.go',M/'fileident_other.go')
block,boundary=q.extract_zero((S/'backupcrypt.go').read_bytes())
(M/'zero_file_slice.go').write_bytes(b'package main\n\nimport "os"\n\n'+block)
(M/'go.mod').write_text('module '+q.PACKAGE+'\n\ngo 1.26.12\n')
(M/'zz_qualification_identity_test.go').write_text('''package main

import (
	"os"
	"path/filepath"
	"testing"
)

// This qualification-only witness establishes the filesystem identity path used
// by the original refusal test. It makes no native link-count capability claim.
func TestQualificationFilesystemIdentityWitness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ordinary-identity-fixture")
	if err := os.WriteFile(path, []byte("private identity witness"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !before.Mode().IsRegular() {
		t.Fatal("identity witness Lstat is not regular")
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	after, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		t.Fatal("identity witness regular open/fstat/SameFile unavailable")
	}
}
''')
proof={'classification':q.CLASSIFICATION,'source_head':'6e7c999b7c02ff4f3f85256b68235c8f923a921f',
 'source_candidate_tree':'801bffd8d25ba35a7e30454c21bdae743f8e6476','source_candidate_tracked_paths':2714,
 'source_inputs':q.inventory(S),'module_inputs':q.inventory(M),
 'zero_file':{'origin':'cmd/circula/backupcrypt.go','origin_file_sha256':q.digest(S/'backupcrypt.go'),
 'boundary':boundary,'slice_sha256':hashlib.sha256(block).hexdigest(),'slice_bytes':len(block),
 'scaffolding':'package main + import os only; exact contiguous declaration/body bytes retained'},
 'bounds':'Source origin metadata separate from ordinary private synthetic module Git root commit. Not full Circula checkout/tree/runtime.'}
(P/'extraction-proof.json').write_text(json.dumps(proof,sort_keys=True,indent=2)+'\n')
required=list(q.REQUIRED_INPUTS)
request={'status':'PREPARED_NOT_OPEN','launch_authorized':False,'prefix':q.PREFIX,'workflow_path':q.WORKFLOW,'launch_message':q.MESSAGE,
 'claim':'58ac806075d5d7c246b479d00ebbeb26dae2a40c','claim_sole_parent':'9848ecab18c71b6414b7377be4c93fb3cfbdcd77',
 'source_head':'6e7c999b7c02ff4f3f85256b68235c8f923a921f','source_tree':'5ab754376332c0ca38c0925766450594730c73a0',
 'source_candidate_tree':'801bffd8d25ba35a7e30454c21bdae743f8e6476','source_base':'3ad8ff2db73f197b8e7e474d9a00635d1dd10e34',
 'main_observed':'92e00eb4d805d62d62c84956b86c43b3b71a4350','classification':q.CLASSIFICATION,
 'GOOS':'js','GOARCH':'wasm','CGO_ENABLED':'0','target_GOMAXPROCS':'1','host_GOMAXPROCS':'2','host_sdk':'go1.26.12 linux/amd64','selected_roots':list(q.ROOTS),'required_subtests':list(q.SUBS),
 'expected_pass_ids':7,'stdlib_only':True,'full_product_checkout':False,'source_adopted':False,'race':False,
 'required_inputs':sorted(required),'input_pins':{n:q.digest(P/n) for n in sorted(required)},'independent_review_sha256':'UNREVIEWED',
 'preparation_limits':'No Go/Node/native fixture/wrapper/browser execution locally. Hosted target execution remains unperformed until independent review and root OPEN guard.',
 'holds':'SEC026/GOV021/reviewer recovery/privacy/177/15 future modules/CPS/practical mail remain held; no global integration authority transfer.'}
(P/'request.json').write_text(json.dumps(request,sort_keys=True,indent=2)+'\n')
(P/'prepared-request.json').write_text(json.dumps(request,sort_keys=True,indent=2)+'\n')
for name in ('request.json','prepared-request.json')+tuple(request['required_inputs']):
    target=run/'inputs'/name;target.parent.mkdir(parents=True,exist_ok=True);shutil.copyfile(P/name,target)
(run/'checks.json').write_text(json.dumps({'status':'PREPARED_NOT_OPEN','python':sys.version,'libraries':'stdlib only; no installs required','zero_children':True,'input_pins':request['input_pins'],'request_sha256':q.digest(P/'request.json')},sort_keys=True,indent=2)+'\n')
print(json.dumps({'run':str(run),'python':sys.version,'libraries':'stdlib only; no installs required','module_files':len(q.MODULE_FILES),'source_inputs':len(proof['source_inputs']), 'request_sha256':q.digest(P/'request.json')},indent=2))
