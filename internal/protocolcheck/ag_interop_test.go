package protocolcheck

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/sdkbridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

type rustArtifacts struct {
	once       sync.Once
	verifyBin  string
	wasmPath   string
	cargoErr   error
	wasmErr    error
	nodePath   string
	targetRoot string
}

var agRust rustArtifacts

func rustCargoTargetDir() string {
	if dir := os.Getenv("CARGO_TARGET_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), "circula-ag-cargo-target")
}

func requireRustVerify(t *testing.T) string {
	t.Helper()
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("cargo not available")
	}
	agRust.once.Do(func() {
		agRust.targetRoot = rustCargoTargetDir()
		manifest := filepath.Join("..", "..", "sdk", "rust", "Cargo.toml")
		cmd := exec.Command(cargo, "build", "--locked", "--quiet", "-p", "circula-verify", "--manifest-path", manifest)
		cmd.Env = append(os.Environ(), "CARGO_TARGET_DIR="+agRust.targetRoot)
		if out, err := cmd.CombinedOutput(); err != nil {
			agRust.cargoErr = errors.New("build circula-verify: " + err.Error() + ": " + string(out))
			return
		}
		agRust.verifyBin = filepath.Join(agRust.targetRoot, "debug", "circula-verify")

		node, nodeErr := exec.LookPath("node")
		if nodeErr != nil {
			agRust.wasmErr = nodeErr
			return
		}
		agRust.nodePath = node
		wasmCmd := exec.Command(cargo, "build", "--locked", "--quiet", "--release", "--target", "wasm32-unknown-unknown", "-p", "circula-wasm", "--manifest-path", manifest)
		wasmCmd.Env = append(os.Environ(), "CARGO_TARGET_DIR="+agRust.targetRoot)
		if out, err := wasmCmd.CombinedOutput(); err != nil {
			agRust.wasmErr = errors.New("build circula-wasm: " + err.Error() + ": " + string(out))
			return
		}
		agRust.wasmPath = filepath.Join(agRust.targetRoot, "wasm32-unknown-unknown", "release", "circula_wasm.wasm")
	})
	if agRust.cargoErr != nil {
		t.Fatalf("rust verify build failed: %v", agRust.cargoErr)
	}
	return agRust.verifyBin
}

func requireRustWasm(t *testing.T) (string, string) {
	t.Helper()
	_ = requireRustVerify(t)
	if agRust.nodePath == "" {
		t.Skip("node not available")
	}
	if agRust.wasmErr != nil {
		t.Skipf("circula-wasm unavailable: %v", agRust.wasmErr)
	}
	return agRust.nodePath, agRust.wasmPath
}

type wasmEvalResponse struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field"`
		Detail  string `json:"detail"`
	} `json:"error"`
}

func evalWasmBatch(t *testing.T, nodePath, wasmPath string, requests []any) []wasmEvalResponse {
	t.Helper()
	reqBytes, err := json.Marshal(requests)
	if err != nil {
		t.Fatalf("marshal wasm batch: %v", err)
	}
	const jsRunner = `
import fs from "node:fs";
const wasmPath = process.argv[1];
const input = JSON.parse(fs.readFileSync(0, "utf8"));
const wasmBytes = fs.readFileSync(wasmPath);
const { instance } = await WebAssembly.instantiate(wasmBytes, {});
const { memory, circula_alloc, circula_dealloc, circula_eval_json, circula_last_len } = instance.exports;
const enc = new TextEncoder();
const dec = new TextDecoder();
const out = input.map((req) => {
  const bytes = enc.encode(JSON.stringify(req));
  const ptr = circula_alloc(bytes.length);
  new Uint8Array(memory.buffer, ptr, bytes.length).set(bytes);
  const outPtr = circula_eval_json(ptr, bytes.length);
  circula_dealloc(ptr, bytes.length);
  const outLen = circula_last_len();
  const copy = new Uint8Array(memory.buffer, outPtr, outLen).slice();
  circula_dealloc(outPtr, outLen);
  return JSON.parse(dec.decode(copy));
});
process.stdout.write(JSON.stringify(out));
`
	cmd := exec.Command(nodePath, "--input-type=module", "-e", jsRunner, wasmPath)
	cmd.Stdin = bytes.NewReader(reqBytes)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node wasm runner failed: %v\nstderr:\n%s", err, stderr.String())
	}
	var resps []wasmEvalResponse
	if err := json.Unmarshal(stdout.Bytes(), &resps); err != nil {
		t.Fatalf("unmarshal wasm batch output: %v\nraw:\n%s", err, stdout.String())
	}
	if len(resps) != len(requests) {
		t.Fatalf("wasm batch len = %d, want %d", len(resps), len(requests))
	}
	return resps
}

type rustVerifyReport struct {
	OK       bool            `json:"ok"`
	Kind     string          `json:"kind"`
	Details  json.RawMessage `json:"details"`
	Findings []string        `json:"findings"`
}

func runCirculaVerify(t *testing.T, bin string, args ...string) (int, rustVerifyReport, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("exec circula-verify %v: %v", args, err)
		}
	}
	var rep rustVerifyReport
	if stdout.Len() > 0 {
		if jerr := json.Unmarshal(stdout.Bytes(), &rep); jerr != nil {
			t.Fatalf("decode circula-verify output %q: %v (stderr=%s)", stdout.String(), jerr, stderr.String())
		}
	}
	return code, rep, stderr.String()
}

func writePrivateFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func TestAGWireMinorUnitParity(t *testing.T) {
	var doc struct {
		Cases []struct {
			ID          string `json:"id"`
			JSON        string `json:"json"`
			Signed      bool   `json:"signed"`
			NonNegative bool   `json:"nonnegative"`
			Positive    bool   `json:"positive"`
		} `json:"cases"`
	}
	loadProtocolJSON(t, "minor-unit-vectors.json", &doc)
	if len(doc.Cases) == 0 {
		t.Fatal("minor-unit-vectors.json empty")
	}

	nodePath, wasmPath := requireRustWasm(t)
	var wasmReqs []any
	var wasmExpectOK []bool
	var wasmIDs []string
	var wasmWantFormatted []string

	for _, tc := range doc.Cases {
		for _, p := range []struct {
			profile sdkbridge.MinorProfile
			want    bool
		}{
			{sdkbridge.ProfileSigned, tc.Signed},
			{sdkbridge.ProfileNonNegative, tc.NonNegative},
			{sdkbridge.ProfilePositive, tc.Positive},
		} {
			got, err := sdkbridge.ParseCanonicalMinorJSON([]byte(tc.JSON), p.profile)
			if p.want && err != nil {
				t.Errorf("%s/%s unexpected Go error: %v", tc.ID, p.profile, err)
			}
			if !p.want && err == nil {
				t.Errorf("%s/%s Go accepted %s -> %d", tc.ID, p.profile, tc.JSON, got)
			}
		}

		// Mirror every case into circula-wasm format_amount using raw JSON literal.
		wasmReqs = append(wasmReqs, map[string]any{
			"op":       "format_amount",
			"amount":   json.RawMessage(tc.JSON),
			"decimals": 2,
		})
		wasmExpectOK = append(wasmExpectOK, tc.Signed)
		wasmIDs = append(wasmIDs, tc.ID)
		if tc.Signed {
			v, _ := sdkbridge.ParseCanonicalMinorJSON([]byte(tc.JSON), sdkbridge.ProfileSigned)
			wasmWantFormatted = append(wasmWantFormatted, domain.FormatAmount(v, 2))
		} else {
			wasmWantFormatted = append(wasmWantFormatted, "")
		}
	}

	// Note: circula-wasm intentionally accepts JSON numbers (case "number") on
	// de_money_i64 while rejecting non-canonical strings and non-numeric types.
	resps := evalWasmBatch(t, nodePath, wasmPath, wasmReqs)
	for i, r := range resps {
		if wasmIDs[i] == "number" {
			continue
		}
		if r.OK != wasmExpectOK[i] {
			t.Errorf("wasm format_amount(%s) ok=%t, want %t (err=%+v)", wasmIDs[i], r.OK, wasmExpectOK[i], r.Error)
			continue
		}
		if r.OK {
			var out struct {
				Formatted string `json:"formatted"`
			}
			if err := json.Unmarshal(r.Result, &out); err != nil {
				t.Fatalf("decode wasm format_amount(%s): %v", wasmIDs[i], err)
			}
			if out.Formatted != wasmWantFormatted[i] {
				t.Errorf("wasm format_amount(%s) = %q, Go = %q", wasmIDs[i], out.Formatted, wasmWantFormatted[i])
			}
		}
	}
}

