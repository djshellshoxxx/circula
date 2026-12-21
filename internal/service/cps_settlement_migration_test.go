package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
	"github.com/djshellshoxxx/circula/internal/store"
	tu "github.com/djshellshoxxx/circula/internal/testutil"
)

type settlementProjection struct {
	Sequence   int64           `json:"ledger_seq"`
	Status     domain.TxStatus `json:"posted_status"`
	Payer      int64           `json:"payer_balance_minor,string"`
	Payee      int64           `json:"payee_balance_minor,string"`
	Reserved   int64           `json:"payer_reserved_minor,string"`
	Entries    int             `json:"entries"`
	Unverified int64           `json:"legacy_unverified_debits"`
	Witnessed  int64           `json:"witnessed_debits"`
}

type settlementMigrationTrace struct {
	Schema            int                  `json:"source_schema"`
	DefaultLimit      int64                `json:"default_credit_limit_minor,string"`
	LegacyAmount      int64                `json:"legacy_amount_minor,string"`
	ForwardAmount     int64                `json:"forward_amount_minor,string"`
	ProposedAt        int64                `json:"proposal_tick_ms"`
	LegacyAcceptedAt  int64                `json:"legacy_accept_tick_ms"`
	ForwardAcceptedAt int64                `json:"forward_accept_tick_ms"`
	ExpiresAt         int64                `json:"proposal_expires_tick_ms"`
	RetryTTL          int64                `json:"retry_lifetime_ms"`
	Migrated          settlementProjection `json:"migrated"`
	Settled           settlementProjection `json:"settled"`
}

type settlementClock time.Time

func (c settlementClock) Now() time.Time { return time.Time(c) }

const (
	legacySettlementID  = "018f0000-0000-7000-8000-000000000001"
	forwardSettlementID = "018f0000-0000-7000-8000-000000000002"
)

