# Independent divergent-form review

Reviewed December 3 Pacific. **Approved this bounded preservation finding and narrow integration guidance; not a whole-branch merge, source/security approval or runtime qualification.** The unresolved fixture conflict and preserved-regression label mismatch must be reconciled by the recorded owner. Only this review file was written. No product/ref/config changes, Go builds/tests, browser runs or held-policy/future-source review were performed.

## Pinned sources and blob bindings

Base: `9f4062b32abe9431a7361a67b468bd556f1e58bd`. PR149: `1967f180a09f095bcc3ddbaecfcb0d4a18ab0508`. PR151: `6644ba9467383942a71e60d060276a97d663d806`.

Independently calculated all nine Git blob hashes and matched the fetched `sources.json` strings, saved file bytes, content-merge receipt and corresponding mode/type/SHA records in the supplied metadata matrix. All nine are regular `100644` blobs.

| Path | Base blob | PR149 blob | PR151 blob |
| --- | --- | --- | --- |
| `internal/web/templates/leave.html` | `655844304a7fdae974ce99ff41b031b0778270ea` | `ac3478541ca6ff0f295d6087701ae454f95180df` | `655844304a7fdae974ce99ff41b031b0778270ea` |
| `internal/web/templates/terms.html` | `98187f0734f46afdc1bd0d02a8a3943cdfb40a83` | `bf06f2e9665f17cae73fa37d5ffe837579028ff5` | `98187f0734f46afdc1bd0d02a8a3943cdfb40a83` |
| `internal/web/form_decoding_test.go` | `8dcd9bfe1e2f5977e941aa82c5ea3db029277670` | `f72ec9be3c9d401bf8ac880e0d2202b8d536e7be` | `622d4409036fb110e2053c789df6dd2ef3c212cd` |

I also reran **read-only** `git merge-file -p PR151 BASE PR149` for these three inputs, capturing output in memory. Return codes and every output byte match the saved native results: both templates exit 0 with no conflict and equal PR149 exactly; the fixture exits 2 with exactly two conflict regions. No merge output was applied to product source.

## Static behavior and actionable reconciliation

PR151's two templates equal the common baseline; PR149 already supplies the relevant production confirmation correction. Fragment IDs now identify the actual unchecked inputs, conditional `aria-invalid`/`aria-describedby` associates each error with its input, and the error is inside the field container. Wrapping labels provide valid implicit associations. Field names/values, CSRF, terms version/next, export ordering, blockers, escaping and handler/service calls remain unchanged in the inspected deltas. No actionable static production-template defect was established. Remove this already-implemented production fix from the obsolete implementation queue.

The earlier seven-path proposal cannot simply be replayed after integrating149. Its five preserved test files include literal `<label for="f-confirm">` and `<label for="f-accept">` checks, whereas current149 uses implicit wrapping labels without those attributes. This is a concrete static test-contract mismatch, **not a newly executed failing test**. Reconcile deliberately: retaining the prior reviewed explicit `for` attributes on the wrapping labels keeps both semantics and assertions. Do not drop accessibility assertions or blindly reapply old template hunks to manufacture a pass. The unique HTTP/browser regressions still need owned integration and actual execution.

The fixture's two conflicts are confined to one fixture value/identifier plus its matching cookie reference. PR149 reconstructs the original dummy value using `strings.Repeat`; PR151 uses descriptive `sessionValue`. Mechanical normalization of each declaration and its token/cookie references reproduces the entire baseline file exactly: every case, expected status, request field/header and assertion is otherwise unchanged. Preserve one consistent declaration, `s.csrf.Token` argument and request-cookie value. Keeping151's existing descriptive nonsecret fixture avoids reverting to the flagged literal and avoids an unnecessary competing workaround. This is static guidance only: the unresolved marker-containing output is not compilable candidate source, and no Go/gitleaks result is inferred.

## Metadata and qualification boundaries

The supplied three-way classification reports 1,989 unchanged paths, thirty 149-only changes, 191 151-only changes and ten changed differently on both. I checked the 231 changed rows' classifications/counts and their consistency with the advertised source leaf totals. Those rows store exact changed-path identities; the unchanged 1,989 paths are represented by an aggregate, not an archived individual identity list. This is metadata overlap, not proof of ten textual conflicts or a full native repository merge. Only the three file-level merges above were reproduced.

README's corrected matrix-storage boundary is appropriate. Its narrow finding, existing ownership limits, no-runtime statements and requirement for actual integration checks are consistent with this review. The broader ten overlaps—including service, middleware, command and gate files—were not semantically reviewed or resolved here. Earlier 9f/0cb/1f69 artifacts and clean content compositions do not qualify these newer divergent heads.

Before acting, the coordinator must refresh both moving heads, reconcile foreground/global/L9 ownership, preserve both histories and unique changes, resolve all actual overlaps with scoped reviews, reconcile the confirmation labels/tests and regenerate/check the actual candidate's traceability and handoff records. Required exact-head Go/race/browser/security/platform checks and formal applicable reviews remain open. No branch redundancy closure, owner-policy approval, merge authority, deployment or release follows from this evidence.
