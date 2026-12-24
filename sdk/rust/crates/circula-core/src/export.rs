//! CPS-014 service-layer export authorization. Supply trusted facts resolved
//! for the same principal and network at each stage. Never deserialize authority
//! from a request. A failed repository lookup must abort the operation.
//!
//! The adapter must check ownership, network, expiry and revocation separately
//! when acquiring a stored archive. An authorization here never grants access to
//! another person's job or overrides an erasure interrupt during streaming.

use core::fmt;

use crate::MemberStatus;
use serde::{Deserialize, Serialize};

/// Requested data. Callers must choose a scope explicitly.
#[derive(Debug, Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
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
#[derive(Debug, Clone, Copy, Serialize, Deserialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum ExportFormat {
    /// JSON documents.
    Json,
    /// CSV tables.
    Csv,
}

/// Principal resolved under the selected network.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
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

/// Stable identifiers resolved by the trusted adapter, never by a requester.
#[derive(Clone, Copy, PartialEq, Eq)]
pub struct Identity<'a> {
    /// Selected network.
    pub network_id: &'a str,
    /// Authenticated person ID or an internal operator identifier.
    pub actor_id: &'a str,
    /// Member ID in this network. Absent for system exports.
    pub member_id: Option<&'a str>,
}

/// Current service authority. In particular, an unknown erasure or conflict
/// result must never be interpreted as a negative lookup.
pub struct Authority<'a> {
    /// Identity used for all lookups, including quota and report conflicts.
    pub identity: Identity<'a>,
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
    /// True if any retained report targets this member or has an unresolved
    /// subject. For audit/full, set false only after verifying independence
    /// from every report, including handled reports, at this stage. A query
    /// failure must abort the export.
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

impl fmt::Display for ExportError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.code())
    }
}

impl core::error::Error for ExportError {}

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

impl Projection {
    /// Canonical wire label matching `docs/protocols/export-vectors.json`.
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Mine => "mine",
            Self::Network => "network",
            Self::ExcludeViewerSignals => "exclude-viewer-signals",
            Self::OperatorFull => "operator-full",
        }
    }
}

/// Single-use admission for an audited creation. Persist the export audit
/// event for this scope in the quota-check transaction. If writing or committing
/// the audit fails, drop the admission without opening a data snapshot.
#[must_use]
pub struct Admission<'a> {
    identity: Identity<'a>,
    scope: ExportScope,
    system: bool,
}

