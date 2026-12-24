//go:build ignore

// Command gen_go_json_vectors emits the Go side of the Rust/Go canonical JSON
// differential fixture (tests/go_json_differential.rs).
//
// The Rust SDK re-implements Go's encoding/json.Marshal byte output for three
// signed or hashed payload families. This generator marshals the same payloads
// with the real encoding/json and records the resulting bytes, HMACs and
// digests. The Rust test recomputes each one through the public circula-crypto
// API and requires byte equality. Nothing here is an oracle written by hand.
//
// Mirrored payload families (struct layout, field order and tags copied from
// the app; the app types live in package main or internal packages and cannot
// be imported from a standalone generator):
//
//   - audit anchor MAC preimage: cmd/circula/auditanchor.go (auditAnchor, anchorMAC)
//   - backup manifest v2 MAC preimage: cmd/circula/snapshot.go (Manifest, manifestMAC)
//   - idempotency fingerprint payloads: internal/service (ProposeInput, TxRef,
//     ReverseInput, fingerprint) and internal/repository (HistoricalLimitCoverage)
//
// The mirrors are guarded: the generator refuses to run unless the app source
// still contains the exact field and marshal lines it copies (see sourceGuards).
//
// Regenerate, from the repository root (standard library only):
//
//	GOEXPERIMENT=nojsonv2 go run sdk/rust/crates/circula-conformance/tools/gen_go_json_vectors.go \
//	    -out sdk/rust/crates/circula-conformance/tests/fixtures/go_json_vectors.json
//
// Output is deterministic: no clock, no randomness, no map iteration. Running it
// twice yields identical bytes. The fixture is pure ASCII.
//
// GOEXPERIMENT=nojsonv2 pins the classic encoding/json implementation, which is
// what Go 1.26 (the go.mod toolchain used by CI) always uses. Go 1.27 enables
// the jsonv2-backed implementation by default, which writes a raw U+FFFD where
// 1.26 writes the six ASCII bytes \ufffd for invalid UTF-8. The generator
// aborts if it detects that difference so the committed fixture cannot silently
// change with the local toolchain.
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	fixtureSchema = "circula.conformance.go-json-differential/1"

	// Test-only keys. They sign nothing real.
	anchorKey   = "go-json-differential-anchor-key"
	manifestKey = "go-json-differential-manifest-key"

	netHash  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	platHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// ---- Mirrors of the app types (field order and tags are load bearing). ----

// cmd/circula/auditanchor.go
type anchorCheckpoint struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

type anchorNetwork struct {
	NetworkID string `json:"network_id"`
	Slug      string `json:"slug"`
	Seq       int64  `json:"seq"`
	Hash      string `json:"hash"`
}

type auditAnchor struct {
	Version   int               `json:"version"`
	CreatedAt string            `json:"created_at"`
	DBID      string            `json:"db_id"`
	Networks  []anchorNetwork   `json:"networks"`
	Platform  *anchorCheckpoint `json:"platform,omitempty"`
	MAC       string            `json:"mac,omitempty"`
}

func anchorMAC(a auditAnchor, key []byte) (string, error) {
	a.MAC = ""
	b, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil)), nil
}

// internal/repository/credit_limits.go
type historicalLimitCoverage struct {
	Status                 string `json:"status"`
	CheckedDebits          int64  `json:"checked_debits"`
	SystemDebits           int64  `json:"system_debits"`
	LegacyUnverifiedDebits int64  `json:"legacy_unverified_debits"`
	UnverifiableDebits     int64  `json:"unverifiable_debits"`
}

// cmd/circula/snapshot.go
type ledgerSummary struct {
	Status           string                   `json:"status"`
	Networks         int                      `json:"networks"`
	Failing          int                      `json:"failing_networks"`
	Reason           string                   `json:"reason,omitempty"`
	PlatformAudit    string                   `json:"platform_audit,omitempty"`
	HistoricalLimits *historicalLimitCoverage `json:"historical_limit_coverage,omitempty"`
}

type manifest struct {
	Format          int           `json:"format"`
	CreatedAt       time.Time     `json:"created_at"`
	Reason          string        `json:"reason"`
	AppVersion      string        `json:"app_version"`
	SchemaVersion   int           `json:"schema_version"`
	File            string        `json:"file"`
	Bytes           int64         `json:"bytes"`
	SHA256          string        `json:"sha256"`
	Integrity       string        `json:"integrity_check"`
	Ledger          ledgerSummary `json:"ledger_verification"`
	Encrypted       bool          `json:"encrypted"`
	Cipher          string        `json:"cipher,omitempty"`
	PlaintextBytes  int64         `json:"plaintext_bytes,omitempty"`
	PlaintextSHA256 string        `json:"plaintext_sha256,omitempty"`
	HMACVersion     int           `json:"hmac_version,omitempty"`
	HMAC            string        `json:"hmac_sha256,omitempty"`
	Plaintext       bool          `json:"plaintext,omitempty"`
	Purpose         string        `json:"purpose,omitempty"`
	BackupSeq       int64         `json:"backup_seq,omitempty"`
}

