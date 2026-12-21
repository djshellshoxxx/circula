# Security, red-team and blue-team audit protocol

Status: proposed engineering qualification extension; existing core specifications and release gates remain authoritative. Numerical thresholds are proposed and require calibration/approval.

## Scope and authorization
Only owned isolated Circula test environments, synthetic accounts and explicit scope. No external targets, real user data or production disruption. Independent reviewers must not be sole implementers of reviewed code.
## Comprehensive security audit
Inventory assets, entry points, roles, data flows and trust boundaries. Review authentication/MFA/recovery, session cookies, CSRF, XSS, SQL injection, access control/IDOR, tenant isolation, API tokens, rate limits, secrets, dependency/SBOM, build provenance, backup encryption, migration, audit integrity, privacy leakage, cryptographic key lifecycle, FHE/ZK parameter pinning, replay, economic authorization, reward caps and denial of service. Use static analysis, dependency advisories, secret scanning, manual code review and dynamic tests. Review cryptographic assumptions with qualified specialist; no custom primitives.
## Red team
Construct authorized adversarial scenarios: member attempts cross-network access; colluding accounts seek duplicate rewards; stale approval races policy activation; malformed proof seeks unauthorized action; compromised test device attempts revoked-key use; saturated crypto queue threatens ordinary trade. Record preconditions, expected control, observed outcome, minimal reproducible evidence and impact. Stop at proof of failure; no persistence or real data extraction.
## Blue team
Independently validate preventive controls, detection, triage, containment and recovery. Exercise reward pause, credential revocation, queue isolation, backup restore, audit verification and incident communication. Measure detection/containment/recovery time against operator-approved targets. Logs must not contain secrets, plaintext private messages or unnecessary identifying metadata. Verify alerts are actionable and false positives documented.
## Purple-team closure
Map each red scenario to blue control and regression test; fix root cause; independent retest on exact candidate. Severity considers exploitability, financial impact, privacy and tenant scope. Critical/high unresolved findings block affected activation. Example: duplicate nullifier race succeeds once only; second attempt rejected and auditable without exposing witness.
## Do / don't / limits
DO use scoped authorization, least privilege and sanitized evidence. DON'T attack external services, disable security to pass tests, publish sensitive exploit artifacts or claim audit guarantees safety. Automated scanners miss business logic; professional independent crypto/security review remains necessary.
