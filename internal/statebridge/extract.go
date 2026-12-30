package statebridge

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

// DefaultInstanceID is used when ExtractOptions.InstanceID is left empty.
const DefaultInstanceID = "circula-local"

var (
	// ErrNetworkNotFound indicates no network matched the supplied id or slug.
	ErrNetworkNotFound = errors.New("statebridge: network not found")
	// ErrAmbiguousNetwork indicates multiple networks matched the filter.
	ErrAmbiguousNetwork = errors.New("statebridge: ambiguous network selector")
	// ErrInvalidOptions indicates invalid extraction or export options.
	ErrInvalidOptions = errors.New("statebridge: invalid options")
)

// ExtractOptions configures read-only extraction from SQLite.
type ExtractOptions struct {
	// InstanceID binds DomainContext to a specific Circula deployment.
	// Defaults to DefaultInstanceID if empty.
	InstanceID string
	// ProtocolVersion binds DomainContext to a canonical protocol version.
	// Defaults to statecommit.ProtocolVersionV1 if empty.
	ProtocolVersion string
	// AsOf evaluates unexpired pending trade reservations (DEC-035) and
	// temporary credit-limit overrides. Zero falls back to time.Now().UTC().
	AsOf time.Time
}

func (o ExtractOptions) normalized() ExtractOptions {
	if o.InstanceID == "" {
		o.InstanceID = DefaultInstanceID
	}
	if o.ProtocolVersion == "" {
		o.ProtocolVersion = statecommit.ProtocolVersionV1
	}
	if o.AsOf.IsZero() {
		o.AsOf = time.Now().UTC()
	} else {
		o.AsOf = o.AsOf.UTC()
	}
	return o
}

// DomainContext returns the canonical statecommit.DomainContext for netID.
func (o ExtractOptions) DomainContext(netID string) statecommit.DomainContext {
	n := o.normalized()
	return statecommit.DomainContext{
		ProtocolVersion: n.ProtocolVersion,
		InstanceID:      n.InstanceID,
		NetworkID:       netID,
	}
}

// NetworkInfo describes one network row extracted from SQLite.
type NetworkInfo struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	LedgerSeq     int64  `json:"ledger_seq"`
	CreatedAtMs   int64  `json:"created_at_ms"`
	PolicyVersion int    `json:"policy_version"`
}

// TransactionMeta holds operational fields not included in the strict
// verifyevidence.TransactionSnapshot schema, needed for DEC-035 reservations
// and interrupted-transaction checks.
type TransactionMeta struct {
	ID                string `json:"id"`
	CreatedBy         string `json:"created_by,omitempty"`
	ProposedAtUnixMs  int64  `json:"proposed_at_unix_ms"`
	ExpiresAtUnixMs   *int64 `json:"expires_at_unix_ms,omitempty"`
	CompletedAtSet    bool   `json:"completed_at_set"`
	CompletedAtUnixMs int64  `json:"completed_at_unix_ms,omitempty"`
	LedgerSeqSet      bool   `json:"ledger_seq_set"`
	LedgerSeq         int64  `json:"ledger_seq,omitempty"`
}

// AccountReservationSummary summarizes one account's independently
// reconstructed balance, cached balance, active limit, DEC-035 pending outgoing
// reservation, pending incoming obligations, and available credit capacity.
type AccountReservationSummary struct {
	AccountID            string `json:"account_id"`
	MemberID             string `json:"member_id,omitempty"`
	IsSystem             bool   `json:"is_system"`
	CachedBalance        int64  `json:"cached_balance"`
	ReconstructedBalance string `json:"reconstructed_balance"`
	BalanceMatches       bool   `json:"balance_matches"`
	LimitApplies         bool   `json:"limit_applies"`
	EffectiveLimit       int64  `json:"effective_limit"`
	ReservedOutgoing     string `json:"reserved_outgoing"`
	PendingIncoming      string `json:"pending_incoming"`
	AvailableCredit      string `json:"available_credit,omitempty"`
	OverLimitNow         bool   `json:"over_limit_now"`
	AsOfUnixMs           int64  `json:"as_of_unix_ms"`
}

