package protocolcheck

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"testing"
)

// Parity vectors shared verbatim with sdk/rust/crates/circula-crypto/src/anchor.rs
// and sdk/rust/crates/circula-crypto/src/backup.rs (CPS-013).
const (
	parityBackupMagic     = "CIRCBK1"
	parityBackupHeaderLen = 36
	parityBackupKdfHKDF   = byte(1)
	parityBackupHKDFInfo  = "circula backup encryption v1"
	parityBackupSecretB64 = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="
	parityNetHash         = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	parityPlatHash        = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

type parityAnchorCheckpoint struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

type parityAnchorNetwork struct {
	NetworkID string `json:"network_id"`
	Slug      string `json:"slug"`
	Seq       int64  `json:"seq"`
	Hash      string `json:"hash"`
}

type parityAuditAnchor struct {
	Version   int                     `json:"version"`
	CreatedAt string                  `json:"created_at"`
	DBID      string                  `json:"db_id"`
	Networks  []parityAnchorNetwork   `json:"networks"`
	Platform  *parityAnchorCheckpoint `json:"platform,omitempty"`
	MAC       string                  `json:"mac,omitempty"`
}

func computeParityAnchorMAC(t *testing.T, a parityAuditAnchor, key []byte) (string, string) {
	t.Helper()
	a.MAC = ""
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal anchor: %v", err)
	}
	m := hmac.New(sha256.New, key)
	m.Write(raw)
	return string(raw), hex.EncodeToString(m.Sum(nil))
}

func TestAuditAnchorCanonicalParity(t *testing.T) {
	dbidSum := sha256.Sum256([]byte("circula-db-id:ev-0001"))
	dbid := hex.EncodeToString(dbidSum[:8])
	if dbid != "7e30d24087e4cf26" {
		t.Fatalf("dbid = %s, want 7e30d24087e4cf26", dbid)
	}

	key := []byte("audit-anchor-parity-test-key-v2")
	cases := []struct {
		name     string
		anchor   parityAuditAnchor
		key      []byte
		wantJSON string
		wantMAC  string
	}{
		{
			name: "v2_standard",
			anchor: parityAuditAnchor{
				Version:   2,
				CreatedAt: "2026-12-19T05:00:00Z",
				DBID:      dbid,
				Networks:  []parityAnchorNetwork{{NetworkID: "net-1", Slug: "alpha", Seq: 7, Hash: parityNetHash}},
				Platform:  &parityAnchorCheckpoint{Seq: 3, Hash: parityPlatHash},
			},
			key:      key,
			wantJSON: `{"version":2,"created_at":"2026-12-19T05:00:00Z","db_id":"7e30d24087e4cf26","networks":[{"network_id":"net-1","slug":"alpha","seq":7,"hash":"` + parityNetHash + `"}],"platform":{"seq":3,"hash":"` + parityPlatHash + `"}}`,
			wantMAC:  "8d35f97913cb5031abb6a02caf29f41ab28a61d7d69484bc26dc6a88faae2b3f",
		},
		{
			name: "v2_empty_scope",
			anchor: parityAuditAnchor{
				Version:   2,
				CreatedAt: "2026-12-19T05:00:00Z",
				DBID:      "",
				Networks:  []parityAnchorNetwork{},
				Platform:  &parityAnchorCheckpoint{Seq: 0, Hash: ""},
			},
			key:      key,
			wantJSON: `{"version":2,"created_at":"2026-12-19T05:00:00Z","db_id":"","networks":[],"platform":{"seq":0,"hash":""}}`,
			wantMAC:  "378b5b91712429d7be79b571fa9e55584b6cc20f5fae43f44912e4e551fe4530",
		},
		{
			name: "v2_html_escaped",
			anchor: parityAuditAnchor{
				Version:   2,
				CreatedAt: "2026-12-19T05:00:00Z",
				DBID:      dbid,
				Networks:  []parityAnchorNetwork{{NetworkID: "net-1", Slug: "a<b>&c", Seq: 1, Hash: parityNetHash}},
				Platform:  &parityAnchorCheckpoint{Seq: 0, Hash: ""},
			},
			key:      key,
			wantJSON: `{"version":2,"created_at":"2026-12-19T05:00:00Z","db_id":"7e30d24087e4cf26","networks":[{"network_id":"net-1","slug":"a\u003cb\u003e\u0026c","seq":1,"hash":"` + parityNetHash + `"}],"platform":{"seq":0,"hash":""}}`,
			wantMAC:  "1a880c5a4ed8e063d0afa64fd3b46f1e75fc743f89cd689230cb19a6f70bd8e4",
		},
		{
			name: "v1_legacy_omits_platform",
			anchor: parityAuditAnchor{
				Version:   1,
				CreatedAt: "2026-11-20T12:00:00Z",
				DBID:      dbid,
				Networks:  []parityAnchorNetwork{{NetworkID: "network-one", Slug: "test-net", Seq: 1, Hash: parityNetHash}},
			},
			key:      []byte("historical-anchor-test-key"),
			wantJSON: `{"version":1,"created_at":"2026-11-20T12:00:00Z","db_id":"7e30d24087e4cf26","networks":[{"network_id":"network-one","slug":"test-net","seq":1,"hash":"` + parityNetHash + `"}]}`,
			wantMAC:  "6cf023b19266cd09ea363cf39e22fa794b92818379a8fd263254603e10632542",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotJSON, gotMAC := computeParityAnchorMAC(t, tc.anchor, tc.key)
			if gotJSON != tc.wantJSON {
				t.Errorf("canonical JSON = %s, want %s", gotJSON, tc.wantJSON)
			}
			if gotMAC != tc.wantMAC {
				t.Errorf("MAC = %s, want %s", gotMAC, tc.wantMAC)
			}
		})
	}
}

