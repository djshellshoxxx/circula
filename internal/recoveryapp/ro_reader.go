package recoveryapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/djshellshoxxx/circula/internal/repository"
	"github.com/djshellshoxxx/circula/internal/store"
)

const (
	maxJSONBundleBytes = 16 << 20
	dbLockFileSuffix   = ".lock"
)

// readOnlyDB wraps a single pinned read-only SQLite connection with
// PRAGMA query_only = ON so inspection never writes or checkpoints WAL.
type readOnlyDB struct {
	db   *sql.DB
	conn *sql.Conn
}

func openReadOnlyDB(ctx context.Context, path string) (*readOnlyDB, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("recoveryapp: refusing symlinked database %s", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("recoveryapp: database %s is not a regular file", filepath.Base(path))
	}
	db, err := store.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("recoveryapp: connect read-only %s: %w", filepath.Base(path), err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("recoveryapp: set query_only on %s: %w", filepath.Base(path), err)
	}
	return &readOnlyDB{db: db, conn: conn}, nil
}

func (r *readOnlyDB) Close() error {
	if r == nil {
		return nil
	}
	var err1, err2 error
	if r.conn != nil {
		err1 = r.conn.Close()
	}
	if r.db != nil {
		err2 = r.db.Close()
	}
	return errors.Join(err1, err2)
}

func (r *readOnlyDB) tableExists(ctx context.Context, table string) (bool, error) {
	var n int
	if err := r.conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil {
		return false, fmt.Errorf("recoveryapp: check table %s: %w", table, err)
	}
	return n > 0, nil
}

func (r *readOnlyDB) integrityCheck(ctx context.Context) (string, bool, error) {
	rows, err := r.conn.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return "", false, fmt.Errorf("recoveryapp: PRAGMA integrity_check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	count := 0
	first := ""
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", false, fmt.Errorf("recoveryapp: scan integrity_check: %w", err)
		}
		if count == 0 {
			first = line
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return "", false, fmt.Errorf("recoveryapp: integrity_check rows: %w", err)
	}
	return first, count == 1 && first == "ok", nil
}

func (r *readOnlyDB) foreignKeyViolations(ctx context.Context) (int64, error) {
	rows, err := r.conn.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return 0, fmt.Errorf("recoveryapp: PRAGMA foreign_key_check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var count int64
	for rows.Next() {
		var tbl, rowid, parent, fkid sql.NullString
		if err := rows.Scan(&tbl, &rowid, &parent, &fkid); err != nil {
			return 0, fmt.Errorf("recoveryapp: scan foreign_key_check: %w", err)
		}
		count++
	}
	return count, rows.Err()
}

func (r *readOnlyDB) appliedVersion(ctx context.Context) (int, error) {
	ok, err := r.tableExists(ctx, "schema_migrations")
	if err != nil || !ok {
		return 0, err
	}
	var v int
	if err := r.conn.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v); err != nil {
		return 0, fmt.Errorf("recoveryapp: read schema version: %w", err)
	}
	return v, nil
}

// sqliteLedgerReader implements integrity.LedgerReader over a readOnlyDB
// connection so integrity.CheckLedger and integrity.CheckAudit run without
// opening a writable or migrating store.SQLite handle.
type sqliteLedgerReader struct {
	ctx context.Context
	ro  *readOnlyDB
}

var _ integrity.LedgerReader = (*sqliteLedgerReader)(nil)

func saturateBigInt(v *big.Int) int64 {
	if v.IsInt64() {
		return v.Int64()
	}
	if v.Sign() > 0 {
		return math.MaxInt64
	}
	return math.MinInt64
}

func isPostedTxStatus(status string) bool {
	return status == "completed" || status == "disputed" || status == "reversed"
}