const manifestHMACVersion = 2

// manifestV2Payload is the JSON half of manifestMAC for HMACVersion 2.
func manifestV2Payload(m *manifest) ([]byte, error) {
	payload := *m
	payload.HMAC, payload.File = "", ""
	payload.CreatedAt = payload.CreatedAt.UTC()
	return json.Marshal(payload)
}

func manifestMAC(m *manifest, key []byte) (string, error) {
	b, err := manifestV2Payload(m)
	if err != nil {
		return "", err
	}
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte("circula-backup-v2\n"))
	_, _ = h.Write(b)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// internal/service
type direction string

type proposeInput struct {
	CounterpartyID string
	Direction      direction
	Amount         int64
	ListingID      string
	Note           string
	IdempotencyKey string `json:"-"`
}

type txRef struct {
	TxID           string
	IdempotencyKey string `json:"-"`
}

type reverseInput struct {
	TxID           string
	Amount         int64
	Reason         string
	IdempotencyKey string `json:"-"`
}

func fingerprint(payload any) (canonical []byte, sum string) {
	b, _ := json.Marshal(payload)
	s := sha256.Sum256(b)
	return b, hex.EncodeToString(s[:])
}

// sourceGuards pins the app source lines mirrored above. Whitespace is
// normalised so gofmt realignment does not trip the guard.
var sourceGuards = map[string][]string{
	"cmd/circula/auditanchor.go": {
		"type anchorCheckpoint struct {",
		"Seq int64 `json:\"seq\"`",
		"Hash string `json:\"hash\"`",
		"type anchorNetwork struct {",
		"NetworkID string `json:\"network_id\"`",
		"Slug string `json:\"slug\"`",
		"type auditAnchor struct {",
		"Version int `json:\"version\"`",
		"CreatedAt string `json:\"created_at\"`",
		"DBID string `json:\"db_id\"`",
		"Networks []anchorNetwork `json:\"networks\"`",
		"Platform *anchorCheckpoint `json:\"platform,omitempty\"`",
		"MAC string `json:\"mac,omitempty\"`",
		"a.MAC = \"\"",
		"b, err := json.Marshal(a)",
		"m := hmac.New(sha256.New, key)",
		"m.Write(b)",
		"b, err := json.MarshalIndent(a, \"\", \"  \")",
	},
	"cmd/circula/snapshot.go": {
		"const manifestHMACVersion = 2",
		"type LedgerSummary struct {",
		"Status string `json:\"status\"`",
		"Networks int `json:\"networks\"`",
		"Failing int `json:\"failing_networks\"`",
		"Reason string `json:\"reason,omitempty\"`",
		"PlatformAudit string `json:\"platform_audit,omitempty\"` // absent in historical manifests",
		"HistoricalLimits *service.HistoricalLimitCoverage `json:\"historical_limit_coverage,omitempty\"`",
		"type Manifest struct {",
		"Format int `json:\"format\"`",
		"CreatedAt time.Time `json:\"created_at\"`",
		"Reason string `json:\"reason\"`",
		"AppVersion string `json:\"app_version\"`",
		"SchemaVersion int `json:\"schema_version\"`",
		"File string `json:\"file\"`",
		"Bytes int64 `json:\"bytes\"`",
		"SHA256 string `json:\"sha256\"`",
		"Integrity string `json:\"integrity_check\"`",
		"Ledger LedgerSummary `json:\"ledger_verification\"`",
		"Encrypted bool `json:\"encrypted\"`",
		"Cipher string `json:\"cipher,omitempty\"`",
		"PlaintextBytes int64 `json:\"plaintext_bytes,omitempty\"`",
		"PlaintextSHA256 string `json:\"plaintext_sha256,omitempty\"`",
		"HMACVersion int `json:\"hmac_version,omitempty\"`",
		"HMAC string `json:\"hmac_sha256,omitempty\"`",
		"Plaintext bool `json:\"plaintext,omitempty\"`",
		"Purpose string `json:\"purpose,omitempty\"`",
		"BackupSeq int64 `json:\"backup_seq,omitempty\"`",
		"payload := *m",
		"payload.HMAC, payload.File = \"\", \"\"",
		"payload.CreatedAt = payload.CreatedAt.UTC()",
		"b, err := json.Marshal(payload)",
		"_, _ = h.Write([]byte(\"circula-backup-v2\\n\"))",
		"b, err := json.MarshalIndent(m, \"\", \"  \")",
	},
	"internal/repository/credit_limits.go": {
		"type HistoricalLimitCoverage struct {",
		"Status string `json:\"status\"`",
		"CheckedDebits int64 `json:\"checked_debits\"`",
		"SystemDebits int64 `json:\"system_debits\"`",
		"LegacyUnverifiedDebits int64 `json:\"legacy_unverified_debits\"`",
		"UnverifiableDebits int64 `json:\"unverifiable_debits\"`",
	},
	"internal/service/transactions.go": {
		"type Direction string",
		"ProposerPays Direction = \"pay\"",
		"ProposerIsPaid Direction = \"request\"",
		"type ProposeInput struct {",
		"CounterpartyID string // member id",
		"Direction Direction",
		"Amount int64 // minor units, > 0",
		"ListingID string",
		"Note string",
		"IdempotencyKey string `json:\"-\"`",
		"type TxRef struct {",
		"TxID string",
	},
	"internal/service/reversal.go": {
		"type ReverseInput struct {",
		"TxID string",
		"Amount int64 // minor units; 0 = the full remaining reversible amount",
		"Reason string",
		"IdempotencyKey string `json:\"-\"`",
	},
	"internal/service/idempotency.go": {
		"func fingerprint(payload any) string {",
		"b, _ := json.Marshal(payload)",
		"sum := sha256.Sum256(b)",
	},
}

