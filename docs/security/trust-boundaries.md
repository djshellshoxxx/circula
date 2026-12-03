# Trust-boundary checklist (ARC-010)

Version: 1, 2026-12-03. Specifications: ARC-010 ([05](../specs/05-architecture.md#4-trust-boundaries)), SEC-004, SEC-006,
SEC-009, SEC-010, SEC-013, SEC-015, SEC-020, SEC-022, SEC-023, SEC-024, SEC-027, SEC-028 ([09](../specs/09-security-privacy.md)).

This is the checklist ARC-010 asks for: each boundary TB1 to TB6 of section 4 of the architecture, the controls the table
requires, the code that enforces each, the tests that prove it, and the gaps that remain. It is checked by
`scripts/traceability/trust_boundaries_test.go`: every citation written as the package path, a dot and the function name, in backticks
(the form used in the tables below), must name a function that exists in a `_test.go` file of that package, and every SEC, ARC and
TB identifier must exist. Renaming or deleting a cited test therefore fails the build. The check proves the test exists; that
it asserts the control was read by hand when the row was written. A citation is not an execution result.

Rejected-input fuzz targets assert the same two things: no panic or 5xx, and, whenever the request or command is refused, an
unchanged `testutil.Snapshot` (ledger checksum, audit-event count, checksum of every other table).

## TB1. Internet or LAN to HTTP edge

Untrusted: browsers, API clients, bots. Requirements: SEC-004, SEC-006, SEC-022, SEC-023, SEC-024, ARC-010.

| Control | Enforced in | Tests |
|---|---|---|
| Body size limit | `internal/api/decode.go`, `internal/web/middleware.go` | `internal/api.TestBodySizeLimit` |
| Strict decoding: unknown, duplicate, case-variant, trailing fields refused; media type | `internal/api/decode.go` | `internal/api.TestStrictBodyHandling`, `internal/api.TestPatchRequiresMergePatchType`, `internal/api.FuzzStrictUnmarshal` |
| Form decoding stops at the first error | `internal/web/middleware.go` | `internal/web.TestFormDecodingBoundary`, `internal/web.TestMalformedFormPreservesCreditLimitHTTP` |
| Query, path id and cursor validation | `internal/api/route.go`, `internal/api/cursor.go` | `internal/api.TestMalformedRawQueriesPreserveGuardsAndDoNotConsumeIdempotency`, `internal/api.TestPathIDsRejectedBeforeResourceLookup`, `internal/api.FuzzOpenCursor`, `internal/api.FuzzParseMinor` |
| CSRF on cookie-authenticated unsafe methods | `internal/httpx/httpx.go`, `internal/web/session.go`, `internal/api/auth.go` | `internal/web.TestCSRFRejections`, `internal/api.TestCookieSessionNeedsCSRF` |
| Authentication; credentials not accepted in the query | `internal/api/auth.go`, `internal/web/session.go` | `internal/api.TestUnauthenticatedIs401WithChallenge`, `internal/api.TestCredentialsInQueryRejected` |
| Rate limiting | `internal/api/middleware.go`, `internal/web/ratelimit.go` | `internal/api.TestRateLimit`, `internal/api.TestIPRateLimitUsesTrustedProxyClientIP`, `internal/web.TestDefaultRateLimitsUnchanged`, `internal/web.TestConfiguredRateLimits` |
| TLS in transit: Secure cookies, HSTS, plain http refused off loopback | `internal/httpx/httpx.go`, `cmd/circula/config.go` | `internal/httpx.TestSecureAndHSTS`, `internal/web.TestSecureCookiesAndHSTS`, `cmd/circula.TestPlainHTTPRefusedUnlessExplicit` |
| Security headers (CSP, no-store, framing) | `internal/web/middleware.go`, `internal/api/middleware.go` | `internal/web.TestHeadersAndCookies`, `internal/api.TestSecurityHeadersAndRequestID` |
| Redirect targets constrained | `internal/httpx/httpx.go` | `internal/httpx.FuzzSafeNext`, `internal/web.TestSafeNextRejectsBrowserTricks` |
| Malformed input: no panic, no state change when refused | whole edge | `internal/api.FuzzAPICommandBody` (16 JSON and cursor routes), `internal/web.FuzzWebFormBody` (12 form routes, 4 content types, with and without CSRF) |

Gaps. TLS itself terminates in the deployment (reverse proxy or `cmd/circula/tls.go`); the tests cover the edge's decisions,
not a handshake. `FuzzWebFormBody` signs in as one administrator and posts to 12 state-changing routes; it does not fuzz the
unauthenticated routes (login, register, recover, join), GET query strings, path parameters or headers of the HTML adapter,
and leaves out routes that end the session or network (logout, leave, erase, close, password). `FuzzAPICommandBody` uses a
token principal, not a cookie session. Forwarded-header parsing (`Edge.ClientIP`) has example tests only, no fuzz target.

## TB2. Adapters to domain services

Untrusted: adapter-supplied values. Requirements: SEC-009, SEC-010, ARC-002, ARC-003, ARC-010.

| Control | Enforced in | Tests |
|---|---|---|
| Commands carry an authenticated actor and network id; the domain re-checks authorization | `internal/service/principal.go` | `internal/service.TestAuthorizationMatrix`, `internal/api.TestRouteInventoryMatchesAuthorizationTable` |
| Adapters cannot build the operator (system) actor | `internal/api/route.go`, `internal/web/session.go` | `internal/api.TestNoOperatorScopedHTTPRoute` |
| Domain refuses invalid values: text, amounts, enums, ids | `internal/service/listings.go`, `internal/service/transactions.go`, `internal/service/validate.go`, `internal/domain/money.go` | `internal/domain.FuzzParseAmount`, `internal/domain.FuzzAddChecked`, `internal/domain.FuzzFoldName`, `internal/service.FuzzCSVCell` |
| Malformed command values: no panic, no state change when refused | the service commands | `internal/service.FuzzServiceCommands` (create and update listing, propose, adjustment, credit limit, announcement, dispute, policy change; ledger verified after accepted commands) |

Gaps. `FuzzServiceCommands` fuzzes the free-form fields, amounts and ids of eight commands as one fixed actor per command; it does
not fuzz the actor or network id (authorization is example-tested by the matrix). Refused commands must leave every table
unchanged; after each accepted command `VerifyLedger` (read-only) must report no finding. The remaining commands (membership, sessions, MFA, recovery, export, erasure,
closure) have example tests and no fuzz target.

## TB3. Domain to storage

Trusted side: storage interface. Requirements: ARC-003, ARC-004, ARC-005, SEC-015.

| Control | Enforced in | Tests |
|---|---|---|
| No raw SQL or storage import from adapters | `internal/api`, `internal/web`, `cmd/circula` imports | `internal/api.TestAdaptersDoNotImportStorage` |
| Service and repository interfaces independent of the driver | `internal/repository` | `internal/repository.TestRepositoryServiceAndContractSuiteHaveNoDriverDependency`, `internal/store.TestRepositoryContractSQLite` |
| Constraints in schema: append-only tables, integrity, balance bounds, cross-network references | `internal/store/migrations/` | `internal/store.TestTriggersBlockUpdateDeleteOnAppendOnlyTables`, `internal/store.TestTransactionIntegrityTriggers`, `internal/store.TestBalanceBoundTriggers`, `internal/store.TestCrossNetworkReferencesRejected` |
| Atomic units: a failure leaves no trace | `internal/service/posting.go`, `internal/store/sqlite.go` | `internal/store.TestUpdateRollsBackOnError`, `internal/service.TestAcceptFaultInjectionLeavesNoTrace`, `internal/service.TestReversalAndAdjustmentFaultInjectionLeavesNoTrace` |

Gaps. Storage is trusted, so no fuzz target applies; the schema triggers are tested by example. Fault injection covers accept,
reversal and adjustment, not every write unit.

## TB4. Host to filesystem, backups, configuration

Trusted side: the host administrator. Requirements: SEC-020, SEC-022, SEC-027, SEC-028.

| Control | Enforced in | Tests |
|---|---|---|
| Secrets come from files or the environment, never flags, and are redacted from output | `cmd/circula/cmd_secrets.go`, `cmd/circula/config.go` | `cmd/circula.TestSecretsLoadingAndRedaction` |
| File permissions: the web key is refused when readable by group or others | `cmd/circula/statekey.go` | `cmd/circula.TestWebKeyRefusesOpenPermissions` |
| Backup encryption, authentication and key handling | `cmd/circula/backupcrypt.go` | `cmd/circula.TestEncryptedBackupAndRestoreIntegration`, `cmd/circula.TestBackupCryptBitFlipAnywhere`, `cmd/circula.TestPlaintextBackupRefusedWhenEncryptionRequired`, `cmd/circula.FuzzDecryptContainer`, `cmd/circula.FuzzTamperRejected` |
| Signed backup manifest; restore refuses unsigned or failing backups | `cmd/circula/restore_security.go` | `cmd/circula.TestSignedBackupManifest`, `cmd/circula.TestRestoreRefusesUnsignedByDefault` |
| One writer per database file | `cmd/circula/lock.go` | `cmd/circula.TestLockRefusesSecondHolder`, `cmd/circula.TestOperatorCommandsTakeTheLock` |
| Configuration values parsed defensively | `cmd/circula/config.go` | `cmd/circula.FuzzConfigParseRate`, `cmd/circula.FuzzConfigParsePrefixes` |

Gaps. The host administrator is trusted by definition, so the fuzz targets are limited to parsers of files and values the
host supplies. Permissions of the database file and data directory are not asserted by a cited test (backup file modes are asserted
in `cmd/circula` tests that this table does not cite). Backup encryption at rest is optional (SEC-028 partial).

## TB5. Platform operator to network data (hosted)

Requirements: SEC-013, ARC-008, ARC-009. Status of ARC-008 and ARC-009 is partial in the architecture table.

| Control | Enforced in | Tests |
|---|---|---|
| No operator route in the HTTP adapters | `internal/api/route.go` | `internal/api.TestNoOperatorScopedHTTPRoute` |
| Break-glass: reason, time limit, audit; confined to one network | `internal/service/breakglass.go` | `internal/service.TestBreakGlassTTLClamp`, `internal/service.TestBreakGlassAuditRows`, `internal/service.TestBreakGlassCrossTenant`, `internal/service.TestBreakGlassCannotMakeLastingChanges` |
| Operator reads limited to network references | `internal/service/ops_read.go` | `internal/service.TestOperatorNetworks` |

Gaps. Host-level CLI restore and SQL access remain outside the service (ARC-008). The administrator notification after
break-glass is unverified (ARC-009). No hosted operator plane exists to test beyond these primitives. No fuzz target applies.

## TB6. Member to other networks

Requirements: ARC-007, SEC-015.

| Control | Enforced in | Tests |
|---|---|---|
| Other networks' ids are indistinguishable from missing ones; no cross-network reads or writes | `internal/service/principal.go`, `internal/store/sqlite_*.go` | `internal/service.TestCrossNetworkIdsAreNotFound`, `internal/store.TestCrossNetworkReferencesRejected` |
| Outsiders and non-parties see the same 404 over HTTP | `internal/web/session.go`, `internal/api/auth.go` | `internal/web.TestAuthorisationAndIsolation`, `internal/api.TestAuthorisation` |
| Admin of one network has no reach into another | `internal/service/principal.go` | `internal/service.TestDualControlNonAdminAndCrossNetwork`, `internal/service.TestBreakGlassCrossTenant` |

Gaps. No fuzz or property test generates ids from a second network against every command; `FuzzServiceCommands` and
`FuzzAPICommandBody` use ids of one network only. Isolation of the remaining endpoints rests on example tests and the
network-scoped query style (`TestAdaptersDoNotImportStorage` keeps adapters off SQL).