func (s *sqliteLedgerReader) BalanceMismatches(netID string) ([]repository.BalanceMismatch, error) {
	type acct struct {
		id      string
		balance int64
	}
	rows, err := s.ro.conn.QueryContext(s.ctx, `SELECT id, balance FROM accounts WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return nil, err
	}
	var accounts []acct
	for rows.Next() {
		var a acct
		if err := rows.Scan(&a.id, &a.balance); err != nil {
			_ = rows.Close()
			return nil, err
		}
		accounts = append(accounts, a)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sums := make(map[string]*big.Int, len(accounts))
	erows, err := s.ro.conn.QueryContext(s.ctx, `SELECT account_id, amount FROM entries WHERE network_id = ?`, netID)
	if err != nil {
		return nil, err
	}
	var val big.Int
	for erows.Next() {
		var accountID string
		var amount int64
		if err := erows.Scan(&accountID, &amount); err != nil {
			_ = erows.Close()
			return nil, err
		}
		sum := sums[accountID]
		if sum == nil {
			sum = new(big.Int)
			sums[accountID] = sum
		}
		sum.Add(sum, val.SetInt64(amount))
	}
	if err := erows.Close(); err != nil {
		return nil, err
	}
	if err := erows.Err(); err != nil {
		return nil, err
	}

	var out []repository.BalanceMismatch
	var cachedBig big.Int
	for _, a := range accounts {
		sum := sums[a.id]
		if sum == nil {
			sum = new(big.Int)
		}
		if cachedBig.SetInt64(a.balance).Cmp(sum) != 0 {
			out = append(out, repository.BalanceMismatch{
				AccountID: a.id,
				Cached:    a.balance,
				Summed:    saturateBigInt(sum),
			})
		}
	}
	return out, nil
}

func (s *sqliteLedgerReader) TxProblems(netID string) ([]string, error) {
	type txRow struct {
		id, status, payerID, payeeID string
		amount                       int64
		ledgerSeq                    sql.NullInt64
	}
	type entryRow struct {
		accountID string
		amount    int64
		ledgerSeq int64
	}
	rows, err := s.ro.conn.QueryContext(s.ctx, `SELECT id, status, payer_account_id, payee_account_id, amount, ledger_seq
		FROM transactions WHERE network_id = ? ORDER BY id`, netID)
	if err != nil {
		return nil, err
	}
	var txs []txRow
	for rows.Next() {
		var tr txRow
		if err := rows.Scan(&tr.id, &tr.status, &tr.payerID, &tr.payeeID, &tr.amount, &tr.ledgerSeq); err != nil {
			_ = rows.Close()
			return nil, err
		}
		txs = append(txs, tr)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	entriesByTx := make(map[string][]entryRow, len(txs))
	erows, err := s.ro.conn.QueryContext(s.ctx, `SELECT tx_id, account_id, amount, ledger_seq FROM entries WHERE network_id = ?`, netID)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var txID string
		var er entryRow
		if err := erows.Scan(&txID, &er.accountID, &er.amount, &er.ledgerSeq); err != nil {
			_ = erows.Close()
			return nil, err
		}
		entriesByTx[txID] = append(entriesByTx[txID], er)
	}
	if err := erows.Close(); err != nil {
		return nil, err
	}
	if err := erows.Err(); err != nil {
		return nil, err
	}

	var out []string
	var sum, val, posAmt, negAmt big.Int
	for _, tr := range txs {
		es := entriesByTx[tr.id]
		n := len(es)
		sum.SetInt64(0)
		for _, e := range es {
			sum.Add(&sum, val.SetInt64(e.amount))
		}
		posted := isPostedTxStatus(tr.status)
		switch {
		case posted && (n != 2 || sum.Sign() != 0):
			out = append(out, fmt.Sprintf("transaction %s (%s) has %d entries summing to %s", tr.id, tr.status, n, sum.String()))
		case !posted && n != 0:
			out = append(out, fmt.Sprintf("transaction %s (%s) must have no entries but has %d", tr.id, tr.status, n))
		case posted:
			posAmt.SetInt64(tr.amount)
			negAmt.Neg(&posAmt)
			payerLegs, payeeLegs := 0, 0
			minSeq := es[0].ledgerSeq
			maxSeq := es[0].ledgerSeq
			for _, e := range es {
				val.SetInt64(e.amount)
				if e.accountID == tr.payerID && val.Cmp(&negAmt) == 0 {
					payerLegs++
				}
				if e.accountID == tr.payeeID && val.Cmp(&posAmt) == 0 {
					payeeLegs++
				}
				if e.ledgerSeq < minSeq {
					minSeq = e.ledgerSeq
				}
				if e.ledgerSeq > maxSeq {
					maxSeq = e.ledgerSeq
				}
			}
			if tr.amount <= 0 || tr.payerID == tr.payeeID || payerLegs != 1 || payeeLegs != 1 {
				out = append(out, fmt.Sprintf("transaction %s (%s) entries do not match payer/payee legs for amount %d", tr.id, tr.status, tr.amount))
			} else if minSeq <= 0 || minSeq != maxSeq || (tr.ledgerSeq.Valid && (tr.ledgerSeq.Int64 <= 0 || minSeq != tr.ledgerSeq.Int64)) {
				txSeqStr := "null"
				if tr.ledgerSeq.Valid {
					txSeqStr = fmt.Sprintf("%d", tr.ledgerSeq.Int64)
				}
				out = append(out, fmt.Sprintf("transaction %s (%s) entry ledger_seq mismatch (tx=%s, entries=%d..%d)",
					tr.id, tr.status, txSeqStr, minSeq, maxSeq))
			}
		}
	}

	// Orphan entries referencing missing transactions.
	orows, err := s.ro.conn.QueryContext(s.ctx, `SELECT e.id, e.tx_id FROM entries e
		LEFT JOIN transactions t ON t.id = e.tx_id AND t.network_id = e.network_id
		WHERE e.network_id = ? AND t.id IS NULL ORDER BY e.id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = orows.Close() }()
	for orows.Next() {
		var entryID, txID string
		if err := orows.Scan(&entryID, &txID); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("entry %s references missing transaction %s in network %s", entryID, txID, netID))
	}
	return out, orows.Err()
}

