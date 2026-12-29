use circula_core::money::{
    format_minor_wire, parse_minor_wire, parse_minor_wire_profile, parse_minor_wire_signed,
    BalanceDirection, MinorWireError, MinorWireProfile, DEFAULT_MAX_TX_AMOUNT, MAX_BALANCE,
};
use proptest::prelude::*;
use serde::Deserialize;
use serde_json::Value;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct VectorFile {
    protocol: String,
    version: String,
    baseline: String,
    cases: Vec<VectorCase>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct VectorCase {
    id: String,
    json: String,
    signed: bool,
    nonnegative: bool,
    positive: bool,
}

#[test]
fn cps017_minor_unit_vectors_all_35_cases_x_3_profiles() {
    let doc: VectorFile = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/minor-unit-vectors.json"
    ))
    .expect("valid minor-unit-vectors.json");

    assert_eq!(doc.protocol, "CPS-017");
    assert!(!doc.version.is_empty());
    assert!(!doc.baseline.is_empty());
    assert_eq!(doc.cases.len(), 35);

    for case in &doc.cases {
        let decoded: Value = serde_json::from_str(&case.json)
            .unwrap_or_else(|e| panic!("case {}: invalid JSON {}: {e}", case.id, case.json));

        match decoded {
            Value::String(s) => {
                let signed = parse_minor_wire_profile(&s, MinorWireProfile::Signed);
                let nonnegative = parse_minor_wire_profile(&s, MinorWireProfile::NonNegative);
                let positive = parse_minor_wire_profile(&s, MinorWireProfile::Positive);

                assert_eq!(
                    signed.is_ok(),
                    case.signed,
                    "case {} signed mismatch: {signed:?}",
                    case.id
                );
                assert_eq!(
                    nonnegative.is_ok(),
                    case.nonnegative,
                    "case {} nonnegative mismatch: {nonnegative:?}",
                    case.id
                );
                assert_eq!(
                    positive.is_ok(),
                    case.positive,
                    "case {} positive mismatch: {positive:?}",
                    case.id
                );

                // Convenience wrappers must match profile parser identically.
                assert_eq!(parse_minor_wire_signed(&s), signed, "case {}", case.id);
                assert_eq!(parse_minor_wire(&s, true), nonnegative, "case {}", case.id);
                assert_eq!(parse_minor_wire(&s, false), positive, "case {}", case.id);

                // CPS-017 §2.1: accepted values must reproduce the decoded string verbatim.
                if let Ok(v) = signed {
                    assert_eq!(format_minor_wire(v), s, "case {} roundtrip", case.id);
                }
                if let Ok(v) = nonnegative {
                    assert!(v >= 0);
                    assert_eq!(
                        format_minor_wire(v),
                        s,
                        "case {} nonnegative roundtrip",
                        case.id
                    );
                }
                if let Ok(v) = positive {
                    assert!(v > 0);
                    assert_eq!(
                        format_minor_wire(v),
                        s,
                        "case {} positive roundtrip",
                        case.id
                    );
                }
            }
            _ => {
                // Non-string JSON tokens must be rejected at JSON decode for all profiles.
                assert!(!case.signed, "case {} non-string must fail signed", case.id);
                assert!(
                    !case.nonnegative,
                    "case {} non-string must fail nonnegative",
                    case.id
                );
                assert!(
                    !case.positive,
                    "case {} non-string must fail positive",
                    case.id
                );
            }
        }
    }
}

