# Final19 isolated CLI build qualification

2026-12-13 Pacific. The exact prepared final19 source now has successful complete CGO-disabled CLI builds for all five documented targets with verified VCS stamping and preservation guards. This is compilation evidence, not product runtime, tests, platform acceptance or integration authority.

The published 300,624-byte source capsule was verified against SHA-256 `daa9f46b9651b0b2211a47235328b7134a5c24609dc8257f48b105dce2d449bb`. Its 122,729-byte main-based patch, SHA-256 `7f12515e94f449e7e56849f332e16f76dfaf9644374bd6ec55299d03ac7353d6`, was applied ONCE in a new isolated clone. No older application aids were stacked. Native Git write-tree equals `ce870720d97f9cce7f9b83082bac952b60766010`, with 2,281 tracked files and exactly 19 changed paths against main29a. This reconstructs published source; it does not recover or reparse lost original private raw evidence.

The initial Linux attempts and four later cross-builds used the official Go1.26.12 executable SHA-256 `1ab3b2ed59d179838467f14adbbbb9d0a852b203653aead268356465c3d4039f`, absolute GOROOT, explicit own GIT_DIR/GIT_WORK_TREE, GIT_OPTIONAL_LOCKS=0, GOENV/GOWORK off and GOTOOLCHAIN=local. Modules were readonly with GOPROXY=off and default sum.golang.org. Compilation used p1, GOMAXPROCS=2, GOMEMLIMIT=1GiB (soft), GOGC=50, per-target GOOS/GOARCH as listed below, and CGO_ENABLED=0. No TLS bypass, online scanner, stale private environment read or manual transport fallback occurred.

The commands were `go env GOMOD GOVERSION`, `go build -buildvcs=true -o <owned-output> ./cmd/circula`, and `go version -m <owned-output>`. They compile the CLI and its reachable imports, not every standalone package or test. The CLI binary was never executed.

| Attempt | Actual result |
|---|---|
| First | Three command exits0; build47.076s with empty stdout/stderr. Controller EXIT1 on strict final module-cache equality. |
| Reviewed warm attempt | Same three commands and unchanged guard predicates; build2.001s, all command exits0 and controller EXIT0; all final preservation guards pass. |

The first guard failure is preserved. Go VCS stamping added exactly one cache file, `cache/download/github.com/djshellshoxxx/circula/@v/v0.0.0-20261211173049-29a2a2714bf4.info`; its JSON version/time/origin match main29a. No existing module file changed or disappeared. It is valid newly materialized root-module metadata, not a package payload, compiler failure or product defect. The entire first attempt and cache entry remain retained. A fresh independently reviewed attempt included that now-observed cache record in its baseline and used the SAME strict equality assertion; no assertion or exclusion was weakened. It did not rerun the closed runtime/static tests.

The Linux/amd64 binary is 26,489,326 bytes, SHA-256 `140e1a5536ffc66f2c4c944a3e01d7c972aee8549e237015e9b79d9ea845ee9b`. Buildinfo reports Go1.26.12, linux/amd64, CGO0, git revision `29a2a2714bf426e642245fa445b905baaa4a36a9` and `vcs.modified=true`. The two Linux/amd64 compiled outputs have that same hash; a warm-cache repetition is not two independent clean builds or release reproducibility qualification.

Pre/post byte-hash manifests cover all 2,281 tracked source files, 15,066 SDK files and module files (15,620 initially; 15,621 in the warm baseline). Source/SDK/HEAD/index, original dirty checkout measured baseline, and seed checkout HEAD are equal. Warm module-cache bytes are equal as well; the first attempt's one added metadata file remains explicitly recorded. These are byte-hash guards, not all filesystem metadata/configuration invariance. Original dirty-file guards retain the previous baseline's limitations, including no proof before its first status read or of all original tracked clean-file bytes.

