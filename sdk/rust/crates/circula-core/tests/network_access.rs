use circula_core::network_access::{preflight, Binding, Refusal, Scope};
use serde::Deserialize;

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Case {
    action: String,
    scopes: Vec<String>,
    reset: bool,
    binding: String,
    member: bool,
    expected: String,
}

fn scope(s: &str) -> Scope {
    match s {
        "read" => Scope::Read,
        "write" => Scope::Write,
        _ => panic!("invalid scope"),
    }
}

#[test]
fn network_access() {
    let suite: serde_json::Value = serde_json::from_str(include_str!(
        "../../../../../docs/protocols/network-access-vectors.json"
    ))
    .unwrap();
    let cases: Vec<Case> = serde_json::from_value(suite["cases"].clone()).unwrap();
    assert_eq!(cases.len(), 96);
    for (i, c) in cases.into_iter().enumerate() {
        let scopes: Vec<_> = c.scopes.iter().map(|s| scope(s)).collect();
        let binding = match c.binding.as_str() {
            "any" => Binding::Any,
            "same" => Binding::Only("demo"),
            "other" => Binding::Only("Demo"),
            _ => panic!("invalid binding"),
        };
        let result = preflight(&scopes, c.reset, binding, "demo", scope(&c.action), |id| {
            assert_eq!(id, "demo");
            assert_ne!(c.binding, "other");
            assert!(scopes.contains(&scope(&c.action)));
            assert!(!c.reset || c.action == "read");
            c.member
        });
        let expected = match c.expected.as_str() {
            "continue" => Ok(()),
            "password-change-required" => Err(Refusal::PasswordChangeRequired),
            "forbidden" => Err(Refusal::Forbidden),
            "not-found" => Err(Refusal::NotFound),
            _ => panic!("invalid outcome"),
        };
        assert_eq!(result, expected, "case {i}");
    }
}
