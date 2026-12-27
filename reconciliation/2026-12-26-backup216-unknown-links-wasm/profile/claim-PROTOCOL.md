# Circula coordinator state

This dedicated state branch is not product code and must never merge into main.
Read state.json from the current remote head before claiming work or integrating.

## Atomic cooperative ownership

An update must be a new commit with exactly the observed state commit as its sole parent. Publish only a normal non-force fast-forward push, or an expected-SHA guarded update with force=false. A rejected push is lost ownership: re-read and reconcile, never force. Competing children of one state commit cannot both fast-forward. Initial branch creation must reject an existing ref.

Only the active owner may renew/release or publish/merge its recorded tasks. A timestamp alone does not expire ownership. Recover an interrupted owner only after confirming the recorded run/workers finished and reconciling published/local work; preserve the prior checkpoint. A release records idle status and explicit pending next actions.

All participating Circula core schedule invocations must use this protocol. It is cooperative and does not prevent unrelated human writes; refresh actual main/head immediately before a normal guarded merge and requalify affected behavior on movement. Respect enforced repository protections. Never treat this branch as authority to override policy/future-module holds or another worker's recorded ownership.
