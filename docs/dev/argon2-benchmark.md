# Argon2id benchmark (SEC-001, DEC-006, DEC-065)

**DEC-006 decided by the owner on 2026-12-03.** The minimum supported hardware is a virtual server with **one vCPU and
1 GB RAM**. The parameters aim for about 250 to 500 ms per hash on it, keeping 64 MiB of memory while peak hashing
memory stays small next to 1 GB. The measurement that set the parameters is in
[DEC-006 benchmark](#dec-006-benchmark-on-one-vcpu-2026-12-03) below. It was taken on one vCPU of a cloud host, which
stands in for that server; re-run the procedure on the actual server before a release and record it here.

## Re-run on the minimum server (release gate)

`scripts/argon2calibrate` measures the product's Argon2id cost for t from 2 upward, using the product's own memory,
lanes and key length (`service.DefaultArgon2Params`), and prints the DEC-006 recommendation: keep the current t when
it is inside 250 to 500 ms, otherwise the smallest t inside it. It also times two hashes at once, the most the product
admits. Build a static copy and run it on a one-vCPU, 1 GB server with nothing else running:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o argon2calibrate ./scripts/argon2calibrate   # or GOARCH=arm64
./argon2calibrate -runs 9
```

Record the output below with the server's provider and plan. If the recommendation differs from the default, change
`DefaultArgon2Params` and `TestDefaultArgon2ParamsMatchBenchmarkDoc` together and update this page.

## Parameters in use

`service.DefaultArgon2Params()` (`internal/service/password.go`), not overridden by `circula serve`:

| Parameter | Value |
|---|---|
| Algorithm | Argon2id, version 19 (`golang.org/x/crypto/argon2`) |
| Memory | 65536 KiB (64 MiB) |
| Time (passes) | 6 (3 before 2026-12-03) |
| Parallelism (lanes) | 2 |
| Key length | 32 bytes |
| Salt length | 16 bytes, random per password |

Each hash is stored as a PHC string (`$argon2id$v=19$m=65536,t=6,p=2$...`), so verification uses the parameters recorded
with the hash and the defaults can change later without a mass reset. `TestDefaultArgon2ParamsMatchBenchmarkDoc` fails when
the defaults change without this page.

## How to run

```sh
go test ./internal/service -run NONE -bench Argon2id -benchtime 20x -count 3 -benchmem
```

- `BenchmarkArgon2idHash`: one hash (registration, password change, reset).
- `BenchmarkArgon2idVerify`: one verification, the cost of every sign-in attempt. Unknown logins verify against a dummy
  hash of the same cost (SEC-005), so failed and successful attempts cost the same.
- `BenchmarkArgon2idVerifyParallel`: raw verifications on every CPU at once (`GOMAXPROCS` goroutines), using an isolated
  test admission scope with one ticket per worker. Its ns/op is wall time divided by completed verifications. It measures
  the cryptographic primitive, not application sign-in throughput or the production admission limit.

The application now admits at most two password-work operations per process, with no queued waiters. A password change
keeps its one admission across verification and replacement hashing. See [password-work admission](password-work-admission.md)
for the shared backup/startup coverage, cancellation behavior and historical-PHC compatibility. This is an operation-count
bound; hashes with historical parameters can require more memory than the current 64 MiB default.

## Measured on the build machine (2026-11-04, previous parameters t=3)

Machine: KVM virtual machine, `lscpu` model name `Intel(R) Xeon(R) Processor @ 2.10GHz` (family 6, model 207), 4 vCPUs
(1 thread per core), 16 GiB RAM, Linux 6.18 x86_64; `go1.26.10 linux/amd64`, `GOMAXPROCS=4`. Shared cloud host, so the
spread between runs is large.

| Benchmark | Run 1 | Run 2 | Run 3 | Memory per op |
|---|---|---|---|---|
| `Argon2idHash-4` | 164 ms | 133 ms | 124 ms | 64.0 MiB |
| `Argon2idVerify-4` | 120 ms | 187 ms | 131 ms | 64.0 MiB |
| `Argon2idVerifyParallel-4` | 223 ms | 216 ms | 198 ms | 67.2 MiB |

Reading:

- One sign-in costs about 120 to 190 ms of CPU and 64 MiB of memory here, within the common 0.1 to 1 s guidance for
  interactive logins.
- Parallel verification in this historical primitive benchmark was slower per operation than serial (about 200 ms
  against 120 ms): each verification already used two lanes, so four at once oversubscribed the four vCPUs and competed
  for memory bandwidth. The four-worker benchmark completed roughly five verifications per second with about
  `GOMAXPROCS x 64 MiB` of simultaneous hashing memory (256 MiB here). These pre-admission measurements do not establish
  the current application's throughput or memory ceiling. The process admission bound complements the unchanged
  per-login throttle and sign-in request limits (SEC-006, `rate-signin-*` settings).
- On smaller hardware (for example a single-board computer with 1 to 2 GiB RAM) the memory term matters more than the
  time term. The owner chose the hardware on 2026-12-03 (next section).

## DEC-006 benchmark on one vCPU (2026-12-03)

Machine: KVM virtual machine, `lscpu` model name `Intel(R) Xeon(R) Processor @ 2.30GHz`, 4 vCPUs and 16 GiB RAM, of
which the run used one vCPU: `GOMAXPROCS=1 taskset -c 0`, `go1.26.11 linux/amd64`. Other work ran on the remaining
vCPUs, so memory bandwidth was shared. Command:

```sh
GOMAXPROCS=1 taskset -c 0 go test ./internal/service -run NONE -bench 'Argon2id(Hash|Verify)$' -benchtime 20x -count 3 -benchmem -cpu 1
```

| Passes (t), 64 MiB, p=2 | Hash, 3 runs | Verify, 3 runs | Memory per op |
|---|---|---|---|
| 3 (previous default) | 154, 144, 156 ms | 149, 144, 143 ms | 64.0 MiB |
| 5 | 230, 246, 244 ms | 251, 241, 238 ms | 64.0 MiB |
| **6 (new default)** | **294, 263, 263 ms** | **282, 280, 311 ms** | 64.0 MiB |

Decision:

- t=3 costs about 150 ms on one vCPU, below the 250 to 500 ms target. Time grows linearly with t, so t=6 (about 260
  to 310 ms) is the smallest value clearly inside the target; t=5 sat on its lower edge. A server up to about 1.6 times
  slower than this vCPU stays inside the target.
- Memory stays at 64 MiB. The process admits at most two password operations at once, so peak hashing memory is
  128 MiB, about an eighth of 1 GB.
- With two admitted operations of about 300 ms, one vCPU completes about six sign-ins per second. Sign-in rate limits
  (SEC-006) bound what an attacker can make the server spend.
- Hashes written before this change keep t=3 and still verify (the PHC string records the parameters). Until such a
  password changes, a wrong password for that account answers about 150 ms faster than an unknown login, which uses
  the new cost (SEC-005). No release had been published when the parameters changed, so no released installation has
  such hashes. A correct sign-in now replaces a hash whose stored parameters differ from the current ones
  (`rehashOnLogin`, SEC-001), so the gap closes after each person's next sign-in. The upgrade reuses the sign-in's
  admission slot, replaces only the hash that was verified, revokes nothing, is not audited (no credential changes),
  and never fails the sign-in.
