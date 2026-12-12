# Independent amount review
Reviewer /root/pr166_amount_review, source-only at PR head b06dc413b7328153b424ed3006e42683db4b970b (tree identical to current main).

No concrete introduced production defect identified. Existing decimal Mode bindings: listing_form.html:10, listing_edit.html:7, setup.html:19–20, shared base.html:63–68. Changed hints preserve empty-removes-price and zero-for-none semantics.

New ux023_listing_setup_inputmode_test.go:113–157 checks create/edit price, both setup amounts, setup-secret branches and injected errors using precision2/direct template rendering. It does not exercise HTTP validation, real precision refusal, mobile keyboards or parsing/posting. Discovery at18–76 is a name heuristic over rendered inputs, not all future semantic amount fields. UX023 status wording should be read within these bounds.

Invitation reviewer /root/pr166_invitation_source independently read current relevant blobs and found the web global URL-stripping oracle gap (P2), API unasserted unknown baseline (P3), and overly broad no-echo status wording (P3). Root fetched both complete new adapter test files and independently confirmed the source logic. No current production disclosure or native result established.

Invitations: six token conditions; outsider service refusal/terms equality, API404/not-found/selectedheader/body equality, web final-page/header equality and authenticatedPOST422/genericwording, zero outsider memberships. Important limits: redirect-following web helpers; anonymousGET lacks pinned expectedstatus/content; no anonymousPOST; one outsider/default network; no publishedterms/exactexpiry/concurrency/timing/fullstatesnapshot; service compares detail-array lengths only. Existing-member idempotency differs deliberately.

Invitations source bindings:
API test222b5467fadb92e5aab40f7aa560dd23fc1be41b; service test09e7e3443aa0c1b7803bf1b00af26e120a127d6f; web test18d04d23ac79ff37ca09849af7f8ea42014dd681; security spec0fb1c50f1676e237b04ba93b4ad83cc39bd4d39d.
Existing join.go000f386a111d3d356c95790beae2af80b9a1edbc; gov_terms.go0b350ec58d5446138155e36822532db3252dddcd; web h_auth.go3dd45025de506c7245641bd2578894da94362d41; api h_ops.go86a7ace64c05712a7d8bde8d08966383aae3f940; api respond.go03c0d21ac9b5cb2be744c3e399901261d1cc2b95.

No execution, files, setup, remote mutation, SMTP, deployed testing or formal approval. Report is root-preserved synthesis of returned reviewer text, not an original native artifact. Final report-bound cross-review follows below.

Final independent cross-review by /root/pr166_amount_review fetched pinned main web/API tests and confirmed both false-negative paths and P2/P3 coverage classification. No current production leak, introduced handler defect, runtime/native execution or final publication-byte inspection is claimed. Failed Mac result/global ownership remain unchanged.
