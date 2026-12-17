"""CPS-005 recovered activity-weighting scorer: independent Python evaluator.

Draft recovery of internal/econ/activity.go at origin/main 41bee415. No numeric
weight is approved; every policy value in the vectors is a fixture, not policy.
Written from the CPS-005 prose rules with Python unbounded integers, so a
disagreement with the Go adapter is a finding, not a shared-code artefact. The
author read the Go source first; this is a second implementation, not clean room.
Run with --write PATH to (re)generate activity-vectors.json deterministically.
"""
import json
import sys

MAX_POLICY_VALUE = 2**31 - 1
MAX_REPEATS_CAP = 2**20
MAX_LISTINGS_CAP = 2**20
INT64_MIN, INT64_MAX = -2**63, 2**63 - 1
SOURCE_SHA = "41bee41549c3e4c70c66cb2b31e860d5ec72e07f"
BREAKDOWN_ZERO = ("listings", "capped_listings", "listing_points", "trades", "trade_points",
                  "repeat_trades", "capped_trades", "decayed_points", "unique_counterparties",
                  "counterparty_bonus", "unique_items", "item_bonus", "self_trades_rejected",
                  "ignored_events", "total")


class Overflow(Exception):
    pass


def add(a, b):
    r = a + b
    if r < INT64_MIN or r > INT64_MAX:
        raise Overflow
    return r


def validate_policy(p):
    """Return the snake_case name of the first violated field, or None."""
    if p["version"] == "":
        return "version"
    if p["listing_weight"] < 0 or p["listing_weight"] > MAX_POLICY_VALUE:
        return "listing_weight"
    if p["trade_weight"] < 1 or p["trade_weight"] > MAX_POLICY_VALUE:
        return "trade_weight"
    if p["listing_weight"] >= p["trade_weight"]:
        return "listing_weight"
    for f in ("new_counterparty_bonus", "unique_item_bonus"):
        if p[f] < 1 or p[f] > MAX_POLICY_VALUE:
            return f
    if p["repeat_decay_den"] < 1 or p["repeat_decay_den"] > MAX_POLICY_VALUE:
        return "repeat_decay_den"
    if p["repeat_decay_num"] < 1 or p["repeat_decay_num"] >= p["repeat_decay_den"]:
        return "repeat_decay_num"
    if p["max_repeats_counted"] < 0 or p["max_repeats_counted"] > MAX_REPEATS_CAP:
        return "max_repeats_counted"
    if p["max_listings_counted"] < 1 or p["max_listings_counted"] > MAX_LISTINGS_CAP:
        return "max_listings_counted"
    return None


def event_ok(e):
    if e["member"] == "" or e["item"] == "":
        return False
    if e["kind"] == "listing":
        return e["counterparty"] == ""
    if e["kind"] in ("purchase", "sale"):
        return e["counterparty"] != ""
    return False


def aggregate_rule_holds(p):
    # Open owner decision, not enforced by Validate: MaxListingsCounted*ListingWeight < TradeWeight.
    return p["max_listings_counted"] * p["listing_weight"] < p["trade_weight"]


