# Transparent CSSOM reader companion — December 2 Pacific

Prepared/tested in isolation, not published to a product branch or merged. Canonical integration owner remains separately recorded active; no takeover.

## Real gap and bounded correction

Firefox157 normalizes existing `background:none` to `rgba(0, 0, 0, 0)`. The contrast reader exempts `transparent` but treated this semantically identical serialization as a prohibited literal. This is a test-reader defect, distinct from actual mainc00's hardcoded branding colours.

One-path companion `repair.patch` (2279bytes SHA3676903fb80e94a7c6b0b175d4e783205d3d7800269e7b9fde587a5ac8e8993e) against unchanged main/API test source adds a functional regression and normalizes only canonical all-zero RGBA to the already-exempt transparent keyword. Opaque black, alpha0.5 black and gradients containing literal#123456 must still be reported. Existing all-token coverage, dark definitions, pairs, opacity requirements and contrast thresholds remain unchanged. No product behaviour/CSP/escaping/API/domain/policy changes.

Final source blob `af9f8b46d6b1df87da04c39dc5956c078853fbec`, SHA428209d7e38cf1359da14cbb33760fa7ef4f6a82d409f7194d97edb571f68b1c. Applying only this path to prior prepared tree60fee produces `f5900910365664aabd84d3c66d80633fb7517e39`; native index diff confirms only `e2e/tests/contrast.spec.js` changed. Prior API and five-path branding repairs stay intact.

## Actual execution and review

- New real-browser regression failed as expected before correction. Six contrast callbacks:4pass/2assertionfail, exit1. A later redundant geometry/axe step crashed Firefox; raw log retained. This is not a claimed crash fix.
- Corrected actual six contrast callbacks against the same real native HTTP app:6pass/0fail, exit0. Both matrices, token coverage and old/new negative controls pass. Only contrast callbacks were executed in green, not geometry or the full configured Chromium suite.
- Additional mainc00 stylesheet sensitivity attempt exited1 because Firefox crashed during navigation BEFORE the assertion. It is preserved as an infrastructure failure, not semantic proof or an expected assertion failure. No unchanged retry. Opaque/semitransparent/gradient controls passed in the successful six-case run.
- `node --check` and `git diff --check` exit0. No new Go compilation/tests; unchanged prior990web/messages and29focusedrace evidence is reused at its original scope. Installed Firefox157/isolated Playwright1.63 used; actual binary stamp is in receipt. Chromium's absent executable/CDN403 were not retried.
- Independent exact-source review approved; no reviewer execution inferred. Evidence review is recorded separately.

## Next integration step

Refresh canonical PROTOCOL/state and refs; recorded global owner codex-autonomous-01a2318d-20261201/workers_finished=false and Windows-local L9 work remain unreconciled. Only this isolated QA036 task is claimed/released. No product refs/PRs/merges changed.

Compose this ONE-path companion with the existing [five-path branding repair](../2026-12-02-branding-integration-repair/README.md) and previously prepared API correction as appropriate through the serialized recorded owner. Do not reapply older half-patches or redo completed local proof. Exact published candidate hosted gates/reviews/protections, full Chromium/native platforms, ordinary merge and separate actual-main qualification remain required. Current mainc00 is still red in original run46855367811; old91905 proofs are historical. Coordinator branch never merges to main.

Complete metadata refresh180heads100+80:179exact unchanged from preceding snapshot; only coordinator advanced. Five policy-held PRs83/85/86/94/107 unchanged. No new product branch/PR/merge or future/policy source work. Prior29historical semantic dispositions and unavailable-anchor uncertainty retained. Preserve dirty work and all holds/manual/external/locale limits; keep task enabled.
