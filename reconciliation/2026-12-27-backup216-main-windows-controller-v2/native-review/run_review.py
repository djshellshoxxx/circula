"""Guarded passive original V2 review. Native evidence is required, never synthesized."""
import sys
sys.dont_write_bytecode = True
denied = []
def guard(event, args):
    if event.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or event in ('ctypes.dlopen','ctypes.dlsym') or event == 'import' and args[0] in ('qualify_windows','windows_runtime','runtime','native_controls','pe_buildinfo','formatter_fixture'):
        denied.append(event)
        raise RuntimeError('forbidden passive review action: '+event)
sys.addaudithook(guard)
import argparse
import contextlib
import hashlib
import json
import os
from pathlib import Path
import traceback
from verify_native import Verifier


def main():
    parser = argparse.ArgumentParser()
    for name in ('evidence','archive','log','run-api','jobs-api','jobs-page2-api','artifacts-api','artifacts-page2-api','expected-request','identity','attempt'):
        parser.add_argument('--'+name,required=True)
    args = parser.parse_args()
    require_attempt = args.attempt.isalnum() or args.attempt.replace('-','').isalnum()
    if not require_attempt: raise ValueError('single safe fresh attempt name required')
    os.umask(0o077)
    root = Path(__file__).resolve().parent
    folder = root/'attempts'/args.attempt; folder.mkdir(parents=True,exist_ok=False,mode=0o700)
    inputs = folder/'inputs'; inputs.mkdir(mode=0o700)
    sources = {'verify_native.py':root/'verify_native.py','run_review.py':Path(__file__),
               'frozen-contract.json':root/'frozen-contract.json','run.api.json':Path(args.run_api),
               'jobs.api.json':Path(args.jobs_api),'jobs-page2.api.json':Path(args.jobs_page2_api),
               'artifacts.api.json':Path(args.artifacts_api),'artifacts-page2.api.json':Path(args.artifacts_page2_api),
               'expected-request.json':Path(args.expected_request),'identity.json':Path(args.identity),
               'original-retention-manifest.json':Path(args.archive).parent/'original-manifest.json'}
    hashes = {}; report = {'status':'NOT_QUALIFIED_REVIEW_ENTRYPOINT_FAILURE'}
    with (folder/'stdout.raw').open('x') as stdout, (folder/'stderr.raw').open('x') as stderr, contextlib.redirect_stdout(stdout), contextlib.redirect_stderr(stderr):
        try:
            for name,path in sources.items():
                raw = path.read_bytes(); (inputs/name).write_bytes(raw); hashes[name] = hashlib.sha256(raw).hexdigest()
            data = lambda name: json.loads((inputs/name).read_bytes())
            verifier = Verifier(args.evidence,(inputs/'expected-request.json').read_bytes(),data('run.api.json'),data('jobs.api.json'),data('jobs-page2.api.json'),data('artifacts.api.json'),data('artifacts-page2.api.json'),data('identity.json'),data('frozen-contract.json'),args.archive,args.log)
            report = verifier.verify()
            print(json.dumps({'status':report['status'],'check_count':len(report['checks'])},sort_keys=True))
        except BaseException as exc:
            traceback.print_exc(); report = {'status':'NOT_QUALIFIED_REVIEW_ENTRYPOINT_FAILURE','error':type(exc).__name__+': '+str(exc)}
        report.update(input_sha256=hashes,forbidden_native_process_network_attempts=denied,native_code_executed_by_verifier=False,original_evidence_location=str(Path(args.evidence).resolve()),archive_location=str(Path(args.archive).resolve()),log_location=str(Path(args.log).resolve()))
        if denied: report['status'] = 'NOT_QUALIFIED_FORBIDDEN_REVIEW_ACTION'
    (folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n')
    print(json.dumps({'status':report['status'],'report_sha256':hashlib.sha256((folder/'report.json').read_bytes()).hexdigest()},sort_keys=True))
    return 0 if report['status'] == 'PASS_INDEPENDENT_PASSIVE_SELECTED_NATIVE_V2_EVIDENCE' else 1


if __name__ == '__main__': raise SystemExit(main())
