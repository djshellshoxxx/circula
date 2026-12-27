"""Fresh guarded original terminal Mac review; never launch a workflow or target."""
import guard
import argparse,contextlib,json,os,traceback
from pathlib import Path
from verify_native import Verifier,sha
def main():
    a=argparse.ArgumentParser()
    for n in ('capture','expected-request','attempt'):a.add_argument('--'+n,required=True)
    args=a.parse_args();require_name=args.attempt.isalnum()
    if not require_name:raise ValueError('fresh alphanumeric attempt')
    os.umask(0o077);root=Path(__file__).resolve().parent;capture=Path(args.capture).resolve();folder=root/'attempts'/args.attempt;folder.mkdir(parents=True,exist_ok=False);inputs=folder/'inputs';inputs.mkdir()
    bindings={}
    sources={p.name:p for p in root.glob('*.py')};sources['frozen-contract.json']=root/'frozen-contract.json';sources['expected-request.json']=Path(args.expected_request)
    sources.update({f'native-api-{i}.json':capture/f'native-api-{i}.json' for i in range(5)})
    sources.update({n:capture/n for n in ('identity.json','original-manifest.json')})
    report={'status':'NOT_QUALIFIED_ENTRYPOINT_ERROR'}
    with (folder/'stdout.raw').open('x') as out,(folder/'stderr.raw').open('x') as err,contextlib.redirect_stdout(out),contextlib.redirect_stderr(err):
        try:
            for n,p in sources.items():raw=p.read_bytes();(inputs/n).write_bytes(raw);bindings[n]=sha(raw)
            data=lambda n:json.loads((inputs/n).read_bytes())
            v=Verifier(capture/'original-native',data('frozen-contract.json'),(inputs/'expected-request.json').read_bytes(),data('identity.json'),[data(f'native-api-{i}.json') for i in range(5)],capture/'original-original.zip',capture/'original-job.log');report=v.verify()
        except BaseException as e:traceback.print_exc();report=dict(status='NOT_QUALIFIED_ENTRYPOINT_ERROR',error=repr(e))
        report.update(input_sha256=bindings,forbidden_actions=guard.denied,native_code_executed_by_verifier=False)
        if guard.denied:report['status']='NOT_QUALIFIED_FORBIDDEN_ACTION'
        print(json.dumps({'status':report['status']}))
    (folder/'report.json').write_text(json.dumps(report,indent=2,sort_keys=True)+'\n');print(json.dumps({'status':report['status'],'report_sha256':sha((folder/'report.json').read_bytes())}))
    return 0 if report['status']=='PASS_PASSIVE_ORIGINAL_MAC711_SELECTED_NORMAL_RACE' else 1
if __name__=='__main__':raise SystemExit(main())