func encryptParityCIRCBK1(t *testing.T, pt []byte, chunk int, salt, prefix []byte) []byte {
	t.Helper()
	ikm, err := base64.StdEncoding.DecodeString(parityBackupSecretB64)
	if err != nil || len(ikm) != 32 {
		t.Fatalf("decode secret: %v len=%d", err, len(ikm))
	}
	header := make([]byte, parityBackupHeaderLen)
	copy(header, parityBackupMagic)
	header[7] = parityBackupKdfHKDF
	binary.BigEndian.PutUint32(header[8:], uint32(chunk))
	copy(header[12:28], salt)
	copy(header[28:36], prefix)
	key, err := hkdf.Key(sha256.New, ikm, salt, parityBackupHKDFInfo, 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	seal := func(idx uint32, msg []byte, final bool) []byte {
		nonce := make([]byte, 12)
		copy(nonce, prefix)
		binary.BigEndian.PutUint32(nonce[8:], idx)
		aad := append([]byte(nil), header...)
		aad = binary.BigEndian.AppendUint64(aad, uint64(idx))
		if final {
			aad = append(aad, 1)
		} else {
			aad = append(aad, 0)
		}
		return aead.Seal(nil, nonce, msg, aad)
	}
	out := append([]byte(nil), header...)
	if len(pt) == 0 {
		return append(out, seal(0, nil, true)...)
	}
	var idx uint32
	for off := 0; off < len(pt); off += chunk {
		end := off + chunk
		final := false
		if end >= len(pt) {
			end = len(pt)
			final = true
		}
		out = append(out, seal(idx, pt[off:end], final)...)
		idx++
	}
	return out
}

func TestBackupContainerCIRCBK1Parity(t *testing.T) {
	salt := []byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f}
	prefix := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08}

	ikm, err := base64.StdEncoding.DecodeString(parityBackupSecretB64)
	if err != nil {
		t.Fatalf("decode secret: %v", err)
	}
	derived, err := hkdf.Key(sha256.New, ikm, salt, parityBackupHKDFInfo, 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}
	if got, want := hex.EncodeToString(derived), "1d1841085ef88fb007d605931677d8346ddced6732d6032355c96c8948a10f7a"; got != want {
		t.Fatalf("hkdf key = %s, want %s", got, want)
	}

	cases := []struct {
		name   string
		pt     []byte
		wantCT string
	}{
		{
			name:   "empty_plaintext",
			pt:     nil,
			wantCT: "43495243424b310100000008101112131415161718191a1b1c1d1e1f0102030405060708ce74a5e910a9108e14192409c36ca975",
		},
		{
			name:   "exact_chunk_boundary",
			pt:     []byte("12345678"),
			wantCT: "43495243424b310100000008101112131415161718191a1b1c1d1e1f0102030405060708c77a07be6a1a2de7ad8442827cf34f5534afb2f42d80ffd5",
		},
		{
			name:   "multi_chunk",
			pt:     []byte("hello circula backup world!"),
			wantCT: "43495243424b310100000008101112131415161718191a1b1c1d1e1f01020304050607089e2d58e6300c79b61c33c8fd6f311c370fe2485df11fbc994ed0a140234c2348e7f6a10b2945d68c4a13b0c967bfd763483de4cac5fc15e37b45cfaab5b8b41ce396db05e027a3beab03316a31a3cae8a565b211f2a9d8a7157a81",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ct := encryptParityCIRCBK1(t, tc.pt, 8, salt, prefix)
			if got := hex.EncodeToString(ct); got != tc.wantCT {
				t.Errorf("container = %s, want %s", got, tc.wantCT)
			}
		})
	}
}
