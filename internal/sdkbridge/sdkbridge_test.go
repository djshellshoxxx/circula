package sdkbridge_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/sdkbridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

func testSeed(b byte) [32]byte {
	var out [32]byte
	for i := range out {
		out[i] = b
	}
	return out
}

func TestMinorUnitVectorsParity(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "protocols", "minor-unit-vectors.json"))
	if err != nil {
		t.Fatalf("read minor-unit-vectors.json: %v", err)
	}
	var doc struct {
		Cases []struct {
			ID          string `json:"id"`
			JSON        string `json:"json"`
			Signed      bool   `json:"signed"`
			NonNegative bool   `json:"nonnegative"`
			Positive    bool   `json:"positive"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode minor-unit-vectors.json: %v", err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("minor-unit-vectors.json has no cases")
	}

	for _, tc := range doc.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			rawVal := []byte(tc.JSON)
			for _, p := range []struct {
				profile sdkbridge.MinorProfile
				want    bool
			}{
				{sdkbridge.ProfileSigned, tc.Signed},
				{sdkbridge.ProfileNonNegative, tc.NonNegative},
				{sdkbridge.ProfilePositive, tc.Positive},
			} {
				got, err := sdkbridge.ParseCanonicalMinorJSON(rawVal, p.profile)
				if p.want && err != nil {
					t.Errorf("profile=%s json=%s unexpected error: %v", p.profile, tc.JSON, err)
				}
				if !p.want && err == nil {
					t.Errorf("profile=%s json=%s got %d, want error", p.profile, tc.JSON, got)
				}
				if p.want && err == nil {
					var decoded string
					if err := json.Unmarshal(rawVal, &decoded); err != nil {
						t.Fatalf("unmarshal valid string: %v", err)
					}
					if round := sdkbridge.FormatCanonicalMinor(got); round != decoded {
						t.Errorf("round-trip %d -> %q, want %q", got, round, decoded)
					}
				}
			}
		})
	}
}

func TestWireMinorAndDecimalBounds(t *testing.T) {
	if s, err := sdkbridge.FormatWireMinor(sdkbridge.MaxWireBalance, 4); err != nil || s != strconv.FormatInt(domain.MaxBalance, 10) {
		t.Fatalf("FormatWireMinor(MaxBalance, 4) = (%q, %v)", s, err)
	}
	if s, err := sdkbridge.FormatWireMinor(sdkbridge.MinWireBalance, 0); err != nil || s != strconv.FormatInt(-domain.MaxBalance, 10) {
		t.Fatalf("FormatWireMinor(-MaxBalance, 0) = (%q, %v)", s, err)
	}
	if _, err := sdkbridge.FormatWireMinor(sdkbridge.MaxWireBalance+1, 2); !errors.Is(err, sdkbridge.ErrBalanceOutOfBounds) {
		t.Fatalf("expected ErrBalanceOutOfBounds, got %v", err)
	}
	if _, err := sdkbridge.FormatWireMinor(0, 5); !errors.Is(err, sdkbridge.ErrDecimalsOutOfRange) {
		t.Fatalf("expected ErrDecimalsOutOfRange, got %v", err)
	}
	if _, err := sdkbridge.ParseWireMinor(strconv.FormatInt(math.MaxInt64, 10), 2); !errors.Is(err, sdkbridge.ErrBalanceOutOfBounds) {
		t.Fatalf("expected ErrBalanceOutOfBounds for MaxInt64, got %v", err)
	}

	rejectWire := []string{
		"", "+1", " 1", "1 ", "1\n", "1e2", "NaN", "Inf", "1.00", "1.23456",
		"01", "-0", "00", "1,000", "4611686018427387905", "-4611686018427387905",
	}
	for _, s := range rejectWire {
		if _, err := sdkbridge.ParseWireMinor(s, 2); err == nil {
			t.Errorf("ParseWireMinor(%q, 2) unexpectedly succeeded", s)
		}
	}

	if v, err := sdkbridge.ParseDecimalAmount("25.50", 2); err != nil || v != 2550 {
		t.Fatalf("ParseDecimalAmount(25.50, 2) = (%d, %v), want 2550", v, err)
	}
	if v, err := sdkbridge.ParseDecimalAmount("-12.5", 2); err != nil || v != -1250 {
		t.Fatalf("ParseDecimalAmount(-12.5, 2) = (%d, %v), want -1250", v, err)
	}
	if s, err := sdkbridge.FormatDecimalAmount(-1250, 2); err != nil || s != "-12.50" {
		t.Fatalf("FormatDecimalAmount(-1250, 2) = (%q, %v), want -12.50", s, err)
	}

	rejectDec := []string{"", "+25.00", " 25.00", "25.00 ", "1e2", "NaN", "1.234", "-0", "-0.00", "1."}
	for _, s := range rejectDec {
		if _, err := sdkbridge.ParseDecimalAmount(s, 2); err == nil {
			t.Errorf("ParseDecimalAmount(%q, 2) unexpectedly succeeded", s)
		}
	}

	if got := sdkbridge.BalanceDirection(1); got != "in_credit" {
		t.Errorf("BalanceDirection(1) = %q", got)
	}
	if got := sdkbridge.BalanceDirection(-1); got != "in_debt" {
		t.Errorf("BalanceDirection(-1) = %q", got)
	}
	if got := sdkbridge.BalanceDirection(0); got != "zero" {
		t.Errorf("BalanceDirection(0) = %q", got)
	}
}

func TestErrorCatalogBiDirectional(t *testing.T) {
	domSpecs := sdkbridge.AllDomainErrorSpecs()
	if len(domSpecs) != 20 {
		t.Fatalf("len(AllDomainErrorSpecs) = %d, want 20 (DISC-06)", len(domSpecs))
	}
	allSpecs := sdkbridge.AllCanonicalErrorSpecs()
	if len(allSpecs) != 35 {
		t.Fatalf("len(AllCanonicalErrorSpecs) = %d, want 35 (CPS-017 §3.1)", len(allSpecs))
	}

	for _, spec := range domSpecs {
		got, ok := sdkbridge.LookupDomainCode(spec.DomainCode)
		if !ok || got.WireCode != spec.WireCode {
			t.Errorf("LookupDomainCode(%s) = (%+v, %t)", spec.DomainCode, got, ok)
		}
		byWire, ok := sdkbridge.LookupWireCode(spec.WireCode)
		if !ok || byWire.DomainCode != spec.DomainCode {
			t.Errorf("LookupWireCode(%s) = (%+v, %t)", spec.WireCode, byWire, ok)
		}
		if spec.DomainCode == domain.CodeMFARequired {
			if !spec.DomainOnly || spec.HTTPStatus != 0 {
				t.Errorf("CodeMFARequired must be DomainOnly with HTTPStatus 0, got %+v", spec)
			}
			pe, mapped := sdkbridge.FromDomainError(domain.Errf(domain.CodeMFARequired, "need mfa"), "req-1", "/api/v1/login")
			if mapped || pe.Status != 500 || pe.Code != "internal-error" {
				t.Errorf("FromDomainError(CodeMFARequired) = (%+v, %t), want opaque 500", pe, mapped)
			}
			continue
		}
		pe, mapped := sdkbridge.FromDomainError(domain.Errf(spec.DomainCode, "detail text"), "req-1", "/api/v1/test")
		if !mapped || pe.Code != spec.WireCode || pe.Status != spec.HTTPStatus || pe.Type != sdkbridge.ProblemTypePrefix+spec.WireCode {
			t.Errorf("FromDomainError(%s) = (%+v, %t)", spec.DomainCode, pe, mapped)
		}
		if spec.DomainCode == domain.CodeNotFound && pe.Detail != "resource not found" {
			t.Errorf("CodeNotFound detail leaked: %q", pe.Detail)
		}
		back := sdkbridge.ToDomainError(pe)
		if back.Code != spec.DomainCode {
			t.Errorf("ToDomainError(%s).Code = %s, want %s", pe.Code, back.Code, spec.DomainCode)
		}
	}

	if got := sdkbridge.PointerForField("amount"); got != "/amount_minor" {
		t.Errorf("PointerForField(amount) = %q", got)
	}
	if got := sdkbridge.PointerForField("tx_id"); got != "/transaction_id" {
		t.Errorf("PointerForField(tx_id) = %q", got)
	}
	if got := sdkbridge.PointerForField("other"); got != "/other" {
		t.Errorf("PointerForField(other) = %q", got)
	}

	reserved, ok := sdkbridge.LookupWireCode("member-has-open-balance")
	if !ok || !reserved.ReservedOnly || reserved.HTTPStatus != 409 {
		t.Errorf("reserved code unexpected: (%+v, %t)", reserved, ok)
	}
	if back := sdkbridge.ToDomainError(&sdkbridge.ProtocolError{Code: "future-code", Detail: "x"}); back.Code != domain.CodeInternal {
		t.Errorf("unknown code mapped to %s, want CodeInternal", back.Code)
	}
}

func TestVersionNegotiationAndTransactionEnvelope(t *testing.T) {
	v1, err := sdkbridge.ParseProtocolVersion("1.0.0")
	if err != nil || v1 != sdkbridge.CurrentProtocolVersion {
		t.Fatalf("ParseProtocolVersion(1.0.0) = (%+v, %v)", v1, err)
	}
	v12, _ := sdkbridge.ParseProtocolVersion("1.2.3")
	v20, _ := sdkbridge.ParseProtocolVersion("2.0.0")
	v01, _ := sdkbridge.ParseProtocolVersion("0.1.0")
	v02, _ := sdkbridge.ParseProtocolVersion("0.2.0")

	if !v1.IsWireCompatible(v12) || v1.IsWireCompatible(v20) || v01.IsWireCompatible(v02) {
		t.Fatalf("unexpected compatibility matrix")
	}
	if got, err := sdkbridge.NegotiateVersion(v12, v1, v1); err != nil || got != v1 {
		t.Fatalf("NegotiateVersion(1.2.3, 1.0.0, 1.0.0) = (%s, %v)", got, err)
	}
	if _, err := sdkbridge.NegotiateVersion(v1, v20, v1); !errors.Is(err, sdkbridge.ErrIncompatibleVersion) {
		t.Fatalf("expected ErrIncompatibleVersion, got %v", err)
	}
	for _, bad := range []string{"", "1.0", "01.0.0", "1.0.0.0", " 1.0.0", "1.a.0", "70000.0.0"} {
		if _, err := sdkbridge.ParseProtocolVersion(bad); !errors.Is(err, sdkbridge.ErrInvalidVersion) {
			t.Errorf("ParseProtocolVersion(%q) err = %v, want ErrInvalidVersion", bad, err)
		}
	}

	tx := &domain.Transaction{
		ID:             "tx-1",
		NetworkID:      "net-1",
		Kind:           domain.KindTrade,
		Status:         domain.TxCompleted,
		PayerAccountID: "acc-a",
		PayeeAccountID: "acc-b",
		Amount:         2500,
		ReversedTotal:  0,
		LedgerSeq:      3,
	}
	rec, err := sdkbridge.NewTransactionWireRecord(tx)
	if err != nil {
		t.Fatalf("NewTransactionWireRecord: %v", err)
	}
	raw, err := sdkbridge.MarshalCanonicalTransaction(rec)
	if err != nil {
		t.Fatalf("MarshalCanonicalTransaction: %v", err)
	}
	if !bytes.Contains(raw, []byte(`"amount_minor":"2500"`)) {
		t.Errorf("missing canonical amount_minor in %s", raw)
	}

	bad := rec
	bad.Status = string(domain.TxAccepted)
	if err := bad.Validate(); !errors.Is(err, sdkbridge.ErrInvalidEnvelope) {
		t.Errorf("accepted status error = %v, want ErrInvalidEnvelope", err)
	}
	badRev := rec
	badRev.Kind = string(domain.KindReversal)
	if err := badRev.Validate(); !errors.Is(err, sdkbridge.ErrInvalidEnvelope) {
		t.Errorf("reversal without original_tx_id error = %v, want ErrInvalidEnvelope", err)
	}
}

func TestManifestAnchorCIRCBK1AndSnapshotAdapters(t *testing.T) {
	// Public regression vector matching sdk/rust/crates/circula-wasm/tests/wasm_node_smoke.mjs.
	key := []byte(strings.Join([]string{"manifest", "version", "regression", "key", "0123456789"}, "-"))
	m := sdkbridge.BackupManifestWire{
		Format:         1,
		CreatedAt:      "2026-01-02T03:04:05Z",
		Reason:         "manual",
		AppVersion:     "v1.0",
		SchemaVersion:  23,
		File:           "renamed-backup.db",
		Bytes:          123,
		SHA256:         "abcdef",
		IntegrityCheck: "ok",
		LedgerSummary: sdkbridge.LedgerSummaryWire{
			Status:          "ok",
			Networks:        2,
			FailingNetworks: 0,
			PlatformAudit:   "ok",
		},
		Encrypted:       true,
		Cipher:          "AES-256-GCM",
		PlaintextBytes:  100,
		PlaintextSHA256: "012345",
	}
	signed, err := sdkbridge.SignBackupManifestV2(m, key)
	if err != nil {
		t.Fatalf("SignBackupManifestV2: %v", err)
	}
	const wantMAC = "d9d85c5b6ef8313a065dac0eb0e75022b15e1123dad6cf8a57e7652a378b2463"
	if signed.HMACSHA256 != wantMAC {
		t.Fatalf("manifest HMAC = %s, want %s", signed.HMACSHA256, wantMAC)
	}

	var salt [16]byte
	var nonce [8]byte
	copy(salt[:], []byte{0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff, 0x01})
	copy(nonce[:], []byte{0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09})
	hdrHex, err := sdkbridge.CIRCBK1HeaderHex(sdkbridge.CIRCBK1KDFHKDF, 65536, salt, nonce)
	if err != nil {
		t.Fatalf("CIRCBK1HeaderHex: %v", err)
	}
	if len(hdrHex) != 72 || !strings.HasPrefix(hdrHex, hex.EncodeToString([]byte("CIRCBK1"))) {
		t.Fatalf("unexpected CIRCBK1 header hex: %s", hdrHex)
	}

	signer, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(testSeed(0x01), "operator-1")
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()
	cp, err := signer.SignCheckpoint(statecommit.CheckpointPayload{
		NetworkID:   "net-1",
		AuditSeq:    1,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   2,
		BackupSeq:   3,
		CreatedAtMs: 1700000000000,
	})
	if err != nil {
		t.Fatal(err)
	}
	reqBytes, err := sdkbridge.MarshalCheckpointEvalRequest(signer.PublicKey().Hex(), "operator-1", cp)
	if err != nil {
		t.Fatalf("MarshalCheckpointEvalRequest: %v", err)
	}
	if !bytes.Contains(reqBytes, []byte(`"op":"verify_checkpoint_ed25519"`)) {
		t.Fatalf("unexpected checkpoint eval request: %s", reqBytes)
	}

	// Snapshot export validation.
	checkedAt := int64(1000)
	pv := 1
	balBefore := int64(0)
	isSys := false
	effLimit := int64(1000)
	snap := verifyevidence.LedgerSnapshot{
		NetworkID: "net-1",
		Policies:  []verifyevidence.PolicySnapshot{{Version: 1, DefaultCreditLimit: 1000}},
		Accounts:  []verifyevidence.AccountSnapshot{{ID: "acc-1", NetworkID: "net-1", IsSystem: false, Balance: -50}},
		Transactions: []verifyevidence.TransactionSnapshot{
			{ID: "tx-1", NetworkID: "net-1", Kind: "trade", Status: "completed", Amount: 50},
		},
		Entries: []verifyevidence.EntrySnapshot{
			{ID: "e-1", NetworkID: "net-1", TxID: "tx-1", AccountID: "acc-1", Amount: -50, LedgerSeq: 1, PostedAtUnixMs: 1000},
		},
		CreditWitnesses: []verifyevidence.CreditWitnessSnapshot{
			{
				EntryID: "e-1", NetworkID: "net-1", CheckedAtUnixMs: &checkedAt,
				PolicyVersion: &pv, BalanceBefore: &balBefore, IsSystem: &isSys, EffectiveLimit: &effLimit,
			},
		},
	}
	wireSnap, err := sdkbridge.ExportLedgerSnapshot(snap)
	if err != nil {
		t.Fatalf("ExportLedgerSnapshot: %v", err)
	}
	if wireSnap.ProtocolVersion != "1.0.0" || len(wireSnap.CreditChecks) != 1 || wireSnap.CreditChecks[0].Witness == nil {
		t.Fatalf("unexpected wire snapshot: %+v", wireSnap)
	}

	badSnap := snap
	badSnap.CreditWitnesses = []verifyevidence.CreditWitnessSnapshot{
		{EntryID: "e-1", NetworkID: "net-1", LegacyUnverified: true, CheckedAtUnixMs: &checkedAt},
	}
	if _, err := sdkbridge.ExportLedgerSnapshot(badSnap); !errors.Is(err, sdkbridge.ErrInvalidEnvelope) {
		t.Fatalf("mixed legacy/witness error = %v, want ErrInvalidEnvelope", err)
	}
}

func TestExportSQLiteAuditChainFromLiveEnv(t *testing.T) {
	env := tu.NewEnv(t)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "bridge-demo", nil)
	a, aM := env.Member(admin, net, "alice@example.org")
	b, bM := env.Member(admin, net, "bob@example.org")
	env.Trade(net.ID, a, b, aM, bM, 1500)

	events, headSeq, headHash, err := sdkbridge.ExportSQLiteAuditChain(env.Ctx, env.Store.DB(), net.ID)
	if err != nil {
		t.Fatalf("ExportSQLiteAuditChain: %v", err)
	}
	if len(events) == 0 || headSeq != events[len(events)-1].Seq || headHash != events[len(events)-1].Hash {
		t.Fatalf("unexpected audit chain export: len=%d headSeq=%d", len(events), headSeq)
	}
	if _, err := sdkbridge.ExportAuditChainEvalJSON(events, headSeq, headHash, true); err != nil {
		t.Fatalf("ExportAuditChainEvalJSON: %v", err)
	}

	snaps := make([]verifyevidence.AuditEventSnapshot, len(events))
	for i, e := range events {
		snaps[i] = sdkbridge.AuditEventWireToSnapshot(e)
	}
	anchorKey := []byte("bridge-anchor-hmac-test-key-v2!!")
	anchor, err := sdkbridge.BuildAuditAnchorFromEvents("2026-03-01T12:00:00Z", net.ID, net.Slug, snaps, nil, anchorKey)
	if err != nil {
		t.Fatalf("BuildAuditAnchorFromEvents: %v", err)
	}
	anchorRaw, err := sdkbridge.ExportAuditAnchorV2JSON(anchor)
	if err != nil {
		t.Fatalf("ExportAuditAnchorV2JSON: %v", err)
	}
	res := verifyevidence.VerifyAuditAnchorV2(anchorRaw, anchorKey, anchor.DBID, snaps)
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("VerifyAuditAnchorV2 failed: %+v", res)
	}
}
