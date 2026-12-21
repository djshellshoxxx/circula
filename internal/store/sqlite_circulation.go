package store

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/repository"
)

// Aliases for the circulation aggregate (E19); the SQLite transaction implements it.
type (
	CirculationTotals = repository.CirculationTotals
	CirculationRepo   = repository.CirculationRepo
)

var _ CirculationRepo = (*txImpl)(nil)

// CirculationTotals returns the count, exact minor-unit total, reversed part and
// distinct member count of trades completed at or after since. It only reads.
func (t *txImpl) CirculationTotals(netID string, since time.Time) (CirculationTotals, error) {
	var c CirculationTotals
	from := ms(since)
	if err := t.row(`SELECT COUNT(*), COALESCE(SUM(amount), 0), COALESCE(SUM(reversed_total), 0)
		FROM transactions WHERE network_id = ? AND kind = 'trade' AND completed_at IS NOT NULL AND completed_at >= ?`,
		netID, from).Scan(&c.Trades, &c.Amount, &c.Reversed); err != nil {
		return c, mapErr(err)
	}
	err := t.row(`SELECT COUNT(*) FROM (
		SELECT a.member_id FROM transactions x JOIN accounts a ON a.network_id = x.network_id AND a.id = x.payer_account_id
			WHERE x.network_id = ? AND x.kind = 'trade' AND x.completed_at IS NOT NULL AND x.completed_at >= ? AND a.is_system = 0
		UNION
		SELECT a.member_id FROM transactions x JOIN accounts a ON a.network_id = x.network_id AND a.id = x.payee_account_id
			WHERE x.network_id = ? AND x.kind = 'trade' AND x.completed_at IS NOT NULL AND x.completed_at >= ? AND a.is_system = 0)`,
		netID, from, netID, from).Scan(&c.Members)
	return c, mapErr(err)
}