func normalize(s string) string { return strings.Join(strings.Fields(s), " ") }

// containsLine reports whether a normalised source line equals want, ignoring a
// trailing // comment on the source line.
func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want || strings.HasPrefix(l, want+" //") {
			return true
		}
	}
	return false
}

func checkSourceGuards() error {
	// Deterministic order for error messages.
	paths := make([]string, 0, len(sourceGuards))
	for p := range sourceGuards {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s (run from the repository root): %w", path, err)
		}
		var lines []string
		for _, line := range strings.Split(string(raw), "\n") {
			lines = append(lines, normalize(line))
		}
		for _, want := range sourceGuards[path] {
			if !containsLine(lines, normalize(want)) {
				return fmt.Errorf("%s no longer contains the mirrored line %q; update the mirror in this generator", path, want)
			}
		}
	}
	return nil
}

// checkEncoderBehavior aborts when the toolchain's encoding/json differs from
// the classic implementation the fixture is pinned to.
func checkEncoderBehavior() error {
	b, _ := json.Marshal("\xff")
	if string(b) != `"\ufffd"` {
		return fmt.Errorf("encoding/json wrote %q for invalid UTF-8, want the ASCII escape; rerun with GOEXPERIMENT=nojsonv2", b)
	}
	return nil
}

// ---- Probe strings. ----

type probe struct {
	ID    string
	Desc  string
	Value string
	// Single marks long strings that are placed in one field only, to bound the
	// fixture size.
	Single bool
}

