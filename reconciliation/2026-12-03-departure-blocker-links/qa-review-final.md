# PER-016 departure blocker links — final independent QA delta and pin review

**Approved for the bounded coordinator-only isolated native qualification. No unresolved actionable finding.** This closes the final manifest/pin gate in `qa-review.md` for the bindings below. It is a static pre-execution review, not a native result, formal PR approval, product publication authority, integration qualification, or main qualification.

## Frozen bindings inspected

| File | SHA-256 |
|---|---|
| `qa/native-check.py` | `f76b288ea86e61809b0dd25c015fd25e84320b6171405b2f4fcfc69746354744` |
| `qa/workflow.yml` | `dbcc9038132620c78354385d88a42c41b93f446648e749154e8bed853b050480` |
| `qa/compose.py` | `a39446abc5d25afb5f929db2d9668ed3fa9235094100fba5dd153fa11099a034` |
| `qa/source-manifest.json` | `ab1db8b940ae30499c23d69d45855e877013e472d8f98655e176d2e842f345cc` |
| `qa/README.md` | `b9f3772317aa318e3c935715c95e6cb2e7eaa56df965dc6f74c6baef331489ec` |

The workflow and composer match the initial review. The final README describes the bounded failure-coordinate helper and unchanged strict publication gate. The packaged source proof and source review are byte-identical to `evidence/source-proof.json` and `review/source-review.md` respectively. The packaged QA manifest records these final file identities.

## Failure-helper delta and privacy

The new `safe_failed_test_diagnostics` helper does not return captured assertion, response, JSON, exception, or stderr text. It inspects at most a 1 MiB stdout prefix. Public values are fixed classifications/limits, byte counts, truncation status, invalid-frame count, counters for manifest-known test names and the finite run/pass/fail/skip actions, and at most 64 unique coordinates. Coordinate filenames must be ordinary existing lowercase web Go basenames; line numbers must be positive and within that source file. Test names must belong to the frozen expected-name set. The report correctly labels coordinates as observed candidates rather than validated failure causality. Extraction exceptions return a fixed unavailable classification.

The exception handler keeps private-test failure messages fixed, adds only this safe helper result, and withholds raw diagnostics. The helper does not change acceptance. The strict validator still requires exact named run/final counters, expected per-name outcomes, one correct package final, no skips/unexpected names/actions, no runtime/race/incomplete-test markers, exact complete RED assertion messages and counts, and only permitted Go framing or those declared messages. Public raw JSONL is written only after all those checks. GREEN accepts no assertion/log diagnostic text. Private stdout/stderr remains under the checked mode-0700 runtime and outside artifact patterns.

The writer reports two positive and twelve negative parser controls plus six privacy controls passing. I inspected the source and did not rerun those controls or any native checks.

## Final manifest and source pins

The baseline remains main `15733e653554c9d189a1055d4699c44a05ab1b01`, tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`, and prior prepared tree `f1eed0594aae933660876dd8f1b7d1182169a5a4`. The manifest binds RED `ac6733b59a8c86a6dbced4eae348e2554de94deb` and GREEN `5cf4bc82b20b2785723073fb4378f7f7f9a12001`, matching the recorded independent content proof. That proof explicitly limits missing-object mode to local content proof; hosted composition uses strict complete `write-tree`.

I checked the actual frozen test files and selected existing tests, including the prior prepared `leave_confirmation_test.go` through the local object repository. The eight selected parents produce exactly the manifest's twenty named executions, each once:

- `TestDepartureBlockerLinksHTTP`: parent plus `disputed_trade`, `last_administrator`, `mfa_required_administrator`, `stale_preview`, and `missing_confirmation_and_csrf`.
- `TestDepartureBlockerFallbackEscaping`, `TestLeavePages`, `TestLeaveOffersSelfExport`, `TestLeaveConfirmationCorrectionHTTP`, and `TestLeaveCataloguePreviewAndControls`: parents without subtests.
- `TestLeaveConfirmationCatalogueStates`: parent plus `fresh`, `unchecked_refusal`, and `unrelated_refusal_keeps_explicit_confirmation_semantics` (Go's space-to-underscore names).
- `TestTermsRulesLeaveCatalogueEscapesMessages`: parent plus `terms`, `admin_terms`, `rules`, and `leave`.

RED requires the four link-dependent HTTP leaves and their parent to fail: five FAIL and fifteen PASS named results. Each failing leaf calls the same helper with the exact safe marker `departure blocker link is missing`, once; the parent has those assertion descendants. The consent/CSRF leaf and fallback control must pass. GREEN requires the same twenty names to pass normally and under race. Full web-package compilation, explicit `-buildvcs=true`, build metadata checks, gofmt and web vet remain mandatory.

The immutable test hashes match their on-disk postimages and manifest: new HTTP/fallback file `eea53786202e8839ef3af2148ed9124f495760b51e309518076a7378195518c0`, catalogue file `0be78cc9ab5451b227193542129193cea81989f48bd07c41205034815e61ad8b`. Both remain frozen across RED/GREEN. The reviewed GREEN patch changes only `internal/web/h_gov.go` and `internal/web/templates/leave.html`; independent source approval is recorded separately.

All five patch bytes/hashes match the final manifest and source-proof receipt: base `13960b3b404fec6f14afc3e9b7c3a3921b609b188e58826264086b5c14fea0d7`, RED `37ab576588cccc706806453678ccb0382dc754b9cbcab8dc7daa07c7659797f0`, GREEN `ee4efed49a6ea09cb6938c9fb03581aab4f01ad618595af78c9c95f20ae395a1`, complete-main `4003897c704c2a7c57029b0cb7aa7ba0ed125a103108a4bafd3adc4a7c6668e0`, and departure-only `fd5f07369178ec3f078313173743373e555341bd98809381e707da040c231637`. The recorded strict forward/reverse proofs were not repeated in this review.

## Execution and authority boundary

The workflow remains contents-read, pinned-action, owned-coordinator-trigger-only. Its source checkout is the exact pinned main. RED acceptance still precedes GREEN composition. Whole-source, Git metadata, frozen tests and QA bytes remain guarded; HOME/default Go checksum/cache settings are preserved, inherited Git selectors and the child marker are cleared, and owned subprocess sessions/deadlines/private-runtime cleanup remain enforced. No browser/default global setup or held test activation is introduced.

Approval permits only this guarded isolated QA publication and native execution. The coordinator must never merge into main. Global owner/workers state remains unreconciled; this review grants no product ref, PR, merge, main, larger composition or whole-PER-016 authority. A later passing receipt would establish only the focused departure-link qualification after complete package compilation, with the initial review's broader limits retained.

No source edits, builds, Go/browser execution, native runs, remote actions, or control reruns were performed by this reviewer. Only this final review file was written.
