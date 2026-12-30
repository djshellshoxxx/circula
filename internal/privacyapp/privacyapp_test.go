package privacyapp_test

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/store"
)

var fixedNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

type testFixture struct {
	db      *sql.DB
	st      *store.SQLite
	netID   string
	netB    string
	admin1  string
	admin2  string
	memA    string
	memB    string
	memC    string
	memD    string
	memBNet string
	tradeID string
	auditID string
}

func newTestFixture(t *testing.T) *testFixture {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "privacy.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	rawDB, err := store.OpenRaw(dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	t.Cleanup(func() { _ = rawDB.Close() })

	f := &testFixture{
		db:      rawDB,
		st:      st,
		netID:   "net-alpha-001",
		netB:    "net-beta-002",
		admin1:  "m-admin-1",
		admin2:  "m-admin-2",
		memA:    "m-alpha",
		memB:    "m-beta",
		memC:    "m-gamma",
		memD:    "m-delta",
		memBNet: "m-other-net",
		tradeID: "tx-completed-001",
		auditID: "aud-001",
	}

	pol := domain.DefaultPolicy()
	pol.CurrencyName = "hours"
	pol.DefaultCreditLimit = 5000

	err = st.Update(ctx, func(tx store.Tx) error {
		persons := []struct{ id, login string }{
			{"p-adm-1", "adm1@example.test"},
			{"p-adm-2", "adm2@example.test"},
			{"p-a", "alice@example.test"},
			{"p-b", "bob@example.test"},
			{"p-c", "carol@example.test"},
			{"p-d", "dave@example.test"},
			{"p-other", "other@example.test"},
		}
		for _, p := range persons {
			if err := tx.InsertPerson(&domain.Person{ID: p.id, Login: p.login, CreatedAt: fixedNow}, "placeholder-hash-value"); err != nil {
				return err
			}
		}
		policyAt := fixedNow.Add(-100 * 24 * time.Hour)
		if err := tx.InsertNetwork(&domain.Network{ID: f.netID, Name: "Alpha Coop", Slug: "alpha-coop", Status: domain.NetworkActive, CreatedAt: policyAt}); err != nil {
			return err
		}
		if err := tx.AppendPolicy(f.netID, 1, pol, "", "", policyAt); err != nil {
			return err
		}
		if err := tx.InsertNetwork(&domain.Network{ID: f.netB, Name: "Beta Coop", Slug: "beta-coop", Status: domain.NetworkActive, CreatedAt: policyAt}); err != nil {
			return err
		}
		if err := tx.AppendPolicy(f.netB, 1, pol, "", "", policyAt); err != nil {
			return err
		}

		// System account for network A.
		if err := tx.InsertAccount(&domain.Account{ID: "acc-sys-a", NetworkID: f.netID, IsSystem: true}); err != nil {
			return err
		}
		if err := tx.InsertAccount(&domain.Account{ID: "acc-sys-b", NetworkID: f.netB, IsSystem: true}); err != nil {
			return err
		}

		members := []struct {
			id, net, person, name, acc string
			admin                      bool
		}{
			{f.admin1, f.netID, "p-adm-1", "Admin One", "acc-adm-1", true},
			{f.admin2, f.netID, "p-adm-2", "Admin Two", "acc-adm-2", true},
			{f.memA, f.netID, "p-a", "Member Alpha Name", "acc-a", false},
			{f.memB, f.netID, "p-b", "Member Beta Name", "acc-b", false},
			{f.memC, f.netID, "p-c", "Member Gamma Name", "acc-c", false},
			{f.memD, f.netID, "p-d", "Member Delta Name", "acc-d", false},
			{f.memBNet, f.netB, "p-other", "Other Net Name", "acc-other", false},
		}
		for _, m := range members {
			if err := tx.InsertMember(&domain.Member{
				ID: m.id, NetworkID: m.net, PersonID: m.person, DisplayName: m.name,
				Status: domain.MemberActive, JoinMethod: "invite", JoinedAt: fixedNow.Add(-40 * 24 * time.Hour),
			}); err != nil {
				return err
			}
			if err := tx.InsertAccount(&domain.Account{ID: m.acc, NetworkID: m.net, MemberID: m.id}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed fixture: %v", err)
	}

	// Populate roles, MFA, completed trade, balanced entries, and audit chain via SQL.
	txTime := fixedNow.Add(-48 * time.Hour).UnixMilli()
	recentTxTime := fixedNow.Add(-10 * time.Minute).UnixMilli()
	prevHash := ""
	hash1 := strings.Repeat("a", 64)
	hash2 := strings.Repeat("b", 64)

	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO role_assignments(id, network_id, member_id, role, granted_at, granted_by) VALUES ('ra-1', ?, ?, 'admin', ?, 'setup')`, []any{f.netID, f.admin1, txTime}},
		{`INSERT INTO role_assignments(id, network_id, member_id, role, granted_at, granted_by) VALUES ('ra-2', ?, ?, 'admin', ?, 'setup')`, []any{f.netID, f.admin2, txTime}},
		{`INSERT INTO person_mfa(person_id, secret, enabled, last_step, created_at, enabled_at) VALUES ('p-adm-1', 'raw:PLACEHOLDER', 1, 1, ?, ?)`, []any{txTime, txTime}},
		{`INSERT INTO person_mfa(person_id, secret, enabled, last_step, created_at, enabled_at) VALUES ('p-adm-2', 'raw:PLACEHOLDER', 1, 1, ?, ?)`, []any{txTime, txTime}},

		// Completed trade older than delay window (48h ago): 250 hours from acc-a to acc-b.
		{`INSERT INTO transactions(id, network_id, kind, status, payer_account_id, payee_account_id, amount, note, created_by, accepted_by, proposed_at) VALUES (?, ?, 'trade', 'proposed', 'acc-a', 'acc-b', 250, 'private-trade-memo', ?, ?, ?)`, []any{f.tradeID, f.netID, f.memA, f.memB, txTime - 1000}},
		{`INSERT INTO entries(id, network_id, tx_id, account_id, amount, ledger_seq, posted_at) VALUES ('ent-1', ?, ?, 'acc-a', -250, 1, ?)`, []any{f.netID, f.tradeID, txTime}},
		{`INSERT INTO entries(id, network_id, tx_id, account_id, amount, ledger_seq, posted_at) VALUES ('ent-2', ?, ?, 'acc-b', 250, 1, ?)`, []any{f.netID, f.tradeID, txTime}},
		{`UPDATE transactions SET status = 'completed', completed_at = ?, ledger_seq = 1, dispute_deadline_at = ?, dispute_policy_version = 1 WHERE id = ?`, []any{txTime, txTime + 30*86400*1000, f.tradeID}},
		{`UPDATE accounts SET balance = -250 WHERE id = 'acc-a'`, nil},
		{`UPDATE accounts SET balance = 250 WHERE id = 'acc-b'`, nil},

		// Recent completed trade within delay window (10m ago): 1500 hours from acc-c to acc-d.
		{`INSERT INTO transactions(id, network_id, kind, status, payer_account_id, payee_account_id, amount, note, created_by, accepted_by, proposed_at) VALUES ('tx-recent-002', ?, 'trade', 'proposed', 'acc-c', 'acc-d', 1500, 'recent-private-memo', ?, ?, ?)`, []any{f.netID, f.memC, f.memD, recentTxTime - 1000}},
		{`INSERT INTO entries(id, network_id, tx_id, account_id, amount, ledger_seq, posted_at) VALUES ('ent-3', ?, 'tx-recent-002', 'acc-c', -1500, 2, ?)`, []any{f.netID, recentTxTime}},
		{`INSERT INTO entries(id, network_id, tx_id, account_id, amount, ledger_seq, posted_at) VALUES ('ent-4', ?, 'tx-recent-002', 'acc-d', 1500, 2, ?)`, []any{f.netID, recentTxTime}},
		{`UPDATE transactions SET status = 'completed', completed_at = ?, ledger_seq = 2, dispute_deadline_at = ?, dispute_policy_version = 1 WHERE id = 'tx-recent-002'`, []any{recentTxTime, recentTxTime + 30*86400*1000}},
		{`UPDATE accounts SET balance = -1500 WHERE id = 'acc-c'`, nil},
		{`UPDATE accounts SET balance = 1500 WHERE id = 'acc-d'`, nil},
		{`UPDATE networks SET ledger_seq = 2 WHERE id = ?`, []any{f.netID}},

		// Audit chain (linked properly: seq 1 -> seq 2).
		{`INSERT INTO audit_events(id, network_id, seq, occurred_at, actor_type, actor_id, action, target_type, target_id, reason, prev_hash, hash) VALUES (?, ?, 1, ?, 'member', ?, 'trade.completed', 'transaction', ?, '', ?, ?)`, []any{f.auditID, f.netID, txTime, f.memA, f.tradeID, prevHash, hash1}},
		{`INSERT INTO audit_subjects(audit_id, network_id, member_id) VALUES (?, ?, ?)`, []any{f.auditID, f.netID, f.memA}},
		{`INSERT INTO audit_events(id, network_id, seq, occurred_at, actor_type, actor_id, action, target_type, target_id, reason, prev_hash, hash) VALUES ('aud-002', ?, 2, ?, 'member', ?, 'trade.completed', 'transaction', 'tx-recent-002', '', ?, ?)`, []any{f.netID, recentTxTime, f.memC, hash1, hash2}},
		{`INSERT INTO audit_heads(network_id, seq, hash) VALUES (?, 2, ?)`, []any{f.netID, hash2}},

		// One open dispute from before cutoff.
		{`INSERT INTO disputes(id, network_id, tx_id, opened_by, category, statement, status, opened_at, policy_version) VALUES ('disp-1', ?, ?, ?, 'quality', 'private dispute note', 'open', ?, 1)`, []any{f.netID, f.tradeID, f.memB, txTime + 5000}},
	}
	for _, s := range stmts {
		if _, err := rawDB.ExecContext(ctx, s.q, s.args...); err != nil {
			t.Fatalf("exec %s: %v", s.q, err)
		}
	}
	return f
}

func makeSeed(b byte) []byte {
	s := make([]byte, 32)
	for i := range s {
		s[i] = b + byte(i)
	}
	return s
}

func TestSelectiveDisclosureExportAndVerify(t *testing.T) {
	ctx := context.Background()
	f := newTestFixture(t)
	scopeKey := makeSeed(0x11)
	signer, err := disclosure.NewBundleSigner("issuer-alpha", makeSeed(0x21))
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()

	// Export only pseudonym + balance (omitting effective_limit, ledger_seq, as_of_ms from disclosed subset).
	res, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:       f.netID,
		Purpose:         disclosure.PurposeBalanceAttestation,
		Audience:        "auditor-one",
		RequestedFields: []string{"pseudonym", "balance"},
		ScopeKey:        scopeKey,
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   f.memA,
		SubjectMemberID: f.memA,
		SubjectConsent:  true,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("ExportSelectiveDisclosure: %v", err)
	}
	if res.DisclosedFieldCount != 2 {
		t.Fatalf("disclosed count = %d, want 2", res.DisclosedFieldCount)
	}
	// Tree commits all 5 balance_attestation leaves even though only 2 are disclosed.
	if res.Bundle.DisclosedFields[0].Proof.TotalLeaves != 5 {
		t.Fatalf("total leaves = %d, want 5", res.Bundle.DisclosedFields[0].Proof.TotalLeaves)
	}

	netCommit, err := privacyapp.NetworkCommitmentID(f.netID, scopeKey)
	if err != nil {
		t.Fatal(err)
	}

	// Verify offline using internal/disclosure.VerifyBundle directly.
	if err := disclosure.VerifyBundle(res.Bundle, disclosure.VerifyBundleOptions{
		ExpectedAudience:            "auditor-one",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            "issuer-alpha",
		NowMs:                       fixedNow.UnixMilli(),
		PublicKey:                   signer.PublicKey(),
	}); err != nil {
		t.Fatalf("disclosure.VerifyBundle failed: %v", err)
	}

	// Verify offline via privacyapp wrapper.
	if err := privacyapp.VerifySelectiveDisclosureBundle(res.Bundle, privacyapp.VerifyExportOptions{
		ExpectedPurpose:             disclosure.PurposeBalanceAttestation,
		ExpectedAudience:            "auditor-one",
		ExpectedNetworkCommitmentID: netCommit,
		ExpectedIssuerID:            "issuer-alpha",
		PublicKey:                   signer.PublicKey(),
	}, fixedNow); err != nil {
		t.Fatalf("VerifySelectiveDisclosureBundle failed: %v", err)
	}

	// Confirm omitted fields, raw member IDs, display names, login emails, and memos never leak.
	bundleJSON, _ := json.Marshal(res.Bundle)
	raw := string(bundleJSON)
	for _, forbidden := range []string{
		"effective_limit", "5000", f.memA, "Member Alpha Name", "alice@example.test",
		"placeholder-hash-value", "private-trade-memo", "raw:PLACEHOLDER",
	} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("bundle leaked forbidden/unselected value %q", forbidden)
		}
	}

	// Verify metadata-minimal row written to disclosure_audit_log (zero plaintext/salts/PII).
	var purpose, audience, pseudo, rootHex string
	var fieldCount int
	var delayedUntil int64
	if err := f.db.QueryRowContext(ctx, `
		SELECT purpose, audience, subject_pseudonym, bundle_root_hex, disclosed_field_count, delayed_until
		FROM disclosure_audit_log WHERE id = ?`, res.AuditLogID).
		Scan(&purpose, &audience, &pseudo, &rootHex, &fieldCount, &delayedUntil); err != nil {
		t.Fatalf("read disclosure_audit_log: %v", err)
	}
	if purpose != string(disclosure.PurposeBalanceAttestation) || audience != "auditor-one" ||
		pseudo != res.SubjectPseudonym || rootHex != res.Bundle.FieldsRoot || fieldCount != 2 || delayedUntil != 0 {
		t.Fatalf("unexpected audit row: purpose=%s aud=%s pseudo=%s count=%d delay=%d", purpose, audience, pseudo, fieldCount, delayedUntil)
	}

	// Append-only enforcement on disclosure_audit_log.
	if _, err := f.db.ExecContext(ctx, `DELETE FROM disclosure_audit_log WHERE id = ?`, res.AuditLogID); err == nil {
		t.Fatal("expected disclosure_audit_log DELETE to fail via append-only trigger")
	}

	// Test purpose mismatch rejection.
	if err := privacyapp.VerifySelectiveDisclosureBundle(res.Bundle, privacyapp.VerifyExportOptions{
		ExpectedPurpose:             disclosure.PurposeSingleTradeProof,
		ExpectedAudience:            "auditor-one",
		ExpectedNetworkCommitmentID: netCommit,
		PublicKey:                   signer.PublicKey(),
	}, fixedNow); !errors.Is(err, privacyapp.ErrPurposeMismatch) {
		t.Fatalf("expected ErrPurposeMismatch, got %v", err)
	}

	// Single trade proof + pairwise pseudonym unlinkability across two audiences.
	resAud1, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:       f.netID,
		Purpose:         disclosure.PurposeSingleTradeProof,
		Audience:        "auditor-one",
		RequestedFields: []string{"trade_ref", "pseudonym", "counterparty_pseudonym", "amount", "unit_code"},
		ScopeKey:        scopeKey,
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   f.memA,
		SubjectMemberID: f.memA,
		SubjectConsent:  true,
		TradeID:         f.tradeID,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("single_trade_proof aud1: %v", err)
	}
	resAud2, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:       f.netID,
		Purpose:         disclosure.PurposeSingleTradeProof,
		Audience:        "auditor-two",
		RequestedFields: []string{"trade_ref", "pseudonym", "counterparty_pseudonym", "amount", "unit_code"},
		ScopeKey:        scopeKey,
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   f.memA,
		SubjectMemberID: f.memA,
		SubjectConsent:  true,
		TradeID:         f.tradeID,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("single_trade_proof aud2: %v", err)
	}
	if resAud1.SubjectPseudonym == resAud2.SubjectPseudonym {
		t.Fatal("same member produced identical pseudonym across different audiences")
	}
	// trade_ref must also differ across audiences.
	var ref1, ref2 string
	for _, df := range resAud1.Bundle.DisclosedFields {
		if df.Name == "trade_ref" {
			ref1 = df.Value
		}
	}
	for _, df := range resAud2.Bundle.DisclosedFields {
		if df.Name == "trade_ref" {
			ref2 = df.Value
		}
	}
	if ref1 == "" || ref1 == ref2 || strings.Contains(ref1, f.tradeID) {
		t.Fatalf("trade_ref not properly scoped/unlinkable: ref1=%q ref2=%q", ref1, ref2)
	}

	// Audit inclusion proof.
	resAudit, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:       f.netID,
		Purpose:         disclosure.PurposeAuditInclusionProof,
		Audience:        "auditor-one",
		RequestedFields: []string{"audit_seq", "audit_hash", "action", "subject_pseudonym"},
		ScopeKey:        scopeKey,
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   f.memA,
		SubjectMemberID: f.memA,
		SubjectConsent:  true,
		AuditID:         f.auditID,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("audit_inclusion_proof: %v", err)
	}
	if resAudit.DisclosedFieldCount != 4 {
		t.Fatalf("audit disclosed count = %d, want 4", resAudit.DisclosedFieldCount)
	}

	// Conservation proof.
	resCons, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:       f.netID,
		Purpose:         disclosure.PurposeConservationProof,
		Audience:        "public-verifier",
		RequestedFields: []string{"net_sum_zero", "limits_verified", "audit_chain_verified", "account_count"},
		ScopeKey:        scopeKey,
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   f.memA,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("conservation_proof: %v", err)
	}
	for _, df := range resCons.Bundle.DisclosedFields {
		if (df.Name == "net_sum_zero" || df.Name == "limits_verified" || df.Name == "audit_chain_verified") && df.Value != "true" {
			t.Errorf("expected %s=true, got %q", df.Name, df.Value)
		}
	}

	// Authorized compliance minimal with dual control & MFA.
	resComp, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:                f.netID,
		Purpose:                  disclosure.PurposeAuthorizedComplianceMinimal,
		Audience:                 "compliance-board",
		RequestedFields:          []string{"pseudonym", "balance", "trade_ref", "amount"},
		ScopeKey:                 scopeKey,
		Authenticated:            true,
		ActorRole:                disclosure.RoleNetworkAdministrator,
		ActorMemberID:            f.admin1,
		MFACompliant:             true,
		SubjectMemberID:          f.memA,
		Reason:                   "quarterly review",
		SecondaryApproverID:      f.admin2,
		SecondaryApproverTenured: true,
		TradeID:                  f.tradeID,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("authorized_compliance_minimal: %v", err)
	}
	if resComp.DisclosedFieldCount != 4 {
		t.Fatalf("compliance disclosed count = %d, want 4", resComp.DisclosedFieldCount)
	}

	// Delayed embargo window bound into signed bundle IssuedAtMs.
	resDelayed, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, privacyapp.SelectiveExportRequest{
		NetworkID:       f.netID,
		Purpose:         disclosure.PurposeBalanceAttestation,
		Audience:        "auditor-delay",
		RequestedFields: []string{"pseudonym", "balance"},
		ScopeKey:        scopeKey,
		DelayWindow:     24 * time.Hour,
		Authenticated:   true,
		ActorRole:       disclosure.RoleMember,
		ActorMemberID:   f.memA,
		SubjectMemberID: f.memA,
		SubjectConsent:  true,
	}, signer, fixedNow)
	if err != nil {
		t.Fatalf("delayed export: %v", err)
	}
	if resDelayed.DelayedUntilMs != fixedNow.Add(24*time.Hour).UnixMilli() {
		t.Fatalf("unexpected delayed_until_ms: %d", resDelayed.DelayedUntilMs)
	}
	if err := privacyapp.VerifySelectiveDisclosureBundle(resDelayed.Bundle, privacyapp.VerifyExportOptions{
		ExpectedAudience:            "auditor-delay",
		ExpectedNetworkCommitmentID: netCommit,
		PublicKey:                   signer.PublicKey(),
	}, fixedNow.Add(23*time.Hour)); !errors.Is(err, privacyapp.ErrDisclosureDelayed) {
		t.Fatalf("expected ErrDisclosureDelayed before embargo elapses, got %v", err)
	}
	if err := privacyapp.VerifySelectiveDisclosureBundle(resDelayed.Bundle, privacyapp.VerifyExportOptions{
		ExpectedAudience:            "auditor-delay",
		ExpectedNetworkCommitmentID: netCommit,
		PublicKey:                   signer.PublicKey(),
	}, fixedNow.Add(24*time.Hour)); err != nil {
		t.Fatalf("expected verification success after embargo elapsed, got %v", err)
	}
}

func TestSelectiveDisclosureAuthorizationDenials(t *testing.T) {
	ctx := context.Background()
	f := newTestFixture(t)
	scopeKey := makeSeed(0x31)
	signer, err := disclosure.NewBundleSigner("issuer-alpha", makeSeed(0x41))
	if err != nil {
		t.Fatal(err)
	}
	defer signer.Close()

	// Seed an active DB break-glass grant for admin2 to verify DB-level detection.
	bgStart := fixedNow.Add(-10 * time.Minute).UnixMilli()
	bgExp := fixedNow.Add(1 * time.Hour).UnixMilli()
	if _, err := f.db.ExecContext(ctx, `
		INSERT INTO break_glass_sessions(id, network_id, operator_label, reason, opened_at, expires_at)
		VALUES ('bg-1', ?, 'op-one', 'incident', ?, ?)`, f.netID, bgStart, bgExp); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `
		INSERT INTO break_glass_grants(id, session_id, network_id, member_id, role, granted_at)
		VALUES ('bgg-1', 'bg-1', ?, ?, 'admin', ?)`, f.netID, f.admin2, bgStart); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		req  privacyapp.SelectiveExportRequest
		want disclosure.DenialCode
	}{
		{
			name: "missing_consent",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeBalanceAttestation, Audience: "a",
				RequestedFields: []string{"balance"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleMember, ActorMemberID: f.memA, SubjectMemberID: f.memA,
				SubjectConsent: false,
			},
			want: disclosure.DeniedConsentRequired,
		},
		{
			name: "break_glass_flag",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeBalanceAttestation, Audience: "a",
				RequestedFields: []string{"balance"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleMember, ActorMemberID: f.memA, SubjectMemberID: f.memA,
				SubjectConsent: true, ActorIsBreakGlass: true,
			},
			want: disclosure.DeniedBreakGlass,
		},
		{
			name: "break_glass_db_grant",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeConservationProof, Audience: "a",
				RequestedFields: []string{"net_sum_zero"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleNetworkAdministrator, ActorMemberID: f.admin2,
				ActorIsBreakGlass: false,
			},
			want: disclosure.DeniedBreakGlass,
		},
		{
			name: "cross_tenant_denied",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeBalanceAttestation, Audience: "a",
				RequestedFields: []string{"balance"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleMember, ActorMemberID: f.memBNet, SubjectMemberID: f.memBNet,
				SubjectConsent: true,
			},
			want: disclosure.DeniedUnauthorizedScope,
		},
		{
			name: "forbidden_password_hash",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeBalanceAttestation, Audience: "a",
				RequestedFields: []string{"password_hash"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleMember, ActorMemberID: f.memA, SubjectMemberID: f.memA,
				SubjectConsent: true,
			},
			want: disclosure.DeniedForbiddenField,
		},
		{
			name: "forbidden_mfa_secret",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeBalanceAttestation, Audience: "a",
				RequestedFields: []string{"mfa_secret"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleMember, ActorMemberID: f.memA, SubjectMemberID: f.memA,
				SubjectConsent: true,
			},
			want: disclosure.DeniedForbiddenField,
		},
		{
			name: "forbidden_session_token",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeBalanceAttestation, Audience: "a",
				RequestedFields: []string{"session_token"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleMember, ActorMemberID: f.memA, SubjectMemberID: f.memA,
				SubjectConsent: true,
			},
			want: disclosure.DeniedForbiddenField,
		},
		{
			name: "compliance_without_mfa",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeAuthorizedComplianceMinimal, Audience: "a",
				RequestedFields: []string{"balance"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleNetworkAdministrator, ActorMemberID: f.admin1,
				MFACompliant: false, SubjectMemberID: f.memA, Reason: "audit",
			},
			want: disclosure.DeniedMFARequired,
		},
		{
			name: "compliance_dual_control_missing_because_sec_is_breakglass",
			req: privacyapp.SelectiveExportRequest{
				NetworkID: f.netID, Purpose: disclosure.PurposeAuthorizedComplianceMinimal, Audience: "a",
				RequestedFields: []string{"balance"}, ScopeKey: scopeKey,
				Authenticated: true, ActorRole: disclosure.RoleNetworkAdministrator, ActorMemberID: f.admin1,
				MFACompliant: true, SubjectMemberID: f.memA, Reason: "audit",
				SecondaryApproverID: f.admin2, SecondaryApproverTenured: true,
			},
			want: disclosure.DeniedDualApprovalRequired,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := privacyapp.ExportSelectiveDisclosure(ctx, f.db, tc.req, signer, fixedNow)
			var authErr *privacyapp.AuthorizationError
			if !errors.As(err, &authErr) {
				t.Fatalf("expected AuthorizationError(%s), got %v", tc.want, err)
			}
			if authErr.Decision.DenialCode != tc.want {
				t.Fatalf("denial code = %s, want %s", authErr.Decision.DenialCode, tc.want)
			}
		})
	}

	// Ensure zero rows were written to disclosure_audit_log on denied attempts.
	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM disclosure_audit_log`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected 0 audit log rows after denials, got %d", count)
	}
}

func TestDelayedActivityDisclosureAndCohortSuppression(t *testing.T) {
	ctx := context.Background()
	f := newTestFixture(t)
	salt := makeSeed(0x55)

	// Network A has 6 active members (admin1, admin2, memA..memD) -> above MinCohort 5.
	// With 24h delay, tx-recent-002 (10m ago) MUST be excluded; only tx-completed-001 (48h ago, 250) visible.
	sumDelayed, err := privacyapp.BuildPrivacyPreservingNetworkSummary(ctx, f.db, f.netID, privacyapp.DelayedSummaryOptions{
		DelayWindow: 24 * time.Hour,
		MinCohort:   5,
		ScopeSalt:   salt,
	}, fixedNow)
	if err != nil {
		t.Fatalf("BuildPrivacyPreservingNetworkSummary delayed: %v", err)
	}
	if sumDelayed.CohortSuppressed {
		t.Fatal("expected CohortSuppressed=false for 6 active members >= 5")
	}
	if sumDelayed.DelayedTradeCount != 1 || sumDelayed.DelayedVolumeMinor != 250 {
		t.Fatalf("delayed summary leaked recent trade: count=%d vol=%d", sumDelayed.DelayedTradeCount, sumDelayed.DelayedVolumeMinor)
	}
	if sumDelayed.AmountBuckets["100-999"] != 1 || sumDelayed.AmountBuckets["1000+"] != 0 {
		t.Fatalf("unexpected buckets: %#v", sumDelayed.AmountBuckets)
	}
	if !sumDelayed.ConservationVerified {
		t.Fatal("expected ConservationVerified=true")
	}

	// Once delay elapses (fixedNow + 25h), the recent trade becomes visible.
	sumAfter, err := privacyapp.BuildPrivacyPreservingNetworkSummary(ctx, f.db, f.netID, privacyapp.DelayedSummaryOptions{
		DelayWindow: 24 * time.Hour,
		MinCohort:   5,
		ScopeSalt:   salt,
	}, fixedNow.Add(25*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if sumAfter.DelayedTradeCount != 2 || sumAfter.DelayedVolumeMinor != 1750 {
		t.Fatalf("after delay elapsed: count=%d vol=%d, want 2/1750", sumAfter.DelayedTradeCount, sumAfter.DelayedVolumeMinor)
	}

	// Confirm ZERO PII or raw network ID in JSON output.
	rawBytes, _ := json.Marshal(sumAfter)
	raw := string(rawBytes)
	for _, leak := range []string{
		f.netID, "alpha-coop", f.memA, f.memB, "Member Alpha Name", "alice@example.test",
		f.tradeID, "tx-recent-002", "acc-a", "acc-b",
	} {
		if strings.Contains(raw, leak) {
			t.Errorf("summary JSON leaked %q", leak)
		}
	}

	// Cohort suppression: require MinCohort=7 when only 6 active members exist.
	sumSupp, err := privacyapp.BuildPrivacyPreservingNetworkSummary(ctx, f.db, f.netID, privacyapp.DelayedSummaryOptions{
		DelayWindow: 24 * time.Hour,
		MinCohort:   7,
		ScopeSalt:   salt,
	}, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if !sumSupp.CohortSuppressed {
		t.Fatal("expected CohortSuppressed=true when cohort 6 < 7")
	}
	if sumSupp.ActiveMemberCohort != 0 || sumSupp.DelayedTradeCount != 0 || sumSupp.DelayedVolumeMinor != 0 ||
		sumSupp.OpenDisputeCount != 0 || sumSupp.AmountBuckets != nil || sumSupp.LedgerSeqAtCutoff != 0 {
		t.Fatalf("suppressed summary leaked metrics: %+v", sumSupp)
	}
}

func TestEphemeralMessagingForwardSecrecyAndExpiry(t *testing.T) {
	ctx := context.Background()
	f := newTestFixture(t)

	recPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	plaintext := []byte("meet at community hall at 18:00")
	m1, err := privacyapp.SendEncryptedMessage(ctx, f.db, privacyapp.SendMessageRequest{
		NetworkID:         f.netID,
		SenderMemberID:    f.memA,
		RecipientMemberID: f.memB,
		RecipientPubKey:   recPriv.PublicKey(),
		Plaintext:         plaintext,
		TTL:               1 * time.Hour,
	}, fixedNow)
	if err != nil {
		t.Fatalf("send m1: %v", err)
	}
	m2, err := privacyapp.SendEncryptedMessage(ctx, f.db, privacyapp.SendMessageRequest{
		NetworkID:         f.netID,
		SenderMemberID:    f.memA,
		RecipientMemberID: f.memB,
		RecipientPubKey:   recPriv.PublicKey(),
		Plaintext:         plaintext,
		TTL:               2 * time.Hour,
	}, fixedNow)
	if err != nil {
		t.Fatalf("send m2: %v", err)
	}

	// Distinct fresh ephemeral pubkeys, nonces, and ciphertexts per message.
	if m1.EphemeralPubHex == m2.EphemeralPubHex || m1.NonceHex == m2.NonceHex || m1.CiphertextB64 == m2.CiphertextB64 {
		t.Fatal("expected distinct ephemeral keys, nonces, and ciphertexts per message")
	}

	// Confirm ZERO plaintext stored in SQLite.
	var storedCT string
	if err := f.db.QueryRowContext(ctx, `SELECT ciphertext_b64 FROM encrypted_ephemeral_messages WHERE id = ?`, m1.ID).Scan(&storedCT); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedCT, "community hall") {
		t.Fatal("plaintext leaked into stored ciphertext column")
	}

	// Roundtrip decryption.
	got, err := privacyapp.DecryptEncryptedMessage(m1, recPriv, fixedNow.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("decrypt m1: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("decrypted plaintext = %q, want %q", got, plaintext)
	}

	// Wrong recipient key fails.
	if _, err := privacyapp.DecryptEncryptedMessage(m1, otherPriv, fixedNow); !errors.Is(err, privacyapp.ErrMessageDecryptionFailed) {
		t.Fatalf("expected ErrMessageDecryptionFailed for wrong key, got %v", err)
	}

	// Tampered ciphertext fails.
	tampered := *m1
	tampered.CiphertextB64 = tampered.CiphertextB64[:len(tampered.CiphertextB64)-4] + "AAAA"
	if _, err := privacyapp.DecryptEncryptedMessage(&tampered, recPriv, fixedNow); !errors.Is(err, privacyapp.ErrMessageDecryptionFailed) {
		t.Fatalf("expected ErrMessageDecryptionFailed for tampered ciphertext, got %v", err)
	}

	// Cross-network replay fails AAD verification.
	replayed := *m1
	replayed.NetworkID = f.netB
	if _, err := privacyapp.DecryptEncryptedMessage(&replayed, recPriv, fixedNow); !errors.Is(err, privacyapp.ErrAADVerificationFailed) {
		t.Fatalf("expected ErrAADVerificationFailed for cross-network replay, got %v", err)
	}

	// Cross-recipient replay fails AAD verification.
	replayedRec := *m1
	replayedRec.RecipientMemberID = f.memC
	if _, err := privacyapp.DecryptEncryptedMessage(&replayedRec, recPriv, fixedNow); !errors.Is(err, privacyapp.ErrAADVerificationFailed) {
		t.Fatalf("expected ErrAADVerificationFailed for cross-recipient replay, got %v", err)
	}

	// Expiration enforcement.
	if _, err := privacyapp.DecryptEncryptedMessage(m1, recPriv, fixedNow.Add(1*time.Hour)); !errors.Is(err, privacyapp.ErrMessageExpired) {
		t.Fatalf("expected ErrMessageExpired at expiry boundary, got %v", err)
	}

	// Listing unexpired messages at +90m hides m1 (1h TTL) and shows m2 (2h TTL).
	list, err := privacyapp.ListEncryptedMessagesForRecipient(ctx, f.db, f.netID, f.memB, fixedNow.Add(90*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != m2.ID {
		t.Fatalf("expected only m2 unexpired, got %+v", list)
	}

	// Deterministic purge deletes m1 and keeps m2.
	purged, err := privacyapp.PurgeExpiredMessages(ctx, f.db, fixedNow.Add(90*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if purged != 1 {
		t.Fatalf("purged = %d, want 1", purged)
	}
}

func TestRetentionEnforcementAndLedgerPreservation(t *testing.T) {
	ctx := context.Background()
	f := newTestFixture(t)

	oldMs := fixedNow.Add(-100 * 24 * time.Hour).UnixMilli()
	recentMs := fixedNow.Add(-5 * 24 * time.Hour).UnixMilli()

	// Seed expired + recent sessions, idempotency keys, ephemeral messages, and activity signals.
	recPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := privacyapp.SendEncryptedMessage(ctx, f.db, privacyapp.SendMessageRequest{
		NetworkID: f.netID, SenderMemberID: f.memA, RecipientMemberID: f.memB,
		RecipientPubKey: recPriv.PublicKey(), Plaintext: []byte("old-msg"),
	}, fixedNow.Add(-100*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := privacyapp.SendEncryptedMessage(ctx, f.db, privacyapp.SendMessageRequest{
		NetworkID: f.netID, SenderMemberID: f.memA, RecipientMemberID: f.memB,
		RecipientPubKey: recPriv.PublicKey(), Plaintext: []byte("new-msg"),
	}, fixedNow.Add(-5*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	seeds := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO sessions(id, person_id, created_at, last_seen_at, expires_at) VALUES ('s-old', 'p-a', ?, ?, ?)`, []any{oldMs - 1000, oldMs - 500, oldMs}},
		{`INSERT INTO sessions(id, person_id, created_at, last_seen_at, expires_at) VALUES ('s-new', 'p-a', ?, ?, ?)`, []any{recentMs, recentMs, fixedNow.Add(time.Hour).UnixMilli()}},
		{`INSERT INTO idempotency_keys(network_id, actor_id, operation, key, fingerprint, result_ref, created_at, expires_at) VALUES (?, ?, 'trade', 'k-old', 'fp1', 'r1', ?, ?)`, []any{f.netID, f.memA, oldMs - 1000, oldMs}},
		{`INSERT INTO idempotency_keys(network_id, actor_id, operation, key, fingerprint, result_ref, created_at, expires_at) VALUES (?, ?, 'trade', 'k-new', 'fp2', 'r2', ?, ?)`, []any{f.netID, f.memA, recentMs, fixedNow.Add(time.Hour).UnixMilli()}},
		// Resolved signal whose window ended -> prunable at 90d.
		{`INSERT INTO activity_signals(id, network_id, kind, member_id, period_start, window_ms, observed, threshold, raised_at) VALUES ('sig-old', ?, 'velocity', ?, ?, 3600000, 10, 5, ?)`, []any{f.netID, f.memA, oldMs - 3600000, oldMs - 1000}},
		{`UPDATE activity_signals SET resolved_at = ?, resolved_by = ?, outcome = 'no-action', resolution_reason = 'reviewed' WHERE id = 'sig-old'`, []any{oldMs, f.admin1}},
		// Resolved signal whose window ends AFTER cutoff -> must NOT be pruned (SEC-026).
		{`INSERT INTO activity_signals(id, network_id, kind, member_id, period_start, window_ms, observed, threshold, raised_at) VALUES ('sig-win', ?, 'velocity', ?, ?, ?, 10, 5, ?)`, []any{f.netID, f.memB, oldMs - 1000, int64(100 * 24 * 3600 * 1000), oldMs}},
		{`UPDATE activity_signals SET resolved_at = ?, resolved_by = ?, outcome = 'no-action', resolution_reason = 'reviewed' WHERE id = 'sig-win'`, []any{oldMs, f.admin1}},
		// Unresolved signal -> must NOT be pruned.
		{`INSERT INTO activity_signals(id, network_id, kind, member_id, period_start, window_ms, observed, threshold, raised_at) VALUES ('sig-open', ?, 'velocity', ?, ?, 3600000, 10, 5, ?)`, []any{f.netID, f.memC, oldMs - 3600000, oldMs - 1000}},
	}
	for _, s := range seeds {
		if _, err := f.db.ExecContext(ctx, s.q, s.args...); err != nil {
			t.Fatalf("seed %s: %v", s.q, err)
		}
	}

	// Validation refusals.
	if _, err := privacyapp.EnforceRetention(ctx, f.db, privacyapp.RetentionPolicy{DataClass: privacyapp.DataClassExpiredSessions, RetentionDays: 0}, "op-1", true, fixedNow); !errors.Is(err, privacyapp.ErrInvalidRetentionPolicy) {
		t.Fatalf("expected invalid retention policy for days=0, got %v", err)
	}
	if _, err := privacyapp.EnforceRetention(ctx, f.db, privacyapp.RetentionPolicy{DataClass: privacyapp.DataClassExpiredSessions, RetentionDays: 30}, "", true, fixedNow); !errors.Is(err, privacyapp.ErrInvalidRetentionPolicy) {
		t.Fatalf("expected invalid retention policy for empty operator, got %v", err)
	}
	if _, err := privacyapp.EnforceRetention(ctx, f.db, privacyapp.RetentionPolicy{NetworkID: f.netID, DataClass: privacyapp.DataClassExpiredSessions, RetentionDays: 30}, "op-1", true, fixedNow); !errors.Is(err, privacyapp.ErrNetworkScopeUnsupported) {
		t.Fatalf("expected ErrNetworkScopeUnsupported, got %v", err)
	}

	// Dry-run preview must not delete anything, and must log dry_run=1.
	dryRep, err := privacyapp.EnforceRetention(ctx, f.db, privacyapp.RetentionPolicy{
		NetworkID: f.netID, DataClass: privacyapp.DataClassEphemeralMessages, RetentionDays: 30,
	}, "op-1", true, fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	if !dryRep.DryRun || dryRep.RecordsPruned != 1 {
		t.Fatalf("unexpected dry-run report: %+v", dryRep)
	}
	var msgCount int
	_ = f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM encrypted_ephemeral_messages`).Scan(&msgCount)
	if msgCount != 2 {
		t.Fatalf("dry-run deleted rows: count=%d, want 2", msgCount)
	}

	// Real retention sweeps across all 4 data classes.
	classes := []struct {
		pol  privacyapp.RetentionPolicy
		want int64
	}{
		{privacyapp.RetentionPolicy{NetworkID: f.netID, DataClass: privacyapp.DataClassEphemeralMessages, RetentionDays: 30}, 1},
		{privacyapp.RetentionPolicy{DataClass: privacyapp.DataClassExpiredSessions, RetentionDays: 30}, 1},
		{privacyapp.RetentionPolicy{NetworkID: f.netID, DataClass: privacyapp.DataClassExpiredIdempotency, RetentionDays: 30}, 1},
		{privacyapp.RetentionPolicy{NetworkID: f.netID, DataClass: privacyapp.DataClassResolvedAbuseSignals, RetentionDays: 90}, 1},
	}
	for _, c := range classes {
		rep, err := privacyapp.EnforceRetention(ctx, f.db, c.pol, "op-1", false, fixedNow)
		if err != nil {
			t.Fatalf("EnforceRetention(%s): %v", c.pol.DataClass, err)
		}
		if rep.DryRun || rep.RecordsPruned != c.want {
			t.Fatalf("class %s: got %+v, want %d pruned", c.pol.DataClass, rep, c.want)
		}
	}

	// Confirm remaining signals preserve SEC-026 invariants (sig-win and sig-open kept).
	var sigCount int
	_ = f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM activity_signals`).Scan(&sigCount)
	if sigCount != 2 {
		t.Fatalf("activity_signals count = %d, want 2", sigCount)
	}

	// Confirm ledger & audit tables were untouched.
	var txCount, entryCount, auditCount, runCount int
	_ = f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM transactions`).Scan(&txCount)
	_ = f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entries`).Scan(&entryCount)
	_ = f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events`).Scan(&auditCount)
	_ = f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM retention_enforcement_runs`).Scan(&runCount)
	if txCount != 2 || entryCount != 4 || auditCount != 2 || runCount != 5 {
		t.Fatalf("unexpected counts: tx=%d entries=%d audit=%d runs=%d", txCount, entryCount, auditCount, runCount)
	}

	// Confirm append-only trigger on retention_enforcement_runs.
	if _, err := f.db.ExecContext(ctx, `DELETE FROM retention_enforcement_runs WHERE id = ?`, dryRep.RunID); err == nil {
		t.Fatal("expected retention_enforcement_runs DELETE to fail via append-only trigger")
	}
}

func TestBlindedWitnessQuorumRollbackAndEquivocation(t *testing.T) {
	ctx := context.Background()
	f := newTestFixture(t)
	salt := makeSeed(0x61)

	w1, err := disclosure.NewEd25519WitnessCosigner("witness-1", makeSeed(0x71))
	if err != nil {
		t.Fatal(err)
	}
	defer w1.Close()
	w2, err := disclosure.NewEd25519WitnessCosigner("witness-2", makeSeed(0x81))
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()
	w3, err := disclosure.NewEd25519WitnessCosigner("witness-3", makeSeed(0x91))
	if err != nil {
		t.Fatal(err)
	}
	defer w3.Close()

	coord, err := disclosure.NewQuorumWitnessCoordinator(privacyapp.DefaultWitnessQuorum, []disclosure.TrustedWitness{
		{WitnessID: w1.WitnessID(), PublicKey: w1.PublicKey()},
		{WitnessID: w2.WitnessID(), PublicKey: w2.PublicKey()},
		{WitnessID: w3.WitnessID(), PublicKey: w3.PublicKey()},
	})
	if err != nil {
		t.Fatal(err)
	}

	storePath := filepath.Join(t.TempDir(), "anchors.ndjson")
	anchorStore, err := disclosure.NewFileAnchorStore(storePath, coord, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Create blinded summary from live SQLite state.
	sum1, err := privacyapp.CreateBlindedWitnessSummary(ctx, f.db, f.netID, salt, 0, "", fixedNow)
	if err != nil {
		t.Fatalf("CreateBlindedWitnessSummary: %v", err)
	}
	sumJSON, _ := json.Marshal(sum1)
	raw := string(sumJSON)
	for _, secret := range []string{f.netID, "alpha-coop", f.memA, "Member Alpha Name", "250", "1500"} {
		if strings.Contains(raw, secret) {
			t.Errorf("witness summary leaked %q", secret)
		}
	}

	// 1-of-3 quorum must fail closed.
	if _, err := privacyapp.AnchorWithWitnessQuorum(ctx, sum1, coord, []disclosure.WitnessCosigner{w1}, anchorStore); !errors.Is(err, disclosure.ErrInsufficientQuorum) {
		t.Fatalf("expected ErrInsufficientQuorum for 1-of-3, got %v", err)
	}

	// 2-of-3 quorum succeeds.
	rec1, err := privacyapp.AnchorWithWitnessQuorum(ctx, sum1, coord, []disclosure.WitnessCosigner{w1, w2}, anchorStore)
	if err != nil {
		t.Fatalf("2-of-3 anchor failed: %v", err)
	}
	if len(rec1.Attestations) != 2 {
		t.Fatalf("attestations = %d, want 2", len(rec1.Attestations))
	}

	// Verify store succeeds for matching blinded scope, fails for unknown scope.
	hist, err := privacyapp.VerifyBlindedWitnessStore(ctx, storePath, coord, sum1.BlindedScopeID)
	if err != nil || len(hist) != 1 {
		t.Fatalf("VerifyBlindedWitnessStore: hist=%d err=%v", len(hist), err)
	}
	wrongScope := hex.EncodeToString(makeSeed(0xAA))
	if _, err := privacyapp.VerifyBlindedWitnessStore(ctx, storePath, coord, wrongScope); !errors.Is(err, privacyapp.ErrNoWitnessRecords) {
		t.Fatalf("expected ErrNoWitnessRecords for wrong scope, got %v", err)
	}

	// Rollback (ledger_seq 2 -> 1) must be rejected.
	rollbackSum := sum1
	rollbackSum.LedgerSeq = 1
	rollbackSum.StateRoot = strings.Repeat("c", 64)
	rollbackSum.CreatedAtMs = fixedNow.Add(time.Minute).UnixMilli()
	if _, err := privacyapp.AnchorWithWitnessQuorum(ctx, rollbackSum, coord, []disclosure.WitnessCosigner{w2, w3}, anchorStore); !errors.Is(err, disclosure.ErrRollbackDetected) {
		t.Fatalf("expected ErrRollbackDetected, got %v", err)
	}

	// Split-view equivocation (same ledger_seq=2, conflicting state_root) must be rejected.
	equivSum := sum1
	equivSum.StateRoot = strings.Repeat("d", 64)
	equivSum.CreatedAtMs = fixedNow.Add(time.Minute).UnixMilli()
	if _, err := privacyapp.AnchorWithWitnessQuorum(ctx, equivSum, coord, []disclosure.WitnessCosigner{w1, w3}, anchorStore); !errors.Is(err, disclosure.ErrEquivocationDetected) {
		t.Fatalf("expected ErrEquivocationDetected, got %v", err)
	}

	// Advancing ledger_seq=2 -> 3 succeeds.
	nextSum := sum1
	nextSum.LedgerSeq = 3
	nextSum.StateRoot = strings.Repeat("e", 64)
	nextSum.CreatedAtMs = fixedNow.Add(2 * time.Minute).UnixMilli()
	if _, err := privacyapp.AnchorWithWitnessQuorum(ctx, nextSum, coord, []disclosure.WitnessCosigner{w1, w3}, anchorStore); err != nil {
		t.Fatalf("advancing checkpoint failed: %v", err)
	}
	hist, err = privacyapp.VerifyBlindedWitnessStore(ctx, storePath, coord, sum1.BlindedScopeID)
	if err != nil || len(hist) != 2 {
		t.Fatalf("expected 2 verified records, got len=%d err=%v", len(hist), err)
	}
}
