# Capacity-observation duration audit

A separate partial-fixture regression reproduced a declaration-validation gap in the unfinished passive verifier. Its command receipts already require finite nonnegative durations, but capacity-observation records were accepted without checking their `seconds` value.

Seven guarded Python methods exercised valid durations 0, 0.01, 2.5 and 900 seconds, eleven invalid cases, and the still-unbound launch contract. The original produced eleven assertion failures across invalid-case subtests, zero errors; the separate repaired copy passed all seven methods with zero failures/errors/skips/forbidden actions. Repeated original/repair runs are the same seven methods. Original failing and repaired passing scripts/stdout/stderr are preserved privately.

[duration.patch](duration.patch) adds one line requiring a numeric (excluding booleans), finite, nonnegative duration. The candidate remains UNADOPTED and lacks independent review. Original SHA-256: `d085d1f20ecee738ad35258a7895ad88d68d0166c69960e06290fd183fa12986`; candidate: `f4ced9ded70d20cef370bbabff1344c84ec1717d8f9df2fa25ecb10a6a35d698`. Removing the one inserted line exactly restores the original.

No upper bound of two seconds is imposed by this repair: the controller's native vm_stat subprocess timeout and its elapsed observation/capture overhead are separate. Accepting a finite declaration does not measure elapsed time, attest authenticity or prove any native resource guarantee. The NaN/Infinity cases exercise Python JSON-decoder behavior; other invalid cases are ordinary JSON values.

All fixtures are partial synthetic observation records. No native-success artifact, Go/SDK/native execution, workflow registration or OPEN request was created. Original 20 unfinished-review files and all 124 writer pins remain unchanged at the checked boundaries. Their worker remains UNRECONCILED; no ownership recovery, launch-envelope approval or global/source integration authority is inferred.

Claim `8978ef71c9b155b1b00b995f45a2642b5c2f89c1` continued the explicitly released isolated snapshot-audit scope. [Prior status-label finding and preservation](../README.md) remain applicable and unadopted. This supplement changes neither prepared source tree 5ee nor its held launch. Main and PR #216 remain unchanged; no product branches, PR mutations or merges occurred. Actual original native qualification and independent repair/envelope review remain required.

Python 3.12.16 standard library was ready; no extra packages were needed. Full source and failing/passing RAW stay private; public reports are preparation evidence only.