// Anomaly describes a structural, conservation, witness, reservation, audit, or
// interrupted-transaction anomaly detected during untrusted-storage extraction
// or reconciliation.
type Anomaly struct {
	Code       string `json:"code"`
	Severity   string `json:"severity"` // "critical", "error", "warning"
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	Invariant  string `json:"invariant"`
	Message    string `json:"message"`
}

// ExtractedNetworkState holds everything read from a single consistent
// read-only SQLite snapshot transaction for one network.
type ExtractedNetworkState struct {
	Network          NetworkInfo                     `json:"network"`
	Context          statecommit.DomainContext       `json:"context"`
	AsOfUnixMs       int64                           `json:"as_of_unix_ms"`
	Snapshot         verifyevidence.LedgerSnapshot   `json:"snapshot"`
	CommitInput      statecommit.LedgerSnapshotInput `json:"commit_input"`
	TxMeta           map[string]TransactionMeta      `json:"tx_meta"`
	Reservations     []AccountReservationSummary     `json:"reservations"`
	OrphanSubjects   []string                        `json:"orphan_subjects,omitempty"`
	ExtractAnomalies []Anomaly                       `json:"extract_anomalies,omitempty"`
}

// ResolveNetworks lists networks ordered by ID. If filter is non-empty, only
// networks matching id or slug equal to filter are returned.
func ResolveNetworks(ctx context.Context, db *sql.DB, filter string) ([]NetworkInfo, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidOptions)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("statebridge: begin read-only tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT id, slug, name, status, ledger_seq, created_at
		FROM networks WHERE ?1 = '' OR id = ?1 OR slug = ?1 ORDER BY id`, filter)
	if err != nil {
		return nil, fmt.Errorf("statebridge: query networks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []NetworkInfo
	for rows.Next() {
		var n NetworkInfo
		if err := rows.Scan(&n.ID, &n.Slug, &n.Name, &n.Status, &n.LedgerSeq, &n.CreatedAtMs); err != nil {
			return nil, fmt.Errorf("statebridge: scan network: %w", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("statebridge: iterate networks: %w", err)
	}
	return out, nil
}

// ExtractNetworkSnapshot reads raw rows for the network matching networkRef
// (by id or slug) inside a single read-only SQLite snapshot transaction and
// constructs both verifyevidence.LedgerSnapshot and
// statecommit.LedgerSnapshotInput alongside exact big.Int balance reconstruction
// and DEC-035 reservation summaries. It never writes to SQLite.
func ExtractNetworkSnapshot(ctx context.Context, db *sql.DB, networkRef string, opts ExtractOptions) (*ExtractedNetworkState, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidOptions)
	}
	if strings.TrimSpace(networkRef) == "" {
		return nil, fmt.Errorf("%w: network id or slug is required", ErrInvalidOptions)
	}
	opts = opts.normalized()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("statebridge: begin read-only tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	netInfo, err := loadNetworkInfo(ctx, tx, networkRef)
	if err != nil {
		return nil, err
	}

	state := &ExtractedNetworkState{
		Network:    netInfo,
		Context:    opts.DomainContext(netInfo.ID),
		AsOfUnixMs: opts.AsOf.UnixMilli(),
		TxMeta:     map[string]TransactionMeta{},
	}

	// 1. network_policies
	policies, activePolicy, maxPolicyVer, polAnoms, err := loadPolicies(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}
	state.Network.PolicyVersion = maxPolicyVer
	state.ExtractAnomalies = append(state.ExtractAnomalies, polAnoms...)

	// 2. accounts
	accounts, commitAccounts, acctAnoms, err := loadAccounts(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}
	state.ExtractAnomalies = append(state.ExtractAnomalies, acctAnoms...)

	// 3. transactions
	txs, txMeta, err := loadTransactions(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}
	state.TxMeta = txMeta

	// 4. entries
	entries, commitEntries, err := loadEntries(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}

	// 5. posting_credit_checks (include any row referencing an entry of this network
	// even if its network_id column was tampered to point elsewhere).
	witnesses, witnessAnoms, err := loadCreditWitnesses(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}
	state.ExtractAnomalies = append(state.ExtractAnomalies, witnessAnoms...)

	// 6. audit_events + audit_subjects
	auditEvents, commitAudit, orphanSubjects, err := loadAuditEventsAndSubjects(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}
	state.OrphanSubjects = orphanSubjects

	// 7. audit_heads
	auditHead, err := loadAuditHead(ctx, tx, netInfo.ID)
	if err != nil {
		return nil, err
	}

	state.Snapshot = verifyevidence.LedgerSnapshot{
		SchemaVersion:    verifyevidence.EvidenceSchemaVersion,
		NetworkID:        netInfo.ID,
		NetworkLedgerSeq: netInfo.LedgerSeq,
		PolicyVersion:    maxPolicyVer,
		Policies:         policies,
		Accounts:         accounts,
		Transactions:     txs,
		Entries:          entries,
		CreditWitnesses:  witnesses,
		AuditEvents:      auditEvents,
		AuditHead:        auditHead,
	}

	state.CommitInput = statecommit.LedgerSnapshotInput{
		Context:   state.Context,
		LedgerSeq: netInfo.LedgerSeq,
		Accounts:  commitAccounts,
		Entries:   commitEntries,
		Audit:     commitAudit,
	}

	// Independently reconstruct balances from entries via exact math/big.Int
	// and compute DEC-035 reservation summaries.
	state.Reservations = computeReservations(accounts, txs, txMeta, entries, activePolicy, opts.AsOf)

	return state, nil
}

func loadNetworkInfo(ctx context.Context, tx *sql.Tx, ref string) (NetworkInfo, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, slug, name, status, ledger_seq, created_at
		FROM networks WHERE id = ?1 OR slug = ?1 ORDER BY id`, ref)
	if err != nil {
		return NetworkInfo{}, fmt.Errorf("statebridge: query network %q: %w", ref, err)
	}
	defer func() { _ = rows.Close() }()

	var matches []NetworkInfo
	for rows.Next() {
		var n NetworkInfo
		if err := rows.Scan(&n.ID, &n.Slug, &n.Name, &n.Status, &n.LedgerSeq, &n.CreatedAtMs); err != nil {
			return NetworkInfo{}, fmt.Errorf("statebridge: scan network %q: %w", ref, err)
		}
		matches = append(matches, n)
	}
	if err := rows.Err(); err != nil {
		return NetworkInfo{}, fmt.Errorf("statebridge: iterate network %q: %w", ref, err)
	}
	if len(matches) == 0 {
		return NetworkInfo{}, fmt.Errorf("%w: %q", ErrNetworkNotFound, ref)
	}
	if len(matches) > 1 {
		return NetworkInfo{}, fmt.Errorf("%w: %q matched %d networks", ErrAmbiguousNetwork, ref, len(matches))
	}
	return matches[0], nil
}

