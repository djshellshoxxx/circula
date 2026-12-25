package disclosure

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/big"
	"strings"
	"testing"
)

func makeSignedBalanceBundle(t *testing.T) (*BundleSigner, *DisclosureBundle, VerifyBundleOptions) {
	t.Helper()
	seed := detSalt("issuer-seed-01")
	signer, err := NewBundleSigner("issuer-example-01", seed)
	if err != nil {
		t.Fatalf("NewBundleSigner: %v", err)
	}
	netCommit, err := BlindedScopeID("01950000-0000-7000-8000-000000000010", detSalt("net-scope-salt"))
	if err != nil {
		t.Fatalf("BlindedScopeID: %v", err)
	}
	pseudo, err := DeriveScopedPseudonym(
		detSalt("scope-key"),
		"01950000-0000-7000-8000-000000000010",
		"auditor-alpha.example.test",
		"01950000-0000-7000-8000-000000000101",
	)
	if err != nil {
		t.Fatalf("DeriveScopedPseudonym: %v", err)
	}
	tree, err := BuildFieldTree([]FieldInput{
		{Name: "pseudonym", Value: pseudo, Salt: detSalt("f-pseudo")},
		{Name: "balance", Value: "1250", Salt: detSalt("f-balance")},
		{Name: "effective_limit", Value: "5000", Salt: detSalt("f-limit")},
		{Name: "ledger_seq", Value: "17", Salt: detSalt("f-seq")},
		{Name: "as_of_ms", Value: "1765886400000", Salt: detSalt("f-asof")},
	})
	if err != nil {
		t.Fatalf("BuildFieldTree: %v", err)
	}
	disclosed, err := tree.SelectDisclosedFields(PurposeBalanceAttestation, []string{"pseudonym", "balance", "ledger_seq"})
	if err != nil {
		t.Fatalf("SelectDisclosedFields: %v", err)
	}

	unsigned := &DisclosureBundle{
		SchemaVersion:       ProtocolVersionV1,
		ProtocolVersion:     ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             PurposeBalanceAttestation,
		Audience:            "auditor-alpha.example.test",
		IssuedAtMs:          1765886400000,
		ExpiresAtMs:         1765890000000,
		Nonce:               "nonce-0123456789abcdef",
		PublicContext: PublicVerificationContext{
			ProtocolVersion:      ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            17,
			AuditSeq:             42,
			AuditHash:            detHex64("audit-42"),
			StateRoot:            detHex64("state-17"),
			ConservationVerified: true,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	}
	signed, err := signer.SignBundle(unsigned)
	if err != nil {
		t.Fatalf("SignBundle: %v", err)
	}
	opts := VerifyBundleOptions{
		ExpectedAudience:            "auditor-alpha.example.test",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            "issuer-example-01",
		NowMs:                       1765886500000,
		PublicKey:                   signer.PublicKey(),
	}
	return signer, signed, opts
}

func TestBundleSignAndVerifyRoundTrip(t *testing.T) {
	signer, signed, opts := makeSignedBalanceBundle(t)
	defer signer.Close()

	if err := VerifyBundle(signed, opts); err != nil {
		t.Fatalf("VerifyBundle failed: %v", err)
	}
}

func TestBundleSignerCloseZeroizesAndRedacts(t *testing.T) {
	seed := detSalt("zeroize-seed")
	signer, err := NewBundleSigner("issuer-zeroize", seed)
	if err != nil {
		t.Fatalf("NewBundleSigner: %v", err)
	}
	s := signer.String()
	if !strings.Contains(s, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] in String(), got %s", s)
	}
	if strings.Contains(s, hex.EncodeToString(seed)) {
		t.Fatalf("String() leaked seed hex")
	}

	// Capture backing array slice before Close() so we verify clear() zeroes bytes.
	backing := signer.priv
	signer.Close()
	for i, b := range backing {
		if b != 0 {
			t.Fatalf("private key byte %d was not zeroized: %02x", i, b)
		}
	}
	_, sample, _ := makeSignedBalanceBundle(t)
	if _, err := signer.SignBundle(sample); !errors.Is(err, ErrSignerClosed) {
		t.Fatalf("expected ErrSignerClosed after Close(), got %v", err)
	}
}