impl<'a> Admission<'a> {
    /// Reauthorize in the read snapshot immediately before writing any file.
    /// The already committed admission audit remains even on refusal.
    pub fn authorize_snapshot(self, current: &Authority) -> Result<Snapshot<'a>, ExportError> {
        if self.system != (current.actor == Principal::System) {
            return Err(ExportError::Forbidden);
        }
        self.scope.authorize_download(current)?;
        if self.identity != current.identity {
            return Err(ExportError::Forbidden);
        }
        let projection = match self.scope {
            ExportScope::Mine => Projection::Mine,
            ExportScope::Full if self.system => Projection::OperatorFull,
            ExportScope::Full => Projection::ExcludeViewerSignals,
            _ => Projection::Network,
        };
        Ok(Snapshot {
            projection,
            identity: self.identity,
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
            _ if facts.identity.actor_id.is_empty() || facts.identity.network_id.is_empty() => {
                Err(Forbidden)
            }
            Member(_) if facts.identity.member_id.unwrap_or_default().is_empty() => Err(Forbidden),
            System if facts.identity.member_id.is_some() || self == Self::Mine => Err(Forbidden),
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
    pub fn admit<'a>(
        self,
        facts: &Authority<'a>,
        hour_limit: u32,
        prior_exports: u32,
    ) -> Result<Admission<'a>, ExportError> {
        self.authorize_download(facts)?;
        let system = facts.actor == Principal::System;
        if !system && hour_limit > 0 && prior_exports >= hour_limit {
            return Err(ExportError::RateLimited);
        }
        Ok(Admission {
            identity: facts.identity,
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

/// Authorized rows for this read snapshot only. Restrict every table to the
/// bound network and use the bound member for the mine projection.
pub struct Snapshot<'a> {
    projection: Projection,
    identity: Identity<'a>,
}

impl<'a> Snapshot<'a> {
    /// Table-specific filtering requirements.
    pub const fn projection(&self) -> Projection {
        self.projection
    }

    /// The verified identity shared by admission and the read snapshot.
    pub const fn identity(&self) -> Identity<'a> {
        self.identity
    }

    /// SEC-026 signal filter using the verified viewer in both member roles.
    pub fn includes_signal(&self, network_id: &str, member: &str, other: Option<&str>) -> bool {
        if self.identity.network_id != network_id {
            return false;
        }
        match (self.projection, self.identity.member_id) {
            (Projection::OperatorFull, None) => true,
            (Projection::ExcludeViewerSignals, Some(id)) => id != member && Some(id) != other,
            _ => false,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    const SECRET: &str = "secret-identity-7f3a";

    fn authority(actor: Principal) -> Authority<'static> {
        Authority {
            identity: Identity {
                network_id: SECRET,
                actor_id: SECRET,
                member_id: Some(SECRET),
            },
            actor,
            read: true,
            network_visible: true,
            admin: false,
            mfa_missing: false,
            erased: false,
            report_conflict: false,
        }
    }

    #[test]
    fn export_error_is_core_error_with_fixed_display() {
        for (e, text) in [
            (ExportError::Forbidden, "forbidden"),
            (ExportError::NotFound, "not-found"),
            (ExportError::Unauthenticated, "unauthenticated"),
            (ExportError::RateLimited, "rate-limited"),
        ] {
            let dyn_err: &dyn core::error::Error = &e;
            assert_eq!(dyn_err.to_string(), text);
            assert_eq!(dyn_err.to_string(), e.code());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn export_error_display_never_echoes_identities() {
        let err = ExportScope::Mine
            .authorize_download(&authority(Principal::Anonymous))
            .unwrap_err();
        assert_eq!(err, ExportError::Unauthenticated);
        assert!(!err.to_string().contains(SECRET));
    }

    mod props {
        use super::*;
        use proptest::prelude::*;

        fn arb_scope() -> impl Strategy<Value = ExportScope> {
            prop_oneof![
                Just(ExportScope::Mine),
                Just(ExportScope::Ledger),
                Just(ExportScope::Members),
                Just(ExportScope::Audit),
                Just(ExportScope::Full),
            ]
        }

        fn arb_principal() -> impl Strategy<Value = Principal> {
            prop_oneof![
                Just(Principal::System),
                Just(Principal::Anonymous),
                Just(Principal::Nonmember),
                Just(Principal::Member(MemberStatus::Pending)),
                Just(Principal::Member(MemberStatus::Active)),
                Just(Principal::Member(MemberStatus::Suspended)),
                Just(Principal::Member(MemberStatus::Departed)),
            ]
        }

        proptest! {
            #[test]
            fn prop_export_authorization_invariants(
                scope in arb_scope(),
                actor in arb_principal(),
                read in any::<bool>(),
                network_visible in any::<bool>(),
                admin in any::<bool>(),
                mfa_missing in any::<bool>(),
                erased in any::<bool>(),
                report_conflict in any::<bool>(),
                hour_limit in 0_u32..=5_u32,
                prior_exports in 0_u32..=5_u32,
            ) {
                let facts = Authority {
                    identity: Identity {
                        network_id: "net-1",
                        actor_id: "actor-1",
                        member_id: (actor != Principal::System).then_some("mem-viewer"),
                    },
                    actor,
                    read,
                    network_visible,
                    admin,
                    mfa_missing,
                    erased,
                    report_conflict,
                };

                let dl = scope.authorize_download(&facts);
                if actor != Principal::System && !read {
                    prop_assert_eq!(dl, Err(ExportError::Forbidden));
                } else if !network_visible {
                    prop_assert_eq!(dl, Err(ExportError::NotFound));
                } else if actor == Principal::Anonymous {
                    prop_assert_eq!(dl, Err(ExportError::Unauthenticated));
                } else if actor == Principal::Nonmember {
                    prop_assert_eq!(dl, Err(ExportError::NotFound));
                } else if actor == Principal::System && scope == ExportScope::Mine {
                    prop_assert_eq!(dl, Err(ExportError::Forbidden));
                } else if actor != Principal::System
                    && matches!(scope, ExportScope::Audit | ExportScope::Full)
                    && report_conflict
                {
                    prop_assert_eq!(dl, Err(ExportError::Forbidden));
                }

                let admitted = scope.admit(&facts, hour_limit, prior_exports);
                if dl.is_err() {
                    prop_assert_eq!(admitted.err(), dl.err());
                } else if actor != Principal::System && hour_limit > 0 && prior_exports >= hour_limit {
                    prop_assert_eq!(admitted.err(), Some(ExportError::RateLimited));
                } else {
                    let admission = admitted.expect("authorized within quota must admit");
                    prop_assert_eq!(admission.scope(), scope);
                    let snap = admission
                        .authorize_snapshot(&facts)
                        .expect("unchanged snapshot must authorize");
                    // Cross-network signals are always excluded.
                    prop_assert!(!snap.includes_signal("net-other", "mem-a", Some("mem-b")));
                    // Non-system full export always excludes signals naming the viewer in either role.
                    if snap.projection() == Projection::ExcludeViewerSignals {
                        prop_assert!(!snap.includes_signal("net-1", "mem-viewer", Some("mem-b")));
                        prop_assert!(!snap.includes_signal("net-1", "mem-a", Some("mem-viewer")));
                        prop_assert!(snap.includes_signal("net-1", "mem-a", Some("mem-b")));
                    } else if snap.projection() == Projection::OperatorFull {
                        prop_assert!(snap.includes_signal("net-1", "mem-viewer", None));
                    } else {
                        prop_assert!(!snap.includes_signal("net-1", "mem-a", Some("mem-b")));
                    }
                }
            }
        }
    }
}
