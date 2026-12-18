package protocolcheck

import (
	"errors"
	"slices"
	"testing"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type activityVectorsDoc struct {
	Vectors []struct {
		ID    string `json:"id"`
		Input struct {
			Policy struct {
				Version              string `json:"version"`
				ListingWeight        int64  `json:"listing_weight"`
				TradeWeight          int64  `json:"trade_weight"`
				NewCounterpartyBonus int64  `json:"new_counterparty_bonus"`
				UniqueItemBonus      int64  `json:"unique_item_bonus"`
				RepeatDecayNum       int64  `json:"repeat_decay_num"`
				RepeatDecayDen       int64  `json:"repeat_decay_den"`
				MaxRepeatsCounted    int    `json:"max_repeats_counted"`
				MaxListingsCounted   int    `json:"max_listings_counted"`
			} `json:"policy"`
			Member string `json:"member"`
			Events []struct {
				Kind         string `json:"kind"`
				Member       string `json:"member"`
				Counterparty string `json:"counterparty"`
				Item         string `json:"item"`
			} `json:"events"`
		} `json:"input"`
		Expected struct {
			Breakdown *struct {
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
			Error  string `json:"error"`
			Field  string `json:"field"`
			Reason string `json:"reason"`
		} `json:"expected"`
	} `json:"vectors"`
}

func TestActivityVectorsConformance(t *testing.T) {
	var doc activityVectorsDoc
	loadProtocolJSON(t, "activity-vectors.json", &doc)
	if len(doc.Vectors) == 0 {
		t.Fatal("activity-vectors.json has no vectors")
	}

	for _, vec := range doc.Vectors {
		t.Run(vec.ID, func(t *testing.T) {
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
					Kind:         econ.ActivityKind(ev.Kind),
					Member:       ev.Member,
					Counterparty: ev.Counterparty,
					Item:         ev.Item,
				}
			}
			snap := append([]econ.ActivityEvent(nil), evs...)

			got, err := econ.Score(pol, vec.Input.Member, evs)
			if !slices.Equal(evs, snap) {
				t.Errorf("econ.Score mutated input events slice")
			}

			if vec.Expected.Error != "" {
				if err == nil {
					t.Fatalf("econ.Score succeeded (%+v), want error %q", got, vec.Expected.Error)
				}
				switch vec.Expected.Error {
				case "policy":
					if !errors.Is(err, econ.ErrActivityPolicy) {
						t.Fatalf("error %v does not unwrap ErrActivityPolicy", err)
					}
					var pe *econ.PolicyError
					if !errors.As(err, &pe) {
						t.Fatalf("error %v is not *econ.PolicyError", err)
					}
					if pe.Field != vec.Expected.Field || pe.Reason != vec.Expected.Reason {
						t.Errorf("PolicyError = {Field:%q Reason:%q}, want {Field:%q Reason:%q}",
							pe.Field, pe.Reason, vec.Expected.Field, vec.Expected.Reason)
					}
				case "invalid_event":
					if !errors.Is(err, econ.ErrInvalidEvent) {
						t.Fatalf("error %v does not unwrap ErrInvalidEvent", err)
					}
				case "overflow":
					if !errors.Is(err, econ.ErrOverflow) {
						t.Fatalf("error %v does not unwrap ErrOverflow", err)
					}
				default:
					t.Fatalf("unknown expected error %q", vec.Expected.Error)
				}
				return
			}

			if err != nil {
				t.Fatalf("econ.Score unexpected error: %v", err)
			}
			if vec.Expected.Breakdown == nil {
				t.Fatal("vector missing expected.breakdown")
			}
			want := econ.ScoreBreakdown{
				PolicyVersion:        vec.Expected.Breakdown.PolicyVersion,
				Listings:             vec.Expected.Breakdown.Listings,
				CappedListings:       vec.Expected.Breakdown.CappedListings,
				ListingPoints:        vec.Expected.Breakdown.ListingPoints,
				Trades:               vec.Expected.Breakdown.Trades,
				TradePoints:          vec.Expected.Breakdown.TradePoints,
				RepeatTrades:         vec.Expected.Breakdown.RepeatTrades,
				CappedTrades:         vec.Expected.Breakdown.CappedTrades,
				DecayedPoints:        vec.Expected.Breakdown.DecayedPoints,
				UniqueCounterparties: vec.Expected.Breakdown.UniqueCounterparties,
				CounterpartyBonus:    vec.Expected.Breakdown.CounterpartyBonus,
				UniqueItems:          vec.Expected.Breakdown.UniqueItems,
				ItemBonus:            vec.Expected.Breakdown.ItemBonus,
				SelfTradesRejected:   vec.Expected.Breakdown.SelfTradesRejected,
				IgnoredEvents:        vec.Expected.Breakdown.IgnoredEvents,
				Total:                vec.Expected.Breakdown.Total,
			}
			if got != want {
				t.Errorf("ScoreBreakdown = %+v, want %+v", got, want)
			}
		})
	}
}
