# Current repaired-source approval

Source review approved for repaired frozen tree `ea9e4140380d13ebc1757984b7476627cd5a6990`, with no remaining source findings. This current approval supersedes the historical initial-tree approval retained below. No runtime, CSP, product publication or integration approval is implied.

Independent exact comparison confirms that only internal/web/terms_rules_leave_catalog_test.go changed from initial tree `74b2e574e69e4e61e2afecd93beba683931a99ee`. Its entire change is precisely the two previously approved callsite substitutions plus one explanatory comment at each. The fixture strings, all original-body content/escaping assertions, both confirmation helper definitions, global `wantAll`, all six other reviewed files and three preserved files remain byte-identical to the initial frozen revision. Complete known escaped author literals alone are masked; the remaining document still reaches the unchanged corruption guard, so unexpected `%!s(MISSING)` outside that known literal remains detectable. This last property is source reasoning, not a reviewer-executed negative control.

HEAD remains `15733e653554c9d189a1055d4699c44a05ab1b01`. Baseline remains `0377c533f1db4accae936554ff439d76a0f77edb`. The new prepared tree differs from that baseline in exactly seven paths, and from HEAD in exactly those seven plus the three preserved paths. Current worktree bytes, Git blob hashes, SHA-256 values, sizes, mode `100644` and prepared-tree contents were independently reverified for all ten paths. Each preserved path independently matches the baseline bytes. The three preserved paths remain excluded from source-approval scope.

| Current reviewed path | Git blob | SHA-256 |
| --- | --- | --- |
| `e2e/tests/leave-confirm-correction.spec.js` | `0929eda0f595cea2dd925e53ac1a33fd9acf42ac` | `a516aa0160001ff77f18f6a46d7019ad3470a57718f0c563f41dc0e5b3646750` |
| `e2e/tests/terms-confirm-correction.spec.js` | `6226a61e9a2abcf2bfc4e5f032327dda55b212a9` | `09ca0c4604542d6b8bf49a623219a47734c6355a7f8b3eda7ee73972ac22febb` |
| `internal/web/leave_confirmation_test.go` | `40014174ccc25d2865b792326a44127e425d59d8` | `f449db031629e128882b08da91ed6c528783dd1b6f1317ceacee9504f01c893c` |
| `internal/web/templates/leave.html` | `c039b39eff3f5e65bb5ea73f3a8b3561ad3ea789` | `d10083660dfd375344d5235bcbc37acf87403e24a5bd459879dd6affb42c9a9f` |
| `internal/web/templates/terms.html` | `3ead1829823cddea44fcefef0c91e32dceeed695` | `301ee7dc28c46f85c577be173d941b7f44277d9c4e1253c45d547d1a02e7a760` |
| `internal/web/terms_next_test.go` | `60dac9cdfa91589d49d68ef37a7c67a0c03c5791` | `3d77af9952dbd6a0a026aea92234dfa2037b893f1b9e715e8492a4c91129db47` |
| `internal/web/terms_rules_leave_catalog_test.go` | `15442058d4242e3cae5e9425bbeff7e58b891d71` | `c173e7b1388b033ff60e684a89e0c4124b363e8b9d06a87ae330db0f53282d87` |

Current seven-path patch: 28222 bytes; SHA-256 `5cbf5267aa756917d10cc2abcbfc586e9e2f07c9653359ffa0ff9ed8d30cdf08`, independently verified. Writer forward/reverse proof is recorded separately and was not rerun by the reviewer.

Reviewer revalidation used only source/diff reads, in-memory exact-substitution comparisons, identity checks and this report update. No Go tests, build, browser, axe, global setup, native commit or remote mutation was executed. Coordinator runtime results remain separately attributed.

---

# Independent frozen-source review

Outcome: source review approved for the exact seven confirmation-regression paths listed below. No blocking or nonblocking source findings identified. This is source approval only; it is not test execution, browser acceptance, CSP acceptance, product publication, or integration approval.

