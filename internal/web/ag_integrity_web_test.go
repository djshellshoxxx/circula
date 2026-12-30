package web

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

func init() {
	sec004Reviewed["GET /n/{slug}/integrity"] = sec004Route{
		Why:   "read-only cryptographic state commitment and inclusion proof verifier",
		Query: []string{"entry={trade}"},
	}
	sec004Reviewed["GET /n/{slug}/integrity/evidence.json"] = sec004Route{
		Why: "read-only offline verifiable state evidence bundle export",
	}
}

type testStateWebBridge struct {
	db         *sql.DB
	instanceID string
}

var _ StateWebBridge = (*testStateWebBridge)(nil)

func (b *testStateWebBridge) CommitNetwork(ctx context.Context, networkID string, now time.Time) (*statebridge.StateCommitmentReport, error) {
	return statebridge.BuildStateCommitmentFromDB(ctx, b.db, networkID, statebridge.ExtractOptions{
		InstanceID: b.instanceID,
		AsOf:       now.UTC(),
	})
}

func (b *testStateWebBridge) ExportEvidence(ctx context.Context, networkID string, now time.Time) (*statebridge.AuthenticatedStateExport, error) {
	return statebridge.ExportAuthenticatedState(ctx, b.db, networkID, statebridge.ExportOptions{
		ExtractOptions: statebridge.ExtractOptions{
			InstanceID: b.instanceID,
			AsOf:       now.UTC(),
		},
	})
}

func (b *testStateWebBridge) EntryInclusionProof(ctx context.Context, networkID, entryID string, now time.Time) (*statecommit.InclusionProof, *statecommit.StateCommitment, error) {
	target := strings.TrimSpace(entryID)
	if target == "" {
		return nil, nil, fmt.Errorf("%w: entry or transaction id is required", statebridge.ErrInvalidOptions)
	}
	state, err := statebridge.ExtractNetworkSnapshot(ctx, b.db, networkID, statebridge.ExtractOptions{
		InstanceID: b.instanceID,
		AsOf:       now.UTC(),
	})
	if err != nil {
		return nil, nil, err
	}
	commit, err := statecommit.BuildStateCommitment(state.CommitInput)
	if err != nil {
		return nil, nil, err
	}
	sorted := statebridge.CanonicalSortedEntries(state.CommitInput.Entries)
	resolved := ""
	for _, e := range sorted {
		if e.EntryID == target {
			resolved = e.EntryID
			break
		}
	}
	if resolved == "" {
		for _, e := range sorted {
			if e.TxID == target {
				resolved = e.EntryID
				break
			}
		}
	}
	if resolved == "" {
		return nil, commit, fmt.Errorf("%w: entry %q not found", statecommit.ErrEntryTampered, target)
	}
	proof, err := statebridge.ComputeEntryInclusionProof(state.CommitInput, resolved)
	if err != nil {
		return nil, commit, err
	}
	return proof, commit, nil
}

func TestAGIntegrityRoutesReadOnlyAndNilBridgeFallback(t *testing.T) {
	w := newWorld(t)
	b := w.base()
	tx := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)

	// Anonymous visitors are redirected to /login (no leak).
	anonClient := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, path := range []string{b + "/integrity", b + "/integrity/evidence.json"} {
		resp, err := anonClient.Get(w.srv.URL + path)
		if err != nil {
			t.Fatalf("GET %s anonymous: %v", path, err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Errorf("GET %s anonymous status = %d, want 303", path, resp.StatusCode)
		}
	}

	// Non-members receive 404.
	w.env.Person("outsider@example.org")
	out := w.browser(t)
	out.login("outsider@example.org")
	if pg := out.get(b + "/integrity"); pg.Status != http.StatusNotFound {
		t.Fatalf("non-member GET /integrity status = %d, want 404", pg.Status)
	}
	if pg := out.get(b + "/integrity/evidence.json"); pg.Status != http.StatusNotFound {
		t.Fatalf("non-member GET /integrity/evidence.json status = %d, want 404", pg.Status)
	}

	alice := w.browser(t)
	alice.login("alice@example.org")

	before := sec004Snapshot(t, w.env.Store.DB())
	w.env.Clock.Advance(2 * time.Minute)

	// Without State bridge configured: HTML returns 200 with clear unavailable notice and guarantee boundaries.
	pg := alice.get(b + "/integrity?entry=" + url.QueryEscape(tx.ID))
	if pg.Status != http.StatusOK {
		t.Fatalf("GET /integrity (nil bridge) status = %d, want 200", pg.Status)
	}
	checkPage(t, b+"/integrity (nil bridge)", pg)
	alice.mustContain(pg,
		"Status: Unavailable",
		"bridge is not configured",
		"Guarantee boundaries",
		"Prevention",
		"Detection",
		"Recovery",
		"do NOT prevent malicious operator manipulation",
	)

	// Without State bridge configured: evidence.json returns 200 JSON availability notice.
	ev := alice.get(b + "/integrity/evidence.json")
	if ev.Status != http.StatusOK {
		t.Fatalf("GET /integrity/evidence.json (nil bridge) status = %d, want 200", ev.Status)
	}
	if got := ev.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json; charset=utf-8", got)
	}
	if got := ev.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := ev.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	var fallback map[string]any
	if err := json.Unmarshal([]byte(ev.Body), &fallback); err != nil {
		t.Fatalf("decode nil-bridge evidence.json: %v (body=%q)", err, ev.Body)
	}
	if avail, ok := fallback["available"].(bool); !ok || avail {
		t.Errorf("nil-bridge evidence.json available = %#v, want false", fallback["available"])
	}
	if reason, _ := fallback["reason"].(string); !strings.Contains(reason, "state verification bridge not configured") {
		t.Errorf("nil-bridge evidence.json reason = %q, want bridge not configured notice", reason)
	}

	after := sec004Snapshot(t, w.env.Store.DB())
	if d := before.diff(after); len(d) != 0 {
		t.Fatalf("GET integrity routes mutated DB state:\n%s", strings.Join(d, "\n"))
	}
}

