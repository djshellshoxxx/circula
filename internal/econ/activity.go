package econ

import (
	"errors"
	"fmt"
)

// Activity weighting (draft, NOT wired). Approved direction (owner, 2026-12-16):
//   - listings carry LOWER weight than purchases and sales;
//   - purchases and sales carry the same MEDIUM weight;
//   - trading with an additional unique counterparty INCREASES the score;
//   - unique people (counterparties) and unique items get greater emphasis;
//   - repeated trading with the same counterparty shows DIMINISHING returns.
//
// No numeric weight has been approved. Every value in ActivityPolicy must be
// supplied by the owner; this package defines no default policy and the test
// fixtures are not policy. See docs/dev/econ-activity-weighting.md.
//
// Units: all values are integer points (not basis points). Scores are summed in
// int64 with overflow reported as ErrOverflow.

// MaxPolicyValue bounds every weight, bonus and decay denominator. It keeps any
// sum of a few billion events inside int64.
const MaxPolicyValue int64 = 1<<31 - 1

// MaxRepeatsCap bounds MaxRepeatsCounted.
const MaxRepeatsCap int = 1 << 20

// MaxListingsCap bounds MaxListingsCounted. With it, listing points are at most
// MaxListingsCap * MaxPolicyValue, far below int64.
const MaxListingsCap int = 1 << 20

// ErrActivityPolicy is the sentinel for an invalid ActivityPolicy.
var ErrActivityPolicy = errors.New("econ: invalid activity policy")

// ErrInvalidEvent is the sentinel for a malformed ActivityEvent or member.
var ErrInvalidEvent = errors.New("econ: invalid activity event")

// PolicyError names the policy field that failed validation.
type PolicyError struct {
	Field  string
	Reason string
}

func (e *PolicyError) Error() string {
	return fmt.Sprintf("econ: activity policy: %s %s", e.Field, e.Reason)
}

// Unwrap lets errors.Is(err, ErrActivityPolicy) match.
func (e *PolicyError) Unwrap() error { return ErrActivityPolicy }

// ActivityKind is the type of an activity event.
type ActivityKind string

// The activity kinds.
const (
	ActivityListing  ActivityKind = "listing"
	ActivityPurchase ActivityKind = "purchase"
	ActivitySale     ActivityKind = "sale"
)

// ActivityEvent is one recorded action. Member is the actor. Counterparty is the
// other party of a purchase or sale and must be empty for a listing. Item is the
// listed or traded item. The caller supplies events already in time order.
type ActivityEvent struct {
	Kind         ActivityKind
	Member       string
	Counterparty string
	Item         string
}

// ActivityPolicy holds the owner-supplied parameters. Validate enforces the
// approved ordinal constraints and the overflow bounds; it does not choose values.
//
//   - ListingWeight: points per listing. Must satisfy 0 <= ListingWeight < TradeWeight
//     and MaxListingsCounted*ListingWeight < TradeWeight, so a full window of
//     counted listings still scores below one trade.
//   - TradeWeight: points per purchase or sale before any bonus or decay.
//   - NewCounterpartyBonus: one-off points for each new counterparty. Must be > 0.
//   - UniqueItemBonus: one-off points for each new item. Must be > 0.
//   - RepeatDecayNum/RepeatDecayDen: each repeat trade with the same counterparty
//     is worth the previous repeat's points times Num/Den, truncated toward zero.
//     Must satisfy 0 < Num < Den.
//   - MaxRepeatsCounted: repeat trades numbered above this with the same
//     counterparty add zero trade points (they are still counted as capped).
//   - MaxListingsCounted: listings beyond this count in one scoring window add
//     zero points and are reported as CappedListings. Must be in [1, MaxListingsCap].
//     Zero is invalid, so an owner must state the bound explicitly.
//   - Version: label recorded in every breakdown. Required.
type ActivityPolicy struct {
	Version              string
	ListingWeight        int64
	TradeWeight          int64
	NewCounterpartyBonus int64
	UniqueItemBonus      int64
	RepeatDecayNum       int64
	RepeatDecayDen       int64
	MaxRepeatsCounted    int
	MaxListingsCounted   int
}

