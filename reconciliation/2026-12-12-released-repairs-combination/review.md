# Independent released repair composition review

Claim `CORE-released-repairs-combination-20261212`, claim base `bed39c56c261d07efc4e0fba20017c929afd6e38`; source baseline `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`.

Disposition: accepted bounded combined qualification and the exact receipt/source capsule below; no remaining source, harness, result or capsule blocker. This is not integration, adoption, activation, full requirement acceptance or performance approval. Root retains publication and the existing owner retains PRODUCT integration.

The released source manifests and exact postimages identify disjoint non-generated changes: seven Argon/auth/MFA source paths, two released invitation-oracle test paths, one SEC-005 descriptive spec path, and two pure econ paths. Thus the expected final scope is twelve source/spec paths plus one freshly generated `docs/TRACEABILITY.md`. No experiment/fault-injection variant belongs to this composition. The selected fixture declarations introduce no collision between these slices. This review does not reopen the closed source audits or infer combination execution from their previous results.

Independent Git object hashing reconstructs released Argon8 tree `953ff90f05dafaefad1e07a5ba95c326a81ee6a1` from its source-map8 blob/mode manifest, oracle4 tree `e33649c8846837ccd7820f3f3be80de938937731` from actual released test/spec/doc bytes, and econ2 tree `0b9918c02ae1add18314a930cb2bc76b91deb3db` from actual controller/test bytes. The Argon checkout itself remains runtime-seven tree `3fc9de73ce5461df9cfc6b20a74cff9738b8326f`; its separate `generated-TRACEABILITY.md` exactly matches the released eight-path manifest. That existing generated document is provenance only and must be replaced by the combined generator output.

## Released non-generated postimage bindings

| Path | SHA-256 |
| --- | --- |
| `internal/service/argon_shape_padding_test.go` | `fabbde18a3b1966ce5f13196ab539b649887c35699baa8693fa355887fda3989` |
| `internal/service/cir_fnd_03_auth_test.go` | `d72b0d6de631a508933b6a6eea526d4a33fec2446de37793fe3e7caf5c0dca1e` |
| `internal/service/cir_fnd_03_expiry_race_test.go` | `1dc6130787973ea012cc98c71da3544e4435f5d56a65460dc8700762a28dac76` |
| `internal/service/password.go` | `89139d56350bf6d2e956986497bcd673e1db11260e10afa3a7f3493b7d083e35` |
| `internal/service/recovery.go` | `ee249631c33210277ce0070d9f018198ff747bd1e65855c433285b055b714d20` |
| `internal/web/mfa_departure_blocker_test.go` | `3f9f4308e0af608937f459953f96b51b717ab38e89e070c6e4b410064d011bba` |
| `internal/web/render.go` | `2f4470c4c176f6a6155b8ed4e6f7fa296e15b1e14d52184a08317badaaf98f4b` |
| `docs/specs/09-security-privacy.md` | `c4292cf9a48f1c94e3bf6e66a73c4126cc4c26e19391017acb935635271c7af0` |
| `internal/api/sec005_invitation_uniform_test.go` | `6e8e11413b22fe6f58860889d5684bf9a67c4b55d0e72c6cc0cffb62e0e66207` |
| `internal/web/sec005_invitation_uniform_test.go` | `72009380574e0a8619f43016b43772d82f24641c1f674b5094307f1a3dde0ac5` |
| `internal/econ/controller.go` | `1e4717ecd07c135a74dc48cf5c59f3528d52cb851e94b08268ab70b8c26e2bcd` |
| `internal/econ/input_identity_regression_test.go` | `afb374911423f52b76497bcb309faac41bde7ddb9ddb7b966e1cbc2af2377683` |

Scope and limits: this reviewer performs read-only source/controller/evidence inspection and writes only this review file. No Go, compiler, gofmt, native tests, remote mutation, commit, integration or activation has been performed by this reviewer. Root owns execution and publication; the existing owner retains PRODUCT integration. SEC-026, signal defaults, fifteen future modules, PR163 activation, GOV-021 and recovery holds are outside this composition. A broad initial metadata read inadvertently included prior oracle environment metadata; those values were not used, repeated in the review or retained in deliverables. Subsequent reads are restricted to explicit named source/controller/binding/receipt paths, and a future public capsule must exclude environment/raw/cache/database/binary contents.

## Provisional controller findings

The first provisional controller omitted formatting and vet, despite both being in the combined qualification request. This was reported as a prelaunch blocker; the author added guarded, receipted `gofmt -l` for the eleven changed Go files and `go vet` for the five named packages. Its literal `-buildvcs=true` build-information assertion was also removed: compile argv enforces that flag, while actual build information binds Go version, baseline revision, modified state and race mode. Those are harness corrections before execution, not failed qualification results.

The old pure-helper denylist marker was removed from the mixed combined flow run. Scope follows the anchored selection of thirteen service, four web and two API top-level tests, plus unrestricted pure econ and sim packages. Expected named terminals are respectively 45, 42, 12, 27 and 17 per mode, totaling 143. Prior helper fault-injection proof remains closed and is not a new combined-runtime claim.

## Frozen prelaunch approval

| Item | SHA-256 |
| --- | --- |
| `released-combination-controller-20261212.py` | `bba5dc08e0a8b95ea4252f62ca882c731209570b17efeed246c56adee10e8a78` |
| `source-bindings.json` | `c321513eab92a945151abdbea2db9a9ff0c33608fcf9d8297c326f29489320ae` |
| `controller-inputs.json` | `6a0b15fc58b686c653d3b83c833b41992eb7ae1beadf6e26ea86edba2ae46790` |
| `controller-protected.json` | `e9fda3884d92eeb5febe7dc10952bb17ffab999181ae1dd28b898bfb588d4624` |

