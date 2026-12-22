# Future feature roadmap — owner direction 2026-12-18

## Scheduling and scope
Difficulty first, essentiality second. Easy isolated improvements may be undertaken only when they do not delay current approved project completion, conflict with workers, introduce architecture changes, or bypass review. All new medium, medium-hard, hard and very hard future work is HOLD until 100% of the existing approved project scope is implemented and qualified against its acceptance criteria. Do not redefine completion to include this backlog. Existing approved requirements and active work remain in scope regardless of difficulty. Do not activate previously held features or alter existing decisions. Reuse existing implementation, reconcile overlaps with PR #163 and existing specs before assigning work. Difficulty and priority are planning estimates, not authorization for new architecture. No implementation is authorized by this document beyond the bounded easy policy.

## Reusable components
Prefer portable Rust libraries with thin standalone CLI adapters where useful; choose the simplest independently integrable form. Ledger verification: other accounting protocols. Threshold authorization: GhostPay, QuietVote, CypherRep, Circula. Encrypted backup/recovery: projects requiring encrypted recovery. Cryptographic audit: Circula, QuietVote, ClassRupted, PatchTrace. Reputation: Circula, CypherRep, P2P-Offramp. Governance: Circula, QuietVote. Reuse existing SDK primitives; no custom cryptography. Version interfaces, isolate dependencies and project-specific policy, test independently, document threat models and licensing compatibility before cross-project integration.

## Security invariants
All privileged actions auditable; exports explicitly authorized and minimized; no direct balance/history rewriting; least privilege; synthetic test data; no new architecture or crypto scheme without approval. Easy dashboard work must use existing authorized data and controls; if new security-sensitive behavior or infrastructure is required, reclassify and defer. Preserve existing release gates and worker ownership.

## Easy — eligible subject to constraints

| ID | Feature | Priority |
|---|---|---|
| E01 | Configuration validation | Critical |
| E02 | Service health diagnostics | Critical |
| E03 | Guided onboarding | Critical |
| E04 | Personal economic dashboard | Critical |
| E05 | Backup health dashboard | Critical |
| E06 | Emergency read-only controls | Critical |
| E07 | Personal privacy dashboard | Critical |
| E08 | Community health dashboard (existing metrics) | Critical |
| E09 | Policy history and comparison | Critical |
| E10 | Dispute dashboard | Critical |
| E11 | Credit exposure dashboard | Critical |
| E12 | Account security centre | High |
| E13 | Marketplace search and filters | High |
| E14 | Membership management | High |
| E15 | Inactive-member management | High |
| E16 | Capacity monitoring | High |
| E17 | Migration preflight | High |
| E18 | Authorized personal export | High |
| E19 | Economic circulation dashboard (existing data) | High |
| E20 | Multi-network dashboard | Medium |
| E21 | Basic wanted listings and saved searches | Medium |

## Medium — HOLD

| ID | Feature | Priority |
|---|---|---|
| M01 | Portable ledger verification engine | Critical |
| M02 | Circula Verify | Critical |
| M03 | Economic policy editor | Critical |
| M04 | Economic policy simulator | Critical |
| M05 | Circula Doctor | Critical |
| M06 | Administrative approval queue | Critical |
| M07 | Automated recovery drills | Critical |
| M08 | Backup management console | Critical |
| M09 | Dispute evidence and appeals | Critical |
| M10 | Secure installation wizard | High |
| M11 | Circula Admin | High |
| M12 | Circula Operator | High |
| M13 | Circula Simulate | High |
| M14 | Circula Migrate | High |
| M15 | Signed software updates | High |
| M16 | Privacy-safe diagnostic exports | High |
| M17 | Privacy-preserving aggregate reports | High |
| M18 | Trade proposals and counteroffers | High |
| M19 | Personal reputation dashboard | High |
| M20 | Economic incentive dashboard | High |
| M21 | Sponsorship management | High |
| M22 | Reviewer conflict detection | High |
| M23 | Security incident dashboard | High |
| M24 | Saved-search notifications | Medium |

## Medium-hard — HOLD

| ID | Feature | Priority |
|---|---|---|
| MH01 | Portable cryptographic audit framework | Critical |
| MH02 | Portable encrypted backup and recovery SDK | Critical |
| MH03 | Circula Recover offline utility | Critical |
| MH04 | Circula Audit | Critical |
| MH05 | External signed audit checkpoints | Critical |
| MH06 | Signed administrative actions | Critical |
| MH07 | Personal ledger verification | Critical |
| MH08 | Independent account recovery | Critical |
| MH09 | Guided audited repair | Critical |
| MH10 | Secure key rotation | Critical |
| MH11 | Fraud and manipulation dashboard | Critical |
| MH12 | Delegated permissions | Critical |
| MH13 | Cryptographic transaction receipts | High |
| MH14 | Circula Receipts | High |
| MH15 | Hardware security keys | High |
| MH16 | Verified community migration | High |
| MH17 | Secure instance migration | High |
| MH18 | Tor and I2P configuration utility | High |
| MH19 | Partial and multi-item trades | High |
| MH20 | Recurring authorized trades | Medium |

## Hard — HOLD

| ID | Feature | Priority |
|---|---|---|
| H01 | Portable threshold authorization SDK | Critical |
| H02 | Distributed operator authorization | Critical |
| H03 | Distributed key recovery | Critical |
| H04 | Compromise recovery workflow | Critical |
| H05 | Portable governance engine | Critical |
| H06 | Cryptographic administrator succession | Critical |
| H07 | Independent privileged-operation verification | Critical |
| H08 | Circula Keys | Critical |
| H09 | Community voting and decentralized governance | High |
| H10 | End-to-end encrypted private messaging | High |

## Very hard — HOLD

| ID | Feature | Priority |
|---|---|---|
| VH01 | Portable privacy-preserving reputation engine | Critical |
| VH02 | Cryptographically verifiable economic manipulation detection | High |

77 work items: 21 easy, 56 deferred. Interfaces and shared libraries overlap intentionally; do not duplicate implementation.