func loadPolicies(ctx context.Context, tx *sql.Tx, netID string) ([]verifyevidence.PolicySnapshot, domain.Policy, int, []Anomaly, error) {
	rows, err := tx.QueryContext(ctx, `SELECT version, policy_json, effective_at
		FROM network_policies WHERE network_id = ? ORDER BY version`, netID)
	if err != nil {
		return nil, domain.Policy{}, 0, nil, fmt.Errorf("statebridge: query network_policies: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []verifyevidence.PolicySnapshot
	var anoms []Anomaly
	active := domain.DefaultPolicy()
	maxVer := 0
	for rows.Next() {
		var version int
		var policyJSON string
		var effectiveAt int64
		if err := rows.Scan(&version, &policyJSON, &effectiveAt); err != nil {
			return nil, domain.Policy{}, 0, nil, fmt.Errorf("statebridge: scan network_policies: %w", err)
		}
		pol, pErr := parsePolicyJSON(policyJSON)
		if pErr != nil {
			anoms = append(anoms, Anomaly{
				Code:       "E_POLICY_CORRUPT",
				Severity:   "critical",
				EntityType: "policy",
				EntityID:   fmt.Sprintf("%s:v%d", netID, version),
				Invariant:  "DOM-030",
				Message:    fmt.Sprintf("policy version %d json is invalid: %v", version, pErr),
			})
			// Preserve an out-of-range marker so downstream verification fails closed.
			out = append(out, verifyevidence.PolicySnapshot{
				Version:            version,
				DefaultCreditLimit: -1,
				EffectiveAtUnixMs:  effectiveAt,
			})
			if version > maxVer {
				maxVer = version
			}
			continue
		}
		out = append(out, verifyevidence.PolicySnapshot{
			Version:              version,
			Decimals:             pol.Decimals,
			DefaultCreditLimit:   pol.DefaultCreditLimit,
			MaxTxAmount:          pol.MaxTxAmount,
			SignupGrant:          pol.SignupGrant,
			DualControlThreshold: pol.DualControlThreshold,
			EffectiveAtUnixMs:    effectiveAt,
		})
		if version >= maxVer {
			maxVer = version
			active = pol
		}
	}
	if err := rows.Err(); err != nil {
		return nil, domain.Policy{}, 0, nil, fmt.Errorf("statebridge: iterate network_policies: %w", err)
	}
	return out, active, maxVer, anoms, nil
}

func parsePolicyJSON(raw string) (domain.Policy, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return domain.Policy{}, err
	}
	if fields == nil {
		return domain.Policy{}, errors.New("policy_json must be a JSON object")
	}
	for name, val := range fields {
		if strings.EqualFold(name, "default_credit_limit") && bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
			return domain.Policy{}, errors.New("default_credit_limit must not be null")
		}
	}
	pol := domain.DefaultPolicy()
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		return domain.Policy{}, err
	}
	return pol, nil
}