def score(p, member, events):
    if member == "" or not all(event_ok(e) for e in events):
        return {"ok": False, "error": "invalid_event"}
    b = dict.fromkeys(BREAKDOWN_ZERO, 0)
    seen_cp = {}
    items = set()
    try:
        for e in events:
            if e["member"] != member:
                b["ignored_events"] += 1
                continue
            if e["kind"] == "listing":
                b["listings"] += 1
                if b["listings"] - b["capped_listings"] > p["max_listings_counted"]:
                    b["capped_listings"] += 1
                    continue
                b["listing_points"] = add(b["listing_points"], p["listing_weight"])
                continue
            if e["counterparty"] == member:
                b["self_trades_rejected"] += 1
                continue
            if e["counterparty"] not in seen_cp:
                seen_cp[e["counterparty"]] = [0, 0]
                b["unique_counterparties"] += 1
                b["counterparty_bonus"] = add(b["counterparty_bonus"], p["new_counterparty_bonus"])
                eff = p["trade_weight"]
            elif seen_cp[e["counterparty"]][0] > p["max_repeats_counted"]:
                b["capped_trades"] += 1
                b["decayed_points"] = add(b["decayed_points"], p["trade_weight"])
                eff = 0
            else:
                b["repeat_trades"] += 1
                eff = seen_cp[e["counterparty"]][1] * p["repeat_decay_num"] // p["repeat_decay_den"]
                b["decayed_points"] = add(b["decayed_points"], p["trade_weight"] - eff)
            seen_cp[e["counterparty"]][0] += 1
            seen_cp[e["counterparty"]][1] = eff
            b["trades"] += 1
            b["trade_points"] = add(b["trade_points"], eff)
            if e["item"] not in items:
                items.add(e["item"])
                b["unique_items"] += 1
                b["item_bonus"] = add(b["item_bonus"], p["unique_item_bonus"])
        total = 0
        for k in ("listing_points", "trade_points", "counterparty_bonus", "item_bonus"):
            total = add(total, b[k])
        b["total"] = total
    except Overflow:
        return {"ok": False, "error": "overflow"}
    b["policy_version"] = p["version"]
    return {"ok": True, "breakdown": b, "aggregate_listing_cap_rule_holds": aggregate_rule_holds(p)}


def evaluate(case):
    p = case["policy"]
    if case["op"] == "validate":
        bad = validate_policy(p)
        if bad:
            return {"ok": False, "error": "policy", "field": bad}
        return {"ok": True, "aggregate_listing_cap_rule_holds": aggregate_rule_holds(p)}
    bad = validate_policy(p)
    if bad:
        return {"ok": False, "error": "policy", "field": bad}
    return score(p, case["member"], case["events"])


# ---- fixture definitions (values are fixtures, NOT approved policy) ----
FIX = dict(version="fixture", listing_weight=1, trade_weight=10, new_counterparty_bonus=5,
           unique_item_bonus=2, repeat_decay_num=1, repeat_decay_den=2,
           max_repeats_counted=2, max_listings_counted=5)


def pol(**kw):
    d = dict(FIX)
    d.update(kw)
    return d


def ev(kind, member, cp, item):
    return {"kind": kind, "member": member, "counterparty": cp, "item": item}


def L(m, item):
    return ev("listing", m, "", item)


def P(m, cp, item):
    return ev("purchase", m, cp, item)


def S(m, cp, item):
    return ev("sale", m, cp, item)


def V(id_, note, policy, **kw):
    return dict(id=id_, note=note, op="validate", policy=policy)


def SC(id_, note, policy, member, events):
    return dict(id=id_, note=note, op="score", policy=policy, member=member, events=events)


