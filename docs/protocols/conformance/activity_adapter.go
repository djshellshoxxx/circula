//go:build ignore

// Offline CPS-005 adapter for trusted synthetic cases. Reads a JSON array of
// cases on stdin and writes one JSON array of results. Not an API, not wired,
// not policy: every value comes from the caller's fixtures.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type policyIn struct {
	Version              string `json:"version"`
	ListingWeight        int64  `json:"listing_weight"`
	TradeWeight          int64  `json:"trade_weight"`
	NewCounterpartyBonus int64  `json:"new_counterparty_bonus"`
	UniqueItemBonus      int64  `json:"unique_item_bonus"`
	RepeatDecayNum       int64  `json:"repeat_decay_num"`
	RepeatDecayDen       int64  `json:"repeat_decay_den"`
	MaxRepeatsCounted    int    `json:"max_repeats_counted"`
	MaxListingsCounted   int    `json:"max_listings_counted"`
}

type eventIn struct {
	Kind         string `json:"kind"`
	Member       string `json:"member"`
	Counterparty string `json:"counterparty"`
	Item         string `json:"item"`
}

type caseIn struct {
	Op     string    `json:"op"`
	Policy policyIn  `json:"policy"`
	Member string    `json:"member"`
	Events []eventIn `json:"events"`
}

var snake = map[string]string{
	"Version": "version", "ListingWeight": "listing_weight", "TradeWeight": "trade_weight",
	"NewCounterpartyBonus": "new_counterparty_bonus", "UniqueItemBonus": "unique_item_bonus",
	"RepeatDecayNum": "repeat_decay_num", "RepeatDecayDen": "repeat_decay_den",
	"MaxRepeatsCounted": "max_repeats_counted", "MaxListingsCounted": "max_listings_counted",
}

func fail(err error) map[string]any {
	out := map[string]any{"ok": false}
	var pe *econ.PolicyError
	switch {
	case errors.As(err, &pe):
		out["error"], out["field"] = "policy", snake[pe.Field]
	case errors.Is(err, econ.ErrInvalidEvent):
		out["error"] = "invalid_event"
	case errors.Is(err, econ.ErrOverflow):
		out["error"] = "overflow"
	default:
		out["error"] = "other"
	}
	return out
}

func run(c caseIn) map[string]any {
	p := econ.ActivityPolicy{
		Version: c.Policy.Version, ListingWeight: c.Policy.ListingWeight, TradeWeight: c.Policy.TradeWeight,
		NewCounterpartyBonus: c.Policy.NewCounterpartyBonus, UniqueItemBonus: c.Policy.UniqueItemBonus,
		RepeatDecayNum: c.Policy.RepeatDecayNum, RepeatDecayDen: c.Policy.RepeatDecayDen,
		MaxRepeatsCounted: c.Policy.MaxRepeatsCounted, MaxListingsCounted: c.Policy.MaxListingsCounted,
	}
	// Informational only: the open aggregate rule is not enforced by the package.
	agg := int64(c.Policy.MaxListingsCounted)*c.Policy.ListingWeight < c.Policy.TradeWeight
	if c.Op == "validate" {
		if err := p.Validate(); err != nil {
			return fail(err)
		}
		return map[string]any{"ok": true, "aggregate_listing_cap_rule_holds": agg}
	}
	evs := make([]econ.ActivityEvent, len(c.Events))
	for i, e := range c.Events {
		evs[i] = econ.ActivityEvent{Kind: econ.ActivityKind(e.Kind), Member: e.Member, Counterparty: e.Counterparty, Item: e.Item}
	}
	b, err := econ.Score(p, c.Member, evs)
	if err != nil {
		return fail(err)
	}
	return map[string]any{"ok": true, "aggregate_listing_cap_rule_holds": agg, "breakdown": map[string]any{
		"policy_version": b.PolicyVersion, "listings": b.Listings, "capped_listings": b.CappedListings,
		"listing_points": b.ListingPoints, "trades": b.Trades, "trade_points": b.TradePoints,
		"repeat_trades": b.RepeatTrades, "capped_trades": b.CappedTrades, "decayed_points": b.DecayedPoints,
		"unique_counterparties": b.UniqueCounterparties, "counterparty_bonus": b.CounterpartyBonus,
		"unique_items": b.UniqueItems, "item_bonus": b.ItemBonus, "self_trades_rejected": b.SelfTradesRejected,
		"ignored_events": b.IgnoredEvents, "total": b.Total}}
}

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(2)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cases []caseIn
	if err := dec.Decode(&cases); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(2)
	}
	out := make([]map[string]any, len(cases))
	for i, c := range cases {
		out[i] = run(c)
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(2)
	}
}