The writer explicitly froze the seven files before these final checks. The reviewer read the actual templates, both complete browser specs, all new/changed Go test source, the existing HTTP/browser fixture helpers, raw-SQL snapshot helper, current terms/departure handlers, focus script and Playwright config. The reviewer executed no Go tests, builds, browser callbacks, axe scans, default global setup, native commits or remote mutations. Only this review report was written.

## Scope and invariants

The production change consists exclusively of `for="f-confirm"` and `for="f-accept"` added to the existing wrapping labels. Each explicitly targets its contained checkbox, which is valid label markup. Exact comparison with HEAD independently confirms no other production-template byte changed. Stable checkbox IDs, conditional ARIA, error placement, consent defaults, handlers, services, domain logic, API, money and privacy behavior remain unchanged.

The Go assertions meaningfully verify one real checkbox with one stable ID and associated label; fresh and unrelated-error states without confirmation ARIA errors; explicit unchecked consent; error-summary anchors and error descriptions; retained escaped values; safe return destination and external-return rejection; exact current terms version; and renewed consent after stale-version rejection. Refusal checks use the existing independently implemented raw-SQL snapshot, covering audit and all nonvolatile persistent tables. Its documented exclusions are sessions, API-token last-use state and person activity. Departure tests preserve 422 unchecked and 403 invalid-CSRF refusal immutability, export-before-departure placement and form separation, successful departed membership, pending cancellation, retained balances/ledger sequence, and the last-administrator blocker with export access. Existing assertions were strengthened or retained, with no observed weakening.

Both browser callbacks use their own fresh `startInstance`, administrator/member contexts, an open network and zero signup grant. Terms are published after member join, so the existing-member acceptance flow is reached. They perform actual Tab to summary link, Enter to checkbox, Space to select it, and successful submission with 303 response and destination/state assertions. They retain escaped reason/terms text and the intended form controls. Their `finally` cleanup closes contexts and stops each temporary instance. Requiring the helper module does not invoke its exported global-setup function.

These two browser specs invoke no axe scan. The repository Playwright config requests `bypassCSP: true` to permit axe injection; source review therefore supports no CSP acceptance claim. Any coordinator browser/axe result must identify the actual context settings and separately executed checks. The standard global-setup function must remain unexecuted under the parent task restrictions.

## Independently verified frozen identity

HEAD: `15733e653554c9d189a1055d4699c44a05ab1b01`.

Main tree: `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`.

Preserved three-path baseline tree: `0377c533f1db4accae936554ff439d76a0f77edb`.

Whole ten-path prepared tree: `74b2e574e69e4e61e2afecd93beba683931a99ee`.

| Path | Git blob | SHA-256 |
| --- | --- | --- |
| `e2e/tests/leave-confirm-correction.spec.js` | `0929eda0f595cea2dd925e53ac1a33fd9acf42ac` | `a516aa0160001ff77f18f6a46d7019ad3470a57718f0c563f41dc0e5b3646750` |
| `e2e/tests/terms-confirm-correction.spec.js` | `6226a61e9a2abcf2bfc4e5f032327dda55b212a9` | `09ca0c4604542d6b8bf49a623219a47734c6355a7f8b3eda7ee73972ac22febb` |
| `internal/web/leave_confirmation_test.go` | `40014174ccc25d2865b792326a44127e425d59d8` | `f449db031629e128882b08da91ed6c528783dd1b6f1317ceacee9504f01c893c` |
| `internal/web/templates/leave.html` | `c039b39eff3f5e65bb5ea73f3a8b3561ad3ea789` | `d10083660dfd375344d5235bcbc37acf87403e24a5bd459879dd6affb42c9a9f` |
| `internal/web/templates/terms.html` | `3ead1829823cddea44fcefef0c91e32dceeed695` | `301ee7dc28c46f85c577be173d941b7f44277d9c4e1253c45d547d1a02e7a760` |
| `internal/web/terms_next_test.go` | `60dac9cdfa91589d49d68ef37a7c67a0c03c5791` | `3d77af9952dbd6a0a026aea92234dfa2037b893f1b9e715e8492a4c91129db47` |
| `internal/web/terms_rules_leave_catalog_test.go` | `e60d0500709004828c05017ed45a6f282cf52ba6` | `bf5128f1a97896b6e6a2e965c647924ce8cc723956308d2a3200c3bc9aad7129` |

