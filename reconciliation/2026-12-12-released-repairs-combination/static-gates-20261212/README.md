# Combined Core repairs: whole-project static and pinned tool gates

2026-12-12 Pacific. Task `CORE-combined-static-gates-20261212`, claimed at `dfeff4677667fc887dfb9ec509d6ba703b59c20c` on parent `a49ba4bf87b63a56a5c91cb31f70f86745ce255b`. A normal owned-record checkpoint `9db3ad0b2bb8c6c33199f42b5137571c8cbe9f13` preserved the first static pass and extended this same scope to the pinned scan commands. The coordinator is evidence/coordination only and must never merge into main. Foreign product ownership remains unchanged.

## Source and useful result

This qualifies previously missing static/toolchain checks on the **unchanged** [released thirteen-path candidate](../README.md), source tree `6e67e8223d61a599d4d3a39b0bc610bf635d5d3c`, baseline main `29a2a2714bf426e642245fa445b905baaa4a36a9`. Both the new isolated checkout and original released checkout match all2,278 source files, sizes, modes and Git blob IDs. No source, configuration, dependency lock, waiver, default, route, schema or policy changed. The existing complete87,698-byte patch SHA256 `2a903277c659b5a273495f8e366b341023cdfcecbf76e2fc3839f3414e5cf723` remains the application aid; do not create a second patch or stack included older slices.

| Check | Actual result |
|---|---|
| Official Go/GOMOD environment | PASS; Go1.26.12 and exact isolated module binding |
| `go mod verify` | PASS3.367s; local project module-cache verification |
| `go vet -buildvcs=true -mod=readonly -p=1 ./...` | PASS32.042s; whole-project analysis |
| `gofmt -l .` | PASS0.629s, no output; whole source |
| Action pins/permissions script | PASS0.221s |
| Hygiene script | PASS0.350s, including actual four migration-parser unit successes, no skips |
| Pinned symbol-level vulnerability gate | PASS38.389s;0 called,0 uncalled,0 waivers |
| Real-scanner evidence-exception controls | PASS100.077s; all ten exact expected controls |
| Configured whole-source Gitleaks scan | PASS14.879s; no-leaks success |
| Whole-project golangci-lint | PASS195.771s; stdout `0 issues.` |

The first six gates ran once in root session `95978`, EXIT0. The final four ran once successfully under changed current transport in session `3901`, EXIT0. No prior143-name normal/race runtime proof, RED, fuzz campaign, browser, CLI application or held setup was rerun. Only the existing four Python migration-parser tests and ten inert local real-scanner controls executed as tests/controls. Lexical migration checking did not execute database migrations.

This is not a full `make check`, CI-job, formal-approval, platform-matrix or release pass. The parent143-name runtime proof remains bounded to its selected suites and source identity; no new runtime suite is inferred from these static checks. The vulnerability result is time-bound to the gate's live default database and current UTC date, with unchanged empty waivers. Its wrapper requires a successful symbol-level JSON scan before reporting. The nested scanner JSON stream/database snapshot were not captured or archived. This is not a comprehensive security audit or future absence guarantee.

## Exact workflow/tool context

Official SDK Go1.26.12 Linux/amd64, full real `.git`, actual GIT_DIR/GIT_WORK_TREE explicitly bound, default `sum.golang.org`, GOWORK/GOENV off, GOTOOLCHAINlocal, CGO1, GOMAXPROCS2/GOMEMLIMIT1GiB/GOGC50. Phase1 uses empty GOFLAGS; nested pinned Go-run wrappers use the explicit reviewed exception `-buildvcs=true -mod=readonly -p=1`. Stamping is not disabled. Vet produces no application executable; no runtime binary-stamp proof is claimed for it.

Hygiene enumerates indexed files. A plain invocation against HEAD29a's index would omit four new tests. Each controller built a private temporary index/object store from HEAD plus all thirteen postimages, verified exact tree6e67 and all2,278 mode/blob/stage/path entries, and passed that context to the checks. The actual checkout index, HEAD, config and actual object store were not written. Private temporary index/objects were removed; only a derived index receipt is public. Private text stage listings were retained for independent actual-byte verification and excluded from the archive.

The new checkout index was frozen after a review-time status read; there was no recorded pre-review index digest, so the preservation claim starts at its reviewed prelaunch baseline `24231249e426760aa2b13fd1e737b7d7624df071f7fb23e5eab228f588a95898`, not an invented earlier baseline. Empty staged diff, baseline HEAD and all source bytes were checked before pinning. Original released-checkout Git metadata matches its already recorded native bindings throughout.

Standalone golangci-lint/govulncheck/Gitleaks binaries were initially absent. That observation did **not** prove the gates unavailable: source CI uses exact-version Go-run wrappers for the latter two. This round used:

- `python3 scripts/check_govulncheck.py`, pinning `golang.org/x/vuln/cmd/govulncheck@v1.1.4`; default DB/date/waivers, no override or weakening.
- `python3 scripts/check_gitleaks_config.py -- go run github.com/zricethezav/gitleaks/v8@v8.28.0` and the same pinned tool's configured `dir . --no-banner --redact --verbose` scan.
- `go run ... github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --timeout=5m` with the repository config unchanged.