func TestAGCheckpointEd25519GoRustWasmParity(t *testing.T) {
	verifyBin := requireRustVerify(t)
	nodePath, wasmPath := requireRustWasm(t)
	dir := t.TempDir()

	op1, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x01), "operator-1")
	if err != nil {
		t.Fatal(err)
	}
	defer op1.Close()
	op2, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x02), "operator-2")
	if err != nil {
		t.Fatal(err)
	}
	defer op2.Close()
	op3, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x03), "operator-3")
	if err != nil {
		t.Fatal(err)
	}
	defer op3.Close()

	p1 := statecommit.CheckpointPayload{
		NetworkID:   "net-ag-interop",
		AuditSeq:    10,
		AuditHash:   strings.Repeat("a", 64),
		LedgerSeq:   4,
		BackupSeq:   1,
		CreatedAtMs: 1772366400000,
	}
	p2 := p1
	p2.AuditSeq = 12
	p2.AuditHash = strings.Repeat("b", 64)
	p2.LedgerSeq = 5
	p2.BackupSeq = 2

	s1, _ := op1.SignCheckpoint(p1)
	s2, _ := op1.SignCheckpoint(p2)
	s1Raw, err := sdkbridge.ExportSignedCheckpointJSON(s1)
	if err != nil {
		t.Fatal(err)
	}
	s2Raw, err := sdkbridge.ExportSignedCheckpointJSON(s2)
	if err != nil {
		t.Fatal(err)
	}
	s1Path := writePrivateFile(t, dir, "s1.json", s1Raw)
	s2Path := writePrivateFile(t, dir, "s2.json", s2Raw)

	// 1. Single-signer verify + monotonic progression s1 -> s2.
	code, rep, stderr := runCirculaVerify(t, verifyBin, "verify-checkpoint",
		"--file", s1Path, "--pubkey", "operator-1="+op1.PublicKey().Hex())
	if code != 0 || !rep.OK {
		t.Fatalf("rust verify-checkpoint single failed (exit %d): %+v stderr=%s", code, rep, stderr)
	}
	code, rep, stderr = runCirculaVerify(t, verifyBin, "verify-checkpoint",
		"--file", s2Path, "--prev", s1Path, "--pubkey", "operator-1="+op1.PublicKey().Hex())
	if code != 0 || !rep.OK {
		t.Fatalf("rust verify-checkpoint progression s1->s2 failed (exit %d): %+v stderr=%s", code, rep, stderr)
	}

	// 2. Rollback rejection s2 -> s1.
	code, rep, _ = runCirculaVerify(t, verifyBin, "verify-checkpoint",
		"--file", s1Path, "--prev", s2Path, "--pubkey", "operator-1="+op1.PublicKey().Hex())
	if code != 1 || rep.OK {
		t.Fatalf("rust must reject rollback s2->s1, got exit=%d rep=%+v", code, rep)
	}

	// 3. Equivocation rejection (same audit_seq, different audit_hash).
	pEquiv := p1
	pEquiv.AuditHash = strings.Repeat("c", 64)
	pEquiv.BackupSeq = 2
	sEquiv, _ := op1.SignCheckpoint(pEquiv)
	sEquivRaw, _ := sdkbridge.ExportSignedCheckpointJSON(sEquiv)
	sEquivPath := writePrivateFile(t, dir, "s_equiv.json", sEquivRaw)
	code, rep, _ = runCirculaVerify(t, verifyBin, "verify-checkpoint",
		"--file", sEquivPath, "--prev", s1Path, "--pubkey", "operator-1="+op1.PublicKey().Hex())
	if code != 1 || rep.OK {
		t.Fatalf("rust must reject equivocation, got exit=%d rep=%+v", code, rep)
	}

	// 4. 2-of-3 quorum verify + progression + duplicate signer rejection.
	q1 := statecommit.NewQuorumCheckpoint(p1)
	s1Op3, _ := op3.SignCheckpoint(p1)
	_ = q1.PushSigned(s1)
	_ = q1.PushSigned(s1Op3)
	q2 := statecommit.NewQuorumCheckpoint(p2)
	s2Op2, _ := op2.SignCheckpoint(p2)
	s2Op3, _ := op3.SignCheckpoint(p2)
	_ = q2.PushSigned(s2Op2)
	_ = q2.PushSigned(s2Op3)

	q1Raw, err := sdkbridge.ExportQuorumCheckpointJSON(q1)
	if err != nil {
		t.Fatal(err)
	}
	q2Raw, err := sdkbridge.ExportQuorumCheckpointJSON(q2)
	if err != nil {
		t.Fatal(err)
	}
	q1Path := writePrivateFile(t, dir, "q1.json", q1Raw)
	q2Path := writePrivateFile(t, dir, "q2.json", q2Raw)

	qArgs := []string{
		"verify-checkpoint",
		"--file", q2Path,
		"--prev", q1Path,
		"--threshold", "2",
		"--pubkey", "operator-1=" + op1.PublicKey().Hex(),
		"--pubkey", "operator-2=" + op2.PublicKey().Hex(),
		"--pubkey", "operator-3=" + op3.PublicKey().Hex(),
	}
	code, rep, stderr = runCirculaVerify(t, verifyBin, qArgs...)
	if code != 0 || !rep.OK {
		t.Fatalf("rust verify-checkpoint 2-of-3 quorum failed (exit %d): %+v stderr=%s", code, rep, stderr)
	}

	// Duplicate signer must fail in Rust.
	qDup := statecommit.NewQuorumCheckpoint(p1)
	_ = qDup.PushSigned(s1)
	_ = qDup.PushSigned(s1)
	qDupRaw, _ := json.Marshal(sdkbridge.ExportQuorumCheckpoint(qDup))
	qDupPath := writePrivateFile(t, dir, "q_dup.json", qDupRaw)
	code, rep, _ = runCirculaVerify(t, verifyBin, "verify-checkpoint",
		"--file", qDupPath, "--threshold", "2",
		"--pubkey", "operator-1="+op1.PublicKey().Hex(),
		"--pubkey", "operator-2="+op2.PublicKey().Hex(),
		"--pubkey", "operator-3="+op3.PublicKey().Hex(),
	)
	if code != 1 || rep.OK {
		t.Fatalf("rust must reject duplicate signer quorum, got exit=%d rep=%+v", code, rep)
	}

	// 5. Malleable non-canonical S+L signature rejected in BOTH Go and Rust/WASM.
	ed25519L := [32]byte{
		0xed, 0xd3, 0xf5, 0x5c, 0x1a, 0x63, 0x12, 0x58,
		0xd6, 0x9c, 0xf7, 0xa2, 0xde, 0xf9, 0xde, 0x14,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
	}
	s88 := statecommit.NewEd25519CheckpointSignerFromSeed(paritySeed(0x88))
	defer s88.Close()
	signed88, _ := s88.SignCheckpoint(p1)
	rawSig, _ := hex.DecodeString(signed88.SignatureHex)
	var carry uint16
	for i := 0; i < 32; i++ {
		sum := uint16(rawSig[32+i]) + uint16(ed25519L[i]) + carry
		rawSig[32+i] = byte(sum & 0xff)
		carry = sum >> 8
	}
	malleable := signed88
	malleable.SignatureHex = hex.EncodeToString(rawSig)
	if err := s88.Verifier().VerifyCheckpoint(malleable); !errors.Is(err, statecommit.ErrInvalidSignature) {
		t.Fatalf("Go must reject malleable signature, got %v", err)
	}
	tampered := s1
	tampered.Payload.AuditSeq++

	// Validate via circula-wasm in Node.js.
	reqValid, err := sdkbridge.MarshalCheckpointEvalRequest(op1.PublicKey().Hex(), "operator-1", s1)
	if err != nil {
		t.Fatal(err)
	}
	reqTampered, _ := sdkbridge.MarshalCheckpointEvalRequest(op1.PublicKey().Hex(), "operator-1", tampered)
	reqMalleable, _ := sdkbridge.MarshalCheckpointEvalRequest(s88.PublicKey().Hex(), s88.SignerID(), malleable)
	var r1, r2, r3 any
	_ = json.Unmarshal(reqValid, &r1)
	_ = json.Unmarshal(reqTampered, &r2)
	_ = json.Unmarshal(reqMalleable, &r3)
	resps := evalWasmBatch(t, nodePath, wasmPath, []any{r1, r2, r3})
	if !resps[0].OK {
		t.Fatalf("wasm rejected valid Go-signed checkpoint: %+v", resps[0].Error)
	}
	if resps[1].OK {
		t.Fatalf("wasm accepted tampered checkpoint")
	}
	if resps[2].OK {
		t.Fatalf("wasm accepted malleable S+L checkpoint")
	}
}

