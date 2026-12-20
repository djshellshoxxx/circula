//! Shared CPS-017 vectors against the public Rust SDK wire types.
use circula_client::{MinorWireAmount, SignedMinorWireAmount};
use serde::Deserialize;

#[derive(Deserialize)]
struct Vectors {
    protocol: String,
    cases: Vec<Case>,
}

#[derive(Deserialize)]
struct Case {
    id: String,
    json: String,
    signed: bool,
    nonnegative: bool,
    positive: bool,
}

#[test]
fn minor_unit_vectors() {
    let fixtures: Vectors = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/minor-unit-vectors.json"
    ))
    .unwrap();
    assert_eq!(fixtures.protocol, "CPS-017");
    assert!(!fixtures.cases.is_empty());
    for case in fixtures.cases {
        let id = case.id;
        let signed = serde_json::from_str::<SignedMinorWireAmount>(&case.json);
        let unsigned = serde_json::from_str::<MinorWireAmount>(&case.json);
        assert_eq!(signed.is_ok(), case.signed, "{id}: signed");
        assert_eq!(unsigned.is_ok(), case.nonnegative, "{id}: nonnegative");
        assert_eq!(
            unsigned.as_ref().is_ok_and(|value| value.is_positive()),
            case.positive,
            "{id}: positive"
        );
        // JSON escapes are decoded before the decimal grammar is applied.
        let wire = serde_json::from_str::<serde_json::Value>(&case.json).unwrap();
        if let Ok(value) = signed {
            assert_eq!(serde_json::to_value(value).unwrap(), wire, "{id}: signed");
        }
        if let Ok(value) = unsigned {
            assert_eq!(
                serde_json::to_value(value).unwrap(),
                wire,
                "{id}: nonnegative"
            );
        }
    }
}
