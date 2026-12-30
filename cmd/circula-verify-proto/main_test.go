package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
	"github.com/santhosh-tekuri/jsonschema/v6"
	_ "modernc.org/sqlite"
)

var (
	resultSchemaOnce sync.Once
	resultSchema     *jsonschema.Schema
	resultSchemaErr  error
)

func getVerificationResultSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	resultSchemaOnce.Do(func() {
		c := jsonschema.NewCompiler()
		c.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
			translated := strings.ReplaceAll(s, `$(?![\s\S])`, `\z`)
			return regexp.Compile(translated)
		})
		absPath, err := filepath.Abs(filepath.Join("..", "..", "docs", "protocols", "verification-result.schema.json"))
		if err != nil {
			resultSchemaErr = err
			return
		}
		resultSchema, resultSchemaErr = c.Compile(absPath)
	})
	if resultSchemaErr != nil {
		t.Fatalf("compile verification-result.schema.json: %v", resultSchemaErr)
	}
	return resultSchema
}

func writeTempJSON(t *testing.T, dir, name string, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func decodeResult(t *testing.T, out []byte) verifyevidence.VerificationResult {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("stdout is not valid JSON: %v\noutput:\n%s", err, string(out))
	}
	if err := getVerificationResultSchema(t).Validate(inst); err != nil {
		t.Fatalf("stdout failed verification-result.schema.json validation: %v\noutput:\n%s", err, string(out))
	}
	var res verifyevidence.VerificationResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("stdout is not valid VerificationResult JSON: %v\noutput:\n%s", err, string(out))
	}
	if res.SchemaVersion != verifyevidence.ResultSchemaVersion {
		t.Fatalf("schema_version = %q, want %q", res.SchemaVersion, verifyevidence.ResultSchemaVersion)
	}
	return res
}

func makeAuditEvent(id, netID string, seq int64, prev string, atMs int64) verifyevidence.AuditEventSnapshot {
	ev := verifyevidence.AuditEventSnapshot{
		ID:               id,
		NetworkID:        netID,
		Seq:              seq,
		OccurredAtUnixMs: atMs,
		ActorType:        string(domain.ActorMember),
		ActorID:          "mem-1",
		Action:           domain.ActTxCompleted,
		TargetType:       "transaction",
		TargetID:         "tx-1",
		PrevHash:         prev,
	}
	domEv := &domain.AuditEvent{
		ID: ev.ID, NetworkID: ev.NetworkID, Seq: ev.Seq, OccurredAt: time.UnixMilli(atMs).UTC(),
		ActorType: domain.ActorType(ev.ActorType), ActorID: ev.ActorID, Action: ev.Action,
		TargetType: ev.TargetType, TargetID: ev.TargetID, PrevHash: ev.PrevHash,
	}
	ev.Hash = integrity.AuditHash(domEv)
	return ev
}

func TestCLISnapshotSubcommand(t *testing.T) {
	dir := t.TempDir()
	const netID = "net-cli"
	const at int64 = 1765843200000
	bal0 := int64(0)
	lim := int64(500)
	polV := 1
	isSys := false
	atVal := at
	ev1 := makeAuditEvent("au-1", netID, 1, "", at)

	snap := verifyevidence.LedgerSnapshot{
		SchemaVersion:    verifyevidence.EvidenceSchemaVersion,
		NetworkID:        netID,
		NetworkLedgerSeq: 1,
		PolicyVersion:    1,
		Policies:         []verifyevidence.PolicySnapshot{{Version: 1, Decimals: 2, DefaultCreditLimit: 500, MaxTxAmount: 10000}},
		Accounts: []verifyevidence.AccountSnapshot{
			{ID: "sys", NetworkID: netID, IsSystem: true, Balance: 0},
			{ID: "a1", NetworkID: netID, MemberID: "m1", Balance: -100},
			{ID: "a2", NetworkID: netID, MemberID: "m2", Balance: 100},
		},
		Transactions: []verifyevidence.TransactionSnapshot{
			{ID: "t1", NetworkID: netID, Kind: "trade", Status: "completed", PayerAccountID: "a1", PayeeAccountID: "a2", Amount: 100, LedgerSeq: 1},
		},
		Entries: []verifyevidence.EntrySnapshot{
			{ID: "e1", NetworkID: netID, TxID: "t1", AccountID: "a1", Amount: -100, LedgerSeq: 1, PostedAtUnixMs: at},
			{ID: "e2", NetworkID: netID, TxID: "t1", AccountID: "a2", Amount: 100, LedgerSeq: 1, PostedAtUnixMs: at},
		},
		CreditWitnesses: []verifyevidence.CreditWitnessSnapshot{
			{EntryID: "e1", NetworkID: netID, CheckedAtUnixMs: &atVal, PolicyVersion: &polV, BalanceBefore: &bal0, IsSystem: &isSys, EffectiveLimit: &lim},
		},
		AuditEvents: []verifyevidence.AuditEventSnapshot{ev1},
		AuditHead:   &verifyevidence.AuditHeadSnapshot{NetworkID: netID, Seq: 1, Hash: ev1.Hash},
	}

	okPath := writeTempJSON(t, dir, "snap-ok.json", snap)
	var out, errOut bytes.Buffer
	if code := run([]string{"snapshot", okPath}, &out, &errOut); code != exitOK {
		t.Fatalf("snapshot ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res := decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("unexpected ok snapshot result: %+v", res)
	}

	// Tamper cached balance -> exit 3
	snap.Accounts[1].Balance = -999
	badPath := writeTempJSON(t, dir, "snap-bad.json", snap)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"snapshot", "-input", badPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("snapshot bad: code=%d want %d stderr=%s", code, exitVerifyFailed, errOut.String())
	}
	res = decodeResult(t, out.Bytes())
	if res.OK || res.FailureSummary[verifyevidence.ErrBalanceMismatch] == 0 {
		t.Fatalf("expected E_BALANCE_MISMATCH, got %+v", res)
	}
}

