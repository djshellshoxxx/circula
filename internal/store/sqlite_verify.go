package store

import (
	"database/sql"
	"fmt"
	"math"
	"math/big"
	"strings"
)

func isIntegerOverflow(err error) bool {
	return err != nil && strings.Contains(err.Error(), "integer overflow")
}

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

func (t *txImpl) BalanceMismatches(netID string) ([]BalanceMismatch, error) {
	rows, err := t.query(`SELECT a.id, a.balance, COALESCE(SUM(e.amount),0) FROM accounts a
		LEFT JOIN entries e ON e.account_id = a.id AND +e.network_id = a.network_id
		WHERE a.network_id = ?
		GROUP BY a.id HAVING a.balance <> COALESCE(SUM(e.amount),0)
		ORDER BY a.id`, netID)
	if err != nil {
		if isIntegerOverflow(err) {
			return t.balanceMismatchesExact(netID)
		}
		return nil, err
	}
	var out []BalanceMismatch
	for rows.Next() {
		var m BalanceMismatch
		if err := rows.Scan(&m.AccountID, &m.Cached, &m.Summed); err != nil {
			_ = rows.Close()
			if isIntegerOverflow(err) {
				return t.balanceMismatchesExact(netID)
			}
			return nil, err
		}
		out = append(out, m)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		if isIntegerOverflow(err) {
			return t.balanceMismatchesExact(netID)
		}
		return nil, err
	}
	return out, nil
}

func (t *txImpl) balanceMismatchesExact(netID string) ([]BalanceMismatch, error) {
	type acct struct {
		id      string
		balance int64
	}
	rows, err := t.query(`SELECT id, balance FROM accounts WHERE network_id = ? ORDER BY id`, netID)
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
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}

	sums := make(map[string]*big.Int, len(accounts))
	erows, err := t.query(`SELECT account_id, amount FROM entries WHERE network_id = ?`, netID)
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
	err = erows.Err()
	_ = erows.Close()
	if err != nil {
		return nil, err
	}

	var out []BalanceMismatch
	var cachedBig big.Int
	for _, a := range accounts {
		sum := sums[a.id]
		if sum == nil {
			sum = new(big.Int)
		}
		if cachedBig.SetInt64(a.balance).Cmp(sum) != 0 {
			out = append(out, BalanceMismatch{
				AccountID: a.id,
				Cached:    a.balance,
				Summed:    saturateBigInt(sum),
			})
		}
	}
	return out, nil
}

func (t *txImpl) TxProblems(netID string) ([]string, error) {
	out, overflow, err := t.txProblemsFast(netID)
	if err != nil {
		return nil, err
	}
	if overflow {
		out, err = t.txProblemsExact(netID)
		if err != nil {
			return nil, err
		}
	}
	orphans, err := t.orphanEntryProblems(netID)
	if err != nil {
		return nil, err
	}
	out = append(out, orphans...)
	return out, nil
}