func TestAGIntegrityLiveStateCommitmentInclusionProofAndEvidenceExport(t *testing.T) {
	bridge := &testStateWebBridge{instanceID: "town.example.test"}
	w := newWorldWith(t, func(opts *Options) {
		opts.State = bridge
	})
	bridge.db = w.env.Store.DB()
	b := w.base()

	// Seed two settled trades (4 entries => multi-level RFC 6962 Merkle audit path).
	tx1 := w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 500)
	_ = w.env.Trade(w.net.ID, w.bob, w.alice, w.bobM, w.aliceM, 200)

	// Compute ground-truth commitment & entry proof from statebridge directly.
	now := w.env.Clock.Now().UTC()
	rep, err := bridge.CommitNetwork(w.env.Ctx, w.net.ID, now)
	if err != nil {
		t.Fatalf("CommitNetwork: %v", err)
	}
	if rep.Commitment == nil || !rep.VerificationResult.OK {
		t.Fatalf("expected clean live commitment, got anomalies=%+v", rep.Anomalies)
	}
	snap, err := statebridge.ExtractNetworkSnapshot(w.env.Ctx, bridge.db, w.net.ID, statebridge.ExtractOptions{
		InstanceID: bridge.instanceID,
		AsOf:       now,
	})
	if err != nil {
		t.Fatalf("ExtractNetworkSnapshot: %v", err)
	}
	sortedEntries := statebridge.CanonicalSortedEntries(snap.CommitInput.Entries)
	if len(sortedEntries) != 4 {
		t.Fatalf("expected 4 ledger entries, got %d", len(sortedEntries))
	}
	var tx1FirstEntry statecommit.EntryRecord
	for _, e := range sortedEntries {
		if e.TxID == tx1.ID {
			tx1FirstEntry = e
			break
		}
	}
	if tx1FirstEntry.EntryID == "" {
		t.Fatalf("could not locate canonical entry for tx %s", tx1.ID)
	}
	wantProof, err := statebridge.ComputeEntryInclusionProof(snap.CommitInput, tx1FirstEntry.EntryID)
	if err != nil {
		t.Fatalf("ComputeEntryInclusionProof: %v", err)
	}
	if len(wantProof.AuditPath) == 0 {
		t.Fatal("expected non-empty RFC 6962 audit path for 4-leaf entries tree")
	}

	alice := w.browser(t)
	alice.login("alice@example.org")

	before := sec004Snapshot(t, bridge.db)
	w.env.Clock.Advance(time.Minute)

	// 1. Live /n/{slug}/integrity renders canonical StateCommitment + Guarantee Boundaries.
	pg := alice.get(b + "/integrity")
	if pg.Status != http.StatusOK {
		t.Fatalf("GET /integrity status = %d, want 200", pg.Status)
	}
	checkPage(t, b+"/integrity", pg)
	alice.mustContain(pg,
		"Status: Verified (0 anomalies)",
		rep.Commitment.CommitmentHash,
		rep.Commitment.AccountsRoot,
		rep.Commitment.EntriesRoot,
		rep.Commitment.AuditRoot,
		"commitment_hash",
		"accounts_root",
		"entries_root",
		"audit_root",
		"ledger_seq",
		"audit_seq",
		"account_count",
		"entry_count",
		"Guarantee boundaries",
		"Prevention",
		"Detection",
		"Recovery",
		"do NOT prevent malicious operator manipulation",
		b+"/integrity/evidence.json",
		"circula state-verify-offline -in circula-evidence.json",
	)

	// 2. Interactive RFC 6962 Inclusion Proof lookup by BOTH tx_id and exact entry_id.
	for label, queryID := range map[string]string{
		"tx_id":    tx1.ID,
		"entry_id": tx1FirstEntry.EntryID,
	} {
		t.Run("inclusion_proof_by_"+label, func(t *testing.T) {
			p := alice.get(b + "/integrity?entry=" + url.QueryEscape(queryID))
			if p.Status != http.StatusOK {
				t.Fatalf("GET /integrity?entry=%s status = %d, want 200", queryID, p.Status)
			}
			checkPage(t, b+"/integrity?entry="+label, p)
			alice.mustContain(p,
				"Inclusion proof status: Verified",
				"Verified (computed root matches committed entries_root)",
				hex.EncodeToString(wantProof.LeafHash[:]),
				hex.EncodeToString(wantProof.AuditPath[0][:]),
				rep.Commitment.EntriesRoot,
			)
		})
	}

	// 3. Unknown entry lookup & XSS escaping stay read-only and safe.
	notFound := alice.get(b + "/integrity?entry=" + url.QueryEscape(`"><script>alert(1)</script>`))
	if notFound.Status != http.StatusOK {
		t.Fatalf("GET /integrity?entry=xss status = %d, want 200", notFound.Status)
	}
	checkPage(t, b+"/integrity?entry=xss", notFound)
	alice.mustContain(notFound, "Inclusion proof status: Not found")
	if strings.Contains(notFound.Body, "<script>alert(1)") {
		t.Fatal("unescaped script payload reflected in integrity lookup page")
	}

	// 4. Offline evidence JSON download passes statebridge.VerifyAuthenticatedStateExport.
	ev := alice.get(b + "/integrity/evidence.json")
	if ev.Status != http.StatusOK {
		t.Fatalf("GET /integrity/evidence.json status = %d, want 200 (body=%s)", ev.Status, ev.Body)
	}
	if got := ev.Header.Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json; charset=utf-8", got)
	}
	if got := ev.Header.Get("Content-Disposition"); got != `attachment; filename="circula-evidence.json"` {
		t.Errorf("Content-Disposition = %q, want attachment; filename=\"circula-evidence.json\"", got)
	}
	if got := ev.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := ev.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}

	var bundle statebridge.AuthenticatedStateExport
	dec := json.NewDecoder(strings.NewReader(ev.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bundle); err != nil {
		t.Fatalf("strict decode evidence.json: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		t.Fatalf("unexpected trailing JSON in evidence.json: %v", err)
	}
	verRes, err := statebridge.VerifyAuthenticatedStateExport(&bundle, nil)
	if err != nil {
		t.Fatalf("VerifyAuthenticatedStateExport: %v", err)
	}
	if !verRes.OK {
		t.Fatalf("offline verification failed: %+v", verRes.Failures)
	}
	if verRes.GuaranteeLevel != verifyevidence.GuaranteeSelfConsistentOnly {
		t.Errorf("guarantee level = %q, want %q", verRes.GuaranteeLevel, verifyevidence.GuaranteeSelfConsistentOnly)
	}
	if bundle.Commitment.CommitmentHash != rep.Commitment.CommitmentHash {
		t.Errorf("exported commitment %q != rendered commitment %q", bundle.Commitment.CommitmentHash, rep.Commitment.CommitmentHash)
	}

	// 5. Prove all GET requests left SQLite completely unchanged.
	after := sec004Snapshot(t, bridge.db)
	if d := before.diff(after); len(d) != 0 {
		t.Fatalf("live integrity GET requests mutated DB state:\n%s", strings.Join(d, "\n"))
	}
}

func TestAGIntegrityDisplaysTamperAnomaliesWithNonColourStatus(t *testing.T) {
	bridge := &testStateWebBridge{instanceID: "tamper.example.test"}
	w := newWorldWith(t, func(opts *Options) {
		opts.State = bridge
	})
	bridge.db = w.env.Store.DB()
	b := w.base()

	_ = w.env.Trade(w.net.ID, w.alice, w.bob, w.aliceM, w.bobM, 400)

	// Simulate direct SQLite balance tampering by dropping triggers and editing accounts.balance.
	rows, err := bridge.db.Query(`SELECT name FROM sqlite_master WHERE type='trigger'`)
	if err != nil {
		t.Fatal(err)
	}
	var triggers []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		triggers = append(triggers, name)
	}
	_ = rows.Close()
	for _, tr := range triggers {
		if _, err := bridge.db.Exec(`DROP TRIGGER IF EXISTS "` + tr + `"`); err != nil {
			t.Fatalf("drop trigger %s: %v", tr, err)
		}
	}
	if _, err := bridge.db.Exec(`UPDATE accounts SET balance = balance + 777 WHERE network_id = ? AND is_system = 0`, w.net.ID); err != nil {
		t.Fatalf("tamper accounts.balance: %v", err)
	}

	alice := w.browser(t)
	alice.login("alice@example.org")

	pg := alice.get(b + "/integrity")
	if pg.Status != http.StatusOK {
		t.Fatalf("GET /integrity (tampered) status = %d, want 200", pg.Status)
	}
	checkPage(t, b+"/integrity (tampered)", pg)
	alice.mustContain(pg,
		"Status: Verification failed",
		"Detected reconciliation anomalies",
		string(verifyevidence.ErrBalanceMismatch),
		"Recovery",
	)

	// Evidence export must fail closed when commitment verification fails.
	ev := alice.get(b + "/integrity/evidence.json")
	if ev.Status != http.StatusConflict {
		t.Fatalf("GET /integrity/evidence.json (tampered) status = %d, want 409", ev.Status)
	}
}