func TestCLIAnchorSubcommand(t *testing.T) {
	dir := t.TempDir()
	ev1 := makeAuditEvent("au-1", "net-1", 1, "", 1765843200000)
	events := []verifyevidence.AuditEventSnapshot{ev1}
	dbID := verifyevidence.ComputeAnchorDBID(events)
	key := []byte("synthetic-cli-anchor-key")

	anchor := verifyevidence.AuditAnchorV2{
		Version:   2,
		CreatedAt: "2026-12-20T00:00:00Z",
		DBID:      dbID,
		Networks:  []verifyevidence.AnchorNetwork{{NetworkID: "net-1", Slug: "n1", Seq: 1, Hash: ev1.Hash}},
		Platform:  &verifyevidence.AnchorCheckpoint{Seq: 0, Hash: ""},
	}
	mac, err := verifyevidence.ComputeAnchorMAC(anchor, key)
	if err != nil {
		t.Fatal(err)
	}
	anchor.MAC = mac

	anchorPath := writeTempJSON(t, dir, "anchor.json", anchor)
	eventsPath := writeTempJSON(t, dir, "events.json", events)
	keyPath := filepath.Join(dir, "anchor.key")
	if err := os.WriteFile(keyPath, append(key, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	if code := run([]string{"anchor", "-anchor", anchorPath, "-events", eventsPath, "-key-file", keyPath, "-db-id", dbID}, &out, &errOut); code != exitOK {
		t.Fatalf("anchor ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res := decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("unexpected anchor result: %+v", res)
	}

	// Wrong key -> exit 3
	badKeyPath := filepath.Join(dir, "bad.key")
	if err := os.WriteFile(badKeyPath, []byte("wrong-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"anchor", "-events", eventsPath, "-key-file", badKeyPath, anchorPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("anchor bad key: code=%d want %d", code, exitVerifyFailed)
	}
	res = decodeResult(t, out.Bytes())
	if res.OK || res.FailureSummary[verifyevidence.ErrAnchorMACInvalid] == 0 {
		t.Fatalf("expected E_ANCHOR_MAC_INVALID, got %+v", res)
	}
}

func TestCLIHistoriesMirrorAdminSelectiveSubcommands(t *testing.T) {
	dir := t.TempDir()
	h1 := strings.Repeat("1", 64)
	h2 := strings.Repeat("2", 64)

	// 1. histories (OK & equivocation FAIL)
	obsOK := []verifyevidence.CheckpointObservation{
		{Source: "c1", Payload: verifyevidence.CheckpointPayload{NetworkID: "net-1", AuditSeq: 1, AuditHash: h1, LedgerSeq: 1, BackupSeq: 1}},
		{Source: "c2", Payload: verifyevidence.CheckpointPayload{NetworkID: "net-1", AuditSeq: 2, AuditHash: h2, LedgerSeq: 2, BackupSeq: 2}},
	}
	histOKPath := writeTempJSON(t, dir, "hist-ok.json", obsOK)
	var out, errOut bytes.Buffer
	if code := run([]string{"histories", histOKPath}, &out, &errOut); code != exitOK {
		t.Fatalf("histories ok: code=%d stderr=%s", code, errOut.String())
	}
	decodeResult(t, out.Bytes())

	obsEquiv := []verifyevidence.CheckpointObservation{
		obsOK[1],
		{Source: "c3", Payload: verifyevidence.CheckpointPayload{NetworkID: "net-1", AuditSeq: 2, AuditHash: strings.Repeat("f", 64), LedgerSeq: 2, BackupSeq: 2}},
	}
	histBadPath := writeTempJSON(t, dir, "hist-bad.json", obsEquiv)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"histories", histBadPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("histories equiv: code=%d want %d", code, exitVerifyFailed)
	}
	if res := decodeResult(t, out.Bytes()); res.FailureSummary[verifyevidence.ErrEquivocationDetected] == 0 {
		t.Fatalf("expected E_EQUIVOCATION_DETECTED, got %+v", res)
	}

	// 2. mirror (OK & divergence FAIL)
	ev1 := makeAuditEvent("au-1", "net-1", 1, "", 1765843200000)
	eventsPath := writeTempJSON(t, dir, "mirror-events.json", []verifyevidence.AuditEventSnapshot{ev1})
	lineOK, _ := json.Marshal(verifyevidence.MirrorRecord{
		NetworkID: ev1.NetworkID, Seq: ev1.Seq, ID: ev1.ID,
		OccurredAt: time.UnixMilli(ev1.OccurredAtUnixMs).UTC().Format(time.RFC3339Nano),
		ActorType:  ev1.ActorType, ActorID: ev1.ActorID, Action: ev1.Action,
		TargetType: ev1.TargetType, TargetID: ev1.TargetID, PrevHash: ev1.PrevHash, Hash: ev1.Hash,
	})
	mirrorOKPath := filepath.Join(dir, "mirror-ok.jsonl")
	if err := os.WriteFile(mirrorOKPath, append(lineOK, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"mirror", "-events", eventsPath, mirrorOKPath}, &out, &errOut); code != exitOK {
		t.Fatalf("mirror ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	decodeResult(t, out.Bytes())

	lineBad, _ := json.Marshal(verifyevidence.MirrorRecord{
		NetworkID: ev1.NetworkID, Seq: ev1.Seq, ID: ev1.ID,
		OccurredAt: time.UnixMilli(ev1.OccurredAtUnixMs).UTC().Format(time.RFC3339Nano),
		ActorType:  ev1.ActorType, ActorID: ev1.ActorID, Action: ev1.Action,
		TargetType: ev1.TargetType, TargetID: ev1.TargetID, PrevHash: ev1.PrevHash, Hash: strings.Repeat("e", 64),
	})
	mirrorBadPath := filepath.Join(dir, "mirror-bad.jsonl")
	if err := os.WriteFile(mirrorBadPath, append(lineBad, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"mirror", "-events", eventsPath, mirrorBadPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("mirror bad: code=%d want %d", code, exitVerifyFailed)
	}
	if res := decodeResult(t, out.Bytes()); res.FailureSummary[verifyevidence.ErrMirrorDivergence] == 0 {
		t.Fatalf("expected E_MIRROR_DIVERGENCE, got %+v", res)
	}

	// 3. admin-transitions (OK & break-glass FAIL)
	adm := verifyevidence.AdminTransitionEvidence{
		NetworkID: "net-1",
		BreakGlassSessions: []verifyevidence.BreakGlassRecord{
			{
				ID: "bg-1", NetworkID: "net-1", OperatorLabel: "op-a@example.test", SecondOperator: "op-b@example.test",
				Reason: "stabilize", OpenedAtUnixMs: 1000, ExpiresAtUnixMs: 1000 + 3600*1000,
			},
		},
	}
	admOKPath := writeTempJSON(t, dir, "adm-ok.json", adm)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"admin-transitions", admOKPath}, &out, &errOut); code != exitOK {
		t.Fatalf("admin-transitions ok: code=%d stderr=%s", code, errOut.String())
	}
	decodeResult(t, out.Bytes())

	adm.BreakGlassSessions[0].SecondOperator = ""
	admBadPath := writeTempJSON(t, dir, "adm-bad.json", adm)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"admin-transitions", admBadPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("admin-transitions bad: code=%d want %d", code, exitVerifyFailed)
	}
	if res := decodeResult(t, out.Bytes()); res.FailureSummary[verifyevidence.ErrAdminBreakGlassViolation] == 0 {
		t.Fatalf("expected E_ADMIN_BREAK_GLASS_VIOLATION, got %+v", res)
	}

	// 4. selective (OK & tampered FAIL)
	p0 := []byte(`{"id":"row-0","amount":-10}`)
	p1 := []byte(`{"id":"row-1","amount":10}`)
	leaves := [][32]byte{
		verifyevidence.HashMerkleLeaf("circula.entry.v1", p0),
		verifyevidence.HashMerkleLeaf("circula.entry.v1", p1),
	}
	root, path, err := verifyevidence.BuildMerkleInclusionProof(leaves, 1)
	if err != nil {
		t.Fatal(err)
	}
	sel := verifyevidence.SelectiveInclusionBundle{
		SchemaVersion:    verifyevidence.EvidenceSchemaVersion,
		Scope:            "net-1",
		CommittedRoot:    hex.EncodeToString(root[:]),
		LeafIndex:        1,
		TreeSize:         2,
		LeafDomain:       "circula.entry.v1",
		DisclosedPayload: p1,
		AuditPath:        path,
	}
	selOKPath := writeTempJSON(t, dir, "sel-ok.json", sel)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"selective", selOKPath}, &out, &errOut); code != exitOK {
		t.Fatalf("selective ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	decodeResult(t, out.Bytes())

	sel.DisclosedPayload = []byte(`{"id":"row-1","amount":11}`)
	selBadPath := writeTempJSON(t, dir, "sel-bad.json", sel)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"selective", selBadPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("selective bad: code=%d want %d", code, exitVerifyFailed)
	}
	if res := decodeResult(t, out.Bytes()); res.FailureSummary[verifyevidence.ErrSelectiveProofInvalid] == 0 {
		t.Fatalf("expected E_SELECTIVE_PROOF_INVALID, got %+v", res)
	}
}

func TestCLISafeFileGuardsAndUsageErrors(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.json")
	if err := os.WriteFile(realFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	sym := filepath.Join(dir, "link.json")
	if err := os.Symlink(realFile, sym); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	// Symlink rejected with exit 2
	if code := run([]string{"snapshot", sym}, &out, &errOut); code != exitUsage || !strings.Contains(errOut.String(), "symlink") {
		t.Fatalf("symlink: code=%d stderr=%q", code, errOut.String())
	}

	// Directory rejected with exit 2
	errOut.Reset()
	if code := run([]string{"snapshot", dir}, &out, &errOut); code != exitUsage || !strings.Contains(errOut.String(), "not a regular file") {
		t.Fatalf("directory: code=%d stderr=%q", code, errOut.String())
	}

	// Oversized file rejected by readBoundedRegularFile
	big := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(big, make([]byte, 128), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBoundedRegularFile(big, 64); err == nil || !strings.Contains(err.Error(), "exceeds maximum size") {
		t.Fatalf("oversized file error = %v, want exceeds maximum size", err)
	}

	// Unknown subcommand & missing args -> exit 2
	errOut.Reset()
	if code := run([]string{"bogus"}, &out, &errOut); code != exitUsage {
		t.Fatalf("unknown subcommand: code=%d want %d", code, exitUsage)
	}
	errOut.Reset()
	if code := run(nil, &out, &errOut); code != exitUsage {
		t.Fatalf("no args: code=%d want %d", code, exitUsage)
	}
}

func cliTestSeed(b byte) [32]byte {
	var out [32]byte
	for i := range out {
		out[i] = b
	}
	return out
}

func TestCLIHistoriesCheckpointKeysAndStateCheckpoint(t *testing.T) {
	dir := t.TempDir()
	s1, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(cliTestSeed(0x11), "witness-1")
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	s2, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(cliTestSeed(0x22), "witness-2")
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	// Single-key histories test.
	singleKeysPath := writeTempJSON(t, dir, "single-keys.json", map[string]any{
		"signer_id":      s1.SignerID(),
		"public_key_hex": s1.PublicKey().Hex(),
	})
	cp1Payload := statecommit.CheckpointPayload{
		NetworkID:   "net-cli-cp",
		AuditSeq:    1,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   1,
		BackupSeq:   1,
		CreatedAtMs: 1765886400000,
	}
	sc1, err := s1.SignCheckpoint(cp1Payload)
	if err != nil {
		t.Fatal(err)
	}
	obs := []verifyevidence.CheckpointObservation{{
		Source: "witness-1",
		Payload: verifyevidence.CheckpointPayload{
			NetworkID:   cp1Payload.NetworkID,
			AuditSeq:    cp1Payload.AuditSeq,
			AuditHash:   cp1Payload.AuditHash,
			LedgerSeq:   cp1Payload.LedgerSeq,
			BackupSeq:   cp1Payload.BackupSeq,
			CreatedAtMs: cp1Payload.CreatedAtMs,
		},
		SignerID:     sc1.SignerID,
		SignatureHex: sc1.SignatureHex,
	}}
	obsPath := writeTempJSON(t, dir, "obs-single.json", obs)

	var out, errOut bytes.Buffer
	if code := run([]string{"histories", "-checkpoint-keys", singleKeysPath, obsPath}, &out, &errOut); code != exitOK {
		t.Fatalf("histories single-key ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res := decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("unexpected histories single-key result: %+v", res)
	}

	// Quorum 2-of-2 histories & state-checkpoint test.
	quorumKeysPath := writeTempJSON(t, dir, "quorum-keys.json", map[string]any{
		"threshold": 2,
		"signers": map[string]string{
			s1.SignerID(): s1.PublicKey().Hex(),
			s2.SignerID(): s2.PublicKey().Hex(),
		},
	})
	sc2, _ := s2.SignCheckpoint(cp1Payload)
	qObs := []verifyevidence.CheckpointObservation{{
		Source:  "quorum-net",
		Payload: obs[0].Payload,
		Attestations: []verifyevidence.CheckpointAttestation{
			{SignerID: sc1.SignerID, SignatureHex: sc1.SignatureHex},
			{SignerID: sc2.SignerID, SignatureHex: sc2.SignatureHex},
		},
	}}
	qObsPath := writeTempJSON(t, dir, "obs-quorum.json", qObs)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"histories", "-checkpoint-keys", quorumKeysPath, qObsPath}, &out, &errOut); code != exitOK {
		t.Fatalf("histories quorum ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res = decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("unexpected histories quorum result: %+v", res)
	}

	// Build two valid state commitments and quorum state checkpoints.
	snap1 := statecommit.LedgerSnapshotInput{
		Context:   statecommit.DomainContext{ProtocolVersion: statecommit.ProtocolVersionV1, InstanceID: "inst-1", NetworkID: "net-cli-sc"},
		LedgerSeq: 1,
		Accounts: []statecommit.AccountState{
			{AccountID: "sys", IsSystem: true, Balance: 0},
			{AccountID: "a1", Balance: -50},
			{AccountID: "a2", Balance: 50},
		},
		Entries: []statecommit.EntryRecord{
			{EntryID: "e1", TxID: "tx1", AccountID: "a1", LedgerSeq: 1, Amount: -50, PostedAtMs: 1765886400000},
			{EntryID: "e2", TxID: "tx1", AccountID: "a2", LedgerSeq: 1, Amount: 50, PostedAtMs: 1765886400000},
		},
		Audit: []statecommit.AuditAnchorPoint{{Seq: 1, Hash: strings.Repeat("b", 64)}},
	}
	commit1, err := statecommit.BuildStateCommitment(snap1)
	if err != nil {
		t.Fatal(err)
	}
	scp1, err := statecommit.NewStateCheckpointPayload(commit1, 1, 1765886401000)
	if err != nil {
		t.Fatal(err)
	}
	s1cp1, _ := s1.SignStateCheckpoint(scp1)
	s2cp1, _ := s2.SignStateCheckpoint(scp1)
	qcp1 := statecommit.NewQuorumStateCheckpoint(scp1)
	_ = qcp1.PushSigned(s1cp1)
	_ = qcp1.PushSigned(s2cp1)

	qcpPath := writeTempJSON(t, dir, "qcp.json", map[string]any{
		"checkpoints": []statecommit.QuorumStateCheckpoint{qcp1},
		"snapshot":    snap1,
	})
	out.Reset()
	errOut.Reset()
	if code := run([]string{"state-checkpoint", "-checkpoint-keys", quorumKeysPath, qcpPath}, &out, &errOut); code != exitOK {
		t.Fatalf("state-checkpoint quorum ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res = decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("unexpected state-checkpoint quorum result: %+v", res)
	}

	// Single signed state checkpoint tampered -> exit 3.
	s1Bad := s1cp1
	s1Bad.Payload.BackupSeq++
	s1BadPath := writeTempJSON(t, dir, "scp-bad.json", s1Bad)
	out.Reset()
	errOut.Reset()
	if code := run([]string{"state-checkpoint", "-checkpoint-keys", singleKeysPath, s1BadPath}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("state-checkpoint tampered: code=%d want %d stderr=%s", code, exitVerifyFailed, errOut.String())
	}
	res = decodeResult(t, out.Bytes())
	if res.OK || res.FailureSummary[verifyevidence.ErrCheckpointSignatureInvalid] == 0 {
		t.Fatalf("expected E_CHECKPOINT_SIGNATURE_INVALID, got %+v", res)
	}
}

func TestCLIDisclosureSubcommand(t *testing.T) {
	dir := t.TempDir()
	seed := cliTestSeed(0x77)
	signer, err := disclosure.NewBundleSigner("issuer-cli-01", seed[:])
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()

	salt := cliTestSeed(0x88)
	netCommit, err := disclosure.BlindedScopeID("01950000-0000-7000-8000-000000000010", salt[:])
	if err != nil {
		t.Fatal(err)
	}
	tree, err := disclosure.BuildFieldTree([]disclosure.FieldInput{
		{Name: "balance", Value: "-250", Salt: salt[:]},
		{Name: "ledger_seq", Value: "9", Salt: salt[:]},
	})
	if err != nil {
		t.Fatal(err)
	}
	disclosed, err := tree.SelectDisclosedFields(disclosure.PurposeBalanceAttestation, []string{"balance"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := signer.SignBundle(&disclosure.DisclosureBundle{
		SchemaVersion:       disclosure.ProtocolVersionV1,
		ProtocolVersion:     disclosure.ProtocolVersionV1,
		NetworkCommitmentID: netCommit,
		Purpose:             disclosure.PurposeBalanceAttestation,
		Audience:            "auditor.example.test",
		IssuedAtMs:          1765886400000,
		ExpiresAtMs:         1765890000000,
		Nonce:               "cli-disclosure-nonce-01",
		PublicContext: disclosure.PublicVerificationContext{
			ProtocolVersion:      disclosure.ProtocolVersionV1,
			NetworkCommitmentID:  netCommit,
			LedgerSeq:            9,
			AuditSeq:             3,
			AuditHash:            strings.Repeat("c", 64),
			StateRoot:            strings.Repeat("d", 64),
			ConservationVerified: true,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	})
	if err != nil {
		t.Fatal(err)
	}
	bundlePath := writeTempJSON(t, dir, "disclosure-ok.json", bundle)
	pubPath := filepath.Join(dir, "issuer.pub")
	if err := os.WriteFile(pubPath, []byte(signer.PublicKeyHex()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := run([]string{
		"disclosure",
		"-pubkey-file", pubPath,
		"-audience", "auditor.example.test",
		"-network-commitment", netCommit,
		"-issuer", "issuer-cli-01",
		"-now-ms", "1765887000000",
		bundlePath,
	}, &out, &errOut)
	if code != exitOK {
		t.Fatalf("disclosure ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res := decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeExternallyCheckpointed {
		t.Fatalf("unexpected disclosure ok result: %+v", res)
	}

	// Tampered audience -> exit 3 with E_DISCLOSURE_INVALID.
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"disclosure",
		"-pubkey", signer.PublicKeyHex(),
		"-audience", "wrong-auditor.example.test",
		"-network-commitment", netCommit,
		"-now-ms", "1765887000000",
		bundlePath,
	}, &out, &errOut)
	if code != exitVerifyFailed {
		t.Fatalf("disclosure wrong audience: code=%d want %d stderr=%s", code, exitVerifyFailed, errOut.String())
	}
	res = decodeResult(t, out.Bytes())
	if res.OK || res.FailureSummary[verifyevidence.ErrDisclosureInvalid] == 0 {
		t.Fatalf("expected E_DISCLOSURE_INVALID, got %+v", res)
	}
}

func TestCLIExportZipAndSQLiteCopySubcommands(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	dbPath := filepath.Join(dir, "circula-cli.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	clk := &tu.Clock{}
	clk.Advance(time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC).Sub(time.Time{}))
	svc, err := service.New(st, service.Config{
		Clock: clk,
		IDs:   &tu.IDs{},
		Argon: service.Argon2Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 16, SaltLen: 8},
	})
	if err != nil {
		_ = st.Close()
		t.Fatalf("service.New: %v", err)
	}

	reg := func(login string) domain.Actor {
		p, err := svc.RegisterPerson(ctx, service.RegisterInput{Login: login, Password: "correct horse battery"})
		if err != nil {
			t.Fatal(err)
		}
		return domain.Actor{PersonID: p.ID, Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	}
	admin := reg("cli-admin@example.org")
	pol := domain.DefaultPolicy()
	pol.DefaultCreditLimit = 10000
	net, _, err := svc.CreateNetwork(ctx, admin, service.CreateNetworkInput{
		Name: "CLI Net", Slug: "cli-net", Policy: &pol, CreatorDisplayName: "Founder",
	})
	if err != nil {
		t.Fatal(err)
	}
	net, err = svc.ActivateNetwork(ctx, admin, net.ID)
	if err != nil {
		t.Fatal(err)
	}
	alice := reg("cli-alice@example.org")
	tokA, _, err := svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	aliceM, err := svc.RedeemInvitation(ctx, alice, tokA, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bob := reg("cli-bob@example.org")
	tokB, _, err := svc.CreateInvitation(ctx, admin, net.ID, service.InviteInput{})
	if err != nil {
		t.Fatal(err)
	}
	bobM, err := svc.RedeemInvitation(ctx, bob, tokB, "Bob")
	if err != nil {
		t.Fatal(err)
	}
	prop, err := svc.ProposeTransaction(ctx, alice, net.ID, service.ProposeInput{
		CounterpartyID: bobM.ID, Direction: service.ProposerPays, Amount: 1200, IdempotencyKey: "cli-k1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AcceptTransaction(ctx, bob, net.ID, service.TxRef{TxID: prop.ID, IdempotencyKey: "cli-k2"}); err != nil {
		t.Fatal(err)
	}

	// Produce real ExportFull ZIP and directory packages.
	exportZipPath := filepath.Join(dir, "full-export.zip")
	zf, err := os.Create(exportZipPath)
	if err != nil {
		t.Fatal(err)
	}
	zs := service.NewZipSink(zf)
	man, err := svc.Export(ctx, admin, net.ID, service.ExportFull, service.FormatJSON, zs)
	if err != nil {
		t.Fatal(err)
	}
	if err := zs.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	exportDirPath := filepath.Join(dir, "full-export-dir")
	if err := os.MkdirAll(exportDirPath, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Export(ctx, admin, net.ID, service.ExportFull, service.FormatJSON, service.DirSink{Dir: exportDirPath}); err != nil {
		t.Fatal(err)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Load read-only snapshot to build matching external anchor and quorum checkpoints.
	snapData, err := verifyevidence.LoadSQLiteSnapshot(dbPath, net.ID)
	if err != nil {
		t.Fatalf("LoadSQLiteSnapshot: %v", err)
	}
	// Earlier audit event covered by exportZipPath (before second export's audit event).
	earlierEv := snapData.Snapshot.AuditEvents[len(snapData.Snapshot.AuditEvents)-2]
	var platSeq int64
	var platHash string
	for _, ev := range snapData.AllAuditEvents {
		if ev.NetworkID == "" && ev.Seq > platSeq {
			platSeq = ev.Seq
			platHash = ev.Hash
		}
	}

	// Anchor v2 + key file.
	hmacMaterial := []byte("synthetic-cli-subcommand-hmac-material")
	anchor := verifyevidence.AuditAnchorV2{
		Version:   2,
		CreatedAt: "2026-03-01T13:00:00Z",
		DBID:      snapData.DBID,
		Networks:  []verifyevidence.AnchorNetwork{{NetworkID: net.ID, Slug: net.Slug, Seq: earlierEv.Seq, Hash: earlierEv.Hash}},
		Platform:  &verifyevidence.AnchorCheckpoint{Seq: platSeq, Hash: platHash},
	}
	mac, err := verifyevidence.ComputeAnchorMAC(anchor, hmacMaterial)
	if err != nil {
		t.Fatal(err)
	}
	anchor.MAC = mac
	anchorPath := writeTempJSON(t, dir, "cli-anchor.json", anchor)
	anchorKeyPath := filepath.Join(dir, "cli-anchor.key")
	if err := os.WriteFile(anchorKeyPath, append(hmacMaterial, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2-of-2 Ed25519 quorum checkpoint + keys file.
	s1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(cliTestSeed(0x91), "cli-w1")
	defer s1.Close()
	s2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(cliTestSeed(0x92), "cli-w2")
	defer s2.Close()
	quorumKeysPath := writeTempJSON(t, dir, "cli-quorum-keys.json", map[string]any{
		"threshold": 2,
		"signers": map[string]string{
			s1.SignerID(): s1.PublicKey().Hex(),
			s2.SignerID(): s2.PublicKey().Hex(),
		},
	})
	cpPayload := statecommit.CheckpointPayload{
		NetworkID:   net.ID,
		AuditSeq:    earlierEv.Seq,
		AuditHash:   earlierEv.Hash,
		LedgerSeq:   man.LedgerSeq,
		BackupSeq:   1,
		CreatedAtMs: 1772370000000,
	}
	sig1, _ := s1.SignCheckpoint(cpPayload)
	sig2, _ := s2.SignCheckpoint(cpPayload)
	cpObs := verifyevidence.CheckpointObservation{
		Source: "cli-quorum",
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
	cpPath := writeTempJSON(t, dir, "cli-cp.json", cpObs)

	var out, errOut bytes.Buffer

	// 1. export-zip on .zip archive (self-consistent).
	if code := run([]string{"export-zip", "-path", exportZipPath}, &out, &errOut); code != exitOK {
		t.Fatalf("export-zip ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res := decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Fatalf("unexpected export-zip result: %+v", res)
	}

	// 2. export-zip on extracted directory + keyed anchor -> GuaranteeHMACAnchored.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"export-zip", "-path", exportDirPath,
		"-anchor", anchorPath, "-anchor-key-file", anchorKeyPath,
	}, &out, &errOut); code != exitOK {
		t.Fatalf("export-zip dir + anchor: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res = decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("unexpected export-zip anchor result: %+v", res)
	}

	// 3. export-zip + 2-of-2 quorum checkpoint -> GuaranteeQuorumAttested.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"export-zip", "-path", exportZipPath,
		"-checkpoint", cpPath, "-checkpoint-keys", quorumKeysPath,
	}, &out, &errOut); code != exitOK {
		t.Fatalf("export-zip quorum: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res = decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("unexpected export-zip quorum result: %+v", res)
	}

	// 4. sqlite-copy with -check-admin and -emit-commitment -> exit 0, schema-valid stdout, commitment on stderr.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"sqlite-copy", "-db", dbPath, "-network", net.ID,
		"-check-admin", "-emit-commitment",
		"-checkpoint", cpPath, "-checkpoint-keys", quorumKeysPath,
	}, &out, &errOut); code != exitOK {
		t.Fatalf("sqlite-copy ok: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res = decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeQuorumAttested {
		t.Fatalf("unexpected sqlite-copy quorum result: %+v", res)
	}
	var emittedCommitment statecommit.StateCommitment
	if err := json.Unmarshal(errOut.Bytes(), &emittedCommitment); err != nil {
		t.Fatalf("stderr did not contain valid StateCommitment JSON: %v\nstderr:\n%s", err, errOut.String())
	}
	if len(emittedCommitment.CommitmentHash) != 64 || emittedCommitment.NetworkID != net.ID {
		t.Fatalf("unexpected emitted commitment: %+v", emittedCommitment)
	}

	// 5. sqlite-copy with keyed anchor -> GuaranteeHMACAnchored.
	out.Reset()
	errOut.Reset()
	if code := run([]string{
		"sqlite-copy", "-db", dbPath, "-network", net.ID,
		"-anchor", anchorPath, "-anchor-key-file", anchorKeyPath,
	}, &out, &errOut); code != exitOK {
		t.Fatalf("sqlite-copy anchor: code=%d stderr=%s stdout=%s", code, errOut.String(), out.String())
	}
	res = decodeResult(t, out.Bytes())
	if !res.OK || res.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("unexpected sqlite-copy anchor result: %+v", res)
	}

	// 6. Tampered SQLite copy -> exit 3 with schema-valid E_BALANCE_MISMATCH.
	tamperedDB := filepath.Join(dir, "tampered.db")
	rawDB, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tamperedDB, rawDB, 0o600); err != nil {
		t.Fatal(err)
	}
	rawSQL, err := sql.Open("sqlite", tamperedDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawSQL.Exec(`UPDATE accounts SET balance = balance + 50 WHERE id = ?`, aliceM.AccountID); err != nil {
		_ = rawSQL.Close()
		t.Fatal(err)
	}
	_ = rawSQL.Close()

	out.Reset()
	errOut.Reset()
	if code := run([]string{"sqlite-copy", "-db", tamperedDB, "-network", net.ID}, &out, &errOut); code != exitVerifyFailed {
		t.Fatalf("sqlite-copy tampered: code=%d want %d stderr=%s", code, exitVerifyFailed, errOut.String())
	}
	res = decodeResult(t, out.Bytes())
	if res.OK || res.FailureSummary[verifyevidence.ErrBalanceMismatch] == 0 {
		t.Fatalf("expected E_BALANCE_MISMATCH on tampered sqlite copy, got %+v", res)
	}

	// 7. Symlink and usage errors -> exit 2.
	symZip := filepath.Join(dir, "sym-export.zip")
	if err := os.Symlink(exportZipPath, symZip); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"export-zip", "-path", symZip}, &out, &errOut); code != exitUsage {
		t.Fatalf("export-zip symlink: code=%d want %d", code, exitUsage)
	}

	symDB := filepath.Join(dir, "sym.db")
	if err := os.Symlink(dbPath, symDB); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"sqlite-copy", "-db", symDB, "-network", net.ID}, &out, &errOut); code != exitUsage {
		t.Fatalf("sqlite-copy symlink: code=%d want %d", code, exitUsage)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"sqlite-copy", "-db", dbPath}, &out, &errOut); code != exitUsage {
		t.Fatalf("sqlite-copy missing -network: code=%d want %d", code, exitUsage)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"export-zip", "-path", exportZipPath, "-anchor-key-file", anchorKeyPath}, &out, &errOut); code != exitUsage {
		t.Fatalf("export-zip key without anchor: code=%d want %d", code, exitUsage)
	}
}
