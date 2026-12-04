# Isolated PER-016 departure blocker link qualification

Preparation for one readonly hosted Linux job. This document is a driver contract, not an execution result. No Go package compilation, HTTP test, native race test, or main qualification is claimed by creating these files.

The source checkout is exact main `15733e653554c9d189a1055d4699c44a05ab1b01`, canonical tree `b0ab3d2a7c74dd771083ae2f57dffbf47e959028`. The accepted prior seventeen-path preparation is tree `f1eed0594aae933660876dd8f1b7d1182169a5a4`. The root supplies immutable patches, strict full-checkout composition, and `source-manifest.json` before publication. The coordinator branch is QA/evidence only and must never merge into main.

## Frozen manifest contract

- `head`, `main_tree`, `prepared_tree`, and `package` must match the pinned source and canonical web package.
- `red_tree` and `green_tree` are distinct full Git tree IDs. RED is the prior preparation plus immutable new/updated test source; GREEN adds only the reviewed production departure-link presentation change.
- `test_selection` lists unique top-level `Test...` names. The driver builds one anchored exact-name selection. `expected_name_counts` maps every parent/subtest full name to exactly `1`. No unexpected, duplicate, missing, skipped, or extra named case is accepted.
- `red_fail_names` lists every expected failed parent and leaf. `red_assertions` maps each expected failing assertion leaf to `{marker, count}`. A marker is an exact complete safe assertion message, not a substring. Every failing parent must have a declared assertion descendant. GREEN requires every named case to pass.
- `test_path` is `internal/web/departure_blocker_links_test.go`; `test_sha256` binds it. `frozen_tests` also binds `internal/web/terms_rules_leave_catalog_test.go`. Both test postimages remain identical across RED/GREEN.
- `format_paths` is exactly the ordered list `internal/web/h_gov.go`, `internal/web/departure_blocker_links_test.go`, `internal/web/terms_rules_leave_catalog_test.go`.
- Composition's patch identities and expected trees are checked by the separately reviewed `compose.py`; runtime source snapshots use strict complete native Git trees, never missing-object qualification.

## Intended native execution

The job uses native Ubuntu 24.04, official Go 1.26.11, CGO enabled, `GOWORK=off`, the inherited HOME/cache/checksum database, and one serial expensive build lane. Each build explicitly binds its Git directory and work tree and uses `-buildvcs=true`. Runtime fixtures have inherited Git selectors and the denylist child marker removed. Build metadata verifies the canonical web test package, exact Go version, native OS/architecture, CGO, race mode, Git revision, and modified source state.

The driver first composes RED, compiles the complete web package normally, and executes only the manifest's anchored focused tests. GREEN composition is unreachable until the exact expected semantic assertion RED is fully validated. GREEN then checks formatting, compiles the complete web package normally and with `-race`, executes the same named cases once in each mode, and runs web-package vet. Whole source, real Git metadata, frozen tests, and QA files are guarded before/after; a whole-source snapshot also follows each compilation.

Each subprocess owns a new session and a bounded deadline. Only its own process group receives TERM/KILL, with absence checked. Driver/step/job bounds are 50/52/60 minutes. The private runtime is an exclusive mode-0700 directory whose device/inode/type/mode is checked before cleanup. Only top-level `PUBLIC-*.json`, `.jsonl`, and `.log` files are uploaded; no binaries, SQLite state, private raw captures, caches, or runtime directories are uploaded.

## Diagnostic privacy and evidence limits

Unexpected fixture failures can print a response body and CSRF fields through existing helpers. Raw focused test stdout/stderr therefore stays inside the private runtime until complete expected-outcome validation. Public failure diagnostics contain fixed classification, hashes, byte counts, and command receipts. A failure-only extractor inspects at most the first 1 MiB of private stdout and emits only manifest-known test action counters and up to 64 known web Go basename/line coordinates; it never copies assertion or response text. These coordinates are candidate markers, not proof of failure causality. Extraction errors produce a fixed unavailable classification. Raw JSONL is published only after every named result/package frame matches, no runtime/race/incomplete-test marker appears, and every output line is either ordinary Go test framing or an exact declared safe RED assertion. GREEN cannot publish assertion/log diagnostics. No automatic assertion relaxation or unchanged rerun is part of this driver.

This selection does not execute the default browser global setup, shared seed, held signal/recovery tests, or future-module routes. Any actual success will qualify only this reviewed departure-link correction and sampled preserved behavior after complete web package compilation. It will not establish whole-suite, browser, screen-reader, Windows/macOS, current-main, larger-candidate, formal-review, deployment, or whole-PER-016 completion.