// Validate returns a *PolicyError for the first violated rule, or nil.
func (p ActivityPolicy) Validate() error {
	bad := func(field, reason string) error { return &PolicyError{Field: field, Reason: reason} }
	if p.Version == "" {
		return bad("Version", "is empty")
	}
	if p.ListingWeight < 0 || p.ListingWeight > MaxPolicyValue {
		return bad("ListingWeight", "out of range")
	}
	if p.TradeWeight < 1 || p.TradeWeight > MaxPolicyValue {
		return bad("TradeWeight", "out of range")
	}
	if p.ListingWeight >= p.TradeWeight {
		return bad("ListingWeight", "must be below TradeWeight")
	}
	if p.NewCounterpartyBonus < 1 || p.NewCounterpartyBonus > MaxPolicyValue {
		return bad("NewCounterpartyBonus", "must be in [1, bound]")
	}
	if p.UniqueItemBonus < 1 || p.UniqueItemBonus > MaxPolicyValue {
		return bad("UniqueItemBonus", "must be in [1, bound]")
	}
	if p.RepeatDecayDen < 1 || p.RepeatDecayDen > MaxPolicyValue {
		return bad("RepeatDecayDen", "out of range")
	}
	if p.RepeatDecayNum < 1 || p.RepeatDecayNum >= p.RepeatDecayDen {
		return bad("RepeatDecayNum", "must satisfy 0 < Num < Den")
	}
	if p.MaxRepeatsCounted < 0 || p.MaxRepeatsCounted > MaxRepeatsCap {
		return bad("MaxRepeatsCounted", "out of range")
	}
	if p.MaxListingsCounted < 1 || p.MaxListingsCounted > MaxListingsCap {
		return bad("MaxListingsCounted", "must be in [1, cap]")
	}
	// Aggregate listing rule. Every operand is range-checked above, so the exact
	// product cannot fail; an overflow error would still mean "too large".
	if capped, err := mulDivTrunc(p.ListingWeight, int64(p.MaxListingsCounted), 1); err != nil || capped >= p.TradeWeight {
		return bad("MaxListingsCounted", "times ListingWeight must be below TradeWeight")
	}
	return nil
}

// ScoreBreakdown explains a score. Total = ListingPoints + TradePoints +
// CounterpartyBonus + ItemBonus.
type ScoreBreakdown struct {
	PolicyVersion string

	Listings       int64 // accepted listings by the member, counted and capped
	CappedListings int64 // listings beyond MaxListingsCounted, worth zero
	ListingPoints  int64 // (Listings - CappedListings) * ListingWeight

	Trades      int64 // accepted purchases and sales (both directions)
	TradePoints int64 // sum of effective trade points after decay and cap

	RepeatTrades  int64 // trades with a counterparty already traded with, within the cap
	CappedTrades  int64 // repeat trades beyond MaxRepeatsCounted, worth zero
	DecayedPoints int64 // trade points withheld from all repeat trades (TradeWeight minus effective)

	UniqueCounterparties int64
	CounterpartyBonus    int64

	UniqueItems int64 // distinct items in accepted purchases and sales (listings excluded)
	ItemBonus   int64 // UniqueItems * UniqueItemBonus

	SelfTradesRejected int64 // trades whose counterparty is the member; zero points
	IgnoredEvents      int64 // events whose Member is not the scored member

	Total int64
}

// cpState tracks trades with one counterparty.
type cpState struct {
	trades int64 // prior accepted trades with this counterparty
	last   int64 // effective points of the most recent trade with it
}