func loadAccounts(ctx context.Context, tx *sql.Tx, netID string) ([]verifyevidence.AccountSnapshot, []statecommit.AccountState, []Anomaly, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, network_id, COALESCE(member_id,''), is_system, balance, limit_override, limit_override_until
		FROM accounts WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("statebridge: query accounts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var snaps []verifyevidence.AccountSnapshot
	var commits []statecommit.AccountState
	var anoms []Anomaly
	for rows.Next() {
		var a verifyevidence.AccountSnapshot
		var sys int
		var lim, until sql.NullInt64
		if err := rows.Scan(&a.ID, &a.NetworkID, &a.MemberID, &sys, &a.Balance, &lim, &until); err != nil {
			return nil, nil, nil, fmt.Errorf("statebridge: scan account: %w", err)
		}
		if sys != 0 && sys != 1 {
			anoms = append(anoms, Anomaly{
				Code:       "E_ACCOUNT_INVALID_SYSTEM_FLAG",
				Severity:   "critical",
				EntityType: "account",
				EntityID:   a.ID,
				Invariant:  "DOM-026",
				Message:    fmt.Sprintf("account %s has invalid is_system value %d", a.ID, sys),
			})
		}
		a.IsSystem = sys == 1
		if lim.Valid {
			v := lim.Int64
			a.LimitOverride = &v
		}
		if until.Valid {
			v := until.Int64
			a.LimitOverrideUntilUnixMs = &v
		}
		snaps = append(snaps, a)
		commits = append(commits, statecommit.AccountState{
			AccountID: a.ID,
			IsSystem:  a.IsSystem,
			Balance:   a.Balance,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("statebridge: iterate accounts: %w", err)
	}
	return snaps, commits, anoms, nil
}

func loadTransactions(ctx context.Context, tx *sql.Tx, netID string) ([]verifyevidence.TransactionSnapshot, map[string]TransactionMeta, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, network_id, kind, status, payer_account_id, payee_account_id,
		amount, COALESCE(original_tx_id,''), COALESCE(created_by,''), reversed_total, proposed_at, expires_at, completed_at, ledger_seq
		FROM transactions WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return nil, nil, fmt.Errorf("statebridge: query transactions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []verifyevidence.TransactionSnapshot
	meta := make(map[string]TransactionMeta)
	for rows.Next() {
		var t verifyevidence.TransactionSnapshot
		var createdBy string
		var proposedAt int64
		var expiresAt, completedAt, ledgerSeq sql.NullInt64
		if err := rows.Scan(&t.ID, &t.NetworkID, &t.Kind, &t.Status, &t.PayerAccountID, &t.PayeeAccountID,
			&t.Amount, &t.OriginalTxID, &createdBy, &t.ReversedTotal, &proposedAt, &expiresAt, &completedAt, &ledgerSeq); err != nil {
			return nil, nil, fmt.Errorf("statebridge: scan transaction: %w", err)
		}
		m := TransactionMeta{
			ID:               t.ID,
			CreatedBy:        createdBy,
			ProposedAtUnixMs: proposedAt,
			CompletedAtSet:   completedAt.Valid,
			LedgerSeqSet:     ledgerSeq.Valid,
		}
		if expiresAt.Valid {
			v := expiresAt.Int64
			m.ExpiresAtUnixMs = &v
		}
		if completedAt.Valid {
			v := completedAt.Int64
			t.CompletedAtUnixMs = &v
			m.CompletedAtUnixMs = v
		}
		if ledgerSeq.Valid {
			t.LedgerSeq = ledgerSeq.Int64
			m.LedgerSeq = ledgerSeq.Int64
		}
		out = append(out, t)
		meta[t.ID] = m
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("statebridge: iterate transactions: %w", err)
	}
	return out, meta, nil
}

func loadEntries(ctx context.Context, tx *sql.Tx, netID string) ([]verifyevidence.EntrySnapshot, []statecommit.EntryRecord, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, network_id, tx_id, account_id, amount, ledger_seq, posted_at
		FROM entries WHERE network_id = ? ORDER BY ledger_seq, tx_id, id`, netID)
	if err != nil {
		return nil, nil, fmt.Errorf("statebridge: query entries: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var snaps []verifyevidence.EntrySnapshot
	var commits []statecommit.EntryRecord
	for rows.Next() {
		var e verifyevidence.EntrySnapshot
		if err := rows.Scan(&e.ID, &e.NetworkID, &e.TxID, &e.AccountID, &e.Amount, &e.LedgerSeq, &e.PostedAtUnixMs); err != nil {
			return nil, nil, fmt.Errorf("statebridge: scan entry: %w", err)
		}
		snaps = append(snaps, e)
		commits = append(commits, statecommit.EntryRecord{
			EntryID:    e.ID,
			TxID:       e.TxID,
			AccountID:  e.AccountID,
			LedgerSeq:  e.LedgerSeq,
			Amount:     e.Amount,
			PostedAtMs: e.PostedAtUnixMs,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("statebridge: iterate entries: %w", err)
	}
	return snaps, commits, nil
}

func loadCreditWitnesses(ctx context.Context, tx *sql.Tx, netID string) ([]verifyevidence.CreditWitnessSnapshot, []Anomaly, error) {
	rows, err := tx.QueryContext(ctx, `SELECT w.entry_id, w.network_id, w.legacy_unverified, w.checked_at,
		w.policy_version, w.balance_before, w.is_system, w.limit_override, w.limit_override_until, w.effective_limit
		FROM posting_credit_checks w
		WHERE w.network_id = ?1 OR w.entry_id IN (SELECT id FROM entries WHERE network_id = ?1)
		ORDER BY w.entry_id`, netID)
	if err != nil {
		return nil, nil, fmt.Errorf("statebridge: query posting_credit_checks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []verifyevidence.CreditWitnessSnapshot
	var anoms []Anomaly
	for rows.Next() {
		var w verifyevidence.CreditWitnessSnapshot
		var legacy int
		var checked, polVer, balBefore, isSys, limOverride, limUntil, effLim sql.NullInt64
		if err := rows.Scan(&w.EntryID, &w.NetworkID, &legacy, &checked, &polVer, &balBefore, &isSys, &limOverride, &limUntil, &effLim); err != nil {
			return nil, nil, fmt.Errorf("statebridge: scan posting_credit_checks: %w", err)
		}
		if legacy != 0 && legacy != 1 {
			anoms = append(anoms, Anomaly{
				Code:       "E_CREDIT_WITNESS_INVALID",
				Severity:   "critical",
				EntityType: "credit_witness",
				EntityID:   w.EntryID,
				Invariant:  "LED-5",
				Message:    fmt.Sprintf("credit witness %s has invalid legacy_unverified=%d", w.EntryID, legacy),
			})
		}
		w.LegacyUnverified = legacy == 1
		if checked.Valid {
			v := checked.Int64
			w.CheckedAtUnixMs = &v
		}
		if polVer.Valid {
			v := int(polVer.Int64)
			if int64(v) != polVer.Int64 {
				anoms = append(anoms, Anomaly{
					Code:       "E_CREDIT_WITNESS_INVALID",
					Severity:   "critical",
					EntityType: "credit_witness",
					EntityID:   w.EntryID,
					Invariant:  "LED-5",
					Message:    fmt.Sprintf("credit witness %s policy_version overflows int", w.EntryID),
				})
			}
			w.PolicyVersion = &v
		}
		if balBefore.Valid {
			v := balBefore.Int64
			w.BalanceBefore = &v
		}
		if isSys.Valid {
			if isSys.Int64 != 0 && isSys.Int64 != 1 {
				anoms = append(anoms, Anomaly{
					Code:       "E_CREDIT_WITNESS_INVALID",
					Severity:   "critical",
					EntityType: "credit_witness",
					EntityID:   w.EntryID,
					Invariant:  "LED-5",
					Message:    fmt.Sprintf("credit witness %s has invalid is_system=%d", w.EntryID, isSys.Int64),
				})
			}
			v := isSys.Int64 == 1
			w.IsSystem = &v
		}
		if limOverride.Valid {
			v := limOverride.Int64
			w.LimitOverride = &v
		}
		if limUntil.Valid {
			v := limUntil.Int64
			w.LimitOverrideUntilUnixMs = &v
		}
		if effLim.Valid {
			v := effLim.Int64
			w.EffectiveLimit = &v
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("statebridge: iterate posting_credit_checks: %w", err)
	}
	return out, anoms, nil
}

func loadAuditEventsAndSubjects(ctx context.Context, tx *sql.Tx, netID string) ([]verifyevidence.AuditEventSnapshot, []statecommit.AuditAnchorPoint, []string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, network_id, seq, occurred_at, actor_type, actor_id, action,
		target_type, target_id, request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash
		FROM audit_events WHERE network_id = ? ORDER BY seq`, netID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("statebridge: query audit_events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var events []verifyevidence.AuditEventSnapshot
	var points []statecommit.AuditAnchorPoint
	idxByID := make(map[string]int)
	for rows.Next() {
		var ev verifyevidence.AuditEventSnapshot
		if err := rows.Scan(&ev.ID, &ev.NetworkID, &ev.Seq, &ev.OccurredAtUnixMs, &ev.ActorType, &ev.ActorID,
			&ev.Action, &ev.TargetType, &ev.TargetID, &ev.RequestID, &ev.IdemRef,
			&ev.SummaryBefore, &ev.SummaryAfter, &ev.Reason, &ev.PrevHash, &ev.Hash); err != nil {
			return nil, nil, nil, fmt.Errorf("statebridge: scan audit_event: %w", err)
		}
		idxByID[ev.ID] = len(events)
		events = append(events, ev)
		points = append(points, statecommit.AuditAnchorPoint{
			Seq:  ev.Seq,
			Hash: ev.Hash,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("statebridge: iterate audit_events: %w", err)
	}

	srows, err := tx.QueryContext(ctx, `SELECT audit_id, member_id FROM audit_subjects
		WHERE network_id = ?1 OR audit_id IN (SELECT id FROM audit_events WHERE network_id = ?1)
		ORDER BY audit_id, member_id`, netID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("statebridge: query audit_subjects: %w", err)
	}
	defer func() { _ = srows.Close() }()

	var orphanSubjects []string
	for srows.Next() {
		var auditID, memberID string
		if err := srows.Scan(&auditID, &memberID); err != nil {
			return nil, nil, nil, fmt.Errorf("statebridge: scan audit_subjects: %w", err)
		}
		idx, ok := idxByID[auditID]
		if !ok {
			orphanSubjects = append(orphanSubjects, fmt.Sprintf("%s:%s", auditID, memberID))
			continue
		}
		events[idx].SubjectIDs = append(events[idx].SubjectIDs, memberID)
	}
	if err := srows.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("statebridge: iterate audit_subjects: %w", err)
	}
	return events, points, orphanSubjects, nil
}

func loadAuditHead(ctx context.Context, tx *sql.Tx, netID string) (*verifyevidence.AuditHeadSnapshot, error) {
	var h verifyevidence.AuditHeadSnapshot
	err := tx.QueryRowContext(ctx, `SELECT network_id, seq, hash FROM audit_heads WHERE network_id = ?`, netID).
		Scan(&h.NetworkID, &h.Seq, &h.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("statebridge: query audit_heads: %w", err)
	}
	return &h, nil
}

// computeReservations independently reconstructs every account balance from
// entries using exact math/big.Int and calculates DEC-035 pending outgoing
// reservations (only unexpired payer-proposed trades reserve credit!) and
// pending incoming obligations.
func computeReservations(
	accounts []verifyevidence.AccountSnapshot,
	txs []verifyevidence.TransactionSnapshot,
	txMeta map[string]TransactionMeta,
	entries []verifyevidence.EntrySnapshot,
	activePolicy domain.Policy,
	asOf time.Time,
) []AccountReservationSummary {
	asOfMs := asOf.UTC().UnixMilli()

	// Exact big.Int balance reconstruction from entries.
	reconstructed := make(map[string]*big.Int, len(accounts))
	memberByAcct := make(map[string]string, len(accounts))
	for _, a := range accounts {
		reconstructed[a.ID] = new(big.Int)
		memberByAcct[a.ID] = a.MemberID
	}
	var tmp big.Int
	for _, e := range entries {
		sum := reconstructed[e.AccountID]
		if sum == nil {
			sum = new(big.Int)
			reconstructed[e.AccountID] = sum
		}
		sum.Add(sum, tmp.SetInt64(e.Amount))
	}

	// DEC-035: only payer-proposed unexpired trades reserve outgoing credit.
	reservedOut := make(map[string]*big.Int, len(accounts))
	pendingIn := make(map[string]*big.Int, len(accounts))
	for _, t := range txs {
		if t.Status != string(domain.TxProposed) || t.Kind != string(domain.KindTrade) {
			continue
		}
		m, ok := txMeta[t.ID]
		if !ok || m.ExpiresAtUnixMs == nil || *m.ExpiresAtUnixMs <= asOfMs {
			continue
		}
		amt := big.NewInt(t.Amount)
		payerMember := memberByAcct[t.PayerAccountID]
		if payerMember != "" && m.CreatedBy == payerMember {
			r := reservedOut[t.PayerAccountID]
			if r == nil {
				r = new(big.Int)
				reservedOut[t.PayerAccountID] = r
			}
			r.Add(r, amt)
		}
		p := pendingIn[t.PayeeAccountID]
		if p == nil {
			p = new(big.Int)
			pendingIn[t.PayeeAccountID] = p
		}
		p.Add(p, amt)
	}

	sortedAccts := slices.Clone(accounts)
	slices.SortFunc(sortedAccts, func(a, b verifyevidence.AccountSnapshot) int {
		return cmp.Compare(a.ID, b.ID)
	})

	out := make([]AccountReservationSummary, 0, len(sortedAccts))
	for _, a := range sortedAccts {
		rec := reconstructed[a.ID]
		if rec == nil {
			rec = new(big.Int)
		}
		resOut := reservedOut[a.ID]
		if resOut == nil {
			resOut = new(big.Int)
		}
		pendIn := pendingIn[a.ID]
		if pendIn == nil {
			pendIn = new(big.Int)
		}
		matches := big.NewInt(a.Balance).Cmp(rec) == 0

		summary := AccountReservationSummary{
			AccountID:            a.ID,
			MemberID:             a.MemberID,
			IsSystem:             a.IsSystem,
			CachedBalance:        a.Balance,
			ReconstructedBalance: rec.String(),
			BalanceMatches:       matches,
			LimitApplies:         !a.IsSystem,
			ReservedOutgoing:     resOut.String(),
			PendingIncoming:      pendIn.String(),
			AsOfUnixMs:           asOfMs,
		}
		if !a.IsSystem {
			var overrideUntil *time.Time
			if a.LimitOverrideUntilUnixMs != nil {
				t := time.UnixMilli(*a.LimitOverrideUntilUnixMs).UTC()
				overrideUntil = &t
			}
			domAcct := domain.Account{
				LimitOverride:        a.LimitOverride,
				LimitOverrideExpires: overrideUntil,
			}
			effLimit := domAcct.EffectiveLimit(activePolicy.DefaultCreditLimit, asOf.UTC())
			summary.EffectiveLimit = effLimit
			// available_credit = reconstructed_balance + effective_limit - reserved_outgoing
			avail := new(big.Int).Add(rec, big.NewInt(effLimit))
			avail.Sub(avail, resOut)
			summary.AvailableCredit = avail.String()
			summary.OverLimitNow = avail.Sign() < 0
		}
		out = append(out, summary)
	}
	return out
}
