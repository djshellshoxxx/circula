//! CPS-014 service-layer export authorization. Supply trusted facts resolved
//! for the same principal and network at each stage. Never deserialize authority
//! from a request. A failed repository lookup must abort the operation.
//!
//! The adapter must check ownership, network, expiry and revocation separately
//! when acquiring a stored archive. An authorization here never grants access to
//! another person's job or overrides an erasure interrupt during streaming.

use crate::MemberStatus;
use serde::{Deserialize, Serialize};

/// Requested data. Callers must choose a scope explicitly.
#[derive(Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ExportScope {
    /// The current member's own data.
    Mine,
    /// Network ledger.
    Ledger,
    /// Network membership.
    Members,
    /// Network audit records.
    Audit,
    /// Full network export.
    Full,
}

/// Format of the files inside the ZIP archive.
#[derive(Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ExportFormat {
    /// JSON documents.
    Json,
    /// CSV tables.
    Csv,
}

/// Principal resolved under the selected network.
#[derive(Clone, Copy, PartialEq, Eq)]
pub enum Principal {
    /// Internal operator, never asserted by an external caller.
    System,
    /// No authenticated person.
    Anonymous,
    /// Authenticated person without membership.
    Nonmember,
    /// The person's current membership state.
    Member(MemberStatus),
}

/// Current service authority. In particular, an unknown erasure or conflict
/// result must never be interpreted as a negative lookup.
pub struct Authority {
    /// Verified identity and current membership.
    pub actor: Principal,
    /// Read scope is granted.
    pub read: bool,
    /// The network exists and the credential permits access to it.
    pub network_visible: bool,
    /// Effective administrator role in this snapshot.
    pub admin: bool,
    /// Required administrator MFA enrollment is absent.
    pub mfa_missing: bool,
    /// Erasure completed for the member.
    pub erased: bool,
    /// A retained report names this member as its subject.
    pub report_conflict: bool,
}

/// Authorization refusals expose no identities or report details.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ExportError {
    /// Credential or membership cannot obtain this scope.
    Forbidden,
    /// Network unavailable to this caller.
    NotFound,
    /// Caller has no person identity.
    Unauthenticated,
    /// The rolling hourly quota is exhausted.
    RateLimited,
}

impl ExportError {
    /// Stable domain code.
    pub const fn code(self) -> &'static str {
        match self {
            Self::Forbidden => "forbidden",
            Self::NotFound => "not-found",
            Self::Unauthenticated => "unauthenticated",
            Self::RateLimited => "rate-limited",
        }
    }
}

/// Required row restrictions on the authorized table set.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Projection {
    /// Only the requesting member's own transactions and entries.
    Mine,
    /// Network-wide tables limited to the selected scope.
    Network,
    /// Full administrator export excluding signals naming the viewer in either role.
    ExcludeViewerSignals,
    /// Full operator export, including all signals.
    OperatorFull,
}

/// Single-use admission for an audited creation. Persist the export audit
/// event for this scope in the quota-check transaction. If writing or committing
/// the audit fails, drop the admission without opening a data snapshot.
#[must_use]
pub struct Admission {
    scope: ExportScope,
    system: bool,
}

impl Admission {
    /// Reauthorize in the read snapshot immediately before writing any file.
    /// The already committed admission audit remains even on refusal.
    pub fn authorize_snapshot(self, current: &Authority) -> Result<Projection, ExportError> {
        if self.system != (current.actor == Principal::System) {
            return Err(ExportError::Forbidden);
        }
        self.scope.authorize_download(current)?;
        Ok(match self.scope {
            ExportScope::Mine => Projection::Mine,
            ExportScope::Full if self.system => Projection::OperatorFull,
            ExportScope::Full => Projection::ExcludeViewerSignals,
            _ => Projection::Network,
        })
    }

    /// Scope to record in the admission audit.
    pub const fn scope(&self) -> ExportScope {
        self.scope
    }
}

impl ExportScope {
    /// Apply the service's common access checks to a previously acquired
    /// archive using its stored scope and a fresh authorization snapshot.
    pub fn authorize_download(self, facts: &Authority) -> Result<(), ExportError> {
        use ExportError::{Forbidden, NotFound, Unauthenticated};
        use Principal::{Anonymous, Member, Nonmember, System};
        if facts.actor != System && !facts.read {
            return Err(Forbidden);
        }
        if !facts.network_visible {
            return Err(NotFound);
        }
        match facts.actor {
            Anonymous => Err(Unauthenticated),
            Nonmember => Err(NotFound),
            System if self == Self::Mine => Err(Forbidden),
            System => Ok(()),
            Member(status) if self == Self::Mine => {
                if status == MemberStatus::Pending || facts.erased {
                    return Err(Forbidden);
                }
                Ok(())
            }
            Member(MemberStatus::Active) if facts.admin && !facts.mfa_missing => {
                if matches!(self, Self::Audit | Self::Full) && facts.report_conflict {
                    return Err(Forbidden);
                }
                Ok(())
            }
            Member(_) => Err(Forbidden),
        }
    }

    /// Check access and rolling quota before committing an export audit event.
    /// Zero disables the hourly limit. Compute the prior count under the same
    /// write lock used for the audit event.
    pub fn admit(
        self,
        facts: &Authority,
        hour_limit: u32,
        prior_exports: u32,
    ) -> Result<Admission, ExportError> {
        self.authorize_download(facts)?;
        let system = facts.actor == Principal::System;
        if !system && hour_limit > 0 && prior_exports >= hour_limit {
            return Err(ExportError::RateLimited);
        }
        Ok(Admission {
            scope: self,
            system,
        })
    }

    /// Ordered data table allowlist, excluding the manifest. Always enforce
    /// the row restrictions returned by [`Admission::authorize_snapshot`].
    pub const fn tables(self) -> &'static [&'static str] {
        match self {
            Self::Mine => &["transactions", "entries"],
            Self::Ledger => &[
                "accounts",
                "transactions",
                "transaction_status_events",
                "entries",
            ],
            Self::Members => &["members", "role_assignments"],
            Self::Audit => &["audit_events"],
            Self::Full => &[
                "members",
                "role_assignments",
                "accounts",
                "listings",
                "transactions",
                "transaction_status_events",
                "entries",
                "disputes",
                "network_policies",
                "audit_events",
                "activity_signals",
            ],
        }
    }
}

impl Projection {
    /// SEC-026 filter for rows already restricted to the selected network.
    /// Pass the verified administrator's member ID for a member export and
    /// no viewer for the internal operator. Missing member identity fails closed.
    pub fn includes_signal(self, viewer: Option<&str>, member: &str, other: Option<&str>) -> bool {
        match (self, viewer) {
            (Self::OperatorFull, None) => true,
            (Self::ExcludeViewerSignals, Some(id)) => {
                !id.is_empty() && id != member && Some(id) != other
            }
            _ => false,
        }
    }
}
