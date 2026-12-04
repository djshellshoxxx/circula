# Independent final artifact integrity and privacy review

2026-12-04 UTC. Claim `0ebbd3e8eb7b7a57ae2adde913e2c4b7f3f5c6ec`. **Accepted for the bounded artifact handoff: no blocking integrity, public-payload privacy, or claim-scope finding.** This review inspected public artifacts and recorded receipts only. It executed no Go, build, test, controller, composer, browser, or remote operation, did not inspect private runtime captures or their directory, and changed only this report.

## Exact component integrity

| Immutable component | Bytes | SHA-256 | Payloads / members |
|---|---:|---|---:|
| `preparation-evidence.tar.gz` | 393675 | `602f3715e8fd67444425a3beb7c29d584e60441df90f6c8aa2310ce8b032f0c2` | 72 / 73 |
| `native-evidence.tar.gz` | 987816 | `c1f67cb738b74dea8433a1ef8f40207d9de9b496125a3f71cb26fcbc89ed0355` | 137 / 138 |

Independently opened both complete archives. Every member is a regular file with a unique canonical relative path, without traversal, links, or special-file entries. Each internal manifest describes exactly all other members, and every payload byte length and SHA-256 matches. Both whole-file lengths and hashes agree with `evidence/component-manifest.json`.

Compared all 72 preparation payloads byte for byte to their actual captured source files. The four archived `tools/` scripts (`make-manifest.py`, `package-preparation.py`, `prepare-recovered-baseline.py`, and `prove-trees.py`) map to those basenames at the task root; the other 68 map directly beneath that root. All match. Compared all 137 native payloads byte for byte to their actual files under `native-evidence/`; all match, and that public directory's file set is exactly the archive payload set. No source/native payload paths overlap, and no native capture is included in the preparation component. Final reviews remain external to both capsules.

## Public payload privacy and exclusions

Inspected member names and payload bytes for excluded content and credential indicators. Neither capsule contains SDK/cache/checkouts, Git indexes, compiled binaries, SQLite databases, or private captures. No ELF/PE/SQLite file signatures, private-key blocks, GitHub token shapes, bearer-authorization headers, or cookie headers were found. Native payload names are all `PUBLIC-` captures, with the manifest separate. Source text containing authored synthetic fixture values or CSRF field names is not runtime credential disclosure. Paths and hashes describing removed ephemeral binaries/private runtime are provenance metadata; the referenced binary/private contents are absent from these artifacts.

This is a bounded public-artifact inspection, not a claim that pattern matching proves absence of all secrets. No private raw output was opened to establish these conclusions.

## Command, stream, and source bindings

Independently checked all 63 unique command receipts: 120 named public stdout/stderr payloads have the recorded lengths and hashes, and all 63 cleanup receipts report owned process-group absence. The three separately published validated JSONL streams match their command-receipt lengths/hashes, result receipts, and summary copies; each private test-stderr receipt binds zero bytes and the empty SHA-256. The only nonzero recorded command exit is the retained expected RED test exit 1; no actual command failure was hidden by removing that stream.

Parsed the three public JSONL streams independently for named run/final sets and outcomes: RED has the exact 35 names, 20 PASS and 15 FAIL; GREEN normal and race each have the same 35 names, all PASS. All match the frozen expected-name map. RED's fixed assertion counts match exactly: 36 occurrences across the declared 12 leaves. Compile output paths, build-info argv, and test-child argv bind each run to the corresponding just-built normal/race binary. Those binary hashes are execution receipts, not an independent rehash of uploaded binaries.

Rehashed the source manifest and all 14 actual QA files; both native QA snapshots match those same files. The recorded source snapshots bind main `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` (2241 files), RED `be30ff101615f6b4103661d33b568c5ca85062bd` (three snapshots, 2250 files), and GREEN `7c898c4131deb486b6374ac14bb32b41dfdae8fc` (four snapshots, 2250 files), all under HEAD `15733e653554c9d189a1055d4699c44a05ab1b01`. Complete per-file maps and Git-metadata maps agree within each phase; both frozen test hashes agree in every RED/GREEN snapshot. Composer receipts bind the expected trees, test anchor, and exact manifest patch hashes. This lane checked captured maps and artifact bindings; the independent runtime reviewer separately rehashed the live final checkout and checked actual cleanup.

The external runtime review matches its component-manifest SHA-256 `758e9884f98209a2fec50c093abca14f137972f621ee53320c3ef43bfe80a418`. Root reported controller session 74033 completed with exit 0, and the archived native summary records success. The original-dirty after-native receipt preserves HEAD and all seven file anchors; this lane did not re-open that unrelated workspace.

## Wording and approval limits

Reviewed the final `evidence/README.md` and `evidence/HANDOFF.md`. They correctly distinguish five top-level tests/30 nested names repeated normally and under race from 70 unique tests; selected execution from complete web-package compilation; sampled state invariance from whole-database invariance; and in-process HTTP fixtures from browser/device acceptance. They retain the failed RED results, recovery provenance limits, unchanged held/ownership gates, and the larger practical tree's unexecuted status. Preparation `native_execution:false` and predicted outcomes are historical preexecution snapshots and do not contradict the separate later actual native capsule.

Approval covers the integrity and bounded public handoff of these exact components. It does not grant formal PR, integration, merge, release, whole-suite, security-suite, other-platform, browser, larger-practical, or resulting-main qualification. Earlier completed native proof remains tied to its original source and is not transferred to this correction.

Reviewed external final-file snapshots: README 10577 bytes / SHA-256 `5451ae00a7985c03d55025eb1c54d721db1813e5d4c75a6cba1fbea96eb805bb`; HANDOFF 5969 bytes / `5d4828e5a82c34912480d13ea6e061c5cdffc7d36a3747947ae43c4c3e504d4c`; component manifest 1364 bytes / `05472a25c2cf586a7678150d2198482f405af0e001f3128c313923501558dcb1`. Later publication annotations must remain distinguishable from these captured snapshots.