The last is manifest-pinned source-built tool execution, not a claim that the GitHub Action's distributed release binary or entire workflow ran. No scanner configuration, ignore rule, waiver, TLS setting or checksum policy was relaxed. Module fetching used public source-pinned tooling and configured transport; no paid external API/worker, package installer, target application execution or deployment occurred. `PYTHONDONTWRITEBYTECODE=1` prevents source-tree bytecode artifacts.

## Preserved failed attempt and materially changed transport

Before the successful tool run, root session `8014` exited1. The govuln wrapper failed in0.063s while fetching the pinned module's metadata because the saved transport endpoint refused TCP connection. The scanner did not run; the remaining three gates were correctly NOTRUN. This remains a failed infrastructure prerequisite attempt, not a vulnerability/product finding, timeout, approval-review rejection or successful scan.

Root then observed that current configured HTTP/HTTPS/ALL proxy keys (upper/lower case) were present and differed from the saved configuration; NO_PROXY was unchanged. One independently reviewed new controller removed saved transport keys and used only current configured transport. It required changed nonempty HTTP/HTTPS configuration and recorded presence/change booleans only, with no values or identifying hashes. No direct-network fallback, alternate endpoint, TLS bypass, tool downgrade or unchanged retry. Both attempts retain their separate immutable controllers/bindings/results. The first six gates were not rerun.

The successful run preserved the default scanner DB/date/waiver policy and ran all four commands serially. Bounds were600s/tool and1,800s aggregate, with a3GiB free-disk floor before each command. Stop-first-failure behavior remains in the harness. Phase1 separately used300s/command and900s aggregate. Filesystem hashing is not interrupted by child deadlines, so these are not strict whole-wallclock bounds.

## Provenance and evidence limits

Reviewed controller SHAs:

| Phase | SHA256 |
|---|---|
| Static gates | `49198d4b34ee4520d5eaec8e42e0fc7cb6567e3497e1763e675da36e93f6dda8` |
| Preserved saved-transport failure | `7e0a3e252b541cb1271ed265457052fd939a0eb56c067d33ba8b504485b0ffd3` |
| Successful current-transport tools | `250f98e09e7f29880db6626c5e09c7286b7839a7ba23447e8997db6f8f9749b8` |

Independent review verified all67 receipts and134 private stdout/stderr captures (25/50 static,19/38 failed attempt,23/46 successful tools): exact bytes/hashes/mode0600, actual stage listings and outcomes. No timeouts or group cleanup kills;67 child-group absence checks are limited to each controller's PID namespace, not global/cross-namespace liveness. All three source/Git and full SDK15,066-file pre/post guards passed; both composed source trees remain exact. Temporary stores are absent and each output directory is0700. Existing raw/runtime/source proofs remain unchanged; no original was reconstructed from a transcript.

Receipt-only [capsule](qualification.tar.xz):168,636 bytes, SHA256 `a06fac4c60aeec329a3765cd52913ab1935b834591c1846b16c95bfc1fd4e73f`,47 payloads plus manifest48, safe unique regular members. Includes the three controllers/plans/bindings, source-map/paths and derived JSON receipts/results/SDK/source/index/disk/transport records, plus dependency references to the parent's complete source capsule and the durable SDK hash manifest. All134 RAW streams, private environment/transport values, caches, tool/SDK binaries, actual index/objects and database files are excluded. Local raw review is **not durable raw or later-reparse evidence**. Dynamic checks keep saved/current transport values out of public payloads; reviewers do not read the private environment file.

Prelaunch review tightened the hygiene predicate to require all four source-bound Python methods to run successfully and retained private staged-text evidence rather than discarding it early. Final review covers actual outputs, guards, capsule bytes and bounded claims; it is engineering review, not formal approval or product integration authority. Root separately verifies final remote publication bytes/parent/tree/path list/ref.

## Integration state

Main29a and open PRs163/107/85/83 remain unchanged: four before/four after; no product branches, PRs, closures, merges, deletions or CI triggers.196 heads were paginated100+96+0; only the coordinator differs against the preserved census, with no additions/removals. This remains metadata coverage;29 inherited historical dispositions/unavailable anchors are uncertain, and completed external merges remain completed.

Actual-main CI48858266442 remains failed; previously recorded eight-success/Mac-runner-lost-communication evidence and unknown cause are retained, not rerun or reclassified. These Linux static/tool passes do not clear Mac/current-main/full runtime/browser/device/formal/protection gates or any future published head. Protection remains unknown after prior403.

Global `codex-autonomous-01a2318d-20261201` remains ACTIVE/workers_finished=false. Foreground/source/L9/Windows/qualification ownership is unreconciled. This isolated completion does not inherit integration authority. SEC026/GOV021/recovery/closure decisions, fifteen future-module activation/integration holds, UX047 partial status, default-off signals and pure/unwired econ/PR163-unadopted status remain. No e2e/globalsetup step12, SMTP, app activation or mail retry ran; original mail findings and historical compiler/archive gaps keep their original bounds. Argon timing acceptance and the actual minimum-server benchmark are still pending.

Next: the recorded source/integration owner reconciles newer work, applies the single parent thirteen-path patch once in the appropriate existing candidate, qualifies its exact published combination and all remaining applicable gates, merges normally under serialization, then checks actual main separately. This static qualification scope is released only after preserving its evidence. Core remains unfinished; keep the task enabled and schedule unchanged.
