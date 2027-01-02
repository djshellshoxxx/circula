# Portability log

One small, behaviour-preserving change per entry toward simpler, more efficient, more portable modules. Each entry records baseline and after checks.

## 2027-01-02 05:45 UTC: internal/store credit-limit witness reader

- **Module:** `internal/store` (`sqlite_credit_limits.go`, credit witness row scan).
- **Change:** the nullable `limit_override` column now goes through the package's existing `ptrInt` helper inside the `PostingCreditCheck` literal, next to `LimitOverrideUntil: ptrTime(until)`, replacing a hand-written 4-line `if override.Valid { ... }` block.
- **Why simpler / portable:** one way to turn `sql.NullInt64` into `*int64` across the store; fewer branches to read; no behaviour change (`nil` when NULL, copy of the value otherwise).
- **Lines:** +1 / -5 (net -4).
- **Baseline (main `2eca58e`):** `make build` ok, `make vet` ok, `make fmt-check` ok, `make test` 23 packages ok, 0 FAIL.
- **After:** same commands, same result: build/vet/fmt ok, `make test` 23 packages ok, 0 FAIL.
- **Commands:** `make build && make vet && make fmt-check && make test`.