func (s *sqliteLedgerReader) Totals(netID string) (int64, int64, error) {
	bal, err := s.sumExact("accounts", "balance", netID)
	if err != nil {
		return 0, 0, err
	}
	ent, err := s.sumExact("entries", "amount", netID)
	return bal, ent, err
}

func (s *sqliteLedgerReader) sumExact(table, col, netID string) (int64, error) {
	rows, err := s.ro.conn.QueryContext(s.ctx, `SELECT `+col+` FROM `+table+` WHERE network_id = ?`, netID)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var total, val big.Int
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
		total.Add(&total, val.SetInt64(v))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return saturateBigInt(&total), nil
}

func (s *sqliteLedgerReader) ReversalMismatches(netID string) ([]string, error) {
	type origRow struct {
		id, status    string
		amount        int64
		reversedTotal int64
	}
	rows, err := s.ro.conn.QueryContext(s.ctx, `SELECT id, status, amount, reversed_total
		FROM transactions WHERE network_id = ? AND kind <> 'reversal' ORDER BY id`, netID)
	if err != nil {
		return nil, err
	}
	var originals []origRow
	for rows.Next() {
		var o origRow
		if err := rows.Scan(&o.id, &o.status, &o.amount, &o.reversedTotal); err != nil {
			_ = rows.Close()
			return nil, err
		}
		originals = append(originals, o)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sums := make(map[string]*big.Int)
	rrows, err := s.ro.conn.QueryContext(s.ctx, `SELECT COALESCE(original_tx_id, ''), amount
		FROM transactions WHERE network_id = ? AND kind = 'reversal' AND status = 'completed'`, netID)
	if err != nil {
		return nil, err
	}
	var val big.Int
	for rrows.Next() {
		var origID string
		var amount int64
		if err := rrows.Scan(&origID, &amount); err != nil {
			_ = rrows.Close()
			return nil, err
		}
		if origID == "" {
			continue
		}
		sum := sums[origID]
		if sum == nil {
			sum = new(big.Int)
			sums[origID] = sum
		}
		sum.Add(sum, val.SetInt64(amount))
	}
	if err := rrows.Close(); err != nil {
		return nil, err
	}
	if err := rrows.Err(); err != nil {
		return nil, err
	}

	var out []string
	var zero, rtBig big.Int
	for _, o := range originals {
		sum := sums[o.id]
		if sum == nil {
			sum = &zero
		}
		if rtBig.SetInt64(o.reversedTotal).Cmp(sum) != 0 {
			out = append(out, fmt.Sprintf("transaction %s reversed_total %d but reversals sum to %s", o.id, o.reversedTotal, sum.String()))
		}
		if o.reversedTotal < 0 || o.reversedTotal > o.amount {
			out = append(out, fmt.Sprintf("transaction %s has out-of-range reversed_total %d for amount %d", o.id, o.reversedTotal, o.amount))
		}
		if o.amount > 0 {
			if o.status == "reversed" && o.reversedTotal != o.amount {
				out = append(out, fmt.Sprintf("transaction %s has status reversed but reversed_total %d != amount %d", o.id, o.reversedTotal, o.amount))
			} else if o.status != "reversed" && o.reversedTotal == o.amount {
				out = append(out, fmt.Sprintf("transaction %s has reversed_total %d == amount %d but status is %s", o.id, o.reversedTotal, o.amount, o.status))
			}
		}
	}

	orows, err := s.ro.conn.QueryContext(s.ctx, `SELECT r.id, COALESCE(r.original_tx_id, '') FROM transactions r
		LEFT JOIN transactions o ON o.id = r.original_tx_id AND o.network_id = r.network_id AND o.kind <> 'reversal'
		WHERE r.network_id = ? AND r.kind = 'reversal' AND r.status = 'completed' AND o.id IS NULL ORDER BY r.id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = orows.Close() }()
	for orows.Next() {
		var id, origID string
		if err := orows.Scan(&id, &origID); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("transaction %s is a completed reversal without a valid non-reversal original transaction %q", id, origID))
	}
	return out, orows.Err()
}

func (s *sqliteLedgerReader) CreditLimitHistory(netID string, visit func(repository.CreditLimitHistoryRow) error) error {
	rows, err := s.ro.conn.QueryContext(s.ctx, `SELECT e.id,e.network_id,e.tx_id,e.account_id,e.amount,e.ledger_seq,e.posted_at,
		a.is_system,w.entry_id,w.network_id,w.legacy_unverified,w.checked_at,w.policy_version,
		w.balance_before,w.is_system,w.limit_override,w.limit_override_until,w.effective_limit,p.policy_json
		FROM entries e LEFT JOIN accounts a ON a.id=e.account_id AND a.network_id=e.network_id
		LEFT JOIN posting_credit_checks w ON w.entry_id=e.id
		LEFT JOIN network_policies p ON p.network_id=w.network_id AND p.version=w.policy_version
		WHERE e.network_id=? ORDER BY e.account_id,e.ledger_seq,e.id`, netID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var r repository.CreditLimitHistoryRow
		var posted int64
		var accountSystem, legacy, checked, version, before, system, override, until, effective sql.NullInt64
		var entryID, networkID, policyJSON sql.NullString
		if err := rows.Scan(&r.Entry.ID, &r.Entry.NetworkID, &r.Entry.TxID, &r.Entry.AccountID,
			&r.Entry.Amount, &r.Entry.LedgerSeq, &posted, &accountSystem, &entryID, &networkID,
			&legacy, &checked, &version, &before, &system, &override, &until, &effective, &policyJSON); err != nil {
			return err
		}
		r.Entry.PostedAt = time.UnixMilli(posted).UTC()
		if !accountSystem.Valid || (accountSystem.Int64 != 0 && accountSystem.Int64 != 1) {
			r.Problem = "entry account has a missing or invalid system marker"
		} else {
			r.AccountIsSystem = accountSystem.Int64 == 1
		}
		if entryID.Valid {
			if !networkID.Valid || networkID.String != r.Entry.NetworkID {
				r.Problem = "credit evidence belongs to a different network"
			}
			if legacy.Valid && legacy.Int64 == 1 {
				r.LegacyUnverified = true
				if checked.Valid || version.Valid || before.Valid || system.Valid || override.Valid || until.Valid || effective.Valid {
					r.Problem = "legacy credit marker contains invented decision inputs"
				}
			} else if !legacy.Valid || legacy.Int64 != 0 || !checked.Valid || !version.Valid || version.Int64 <= 0 ||
				int64(int(version.Int64)) != version.Int64 || !before.Valid || !system.Valid ||
				(system.Int64 != 0 && system.Int64 != 1) || !effective.Valid || effective.Int64 < 0 || effective.Int64 > domain.MaxPolicyAmount ||
				(override.Valid && (override.Int64 < 0 || override.Int64 > domain.MaxPolicyAmount)) || (until.Valid && !override.Valid) {
				r.Problem = "credit witness has missing or invalid decision inputs"
			} else {
				var overrideUntil *time.Time
				if until.Valid {
					t := time.UnixMilli(until.Int64).UTC()
					overrideUntil = &t
				}
				r.Check = &repository.PostingCreditCheck{
					EntryID: entryID.String, NetworkID: networkID.String,
					CheckedAt: time.UnixMilli(checked.Int64).UTC(), PolicyVersion: int(version.Int64),
					BalanceBefore: before.Int64, IsSystem: system.Int64 == 1,
					EffectiveLimit: effective.Int64, LimitOverrideUntil: overrideUntil,
				}
				if override.Valid {
					v := override.Int64
					r.Check.LimitOverride = &v
				}
				if policyJSON.Valid {
					var fields map[string]json.RawMessage
					if err := json.Unmarshal([]byte(policyJSON.String), &fields); err != nil {
						return fmt.Errorf("credit witness policy for entry %s: %w", r.Entry.ID, err)
					}
					invalidPolicy := fields == nil
					for name, value := range fields {
						if strings.EqualFold(name, "default_credit_limit") && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
							invalidPolicy = true
							break
						}
					}
					if invalidPolicy {
						r.Problem = "credit witness policy has a missing object or invalid default limit"
					} else {
						policy := domain.DefaultPolicy()
						if err := json.Unmarshal([]byte(policyJSON.String), &policy); err != nil {
							return fmt.Errorf("credit witness policy for entry %s: %w", r.Entry.ID, err)
						}
						if policy.DefaultCreditLimit < 0 || policy.DefaultCreditLimit > domain.MaxPolicyAmount {
							r.Problem = "credit witness policy has an invalid default limit"
						} else {
							r.Policy = &policy
						}
					}
				}
			}
		}
		if err := visit(r); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *sqliteLedgerReader) ListAudit(netID string, f repository.AuditFilter) ([]*domain.AuditEvent, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.ro.conn.QueryContext(s.ctx, `SELECT id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,target_id,
		request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash
		FROM audit_events WHERE network_id = ? AND seq > ? ORDER BY seq LIMIT ?`, netID, f.AfterSeq, limit)
	if err != nil {
		return nil, err
	}
	var out []*domain.AuditEvent
	idx := map[string]*domain.AuditEvent{}
	var ids []string
	for rows.Next() {
		var e domain.AuditEvent
		var at int64
		var actorType string
		if err := rows.Scan(&e.ID, &e.NetworkID, &e.Seq, &at, &actorType, &e.ActorID, &e.Action, &e.TargetType,
			&e.TargetID, &e.RequestID, &e.IdemRef, &e.SummaryBefore, &e.SummaryAfter, &e.Reason,
			&e.PrevHash, &e.Hash); err != nil {
			_ = rows.Close()
			return nil, err
		}
		e.OccurredAt = time.UnixMilli(at).UTC()
		e.ActorType = domain.ActorType(actorType)
		out = append(out, &e)
		idx[e.ID] = &e
		ids = append(ids, e.ID)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	srows, err := s.ro.conn.QueryContext(s.ctx, `SELECT audit_id, member_id FROM audit_subjects WHERE audit_id IN (`+strings.Join(ph, ",")+`) ORDER BY member_id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = srows.Close() }()
	for srows.Next() {
		var auditID, memberID string
		if err := srows.Scan(&auditID, &memberID); err != nil {
			return nil, err
		}
		idx[auditID].SubjectIDs = append(idx[auditID].SubjectIDs, memberID)
	}
	return out, srows.Err()
}

func (s *sqliteLedgerReader) AuditHead(netID string) (int64, string, bool, error) {
	var seq int64
	var hash string
	err := s.ro.conn.QueryRowContext(s.ctx, `SELECT seq, hash FROM audit_heads WHERE network_id = ?`, netID).Scan(&seq, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", false, nil
	}
	return seq, hash, err == nil, err
}

func (s *sqliteLedgerReader) LedgerSeq(netID string) (int64, error) {
	var seq int64
	err := s.ro.conn.QueryRowContext(s.ctx, `SELECT ledger_seq FROM networks WHERE id = ?`, netID).Scan(&seq)
	return seq, err
}

// appendPlatformAuditTx appends a hash-chained platform-scope audit event
// (network_id = ”) and advances audit_heads inside an existing SQLite tx.
func appendPlatformAuditTx(ctx context.Context, tx *sql.Tx, actorID, action, targetType, targetID, reason string, before, after map[string]any, now time.Time) error {
	var seq int64
	var prev string
	err := tx.QueryRowContext(ctx, `SELECT seq, hash FROM audit_events WHERE network_id = '' ORDER BY seq DESC LIMIT 1`).Scan(&seq, &prev)
	if errors.Is(err, sql.ErrNoRows) {
		seq, prev = 0, ""
	} else if err != nil {
		return fmt.Errorf("recoveryapp: read last platform audit: %w", err)
	}
	id, err := newID("aud")
	if err != nil {
		return err
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()
	ev := &domain.AuditEvent{
		ID:            id,
		NetworkID:     "",
		Seq:           seq + 1,
		OccurredAt:    ts,
		ActorType:     domain.ActorOperator,
		ActorID:       actorID,
		Action:        action,
		TargetType:    targetType,
		TargetID:      targetID,
		SummaryBefore: summarizeMap(before),
		SummaryAfter:  summarizeMap(after),
		Reason:        reason,
		PrevHash:      prev,
	}
	ev.Hash = integrity.AuditHash(ev)
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(id,network_id,seq,occurred_at,actor_type,actor_id,action,target_type,
		target_id,request_id,idem_ref,summary_before,summary_after,reason,prev_hash,hash)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ev.ID, ev.NetworkID, ev.Seq, ts.UnixMilli(), string(ev.ActorType), ev.ActorID, ev.Action,
		ev.TargetType, ev.TargetID, ev.RequestID, ev.IdemRef, ev.SummaryBefore, ev.SummaryAfter,
		ev.Reason, ev.PrevHash, ev.Hash); err != nil {
		return fmt.Errorf("recoveryapp: insert platform audit: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_heads(network_id,seq,hash) VALUES ('',?,?)
		ON CONFLICT(network_id) DO UPDATE SET seq = excluded.seq, hash = excluded.hash`, ev.Seq, ev.Hash); err != nil {
		return fmt.Errorf("recoveryapp: advance platform audit head: %w", err)
	}
	return nil
}

func summarizeMap(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

func newID(prefix string) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("recoveryapp: csprng id: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(b[:]), nil
}

func sha256RegularFile(path string) (string, int64, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return "", 0, err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", 0, fmt.Errorf("recoveryapp: refusing symlink %s", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return "", 0, fmt.Errorf("recoveryapp: %s is not a regular file", filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	openFI, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if !os.SameFile(fi, openFI) {
		return "", 0, fmt.Errorf("recoveryapp: %s changed while opening", filepath.Base(path))
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func readBoundedRegularJSON(path string, dst any) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("recoveryapp: refusing symlink %s", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("recoveryapp: %s is not a regular file", filepath.Base(path))
	}
	if fi.Size() > maxJSONBundleBytes {
		return fmt.Errorf("recoveryapp: %s exceeds maximum size (%d bytes)", filepath.Base(path), maxJSONBundleBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	openFI, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(fi, openFI) {
		return fmt.Errorf("recoveryapp: %s changed while opening", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxJSONBundleBytes+1))
	if err != nil {
		return err
	}
	if len(b) > maxJSONBundleBytes {
		return fmt.Errorf("recoveryapp: %s exceeds maximum size (%d bytes)", filepath.Base(path), maxJSONBundleBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("recoveryapp: decode %s: %w", filepath.Base(path), err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("recoveryapp: trailing content in %s", filepath.Base(path))
	}
	return nil
}

func writeAtomicPrivateJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDirPath(dir)
}

func syncDirPath(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return nil // best-effort on filesystems where dir open isn't supported
	}
	defer func() { _ = d.Close() }()
	_ = d.Sync()
	return nil
}

func syncRegularFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func copyFileSyncExclusive(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = out.Close()
			_ = os.Remove(dst)
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

func secureZeroRemove(path string) {
	fi, err := os.Lstat(path)
	if err == nil && fi.Mode().IsRegular() {
		if f, oerr := os.OpenFile(path, os.O_WRONLY, 0); oerr == nil {
			if got, serr := f.Stat(); serr == nil && got.Mode().IsRegular() && os.SameFile(fi, got) {
				zeros := make([]byte, 64<<10)
				for left := got.Size(); left > 0; {
					n := int64(len(zeros))
					if left < n {
						n = left
					}
					if _, werr := f.Write(zeros[:n]); werr != nil {
						break
					}
					left -= n
				}
				_ = f.Sync()
			}
			_ = f.Close()
		}
	}
	_ = os.Remove(path)
}

func secureRemoveDir(dir string) {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() {
		_ = os.Remove(dir)
		return
	}
	ents, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			if e.IsDir() {
				secureRemoveDir(p)
			} else {
				secureZeroRemove(p)
			}
		}
	}
	_ = os.Remove(dir)
}

func copyDBSetForInspection(srcBase, dstBase string) error {
	for _, suffix := range restoreSidecars {
		src := srcBase + suffix
		fi, err := os.Lstat(src)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("recoveryapp: refusing symlinked database file %s", filepath.Base(src))
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("recoveryapp: %s is not a regular file", filepath.Base(src))
		}
		if err := copyFileSyncExclusive(src, dstBase+suffix); err != nil {
			return err
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
