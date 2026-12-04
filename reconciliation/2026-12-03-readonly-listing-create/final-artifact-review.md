# Independent final artifact review

2026-12-04 UTC. Task `CORE-readonly-listing-create-20261203`, claim `25bf24aaef549863d00a43e7d873da1a3d8996d9`.

**PASS for preservation and bounded publication of the implementation, reviewed content composition, actual semantic RED and two failed native attempts. GREEN native acceptance remains PENDING.** This is an artifact review, not corrected-runtime acceptance, formal PR approval, product publication, integration or global release. Only this designated report was written. No Go command, driver, test, control, browser, remote operation or packaging replay was performed.

## Component integrity

Independently read all three current archives without extracting or executing their contents. The archive bytes and SHA-256 values match `evidence/component-manifest.json` and the individual component records. Every member is a unique regular file with a normalized relative path; no absolute/traversal path, symlink, hardlink or other special member exists. Each manifest covers exactly all other members. Every payload length and SHA-256 matches its manifest, and every payload is byte-for-byte equal to its current original local source. `tools/` names correctly map to the root packaging/preparation scripts. Each native capsule contains exactly all current files in its corresponding PUBLIC evidence directory.

| Component | Bytes | Payloads + manifest | SHA-256 |
|---|---:|---:|---|
| `code-evidence.tar.gz` | 775353 | 72 + 1 | `1acc761be3cd1d60df6ad6331dbfbd98fded81c6536ad3d9996dcc3afad98806` |
| `attempt1-native-evidence.tar.gz` | 245826 | 36 + 1 | `836d46c89a40711a174272cde87896bc48f85d70adfc3d3e303b17dd47144f5a` |
| `attempt2-native-evidence.tar.gz` | 613512 | 86 + 1 | `68a73cb66387614af5750a6a7ffcff1e86ed3a08af31cc870dbaddfd0976639f` |

The final code archive supersedes the preliminary code archive. Native captures are separate components, not duplicated inside the code capsule. The enumerated members contain no SDK, module/build cache, checkout, Git index/database, compiled binary, SQLite/database or private capture payload. File signatures were also checked for ELF, PE and SQLite data. Published focused output is the validated RED JSONL; no GREEN focused stream is present. References to private/ephemeral paths in receipts are provenance, not inclusion of those files. This inventory/signature review is not a general claim that arbitrary text has undergone exhaustive secret discovery.

## Evidence and source bindings

Independently rechecked all available stdout/stderr receipt lengths and SHA-256 values for the 16 first-attempt commands and 39 second-attempt commands. For the focused second-attempt command, the stdout receipt matches the published validated JSONL, and stderr is recorded empty. Both summaries have `success=false`; all owned command cleanup receipts report absent and both private runtime paths identified by compilation argv are currently absent.

All current original QA payloads match their recorded preexecution snapshots, including all fourteen attempt-2 QA files and driver `22019898cba11f5220d6d35e3a623c8b81f7ea6d9d88fa33c8d0ebc70d40dbb4`. The source-manifest bytes match the runtime summary binding. Its exact twenty-name contract, seven expected failure names and four assertion declarations equal the summary contract.

Independently compared every one of the 2251 current attempt-2 source files with the recorded GREEN-before snapshot: path set, regular-file type, mode, byte length and SHA-256 are exact. Current real HEAD/config/index bytes match the snapshot metadata. Both frozen test hashes match, including the 11382-byte new test `1501f4e4748501dde713f637ea42700f16922b6560015108e7499f2663d0c0b0`. Both writer-owned postimages are byte-identical to the current prepared GREEN checkout and its snapshot.

The reviewed source proof binds main `15733e653554c9d189a1055d4699c44a05ab1b01` / tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, prior31 `7c898c4131deb486b6374ac14bb32b41dfdae8fc`, RED `b891ea4fed375f87c08261724b6ae14932540b80`, and prepared GREEN32 `157e3aa490f6139feca354d86cbb48b8203d4454`. Content-proof records and source/consolidation reviews retain their individual bounds; strict Git proof was not replayed here. Source-proof private indexes are excluded, and no independent hash receipt is invented for them.

