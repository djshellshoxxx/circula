//go:build ignore

// Offline CPS-005 activity weighting adapter for trusted synthetic test cases, not a public API.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/djshellshoxxx/circula/internal/econ"
)

type activityPolicyInput struct {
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

type activityEventInput struct {
	Kind         string `json:"kind"`
	Member       string `json:"member"`
	Counterparty string `json:"counterparty"`
	Item         string `json:"item"`
}

type activityRequest struct {
	Policy activityPolicyInput  `json:"policy"`
	Member string               `json:"member"`
	Events []activityEventInput `json:"events"`
}

type activityBreakdownOutput struct {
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
}

type activityResponse struct {
	Breakdown   *activityBreakdownOutput `json:"breakdown,omitempty"`
	Error       string                   `json:"error,omitempty"`
	ErrorField  string                   `json:"field,omitempty"`
	ErrorReason string                   `json:"reason,omitempty"`
}

func run() error {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, (16<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return fmt.Errorf("input size")
	}
	var requests []activityRequest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&requests); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing input")
	}
	if len(requests) == 0 || len(requests) > 4096 {
		return fmt.Errorf("request count")
	}
	results := make([]activityResponse, 0, len(requests))
	for _, req := range requests {
		pol := econ.ActivityPolicy{
			Version:              req.Policy.Version,
			ListingWeight:        req.Policy.ListingWeight,
			TradeWeight:          req.Policy.TradeWeight,
			NewCounterpartyBonus: req.Policy.NewCounterpartyBonus,
			UniqueItemBonus:      req.Policy.UniqueItemBonus,
			RepeatDecayNum:       req.Policy.RepeatDecayNum,
			RepeatDecayDen:       req.Policy.RepeatDecayDen,
			MaxRepeatsCounted:    req.Policy.MaxRepeatsCounted,
			MaxListingsCounted:   req.Policy.MaxListingsCounted,
		}
		evs := make([]econ.ActivityEvent, len(req.Events))
		for i, ev := range req.Events {
			evs[i] = econ.ActivityEvent{
				Kind:         econ.ActivityKind(ev.Kind),
				Member:       ev.Member,
				Counterparty: ev.Counterparty,
				Item:         ev.Item,
			}
		}
		snap := append([]econ.ActivityEvent(nil), evs...)
		b, err := econ.Score(pol, req.Member, evs)
		if !slices.Equal(evs, snap) {
			return fmt.Errorf("econ.Score mutated input events")
		}
		if err != nil {
			var pe *econ.PolicyError
			switch {
			case errors.As(err, &pe):
				results = append(results, activityResponse{
					Error:       "policy",
					ErrorField:  pe.Field,
					ErrorReason: pe.Reason,
				})
			case errors.Is(err, econ.ErrInvalidEvent):
				results = append(results, activityResponse{Error: "invalid_event"})
			case errors.Is(err, econ.ErrOverflow):
				results = append(results, activityResponse{Error: "overflow"})
			default:
				return err
			}
			continue
		}
		results = append(results, activityResponse{
			Breakdown: &activityBreakdownOutput{
				PolicyVersion:        b.PolicyVersion,
				Listings:             b.Listings,
				CappedListings:       b.CappedListings,
				ListingPoints:        b.ListingPoints,
				Trades:               b.Trades,
				TradePoints:          b.TradePoints,
				RepeatTrades:         b.RepeatTrades,
				CappedTrades:         b.CappedTrades,
				DecayedPoints:        b.DecayedPoints,
				UniqueCounterparties: b.UniqueCounterparties,
				CounterpartyBonus:    b.CounterpartyBonus,
				UniqueItems:          b.UniqueItems,
				ItemBonus:            b.ItemBonus,
				SelfTradesRejected:   b.SelfTradesRejected,
				IgnoredEvents:        b.IgnoredEvents,
				Total:                b.Total,
			},
		})
	}
	return json.NewEncoder(os.Stdout).Encode(results)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
