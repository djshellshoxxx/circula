"""Freeze safe consolidation outputs; never runs retained code."""
import sys
sys.dont_write_bytecode=True
def guard(e,a):
 if e.startswith(('subprocess.','os.exec','os.spawn','os.posix_spawn','os.fork','os.system','pty.spawn','socket.')) or e=='ctypes.dlopen':raise RuntimeError('forbidden finalization action')
sys.addaudithook(guard)
import hashlib,json
from pathlib import Path
root=Path(__file__).resolve().parent
def sha(path):return hashlib.sha256(path.read_bytes()).hexdigest()
a=root/'attempts/003';r=json.loads((a/'report.json').read_text());assert r['status']=='PASS' and r['checks_passed']==36 and not r['forbidden_actions']
attempts=[]
for p in sorted((root/'attempts').iterdir()):
 d=json.loads((p/'report.json').read_text());attempts.append({'attempt':p.name,'status':d['status'],'checks_passed':d['checks_passed'],'forbidden_actions':d['forbidden_actions'],'report_sha256':sha(p/'report.json')})
summary={'status':'FINISHED_INDEPENDENT_PASSIVE_NATIVE_EVIDENCE_CONSOLIDATION','verdict':'Original retained evidence consistently supports the exact selected actual-main PR216 Windows CGO0 normal run; no contradiction found in the reconciled originals.','report':'attempts/003/report.json','report_sha256':sha(a/'report.json'),'checks_passed':36,'forbidden_actions':[],'run':52111786136,'job':161136260326,'artifact':17977668181,'attempts':attempts,'observations':r['observations'],'emitted_native_manifest_complete':False,'reviewer_only_repairs':['001 normalized original Windows manifest separators before comparison; no retained original bytes changed.','002 accepted the exact product-package path or its .test form, as frozen native metadata validation already permits; actual PE records product-package path. No native assertion weakened.'],'limits':['No retained executable, artifact controller, Go/SDK tool, native DLL, subprocess, network or workflow ran during this review. No code from the artifact was imported.','Full ZIP/extraction bytes independently proved; emitted native manifest remains incomplete by its two retained cache.go omissions, not silently treated as complete.','Original before/final source and fixed-SDK hashes are consistent runner observations. Entire baseline source and the seven SDK originals are not archived, so this review does not independently rehash those original host files or authenticate a hostile runner.','Three formatter discoveries and distinct product/formatter PE originals are bound. Readiness fixture PASS/package PASS are separate and count zero product tests.','Normal selected qualification only: no race, full-suite, other-platform, formal/protection/integration/deployment or main adoption acceptance.','Four native controls retain cooperative polling and a spawn-to-JobObject assignment gap. Output/disk/memory thresholds are not hard caps/reservations. Successful final RAW/capacity observations do not establish terminal-only oversized-output/low-capacity negative-branch coverage.','Root retains profile closure/publication authority. Global ownership/workers/xSync and all prior policy/governance/privacy holds are unchanged.']}
(root/'consolidation.json').write_text(json.dumps(summary,indent=2,sort_keys=True)+'\n')
text='''FINISHED — independent native-evidence consolidation.

The retained originals consistently support the selected actual-main PR216 Windows2022/Go1.26.12/amd64/CGO0 normal qualification. This review independently checked original RAW, receipts, event lifecycles, PE metadata, source/index finals, formatter separation and archive bytes before comparing result claims. Final attempt003 passed36 checks with zero process/native-library/network attempts. No retained artifact code was imported or executed.

| Evidence | Independently reconciled count |
|---|---:|
| Original ZIP members / CRC / exact extraction matches |391 /391 /391|
| Native emitted-manifest entries |388|
| Ordinary original command receipts |71|
| Native controls |4|
| Receipts with JobObject assignment, empty cleanup and no cleanup errors |75|
| Ordinary stdout / stderr |2,339,516 /4,453 bytes|
| Runtime original JSON stream |66,288 bytes; stderr0|
| Runtime JSON events |293|
| Runtime actions |1start;72run;147output;72pass;1skip|
| Product PASS identities |71:34roots+37subtests|
| Product terminals |73:71PASS+originalSKIP+packagePASS|
| Separate formatter-readiness events / product tests |7 /0|
| Retained product / formatter PE |34,025,472 /2,680,320 bytes|
| Actual formatter driver discoveries / SDK source bodies |3 /42|
| Final source records / phase bindings |2,729 /7|

Ordinary stderr is limited to35 Git LF-to-CRLF notice lines across three commands (4,404bytes), plus one49-byte read-only TRACE up-to-date notice. Target compile/list/runtime and formatter metadata/readiness stderr are empty. All71 ordinary children exited0; positive/descendant native controls exited0; timeout/output negative controls intentionally exited125 with expected reasons. All original stdout/stderr bytes and hashes match their own receipts and aggregate references.

Minimum sampled disk across75 receipts was156,857,032,704bytes; available physical memory minimum13,582,114,816bytes. Admission observed157,619,236,864bytes disk and14,458,269,696bytes available memory. All71 ordinary final-capacity observations passed abort thresholds. Controller duration was126.219seconds. Limits remain cooperative:128MiB polled/final output budget,.2s polling,900s child/1800s root and15s readiness; no hard output/RSS cap or reservation. The spawn-to-assignment window remains uncontained. The successful final-check path does not prove terminal-only oversized-output/low-capacity negative branches.

The native emitted manifest is **not complete**:388 entries omit its own file and two retained cache.go bodies under inputs/Go-primary and formatter-sdk-source because any path component named cache is excluded. Both omitted source files are original retained24,074-byte bodies with SHA-25622da4896758772a443d90dd148719866d20e811bfefd3668597eae083b6f39b2. They independently match frozen official inputs and actual SDK-source inventory. Full391-member ZIP CRC, original ZIP hash and exact extraction byte equality independently cover all files; no missing RAW was reconstructed and no runtime/source assertion was waived.

Actual RAW Git trees reconstruct baseline425738/2,711 leaves, preTRACE479486 and final711dad/2,729 leaves. The ordinary unpublished sole-MAIN-parent candidate is398e9b285a5780c2207e1f1fc40bd7a91720f5b6. Repeated detached HEAD/index/clean status/sole-parent RAW agree. All2,728 nonTRACE pre-to-final records are unchanged; TRACE reuse has zero new generation and one read-only freshness command. Root module/Git environment and normal config remain preserved; strict gofmt covers32 payloads. Native Goenv before/final agree with Windows/amd64/CGO0/local/readonly buildvcs mode.

The product PE and separately retained formatter PE have different bytes/hashes, independent native PE32+ metadata and complete agreement with actual SDK version-m records. Product metadata binds the clean private candidate revision; formatter metadata binds standard cmd/test2json. Three actual SDK go tool -n discoveries return the same private-cache origin. Runtime uses the retained formatter copy around the exact retained product PE from package cwd; discovery/runtime keep ROOT module/Git environment. Readiness has its own package identity and contributes zero product tests. All42 observed formatter SDK-source bodies are retained/hash-bound; five official source bodies match frozen references. Final integrity covers86 inputs,7SDK files,2,729source records,1productPE and44formatter/source objects, with no mismatches; all SDK/formatter regular-nonreparse observations are true.

Attempts001/002 are retained reviewer-only failures: Windows manifest path separators needed normalization; the metadata fixture initially demanded .test even though frozen validation permits the actual product-package path. Attempt003 incorporates those corrections without modifying originals or relaxing native assertions.

Original host source and fixed-SDK files are not all archived; their before/final hashes remain runner observations. This review verifies retained consistency and bytes, not hostile-host authenticity. No race, full-suite, other-platform, formal/protection/integration/deployment or main adoption acceptance follows. Root retains closure/publication authority; all global ownership/xSync/policy/governance/privacy holds remain unchanged.
'''
(root/'consolidation.md').write_text(text)
manifest={str(p.relative_to(root)):{'bytes':p.stat().st_size,'sha256':sha(p)} for p in root.rglob('*') if p.is_file() and p.name!='review-manifest.json'}
(root/'review-manifest.json').write_text(json.dumps(manifest,indent=2,sort_keys=True)+'\n')
print(json.dumps({'status':summary['status'],'report_sha256':summary['report_sha256'],'consolidation_json_sha256':sha(root/'consolidation.json'),'consolidation_md_sha256':sha(root/'consolidation.md'),'review_manifest_sha256':sha(root/'review-manifest.json')}))
