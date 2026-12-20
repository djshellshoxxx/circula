package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"io"
	"strings"
	"testing"
)

// Production parity tests calling the real cmd/circula implementations against
// the exact canonical vectors shared with internal/protocolcheck/crypto_parity_test.go
// and sdk/rust/crates/circula-crypto/src/{anchor,backup}.rs (CPS-013).
const (
	realParityNetHash  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	realParityPlatHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func TestAuditAnchorProductionParity(t *testing.T) {
	// Exercise production anchorDBID against an in-memory SQLite table.
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`CREATE TABLE audit_events (id TEXT, occurred_at TEXT, network_id TEXT, seq INTEGER)`); err != nil {
		t.Fatalf("create audit_events: %v", err)
	}
	ctx := context.Background()
	emptyID, err := anchorDBID(ctx, db)
	if err != nil || emptyID != "" {
		t.Fatalf("empty anchorDBID = (%q, %v), want (\"\", nil)", emptyID, err)
	}
	if _, err := db.Exec(`INSERT INTO audit_events (id, occurred_at, network_id, seq) VALUES ('ev-0001', '2026-12-19T05:00:00Z', '', 1)`); err != nil {
		t.Fatalf("insert audit_event: %v", err)
	}
	dbid, err := anchorDBID(ctx, db)
	if err != nil {
		t.Fatalf("anchorDBID: %v", err)
	}
	if dbid != "7e30d24087e4cf26" {
		t.Fatalf("anchorDBID = %s, want 7e30d24087e4cf26", dbid)
	}

	key := []byte("audit-anchor-parity-test-key-v2")
	cases := []struct {
		name    string
		anchor  auditAnchor
		key     []byte
		wantMAC string
	}{
		{
			name: "v2_standard",
			anchor: auditAnchor{
				Version:   2,
				CreatedAt: "2026-12-19T05:00:00Z",
				DBID:      dbid,
				Networks:  []anchorNetwork{{NetworkID: "net-1", Slug: "alpha", Seq: 7, Hash: realParityNetHash}},
				Platform:  &anchorCheckpoint{Seq: 3, Hash: realParityPlatHash},
			},
			key:     key,
			wantMAC: "8d35f97913cb5031abb6a02caf29f41ab28a61d7d69484bc26dc6a88faae2b3f",
		},
		{
			name: "v2_empty_scope",
			anchor: auditAnchor{
				Version:   2,
				CreatedAt: "2026-12-19T05:00:00Z",
				DBID:      "",
				Networks:  []anchorNetwork{},
				Platform:  &anchorCheckpoint{Seq: 0, Hash: ""},
			},
			key:     key,
			wantMAC: "378b5b91712429d7be79b571fa9e55584b6cc20f5fae43f44912e4e551fe4530",
		},
		{
			name: "v2_html_escaped",
			anchor: auditAnchor{
				Version:   2,
				CreatedAt: "2026-12-19T05:00:00Z",
				DBID:      dbid,
				Networks:  []anchorNetwork{{NetworkID: "net-1", Slug: "a<b>&c", Seq: 1, Hash: realParityNetHash}},
				Platform:  &anchorCheckpoint{Seq: 0, Hash: ""},
			},
			key:     key,
			wantMAC: "1a880c5a4ed8e063d0afa64fd3b46f1e75fc743f89cd689230cb19a6f70bd8e4",
		},
		{
			name: "v1_legacy_omits_platform",
			anchor: auditAnchor{
				Version:   1,
				CreatedAt: "2026-11-20T12:00:00Z",
				DBID:      dbid,
				Networks:  []anchorNetwork{{NetworkID: "network-one", Slug: "test-net", Seq: 1, Hash: realParityNetHash}},
			},
			key:     []byte("historical-anchor-test-key"),
			wantMAC: "6cf023b19266cd09ea363cf39e22fa794b92818379a8fd263254603e10632542",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotMAC, err := anchorMAC(tc.anchor, tc.key)
			if err != nil {
				t.Fatalf("anchorMAC: %v", err)
			}
			if gotMAC != tc.wantMAC {
				t.Errorf("anchorMAC = %s, want %s", gotMAC, tc.wantMAC)
			}
		})
	}
}

