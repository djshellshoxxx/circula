//! Protocol version representation, wire compatibility negotiation, and capability flags.

use core::fmt;
use core::ops::{BitAnd, BitAndAssign, BitOr, BitOrAssign};
use core::str::FromStr;

use serde::{Deserialize, Serialize};

/// Current Circula wire protocol version (`1.0.0`).
pub const CURRENT_PROTOCOL_VERSION: ProtocolVersion = ProtocolVersion::new(1, 0, 0);

/// Semantic protocol version for wire compatibility negotiation.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Serialize, Deserialize)]
pub struct ProtocolVersion {
    /// Major protocol version; breaking wire changes increment this component.
    pub major: u16,
    /// Minor protocol version; backward-compatible feature additions increment this component.
    pub minor: u16,
    /// Patch protocol version; clarifications and non-breaking fixes increment this component.
    pub patch: u16,
}

impl ProtocolVersion {
    /// Constructs a new [`ProtocolVersion`].
    pub const fn new(major: u16, minor: u16, patch: u16) -> Self {
        Self {
            major,
            minor,
            patch,
        }
    }

    /// Parses a strict `"MAJOR.MINOR.PATCH"` ASCII version string.
    ///
    /// Whitespace, signs, leading zeros on multi-digit components, and non-ASCII digits are rejected.
    pub fn parse(s: &str) -> Result<Self, VersionError> {
        let mut parts = s.split('.');
        let major_s = parts.next().ok_or(VersionError::InvalidFormat)?;
        let minor_s = parts.next().ok_or(VersionError::InvalidFormat)?;
        let patch_s = parts.next().ok_or(VersionError::InvalidFormat)?;
        if parts.next().is_some() {
            return Err(VersionError::InvalidFormat);
        }
        let major = parse_component(major_s)?;
        let minor = parse_component(minor_s)?;
        let patch = parse_component(patch_s)?;
        Ok(Self {
            major,
            minor,
            patch,
        })
    }

    /// Reports whether `self` and `peer` are wire-compatible.
    ///
    /// For major version `0`, both major and minor components must match (`0.x.*` is breaking per minor).
    /// For major version `>= 1`, matching major versions are wire-compatible across minor and patch versions.
    pub const fn is_wire_compatible(&self, peer: &ProtocolVersion) -> bool {
        if self.major == 0 || peer.major == 0 {
            self.major == 0 && peer.major == 0 && self.minor == peer.minor
        } else {
            self.major == peer.major
        }
    }

    /// Reports whether `self` is wire-compatible with and at least `min_supported`.
    pub const fn satisfies_minimum(&self, min_supported: &ProtocolVersion) -> bool {
        if !self.is_wire_compatible(min_supported) {
            return false;
        }
        if self.major != min_supported.major {
            return self.major > min_supported.major;
        }
        if self.minor != min_supported.minor {
            return self.minor > min_supported.minor;
        }
        self.patch >= min_supported.patch
    }
}

fn parse_component(s: &str) -> Result<u16, VersionError> {
    if s.is_empty() || (s.len() > 1 && s.starts_with('0')) {
        return Err(VersionError::InvalidFormat);
    }
    if !s.bytes().all(|b| b.is_ascii_digit()) {
        return Err(VersionError::InvalidFormat);
    }
    s.parse::<u16>().map_err(|_| VersionError::InvalidFormat)
}

impl fmt::Display for ProtocolVersion {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}.{}.{}", self.major, self.minor, self.patch)
    }
}

impl FromStr for ProtocolVersion {
    type Err = VersionError;

    fn from_str(s: &str) -> Result<Self, Self::Err> {
        Self::parse(s)
    }
}

/// Bitflag set of protocol capabilities negotiated between peers.
#[derive(
    Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash, Default, Serialize, Deserialize,
)]
#[repr(transparent)]
pub struct Capabilities(u64);

