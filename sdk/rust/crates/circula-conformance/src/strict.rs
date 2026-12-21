//! CPS offline JSON profile, matching strict_json_qualification.mjs.
//! Validate during decoding, before duplicate keys can disappear into a map.
use serde::de::{DeserializeSeed, Deserializer, Error, MapAccess, SeqAccess, Visitor};
use serde_json::{Map, Value};
use std::fmt;

pub(super) const MAX_BYTES: usize = 1 << 20;
const MAX_SAFE: u64 = (1 << 53) - 1;

pub(super) fn parse(mut raw: String) -> Result<Value, serde_json::Error> {
    // serde_json treats the integer token -0 as a float. Normalize only that
    // token, never strings, fractions, exponents or invalid leading zeros.
    if raw.contains("-0") {
        let mut bytes = raw.into_bytes();
        let mut quoted = false;
        let mut i = 0;
        while i < bytes.len() {
            match bytes[i] {
                b'"' => quoted = !quoted,
                b'\\' if quoted => i += 1,
                b'-' if !quoted
                    && bytes.get(i + 1) == Some(&b'0')
                    && matches!(
                        bytes.get(i + 2),
                        None | Some(b',' | b']' | b'}' | b' ' | b'\t' | b'\r' | b'\n')
                    ) =>
                {
                    bytes[i] = b' '
                }
                _ => {}
            }
            i += 1;
        }
        raw = String::from_utf8(bytes).expect("ASCII replacement preserves UTF-8");
    }
    let mut decoder = serde_json::Deserializer::from_str(&raw);
    let result = Depth(0).deserialize(&mut decoder)?;
    decoder.end()?;
    Ok(result)
}

struct Depth(u8);

impl<'de> DeserializeSeed<'de> for Depth {
    type Value = Value;
    fn deserialize<D: Deserializer<'de>>(self, decoder: D) -> Result<Value, D::Error> {
        if self.0 > 64 {
            return Err(D::Error::custom("JSON depth exceeds 64"));
        }
        decoder.deserialize_any(self)
    }
}

impl<'de> Visitor<'de> for Depth {
    type Value = Value;
    fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("CPS JSON with safe integer numbers")
    }
    fn visit_unit<E>(self) -> Result<Value, E> {
        Ok(Value::Null)
    }
    fn visit_bool<E>(self, n: bool) -> Result<Value, E> {
        Ok(n.into())
    }
    fn visit_str<E>(self, s: &str) -> Result<Value, E> {
        Ok(s.into())
    }
    fn visit_i64<E: Error>(self, n: i64) -> Result<Value, E> {
        if n.unsigned_abs() > MAX_SAFE {
            return Err(E::custom("unsafe integer"));
        }
        Ok(n.into())
    }
    fn visit_u64<E: Error>(self, n: u64) -> Result<Value, E> {
        if n > MAX_SAFE {
            return Err(E::custom("unsafe integer"));
        }
        Ok(n.into())
    }
    fn visit_seq<A: SeqAccess<'de>>(self, mut seq: A) -> Result<Value, A::Error> {
        let mut values = Vec::new();
        while let Some(value) = seq.next_element_seed(Depth(self.0 + 1))? {
            values.push(value);
        }
        Ok(Value::Array(values))
    }
    fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Value, A::Error> {
        let mut values = Map::new();
        while let Some(key) = map.next_key::<String>()? {
            if values.contains_key(&key) {
                return Err(A::Error::custom("duplicate object key"));
            }
            values.insert(key, map.next_value_seed(Depth(self.0 + 1))?);
        }
        Ok(Value::Object(values))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn offline_profile() {
        for bad in [
            r#"{"a":[{"x":1,"\u0078":2}]}"#,
            "1.0",
            "1e0",
            "-0.0",
            "-0e0",
            "00",
            "-00",
            "true false",
            "9007199254740992",
            "-9007199254740992",
            r#""\ud800""#,
        ] {
            assert!(parse(bad.into()).is_err(), "{bad}");
        }
        let nested = |n| format!("{}0{}", "[".repeat(n), "]".repeat(n));
        assert!(parse(nested(64)).is_ok());
        assert!(parse(nested(65)).is_err());
        assert_eq!(
            parse(r#"[-0,"-0","\"-0",9007199254740991,-9007199254740991]"#.into()).unwrap(),
            serde_json::json!([0, "-0", "\"-0", 9007199254740991i64, -9007199254740991i64])
        );
    }
}