func TestBundleVerificationTamperAndPolicyRejections(t *testing.T) {
	signer, base, baseOpts := makeSignedBalanceBundle(t)
	defer signer.Close()

	t.Run("expired bundle", func(t *testing.T) {
		opts := baseOpts
		opts.NowMs = base.ExpiresAtMs + 1
		if err := VerifyBundle(base, opts); !errors.Is(err, ErrExpiredBundle) {
			t.Fatalf("expected ErrExpiredBundle, got %v", err)
		}
	})

	t.Run("not yet valid", func(t *testing.T) {
		opts := baseOpts
		opts.NowMs = base.IssuedAtMs - 1
		if err := VerifyBundle(base, opts); !errors.Is(err, ErrBundleNotYetValid) {
			t.Fatalf("expected ErrBundleNotYetValid, got %v", err)
		}
	})

	t.Run("wrong audience", func(t *testing.T) {
		opts := baseOpts
		opts.ExpectedAudience = "wrong-verifier.example.test"
		if err := VerifyBundle(base, opts); !errors.Is(err, ErrAudienceMismatch) {
			t.Fatalf("expected ErrAudienceMismatch, got %v", err)
		}
	})

	t.Run("wrong network commitment", func(t *testing.T) {
		opts := baseOpts
		opts.ExpectedNetworkCommitmentID = detHex64("other-net")
		if err := VerifyBundle(base, opts); !errors.Is(err, ErrNetworkCommitmentMismatch) {
			t.Fatalf("expected ErrNetworkCommitmentMismatch, got %v", err)
		}
	})

	t.Run("wrong issuer id", func(t *testing.T) {
		opts := baseOpts
		opts.ExpectedIssuerID = "other-issuer"
		if err := VerifyBundle(base, opts); !errors.Is(err, ErrIssuerMismatch) {
			t.Fatalf("expected ErrIssuerMismatch, got %v", err)
		}
	})

	t.Run("tampered field value", func(t *testing.T) {
		b := cloneBundle(base)
		b.DisclosedFields[0].Value = "999999"
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("expected ErrCommitmentMismatch, got %v", err)
		}
	})

	t.Run("tampered salt", func(t *testing.T) {
		b := cloneBundle(base)
		salt, _ := hex.DecodeString(b.DisclosedFields[0].SaltHex)
		salt[0] ^= 0x01
		b.DisclosedFields[0].SaltHex = hex.EncodeToString(salt)
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrCommitmentMismatch) {
			t.Fatalf("expected ErrCommitmentMismatch, got %v", err)
		}
	})

	t.Run("tampered Merkle inclusion proof", func(t *testing.T) {
		b := cloneBundle(base)
		h, _ := hex.DecodeString(b.DisclosedFields[0].Proof.AuditPath[0])
		h[0] ^= 0x80
		b.DisclosedFields[0].Proof.AuditPath[0] = hex.EncodeToString(h)
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrInvalidInclusionProof) {
			t.Fatalf("expected ErrInvalidInclusionProof, got %v", err)
		}
	})

	t.Run("stripped disclosed field invalidates signature", func(t *testing.T) {
		b := cloneBundle(base)
		b.DisclosedFields = b.DisclosedFields[:2]
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("expected ErrInvalidSignature, got %v", err)
		}
	})

	t.Run("unsorted disclosed fields rejected", func(t *testing.T) {
		b := cloneBundle(base)
		b.DisclosedFields[0], b.DisclosedFields[1] = b.DisclosedFields[1], b.DisclosedFields[0]
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrInvalidBundle) {
			t.Fatalf("expected ErrInvalidBundle, got %v", err)
		}
	})

	t.Run("forbidden field injected into bundle rejected", func(t *testing.T) {
		b := cloneBundle(base)
		b.DisclosedFields[0].Name = "email"
		b.DisclosedFields[0].Value = "alice@example.test"
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrForbiddenField) {
			t.Fatalf("expected ErrForbiddenField, got %v", err)
		}
	})

	t.Run("unallowlisted field rejected", func(t *testing.T) {
		b := cloneBundle(base)
		b.Purpose = PurposeConservationProof
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrFieldNotAllowlisted) {
			t.Fatalf("expected ErrFieldNotAllowlisted, got %v", err)
		}
	})

	t.Run("uppercase signature hex rejected", func(t *testing.T) {
		b := cloneBundle(base)
		b.SignatureHex = strings.ToUpper(b.SignatureHex)
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("expected ErrInvalidSignature for uppercase hex, got %v", err)
		}
	})
}