impl Capabilities {
    /// Empty capability set.
    pub const NONE: Self = Self(0);
    /// CPS-001 exact signed 64-bit integer money arithmetic.
    pub const MONEY_INT64_V1: Self = Self(1 << 0);
    /// CPS-002 mutual-credit zero-sum ledger kernel.
    pub const LEDGER_MUTUAL_CREDIT_V1: Self = Self(1 << 1);
    /// CPS-003 transaction, membership, and dispute state machines.
    pub const STATE_MACHINE_V1: Self = Self(1 << 2);
    /// CPS-004 effective limit, reservation, and posting capacity checks.
    pub const CAPACITY_V1: Self = Self(1 << 3);
    /// Compensating full and partial transaction reversals.
    pub const REVERSALS_PARTIAL: Self = Self(1 << 4);
    /// LED-4 idempotency key replay and payload-mismatch conflict detection.
    pub const IDEMPOTENCY_KEYS: Self = Self(1 << 5);
    /// CPS-006 adaptive controller (`econ.input.v2` canonical replay hash).
    pub const ECON_CONTROLLER_V2: Self = Self(1 << 6);
    /// CPS-007 exact reward and budget accounting.
    pub const ECON_REWARDS_V1: Self = Self(1 << 7);
    /// Activity weighting rules (2026-12-16 direction).
    pub const ECON_ACTIVITY_V1: Self = Self(1 << 8);

    /// Baseline capability set implemented by `circula-core` v1.
    pub const CORE_V1: Self = Self(
        Self::MONEY_INT64_V1.0
            | Self::LEDGER_MUTUAL_CREDIT_V1.0
            | Self::STATE_MACHINE_V1.0
            | Self::CAPACITY_V1.0
            | Self::REVERSALS_PARTIAL.0
            | Self::IDEMPOTENCY_KEYS.0,
    );

    /// Union of all capabilities known to this SDK version.
    pub const ALL_KNOWN: Self = Self(
        Self::CORE_V1.0
            | Self::ECON_CONTROLLER_V2.0
            | Self::ECON_REWARDS_V1.0
            | Self::ECON_ACTIVITY_V1.0,
    );

    /// Constructs a capability set from raw bits, preserving unknown future bits.
    pub const fn from_bits_retain(bits: u64) -> Self {
        Self(bits)
    }

    /// Constructs a capability set from raw bits, returning `None` if any unknown bit is set.
    pub const fn from_bits(bits: u64) -> Option<Self> {
        if (bits & !Self::ALL_KNOWN.0) == 0 {
            Some(Self(bits))
        } else {
            None
        }
    }

    /// Constructs a capability set from raw bits, discarding unknown bits.
    pub const fn from_bits_truncate(bits: u64) -> Self {
        Self(bits & Self::ALL_KNOWN.0)
    }

    /// Returns the raw 64-bit representation.
    pub const fn bits(self) -> u64 {
        self.0
    }

    /// Returns `true` if no capability bits are set.
    pub const fn is_empty(self) -> bool {
        self.0 == 0
    }

    /// Returns `true` if every bit in `other` is set in `self`.
    pub const fn contains(self, other: Self) -> bool {
        (self.0 & other.0) == other.0
    }

    /// Returns `true` if any bit in `other` is set in `self`.
    pub const fn intersects(self, other: Self) -> bool {
        (self.0 & other.0) != 0
    }

    /// Returns the union (`self | other`).
    pub const fn union(self, other: Self) -> Self {
        Self(self.0 | other.0)
    }

    /// Returns the intersection (`self & other`).
    pub const fn intersection(self, other: Self) -> Self {
        Self(self.0 & other.0)
    }

    /// Returns bits present in `self` that are unknown to this SDK version.
    pub const fn unknown_bits(self) -> u64 {
        self.0 & !Self::ALL_KNOWN.0
    }
}

impl BitOr for Capabilities {
    type Output = Self;

    fn bitor(self, rhs: Self) -> Self::Output {
        self.union(rhs)
    }
}