Children were admitted only above 1GiB disk and 3.5GiB host MemAvailable. While running, one-second sampling retained 512MiB disk and 2GiB host abort floors; explicit child deadlines were600s for build and30s for bindings/buildinfo. No abort or deadline occurred. The minimum observed across all receipts was disk11,063,214,080 bytes and host MemAvailable6,566,969,344 bytes. Controllers kill/reap owned process groups on handled errors/signals and verify group absence within this PID namespace. This does not prove global worker termination, hard resource reservation, cgroup capacity or resilience to uncatchable controller loss/repeated-signal interruption/tiny spawn-assignment windows. Full filesystem hash scans are not interruptible wall-clock bounds.

Independent source/prelaunch/actual evidence review checks exact controller versions, the initial failure and its changed-cache cause, final receipts/buildinfo, private guard comparisons and binary hash. It is not formal approval. Thirty-six new raw stdout/stderr files and full hash manifests are private0600, retained locally and excluded from publication; local review is not durable raw reparse proof. Source capsule, SDK/modules, compiler cache, binaries, controllers and evidence are retained; no cleanup or deployment occurred.

## Serial documented-target builds

After the Linux build passed, the owned task was normally extended at coordinator `da28f552309583691963d37a999753de1145a68b` (parent initial claim `708b89e8a1baf1a9433bbf7cc0bf6208d5488b4a`). Four independently reviewed controller copies changed only the target environment, exclusive output directory, target assertions and result wording. They ran serially on the SAME final19 tree and retained identical offline/compiler/resource/preservation predicates. All four additional controllers exited0 and all final guards passed. The binaries were inspected with `go version -m`, never executed.

| Target | Build seconds | Bytes | SHA-256 |
|---|---:|---:|---|
| linux/amd64 | 2.001 | 26489326 | `140e1a5536ffc66f2c4c944a3e01d7c972aee8549e237015e9b79d9ea845ee9b` |
| linux/arm64 | 48.034 | 24724562 | `8b39aac57eed50ca1565989d0463a29bdfa5edcb2d6975bbefd9e463fa498064` |
| windows/amd64 | 46.048 | 26733056 | `ffdc1c596f67087812799aa54bb8e8d3a0ca9ba8a5c2f4639ff54ec0d66e80d8` |
| darwin/amd64 | 46.040 | 26845856 | `44e90009a66a12e222981a117020e39c1b8478413f73de6eee98a26cf98aaa5a` |
| darwin/arm64 | 48.039 | 25275922 | `978a7ba4771dbd5a40319e54178551d53c6dba049f3e9aa7bacd76ebc254593a` |

Across six attempts there were 18 successful child COMMANDS and six successful compiler exits, not 18 tests. Five target controllers passed; the initial Linux controller EXIT1 remains a preservation-guard failure. Cross-builds do not establish native Windows/macOS/ARM execution, race or browser acceptance, reproducible clean builds, release packaging/signing, or deployment. `all-targets-summary.json` and per-target receipts/buildinfo/guards/results record the combination. The earlier Linux-only reviewed prose is retained verbatim as `linux-review-README.md`; its review hash remains historical, and the cross-target review checks this final prose.

Main29a, four PRs163/107/85/83 and issue157's two comments remain unchanged. Current196 head metadata (100+96+0) compared with the durable setup snapshot shows zero names added/removed and only the expected coordinator advance to5204 at inventory time. Metadata is not semantic proof; all29 inherited historical disposition events/unavailable anchors retain uncertainty. Active/queued Actions queries each returned total_count0. This does not release foreign ownership.

Only the owned record and evidence are published on the coordination branch, which must NEVER merge into main. No product source commit/ref/PR/closure/merge/CI dispatch/activation/deployment; open PRs4 before and4 after. Foreign global source/integration ownership, SEC026/GOV021/recovery/future-module holds and UX047 partial status remain. Prior eight static/tool gates and 565 identities per normal/race mode remain CLOSED within their original bounds. Exact published-candidate CI/full runtime/browser/native-platform/formal/protection gates and subsequent actual-main checks remain required under the recorded integration owner.