func probes() []probe {
	var ps []probe
	add := func(id, desc, v string) { ps = append(ps, probe{ID: id, Desc: desc, Value: v}) }

	add("empty", "empty string", "")
	add("ascii", "plain ASCII", "plain-ascii 0123456789 ~!@#$%^*()_+-=[]{}|;:',.?")

	add("html_lt", "less-than", "<")
	add("html_gt", "greater-than", ">")
	add("html_amp", "ampersand", "&")
	add("html_mix", "markup with quotes and entity", `<script>alert("x")&amp;</script>`)
	add("html_adjacent", "adjacent HTML-sensitive characters", "<<>>&&<>&")

	add("u2028", "U+2028 LINE SEPARATOR", "\u2028")
	add("u2029", "U+2029 PARAGRAPH SEPARATOR", "\u2029")
	add("u2028_u2029", "U+2028 then U+2029", "\u2028\u2029")
	add("u2028_embedded", "U+2028 and U+2029 inside ASCII", "a\u2028b\u2029c")
	add("u2027_near_miss", "U+2027 shares the E2 80 prefix with U+2028 but is not escaped", "\u2027")
	add("u202a_near_miss", "U+202A shares the E2 80 prefix with U+2028 but is not escaped", "\u202a")
	add("u202e_rlo", "U+202E RIGHT-TO-LEFT OVERRIDE is not escaped by Go", "a\u202eb")

	for c := 0; c < 0x20; c++ {
		desc := fmt.Sprintf("C0 control U+%04X", c)
		switch c {
		case 0x08:
			desc += " (backspace; Go writes \\b)"
		case 0x09:
			desc += " (tab; Go writes \\t)"
		case 0x0a:
			desc += " (newline; Go writes \\n)"
		case 0x0c:
			desc += " (form feed; Go writes \\f)"
		case 0x0d:
			desc += " (carriage return; Go writes \\r)"
		}
		add(fmt.Sprintf("ctl_%02x", c), desc, string(rune(c)))
	}
	var allC0 strings.Builder
	for c := 0; c < 0x20; c++ {
		allC0.WriteByte(byte(c))
	}
	add("ctl_all_c0", "every C0 control 0x00..0x1f in order", allC0.String())
	add("ctl_named_five", "backspace, form feed, tab, newline, carriage return", "\b\f\t\n\r")
	add("ctl_between_text", "controls embedded in text", "a\x08b\x0cc\td\ne\rf\x00g\x1fh")

	add("del", "DEL 0x7f (Go does not escape it)", "\x7f")
	add("c1_nel", "U+0085 NEXT LINE (C1 control, not escaped)", "\u0085")
	add("c1_9f", "U+009F (C1 control, not escaped)", "\u009f")

	add("astral_emoji", "U+1F600", "\U0001F600")
	add("astral_u10000", "U+10000 first astral scalar", "\U00010000")
	add("astral_u10ffff", "U+10FFFF last scalar", "\U0010FFFF")
	add("astral_clef", "U+1D11E musical symbol", "\U0001D11E")
	add("astral_pair", "two adjacent astral scalars", "\U0001F600\U0001F600")
	add("astral_with_html", "astral next to HTML-sensitive characters", "<\U0001F600&\U0001F600>")

	add("bmp_e_acute", "U+00E9", "\u00e9")
	add("bmp_combining", "e plus U+0301 combining acute", "e\u0301")
	add("bmp_d7ff", "U+D7FF just below the surrogate range", "\ud7ff")
	add("bmp_e000", "U+E000 just above the surrogate range", "\ue000")
	add("bmp_fffd_valid", "valid U+FFFD (written raw, unlike an invalid byte)", "\ufffd")
	add("bmp_fffe", "U+FFFE noncharacter", "\ufffe")
	add("bmp_ffff", "U+FFFF noncharacter", "\uffff")
	add("bmp_bom", "U+FEFF byte order mark", "\ufeff")
	add("bmp_zwsp", "U+200B zero width space", "\u200b")
	add("bmp_cjk", "CJK text", "\u65e5\u672c\u8a9e")

	add("bs_one", "one literal backslash", `\`)
	add("bs_two", "two literal backslashes", `\\`)
	add("bs_b_literal", "backslash followed by the letter b", `\b`)
	add("bs_f_literal", "backslash followed by the letter f", `\f`)
	add("bs_u0008_literal", "backslash u 0008 as text", `\u0008`)
	add("bs_n_literal", "backslash followed by the letter n", `\n`)
	add("bs_then_backspace", "literal backslash then the backspace control", "\\\b")
	add("bs_then_formfeed", "literal backslash then the form feed control", "\\\f")
	add("bs2_b_literal", "two backslashes then the letter b", `\\b`)
	add("bs2_then_backspace", "two backslashes then the backspace control", "\\\\\b")
	add("backspace_then_bs_b", "backspace control then backslash b", "\b\\b")
	add("formfeed_then_bs_f", "form feed control then backslash f", "\f\\f")
	add("bs_b_then_backspace", "backslash b then backspace control", "\\b\b")
	add("quote", "double quote", `"`)
	add("bs_quote", "backslash then double quote", `\"`)
	add("slash", "forward slash (not escaped)", "/")
	add("bs_at_end", "string ending in a backslash", `end\`)
	add("bs_at_start", "string starting with a backslash", `\start`)
	add("mix_everything", "HTML, separators, controls, DEL, backslashes, astral", "a<\b&\f>\u2028\u2029\x00\x1f\x7f\\b\\\b\U0001F600\"/")

	// Invalid UTF-8. The Rust API takes &str and String, so these inputs cannot
	// be expressed there; they are kept to pin Go's behaviour and to exercise
	// Rust on the files Go writes for them.
	add("inv_ff", "lone 0xFF", "\xff")
	add("inv_c3_truncated", "truncated 2-byte sequence", "\xc3")
	add("inv_e2_80_truncated", "truncated U+2028 prefix E2 80", "\xe2\x80")
	add("inv_e2_alone", "lone lead byte E2", "\xe2")
	add("inv_e2_80_then_gt", "truncated U+2028 prefix then an HTML character", "\xe2\x80>")
	add("inv_overlong_c0af", "overlong encoding of '/'", "\xc0\xaf")
	add("inv_surrogate_ed", "UTF-8 encoded surrogate U+D800", "\xed\xa0\x80")
	add("inv_above_10ffff", "F4 90 80 80 (above U+10FFFF)", "\xf4\x90\x80\x80")
	add("inv_lone_continuation", "lone continuation byte", "\x80")
	add("inv_embedded", "invalid byte between ASCII letters", "a\xffb")

	long := func(n int, unit string) string {
		var b strings.Builder
		for b.Len() < n {
			b.WriteString(unit)
		}
		return b.String()
	}
	ps = append(ps,
		probe{ID: "long_ascii_1024", Desc: "1024 bytes of plain ASCII", Value: long(1024, "0123456789abcdef"), Single: true},
		probe{ID: "long_mixed_1024", Desc: "1024+ bytes cycling HTML, separators, controls, backslashes, astral, accents",
			Value: long(1024, "<>&\u2028\u2029\b\f\t\n\r\\b\\f\x00\x1f\x7f\u00e9\U0001F600\"/"), Single: true},
		probe{ID: "long_backslashes_513", Desc: "513 consecutive backslashes (odd count)", Value: strings.Repeat(`\`, 513), Single: true},
	)
	return ps
}

// ---- Fixture shapes. ----

type probeOut struct {
	ID        string `json:"id"`
	Desc      string `json:"description"`
	ValueHex  string `json:"value_hex"`
	ValidUTF8 bool   `json:"valid_utf8"`
}

type anchorCase struct {
	ID    string       `json:"id"`
	Probe string       `json:"probe,omitempty"`
	Input *auditAnchor `json:"input,omitempty"` // omitted when a field holds invalid UTF-8
	// Go bytes of json.Marshal(anchor with MAC cleared): the HMAC preimage.
	GoCanonicalHex string `json:"go_canonical_hex"`
	GoMAC          string `json:"go_mac"`
	// The file cmdAuditAnchor writes (MarshalIndent plus newline), MAC set.
	// Present only for the structural cases and the curated probe subset.
	GoFile string `json:"go_file,omitempty"`
	// What Go itself computes after reading its own file back. The canonical
	// bytes are written only when they differ from GoCanonicalHex.
	GoRereadCanonicalHex string `json:"go_reread_canonical_hex,omitempty"`
	GoRereadVerifies     bool   `json:"go_reread_verifies"`
}

type manifestCase struct {
	ID    string    `json:"id"`
	Probe string    `json:"probe,omitempty"`
	Input *manifest `json:"input,omitempty"`
	// Go bytes of the v2 JSON payload (the part after the domain prefix).
	GoCanonicalHex string `json:"go_canonical_hex"`
	GoMAC          string `json:"go_mac"`
	// The file writeManifest writes (MarshalIndent plus newline), HMAC set.
	// Present only for the structural cases and the curated probe subset.
	GoFile               string `json:"go_file,omitempty"`
	GoRereadCanonicalHex string `json:"go_reread_canonical_hex,omitempty"`
	GoRereadVerifies     bool   `json:"go_reread_verifies"`
}

type serviceCase struct {
	ID             string          `json:"id"`
	Probe          string          `json:"probe,omitempty"`
	Kind           string          `json:"kind"`
	Payload        json.RawMessage `json:"payload"`
	GoCanonicalHex string          `json:"go_canonical_hex"`
	GoSHA256       string          `json:"go_sha256"`
}

type fixture struct {
	Schema        string         `json:"schema"`
	Generator     string         `json:"generator"`
	Encoder       string         `json:"encoder"`
	AnchorKey     string         `json:"anchor_key"`
	ManifestKey   string         `json:"manifest_key"`
	Probes        []probeOut     `json:"probes"`
	AnchorCases   []anchorCase   `json:"anchor_cases"`
	ManifestCases []manifestCase `json:"manifest_cases"`
	ServiceCases  []serviceCase  `json:"service_cases"`
}

// fileProbe selects the probes whose Go-written file is kept in the fixture, to
// bound its size: every invalid UTF-8 probe plus a curated representative set.
func fileProbe(id string) bool {
	if strings.HasPrefix(id, "inv_") {
		return true
	}
	switch id {
	case "empty", "ascii", "html_mix", "u2028_u2029", "ctl_named_five", "ctl_all_c0", "del",
		"astral_emoji", "bs_then_backspace", "bs_then_formfeed", "bs_b_literal", "bmp_fffd_valid",
		"mix_everything":
		return true
	}
	return false
}

func mustMarshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// ---- Anchor cases. ----

func buildAnchorCase(id, probeID string, a auditAnchor, representable bool) anchorCase {
	includeFile := probeID == "" || fileProbe(probeID)
	key := []byte(anchorKey)
	canon := mustMarshal(withoutMAC(a))
	mac, err := anchorMAC(a, key)
	if err != nil {
		panic(err)
	}
	signed := a
	signed.MAC = mac
	file, err := json.MarshalIndent(signed, "", "  ")
	if err != nil {
		panic(err)
	}
	file = append(file, '\n')

	var reread auditAnchor
	if err := json.Unmarshal(file, &reread); err != nil {
		panic(err)
	}
	rereadMAC, err := anchorMAC(reread, key)
	if err != nil {
		panic(err)
	}
	c := anchorCase{
		ID:               id,
		Probe:            probeID,
		GoCanonicalHex:   hex.EncodeToString(canon),
		GoMAC:            mac,
		GoRereadVerifies: rereadMAC == mac,
	}
	if includeFile {
		c.GoFile = string(file)
		if rc := mustMarshal(withoutMAC(reread)); !bytes.Equal(rc, canon) {
			c.GoRereadCanonicalHex = hex.EncodeToString(rc)
		}
	}
	if representable {
		in := a
		in.MAC = ""
		c.Input = &in
	}
	return c
}

func withoutMAC(a auditAnchor) auditAnchor {
	a.MAC = ""
	return a
}

func anchorCases(ps []probe) []anchorCase {
	var out []anchorCase
	net := func(id, slug string, seq int64) anchorNetwork {
		return anchorNetwork{NetworkID: id, Slug: slug, Seq: seq, Hash: netHash}
	}

	// Structural cases.
	out = append(out,
		buildAnchorCase("anchor/v2_basic", "", auditAnchor{
			Version: 2, CreatedAt: "2026-12-19T05:00:00Z", DBID: "7e30d24087e4cf26",
			Networks: []anchorNetwork{net("net-1", "alpha", 7)},
			Platform: &anchorCheckpoint{Seq: 3, Hash: platHash},
		}, true),
		buildAnchorCase("anchor/v2_empty_scope", "", auditAnchor{
			Version: 2, CreatedAt: "2026-12-19T05:00:00Z",
			Networks: []anchorNetwork{}, Platform: &anchorCheckpoint{},
		}, true),
		buildAnchorCase("anchor/v2_network_empty_scope", "", auditAnchor{
			Version: 2, CreatedAt: "2026-12-19T05:00:00Z", DBID: "7e30d24087e4cf26",
			Networks: []anchorNetwork{{NetworkID: "net-empty", Slug: "empty"}},
			Platform: &anchorCheckpoint{Seq: 1, Hash: platHash},
		}, true),
		buildAnchorCase("anchor/v1_networks_only", "", auditAnchor{
			Version: 1, CreatedAt: "2026-01-01T00:00:00Z", DBID: "0123456789abcdef",
			Networks: []anchorNetwork{net("net-1", "alpha", 1), net("net-2", "beta", 9)},
		}, true),
		buildAnchorCase("anchor/v2_many_networks", "", auditAnchor{
			Version: 2, CreatedAt: "2026-12-19T05:00:00Z", DBID: "7e30d24087e4cf26",
			Networks: []anchorNetwork{net("net-1", "a", 1), net("net-2", "b", 2), net("net-3", "c", 3), net("net-4", "d", 4)},
			Platform: &anchorCheckpoint{Seq: 10, Hash: platHash},
		}, true),
		buildAnchorCase("anchor/v2_seq_int64_max", "", auditAnchor{
			Version: 2, CreatedAt: "2026-12-19T05:00:00Z", DBID: "7e30d24087e4cf26",
			Networks: []anchorNetwork{net("net-1", "alpha", 9223372036854775807)},
			Platform: &anchorCheckpoint{Seq: 9223372036854775807, Hash: platHash},
		}, true),
	)

	// Probe cases: the probe fills every free-text field. network_id and db_id
	// carry a non-empty ASCII prefix so Rust's structural validation (non-empty
	// network_id, db_id required for non-empty scopes) accepts the document.
	for _, p := range ps {
		valid := utf8.ValidString(p.Value)
		a := auditAnchor{
			Version: 2, CreatedAt: p.Value, DBID: "d:" + p.Value,
			Networks: []anchorNetwork{
				net("n:"+p.Value, "alpha", 7),
				{NetworkID: "m", Slug: p.Value, Seq: 2, Hash: netHash},
			},
			Platform: &anchorCheckpoint{Seq: 3, Hash: platHash},
		}
		if p.Single {
			a.CreatedAt, a.DBID = "2026-12-19T05:00:00Z", "7e30d24087e4cf26"
			a.Networks = []anchorNetwork{{NetworkID: "net-1", Slug: p.Value, Seq: 7, Hash: netHash}}
		}
		out = append(out, buildAnchorCase("anchor/probe/"+p.ID, p.ID, a, valid))
	}
	return out
}

// ---- Manifest cases. ----

func baseManifest() manifest {
	return manifest{
		Format:        1,
		CreatedAt:     time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		Reason:        "manual",
		AppVersion:    "v1.0",
		SchemaVersion: 16,
		File:          "snapshot.db",
		Bytes:         123,
		SHA256:        "abcdef",
		Integrity:     "ok",
		Ledger:        ledgerSummary{Status: "ok", Networks: 2},
		HMACVersion:   manifestHMACVersion,
	}
}

func buildManifestCase(id, probeID string, m manifest, representable bool) manifestCase {
	includeFile := probeID == "" || fileProbe(probeID)
	key := []byte(manifestKey)
	m.HMACVersion = manifestHMACVersion
	m.HMAC = ""
	canon, err := manifestV2Payload(&m)
	if err != nil {
		panic(err)
	}
	mac, err := manifestMAC(&m, key)
	if err != nil {
		panic(err)
	}
	signed := m
	signed.HMAC = mac
	file, err := json.MarshalIndent(&signed, "", "  ")
	if err != nil {
		panic(err)
	}
	file = append(file, '\n')

	var reread manifest
	if err := json.Unmarshal(file, &reread); err != nil {
		panic(err)
	}
	rereadCanon, err := manifestV2Payload(&reread)
	if err != nil {
		panic(err)
	}
	rereadMAC, err := manifestMAC(&reread, key)
	if err != nil {
		panic(err)
	}
	c := manifestCase{
		ID:               id,
		Probe:            probeID,
		GoCanonicalHex:   hex.EncodeToString(canon),
		GoMAC:            mac,
		GoRereadVerifies: rereadMAC == mac,
	}
	if includeFile {
		c.GoFile = string(file)
		if !bytes.Equal(rereadCanon, canon) {
			c.GoRereadCanonicalHex = hex.EncodeToString(rereadCanon)
		}
	}
	if representable {
		in := m
		c.Input = &in
	}
	return c
}

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

func manifestCases(ps []probe) []manifestCase {
	var out []manifestCase

	full := func() manifest {
		m := baseManifest()
		m.Encrypted = true
		m.Cipher = "AES-256-GCM"
		m.PlaintextBytes = 4096
		m.PlaintextSHA256 = "0123456789abcdef"
		m.BackupSeq = 42
		m.Ledger = ledgerSummary{
			Status: "failed", Networks: 3, Failing: 1, Reason: "older schema", PlatformAudit: "ok",
			HistoricalLimits: &historicalLimitCoverage{Status: "partial", CheckedDebits: 10, SystemDebits: 2, LegacyUnverifiedDebits: 3, UnverifiableDebits: 1},
		}
		return m
	}

	minimal := baseManifest()
	plain := baseManifest()
	plain.Plaintext = true
	plain.Purpose = "synthetic-dev-test"
	maxes := full()
	maxes.Bytes, maxes.PlaintextBytes, maxes.BackupSeq = 9223372036854775807, 9223372036854775807, 9223372036854775807
	maxes.SchemaVersion = 2147483647
	maxes.Ledger.Networks, maxes.Ledger.Failing = 2147483647, 2147483647
	maxes.Ledger.HistoricalLimits.CheckedDebits = 9223372036854775807

	out = append(out,
		buildManifestCase("manifest/minimal", "", minimal, true),
		buildManifestCase("manifest/all_optional_fields", "", full(), true),
		buildManifestCase("manifest/plaintext_purpose", "", plain, true),
		buildManifestCase("manifest/int_extremes", "", maxes, true),
	)

	// Timestamps: the payload normalises created_at to UTC RFC3339Nano.
	for _, ts := range []struct{ id, v string }{
		{"utc_seconds", "2026-01-02T03:04:05Z"},
		{"utc_nanos", "2026-01-02T03:04:05.123456789Z"},
		{"utc_trailing_zeros", "2026-01-02T03:04:05.120Z"},
		{"utc_one_nano", "2026-01-02T03:04:05.000000001Z"},
		{"offset_plus_0530", "2026-01-02T08:34:05+05:30"},
		{"offset_minus_0800_next_day", "2026-01-02T20:30:00.5-08:00"},
		{"offset_year_rollover", "2026-12-31T23:59:59.999999999-05:00"},
		{"leap_day", "2024-02-29T12:00:00Z"},
		{"epoch", "1970-01-01T00:00:00Z"},
		{"before_epoch_fraction", "1969-12-31T23:59:59.5Z"},
		{"year_0001", "0001-01-01T00:00:00Z"},
		{"year_9999", "9999-12-31T23:59:59.999999999Z"},
	} {
		m := baseManifest()
		m.CreatedAt = mustTime(ts.v)
		out = append(out, buildManifestCase("manifest/time/"+ts.id, "", m, true))
	}

	// Probe cases: the probe fills several free-text fields. File and the HMAC are
	// excluded from the payload; File carries the probe to prove that.
	for _, p := range ps {
		valid := utf8.ValidString(p.Value)
		m := full()
		m.File = p.Value
		if p.Single {
			m = baseManifest()
			m.Reason = p.Value
		} else {
			// Escaping is applied to the whole document, so a spread of top-level,
			// omitempty, nested and nested-pointer fields is enough.
			m.Reason, m.Cipher, m.Purpose = p.Value, p.Value, p.Value
			m.Ledger.Reason = p.Value
			m.Ledger.HistoricalLimits.Status = p.Value
		}
		out = append(out, buildManifestCase("manifest/probe/"+p.ID, p.ID, m, valid))
	}
	return out
}

// ---- Service fingerprint cases. ----

func buildServiceCase(id, probeID, kind string, payload any) serviceCase {
	canon, sum := fingerprint(payload)
	return serviceCase{
		ID: id, Probe: probeID, Kind: kind,
		Payload:        json.RawMessage(canon),
		GoCanonicalHex: hex.EncodeToString(canon),
		GoSHA256:       sum,
	}
}

func serviceCases(ps []probe) []serviceCase {
	out := []serviceCase{
		buildServiceCase("service/propose_pay", "", "propose",
			&proposeInput{CounterpartyID: "member-b", Direction: "pay", Amount: 60, IdempotencyKey: "pay"}),
		buildServiceCase("service/propose_request_max", "", "propose",
			&proposeInput{CounterpartyID: "member-a", Direction: "request", Amount: 9223372036854775807, ListingID: "listing-1", Note: "n", IdempotencyKey: "request"}),
		buildServiceCase("service/tx_ref", "", "tx_ref", &txRef{TxID: "tx-000001", IdempotencyKey: "accept"}),
		buildServiceCase("service/reverse_full", "", "reverse", &reverseInput{TxID: "tx-000001", Amount: 0, Reason: "r", IdempotencyKey: "full"}),
	}
	for _, p := range ps {
		if !utf8.ValidString(p.Value) || p.Single {
			continue // not expressible as a Rust String, or too large to repeat per kind
		}
		out = append(out,
			buildServiceCase("service/probe/"+p.ID+"/propose", p.ID, "propose",
				&proposeInput{CounterpartyID: p.Value, Direction: "pay", Amount: 1, ListingID: p.Value, Note: p.Value, IdempotencyKey: "k"}),
			buildServiceCase("service/probe/"+p.ID+"/tx_ref", p.ID, "tx_ref",
				&txRef{TxID: p.Value, IdempotencyKey: "k"}),
			buildServiceCase("service/probe/"+p.ID+"/reverse", p.ID, "reverse",
				&reverseInput{TxID: p.Value, Amount: 1, Reason: p.Value, IdempotencyKey: "k"}),
		)
	}
	return out
}

// ---- Output. ----

// asciiOnly rewrites valid JSON text so every non-ASCII rune and DEL is a \uXXXX
// escape. The decoded values are unchanged; the file becomes plain ASCII so
// editors and review tools never hide or reinterpret separators and controls.
func asciiOnly(b []byte) []byte {
	var out bytes.Buffer
	for _, r := range string(b) {
		switch {
		case r < 0x7f:
			out.WriteRune(r)
		case r < 0x10000:
			fmt.Fprintf(&out, `\u%04x`, r)
		default:
			r -= 0x10000
			fmt.Fprintf(&out, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		}
	}
	return out.Bytes()
}

func writeSection[T any](buf *bytes.Buffer, name string, items []T, last bool) {
	fmt.Fprintf(buf, "  %q: [\n", name)
	for i, it := range items {
		buf.WriteString("    ")
		buf.Write(asciiOnly(mustMarshal(it)))
		if i < len(items)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("  ]")
	if !last {
		buf.WriteByte(',')
	}
	buf.WriteByte('\n')
}

func render() ([]byte, error) {
	if err := checkSourceGuards(); err != nil {
		return nil, err
	}
	if err := checkEncoderBehavior(); err != nil {
		return nil, err
	}
	ps := probes()
	seen := map[string]bool{}
	var po []probeOut
	for _, p := range ps {
		if seen[p.ID] {
			return nil, fmt.Errorf("duplicate probe id %q", p.ID)
		}
		seen[p.ID] = true
		po = append(po, probeOut{ID: p.ID, Desc: p.Desc, ValueHex: hex.EncodeToString([]byte(p.Value)), ValidUTF8: utf8.ValidString(p.Value)})
	}

	var buf bytes.Buffer
	buf.WriteString("{\n")
	head := []struct{ k, v string }{
		{"schema", fixtureSchema},
		{"generator", "sdk/rust/crates/circula-conformance/tools/gen_go_json_vectors.go"},
		{"encoder", "Go encoding/json Marshal, classic implementation (GOEXPERIMENT=nojsonv2): HTML escaping on, invalid UTF-8 written as the ASCII escape \\ufffd"},
		{"anchor_key", anchorKey},
		{"manifest_key", manifestKey},
	}
	for _, h := range head {
		fmt.Fprintf(&buf, "  %q: %s,\n", h.k, asciiOnly(mustMarshal(h.v)))
	}
	writeSection(&buf, "probes", po, false)
	writeSection(&buf, "anchor_cases", anchorCases(ps), false)
	writeSection(&buf, "manifest_cases", manifestCases(ps), false)
	writeSection(&buf, "service_cases", serviceCases(ps), true)
	buf.WriteString("}\n")

	// The result must itself be valid JSON.
	if !json.Valid(buf.Bytes()) {
		return nil, fmt.Errorf("generated fixture is not valid JSON")
	}
	return buf.Bytes(), nil
}

func main() {
	out := flag.String("out", "", "write the fixture to this path instead of stdout")
	flag.Parse()
	b, err := render()
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen_go_json_vectors:", err)
		os.Exit(1)
	}
	if *out == "" {
		_, _ = os.Stdout.Write(b)
		return
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "gen_go_json_vectors:", err)
		os.Exit(1)
	}
}
