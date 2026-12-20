use alloc::vec::Vec;

/// Applies Go `encoding/json.Marshal`'s HTML-safe escapes (`<`, `>`, `&`,
/// U+2028, U+2029) to compact `serde_json` output so canonical JSON bytes match
/// Go byte-for-byte.
pub(crate) fn go_escape_json_bytes(raw: Vec<u8>) -> Vec<u8> {
    if !raw.iter().any(|&b| matches!(b, b'<' | b'>' | b'&' | 0xE2)) {
        return raw;
    }
    let mut out = Vec::with_capacity(raw.len().saturating_add(16));
    let mut i = 0;
    while i < raw.len() {
        match raw[i] {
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
