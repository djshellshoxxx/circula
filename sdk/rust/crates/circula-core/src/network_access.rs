//! CPS-015 preflight for authenticated people accessing a live network.
//! Resolve all facts from authoritative state. A successful preflight still
//! requires lifecycle, role, MFA, freeze and command-specific checks.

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
