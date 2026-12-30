package verifyevidence_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compileVerificationResultSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		translated := strings.ReplaceAll(s, `$(?![\s\S])`, `\z`)
		return regexp.Compile(translated)
	})
	absPath, err := filepath.Abs(filepath.Join("..", "..", "docs", "protocols", "verification-result.schema.json"))
	if err != nil {
		t.Fatalf("abs schema path: %v", err)
	}
	sch, err := c.Compile(absPath)
	if err != nil {
		t.Fatalf("compile verification-result.schema.json: %v", err)
	}
	return sch
}

func assertSchemaValidResult(t *testing.T, sch *jsonschema.Schema, label string, res *verifyevidence.VerificationResult) {
	t.Helper()
	if res == nil {
		t.Fatalf("%s: nil VerificationResult", label)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("%s: marshal result: %v", label, err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%s: unmarshal result: %v", label, err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("%s: VerificationResult failed schema validation: %v\npayload:\n%s", label, err, string(raw))
	}
}

func seedExportFixture(t *testing.T) (*tu.Env, *domain.Network, domain.Actor, domain.Actor, *domain.Member, *domain.Member) {
	t.Helper()
	e := tu.NewEnv(t)
	admin := e.Person("founder@example.org")
	net, _ := e.Network(admin, "export-net", func(p *domain.Policy) {
		p.DefaultCreditLimit = 50000
		p.DualControlThreshold = 500
	})
	admin2, admin2M := e.Member(admin, net, "admin2@example.org")
	if err := e.Svc.AssignRole(e.Ctx, admin, net.ID, admin2M.ID, domain.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	alice, aliceM := e.Member(admin, net, "alice@example.org")
	bob, bobM := e.Member(admin, net, "bob@example.org")
	reviewer, reviewerM := e.Member(admin, net, "reviewer@example.org")
	if err := e.Svc.AssignRole(e.Ctx, admin, net.ID, reviewerM.ID, domain.RoleReviewer); err != nil {
		t.Fatal(err)
	}

	// Advance past 24h tenure delay for admin2 so dual-control approval succeeds.
	e.Clock.Advance(25 * time.Hour)

	// Multi-party trades.
	tx1 := e.Trade(net.ID, alice, bob, aliceM, bobM, 2000)
	tx2 := e.Trade(net.ID, bob, alice, bobM, aliceM, 900)

	// Partial reversal on tx1.
	tu.Must(e.Svc.ReverseTransaction(e.Ctx, admin, net.ID, service.ReverseInput{
		TxID: tx1.ID, Amount: 400, Reason: "partial refund", IdempotencyKey: e.Key(),
	}))

	// Direct adjustment below threshold.
	tu.Must(e.Svc.CreateAdjustment(e.Ctx, admin, net.ID, service.AdjustInput{
		MemberID: aliceM.ID, Amount: 200, Direction: service.AdjustCredit,
		Reason: "onboarding bonus", IdempotencyKey: e.Key(),
	}))

	// Dual-control adjustment above threshold (admin2 proposes; founder admin approves per A3-01).
	adjRes := tu.Must(e.Svc.CreateAdjustmentRequest(e.Ctx, admin2, net.ID, service.AdjustInput{
		MemberID: bobM.ID, Amount: 800, Direction: service.AdjustCredit,
		Reason: "community grant", IdempotencyKey: e.Key(),
	}))
	if adjRes.Pending == nil {
		t.Fatal("expected dual-control pending adjustment")
	}
	tu.Must(e.Svc.ApproveAdjustment(e.Ctx, admin, net.ID, adjRes.Pending.ID))

	// Open and decide a dispute cleanly by an independent reviewer.
	disp := tu.Must(e.Svc.OpenDispute(e.Ctx, bob, net.ID, service.OpenDisputeInput{
		TxID: tx2.ID, Category: "quality", Statement: "incomplete work", IdempotencyKey: e.Key(),
	}))
	tu.Must(e.Svc.ResolveDispute(e.Ctx, reviewer, net.ID, service.ResolveInput{
		DisputeID: disp.ID, Outcome: domain.OutcomePartiallyUpheld, Amount: 300,
		Rationale: "agreed partial credit", IdempotencyKey: e.Key(),
	}))

	return e, net, admin, alice, aliceM, bobM
}

func writeServiceExportZip(t *testing.T, e *tu.Env, actor domain.Actor, netID string, scope service.ExportScope, format service.ExportFormat, path string) *service.Manifest {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zs := service.NewZipSink(f)
	man, err := e.Svc.Export(e.Ctx, actor, netID, scope, format, zs)
	if err != nil {
		_ = zs.Close()
		_ = f.Close()
		t.Fatalf("service.Export(%s, %s): %v", scope, format, err)
	}
	if err := zs.Close(); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return man
}

func writeServiceExportDir(t *testing.T, e *tu.Env, actor domain.Actor, netID string, scope service.ExportScope, dir string) *service.Manifest {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	man, err := e.Svc.Export(e.Ctx, actor, netID, scope, service.FormatJSON, service.DirSink{Dir: dir})
	if err != nil {
		t.Fatalf("service.Export dir(%s): %v", scope, err)
	}
	return man
}

func rewriteZipFiles(t *testing.T, dst string, members map[string][]byte) {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range members {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func readZipMembers(t *testing.T, src string) map[string][]byte {
	t.Helper()
	zr, err := zip.OpenReader(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	out := make(map[string][]byte, len(zr.File))
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(rc); err != nil {
			t.Fatal(err)
		}
		_ = rc.Close()
		out[zf.Name] = buf.Bytes()
	}
	return out
}

func exportSeed(b byte) [32]byte {
	var out [32]byte
	for i := range out {
		out[i] = b
	}
	return out
}

func TestVerifyExportPackageRealServiceScopesAndDirectories(t *testing.T) {
	sch := compileVerificationResultSchema(t)
	e, net, admin, alice, _, _ := seedExportFixture(t)
	tmp := t.TempDir()

	// 1. Real ExportFull ZIP.
	fullZip := filepath.Join(tmp, "full.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportFull, service.FormatJSON, fullZip)
	fullRes := verifyevidence.VerifyExportPackage(fullZip, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "full-zip", fullRes)
	if !fullRes.OK || fullRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("full zip unexpected result: ok=%v level=%s failures=%+v", fullRes.OK, fullRes.GuaranteeLevel, fullRes.Failures)
	}
	if !strings.Contains(strings.Join(fullRes.ResidualRisks, "\n"), "audit_subjects") {
		t.Errorf("full zip missing honest audit_subjects omission disclosure: %v", fullRes.ResidualRisks)
	}
	if !strings.Contains(strings.Join(fullRes.ResidualRisks, "\n"), "posting_credit_checks") {
		t.Errorf("full zip missing honest posting_credit_checks omission disclosure: %v", fullRes.ResidualRisks)
	}

	// 2. Real ExportFull extracted directory.
	fullDir := filepath.Join(tmp, "full-dir")
	writeServiceExportDir(t, e, admin, net.ID, service.ExportFull, fullDir)
	dirRes := verifyevidence.VerifyExportPackage(fullDir, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "full-dir", dirRes)
	if !dirRes.OK || dirRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("full dir unexpected result: %+v", dirRes)
	}

	// 3. Real ExportLedger ZIP.
	ledgerZip := filepath.Join(tmp, "ledger.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportLedger, service.FormatJSON, ledgerZip)
	ledgerRes := verifyevidence.VerifyExportPackage(ledgerZip, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "ledger-zip", ledgerRes)
	if !ledgerRes.OK || ledgerRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("ledger zip unexpected result: %+v", ledgerRes)
	}

	// 4. Real ExportMine ZIP (explicitly documents partial-scope limitations!).
	mineZip := filepath.Join(tmp, "mine.zip")
	writeServiceExportZip(t, e, alice, net.ID, service.ExportMine, service.FormatJSON, mineZip)
	mineRes := verifyevidence.VerifyExportPackage(mineZip, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "mine-zip", mineRes)
	if !mineRes.OK || mineRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("mine zip unexpected result: %+v", mineRes)
	}
	if !strings.Contains(strings.Join(mineRes.ResidualRisks, "\n"), "cannot independently prove network-wide zero-sum conservation") {
		t.Errorf("mine zip missing honest partial-scope residual risk: %v", mineRes.ResidualRisks)
	}

	// 5. Real ExportAudit ZIP.
	auditZip := filepath.Join(tmp, "audit.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportAudit, service.FormatJSON, auditZip)
	auditRes := verifyevidence.VerifyExportPackage(auditZip, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "audit-zip", auditRes)
	if !auditRes.OK || auditRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("audit zip unexpected result: %+v", auditRes)
	}

	// 6. Real ExportMembers ZIP.
	membersZip := filepath.Join(tmp, "members.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportMembers, service.FormatJSON, membersZip)
	membersRes := verifyevidence.VerifyExportPackage(membersZip, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "members-zip", membersRes)
	if !membersRes.OK {
		t.Fatalf("members zip unexpected failure: %+v", membersRes.Failures)
	}

	// 7. CSV format rejected fail-closed with E_SCHEMA_UNSUPPORTED.
	csvZip := filepath.Join(tmp, "ledger-csv.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportLedger, service.FormatCSV, csvZip)
	csvRes := verifyevidence.VerifyExportPackage(csvZip, verifyevidence.ExportVerifyOptions{})
	assertSchemaValidResult(t, sch, "csv-zip", csvRes)
	if csvRes.OK || csvRes.FailureSummary[verifyevidence.ErrSchemaUnsupported] == 0 {
		t.Fatalf("expected E_SCHEMA_UNSUPPORTED for CSV export, got %+v", csvRes)
	}
}

func TestVerifyExportPackageTamperingAndArchiveHardening(t *testing.T) {
	sch := compileVerificationResultSchema(t)
	e, net, admin, _, _, _ := seedExportFixture(t)
	tmp := t.TempDir()

	baseZip := filepath.Join(tmp, "base.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportFull, service.FormatJSON, baseZip)
	baseFiles := readZipMembers(t, baseZip)

	// 1. Tampered account balance inside full.json (even when manifest SHA-256 & bytes are updated!).
	t.Run("tampered_balance_with_rehashed_manifest", func(t *testing.T) {
		var doc map[string]any
		if err := json.Unmarshal(baseFiles["full.json"], &doc); err != nil {
			t.Fatal(err)
		}
		tables := doc["tables"].(map[string]any)
		accts := tables["accounts"].([]any)
		first := accts[0].(map[string]any)
		first["balance"] = float64(999999)
		first["balance_formatted"] = domain.FormatAmount(999999, 2)
		modData, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var man map[string]any
		if err := json.Unmarshal(baseFiles["manifest.json"], &man); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(modData)
		f0 := man["files"].([]any)[0].(map[string]any)
		f0["bytes"] = len(modData)
		f0["sha256"] = hex.EncodeToString(sum[:])
		modMan, _ := json.Marshal(man)

		p := filepath.Join(tmp, "tampered-bal.zip")
		rewriteZipFiles(t, p, map[string][]byte{"manifest.json": modMan, "full.json": modData})
		res := verifyevidence.VerifyExportPackage(p, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "tampered-balance", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrBalanceMismatch] == 0 || res.FailureSummary[verifyevidence.ErrConservationViolation] == 0 {
			t.Fatalf("expected balance & conservation failures, got %+v", res)
		}
	})

	// 2. Modified manifest SHA-256.
	t.Run("modified_manifest_sha256", func(t *testing.T) {
		var man map[string]any
		_ = json.Unmarshal(baseFiles["manifest.json"], &man)
		man["files"].([]any)[0].(map[string]any)["sha256"] = strings.Repeat("a", 64)
		modMan, _ := json.Marshal(man)
		p := filepath.Join(tmp, "bad-sha.zip")
		rewriteZipFiles(t, p, map[string][]byte{"manifest.json": modMan, "full.json": baseFiles["full.json"]})
		res := verifyevidence.VerifyExportPackage(p, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "bad-sha", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for manifest sha256 mismatch, got %+v", res)
		}
	})

	// 3. Unlisted extra file in ZIP.
	t.Run("unlisted_archive_member", func(t *testing.T) {
		p := filepath.Join(tmp, "unlisted.zip")
		rewriteZipFiles(t, p, map[string][]byte{
			"manifest.json": baseFiles["manifest.json"],
			"full.json":     baseFiles["full.json"],
			"extra.json":    []byte(`{"unexpected":true}`),
		})
		res := verifyevidence.VerifyExportPackage(p, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "unlisted", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for unlisted member, got %+v", res)
		}
	})

	// 4. Zip-slip traversal entry "../evil.json".
	t.Run("zip_slip_path_traversal", func(t *testing.T) {
		p := filepath.Join(tmp, "zipslip.zip")
		rewriteZipFiles(t, p, map[string][]byte{
			"manifest.json": baseFiles["manifest.json"],
			"full.json":     baseFiles["full.json"],
			"../evil.json":  []byte(`{}`),
		})
		res := verifyevidence.VerifyExportPackage(p, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "zipslip", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for zip-slip entry, got %+v", res)
		}
	})

	// 5. Duplicate zip member names.
	t.Run("duplicate_zip_member", func(t *testing.T) {
		p := filepath.Join(tmp, "dup.zip")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		zw := zip.NewWriter(f)
		for _, item := range []struct {
			name string
			data []byte
		}{
			{"manifest.json", baseFiles["manifest.json"]},
			{"full.json", baseFiles["full.json"]},
			{"full.json", baseFiles["full.json"]},
		} {
			w, _ := zw.Create(item.name)
			_, _ = w.Write(item.data)
		}
		_ = zw.Close()
		_ = f.Close()
		res := verifyevidence.VerifyExportPackage(p, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "dup-zip", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for duplicate zip member, got %+v", res)
		}
	})

	// 6. Decompression bomb / MaxArchiveBytes guard.
	t.Run("decompression_bomb_cap", func(t *testing.T) {
		res := verifyevidence.VerifyExportPackage(baseZip, verifyevidence.ExportVerifyOptions{
			MaxArchiveBytes: 64,
		})
		assertSchemaValidResult(t, sch, "bomb-cap", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for MaxArchiveBytes exceeded, got %+v", res)
		}
	})

	// 7. Symlink rejected (both archive root and member inside extracted dir).
	t.Run("symlink_rejected", func(t *testing.T) {
		symZip := filepath.Join(tmp, "link.zip")
		if err := os.Symlink(baseZip, symZip); err != nil {
			t.Fatal(err)
		}
		res := verifyevidence.VerifyExportPackage(symZip, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "sym-zip", res)
		if res.OK || res.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for symlink zip, got %+v", res)
		}

		symDir := filepath.Join(tmp, "sym-dir")
		if err := os.MkdirAll(symDir, 0o700); err != nil {
			t.Fatal(err)
		}
		realTarget := filepath.Join(tmp, "outside.json")
		_ = os.WriteFile(realTarget, baseFiles["full.json"], 0o600)
		_ = os.WriteFile(filepath.Join(symDir, "manifest.json"), baseFiles["manifest.json"], 0o600)
		if err := os.Symlink(realTarget, filepath.Join(symDir, "full.json")); err != nil {
			t.Fatal(err)
		}
		dirRes := verifyevidence.VerifyExportPackage(symDir, verifyevidence.ExportVerifyOptions{})
		assertSchemaValidResult(t, sch, "sym-dir-member", dirRes)
		if dirRes.OK || dirRes.FailureSummary[verifyevidence.ErrInputInvalid] == 0 {
			t.Fatalf("expected E_INPUT_INVALID for symlink inside export dir, got %+v", dirRes)
		}
	})
}

func TestVerifyExportPackageExternalAnchorAndEd25519QuorumCheckpoints(t *testing.T) {
	sch := compileVerificationResultSchema(t)
	e, net, admin, alice, _, _ := seedExportFixture(t)
	tmp := t.TempDir()

	fullZip := filepath.Join(tmp, "full-ext.zip")
	man := writeServiceExportZip(t, e, admin, net.ID, service.ExportFull, service.FormatJSON, fullZip)
	auditZip := filepath.Join(tmp, "audit-ext.zip")
	writeServiceExportZip(t, e, admin, net.ID, service.ExportAudit, service.FormatJSON, auditZip)
	mineZip := filepath.Join(tmp, "mine-ext.zip")
	writeServiceExportZip(t, e, alice, net.ID, service.ExportMine, service.FormatJSON, mineZip)

	// Read real audit tail from exported full.json.
	files := readZipMembers(t, fullZip)
	var doc struct {
		Tables struct {
			AuditEvents []struct {
				Seq  int64  `json:"seq"`
				Hash string `json:"hash"`
			} `json:"audit_events"`
		} `json:"tables"`
	}
	if err := json.Unmarshal(files["full.json"], &doc); err != nil {
		t.Fatal(err)
	}
	lastAudit := doc.Tables.AuditEvents[len(doc.Tables.AuditEvents)-1]

	// Build a valid keyed audit-anchor v2 covering the network.
	anchorHMACMaterial := []byte("synthetic-export-anchor-hmac-material")
	anchor := verifyevidence.AuditAnchorV2{
		Version:   2,
		CreatedAt: "2026-03-02T14:00:00Z",
		DBID:      "0123456789abcdef",
		Networks: []verifyevidence.AnchorNetwork{
			{NetworkID: net.ID, Slug: net.Slug, Seq: lastAudit.Seq, Hash: lastAudit.Hash},
		},
		Platform: &verifyevidence.AnchorCheckpoint{Seq: 0, Hash: ""},
	}
	mac, err := verifyevidence.ComputeAnchorMAC(anchor, anchorHMACMaterial)
	if err != nil {
		t.Fatal(err)
	}
	anchor.MAC = mac
	anchorRaw, _ := json.Marshal(anchor)

	hmacRes := verifyevidence.VerifyExportPackage(fullZip, verifyevidence.ExportVerifyOptions{
		AnchorJSON:    anchorRaw,
		AnchorHMACKey: anchorHMACMaterial,
		ExpectedDBID:  anchor.DBID,
	})
	assertSchemaValidResult(t, sch, "export-hmac-anchor", hmacRes)
	if !hmacRes.OK || hmacRes.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("expected GuaranteeHMACAnchored, got ok=%v level=%s failures=%+v", hmacRes.OK, hmacRes.GuaranteeLevel, hmacRes.Failures)
	}

	// Build a 2-of-3 Ed25519 quorum checkpoint verifier and valid quorum checkpoint.
	s1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x11), "witness-1")
	defer s1.Close()
	s2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x22), "witness-2")
	defer s2.Close()
	s3, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(exportSeed(0x33), "witness-3")
	defer s3.Close()

	quorumV, err := verifyevidence.NewQuorumCheckpointVerifier(2, map[string]string{
		s1.SignerID(): s1.PublicKey().Hex(),
		s2.SignerID(): s2.PublicKey().Hex(),
		s3.SignerID(): s3.PublicKey().Hex(),
	})
	if err != nil {
		t.Fatal(err)
	}

	cpPayload := statecommit.CheckpointPayload{
		NetworkID:   net.ID,
		AuditSeq:    lastAudit.Seq,
		AuditHash:   lastAudit.Hash,
		LedgerSeq:   man.LedgerSeq,
		BackupSeq:   1,
		CreatedAtMs: 1772460000000,
	}
	sig1, err := s1.SignCheckpoint(cpPayload)
	if err != nil {
		t.Fatal(err)
	}
	sig2, err := s2.SignCheckpoint(cpPayload)
	if err != nil {
		t.Fatal(err)
	}
	quorumObs := verifyevidence.CheckpointObservation{
		Source: "witness-quorum",
		Payload: verifyevidence.CheckpointPayload{
			NetworkID:   cpPayload.NetworkID,
			AuditSeq:    cpPayload.AuditSeq,
			AuditHash:   cpPayload.AuditHash,
			LedgerSeq:   cpPayload.LedgerSeq,
			BackupSeq:   cpPayload.BackupSeq,
			CreatedAtMs: cpPayload.CreatedAtMs,
		},
		Attestations: []verifyevidence.CheckpointAttestation{
			{SignerID: sig1.SignerID, SignatureHex: sig1.SignatureHex},
			{SignerID: sig2.SignerID, SignatureHex: sig2.SignatureHex},
		},
	}

	// Valid quorum checkpoint on full export -> GuaranteeQuorumAttested!
	qFullRes := verifyevidence.VerifyExportPackage(fullZip, verifyevidence.ExportVerifyOptions{
		Checkpoints: []verifyevidence.CheckpointObservation{quorumObs},
		SigVerifier: quorumV,
	})
	assertSchemaValidResult(t, sch, "export-full-quorum", qFullRes)
	if !qFullRes.OK || qFullRes.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("expected GuaranteeQuorumAttested on full export, got ok=%v level=%s failures=%+v", qFullRes.OK, qFullRes.GuaranteeLevel, qFullRes.Failures)
	}

	// Valid quorum checkpoint on audit export (which has newer seq because full export was audited!) -> valid growth!
	qAuditRes := verifyevidence.VerifyExportPackage(auditZip, verifyevidence.ExportVerifyOptions{
		Checkpoints: []verifyevidence.CheckpointObservation{quorumObs},
		SigVerifier: quorumV,
	})
	assertSchemaValidResult(t, sch, "export-audit-quorum", qAuditRes)
	if !qAuditRes.OK || qAuditRes.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("expected GuaranteeQuorumAttested on audit export, got ok=%v level=%s failures=%+v", qAuditRes.OK, qAuditRes.GuaranteeLevel, qAuditRes.Failures)
	}

	// Mismatched external checkpoint (forged/equivocating audit_hash signed by quorum) -> E_EQUIVOCATION_DETECTED!
	badPayload := cpPayload
	badPayload.AuditHash = strings.Repeat("e", 64)
	bs1, _ := s1.SignCheckpoint(badPayload)
	bs2, _ := s2.SignCheckpoint(badPayload)
	badObs := verifyevidence.CheckpointObservation{
		Source: "witness-quorum-alt",
		Payload: verifyevidence.CheckpointPayload{
			NetworkID:   badPayload.NetworkID,
			AuditSeq:    badPayload.AuditSeq,
			AuditHash:   badPayload.AuditHash,
			LedgerSeq:   badPayload.LedgerSeq,
			BackupSeq:   badPayload.BackupSeq,
			CreatedAtMs: badPayload.CreatedAtMs,
		},
		Attestations: []verifyevidence.CheckpointAttestation{
			{SignerID: bs1.SignerID, SignatureHex: bs1.SignatureHex},
			{SignerID: bs2.SignerID, SignatureHex: bs2.SignatureHex},
		},
	}
	equivRes := verifyevidence.VerifyExportPackage(fullZip, verifyevidence.ExportVerifyOptions{
		Checkpoints: []verifyevidence.CheckpointObservation{badObs},
		SigVerifier: quorumV,
	})
	assertSchemaValidResult(t, sch, "export-equivocation", equivRes)
	if equivRes.OK || equivRes.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
		t.Fatalf("expected E_EQUIVOCATION_DETECTED on mismatched checkpoint, got %+v", equivRes)
	}

	// Checkpoint supplied to mine export (no audit_events) fails closed and never claims quorum_attested.
	mineCPRes := verifyevidence.VerifyExportPackage(mineZip, verifyevidence.ExportVerifyOptions{
		Checkpoints: []verifyevidence.CheckpointObservation{quorumObs},
		SigVerifier: quorumV,
	})
	assertSchemaValidResult(t, sch, "export-mine-checkpoint-fail-closed", mineCPRes)
	if mineCPRes.OK || mineCPRes.FailureSummary[verifyevidence.ErrAnchorHistoryMismatch] == 0 {
		t.Fatalf("expected E_ANCHOR_HISTORY_MISMATCH on mine export with audit checkpoint, got %+v", mineCPRes)
	}
}