// Build the old schema with immutable rows that predate posting_credit_checks.
// Only the backward-readable data format is synthesized; all reads, retries,
// forward posting and migration run through the production adapter.
func seedLegacySettlement(t *testing.T, ctx context.Context, st *store.SQLite, trace settlementMigrationTrace) {
	t.Helper()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := st.DB().ExecContext(ctx, q, args...)
		noErr(t, err)
	}
	policy := domain.DefaultPolicy()
	policy.DefaultCreditLimit = trace.DefaultLimit
	body := tu.Must(json.Marshal(policy))
	exec(`INSERT INTO persons(id,login,password_hash,created_at) VALUES ('payer','payer','unused',?),('payee','payee','unused',?)`, trace.ProposedAt, trace.ProposedAt)
	exec(`INSERT INTO networks(id,name,slug,status,ledger_seq,created_at) VALUES ('network','Settlement','settlement','active',1,?)`, trace.ProposedAt)
	exec(`INSERT INTO network_policies(network_id,version,policy_json,effective_at) VALUES ('network',1,?,?)`, string(body), trace.ProposedAt)
	exec(`INSERT INTO members(id,network_id,person_id,display_name,status,join_method,joined_at) VALUES
	 ('payer-member','network','payer','Payer','active','invitation',?),('payee-member','network','payee','Payee','active','invitation',?)`, trace.ProposedAt, trace.ProposedAt)
	exec(`INSERT INTO role_assignments(id,network_id,member_id,role,granted_at) VALUES ('admin','network','payer-member','admin',?)`, trace.ProposedAt)
	exec(`INSERT INTO accounts(id,network_id,member_id,is_system,balance) VALUES
	 ('payer-account','network','payer-member',0,?),('payee-account','network','payee-member',0,?),('system-account','network',NULL,1,0)`, -trace.LegacyAmount, trace.LegacyAmount)
	for _, proposal := range []struct {
		id     string
		amount int64
	}{{legacySettlementID, trace.LegacyAmount}, {forwardSettlementID, trace.ForwardAmount}} {
		exec(`INSERT INTO transactions(id,network_id,kind,status,payer_account_id,payee_account_id,amount,created_by,proposed_at,expires_at)
		 VALUES (?,'network','trade','proposed','payer-account','payee-account',?,'payer-member',?,?)`,
			proposal.id, proposal.amount, trace.ProposedAt, trace.ExpiresAt)
	}
	exec(`INSERT INTO entries(id,network_id,tx_id,account_id,amount,ledger_seq,posted_at)
	 VALUES ('legacy-debit','network',?,'payer-account',?,1,?),('legacy-credit','network',?,'payee-account',?,1,?)`,
		legacySettlementID, -trace.LegacyAmount, trace.LegacyAcceptedAt, legacySettlementID, trace.LegacyAmount, trace.LegacyAcceptedAt)
	accepted := time.UnixMilli(trace.LegacyAcceptedAt).UTC()
	deadline := accepted.AddDate(0, 0, policy.DisputeWindowDays)
	exec(`UPDATE transactions SET status='completed', accepted_by='payee-member', completed_at=?, ledger_seq=1,
	 dispute_deadline_at=?, dispute_policy_version=1 WHERE id=?`, trace.LegacyAcceptedAt, deadline.UnixMilli(), legacySettlementID)
	exec(`INSERT INTO transaction_status_events(id,network_id,tx_id,from_status,to_status,actor_id,occurred_at)
	 VALUES ('legacy-status','network',?,'proposed','completed','payee-member',?)`, legacySettlementID, trace.LegacyAcceptedAt)
	// This is the previously stored representation of an acceptance command.
	fp := sha256.Sum256([]byte(`{"TxID":"` + legacySettlementID + `"}`))
	ev := &domain.AuditEvent{ID: "legacy-audit", NetworkID: "network", Seq: 1, OccurredAt: accepted,
		ActorType: domain.ActorMember, ActorID: "payee-member", Action: domain.ActTxCompleted,
		TargetType: "transaction", TargetID: legacySettlementID, SubjectIDs: []string{"payer-member", "payee-member"}}
	ev.Hash = service.AuditHash(ev)
	noErr(t, st.Update(ctx, func(tx store.Tx) error {
		if err := tx.InsertAudit(ev); err != nil {
			return err
		}
		return tx.PutIdem(store.IdemRecord{NetworkID: "network", ActorID: "payee", Operation: "tx.accept",
			Key: "accept-legacy", Fingerprint: hex.EncodeToString(fp[:]), ResultRef: legacySettlementID,
			CreatedAt: accepted, ExpiresAt: accepted.Add(time.Duration(trace.RetryTTL) * time.Millisecond)})
	}))
}