func TestBackupCryptoProductionParity(t *testing.T) {
	// Encode the synthetic CPS-013 sequence 1..32 for the production API.
	ikm := make([]byte, 32)
	for i := range ikm {
		ikm[i] = byte(i + 1)
	}
	secret := base64.StdEncoding.AppendEncode(nil, ikm)
	salt := []byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f}

	derived, err := deriveBackupKey(secret, kdfHKDF, salt)
	if err != nil {
		t.Fatalf("deriveBackupKey: %v", err)
	}
	if got, want := hex.EncodeToString(derived), "1d1841085ef88fb007d605931677d8346ddced6732d6032355c96c8948a10f7a"; got != want {
		t.Fatalf("deriveBackupKey = %s, want %s", got, want)
	}

	// Verify production newDecryptReader decodes the exact canonical CIRCBK1 vectors.
	cases := []struct {
		name   string
		ctHex  string
		wantPT string
	}{
		{
			name:   "empty_plaintext",
			ctHex:  "43495243424b310100000008101112131415161718191a1b1c1d1e1f0102030405060708ce74a5e910a9108e14192409c36ca975",
			wantPT: "",
		},
		{
			name:   "exact_chunk_boundary",
			ctHex:  "43495243424b310100000008101112131415161718191a1b1c1d1e1f0102030405060708c77a07be6a1a2de7ad8442827cf34f5534afb2f42d80ffd5",
			wantPT: "12345678",
		},
		{
			name:   "multi_chunk",
			ctHex:  "43495243424b310100000008101112131415161718191a1b1c1d1e1f01020304050607089e2d58e6300c79b61c33c8fd6f311c370fe2485df11fbc994ed0a140234c2348e7f6a10b2945d68c4a13b0c967bfd763483de4cac5fc15e37b45cfaab5b8b41ce396db05e027a3beab03316a31a3cae8a565b211f2a9d8a7157a81",
			wantPT: "hello circula backup world!",
		},
	}

	for _, tc := range cases {
		t.Run("decrypt_"+tc.name, func(t *testing.T) {
			ct, err := hex.DecodeString(tc.ctHex)
			if err != nil {
				t.Fatalf("decode hex: %v", err)
			}
			dr, err := newDecryptReader(bytes.NewReader(ct), secret)
			if err != nil {
				t.Fatalf("newDecryptReader: %v", err)
			}
			pt, err := io.ReadAll(dr)
			if err != nil {
				t.Fatalf("read decrypted: %v", err)
			}
			if string(pt) != tc.wantPT {
				t.Errorf("decrypted = %q, want %q", string(pt), tc.wantPT)
			}
		})

		t.Run("roundtrip_"+tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			ew, err := newEncryptWriter(&buf, secret, 8)
			if err != nil {
				t.Fatalf("newEncryptWriter: %v", err)
			}
			if _, err := io.WriteString(ew, tc.wantPT); err != nil {
				t.Fatalf("write: %v", err)
			}
			if err := ew.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			dr, err := newDecryptReader(&buf, secret)
			if err != nil {
				t.Fatalf("newDecryptReader: %v", err)
			}
			pt, err := io.ReadAll(dr)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			if string(pt) != tc.wantPT {
				t.Errorf("roundtrip = %q, want %q", string(pt), tc.wantPT)
			}
		})
	}

	t.Run("reject_oversized_chunk", func(t *testing.T) {
		var buf bytes.Buffer
		_, err := newEncryptWriter(&buf, secret, maxChunk+1)
		if err == nil || !strings.Contains(err.Error(), "exceeds maximum") {
			t.Fatalf("newEncryptWriter(maxChunk+1) = %v, want exceeds maximum error", err)
		}
	})
}