All seven final entries have mode `100644`. The prepared-tree diff from the preserved baseline contains exactly these seven paths. Current worktree bytes, blob hashes, SHA-256 values and tree contents independently match the writer manifest.

| Preserved path | Git blob | SHA-256 |
| --- | --- | --- |
| `cmd/circula/password_denylist_test.go` | `c0c810a2c37b2e6ca5bee80644f2b3de5817b6a5` | `b87a5a18c65e41cae1e3e0d8a20c023f9d7d968f918e7db823876cafd5d50cc5` |
| `e2e/tests/csp-sweep.spec.js` | `3cc9bf26f76330d052a88f592356a5879b6589c6` | `dc7d015127823f0f418e2f850f02b7a02c625422916c5769dd3a8c057ecb2322` |
| `e2e/tests/session-extend-csp.spec.js` | `954c4f3633d074c90ff73aaeb7c37a4ebb216243` | `79a45f32fd9dbc33729dad630004d5bea3f65aa351e87073442005e34ae95838` |

All three preserved entries have mode `100644`; each independently matches its baseline-tree bytes. The prepared-tree diff from HEAD contains exactly the seven reviewed paths plus these three preserved paths. The three preserved changes are excluded from this source approval.

Seven-path patch: `/home/agent/circula-confirmation-20261203/evidence/confirmation-only.patch`; 27874 bytes; SHA-256 `1b6333e4818f637c7efa06c2ba8437f3ed1f4a41e7ac80288dc6c4165950c294`. Its bytes/hash were independently checked; the writer's strict forward/reverse index proof is recorded in implementation.json and was not rerun by this reviewer.

Reviewer validation: read-only source and helper review; exact template substitution checks; exact seven/ten-path tree membership; independent blob/SHA-256/size/tree-byte comparisons; preserved-baseline byte comparisons; `git diff --check` with no output. No runtime behavior or execution result is inferred.

## Repair review after coordinator execution

The initial approval above applies historically to frozen tree `74b2e574e69e4e61e2afecd93beba683931a99ee`; it is not approval of the next source revision. The coordinator reported two failing catalogue test parents in its actual normal Go run, with the other six selected parents and seven subtests passing. The reviewer did not execute that run.

Independent source inspection confirms the cause: existing `wantAll` in auth_catalog_test.go rejects any `%!` in its body argument, while both unchanged catalogue `unsafe` fixtures deliberately include NUL plus `%!`. The newly added structural confirmation-helper calls passed the entire rendered body into `wantAll`, exposing that deliberate author text to its interpolation-corruption guard. Initial review missed this interaction.

The proposed repair is approved in principle: at exactly those two catalogue callsites, pass `strings.ReplaceAll(body, template.HTMLEscapeString(unsafe), "[authored fixture]")` to the respective confirmation helper. The original authored fixtures, original-body content/escaping assertions, global `wantAll`, confirmation helper implementations and production source must remain unchanged. Exact complete escaped-author-literal replacement preserves the entire remaining document for structural checks and corruption detection; it does not strip generic `%!` or hide an unexpected `%!s(MISSING)` elsewhere. This is preferable to narrowing the helper to the checkbox or altering the global guard, because both would remove coverage outside the control.

Final source approval is pending inspection of the repaired diff and independently verified new frozen hashes/tree. Runtime acceptance remains the coordinator's separate responsibility.