func TestCPSSettlementMigrationCompatibility(t *testing.T) {
	ctx := context.Background()
	raw := tu.Must(os.ReadFile("../../docs/protocols/settlement-compatibility-vectors.json"))
	var trace settlementMigrationTrace
	noErr(t, json.Unmarshal(raw, &trace))
	path := filepath.Join(t.TempDir(), "settlement.db")
	st := tu.Must(store.OpenAtVersion(ctx, path, trace.Schema))
	seedLegacySettlement(t, ctx, st, trace)
	legacy := tu.Snapshot(t, st.DB())
	noErr(t, st.Close())

	payer := domain.Actor{PersonID: "payer", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	payee := domain.Actor{PersonID: "payee", Scopes: []domain.Scope{domain.ScopeRead, domain.ScopeWrite}}
	clock := settlementClock(time.UnixMilli(trace.ForwardAcceptedAt).UTC())
	published := 0
	var svc *service.Service
	reopen := func() {
		t.Helper()
		st = tu.Must(store.Open(ctx, path))
		opened := st
		t.Cleanup(func() { _ = opened.Close() })
		st.SetAuditSink(func(*domain.AuditEvent) { published++ })
		svc = tu.Must(service.New(st, service.Config{Clock: clock}))
	}
	reopen()
	if v := tu.Must(store.AppliedVersion(ctx, st.DB())); v != store.SchemaVersion() {
		t.Fatalf("upgraded schema = %d, want %d", v, store.SchemaVersion())
	}
	migrated := tu.Snapshot(t, st.DB())
	for _, table := range []string{"transactions", "entries", "accounts", "transaction_status_events",
		"audit_events", "audit_heads", "audit_subjects", "idempotency_keys"} {
		if legacy.Tables[table] == "" || migrated.Tables[table] != legacy.Tables[table] {
			t.Errorf("migration changed pre-existing %s rows", table)
		}
	}
	accept := func(id, key string) (*domain.Transaction, error) {
		return svc.AcceptTransaction(ctx, payee, "network", service.TxRef{TxID: id, IdempotencyKey: key})
	}
	project := func(tx *domain.Transaction, want settlementProjection) {
		t.Helper()
		rep := tu.Must(svc.VerifyLedger(ctx, payer, "network"))
		if !rep.OK || rep.LedgerSeq != want.Sequence || rep.HistoricalLimits == nil || rep.HistoricalLimits.Status != "partial" {
			t.Fatalf("ledger verification failed: %+v", rep)
		}
		pa := tu.Must(svc.GetBalance(ctx, payer, "network"))
		pb := tu.Must(svc.GetBalance(ctx, payee, "network"))
		got := settlementProjection{
			Sequence: tx.LedgerSeq, Status: tx.Status, Payer: pa.Balance, Payee: pb.Balance, Reserved: pa.ReservedOutgoing,
			Entries:    countRows(t, &tu.Env{Store: st}, "entries"),
			Unverified: rep.HistoricalLimits.LegacyUnverifiedDebits, Witnessed: rep.HistoricalLimits.CheckedDebits,
		}
		if got != want {
			t.Fatalf("settlement projection = %+v, want %+v", got, want)
		}
	}

	old := tu.Must(accept(legacySettlementID, "accept-legacy"))
	if old.ID != legacySettlementID || old.Amount != trace.LegacyAmount || old.CompletedAt == nil || old.CompletedAt.UnixMilli() != trace.LegacyAcceptedAt {
		t.Fatalf("migration changed the prior receipt: %+v", old)
	}
	project(old, trace.Migrated)
	_, err := svc.AcceptTransaction(ctx, domain.Actor{PersonID: payee.PersonID, Scopes: []domain.Scope{domain.ScopeRead}},
		"network", service.TxRef{TxID: legacySettlementID, IdempotencyKey: "accept-legacy"})
	if domain.CodeOf(err) != domain.CodeForbidden {
		t.Fatalf("legacy replay bypassed current write scope: %v", err)
	}
	_, err = accept(forwardSettlementID, "accept-legacy")
	if domain.CodeOf(err) != domain.CodeKeyReused {
		t.Fatalf("migration lost the original request binding: %v", err)
	}
	if changes := migrated.Changed(tu.Snapshot(t, st.DB())); len(changes) != 0 || published != 0 {
		t.Fatalf("legacy replay or key collision changed tables %v, published %d", changes, published)
	}

	fresh := tu.Must(accept(forwardSettlementID, "accept-forward"))
	if fresh.ID != forwardSettlementID || fresh.Amount != trace.ForwardAmount || published != 1 {
		t.Fatalf("forward settlement receipt = %+v, published %d", fresh, published)
	}
	project(fresh, trace.Settled)
	committed := tu.Snapshot(t, st.DB())
	noErr(t, st.Close())
	reopen()
	if replay := tu.Must(accept(forwardSettlementID, "accept-forward")); !reflect.DeepEqual(fresh, replay) {
		t.Fatalf("reopened receipt differs: got %+v, want %+v", replay, fresh)
	}
	project(fresh, trace.Settled)
	if changes := committed.Changed(tu.Snapshot(t, st.DB())); len(changes) != 0 || published != 1 {
		t.Fatalf("reopened replay changed tables %v, published %d", changes, published)
	}

	// An unsupported future history must be refused at the same store boundary.
	_, err = st.DB().ExecContext(ctx, `INSERT INTO schema_migrations(version,name,applied_at) VALUES (?,'future',0)`, store.SchemaVersion()+1)
	noErr(t, err)
	noErr(t, st.Close())
	unsupported, err := store.Open(ctx, path)
	if unsupported != nil {
		_ = unsupported.Close()
	}
	if err == nil || !strings.Contains(err.Error(), "is newer than this binary") {
		t.Fatalf("unsupported schema must be refused: %v", err)
	}
}