impl BitOrAssign for Capabilities {
    fn bitor_assign(&mut self, rhs: Self) {
        self.0 |= rhs.0;
    }
}

impl BitAnd for Capabilities {
    type Output = Self;

    fn bitand(self, rhs: Self) -> Self::Output {
        self.intersection(rhs)
    }
}

impl BitAndAssign for Capabilities {
    fn bitand_assign(&mut self, rhs: Self) {
        self.0 &= rhs.0;
    }
}

/// Outcome of a successful protocol version and capability negotiation.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub struct NegotiatedSession {
    /// Effective negotiated protocol version (`min(local, peer)`).
    pub version: ProtocolVersion,
    /// Mutual capabilities supported by both peers (`local & peer`).
    pub capabilities: Capabilities,
}

/// Errors produced by protocol version parsing and compatibility negotiation.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum VersionError {
    /// The version string did not match strict `"MAJOR.MINOR.PATCH"` syntax.
    InvalidFormat,
    /// Local and peer protocol versions are not wire-compatible.
    Incompatible {
        /// Local node protocol version.
        local: ProtocolVersion,
        /// Remote peer protocol version.
        peer: ProtocolVersion,
    },
    /// The mutual capability intersection did not include all required capabilities.
    MissingRequiredCapabilities {
        /// Capabilities required by the caller.
        required: Capabilities,
        /// Capabilities actually supported by both peers.
        negotiated: Capabilities,
    },
}

impl fmt::Display for VersionError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::InvalidFormat => write!(f, "invalid protocol version format"),
            Self::Incompatible { local, peer } => {
                write!(
                    f,
                    "incompatible protocol versions: local {local}, peer {peer}"
                )
            }
            Self::MissingRequiredCapabilities {
                required,
                negotiated,
            } => write!(
                f,
                "missing required protocol capabilities: required 0x{:x}, negotiated 0x{:x}",
                required.bits(),
                negotiated.bits()
            ),
        }
    }
}

impl core::error::Error for VersionError {}

/// Negotiates the effective protocol version between `local` and `peer`.
///
/// Returns the lower of the two versions if they are wire-compatible.
pub fn negotiate_version(
    local: ProtocolVersion,
    peer: ProtocolVersion,
) -> Result<ProtocolVersion, VersionError> {
    if !local.is_wire_compatible(&peer) {
        return Err(VersionError::Incompatible { local, peer });
    }
    Ok(if local <= peer { local } else { peer })
}