The full main aid is 130170 bytes / `33fc7fab83460b9d410692eddaaab3b2c8cc0ab0bc6d5413d3147598e837b0dc`. The alternative prior31 listing-only aid is 12780 bytes / `3df114b7227321770fa9c81ab36f93bf6ec66afab2ee92c4ac646d54f3ecf03c`. The practical replacement is 126191 bytes / `f987d4166871f82b6d8862cf4ba6f5008a0233daca09add0a05fb5e3f81ad160`, original `de2887a21769e83e6aa9fbca98e9deb8a8c3d831` / `aea33657413e3b23878afc7ae3a3a5ca282900b6` to CONTENTONLY30 `68dac9db942be503ec96f6a2c5092e20fa447d70`. These are guarded alternatives for their stated bases, not stacked aids. The larger practical combination was NEVER compiled or executed. The practical proof preserves unrelated entries/postimages and the intentional English/governance exceptions; its preliminary missing-tree lookup and final exact reconstruction remain disclosed.

## Actual execution and claim limits

The first attempt stopped at a killed RED compiler before any test. This is an environment/compilation failure and supplies no semantic RED or GREEN result.

The changed second attempt completed the full web-package RED normal compilation. Independently parsed its 87 published JSONL events: all twenty expected named runs and finals occur once, with 13 PASS, 7 FAIL, 0 SKIP. The seven failures are precisely the four declared inactive direct-GET/malformed-price leaves, two stage parents and the main parent. Each expected leaf has its one declared assertion marker. The standalone results object equals the runtime-summary test result and `evidence/native-results.json` actual-RED result. This agrees with the independent runtime review and establishes meaningful baseline semantic RED only.

GREEN composition and empty-output `gofmt -l` completed; GREEN normal compilation was then killed. No GREEN normal test, race compilation/runtime or vet command/result exists. Both killed compilers carry the same 152-byte diagnostic hash `3a6eba024b5a2554aec1fbb7982fd31ae30303d4ba339d69bb9f523060423586`. The evidence does not prove OOM or identify the signal sender. Resource pressure remains a plausible explanation only. The RED binary hash is a runner-child receipt for an ephemeral deleted binary, not an externally rehashed durable binary.

Final README, HANDOFF, machine-readable native results and runtime review consistently keep GREEN acceptance pending; scope exclusions cover full suite, CLI, current main, practical combination, browser/device/platform, formal approval and integration. Historical snapshots and earlier planned QA documentation retain original provenance and do not create new execution results. Existing successful proof cannot be transferred to this prepared GREEN tree or the practical content combination.

Future GREEN closure requires demonstrably changed adequate capacity and an independently reviewed GREEN-only continuation bound to the accepted RED, exact source/tests and existing provenance/privacy/source/metadata/deadline/cleanup guards. Accepted RED need not be repeated solely for status. The current all-phase driver cannot be blindly rerun as a continuation. No additional unchanged native retry is justified by this artifact review.

## Reviewed final document identities and publication boundary

| Reviewed file | Bytes | SHA-256 |
|---|---:|---|
| `evidence/README.md` | 7476 | `049d7987398b48e2357a1e40242b31ffea68600ace62e74d0db0914f2945d286` |
| `evidence/HANDOFF.md` | 3714 | `d62a58717c00100cf6f32733b5a40b4ba2f75c651abeca85d66adab8b7badc4b` |
| `evidence/native-results.json` | 8209 | `f45d13e94574f902e67f22212ccc753849a9e68d459a7c91d35a79290aa2a327` |
| `evidence/component-manifest.json` | 1328 | `8ba7a0787e0339c93cb4b5e23b4ebf87608a38f05205fa77ea54f6d752bea8b0` |
| `review/runtime-review.md` | 8306 | `2000ee08a8792cc5e8c419b622ae47ecb2c18adbff5266d1fd4878336015951d` |

No artifact-integrity or claim-scope blocker was found in these reviewed local final materials. Root remains the sole publisher and must independently complete actual remote byte readbacks, guarded ref publication and owned-record release. This review observes no such remote outcome. Its permitted publication status is implementation and semantic RED preserved, GREEN native pending; publication of that bounded evidence does not complete the correction's acceptance or Whole Core. Existing source/integration ownership, held decisions, recurring work and product refs remain outside this lane. This report remains external to the frozen code capsule, so its creation requires neither repackaging nor native replay.
