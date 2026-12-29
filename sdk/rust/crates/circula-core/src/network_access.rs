//! CPS-015 preflight for authenticated people accessing a live network.
//! Resolve all facts from authoritative state. A successful preflight still
//! requires lifecycle, role, MFA, freeze and command-specific checks.

use core::fmt;

/// Independent capability required by the operation.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Scope {
    /// View network data.
    Read,
    /// Change network data.
    Write,
}

/// Authentication adapter's network restriction.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Binding<'a> {
    /// No network restriction. Membership is still required.
    Any,
    /// Only this opaque network identifier.
    Only(&'a str),
}

/// Refusal in service evaluation order.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Refusal {
    /// Password change must precede writes.
    PasswordChangeRequired,
    /// Missing capability.
    Forbidden,
    /// Conceal network existence.
    NotFound,
}

impl Refusal {
    /// Stable machine-readable Circula error code (CPS-015, CPS-017 §3.1).
    pub const fn code(self) -> &'static str {
        match self {
            Self::PasswordChangeRequired => "password-change-required",
            Self::Forbidden => "forbidden",
            Self::NotFound => "not-found",
        }
    }
}

impl fmt::Display for Refusal {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(match self {
            Self::PasswordChangeRequired => "password change required",
            Self::Forbidden => "missing capability",
            Self::NotFound => "not found",
        })
    }
}

impl core::error::Error for Refusal {}

/// Check SEC-008, required scope and tenant visibility. Membership is resolved
/// lazily only after checking scope and network binding.
pub fn preflight(
    scopes: &[Scope],
    must_change_password: bool,
    binding: Binding<'_>,
    network: &str,
    required: Scope,
    is_member: impl FnOnce(&str) -> bool,
) -> Result<(), Refusal> {
    if must_change_password && required == Scope::Write {
        return Err(Refusal::PasswordChangeRequired);
    }
    if !scopes.contains(&required) {
        return Err(Refusal::Forbidden);
    }
    if network.is_empty()
        || matches!(binding, Binding::Only(id) if id != network)
        || !is_member(network)
    {
        return Err(Refusal::NotFound);
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn refusal_is_core_error_with_fixed_display() {
        for (e, text) in [
            (Refusal::PasswordChangeRequired, "password change required"),
            (Refusal::Forbidden, "missing capability"),
            (Refusal::NotFound, "not found"),
        ] {
            let dyn_err: &dyn core::error::Error = &e;
            assert_eq!(dyn_err.to_string(), text);
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn refusal_display_never_echoes_network_identifier() {
        const SECRET: &str = "secret-network-7f3a";
        let err = preflight(
            &[Scope::Read],
            false,
            Binding::Only("another-network"),
            SECRET,
            Scope::Read,
            |_| true,
        )
        .unwrap_err();
        assert_eq!(err, Refusal::NotFound);
        assert!(!err.to_string().contains(SECRET));
    }
}
