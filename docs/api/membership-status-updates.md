# Conditional membership status updates

Implementation checkpoint: this guide describes the membership conflict-protection change on codex/complete-api-features. Qualification is recorded in the [implementation checkpoint](../plans/api-membership-preconditions-2026-12-01.md).

An administrator first reads GET /api/v1/members/{id} with the same credential and X-Network context used for the status action. Keep the response's complete ETag header, including quotation marks. The member detail is still subject to the existing visibility rules; administrators can read pending, suspended and departed memberships in their network.

Send that value in If-Match when posting to /api/v1/admin/members/{id}/approve, /deny, /suspend, /reinstate or /remove. Each action also requires an Idempotency-Key. Suspension and reinstatement require a reason. Removal requires a listed reason_code; the other actions reject that field.

For example, after reading a member with ETag "revision-from-the-server":

~~~http
POST /api/v1/admin/members/{id}/suspend
Authorization: Bearer YOUR_TOKEN
X-Network: YOUR_NETWORK
Content-Type: application/json
If-Match: "revision-from-the-server"
Idempotency-Key: YOUR_UNIQUE_COMMAND_KEY

{"reason":"Membership review requested"}
~~~

A successful response contains the updated member and its new ETag. A lost response can be retried with the same key and body: while the existing replay record is retained, the response body and ETag are replayed without another membership change or audit event. That ETag belongs to the original response; read the member again before a different command. Existing replay retention and restart limitations still apply.

A missing If-Match returns 428 precondition-required. A stale or weak ETag returns 412 precondition-failed with no membership change or action audit event. Read the member again, review the intervening change, and retry the intended action with the current ETag. Failed preconditions leave the idempotency key reusable.

The service compares the revision inside the same database transaction as the update. Web and service writers therefore participate in conflict protection even though those existing entry points can still make unconditional changes.

If-Match: * explicitly requests existence checking instead of version checking. It can proceed when the membership changes between the initial read and the write; all authorization, membership-transition, last-administrator and governance rules still apply. A list of strong ETags is accepted when one matches the current version.

For compatibility, a member can also call the remove endpoint with their own member id to depart voluntarily. The same If-Match and replay rules apply, while administrator removal reason codes are not required for that alias. POST /me/membership/departure keeps its existing contract.
