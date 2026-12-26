# Snapshot regression source review

These two tests are intended to be added to `cmd/circula` in an isolated checkout
of PR 217 head `3cf876c014c01e33fabee83490677ed7951fe46a`. They do not modify
production source, publish anything, or use real data. No Go or native execution,
installation, or result observation was performed while writing them.

## Assertions and expected results

- `TestOPS217SnapshotMissingSourceReadOnly` requires both fixture paths to report
  `os.ErrNotExist` before the helper call. Correct behavior leaves the source
  absent and returns a non-nil error. On the reviewed source the expected outcome
  is FAIL with `SNAP217_CREATED_SOURCE`, but that marker is emitted only after
  proving that the previously absent source is now a regular file, the helper
  returned nil, and the nonempty destination has a SQLite header, passes
  `PRAGMA integrity_check`, and supports a schema query through a read-only
  connection. The marker records `source_bytes` and `dest_bytes`. A newly created
  zero-byte source is permitted: its existence alone violates source absence
  preservation. This does not assert corruption of database contents.
- `TestOPS217SnapshotExistingSourceControl` creates one synthetic integer (217)
  using `openRaw`, closes the writer, reads the baseline source bytes, snapshots,
  verifies the destination value, and compares source bytes after all database
  handles have closed. The expected outcome is PASS with `SNAP217_CONTROL_OK`.
- Any unexpected fixture, database, validation, or cleanup outcome is fatal with
  `SNAP217_SETUP_FAILURE`; it cannot be mistaken for the targeted reproduction.
- Both tests use `context.Background()` and no wall clock input.

## Reviewed implementation

`snapshotReadOnlyForCheck` in `cmd/circula/db_check.go:316` first tries
`openReadOnly(src)` and `VACUUM INTO`. After a failure it falls through to
`openRaw(src)` and tries `VACUUM INTO` again. `store.OpenReadOnly` uses `mode=ro`;
`store.OpenRaw` omits that parameter. Both use lazy `sql.Open`, so opening the
read-only handle alone does not establish that the source exists. The fallback
does not recheck source existence before the raw open.

Source inspection alone does not establish the SQLite driver's exact on-disk
state when vacuuming a newly created empty database. The test therefore permits
a zero-byte source and records its actual size, while independently requiring a
valid nonempty destination. A nonregular source, a non-nil return, or an invalid
destination yields the setup-failure marker rather than a claimed reproduction.

| Reviewed cached file | SHA-256 |
| --- | --- |
| `cmd/circula/db_check.go` | `fa43f3ace76faf58cfec9b3e80856f86282a40801f8cae63a9dd74b6c848c343` |
| `cmd/circula/schema.go` | `ef030f0932fbd003e229c9e0078a417266dca46671ab5206e50e54640f2b9472` |
| `internal/store/inspect.go` | `8554f19b12a293929fc132760a5e08eabe60d85ecfb06bcb80a63da433f73a7f` |

Reviewed cached source root:
`/workspace/scratch/7b1543290b2c/circula-ops217-review-20261225/source`.