func TestAGLiveServiceAuditChainAndAnchorV2GoRustWasmParity(t *testing.T) {
	verifyBin := requireRustVerify(t)
	nodePath, wasmPath := requireRustWasm(t)
	dir := t.TempDir()

	env := tu.NewEnv(t)
	admin := env.Person("admin@example.org")
	net, _ := env.Network(admin, "interop-net", nil)
	alice, aliceM := env.Member(admin, net, "alice@example.org")
	bob, bobM := env.Member(admin, net, "bob@example.org")
	env.Trade(net.ID, alice, bob, aliceM, bobM, 2500)
	env.Trade(net.ID, bob, alice, bobM, aliceM, 900)

	netEvents, netHeadSeq, netHeadHash, err := sdkbridge.ExportSQLiteAuditChain(env.Ctx, env.Store.DB(), net.ID)
	if err != nil {
		t.Fatalf("ExportSQLiteAuditChain(net): %v", err)
	}
	platEvents, _, _, err := sdkbridge.ExportSQLiteAuditChain(env.Ctx, env.Store.DB(), "")
	if err != nil {
		t.Fatalf("ExportSQLiteAuditChain(platform): %v", err)
	}
	if len(netEvents) == 0 {
		t.Fatal("expected live network audit events")
	}

	// Verify with Go integrity package.
	domainEvents := make([]*domain.AuditEvent, len(netEvents))
	netSnaps := make([]verifyevidence.AuditEventSnapshot, len(netEvents))
	for i, e := range netEvents {
		domainEvents[i] = &domain.AuditEvent{
			ID: e.ID, NetworkID: e.NetworkID, Seq: e.Seq,
			OccurredAt: time.UnixMilli(e.OccurredAtMs).UTC(),
			ActorType:  domain.ActorType(e.ActorType), ActorID: e.ActorID,
			Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID,
			RequestID: e.RequestID, IdemRef: e.IdemRef,
			SummaryBefore: e.SummaryBefore, SummaryAfter: e.SummaryAfter,
			Reason: e.Reason, SubjectIDs: append([]string(nil), e.SubjectIDs...),
			PrevHash: e.PrevHash, Hash: e.Hash,
		}
		netSnaps[i] = sdkbridge.AuditEventWireToSnapshot(e)
	}
	platSnaps := make([]verifyevidence.AuditEventSnapshot, len(platEvents))
	for i, e := range platEvents {
		platSnaps[i] = sdkbridge.AuditEventWireToSnapshot(e)
	}
	reader := &memAuditReader{netID: net.ID, events: domainEvents, hasHead: true, headSeq: netHeadSeq, headHash: netHeadHash}
	goAuditRep, err := integrity.CheckAudit(reader, net.ID, integrity.Options{})
	if err != nil || len(goAuditRep.Findings) > 0 {
		t.Fatalf("Go integrity.CheckAudit failed: err=%v findings=%v", err, goAuditRep.Findings)
	}

	// Export audit chain JSON and verify with Rust circula-verify.
	chainJSON, err := sdkbridge.ExportAuditChainJSON(netEvents)
	if err != nil {
		t.Fatal(err)
	}
	chainPath := writePrivateFile(t, dir, "chain.json", chainJSON)
	code, rep, stderr := runCirculaVerify(t, verifyBin, "verify-audit-chain",
		"--file", chainPath, "--head-seq", strconv.FormatInt(netHeadSeq, 10), "--head-hash", netHeadHash)
	if code != 0 || !rep.OK {
		t.Fatalf("rust verify-audit-chain failed (exit %d): %+v stderr=%s", code, rep, stderr)
	}

	// Tamper one event's reason and confirm rejection.
	badEvents := append([]sdkbridge.AuditEventWire(nil), netEvents...)
	badEvents[len(badEvents)-1].Reason += " tampered"
	badChainJSON, _ := sdkbridge.ExportAuditChainJSON(badEvents)
	badChainPath := writePrivateFile(t, dir, "chain_bad.json", badChainJSON)
	code, rep, _ = runCirculaVerify(t, verifyBin, "verify-audit-chain",
		"--file", badChainPath, "--head-seq", strconv.FormatInt(netHeadSeq, 10), "--head-hash", netHeadHash)
	if code != 1 || rep.OK {
		t.Fatalf("rust must reject tampered audit chain, got exit=%d rep=%+v", code, rep)
	}

	// Audit anchor v2: keyed + unkeyed + missing-MAC-with-key + tampered.
	hmacKey := []byte("ag-interop-anchor-hmac-test-key!")
	hmacKeyHex := hex.EncodeToString(hmacKey)
	keyPath := writePrivateFile(t, dir, "anchor.key", hmacKey)

	signedAnchor, err := sdkbridge.BuildAuditAnchorFromEvents("2026-03-01T12:00:00Z", net.ID, net.Slug, netSnaps, platSnaps, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	signedAnchorJSON, _ := sdkbridge.ExportAuditAnchorV2JSON(signedAnchor)
	signedAnchorPath := writePrivateFile(t, dir, "anchor_signed.json", signedAnchorJSON)

	unkeyedAnchor, err := sdkbridge.BuildAuditAnchorFromEvents("2026-03-01T12:00:00Z", net.ID, net.Slug, netSnaps, platSnaps, nil)
	if err != nil {
		t.Fatal(err)
	}
	unkeyedAnchorJSON, _ := sdkbridge.ExportAuditAnchorV2JSON(unkeyedAnchor)
	unkeyedAnchorPath := writePrivateFile(t, dir, "anchor_unkeyed.json", unkeyedAnchorJSON)

	// Go verifyevidence.
	goAnchorOK := verifyevidence.VerifyAuditAnchorV2(signedAnchorJSON, hmacKey, signedAnchor.DBID, append(netSnaps, platSnaps...))
	if !goAnchorOK.OK || goAnchorOK.GuaranteeLevel != verifyevidence.GuaranteeHMACAnchored {
		t.Fatalf("Go VerifyAuditAnchorV2(signed) failed: %+v", goAnchorOK)
	}
	goAnchorMissingMAC := verifyevidence.VerifyAuditAnchorV2(unkeyedAnchorJSON, hmacKey, unkeyedAnchor.DBID, append(netSnaps, platSnaps...))
	if goAnchorMissingMAC.OK || goAnchorMissingMAC.FailureSummary[verifyevidence.ErrAnchorMACInvalid] == 0 {
		t.Fatalf("Go VerifyAuditAnchorV2(key+no mac) must fail with E_ANCHOR_MAC_INVALID, got %+v", goAnchorMissingMAC)
	}

	// Rust circula-verify.
	code, rep, stderr = runCirculaVerify(t, verifyBin, "verify-anchor", "--file", signedAnchorPath, "--key-file", keyPath)
	if code != 0 || !rep.OK {
		t.Fatalf("rust verify-anchor signed failed (exit %d): %+v stderr=%s", code, rep, stderr)
	}
	code, rep, _ = runCirculaVerify(t, verifyBin, "verify-anchor", "--file", unkeyedAnchorPath, "--key-file", keyPath)
	if code != 1 || rep.OK {
		t.Fatalf("rust verify-anchor must fail when key supplied without MAC, got exit=%d rep=%+v", code, rep)
	}

	// Backup manifest v2 parity with circula-verify.
	manifestKey := []byte("ag-interop-manifest-v2-key-01234")
	manifestKeyPath := writePrivateFile(t, dir, "manifest.key", manifestKey)
	signedManifest, err := sdkbridge.SignBackupManifestV2(sdkbridge.BackupManifestWire{
		Format:         1,
		CreatedAt:      "2026-03-01T12:00:00Z",
		Reason:         "interop",
		AppVersion:     "v1.0",
		SchemaVersion:  23,
		File:           "backup-renamed.db",
		Bytes:          256,
		SHA256:         strings.Repeat("a", 64),
		IntegrityCheck: "ok",
		LedgerSummary: sdkbridge.LedgerSummaryWire{
			Status: "ok", Networks: 1, FailingNetworks: 0, PlatformAudit: "ok",
		},
		Encrypted:       true,
		Cipher:          "aes-256-gcm-chunked-v1",
		PlaintextBytes:  200,
		PlaintextSHA256: strings.Repeat("b", 64),
	}, manifestKey)
	if err != nil {
		t.Fatal(err)
	}
	manifestJSON, _ := sdkbridge.ExportBackupManifestJSON(signedManifest)
	manifestPath := writePrivateFile(t, dir, "manifest.json", manifestJSON)
	code, rep, stderr = runCirculaVerify(t, verifyBin, "verify-manifest", "--file", manifestPath, "--key-file", manifestKeyPath)
	if code != 0 || !rep.OK {
		t.Fatalf("rust verify-manifest failed (exit %d): %+v stderr=%s", code, rep, stderr)
	}

	// CIRCBK1 header parity + WASM audit/anchor/manifest batch check.
	var salt [16]byte
	var nonce [8]byte
	for i := range salt {
		salt[i] = byte(i + 1)
	}
	for i := range nonce {
		nonce[i] = byte(i + 0x20)
	}
	hdrHex, err := sdkbridge.CIRCBK1HeaderHex(sdkbridge.CIRCBK1KDFHKDF, 65536, salt, nonce)
	if err != nil {
		t.Fatal(err)
	}
	chainEvalBytes, _ := sdkbridge.ExportAuditChainEvalJSON(netEvents, netHeadSeq, netHeadHash, true)
	badChainEvalBytes, _ := sdkbridge.ExportAuditChainEvalJSON(badEvents, netHeadSeq, netHeadHash, true)
	var chainEvalReq, badChainEvalReq any
	_ = json.Unmarshal(chainEvalBytes, &chainEvalReq)
	_ = json.Unmarshal(badChainEvalBytes, &badChainEvalReq)

	wasmResps := evalWasmBatch(t, nodePath, wasmPath, []any{
		chainEvalReq,
		badChainEvalReq,
		map[string]any{"op": "verify_anchor_v2", "anchor": string(signedAnchorJSON), "key_hex": hmacKeyHex},
		map[string]any{"op": "verify_anchor_v2", "anchor": string(unkeyedAnchorJSON), "key_hex": hmacKeyHex},
		map[string]any{"op": "verify_anchor_v2", "anchor": string(unkeyedAnchorJSON)},
		map[string]any{"op": "verify_manifest_v2", "manifest": json.RawMessage(manifestJSON), "key_hex": hex.EncodeToString(manifestKey)},
		map[string]any{"op": "inspect_circbk1_header", "header_hex": hdrHex},
	})

	var chainOut struct {
		Valid bool `json:"valid"`
	}
	_ = json.Unmarshal(wasmResps[0].Result, &chainOut)
	if !wasmResps[0].OK || !chainOut.Valid {
		t.Fatalf("wasm verify_audit_chain(valid) failed: %+v %s", wasmResps[0], wasmResps[0].Result)
	}
	_ = json.Unmarshal(wasmResps[1].Result, &chainOut)
	if wasmResps[1].OK && chainOut.Valid {
		t.Fatalf("wasm verify_audit_chain(tampered) reported valid")
	}

	var aOut struct {
		AuthStatus string `json:"auth_status"`
	}
	_ = json.Unmarshal(wasmResps[2].Result, &aOut)
	if !wasmResps[2].OK || aOut.AuthStatus != "Verified" {
		t.Fatalf("wasm verify_anchor_v2(signed) unexpected: %+v %s", wasmResps[2], wasmResps[2].Result)
	}
	_ = json.Unmarshal(wasmResps[3].Result, &aOut)
	if !wasmResps[3].OK || aOut.AuthStatus != "MissingMac" {
		t.Fatalf("wasm verify_anchor_v2(key+no mac) unexpected: %+v %s", wasmResps[3], wasmResps[3].Result)
	}
	_ = json.Unmarshal(wasmResps[4].Result, &aOut)
	if !wasmResps[4].OK || aOut.AuthStatus != "Unauthenticated" {
		t.Fatalf("wasm verify_anchor_v2(unkeyed) unexpected: %+v %s", wasmResps[4], wasmResps[4].Result)
	}
	if !wasmResps[5].OK {
		t.Fatalf("wasm verify_manifest_v2 failed: %+v", wasmResps[5])
	}
	if !wasmResps[6].OK {
		t.Fatalf("wasm inspect_circbk1_header failed: %+v", wasmResps[6])
	}
}

func TestAGEconParityGoVectorsWasm(t *testing.T) {
	nodePath, wasmPath := requireRustWasm(t)

	var reqs []any
	type expectation func(t *testing.T, resp wasmEvalResponse)
	var checks []expectation

	// 1. Controller vectors.
	var ctrlDoc controllerVectorsDoc
	loadProtocolJSON(t, "controller-vectors.json", &ctrlDoc)
	ctrlPol := toEconPolicy(t, ctrlDoc.Policy)
	ctrlPrior := toEconState(t, ctrlDoc.Prior)
	for _, vec := range ctrlDoc.Vectors {
		goCand, err := econ.Step(ctrlPol, ctrlPrior, vec.Snapshot)
		if err != nil {
			t.Fatalf("Go econ.Step(%s): %v", vec.ID, err)
		}
		if goCand.InputHash != vec.Expected.InputHash {
			t.Fatalf("Go controller(%s) hash mismatch", vec.ID)
		}
		reqs = append(reqs, map[string]any{
			"op":       "controller_step",
			"policy":   ctrlDoc.Policy,
			"prior":    ctrlDoc.Prior,
			"snapshot": vec.Snapshot,
		})
		id := vec.ID
		checks = append(checks, func(t *testing.T, resp wasmEvalResponse) {
			if !resp.OK {
				t.Fatalf("wasm controller_step(%s) failed: %+v", id, resp.Error)
			}
			var out struct {
				InputHash string `json:"input_hash"`
				Decisions []struct {
					ID       string `json:"id"`
					NextBP   int64  `json:"next_bp"`
					DeltaBP  int64  `json:"delta_bp"`
					Reason   string `json:"reason"`
					SmoothBP int64  `json:"smoothed_error_bp"`
				} `json:"decisions"`
			}
			if err := json.Unmarshal(resp.Result, &out); err != nil {
				t.Fatalf("decode controller_step(%s): %v", id, err)
			}
			if out.InputHash != goCand.InputHash {
				t.Errorf("controller(%s) input_hash wasm=%s go=%s", id, out.InputHash, goCand.InputHash)
			}
			if len(out.Decisions) != len(goCand.Changes) {
				t.Fatalf("controller(%s) decisions len wasm=%d go=%d", id, len(out.Decisions), len(goCand.Changes))
			}
			for i, d := range out.Decisions {
				gc := goCand.Changes[i]
				if d.ID != gc.ID || d.NextBP != gc.NextBP || d.DeltaBP != gc.DeltaBP || d.Reason != string(gc.Reason) {
					t.Errorf("controller(%s)[%d] mismatch wasm=%+v go=%+v", id, i, d, gc)
				}
			}
		})
	}

	// 2. Reward vectors.
	var rewardDoc rewardVectorsDoc
	loadProtocolJSON(t, "reward-vectors.json", &rewardDoc)
	for _, vec := range rewardDoc.Vectors {
		in := econ.RewardInput{
			Base:              parseInt64Field(t, "base", vec.Input.Base),
			WeightBP:          vec.Input.WeightBP,
			PrivacyBP:         vec.Input.PrivacyBP,
			QualityBP:         vec.Input.QualityBP,
			MemberRemaining:   parseInt64Field(t, "member_remaining", vec.Input.MemberRemaining),
			CategoryRemaining: parseInt64Field(t, "category_remaining", vec.Input.CategoryRemaining),
			BudgetRemaining:   parseInt64Field(t, "budget_remaining", vec.Input.BudgetRemaining),
		}
		goRes, goErr := econ.ComputeReward(in)
		reqs = append(reqs, map[string]any{
			"op":                 "calculate_reward",
			"base":               vec.Input.Base,
			"weight_bp":          vec.Input.WeightBP,
			"privacy_bp":         vec.Input.PrivacyBP,
			"quality_bp":         vec.Input.QualityBP,
			"member_remaining":   vec.Input.MemberRemaining,
			"category_remaining": vec.Input.CategoryRemaining,
			"budget_remaining":   vec.Input.BudgetRemaining,
		})
		id := vec.ID
		wantErr := vec.Expected.Error
		checks = append(checks, func(t *testing.T, resp wasmEvalResponse) {
			if wantErr != "" {
				if goErr == nil || resp.OK {
					t.Errorf("reward(%s) expected err=%s goErr=%v wasmOK=%t", id, wantErr, goErr, resp.OK)
				}
				return
			}
			if goErr != nil || !resp.OK {
				t.Fatalf("reward(%s) unexpected error go=%v wasm=%+v", id, goErr, resp.Error)
			}
			var out struct {
				Amount   string `json:"amount"`
				Uncapped string `json:"uncapped"`
				Binding  string `json:"binding"`
				Denied   bool   `json:"denied"`
			}
			_ = json.Unmarshal(resp.Result, &out)
			if out.Amount != strconv.FormatInt(goRes.Amount, 10) ||
				out.Uncapped != strconv.FormatInt(goRes.Uncapped, 10) ||
				out.Binding != string(goRes.Binding) ||
				out.Denied != goRes.Denied() {
				t.Errorf("reward(%s) mismatch wasm=%+v go=%+v", id, out, goRes)
			}
		})
	}

	// 3. Activity vectors.
	var actDoc activityVectorsDoc
	loadProtocolJSON(t, "activity-vectors.json", &actDoc)
	for _, vec := range actDoc.Vectors {
		pol := econ.ActivityPolicy{
			Version:              vec.Input.Policy.Version,
			ListingWeight:        vec.Input.Policy.ListingWeight,
			TradeWeight:          vec.Input.Policy.TradeWeight,
			NewCounterpartyBonus: vec.Input.Policy.NewCounterpartyBonus,
			UniqueItemBonus:      vec.Input.Policy.UniqueItemBonus,
			RepeatDecayNum:       vec.Input.Policy.RepeatDecayNum,
			RepeatDecayDen:       vec.Input.Policy.RepeatDecayDen,
			MaxRepeatsCounted:    vec.Input.Policy.MaxRepeatsCounted,
			MaxListingsCounted:   vec.Input.Policy.MaxListingsCounted,
		}
		evs := make([]econ.ActivityEvent, len(vec.Input.Events))
		for i, ev := range vec.Input.Events {
			evs[i] = econ.ActivityEvent{
				Kind: econ.ActivityKind(ev.Kind), Member: ev.Member, Counterparty: ev.Counterparty, Item: ev.Item,
			}
		}
		goBD, goErr := econ.Score(pol, vec.Input.Member, evs)
		reqs = append(reqs, map[string]any{
			"op":     "score_activity",
			"policy": vec.Input.Policy,
			"member": vec.Input.Member,
			"events": vec.Input.Events,
		})
		id := vec.ID
		wantErr := vec.Expected.Error
		checks = append(checks, func(t *testing.T, resp wasmEvalResponse) {
			if wantErr != "" {
				if goErr == nil || resp.OK {
					t.Errorf("activity(%s) expected err=%s goErr=%v wasmOK=%t", id, wantErr, goErr, resp.OK)
				}
				return
			}
			if goErr != nil || !resp.OK {
				t.Fatalf("activity(%s) unexpected error go=%v wasm=%+v", id, goErr, resp.Error)
			}
			var out struct {
				Breakdown struct {
					PolicyVersion        string `json:"policy_version"`
					Listings             int64  `json:"listings"`
					CappedListings       int64  `json:"capped_listings"`
					ListingPoints        int64  `json:"listing_points"`
					Trades               int64  `json:"trades"`
					TradePoints          int64  `json:"trade_points"`
					RepeatTrades         int64  `json:"repeat_trades"`
					CappedTrades         int64  `json:"capped_trades"`
					DecayedPoints        int64  `json:"decayed_points"`
					UniqueCounterparties int64  `json:"unique_counterparties"`
					CounterpartyBonus    int64  `json:"counterparty_bonus"`
					UniqueItems          int64  `json:"unique_items"`
					ItemBonus            int64  `json:"item_bonus"`
					SelfTradesRejected   int64  `json:"self_trades_rejected"`
					IgnoredEvents        int64  `json:"ignored_events"`
					Total                int64  `json:"total"`
				} `json:"breakdown"`
			}
			_ = json.Unmarshal(resp.Result, &out)
			b := out.Breakdown
			if b.Total != goBD.Total || b.TradePoints != goBD.TradePoints || b.ListingPoints != goBD.ListingPoints ||
				b.UniqueCounterparties != goBD.UniqueCounterparties || b.UniqueItems != goBD.UniqueItems ||
				b.SelfTradesRejected != goBD.SelfTradesRejected || b.IgnoredEvents != goBD.IgnoredEvents ||
				b.DecayedPoints != goBD.DecayedPoints || b.PolicyVersion != goBD.PolicyVersion {
				t.Errorf("activity(%s) mismatch wasm=%+v go=%+v", id, b, goBD)
			}
		})
	}

	// 4. Mutual-credit vectors (capacity & bounded arithmetic parity via evaluate_capacity / add_bounded).
	var mcDoc struct {
		Scenarios []struct {
			ID                 string `json:"id"`
			DefaultCreditLimit string `json:"default_credit_limit"`
			Accounts           []struct {
				ID                   string  `json:"id"`
				IsSystem             bool    `json:"is_system"`
				Balance              string  `json:"balance"`
				LimitOverride        *string `json:"limit_override"`
				LimitOverrideUntilMs *int64  `json:"limit_override_until_ms"`
			} `json:"accounts"`
			Steps []struct {
				Op       string `json:"op"`
				NowMs    int64  `json:"now_ms"`
				Payer    string `json:"payer"`
				Payee    string `json:"payee"`
				Amount   string `json:"amount"`
				Expected struct {
					OK       bool              `json:"ok"`
					Replayed bool              `json:"replayed"`
					Error    string            `json:"error"`
					Balances map[string]string `json:"balances"`
				} `json:"expected"`
			} `json:"steps"`
		} `json:"scenarios"`
	}
	loadProtocolJSON(t, "mutual-credit-vectors.json", &mcDoc)
	for _, sc := range mcDoc.Scenarios {
		defLimit := parseInt64Field(t, "default_credit_limit", sc.DefaultCreditLimit)
		type accState struct {
			bal      int64
			isSystem bool
			override *int64
			untilMs  *int64
		}
		accts := map[string]*accState{}
		for _, a := range sc.Accounts {
			var ov *int64
			if a.LimitOverride != nil {
				v := parseInt64Field(t, "limit_override", *a.LimitOverride)
				ov = &v
			}
			accts[a.ID] = &accState{
				bal:      parseInt64Field(t, "balance", a.Balance),
				isSystem: a.IsSystem,
				override: ov,
				untilMs:  a.LimitOverrideUntilMs,
			}
		}
		for stepIdx, st := range sc.Steps {
			if st.Op == "post_trade" && !st.Expected.Replayed {
				payer := accts[st.Payer]
				payee := accts[st.Payee]
				amt := parseInt64Field(t, "amount", st.Amount)
				var untilTime *time.Time
				if payer.untilMs != nil {
					ut := time.UnixMilli(*payer.untilMs).UTC()
					untilTime = &ut
				}
				domAcc := domain.Account{
					IsSystem:             payer.isSystem,
					Balance:              payer.bal,
					LimitOverride:        payer.override,
					LimitOverrideExpires: untilTime,
				}
				effLimit := domAcc.EffectiveLimit(defLimit, time.UnixMilli(st.NowMs).UTC())
				req := map[string]any{
					"op":            "evaluate_capacity",
					"balance":       strconv.FormatInt(payer.bal, 10),
					"payee_balance": strconv.FormatInt(payee.bal, 10),
					"default_limit": strconv.FormatInt(defLimit, 10),
					"now":           strconv.FormatInt(st.NowMs, 10),
					"amount":        strconv.FormatInt(amt, 10),
					"direction":     "pay",
					"system":        payer.isSystem,
				}
				if payer.override != nil {
					req["limit_override"] = strconv.FormatInt(*payer.override, 10)
				}
				if payer.untilMs != nil {
					req["expiry"] = strconv.FormatInt(*payer.untilMs, 10)
				}
				reqs = append(reqs, req)
				label := sc.ID + "#" + strconv.Itoa(stepIdx)
				wantOK := st.Expected.OK
				wantErr := st.Expected.Error
				wantLimitStr := strconv.FormatInt(effLimit, 10)
				if wantErr == "self_transfer" || wantErr == "key_required" || wantErr == "key_reused" {
					checks = append(checks, func(t *testing.T, resp wasmEvalResponse) {
						// Enforced by the ledger/idempotency layer rather than pure capacity evaluation.
					})
					continue
				}
				checks = append(checks, func(t *testing.T, resp wasmEvalResponse) {
					if wantErr == "invalid_amount" {
						if resp.OK || resp.Error == nil || resp.Error.Code != "capacity_error" {
							t.Errorf("evaluate_capacity(%s) want capacity_error, got ok=%t err=%+v", label, resp.OK, resp.Error)
						}
						return
					}
					if !resp.OK {
						t.Fatalf("evaluate_capacity(%s) failed: %+v", label, resp.Error)
					}
					var out struct {
						Limit   string `json:"limit"`
						Posting string `json:"posting"`
					}
					_ = json.Unmarshal(resp.Result, &out)
					if out.Limit != wantLimitStr {
						t.Errorf("evaluate_capacity(%s) limit wasm=%s go=%s", label, out.Limit, wantLimitStr)
					}
					gotOK := out.Posting == "allow"
					if gotOK != wantOK {
						t.Errorf("evaluate_capacity(%s) posting=%s wantOK=%t", label, out.Posting, wantOK)
					}
				})
			}
			for id, balStr := range st.Expected.Balances {
				if a, ok := accts[id]; ok {
					a.bal = parseInt64Field(t, "expected.balance", balStr)
				}
			}
		}
	}

	resps := evalWasmBatch(t, nodePath, wasmPath, reqs)
	for i, check := range checks {
		check(t, resps[i])
	}
}

func TestAGErrorCodeAndSchemaParity(t *testing.T) {
	// 1. Parse internal/domain/*.go AST to confirm all 20 domain.Code constants are mapped.
	fset := token.NewFileSet()
	domEntries, err := os.ReadDir(filepath.Join("..", "domain"))
	if err != nil {
		t.Fatalf("read internal/domain: %v", err)
	}
	foundCodes := map[string]string{}
	for _, entry := range domEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join("..", "domain", entry.Name()), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", entry.Name(), err)
		}
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.CONST {
				continue
			}
			for _, spec := range gen.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				isCodeType := false
				if ident, ok := vs.Type.(*ast.Ident); ok && ident.Name == "Code" {
					isCodeType = true
				}
				for i, name := range vs.Names {
					if i >= len(vs.Values) {
						continue
					}
					val := vs.Values[i]
					if isCodeType {
						if lit, ok := val.(*ast.BasicLit); ok && lit.Kind == token.STRING {
							s, _ := strconv.Unquote(lit.Value)
							foundCodes[name.Name] = s
						}
					} else if call, ok := val.(*ast.CallExpr); ok {
						if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "Code" && len(call.Args) == 1 {
							if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
								s, _ := strconv.Unquote(lit.Value)
								foundCodes[name.Name] = s
							}
						}
					}
				}
			}
		}
	}

	if len(foundCodes) != 20 {
		t.Fatalf("found %d domain.Code constants, want 20 (DISC-06): %v", len(foundCodes), foundCodes)
	}
	specMap := map[string]bool{}
	for _, spec := range sdkbridge.AllDomainErrorSpecs() {
		specMap[string(spec.DomainCode)] = true
	}
	for sym, val := range foundCodes {
		if !specMap[val] {
			t.Errorf("domain.%s (%q) missing from sdkbridge.AllDomainErrorSpecs", sym, val)
		}
	}

	// 2. Validate sdkbridge checkpoint envelopes against checkpoint-v1.schema.json.
	singleSchema := compileProtocolSchema(t, "checkpoint-v1.schema.json", "/$defs/SignedCheckpoint")
	quorumSchema := compileProtocolSchema(t, "checkpoint-v1.schema.json", "/$defs/QuorumCheckpoint")
	resultSchema := compileProtocolSchema(t, "verification-result.schema.json", "")

	op1, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x01), "operator-1")
	op2, _ := statecommit.NewEd25519CheckpointSignerFromSeedWithID(paritySeed(0x02), "operator-2")
	defer op1.Close()
	defer op2.Close()

	payload := statecommit.CheckpointPayload{
		NetworkID:   "net-schema",
		AuditSeq:    1,
		AuditHash:   strings.Repeat("e", 64),
		LedgerSeq:   1,
		BackupSeq:   1,
		CreatedAtMs: 1772366400000,
	}
	sc1, _ := op1.SignCheckpoint(payload)
	sc2, _ := op2.SignCheckpoint(payload)
	qc := statecommit.NewQuorumCheckpoint(payload)
	_ = qc.PushSigned(sc1)
	_ = qc.PushSigned(sc2)

	assertJSONValidates(t, singleSchema, "sdkbridge.ExportSignedCheckpoint", sdkbridge.ExportSignedCheckpoint(sc1))
	assertJSONValidates(t, quorumSchema, "sdkbridge.ExportQuorumCheckpoint", sdkbridge.ExportQuorumCheckpoint(qc))

	// 3. Validate anchor verification results against verification-result.schema.json.
	ev := verifyevidence.AuditEventSnapshot{
		ID: "ev-1", NetworkID: "net-schema", Seq: 1, OccurredAtUnixMs: 1772366400000,
		ActorType: "member", ActorID: "m-1", Action: "network.created",
		TargetType: "network", TargetID: "net-schema", SubjectIDs: []string{},
	}
	ev.Hash = integrity.AuditHash(&domain.AuditEvent{
		ID: ev.ID, NetworkID: ev.NetworkID, Seq: ev.Seq, OccurredAt: time.UnixMilli(ev.OccurredAtUnixMs).UTC(),
		ActorType: domain.ActorType(ev.ActorType), ActorID: ev.ActorID, Action: ev.Action,
		TargetType: ev.TargetType, TargetID: ev.TargetID,
	})
	hmacKey := []byte("schema-validation-anchor-key-v2!")
	anchor, err := sdkbridge.BuildAuditAnchorFromEvents("2026-03-01T12:00:00Z", "net-schema", "schema", []verifyevidence.AuditEventSnapshot{ev}, nil, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	anchorRaw, _ := sdkbridge.ExportAuditAnchorV2JSON(anchor)
	resOK := verifyevidence.VerifyAuditAnchorV2(anchorRaw, hmacKey, anchor.DBID, []verifyevidence.AuditEventSnapshot{ev})
	assertJSONValidates(t, resultSchema, "VerifyAuditAnchorV2/sdkbridge", resOK)

	unkeyed, _ := sdkbridge.BuildAuditAnchorFromEvents("2026-03-01T12:00:00Z", "net-schema", "schema", []verifyevidence.AuditEventSnapshot{ev}, nil, nil)
	unkeyedRaw, _ := sdkbridge.ExportAuditAnchorV2JSON(unkeyed)
	resMissingMAC := verifyevidence.VerifyAuditAnchorV2(unkeyedRaw, hmacKey, unkeyed.DBID, []verifyevidence.AuditEventSnapshot{ev})
	assertJSONValidates(t, resultSchema, "VerifyAuditAnchorV2/MissingMAC", resMissingMAC)

	if !reflect.DeepEqual(reflect.TypeOf(sdkbridge.ProtocolError{}).Kind(), reflect.Struct) {
		t.Fatal("ProtocolError must be a struct")
	}
}