def case_defs():
    mx = MAX_POLICY_VALUE
    out = [
        V("pol-valid-fixture", "fixture policy; aggregate rule holds (1*5<10)", pol()),
        V("pol-valid-aggregate-rule-fails", "valid per source; open aggregate rule fails (20*5>=6), not enforced",
          pol(listing_weight=5, trade_weight=6, max_listings_counted=20)),
        V("pol-valid-min", "smallest valid values", pol(listing_weight=0, trade_weight=1, new_counterparty_bonus=1,
          unique_item_bonus=1, repeat_decay_num=1, repeat_decay_den=2, max_repeats_counted=0, max_listings_counted=1)),
        V("pol-valid-max", "largest valid values", pol(listing_weight=mx - 1, trade_weight=mx, new_counterparty_bonus=mx,
          unique_item_bonus=mx, repeat_decay_num=mx - 1, repeat_decay_den=mx, max_repeats_counted=MAX_REPEATS_CAP,
          max_listings_counted=MAX_LISTINGS_CAP)),
        V("pol-bad-version-empty", "empty version", pol(version="")),
        V("pol-bad-listing-negative", "listing weight -1", pol(listing_weight=-1)),
        V("pol-bad-listing-over-max", "listing weight 2^31", pol(listing_weight=mx + 1, trade_weight=mx)),
        V("pol-bad-trade-zero", "trade weight 0", pol(listing_weight=0, trade_weight=0)),
        V("pol-bad-trade-over-max", "trade weight 2^31", pol(trade_weight=mx + 1)),
        V("pol-bad-listing-equals-trade", "listing weight equals trade weight", pol(listing_weight=10, trade_weight=10)),
        V("pol-bad-listing-above-trade", "listing weight above trade weight", pol(listing_weight=11, trade_weight=10)),
        V("pol-bad-ncb-zero", "new counterparty bonus 0", pol(new_counterparty_bonus=0)),
        V("pol-bad-ncb-over-max", "new counterparty bonus 2^31", pol(new_counterparty_bonus=mx + 1)),
        V("pol-bad-ub-zero", "unique item bonus 0", pol(unique_item_bonus=0)),
        V("pol-bad-ub-over-max", "unique item bonus 2^31", pol(unique_item_bonus=mx + 1)),
        V("pol-bad-den-zero", "decay denominator 0 reported before numerator", pol(repeat_decay_den=0, repeat_decay_num=0)),
        V("pol-bad-den-over-max", "decay denominator 2^31", pol(repeat_decay_den=mx + 1)),
        V("pol-bad-num-zero", "decay numerator 0", pol(repeat_decay_num=0)),
        V("pol-bad-num-equals-den", "decay numerator equals denominator", pol(repeat_decay_num=2, repeat_decay_den=2)),
        V("pol-bad-repeats-negative", "max repeats -1", pol(max_repeats_counted=-1)),
        V("pol-bad-repeats-over-cap", "max repeats 2^20+1", pol(max_repeats_counted=MAX_REPEATS_CAP + 1)),
        V("pol-bad-listings-zero", "max listings 0 (owner must state a bound)", pol(max_listings_counted=0)),
        V("pol-bad-listings-over-cap", "max listings 2^20+1", pol(max_listings_counted=MAX_LISTINGS_CAP + 1)),
        V("pol-bad-first-violation-wins", "version empty and trade weight 0: first rule in order is reported",
          pol(version="", trade_weight=0, listing_weight=0)),
        V("pol-bad-trade-range-before-ordinal", "trade weight 0 reported before listing>=trade ordinal rule",
          pol(listing_weight=3, trade_weight=0)),
        SC("score-empty", "no events", pol(), "a", []),
        SC("score-worked-example", "mirrors Go TestScoreWorkedExample; total 40", pol(), "a", [
            L("a", "x"), P("a", "b", "y"), S("a", "b", "y"), P("a", "c", "z"), S("a", "a", "x"), S("b", "a", "q")]),
        SC("score-listings-cap", "5 listings with cap 2: 3 capped, no bonuses", pol(max_listings_counted=2), "a",
           [L("a", "i%d" % i) for i in range(5)]),
        SC("score-listings-no-item-bonus", "listing item later traded still earns the item bonus once, on the trade",
           pol(), "a", [L("a", "x"), P("a", "b", "x")]),
        SC("score-repeat-decay-half", "same counterparty x5, decay 1/2, cap 2: 10,5,2,0,0", pol(), "a",
           [P("a", "b", "x"), S("a", "b", "x"), P("a", "b", "x"), S("a", "b", "x"), P("a", "b", "x")]),
        SC("score-repeat-decay-9-10", "truncation: 10,9,8,7 with 9/10 and cap 3", pol(repeat_decay_num=9, repeat_decay_den=10,
           max_repeats_counted=3), "a", [P("a", "b", "x")] * 4),
        SC("score-repeat-cap-zero", "max repeats 0: every repeat capped and withheld in full", pol(max_repeats_counted=0), "a",
           [P("a", "b", "x"), P("a", "b", "y"), S("a", "b", "z")]),
        SC("score-decay-per-counterparty", "decay state is per counterparty", pol(), "a",
           [P("a", "b", "x"), P("a", "c", "x"), P("a", "b", "x"), P("a", "c", "x")]),
        SC("score-self-trade", "self trade scores zero and earns no bonus or item", pol(), "a", [S("a", "a", "x"), P("a", "a", "y")]),
        SC("score-ignored-events", "other members' events are ignored and counted", pol(), "a",
           [P("b", "a", "x"), L("c", "y"), P("a", "b", "z")]),
        SC("score-case-and-unicode-distinct", "counterparty ids compared bytewise: case and NFC/NFD differ", pol(), "a",
           [P("a", "Bob", "x"), P("a", "bob", "x"), P("a", "\u00e9", "x"), P("a", "e\u0301", "x")]),
        SC("score-item-unique-across-counterparties", "item bonus once per item across counterparties", pol(), "a",
           [P("a", "b", "x"), P("a", "c", "x"), S("a", "d", "y")]),
        SC("score-min-policy", "smallest valid policy", pol(listing_weight=0, trade_weight=1, new_counterparty_bonus=1,
           unique_item_bonus=1, max_repeats_counted=0, max_listings_counted=1), "a", [L("a", "x"), P("a", "b", "x"), P("a", "b", "x")]),
        SC("score-listings-outscore-repeats", "open aggregate rule: 20 listings (100) beat 20 repeat trades (63) when 20*5>=6",
           pol(listing_weight=5, trade_weight=6, new_counterparty_bonus=7, unique_item_bonus=50, max_repeats_counted=0,
               max_listings_counted=20), "a",
           [L("a", "l%d" % i) for i in range(20)]),
        SC("score-repeats-with-same-item", "companion to the one above: 20 trades with one counterparty and one item", 
           pol(listing_weight=5, trade_weight=6, new_counterparty_bonus=7, unique_item_bonus=50, max_repeats_counted=0,
               max_listings_counted=20), "a", [P("a", "b", "x")] * 20),
        SC("bad-event-empty-member", "event with empty member, even for another member", pol(), "a", [P("", "b", "x")]),
        SC("bad-event-empty-item", "event with empty item", pol(), "a", [P("a", "b", "")]),
        SC("bad-event-listing-with-counterparty", "listing carrying a counterparty", pol(), "a", [ev("listing", "a", "b", "x")]),
        SC("bad-event-trade-without-counterparty", "purchase without counterparty", pol(), "a", [ev("purchase", "a", "", "x")]),
        SC("bad-event-unknown-kind", "unknown kind refund", pol(), "a", [ev("refund", "a", "b", "x")]),
        SC("bad-event-ignored-still-validated", "malformed event for another member still refuses", pol(), "a",
           [P("a", "b", "x"), ev("sale", "c", "", "q")]),
        SC("bad-member-empty", "scored member empty", pol(), "", []),
        SC("bad-policy-beats-bad-event", "policy checked before events", pol(version=""), "", [ev("refund", "", "", "")]),
    ]
    return out


def build_vectors():
    vectors = []
    for c in case_defs():
        c = dict(c)
        c["expected"] = evaluate(c)
        # stable key order for review
        order = ("id", "note", "op", "policy", "member", "events", "expected")
        vectors.append({k: c[k] for k in order if k in c})
    return {
        "protocol": "CPS-005",
        "version": "0.1-draft",
        "status": "recovered draft; fixtures are not policy; no numeric weight is approved; not normative",
        "source": {"file": "internal/econ/activity.go", "origin_main": SOURCE_SHA},
        "limits": {"max_policy_value": MAX_POLICY_VALUE, "max_repeats_cap": MAX_REPEATS_CAP,
                   "max_listings_cap": MAX_LISTINGS_CAP},
        "vectors": vectors,
    }


def render():
    return json.dumps(build_vectors(), indent=2, ensure_ascii=True) + "\n"


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "--write":
        with open(sys.argv[2], "w", encoding="utf-8", newline="\n") as f:
            f.write(render())
    else:
        print(__doc__)
