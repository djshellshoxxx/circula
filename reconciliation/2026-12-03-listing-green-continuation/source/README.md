# GREEN continuation source preparation

This is a source-only preparation. No Go, native build/test, formatter, vet,
browser, workflow or remote operation was executed for this preparation. There
is no new GREEN pass, race-clean or vet-clean result, full-suite qualification,
current-main/practical/formal approval, integration or publication approval.
The accepted historical attempt still ended with GREEN compilation killed.

The controller explicitly requires the recovered `attempt2-qa` directory and
the recovered accepted native evidence directory. It pins the historical summary
`bed43949d456789a9db2c8f3e3926f08d3d73a7fcedb1ebdde39c420c5170eeb`,
RED stream `c39ebfaf7e3122bc00eb9bd4920dd5c986c914c29d6b2b3adf8c4c8caeb4f00e`,
driver `22019898cba11f5220d6d35e3a623c8b81f7ea6d9d88fa33c8d0ebc70d40dbb4`,
and source manifest
`7d7489577e326a5d671036e5deed8488d0e9e680693e3444e3b5e380894e8c10`.
The pinned summary binds all fourteen original QA files and all command stream
receipts. Additional pins bind source snapshots, composition proofs and RED
results. Historical provenance, exact twenty named cases (13 pass, 7 fail),
four safe assertions, source preservation and cleanup are revalidated from bytes.
The unchanged original parser processes captured RED bytes through an in-memory
publication sink; its parser outputs are discarded. This is offline
validation, not a newly executed RED result.

Default operation validates historical bindings only:

```sh
python -B green-continuation.py --qa /absolute/recovered/attempt2-qa --accepted-red /absolute/native-recovered
python -B test_green_continuation.py --qa /absolute/recovered/attempt2-qa --accepted-red /absolute/native-recovered -v
```

The controls use only Python's standard library and captured bound fixtures,
including patched copies. Native process creation is denied throughout their
test class. Static AST checks inspect GREEN call order, method identity checks confirm
inherited guards, and initialization checks inspect the private QA copy without
calling execute(). Capacity fixtures test record bindings only; they do not
approve capacity.

During control development, the initial run had ten passing test methods and
one initialization error: `platform.platform()` attempted a subprocess probe
for descriptive host metadata and the patched `subprocess.Popen` rejected it
before launch. No process or Go/native/product check ran. The initialization
control now mocks only that descriptive metadata call; all native process
creation remains denied. The final control result supersedes that unit error.

Future execution needs demonstrably adequate changed capacity, a fresh native
Linux Go 1.26.11 SDK, correct module/cache/checksum configuration, and all Git
objects for pristine full HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`
(main tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`). The controller must be
reviewed before use. No capacity approval record is provided here. Native mode
additionally requires `--execute-native`, `--source`, a fresh `--out`,
`--capacity-record`, and its separately reviewed `--capacity-record-sha256`.
Output and temporary-runtime bases must avoid protected inputs.

The capacity JSON has schema 1, decision `approved-for-green-native`, current
hostname in `host`, absolute `source`, full `head` and `green_tree`, `go_sdk`
`go1.26.11`, the accepted summary in `accepted_red_summary_sha256`, controller
hash in `controller_sha256`, a named `reviewer`, a description of demonstrated
`capacity_change`, timezone-aware `reviewed_at`/`expires_at` valid for at most
24 hours, and an absolute `capacity_evidence` file with
`capacity_evidence_sha256`. This binds a separate review; the controller cannot
establish hardware adequacy from a JSON declaration. The record is not a new
owner approval, and does not supersede the native execution scope or review.

The future controller composes RED then GREEN with the unchanged original
composer, without compiling or executing RED. It snapshots all source trees
and frozen tests, then requires GREEN formatting, complete normal compilation,
build provenance, all twenty normal passes, complete race compilation/provenance,
all twenty race passes and vet, followed by source/Git/QA/controller checks.
Historical RED is labeled separately and never inserted as a current test.
The target GREEN tree remains `157e3aa490f6139feca354d86cbb48b8203d4454`.

Only `NativeCheck.execute` and dependency initialization are specialized.
Compilation, test parsing/privacy, source/Git snapshots, subprocess process
groups, deadlines and failure diagnostics remain the original methods. Native
dispatch invokes the original main unchanged, preserving its private TMP
identity, signal handling, cleanup, umask and public-output allowlist. The
composer reads a private runtime copy of the fourteen verified QA files, closing
external dependency rereads; the supplied original QA is checked again at the
end. No original QA or accepted historical artifact is modified.

The four files here must remain byte-stable after review. `manifest.json` binds
the other three; its own SHA-256 belongs in the external review/publication
receipt. Changing these sources requires rerunning Python controls and review.

Final controls: twelve Python test methods pass. A late controller change
control verifies that post-cleanup drift forces both exit failure and a
public summary with success=false. No native execution is used by this check.
