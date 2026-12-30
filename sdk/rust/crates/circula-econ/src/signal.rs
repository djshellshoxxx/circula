//! CPS-010 / SEC-026 review prompts from trusted service facts.
//!
//! Use a consistent snapshot including the triggering trade. Never accept
//! caller-supplied observations or expose subjects through audit or notices.
//! A candidate still needs an atomic insert under the period key. Only a new
//! insert warrants audit and reviewer notification, excluding both subjects.
//! As in Go, isolate failures in a savepoint so they never obstruct the trade.

use core::fmt;

/// Rule evaluated by the host.
#[derive(Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    /// Count proposals by one member.
    Velocity,
    /// Count completed trades in both directions between two accounts.
    Reciprocal,
}

/// Effective network policy for the selected rule. No default is implied.
#[derive(Clone, Copy)]
pub struct Rule {
    /// Whether activity signals are enabled.
    pub enabled: bool,
    /// Prompt only above this count.
    pub threshold: u32,
    /// Counting and deduplication duration in milliseconds.
    pub window_ms: i64,
}

/// Member and corresponding account from the triggering trade.
#[derive(Clone, Copy)]
pub struct Party<'a> {
    /// Member ID for the signal key.
    pub member: &'a str,
    /// Account ID for the trade count.
    pub account: &'a str,
}

/// Evaluate only after the corresponding trade event.
#[derive(Clone, Copy)]
pub enum Trigger<'a> {
    /// Proposal by the given member.
    Proposal(&'a str),
    /// Completed payment from the first party to the second.
    Completion(Party<'a>, Party<'a>),
}

/// Repository row projected for the selected rule.
pub struct Event<'a> {
    /// Owning network.
    pub network: &'a str,
    /// True only for transactions of kind trade.
    pub trade: bool,
    /// Proposing member ID.
    pub creator: &'a str,
    /// Payer account ID.
    pub payer: &'a str,
    /// Payee account ID.
    pub payee: &'a str,
    /// Presence of a completion timestamp, irrespective of current status.
    pub completed: bool,
    /// Evaluation instant minus proposal time for velocity or completion
    /// time for reciprocal. Use checked subtraction. Future rows are excluded.
    pub age_ms: i64,
}

/// Epoch-aligned uniqueness key. Retained resolved signals count as prior keys.
#[derive(Clone, Copy, PartialEq, Eq)]
pub struct Key<'a> {
    /// Owning network.
    pub network: &'a str,
    /// Signal kind.
    pub kind: Kind,
    /// Proposer or lexicographically smaller member ID.
    pub member: &'a str,
    /// Larger member ID for a pair, absent for velocity.
    pub other: Option<&'a str>,
    /// Inclusive UTC start in Unix milliseconds.
    pub period_start_ms: i64,
}

/// Internal preflight result. Keep raw counts and identities private.
pub struct Evaluation<'a> {
    /// Key to use for atomic deduplication.
    pub key: Key<'a>,
    /// Raw count, including when disabled or entirely one-way.
    pub observed: usize,
    /// Attempt insertion only when true. Never a finding or trade decision.
    pub candidate: bool,
}

/// Invalid inputs prevent signal evaluation only.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Error {
    /// Threshold or window outside domain policy bounds.
    Policy,
    /// Missing identity or a pair with identical members or accounts.
    Identity,
    /// Aligned period precedes the earliest representable instant.
    PeriodOverflow,
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Policy => write!(f, "econ: signal policy out of range"),
            Self::Identity => write!(f, "econ: signal identity invalid"),
            Self::PeriodOverflow => write!(f, "econ: signal period overflow"),
        }
    }
}

impl core::error::Error for Error {}

/// Evaluate a sliding window (exclusive start, inclusive end) and a fixed
/// deduplication period. Adapters can skip all signal work when disabled.
pub fn preflight<'a>(
    network: &'a str,
    now_ms: i64,
    rule: Rule,
    trigger: Trigger<'a>,
    history: &[Event<'_>],
    prior: &[Key<'_>],
) -> Result<Evaluation<'a>, Error> {
    const MINUTE: i64 = 60_000;
    const DAY: i64 = 1440 * MINUTE;
    let (kind, member, other, unit, max) = match trigger {
        Trigger::Proposal(id) => (Kind::Velocity, id, None, MINUTE, 7 * DAY),
        Trigger::Completion(a, b) => {
            if a.member == b.member
                || a.account.is_empty()
                || b.account.is_empty()
                || a.account == b.account
            {
                return Err(Error::Identity);
            }
            (
                Kind::Reciprocal,
                a.member.min(b.member),
                Some(a.member.max(b.member)),
                DAY,
                365 * DAY,
            )
        }
    };
    if network.is_empty() || member.is_empty() {
        return Err(Error::Identity);
    }
    if !(1..=1000).contains(&rule.threshold)
        || !(unit..=max).contains(&rule.window_ms)
        || rule.window_ms % unit != 0
    {
        return Err(Error::Policy);
    }
    let period_start_ms = now_ms
        .checked_sub(now_ms.rem_euclid(rule.window_ms))
        .ok_or(Error::PeriodOverflow)?;
    let key = Key {
        network,
        kind,
        member,
        other,
        period_start_ms,
    };
    let (mut forward, mut reverse) = (0usize, 0usize);
    for row in history {
        if !row.trade || row.network != network || !(0..rule.window_ms).contains(&row.age_ms) {
            continue;
        }
        match trigger {
            Trigger::Proposal(id) if row.creator == id => forward += 1,
            Trigger::Completion(a, b) if row.completed => {
                if row.payer == a.account && row.payee == b.account {
                    forward += 1;
                } else if row.payer == b.account && row.payee == a.account {
                    reverse += 1;
                }
            }
            _ => {}
        }
    }
    let observed = forward + reverse;
    let candidate = rule.enabled
        && observed > rule.threshold as usize
        && (kind == Kind::Velocity || (forward > 0 && reverse > 0))
        && !prior.contains(&key);
    Ok(Evaluation {
        key,
        observed,
        candidate,
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::string::ToString;

    const RULE: Rule = Rule {
        enabled: true,
        threshold: 3,
        window_ms: 3_600_000,
    };

    #[test]
    fn signal_error_is_core_error_with_fixed_display() {
        for (e, text) in [
            (Error::Policy, "econ: signal policy out of range"),
            (Error::Identity, "econ: signal identity invalid"),
            (Error::PeriodOverflow, "econ: signal period overflow"),
        ] {
            let dyn_err: &dyn core::error::Error = &e;
            assert_eq!(dyn_err.to_string(), text);
            assert!(dyn_err.source().is_none());
        }
    }

    #[test]
    fn signal_error_display_never_echoes_identities() {
        const SECRET: &str = "secret-member-7f3a";
        let same = Party {
            member: SECRET,
            account: SECRET,
        };
        let err = preflight(
            SECRET,
            1_000_000,
            RULE,
            Trigger::Completion(same, same),
            &[],
            &[],
        )
        .err()
        .expect("identical members are refused");
        assert_eq!(err, Error::Identity);
        assert!(!err.to_string().contains(SECRET));
    }
}