/// Negotiates both protocol version and mutual capability intersection, verifying
/// that every bit in `required` is supported by both peers.
pub fn negotiate(
    local_version: ProtocolVersion,
    local_caps: Capabilities,
    peer_version: ProtocolVersion,
    peer_caps: Capabilities,
    required: Capabilities,
) -> Result<NegotiatedSession, VersionError> {
    let version = negotiate_version(local_version, peer_version)?;
    let capabilities = local_caps.intersection(peer_caps);
    if !capabilities.contains(required) {
        return Err(VersionError::MissingRequiredCapabilities {
            required,
            negotiated: capabilities,
        });
    }
    Ok(NegotiatedSession {
        version,
        capabilities,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    #[test]
    fn version_error_is_core_error() {
        let errors = [
            VersionError::InvalidFormat,
            VersionError::Incompatible {
                local: ProtocolVersion::new(1, 0, 0),
                peer: ProtocolVersion::new(2, 0, 0),
            },
            VersionError::MissingRequiredCapabilities {
                required: Capabilities::CORE_V1,
                negotiated: Capabilities::NONE,
            },
        ];
        for e in errors {
            let dyn_err: &dyn core::error::Error = &e;
            assert!(!dyn_err.to_string().is_empty());
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn current_version_is_1_0_0() {
        assert_eq!(CURRENT_PROTOCOL_VERSION, ProtocolVersion::new(1, 0, 0));
        assert_eq!(CURRENT_PROTOCOL_VERSION.to_string(), "1.0.0");
    }

    #[test]
    fn parse_valid_and_invalid_versions() {
        assert_eq!(
            ProtocolVersion::parse("1.0.0"),
            Ok(ProtocolVersion::new(1, 0, 0))
        );
        assert_eq!(
            "2.14.3".parse::<ProtocolVersion>(),
            Ok(ProtocolVersion::new(2, 14, 3))
        );
        for bad in [
            "",
            "1",
            "1.0",
            "1.0.0.0",
            "01.0.0",
            "1.00.0",
            "+1.0.0",
            "-1.0.0",
            " 1.0.0",
            "1.0.0 ",
            "65536.0.0",
            "1.a.0",
        ] {
            assert_eq!(
                ProtocolVersion::parse(bad),
                Err(VersionError::InvalidFormat),
                "expected invalid version for {bad:?}"
            );
        }
    }

    #[test]
    fn wire_compatibility_rules() {
        let v1_0 = ProtocolVersion::new(1, 0, 0);
        let v1_2 = ProtocolVersion::new(1, 2, 5);
        let v2_0 = ProtocolVersion::new(2, 0, 0);
        let v0_1_0 = ProtocolVersion::new(0, 1, 0);
        let v0_1_3 = ProtocolVersion::new(0, 1, 3);
        let v0_2_0 = ProtocolVersion::new(0, 2, 0);

        assert!(v1_0.is_wire_compatible(&v1_2));
        assert!(v1_2.is_wire_compatible(&v1_0));
        assert!(!v1_0.is_wire_compatible(&v2_0));
        assert!(!v1_0.is_wire_compatible(&v0_1_0));
        assert!(v0_1_0.is_wire_compatible(&v0_1_3));
        assert!(!v0_1_0.is_wire_compatible(&v0_2_0));

        assert!(v1_2.satisfies_minimum(&v1_0));
        assert!(!v1_0.satisfies_minimum(&v1_2));
        assert!(!v2_0.satisfies_minimum(&v1_0));
    }

    #[test]
    fn negotiate_version_and_capabilities() {
        let local = ProtocolVersion::new(1, 3, 0);
        let peer = ProtocolVersion::new(1, 1, 9);
        let session = negotiate(
            local,
            Capabilities::ALL_KNOWN,
            peer,
            Capabilities::CORE_V1 | Capabilities::ECON_CONTROLLER_V2,
            Capabilities::CORE_V1,
        )
        .expect("negotiation should succeed");

        assert_eq!(session.version, peer);
        assert_eq!(
            session.capabilities,
            Capabilities::CORE_V1 | Capabilities::ECON_CONTROLLER_V2
        );

        let err = negotiate(
            local,
            Capabilities::CORE_V1,
            peer,
            Capabilities::MONEY_INT64_V1,
            Capabilities::CORE_V1,
        )
        .unwrap_err();
        assert_eq!(
            err,
            VersionError::MissingRequiredCapabilities {
                required: Capabilities::CORE_V1,
                negotiated: Capabilities::MONEY_INT64_V1,
            }
        );

        let err = negotiate_version(ProtocolVersion::new(1, 0, 0), ProtocolVersion::new(2, 0, 0))
            .unwrap_err();
        assert_eq!(
            err,
            VersionError::Incompatible {
                local: ProtocolVersion::new(1, 0, 0),
                peer: ProtocolVersion::new(2, 0, 0),
            }
        );
    }

    #[test]
    fn capability_unknown_bits_handling() {
        let unknown = 1_u64 << 63;
        let raw = Capabilities::CORE_V1.bits() | unknown;
        assert_eq!(Capabilities::from_bits(raw), None);
        let retained = Capabilities::from_bits_retain(raw);
        assert_eq!(retained.unknown_bits(), unknown);
        let truncated = Capabilities::from_bits_truncate(raw);
        assert_eq!(truncated, Capabilities::CORE_V1);
    }
}
