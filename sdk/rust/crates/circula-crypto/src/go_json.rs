use alloc::vec::Vec;

/// Applies Go `encoding/json.Marshal`'s HTML-safe escapes (`<`, `>`, `&`,
/// U+2028, U+2029) and `\u0008`/`\u000c` control-character escapes (for
/// `serde_json`'s `\b`/`\f`) to compact `serde_json` output so canonical JSON
/// bytes match Go byte-for-byte.
pub(crate) fn go_escape_json_bytes(raw: Vec<u8>) -> Vec<u8> {
    if !raw
        .iter()
        .any(|&b| matches!(b, b'\\' | b'<' | b'>' | b'&' | 0xE2))
    {
        return raw;
    }
    let mut out = Vec::with_capacity(raw.len().saturating_add(16));
    let mut i = 0;
    while i < raw.len() {
        match raw[i] {
            b'\\' if i + 1 < raw.len() => match raw[i + 1] {
                b'\\' => {
                    out.extend_from_slice(br"\\");
                    i += 2;
                }
                b'b' => {
                    out.extend_from_slice(br"\u0008");
                    i += 2;
                }
                b'f' => {
                    out.extend_from_slice(br"\u000c");
                    i += 2;
                }
                next => {
                    out.push(b'\\');
                    out.push(next);
                    i += 2;
                }
            },
            b'<' => {
                out.extend_from_slice(br"\u003c");
                i += 1;
            }
            b'>' => {
                out.extend_from_slice(br"\u003e");
                i += 1;
            }
            b'&' => {
                out.extend_from_slice(br"\u0026");
                i += 1;
            }
            0xE2 if i + 2 < raw.len() && raw[i + 1] == 0x80 && raw[i + 2] == 0xA8 => {
                out.extend_from_slice(br"\u2028");
                i += 3;
            }
            0xE2 if i + 2 < raw.len() && raw[i + 1] == 0x80 && raw[i + 2] == 0xA9 => {
                out.extend_from_slice(br"\u2029");
                i += 3;
            }
            byte => {
                out.push(byte);
                i += 1;
            }
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn escapes_match_go_json_marshal() {
        let input = "a\x08b\x0cc\\bd\\f<e>f&g\u{2028}h\u{2029}i\nj";
        let raw = serde_json::to_vec(&input).expect("serialize");
        let got = go_escape_json_bytes(raw);
        let want = br#""a\u0008b\u000cc\\bd\\f\u003ce\u003ef\u0026g\u2028h\u2029i\nj""#;
        assert_eq!(got.as_slice(), want);
    }

    #[test]
    fn fast_path_and_other_escapes_preserved() {
        let plain = br#"{"hello":"world"}"#.to_vec();
        assert_eq!(go_escape_json_bytes(plain.clone()), plain);

        let mixed = br#"{"s":"\\\b\\\f\t\r\n\"\/"}"#.to_vec();
        let got = go_escape_json_bytes(mixed);
        assert_eq!(got.as_slice(), br#"{"s":"\\\u0008\\\u000c\t\r\n\"\/"}"#);

        // Literal backslash-b and backslash-f remain untouched.
        let literal = br#"{"s":"\\b\\f"}"#.to_vec();
        assert_eq!(go_escape_json_bytes(literal.clone()), literal);

        // Trailing bare backslash does not panic.
        let dangling = br#"\"#.to_vec();
        assert_eq!(go_escape_json_bytes(dangling.clone()), dangling);
    }
}
