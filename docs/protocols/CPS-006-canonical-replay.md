# CPS-006 supplement — canonical controller replay
Draft recovery from internal/econ/controller.go at 29a2a2714bf426e642245fa445b905baaa4a36a9. No activation.

## Validation
Step cap 0..10000; deadband 0..1000000; 1 <= alpha numerator <= denominator <=1000; warmup and cohort >=1. At least one category; IDs nonempty, <=64 bytes, strictly ascending by byte order. Direction +/-1; target 0..1000000; gain 0..50000; 1 <= lower <= upper <=50000. If step cap positive, lower >= ceil(10000/stepCap). Guardrail names nonempty. State version equals policy version; category count matches; each category exists, weight within bounds, windows nonnegative. Snapshot window string nonempty; every observation value 0..1000000 and cohort nonnegative. Source does not validate date syntax or window progression here.

## Canonical hash
SHA-256 over concatenated bytes. I(x) = eight-byte big-endian two's-complement bit pattern; unsigned version uses same 64 bits. S(x)=I(byte length) then raw string bytes. F(x)=I(1 if true else 0).
Order:
1. S("econ.input.v2"), I(version).
2. I(step cap), I(deadband), I(alpha numerator), I(alpha denominator), I(min windows), I(min cohort).
3. S(window end), F(paused).
4. For each category in policy order: S(ID), I(target), I(direction), I(gain), I(lower), I(upper), I(guardrail count), S(each guardrail in supplied order).
5. Within each category immediately append I(prior weight), I(previous error), F(has previous), I(windows), F(observation present), I(observed value), I(cohort). Missing observation encodes zero value and cohort.
6. I(number of true breached names), then S(each true name sorted by byte order).
Output lowercase hexadecimal digest. No category count prefix in current implementation. Do not add one without version change.

## Review findings (not fixes)
Unknown observed categories are validated but not hashed; false breach entries are omitted. Therefore digest identifies effective encoded inputs, not every possible snapshot field. WindowEnd is only checked nonempty; repeated or out-of-order windows must be prevented by production scheduler/persistence. Guardrail names may repeat; ordering changes hash. Review whether these semantics should be normative before adoption. Prior error range is not explicitly validated; checked arithmetic behavior and extreme state values need vectors. Candidate hash is not authorization or signature.

## Qualification
Require byte-level fixtures, Unicode byte ordering, negative values, uint64 version boundaries, absent vs zero observation, guardrail ordering, unknown observation behavior and replay sequencing. No Go execution was claimed at the initial recovery checkpoint. Later bounded explicit Go adapter replay, including persistent multicategory fixtures, is recorded in [MACHINE-READABLE.md](MACHINE-READABLE.md); the reduced-toolchain isolated module does not establish required-toolchain repository qualification or activation approval.