// Score computes the member's breakdown from events, processed in the given
// order. Order matters only for which trade is "first" with a counterparty or
// item; the caller must sort by time. Events whose Member differs from member
// are ignored and counted. Self-trades are rejected and counted. Every event is
// validated, including ignored ones, so malformed input is never silently skipped.
func Score(p ActivityPolicy, member string, events []ActivityEvent) (ScoreBreakdown, error) {
	if err := p.Validate(); err != nil {
		return ScoreBreakdown{}, err
	}
	if member == "" {
		return ScoreBreakdown{}, fmt.Errorf("%w: scored member is empty", ErrInvalidEvent)
	}
	for i, ev := range events {
		if err := validateEvent(ev); err != nil {
			return ScoreBreakdown{}, fmt.Errorf("%w: event %d: %v", ErrInvalidEvent, i, err)
		}
	}

	b := ScoreBreakdown{PolicyVersion: p.Version}
	counterparties := make(map[string]*cpState)
	items := make(map[string]struct{})
	var err error

	for _, ev := range events {
		if ev.Member != member {
			b.IgnoredEvents++
			continue
		}
		if ev.Kind == ActivityListing {
			b.Listings++
			// Listings earn ListingWeight only: never the counterparty or item bonus.
			if b.Listings-b.CappedListings > int64(p.MaxListingsCounted) {
				b.CappedListings++
				continue
			}
			if b.ListingPoints, err = addChecked(b.ListingPoints, p.ListingWeight); err != nil {
				return ScoreBreakdown{}, err
			}
		} else {
			if ev.Counterparty == member {
				b.SelfTradesRejected++
				continue
			}
			var eff int64
			st, seen := counterparties[ev.Counterparty]
			if !seen {
				st = &cpState{}
				counterparties[ev.Counterparty] = st
				b.UniqueCounterparties++
				if b.CounterpartyBonus, err = addChecked(b.CounterpartyBonus, p.NewCounterpartyBonus); err != nil {
					return ScoreBreakdown{}, err
				}
				eff = p.TradeWeight
			} else {
				// st.trades >= 1 here: this is a repeat.
				eff, err = repeatPoints(p, st, &b)
				if err != nil {
					return ScoreBreakdown{}, err
				}
			}
			st.trades++
			st.last = eff
			b.Trades++
			if b.TradePoints, err = addChecked(b.TradePoints, eff); err != nil {
				return ScoreBreakdown{}, err
			}
			// Only accepted trades count toward unique items. A listing never
			// earns the item bonus, so listing-only activity cannot outscore trading.
			if _, known := items[ev.Item]; !known {
				items[ev.Item] = struct{}{}
				b.UniqueItems++
				if b.ItemBonus, err = addChecked(b.ItemBonus, p.UniqueItemBonus); err != nil {
					return ScoreBreakdown{}, err
				}
			}
		}
	}

	total := int64(0)
	for _, part := range []int64{b.ListingPoints, b.TradePoints, b.CounterpartyBonus, b.ItemBonus} {
		if total, err = addChecked(total, part); err != nil {
			return ScoreBreakdown{}, err
		}
	}
	b.Total = total
	return b, nil
}

// repeatPoints returns the effective points of a repeat trade with a counterparty
// already traded with, and records the withheld points and the cap in b.
func repeatPoints(p ActivityPolicy, st *cpState, b *ScoreBreakdown) (int64, error) {
	var err error
	if st.trades > int64(p.MaxRepeatsCounted) {
		b.CappedTrades++
		if b.DecayedPoints, err = addChecked(b.DecayedPoints, p.TradeWeight); err != nil {
			return 0, err
		}
		return 0, nil
	}
	b.RepeatTrades++
	eff, err := mulDivTrunc(st.last, p.RepeatDecayNum, p.RepeatDecayDen)
	if err != nil {
		return 0, err
	}
	if b.DecayedPoints, err = addChecked(b.DecayedPoints, p.TradeWeight-eff); err != nil {
		return 0, err
	}
	return eff, nil
}

func validateEvent(ev ActivityEvent) error {
	if ev.Member == "" {
		return errors.New("member is empty")
	}
	if ev.Item == "" {
		return errors.New("item is empty")
	}
	switch ev.Kind {
	case ActivityListing:
		if ev.Counterparty != "" {
			return errors.New("listing must not have a counterparty")
		}
	case ActivityPurchase, ActivitySale:
		if ev.Counterparty == "" {
			return errors.New("trade needs a counterparty")
		}
	default:
		return fmt.Errorf("unknown kind %q", string(ev.Kind))
	}
	return nil
}
