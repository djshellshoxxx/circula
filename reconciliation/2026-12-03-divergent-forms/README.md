# Divergent form integration checkpoint — December 3 Pacific

This isolated consolidation review found a new integration blocker. PR149 advanced after the prior preservation receipt; PR151 no longer contains its current source. No product ref, PR status or merge was changed by this lane.

## Pinned sources and ownership

- Main: `c00bcb71084e609853132f874939711e6b8fca15`, unchanged and not newly qualified here.
- PR149: `1967f180a09f095bcc3ddbaecfcb0d4a18ab0508`, ten commits beyond shared ancestor `9f4062b32abe9431a7361a67b468bd556f1e58bd`.
- PR151: draft `6644ba9467383942a71e60d060276a97d663d806`, base mainc00. Compared to current149, it is70 commits ahead and10 behind, with merge base9f. Earlier149 ancestry/preservation findings remain valid only for the old9f source.
- Latest observed exact-source runs: [PR149 Core47067666346](https://github.com/djshellshoxxx/circula/actions/runs/47067666346) and [PR151 Core47066694455](https://github.com/djshellshoxxx/circula/actions/runs/47066694455), both queued. No new runtime pass inferred. PR149's earlier8/9 outcome belongs to old9f only.

Canonical global integration owner remains recorded active/workers_finished=false, and its Windows-local L9 work is unreconciled. Both product branches have concurrent foreground work. This run claimed and releases only `CORE-divergent-form-composition-20261203`; no source or global authority was recovered. PR151's author-decision claims are not independently approved here. Substantive SEC026/GOV021/recovery holds and future-module boundaries remain.

## Complete content metadata and actual narrow text merge

Three nontruncated Git tree responses classify all2220 leaf paths in their union against9f. The saved matrix records exact path/mode/type/blob identities for the231 changed/overlap rows; the1989 unchanged paths are retained as an aggregate, not individually archived identities. These are content metadata comparisons, not merely ahead counts.

| Relationship | Paths | Meaning |
|---|---:|---|
| Unchanged on both | 1989 | Same leaf identities |
| Changed only on149 | 30 | Current151 lacks these current149 identities |
| Changed only on151 | 191 | Preserve current151 changes |
| Changed differently on both | 10 | Needs reconciliation; not by itself proof of a textual conflict |

The ten overlaps are `.github/workflows/release.yml`, `Makefile`, `cmd/circula/commands.go`, `cmd/circula/config.go`, `cmd/circula/serve.go`, `docs/TRACEABILITY.md`, `internal/service/adjustments.go`, `internal/web/form_decoding_test.go`, `internal/web/middleware.go` and `scripts/release-gate.sh`. Their broad source was not reviewed or merged in this lane. Do not discard one side wholesale or close149 as redundant.

Using nine exact fetched files, native `git merge-file -p PR151 BASE PR149` actually ran for three scoped form paths:

| Path | Exit / conflict markers | Result |
|---|---|---|
| `internal/web/templates/leave.html` | 0 / 0 | Clean, result exactly149;151 still has the baseline wrapper target |
| `internal/web/templates/terms.html` | 0 / 0 | Clean, result exactly149;151 still has the baseline wrapper target |
| `internal/web/form_decoding_test.go` | 2 / 2 | Genuine textual conflicts between two independently authored CSRF fixture replacements |

The CSRF conflict is confined to the fixture declaration/token derivation and matching request cookie. The existing151 descriptive `sessionValue` is already nonsecret; preserve a consistent declaration/token/cookie set and every existing case/assertion rather than reverting to the old flagged literal. This is static resolution guidance, not a published resolution or gitleaks/Go execution.

This is a complete metadata classification plus three actual file merges, **not** a native whole-repository merge-tree, composed checkout, candidate commit or qualified integration. Source hashes and outputs are preserved in the archive. Temporary file writes did not touch the original dirty checkout or any Git identity/config/ref.

## Confirmation follow-up: remove obsolete implementation work, retain test qualification

Current149 already publishes the production part of the prepared confirmation fix: fragment IDs on the actual checkboxes, conditional invalid/error-description associations, and the error inside the field. Both controls remain unchecked and implicitly labelled by wrapping labels; CSRF, field names/values, terms version/next and service behavior are unchanged. Do not reimplement this production change from the old seven-path patch.

There is a concrete compatibility detail: the five preserved regression files from the [prior checkpoint](https://github.com/djshellshoxxx/circula/blob/d854e8c1bd0f6258fb40b590bcfc1a15695d1fe0/reconciliation/2026-12-03-provider-preservation/README.md) include literal `<label for="f-confirm">` and `<label for="f-accept">` expectations. Current149 has valid implicit wrapping labels without those explicit attributes. Their addition to149 therefore needs deliberate reconciliation: retaining the previously reviewed explicit `for` attributes preserves both semantics and assertions. Do not treat clean text application of test files as runtime success, blindly apply old template hunks after merging149, or weaken assertions to manufacture a pass. The five test additions remain unexecuted against the final combination; no new failing Go/HTTP result is claimed here.

## Next action and evidence limits

The recorded coordinator must reconcile foreground owners, refresh exact heads/main and compose newer149 into existing151 while preserving both histories and all unique work. Resolve the ten overlaps with appropriate scoped reviews; retain the confirmation runtime regressions and reconcile explicit labels, regenerate traceability/HANDOFF/TODO against the actual combination. Then run required exact-head Go/race/browser/native/security gates and reviews, ordinary serialized merge/protections, and separate resulting-main qualification. PR150's earlier source preservation is distinct from149's newly divergent changes. No redundant PR closure is performed.

Metadata census:182 heads, pages100+82,179 tips unchanged from the prior182-head receipt, three changed (coordinator,149,151), none added/removed. Eight open PRs unchanged, including five held policy PRs. Zero new product branches/PRs/merges. The29 reused historical semantic dispositions and unavailable old-anchor uncertainty remain, with no future/policy source inspection or activation.

No local Go/browser execution occurred: the prior SDK/private worktrees are absent and workspace free space is about227MiB; no unchanged cold SQLite or browser-download retry. Original checkout's seven dirty paths remain untouched. Queued CI is transient, not proof that Core work is complete. UX047/L9 and manual/device/external/locale limits remain partial.

The accompanying source snapshot, content-merge results, complete metadata matrix, census, independent review and manifest preserve this bounded finding. Original provider qualification remains in the prior linked receipt and is not duplicated or reassigned to newer heads.
