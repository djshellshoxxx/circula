# Independent source-only review
Reviewer: /root/main_mfa_prep_review. Connected GitHub reads only; no filesystem, compiler, formatter, test, browser, CI execution or remote mutation.

No blocking source finding. Bounded source-preparation approval only for proposal41fb40a1719ed0d9289236dc06d33be0bf5fcd44, soleparent34d84068dde5e1b831eddbf4f52243cbcb4f46f2, treed27534119fbcdc5fd7c3a051aebe009d03dcf0ec; exactly render.go (+8/-1) and mfa_departure_blocker_test.go (+56).

render.go copies the existing c.isAdmin service capability, which GetNetworkAccess resolves via requireAdmin including membership, role and configured MFA. No new authority calculation or authorization bypass. Fallback applies only to exact last-admin blocker, includeAdmin and nonempty slug. Slug validation is inherited from request/network resolution, not newly performed by BlockerLinks. Strict disputed UUID mapping and unknown escaping remain unchanged.

lastAdminGuard emits this blocker only for an active administrator. Under current reviewed service rules, the missing administrative capability in this state is required MFA. Existing enrolment GET is under s.auth, renders the current-password prompt and does not begin enrolment or grant capability. Normal existing last-admin HTTP control gets CanAdmin=true during render and retains its admin-members destination. Other five existing subtests preserve disputed/closure/escaping/suspended coverage.

New test reuses the seeded store, injects RequireMFAForAdmins through the existing configuration, and replaces the handler consistently. Imports/helpers/types/cleanup/Go syntax appear consistent; no obvious formatting defect by inspection. Baseline plus only new test should fail at the fixed wrong-enrolment-href assertion. GREEN must additionally reach enrolment/password prompt at extracted URL and retain subsequent admin403. Future anchored selection of new top test plus existing blocker-link test should yield seven named records, including five existing subtests. All are source-derived expectations, not execution.

Every new failure message is fixed text. Existing login/request helpers can print response bodies on unexpected fixture failures: future raw output must remain private until strict permitted-shape validation, with only approved hashes/counts/coordinates published on unexpected failures.

No MFA defaults, policy, departure guard, route, ledger or service permission change. No adoption of DEC007 and no full PER016/FR014/SEC007 compliance or formal approval claimed. Native validation remains required.
