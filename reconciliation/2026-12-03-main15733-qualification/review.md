# Independent Windows denylist test-lifetime repair review

**Approved the narrowly prepared test-only repair on static inspection; no blocking correctness or coverage issue found. This is not a Windows/runtime pass or actual-main qualification.** Only this review file was written. No Go/test/browser execution, product/ref/config mutation, held implementation review or authority transfer occurred.

## Observed failure and exact change

Original Windows log checks out main `15733e653554c9d189a1055d4699c44a05ab1b01` and executes uncached NONRACE `go test -count=1 -timeout=20m ./...`. It records the expected malformed-list lookup/refusal log, then `TestPasswordDenylistFailsClosed` fails in TempDir cleanup because pwned.txt remains in use. The cmd/circula package and whole command exit1. This is an actual cleanup failure, not a new fail-closed assertion failure. The captured helper explicitly opens its list for the process lifetime and exposes no close operation through the returned predicate.

Prepared patch changes only cmd/circula/password_denylist_test.go: add os/exec and time imports; move this one test's fixture ownership to a parent invocation and run its existing checker/damage/assertion body in a child of the same test binary. Independently verified the entire original body from `denied, err := passwordDenylist(path)` through function end is byte-identical. All preceding tests/helpers are unchanged apart from the two imports, and the exact unified diff matches repair.patch.

| Item | Identity |
| --- | --- |
| Original test blob | `27118d62013a710689dd8b3289c03a78e758b2e7` |
| Prepared test blob | `c0c810a2c37b2e6ca5bee80644f2b3de5817b6a5` |
| Patch | 1493 bytes; SHA-256 `04d227e90ca224047e80465fa55544ff15eacb061f0785c57e998c7c879915f5` |

## Process and assertion boundaries

The parent creates the same valid digest-list fixture using its TempDir, supplies its path through a dedicated marker variable, and launches the same executable with an anchored exact test name. The child bypasses parent spawning and performs the original before-damage acceptance, same-size corruption and after-damage refusal assertions. No assertion, condition, helper production behavior or expected error is relaxed. Executing the same binary also retains its build/race instrumentation; this does not itself establish any race execution.

CombinedOutput waits for the child and reports nonzero exit/output as a fatal test failure. A context derived from t.Context with a one-minute bound prevents an indefinitely hanging child. Normal return, assertion failure or timeout all reap the child before parent return/TempDir cleanup; process termination releases the child's process-lifetime file handle. The child creates no TempDir for that open file, so it does not attempt its removal before process exit. The command uses no shell, and the marker prevents recursive spawning under the normal clean parent invocation. The path is a synthetic fixture, not product configuration.

The one-minute child budget and actual Windows handle release still need execution on the published candidate. This remedy addresses the observed test's lifetime mismatch; it does not prove every other denylist opener or cleanup in the complete suite is qualified. There is no production close API/authentication/configuration change and no basis to infer default denylist behavior, owner approval or full-Core completion.

Preserve the original Windows failure; require focused execution and complete applicable exact-head Windows/full CI before calling the repair verified, followed by separate resulting-main qualification under existing ownership. Other job conclusions and pending macOS state were not independently qualified in this scoped review. No green runtime result is claimed.
