# Bounded next-gap review — PER-017 closure blocker links

Reviewed 2026-12-04, ending 01:34 UTC. Read-only source review; only this report was written. No application changes, tests, runtime, Go commands, setup, integration or ownership takeover.

**One concrete next candidate is established: the network closure preview lists individual blocking transactions as plain text, despite PER-017 importing J7's per-item text-link requirement.** This is adjacent to, and independent of, the qualified voluntary-departure presentation change. It is a presentation gap, not evidence that closure authorization, blocker enforcement, or accounting is absent.

## Requirement and current reachable path

- `docs/specs/02-personas-journeys.md:179` requires J7 blockers to be text links to their items. PER-017 at lines 183–187 imports both J7 error and accessible states. FR-068 (`04-functional-requirements.md:410`) additionally requires a blocker list. GOV-025 (`10-governance-operations.md:307–313`) governs notice, proposal cancellation, freeze, read/export retention and audit; none of those rules needs changing for this candidate. Its normative closure text is also present in practical's differing spec blob.
- An authenticated network administrator reaches `GET /n/{slug}/admin/network` through `adminH` (`internal/web/h_admin_network.go:16–21`; `internal/web/session.go:206–242`). `renderNetworkPage` calls the administrator-only `PreviewClosure` and copies its string blockers unchanged into `networkData.Blockers` (`h_admin_network.go:29–46,73–87`; `internal/service/closure.go:36–49`).
- Actual blocker rows are `disputed transaction <transaction-id>` from network-scoped disputed transactions (`closure.go:13–22`). A dispute awaiting posting remains transaction-disputed. Open proposals are separately counted and cancelled at the closing date; this review proposes no change to that existing behavior or the FR-068/GOV-025 wording discrepancy.
- In an active network with an unresolved disputed transaction, `internal/web/templates/admin_network.html:48–51` renders `<ul class="rows">…<li>{{.}}</li>…</ul>`. It then offers one generic `/n/{slug}/review` link. That queue is useful navigation but it is not a link on each named blocking item. The close form is suppressed while blockers exist. The server separately rechecks blockers before scheduling (`internal/service/closure_schedule.go:99–104`).
- The generic queue really exists (`internal/web/h_disputes.go:112–130`), so this finding is specifically the absent item links; it does not claim administrators cannot eventually find the disputes.

## Destination authorization and acceptance outline

An existing suitable item destination is `GET /n/{slug}/trades/{transaction-id}` (`internal/web/h_trades.go:13–17,269–274`). `GetTransaction` scopes lookup to the network and explicitly permits administrators, including administrators who are not transaction parties (`internal/service/tx_queries.go:18–23,35–53`). The same active-administrator/MFA gate is enforced by `requireAdmin` (`internal/service/principal.go:147–160`); no bypass or added privilege is needed. The disputed trade page already obtains and links its dispute (`h_trades.go:317–320`; `templates/trade_detail.html:25`). This is source-established reachability, not a browser execution claim.

Acceptance for a separately authorized future implementation:

1. With at least two real unresolved disputed trades in one network, each closure-preview blocker retains its identifying text and has its own same-network, keyboard-operable text link to the corresponding authorized item. Following a link as the closure administrator succeeds even when that administrator is not a party. The generic queue may remain supplementary navigation.
2. An actual blocked scheduling submission, including a dispute introduced after an earlier clean preview, still refuses, redisplays the current linked blockers and creates no closure schedule. Include ordinary open/under-review disputes and a posting-pending fixture without changing service semantics.
3. Preserve escaping and safe local URLs; unknown or malformed blocker text stays visible without inventing a target. Preserve network isolation and existing not-found/role/MFA behavior at destinations.
4. Preserve close-form suppression, typed-slug confirmation, reason and notice validation, CSRF, consent/terms gates, last-administrator protections, cancellation notices, ledger balances, audit semantics and retained read/export access. Links are reads; they do not resolve disputes or initiate closure.

No acceptance execution or implementation was performed in this review. Current `TestNetworkCatalogueStateControls` source (`internal/web/policy_network_catalog_test.go:132`) checks the generic queue link; it does not establish the per-item criterion.

## Separate practical line: immutable comparison

Compared `/home/agent/circula-session-focus-browser-20261203/evidence/recovered-main-metadata.json` and `recovered-practical-metadata.json`:

| Line | Commit | Tree |
|---|---|---|
| Main metadata / checkout HEAD | `15733e653554c9d189a1055d4699c44a05ab1b01` | `b0ab3d2a7c74dd771083ae2f57dffbf47e959028` |
| Separately owned practical | `de2887a21769e83e6aa9fbca98e9deb8a8c3d831` | `aea33657413e3b23878afc7ae3a3a5ca282900b6` |

Relevant local files were read-hashed and equal their main metadata blobs. Main and practical contain the following identical blobs:

| File | Shared immutable blob |
|---|---|
| `internal/web/templates/admin_network.html` | `cec2f0d87d16ea05198ab3e58006fd726dc748d5` |
| `internal/web/h_admin_network.go` | `7afec81e0db6c6d698c0c888961e8c524f4f1c80` |
| `internal/service/closure.go` | `9f0c21542c04aa4243d63d703a5f2784de0a9fd1` |
| `internal/service/closure_schedule.go` | `4a2a4c06e884b1897c3a5e8fc53927218a1a253c` |
| `internal/service/tx_queries.go` | `02828c0b18941f295155dee9b80ce6a4146a6660` |
| `internal/service/principal.go` | `39c7334f5a101cf69277bd90a265455c642a41ac` |
| `internal/web/h_trades.go` | `ebd65aaf9f3158e9972fa093cbcd66e08c207c9a` |
| `internal/web/session.go` | `6ec43dac6094d92dee1bcac3d0a3591dab094803` |

The practical personas spec differs (`712e169f96638154990fac3e8750ff87f72381e3`, versus main `730bb9438cf665efbe4c393c2ce209e28d568cb7`). Its exact blob was fetched through the GitHub tool and still explicitly requires J7 item text links and imports them in J8. Practical's governance spec also differs (`41f3e98695935349fe9d3489591476564aaf1524`); its exact blob was fetched and GOV-025's relevant normative text checked. No practical checkout or branch was changed. The shared actual route/template/service blobs show this GET-preview gap cannot already be fixed on that pinned practical commit. No claim is made about later practical work.

## Bounds and ending state

The checkout still ended at HEAD `15733e653554c9d189a1055d4699c44a05ab1b01` with 19 pre-existing modified/untracked application paths. The relevant closure and destination files above were unmodified and matched their immutable main blobs; this report does not identify the dirty overlay as a committed tree. The current voluntary departure decorator/template is separate from `networkData`/`admin_network` and does not repair this closure path.

The administrative removal route was boundedly inspected: `h_admin.go:212–247,281–283` submits to `DepartMember`, while `templates/admin_member_act.html` has no individual blocker list and `refusal.go:278–279` converts blocked errors into joined text. No second candidate is queued here: the exact practical refusal presenter differs and was not fetched or reviewed. This report establishes only the closure-preview candidate above.

Held recovery/GOV-021/SEC-026 work, future modules, previously qualified fixes and global integration were outside scope. Nothing in source comments or documentation is treated as authority to lift holds, choose a writer, or begin implementation. This independent queue preparation makes no Core-completeness, runtime or release claim; the parent’s current PER-016 archive/runtime audit remains separate.