var testEd25519SmallOrderAndNonCanonicalZeroPoints = [10][32]byte{
	// Order 1: (0, 1), canonical and non-canonical sign=1.
	{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80},
	// Order 2: (0, p - 1), canonical and non-canonical sign=1.
	{0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f},
	{0xec, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	// Order 4: (±sqrt(-1), 0).
	{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
	{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80},
	// Order 8: four canonical points of exact order 8.
	{0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0, 0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0, 0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39, 0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x05},
	{0x26, 0xe8, 0x95, 0x8f, 0xc2, 0xb2, 0x27, 0xb0, 0x45, 0xc3, 0xf4, 0x89, 0xf2, 0xef, 0x98, 0xf0, 0xd5, 0xdf, 0xac, 0x05, 0xd3, 0xc6, 0x33, 0x39, 0xb1, 0x38, 0x02, 0x88, 0x6d, 0x53, 0xfc, 0x85},
	{0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f, 0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f, 0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6, 0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0x7a},
	{0xc7, 0x17, 0x6a, 0x70, 0x3d, 0x4d, 0xd8, 0x4f, 0xba, 0x3c, 0x0b, 0x76, 0x0d, 0x10, 0x67, 0x0f, 0x2a, 0x20, 0x53, 0xfa, 0x2c, 0x39, 0xcc, 0xc6, 0x4e, 0xc7, 0xfd, 0x77, 0x92, 0xac, 0x03, 0xfa},
}

var testEd25519OrderL = [32]byte{
	0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58,
	0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
}

func TestStrictEd25519RejectsTorsionNonCanonicalAndMalleable(t *testing.T) {
	signer, base, baseOpts := makeSignedBalanceBundle(t)
	defer signer.Close()

	if got := signer.GoString(); !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("BundleSigner.GoString() must redact secrets: %s", got)
	}

	// 1. All 8 small-order torsion points + 2 non-canonical x=0 sign=1 points rejected as public key AND as R.
	for i, pt := range testEd25519SmallOrderAndNonCanonicalZeroPoints {
		if err := ValidateEd25519PublicKey(pt[:]); !errors.Is(err, ErrInvalidPublicKey) {
			t.Fatalf("torsion/non-canonical point #%d accepted as public key", i)
		}
		opts := baseOpts
		opts.PublicKey = pt
		if err := VerifyBundle(base, opts); !errors.Is(err, ErrInvalidPublicKey) {
			t.Fatalf("torsion point #%d should fail VerifyBundle with ErrInvalidPublicKey, got %v", i, err)
		}

		// Also reject as R in signature.
		b := cloneBundle(base)
		sig, _ := hex.DecodeString(b.SignatureHex)
		copy(sig[:32], pt[:])
		b.SignatureHex = hex.EncodeToString(sig)
		if err := VerifyBundle(b, baseOpts); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("torsion R point #%d should fail VerifyBundle with ErrInvalidSignature, got %v", i, err)
		}
	}

	// 2. Construct a real non-weak Ed25519 public key whose canonical y < 19,
	// then form the non-canonical encoding y + p (>= 2^255 - 19).
	testEd25519P := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(19))
	var canonWithSmallY [32]byte
	found := false
	for yVal := uint64(2); yVal < 19; yVal++ {
		var cand [32]byte
		binary.LittleEndian.PutUint64(cand[:8], yVal)
		if ValidateEd25519PublicKey(cand[:]) == nil {
			canonWithSmallY = cand
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected to find a valid non-weak Ed25519 curve point with y < 19")
	}
	// Form y + p in little-endian: since y < 19 and p = 2^255 - 19, y + p = 2^255 - 19 + y.
	yBig := new(big.Int).SetUint64(binary.LittleEndian.Uint64(canonWithSmallY[:8]))
	nonCanonBig := new(big.Int).Add(yBig, testEd25519P)
	beBytes := nonCanonBig.FillBytes(make([]byte, 32))
	var nonCanonLE [32]byte
	for i := 0; i < 32; i++ {
		nonCanonLE[i] = beBytes[31-i]
	}
	nonCanonLE[31] |= canonWithSmallY[31] & 0x80

	if err := ValidateEd25519PublicKey(nonCanonLE[:]); !errors.Is(err, ErrInvalidPublicKey) {
		t.Fatalf("non-canonical y + p public key MUST be rejected, got %v", err)
	}

	// 3. Malleable S >= L (both S + L and S == L).
	sigBytes, _ := hex.DecodeString(base.SignatureHex)
	sBig := leBytesToBigInt(sigBytes[32:])
	lBig := leBytesToBigInt(testEd25519OrderL[:])
	malleableS := new(big.Int).Add(sBig, lBig)
	var malSig [64]byte
	copy(malSig[:32], sigBytes[:32])
	bigIntToLEBytes(malleableS, malSig[32:])

	bMal := cloneBundle(base)
	bMal.SignatureHex = hex.EncodeToString(malSig[:])
	if err := VerifyBundle(bMal, baseOpts); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("malleable S + L must be rejected, got %v", err)
	}

	var eqLSig [64]byte
	copy(eqLSig[:32], sigBytes[:32])
	copy(eqLSig[32:], testEd25519OrderL[:])
	bEqL := cloneBundle(base)
	bEqL.SignatureHex = hex.EncodeToString(eqLSig[:])
	if err := VerifyBundle(bEqL, baseOpts); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("scalar S == L must be rejected, got %v", err)
	}

	// 4. Cross-check ValidateEd25519PublicKey parity with Go stdlib crypto/ed25519 across 256 deterministic candidates.
	for i := 0; i < 256; i++ {
		h := sha256.Sum256([]byte{byte(i), 0x42, 0x99})
		ourValid := ValidateEd25519PublicKey(h[:]) == nil
		// stdlib VerifyWithOptions checks NewPublicKey BEFORE checking sig length.
		err := ed25519.VerifyWithOptions(ed25519.PublicKey(h[:]), nil, nil, &ed25519.Options{})
		stdOnCurve := err != nil && !strings.Contains(err.Error(), "bad public key")
		if ourValid != stdOnCurve {
			t.Fatalf("curve parity mismatch for candidate %d (%x): ours=%v std=%v err=%v", i, h, ourValid, stdOnCurve, err)
		}
	}
}

func leBytesToBigInt(b []byte) *big.Int {
	be := make([]byte, len(b))
	for i := range b {
		be[len(b)-1-i] = b[i]
	}
	return new(big.Int).SetBytes(be)
}

func bigIntToLEBytes(v *big.Int, dst []byte) {
	be := v.FillBytes(make([]byte, len(dst)))
	for i := range dst {
		dst[i] = be[len(dst)-1-i]
	}
}