#[test]
fn minor_wire_constants_boundaries_and_balance_direction() {
    assert_eq!(DEFAULT_MAX_TX_AMOUNT, 100_000_000);

    assert_eq!(
        parse_minor_wire_signed("-9223372036854775808"),
        Ok(i64::MIN)
    );
    assert_eq!(parse_minor_wire_signed("9223372036854775807"), Ok(i64::MAX));
    assert_eq!(format_minor_wire(i64::MIN), "-9223372036854775808");
    assert_eq!(format_minor_wire(i64::MAX), "9223372036854775807");
    assert_eq!(format_minor_wire(0), "0");
    assert_eq!(format_minor_wire(-MAX_BALANCE), "-4611686018427387904");
    assert_eq!(format_minor_wire(MAX_BALANCE), "4611686018427387904");

    assert_eq!(parse_minor_wire("", false), Err(MinorWireError::Empty));
    assert_eq!(
        parse_minor_wire(" 1", true),
        Err(MinorWireError::Whitespace)
    );
    assert_eq!(
        parse_minor_wire("1\n", true),
        Err(MinorWireError::Whitespace)
    );
    assert_eq!(
        parse_minor_wire("+1", true),
        Err(MinorWireError::InvalidSyntax)
    );
    assert_eq!(
        parse_minor_wire_signed("-"),
        Err(MinorWireError::InvalidSyntax)
    );
    assert_eq!(
        parse_minor_wire("01", true),
        Err(MinorWireError::LeadingZero)
    );
    assert_eq!(
        parse_minor_wire_signed("-01"),
        Err(MinorWireError::LeadingZero)
    );
    assert_eq!(
        parse_minor_wire_signed("-0"),
        Err(MinorWireError::NegativeZero)
    );
    assert_eq!(
        parse_minor_wire("-1", true),
        Err(MinorWireError::NegativeNotAllowed)
    );
    assert_eq!(
        parse_minor_wire("0", false),
        Err(MinorWireError::ZeroNotAllowed)
    );
    assert_eq!(
        parse_minor_wire_signed("9223372036854775808"),
        Err(MinorWireError::OutOfRange)
    );
    assert_eq!(
        parse_minor_wire_signed("-9223372036854775809"),
        Err(MinorWireError::OutOfRange)
    );
    assert_eq!(
        parse_minor_wire("10000000000000000000", true),
        Err(MinorWireError::OutOfRange)
    );

    assert_eq!(BalanceDirection::from_minor(1), BalanceDirection::InCredit);
    assert_eq!(
        BalanceDirection::from_minor(i64::MAX),
        BalanceDirection::InCredit
    );
    assert_eq!(BalanceDirection::from_minor(-1), BalanceDirection::InDebt);
    assert_eq!(
        BalanceDirection::from_minor(i64::MIN),
        BalanceDirection::InDebt
    );
    assert_eq!(BalanceDirection::from_minor(0), BalanceDirection::Zero);

    assert_eq!(BalanceDirection::InCredit.as_str(), "in_credit");
    assert_eq!(BalanceDirection::InDebt.as_str(), "in_debt");
    assert_eq!(BalanceDirection::Zero.as_str(), "zero");
}

proptest! {
    #[test]
    fn prop_minor_wire_signed_roundtrip_all_i64(v in any::<i64>()) {
        let encoded = format_minor_wire(v);
        prop_assert_eq!(parse_minor_wire_signed(&encoded), Ok(v));
        prop_assert_eq!(parse_minor_wire_profile(&encoded, MinorWireProfile::Signed), Ok(v));

        if v >= 0 {
            prop_assert_eq!(parse_minor_wire(&encoded, true), Ok(v));
        } else {
            prop_assert_eq!(parse_minor_wire(&encoded, true), Err(MinorWireError::NegativeNotAllowed));
        }

        if v > 0 {
            prop_assert_eq!(parse_minor_wire(&encoded, false), Ok(v));
        } else if v == 0 {
            prop_assert_eq!(parse_minor_wire(&encoded, false), Err(MinorWireError::ZeroNotAllowed));
        } else {
            prop_assert_eq!(parse_minor_wire(&encoded, false), Err(MinorWireError::NegativeNotAllowed));
        }

        let dir = BalanceDirection::from_minor(v);
        match v.cmp(&0) {
            core::cmp::Ordering::Greater => prop_assert_eq!(dir.as_str(), "in_credit"),
            core::cmp::Ordering::Less => prop_assert_eq!(dir.as_str(), "in_debt"),
            core::cmp::Ordering::Equal => prop_assert_eq!(dir.as_str(), "zero"),
        }
    }
}