func (t *txImpl) txProblemsFast(netID string) ([]string, bool, error) {
	rows, err := t.query(`SELECT t.id, t.status, t.payer_account_id, t.payee_account_id, t.amount, t.ledger_seq,
		COUNT(e.id),
		COALESCE(SUM(e.amount), 0),
		COALESCE(SUM(CASE WHEN e.account_id = t.payer_account_id AND e.amount = -t.amount THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN e.account_id = t.payee_account_id AND e.amount = t.amount THEN 1 ELSE 0 END), 0),
		MIN(e.ledger_seq),
		MAX(e.ledger_seq)
		FROM transactions t
		LEFT JOIN entries e ON e.tx_id = t.id AND +e.network_id = t.network_id
		WHERE t.network_id = ?
		GROUP BY t.id
		ORDER BY t.id`, netID)
	if err != nil {
		if isIntegerOverflow(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	var out []string
	for rows.Next() {
		var id, status, payerID, payeeID string
		var amount, sum int64
		var txSeq, minSeq, maxSeq sql.NullInt64
		var n, payerLegs, payeeLegs int
		if err := rows.Scan(&id, &status, &payerID, &payeeID, &amount, &txSeq, &n, &sum, &payerLegs, &payeeLegs, &minSeq, &maxSeq); err != nil {
			_ = rows.Close()
			if isIntegerOverflow(err) {
				return nil, true, nil
			}
			return nil, false, err
		}
		posted := isPostedTxStatus(status)
		switch {
		case posted && (n != 2 || sum != 0):
			out = append(out, fmt.Sprintf("transaction %s (%s) has %d entries summing to %d", id, status, n, sum))
		case !posted && n != 0:
			out = append(out, fmt.Sprintf("transaction %s (%s) must have no entries but has %d", id, status, n))
		case posted:
			if amount <= 0 || payerID == payeeID || payerLegs != 1 || payeeLegs != 1 {
				out = append(out, fmt.Sprintf("transaction %s (%s) entries do not match payer/payee legs for amount %d", id, status, amount))
			} else if !minSeq.Valid || !maxSeq.Valid || minSeq.Int64 <= 0 || minSeq.Int64 != maxSeq.Int64 ||
				(txSeq.Valid && (txSeq.Int64 <= 0 || minSeq.Int64 != txSeq.Int64)) {
				out = append(out, formatTxSeqMismatch(id, status, txSeq, minSeq, maxSeq))
			}
		}
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		if isIntegerOverflow(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return out, false, nil
}

func (t *txImpl) txProblemsExact(netID string) ([]string, error) {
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
	rows, err := t.query(`SELECT id, status, payer_account_id, payee_account_id, amount, ledger_seq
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
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}

	entriesByTx := make(map[string][]entryRow, len(txs))
	erows, err := t.query(`SELECT tx_id, account_id, amount, ledger_seq FROM entries WHERE network_id = ?`, netID)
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
	err = erows.Err()
	_ = erows.Close()
	if err != nil {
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
				out = append(out, formatTxSeqMismatch(tr.id, tr.status, tr.ledgerSeq,
					sql.NullInt64{Int64: minSeq, Valid: true}, sql.NullInt64{Int64: maxSeq, Valid: true}))
			}
		}
	}
	return out, nil
}

func formatTxSeqMismatch(id, status string, txSeq, minSeq, maxSeq sql.NullInt64) string {
	txSeqStr := "null"
	if txSeq.Valid {
		txSeqStr = fmt.Sprintf("%d", txSeq.Int64)
	}
	return fmt.Sprintf("transaction %s (%s) entry ledger_seq mismatch (tx=%s, entries=%d..%d)",
		id, status, txSeqStr, minSeq.Int64, maxSeq.Int64)
}

func (t *txImpl) orphanEntryProblems(netID string) ([]string, error) {
	rows, err := t.query(`SELECT e.id, e.tx_id FROM entries e
		LEFT JOIN transactions t ON t.id = e.tx_id AND t.network_id = e.network_id
		WHERE e.network_id = ? AND t.id IS NULL
		ORDER BY e.id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var entryID, txID string
		if err := rows.Scan(&entryID, &txID); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("entry %s references missing transaction %s in network %s", entryID, txID, netID))
	}
	return out, rows.Err()
}

func (t *txImpl) Totals(netID string) (int64, int64, error) {
	b, err := t.sumSaturating("accounts", "balance", netID)
	if err != nil {
		return 0, 0, err
	}
	e, err := t.sumSaturating("entries", "amount", netID)
	return b, e, err
}

// sumSaturating sums an int64 column of one network. It tries SQL SUM first
// and, if an intermediate sum overflows, accumulates exactly in Go. Individually
// bounded balances can still overflow a prefix before later values cancel it.
// Only a final total outside int64 saturates, so genuinely unbalanced data still
// reports a mismatch instead of failing (A3-03).
// table and col are package constants, never user input.
func (t *txImpl) sumSaturating(table, col, netID string) (int64, error) {
	var s int64
	err := t.row(`SELECT COALESCE(SUM(`+col+`),0) FROM `+table+` WHERE network_id = ?`, netID).Scan(&s)
	if err == nil {
		return s, nil
	}
	if !isIntegerOverflow(err) {
		return 0, err
	}
	rows, err := t.query(`SELECT `+col+` FROM `+table+` WHERE network_id = ?`, netID)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var total, value big.Int
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
		total.Add(&total, value.SetInt64(v))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return saturateBigInt(&total), nil
}

func (t *txImpl) ReversalMismatches(netID string) ([]string, error) {
	out, overflow, err := t.reversalMismatchesFast(netID)
	if err != nil {
		return nil, err
	}
	if overflow {
		out, err = t.reversalMismatchesExact(netID)
		if err != nil {
			return nil, err
		}
	}
	orphans, err := t.orphanReversalProblems(netID)
	if err != nil {
		return nil, err
	}
	out = append(out, orphans...)
	return out, nil
}

func (t *txImpl) reversalMismatchesFast(netID string) ([]string, bool, error) {
	rows, err := t.query(`SELECT o.id, o.status, o.amount, o.reversed_total,
		COALESCE((SELECT SUM(r.amount) FROM transactions r
		          WHERE +r.network_id = o.network_id AND r.original_tx_id = o.id
		            AND r.kind = 'reversal' AND +r.status = 'completed'), 0)
		FROM transactions o
		WHERE o.network_id = ? AND o.kind <> 'reversal'
		  AND (
		    o.reversed_total <> COALESCE((SELECT SUM(r.amount) FROM transactions r
		          WHERE +r.network_id = o.network_id AND r.original_tx_id = o.id
		            AND r.kind = 'reversal' AND +r.status = 'completed'), 0)
		    OR o.reversed_total < 0
		    OR o.reversed_total > o.amount
		    OR (o.amount > 0 AND o.status = 'reversed' AND o.reversed_total <> o.amount)
		    OR (o.amount > 0 AND o.status <> 'reversed' AND o.reversed_total = o.amount)
		  )
		ORDER BY o.id`, netID)
	if err != nil {
		if isIntegerOverflow(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	var out []string
	var sumBig big.Int
	for rows.Next() {
		var id, status string
		var amount, rt, sum int64
		if err := rows.Scan(&id, &status, &amount, &rt, &sum); err != nil {
			_ = rows.Close()
			if isIntegerOverflow(err) {
				return nil, true, nil
			}
			return nil, false, err
		}
		out = append(out, evaluateReversalRow(id, status, amount, rt, sumBig.SetInt64(sum))...)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		if isIntegerOverflow(err) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return out, false, nil
}

func (t *txImpl) reversalMismatchesExact(netID string) ([]string, error) {
	type origRow struct {
		id, status    string
		amount        int64
		reversedTotal int64
	}
	rows, err := t.query(`SELECT id, status, amount, reversed_total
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
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}

	sums := make(map[string]*big.Int)
	rrows, err := t.query(`SELECT COALESCE(original_tx_id, ''), amount
		FROM transactions
		WHERE network_id = ? AND kind = 'reversal' AND status = 'completed'`, netID)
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
	err = rrows.Err()
	_ = rrows.Close()
	if err != nil {
		return nil, err
	}

	var out []string
	var zero big.Int
	for _, o := range originals {
		sum := sums[o.id]
		if sum == nil {
			sum = &zero
		}
		out = append(out, evaluateReversalRow(o.id, o.status, o.amount, o.reversedTotal, sum)...)
	}
	return out, nil
}

func evaluateReversalRow(id, status string, amount, rt int64, revSum *big.Int) []string {
	var out []string
	var rtBig big.Int
	if rtBig.SetInt64(rt).Cmp(revSum) != 0 {
		out = append(out, fmt.Sprintf("transaction %s reversed_total %d but reversals sum to %s", id, rt, revSum.String()))
	}
	if rt < 0 || rt > amount {
		out = append(out, fmt.Sprintf("transaction %s has out-of-range reversed_total %d for amount %d", id, rt, amount))
	}
	if amount > 0 {
		switch {
		case status == "reversed" && rt != amount:
			out = append(out, fmt.Sprintf("transaction %s has status reversed but reversed_total %d != amount %d", id, rt, amount))
		case status != "reversed" && rt == amount:
			out = append(out, fmt.Sprintf("transaction %s has reversed_total %d == amount %d but status is %s", id, rt, amount, status))
		}
	}
	return out
}

func (t *txImpl) orphanReversalProblems(netID string) ([]string, error) {
	rows, err := t.query(`SELECT r.id, COALESCE(r.original_tx_id, '') FROM transactions r
		LEFT JOIN transactions o ON o.id = r.original_tx_id AND o.network_id = r.network_id AND o.kind <> 'reversal'
		WHERE r.network_id = ? AND r.kind = 'reversal' AND r.status = 'completed' AND o.id IS NULL
		ORDER BY r.id`, netID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id, origID string
		if err := rows.Scan(&id, &origID); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("transaction %s is a completed reversal without a valid non-reversal original transaction %q", id, origID))
	}
	return out, rows.Err()
}