Root took the explicit writer handoff and prepared the isolated full checkout. Independent read-only inspection verifies all 2,274 baseline Git blobs against `baseline_source`, all 2,278 composed files against `pre_generation_source`, all twelve changed paths against the released SHA table above, and the separate frozen twelve-file postimage directory. The source tree contains no symlinks. Baseline executable modes are preserved and all four added files are non-executable. HEAD is the exact baseline commit; index/config/HEAD bytes match the pinned metadata. The only untracked paths are the four expected new tests. `docs/TRACEABILITY.md` still exactly matches baseline, so the combined generator must create the thirteenth changed path.

The claim/base/source schema matches every consumed controller key. All four supplied selection receipt digests match their named prior receipts. Independent comparison also verifies all eight protected checkout source inventories and their 24 Git metadata hashes against the frozen protection map; this checks preservation without repeating closed audits or changing their ownership.

The exact final controller includes the requested corrections and no runtime CIRCULA marker. It serially generates and checks citation-only traceability, compiles the complete five packages in normal and race modes, executes the bounded selected service/web/API fixtures and pure econ/sim suites, enforces exact 143 named passes per mode with one package pass per run, and requires no skips/race diagnostics. It retains compile `-buildvcs=true` plus actual version/revision/dirty/race build-information checks, per-child and overall deadlines, owned process-group cleanup, private raw captures, binary deletion, guarded gofmt/vet, unchanged source/Git/SDK checks, and empty owned temp/bin directories before success. Runtime Git/proxy/CIRCULA selectors are absent by construction. The public terminal projection contains only terminal names/actions/elapsed values, never raw Output text; capsule exclusion still requires final artifact inspection.

## Completed runtime and preservation review

Root reported actual controller exit 0. Independent read-only inspection validates all 35 receipts against all seventy local raw captures by exact byte length and SHA-256. All receipt exits are zero, deadlines are unexpired, and owned process groups are absent in the controller namespace. The ten complete package compilations carry the required read-only module/build stamping flags. Their actual build information contains the pinned Go version, baseline revision, modified marker and the correct race-mode marker. All ten decoded runtime streams agree exactly with their recorded terminal projections and expected selected names: service45, web42, API12, econ27 and sim17 in each mode. Each run has one passing package terminal; no named duplicate, skip, failure, race diagnostic or runtime stderr appears. Thus 143 named passes were observed separately in normal and race modes against the same composed source, rather than inferred from earlier slices. Generator/check, gofmt11 and vet5 receipts also pass. Cleanup is completed with no errors and empty owned bins/tmp directories. All seventy raw files remain mode0600 under native0700 and are excluded from the capsule.

Fresh independent inventory checks verify all 15,066 SDK files and file-set membership against the pinned manifest, plus the Go binary digest, and all 15,980 protected source files with 24 protected Git metadata hashes. The composed checkout still exactly matches the 2,278-file runtime source map, preserves pinned HEAD/index/config, and has thirteen exact postimage copies. No application, Go/compiler, gofmt or native-test command was executed by this reviewer.

The regenerated trace SHA-256 is `9e65dac2f71b36f0ee493ed6c05721f77b96fabcc73e7ae4d3119e60029e48fb`. Its changes are the actual baseline header, source/test citation projections in PER-016, FR-014, SEC-005, QA-040, DEC-006 and DEC-023, and the intended SEC-005 spec description. Status and execution cells remain unchanged, the trace explicitly says execution evidence was not supplied, and SEC-026/GOV-021 rows remain byte-for-byte unchanged. Native evidence is supplied separately and does not upgrade the generated inventory into requirement acceptance or timing proof.

The post-success preservation helper was reviewed before use. It gates on complete results/cleanup, verifies the whole runtime file inventory and frozen Git metadata, preserves executable bits, bounds local Git operations, and uses a temporary index that is removed. Independent Merkle reconstruction from every actual source byte/mode yields tree `6e67e8223d61a599d4d3a39b0bc610bf635d5d3c`, matching the root-native Git tree. The 87,698-byte full patch has SHA-256 `2a903277c659b5a273495f8e366b341023cdfcecbf76e2fc3839f3414e5cf723`. Independent in-memory application of every unified hunk to baseline Git blobs reconstructs all thirteen final postimages exactly, including all four new tests. No native patch application or source modification was performed by this reviewer.

## Exact capsule review

`qualification.tar.xz`: 303,952 bytes, SHA-256 `94e121006db11b6e27f0ddd60d58d4847f041f2d15f12d7f08d545543b704e44`.

All 27 members are unique safe relative regular files: 26 payloads and their manifest. Every payload length/SHA matches the manifest and every byte matches its named local original; renamed qualify/preserve scripts match the actual reviewed controller/helper. The exact allowlist contains thirteen postimages, full patch, composition/source maps and bindings, controller selection/protection note, dependency references, controllers, and the four named result/receipt/cleanup files. It excludes all seventy raw captures, environment metadata, the full protected inventory, SDK/cache/module bytes, databases, real Git index/config, temporary files and test binaries. Receipt and terminal-summary JSON contain no raw Output keys. Generic embedded credential/private-key/transport-endpoint pattern inspection found no matching member. Root separately reports a dynamic check against its private transport values; this reviewer did not read or reuse those values for the final capsule inspection.

The capsule is receipt/source preservation for this bounded composition; raw captures remain private local review material and are not durable later-reparse evidence. Root's reported separate GitHub tree-object match and any subsequent publication verification remain root-owned actions, not independent remote execution or integration by this reviewer.
