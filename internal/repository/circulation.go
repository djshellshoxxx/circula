package repository

import "time"

// CirculationTotals are exact aggregates of the trades that completed in a
// window. They carry no member, listing or note data (E19).
type CirculationTotals struct {
	// Trades is how many trades completed at or after the window start.
	Trades int
	// Amount is their total in minor units, before any later reversal.
	Amount int64
	// Reversed is the part of Amount that later reversals gave back.
	Reversed int64
	// Members is how many distinct members paid or were paid in those trades.
	Members int
}

// CirculationRepo runs the read-only circulation aggregate behind the
// administrator health page.
type CirculationRepo interface {
	// CirculationTotals aggregates trades of netID whose completion time is at
	// or after since. A proposal that never completed has no completion time
	// and is not counted.
	CirculationTotals(netID string, since time.Time) (CirculationTotals, error)
}
