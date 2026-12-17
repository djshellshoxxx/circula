"""CPS-002 mutual credit ledger schema, reference evaluator, and Go AddBounded cross-check."""
import copy
import hashlib
import json
import random
import subprocess
import sys
import tempfile
from pathlib import Path

from jsonschema import Draft202012Validator, ValidationError
from reference import strict_json

ROOT = Path(__file__).resolve().parents[1]
REPO_ROOT = ROOT.parents[1]
MAX_BALANCE = 1 << 62


def git_blob_sha1(path: Path) -> str:
    raw = path.read_bytes()
    return hashlib.sha1(f"blob {len(raw)}\0".encode("ascii") + raw).hexdigest()


def parse_canonical_int(s: str) -> int:
    if not isinstance(s, str):
        raise ValueError("expected string integer")
    n = int(s)
    if str(n) != s:
        raise ValueError(f"noncanonical integer string: {s}")
    return n


class MutualCreditLedger:
    def __init__(self, default_limit: int, accounts: list[dict]):
        self.default_limit = default_limit
        self.accounts = {}
        self.initial_balances = {}
        for a in accounts:
            bal = parse_canonical_int(a["balance"])
            ovr = None if a["limit_override"] is None else parse_canonical_int(a["limit_override"])
            self.accounts[a["id"]] = {
                "id": a["id"],
                "is_system": a["is_system"],
                "balance": bal,
                "limit_override": ovr,
                "limit_override_until_ms": a["limit_override_until_ms"],
            }
            self.initial_balances[a["id"]] = bal
        self.transactions = {}
        self.entries = []
        self.idem = {}
        self.ledger_seq = 0
        self.bounded_checks = []

    def effective_limit(self, acc: dict, now_ms: int) -> int:
        ovr = acc["limit_override"]
        until = acc["limit_override_until_ms"]
        if ovr is not None and (until is None or now_ms < until):
            return ovr
        return self.default_limit

    def add_bounded(self, a: int, delta: int) -> tuple[int, bool]:
        nxt = a + delta
        ok = -MAX_BALANCE <= nxt <= MAX_BALANCE
        self.bounded_checks.append((a, delta, nxt if ok else 0, ok))
        return (nxt, True) if ok else (0, False)

    def balances_snapshot(self) -> dict[str, str]:
        return {aid: str(acc["balance"]) for aid, acc in self.accounts.items()}

    def check_invariants(self):
        # LED-1: entry sum == 0 per tx and network-wide; network balance sum matches initial sum (0 for closed balanced net)
        net_balance_sum = sum(a["balance"] for a in self.accounts.values())
        initial_sum = sum(self.initial_balances.values())
        assert net_balance_sum == initial_sum, f"balance conservation violated: {net_balance_sum} != {initial_sum}"
        assert sum(e["amount"] for e in self.entries) == 0, "LED-1 entry sum != 0"
        # LED-3: cached balance == initial balance + sum of entries
        by_acc = {aid: self.initial_balances[aid] for aid in self.accounts}
        for e in self.entries:
            by_acc[e["account_id"]] += e["amount"]
        for aid, acc in self.accounts.items():
            assert acc["balance"] == by_acc[aid], f"LED-3 mismatch on {aid}: {acc['balance']} != {by_acc[aid]}"

    def execute_step(self, step: dict) -> dict:
        op = step["op"]
        actor = step["actor"]
        now_ms = step["now_ms"]
        key = step["idempotency_key"]

        if key == "":
            return {"ok": False, "error": "key_required", "balances": self.balances_snapshot()}

        # Canonical payload fingerprint matching service/idempotency.go intent
        if op == "post_trade":
            payload = {"op": op, "payer": step["payer"], "payee": step["payee"], "amount": step["amount"]}
        else:
            payload = {"op": op, "original_tx_id": step["original_tx_id"], "amount": step["amount"]}
        fp = hashlib.sha256(json.dumps(payload, sort_keys=True, separators=(",", ":")).encode("utf-8")).hexdigest()

        idem_scope = (actor, op, key)
        if idem_scope in self.idem:
            rec = self.idem[idem_scope]
            if rec["fingerprint"] != fp:
                return {"ok": False, "error": "key_reused", "balances": self.balances_snapshot()}
            orig = self.transactions[rec["tx_id"]]
            res = {
                "ok": True,
                "replayed": True,
                "tx_status": orig["status"],
                "balances": self.balances_snapshot(),
            }
            if op == "reverse":
                parent = self.transactions[orig["original_tx_id"]]
                res["original_status"] = parent["status"]
                res["original_reversed_total"] = str(parent["reversed_total"])
            return res

        amount = parse_canonical_int(step["amount"])
        if op == "post_trade":
            payer_id = step["payer"]
            payee_id = step["payee"]
            if payer_id not in self.accounts or payee_id not in self.accounts:
                return {"ok": False, "error": "not_found", "balances": self.balances_snapshot()}
            if payer_id == payee_id:
                return {"ok": False, "error": "self_transfer", "balances": self.balances_snapshot()}
            if amount <= 0:
                return {"ok": False, "error": "invalid_amount", "balances": self.balances_snapshot()}
            payer = self.accounts[payer_id]
            payee = self.accounts[payee_id]
            next_payer, ok1 = self.add_bounded(payer["balance"], -amount)
            next_payee, ok2 = self.add_bounded(payee["balance"], amount)
            if not ok1 or not ok2:
                return {"ok": False, "error": "balance_bound", "balances": self.balances_snapshot()}
            if not payer["is_system"]:
                limit = self.effective_limit(payer, now_ms)
                if next_payer < -limit:
                    return {"ok": False, "error": "insufficient_credit", "balances": self.balances_snapshot()}

            self.ledger_seq += 1
            tx_id = step["tx_id"]
            self.entries.append({"tx_id": tx_id, "account_id": payer_id, "amount": -amount, "seq": self.ledger_seq})
            self.entries.append({"tx_id": tx_id, "account_id": payee_id, "amount": amount, "seq": self.ledger_seq})
            payer["balance"] = next_payer
            payee["balance"] = next_payee
            self.transactions[tx_id] = {
                "id": tx_id,
                "kind": "trade",
                "status": "completed",
                "payer": payer_id,
                "payee": payee_id,
                "amount": amount,
                "reversed_total": 0,
                "original_tx_id": "",
            }
            self.idem[idem_scope] = {"fingerprint": fp, "tx_id": tx_id}
            self.check_invariants()
            return {
                "ok": True,
                "replayed": False,
                "tx_status": "completed",
                "balances": self.balances_snapshot(),
            }

        # op == "reverse"
        orig_id = step["original_tx_id"]
        if orig_id not in self.transactions:
            return {"ok": False, "error": "not_found", "balances": self.balances_snapshot()}
        orig = self.transactions[orig_id]
        if orig["kind"] == "reversal":
            return {"ok": False, "error": "invalid_state", "balances": self.balances_snapshot()}
        if orig["status"] not in ("completed", "disputed"):
            return {"ok": False, "error": "invalid_state", "balances": self.balances_snapshot()}
        remaining = orig["amount"] - orig["reversed_total"]
        if amount <= 0 or amount > remaining:
            return {"ok": False, "error": "invalid_amount", "balances": self.balances_snapshot()}
        debited = self.accounts[orig["payee"]]
        credited = self.accounts[orig["payer"]]
        next_debited, ok1 = self.add_bounded(debited["balance"], -amount)
        next_credited, ok2 = self.add_bounded(credited["balance"], amount)
        if not ok1 or not ok2:
            return {"ok": False, "error": "balance_bound", "balances": self.balances_snapshot()}
        if not debited["is_system"]:
            limit = self.effective_limit(debited, now_ms)
            if next_debited < -limit:
                return {"ok": False, "error": "insufficient_credit", "balances": self.balances_snapshot()}

        self.ledger_seq += 1
        rev_id = step["tx_id"]
        self.entries.append({"tx_id": rev_id, "account_id": debited["id"], "amount": -amount, "seq": self.ledger_seq})
        self.entries.append({"tx_id": rev_id, "account_id": credited["id"], "amount": amount, "seq": self.ledger_seq})
        debited["balance"] = next_debited
        credited["balance"] = next_credited
        orig["reversed_total"] += amount
        if orig["reversed_total"] == orig["amount"]:
            orig["status"] = "reversed"
        self.transactions[rev_id] = {
            "id": rev_id,
            "kind": "reversal",
            "status": "completed",
            "payer": debited["id"],
            "payee": credited["id"],
            "amount": amount,
            "reversed_total": 0,
            "original_tx_id": orig["id"],
        }
        self.idem[idem_scope] = {"fingerprint": fp, "tx_id": rev_id}
        self.check_invariants()
        return {
            "ok": True,
            "replayed": False,
            "tx_status": "completed",
            "original_status": orig["status"],
            "original_reversed_total": str(orig["reversed_total"]),
            "balances": self.balances_snapshot(),
        }


def verify_ledger_snapshot(snap: dict) -> tuple[bool, list[str]]:
    findings = []
    default_limit = parse_canonical_int(snap["default_credit_limit"])
    accounts = {a["id"]: a for a in snap["accounts"]}
    entry_sum_by_acc = {aid: 0 for aid in accounts}
    entries_by_tx: dict[str, list[dict]] = {}
    entries_by_acc: dict[str, list[dict]] = {aid: [] for aid in accounts}

    for e in snap["entries"]:
        amt = parse_canonical_int(e["amount"])
        entry_sum_by_acc[e["account_id"]] += amt
        entries_by_tx.setdefault(e["tx_id"], []).append(e)
        entries_by_acc[e["account_id"]].append(e)

    # LED-3: cached balance == sum of entries
    for a in snap["accounts"]:
        cached = parse_canonical_int(a["balance"])
        summed = entry_sum_by_acc[a["id"]]
        if cached != summed:
            findings.append(f"account {a['id']} cached balance {cached} != sum of entries {summed}")

    # LED-1: posted tx entry checks
    for tx in snap["transactions"]:
        tx_entries = entries_by_tx.get(tx["id"], [])
        if tx["status"] in ("completed", "disputed", "reversed"):
            if len(tx_entries) != 2:
                findings.append(f"transaction {tx['id']} has {len(tx_entries)} entries (expected 2)")
            s = sum(parse_canonical_int(e["amount"]) for e in tx_entries)
            if s != 0:
                findings.append(f"transaction {tx['id']} entry sum {s} != 0")

    # LED-1: network totals == 0
    total_bal = sum(parse_canonical_int(a["balance"]) for a in snap["accounts"])
    total_ent = sum(parse_canonical_int(e["amount"]) for e in snap["entries"])
    if total_bal != 0 or total_ent != 0:
        findings.append(f"network totals not zero: balances {total_bal}, entries {total_ent}")

    # LED-2 / DOM-020: reversal totals
    rev_sum_by_orig: dict[str, int] = {}
    for tx in snap["transactions"]:
        if tx["kind"] == "reversal" and tx["status"] == "completed":
            rev_sum_by_orig[tx["original_tx_id"]] = rev_sum_by_orig.get(tx["original_tx_id"], 0) + parse_canonical_int(
                tx["amount"]
            )
    for tx in snap["transactions"]:
        if tx["kind"] != "reversal":
            rev_tot = parse_canonical_int(tx["reversed_total"])
            actual_rev = rev_sum_by_orig.get(tx["id"], 0)
            if rev_tot != actual_rev:
                findings.append(
                    f"transaction {tx['id']} reversed_total {rev_tot} != sum of completed reversals {actual_rev}"
                )

    # LED-5: historical forward debit limit check
    for a in snap["accounts"]:
        acc_entries = sorted(entries_by_acc[a["id"]], key=lambda e: (e["ledger_seq"], e["id"]))
        bal = 0
        ovr = None if a["limit_override"] is None else parse_canonical_int(a["limit_override"])
        until = a["limit_override_until_ms"]
        for e in acc_entries:
            amt = parse_canonical_int(e["amount"])
            nxt = bal + amt
            bal = nxt
            if amt < 0 and not a["is_system"]:
                eff_lim = ovr if (ovr is not None and (until is None or e["posted_at_ms"] < until)) else default_limit
                if nxt < -eff_lim:
                    findings.append(
                        f"entry {e['id']} historical credit check: debit leaves account {a['id']} at {nxt} "
                        f"below its then-effective limit {eff_lim}"
                    )

    return len(findings) == 0, findings


def cross_check_go_bounded(checks: list[tuple[int, int, int, bool]], binary: Path | None):
    if not checks:
        return
    wire = [{"op": "bounded", "a": str(a), "b": str(b)} for a, b, _, _ in checks]
    expected = [{"value": str(val), "ok": ok} for _, _, val, ok in checks]

    def run_bin(bin_path: Path):
        proc = subprocess.run(
            [str(bin_path)],
            input=json.dumps(wire).encode("utf-8"),
            capture_output=True,
            check=True,
            timeout=30,
        )
        got = strict_json(proc.stdout)
        if json.dumps(got, sort_keys=True) != json.dumps(expected, sort_keys=True):
            raise AssertionError("Go AddBounded mismatch against mutual-credit ledger checks")

    if binary is not None:
        run_bin(binary)
    else:
        with tempfile.TemporaryDirectory(prefix="cps-mc-") as tmp:
            bin_path = Path(tmp) / "money_adapter"
            subprocess.run(
                ["go", "build", "-o", str(bin_path), str(ROOT / "conformance" / "money_adapter.go")],
                cwd=str(REPO_ROOT),
                check=True,
                timeout=120,
            )
            run_bin(bin_path)


def run_randomized_ledger_invariants(seed: int = 167002, sequences: int = 200):
    rng = random.Random(seed)
    total_steps = 0
    for s_idx in range(sequences):
        default_limit = rng.choice([0, 50, 100, 500])
        accounts = [
            {"id": "acc-sys", "is_system": True, "balance": "0", "limit_override": None, "limit_override_until_ms": None},
            {"id": "acc-a", "is_system": False, "balance": "0", "limit_override": rng.choice([None, "200"]), "limit_override_until_ms": rng.choice([None, 50])},
            {"id": "acc-b", "is_system": False, "balance": "0", "limit_override": None, "limit_override_until_ms": None},
            {"id": "acc-c", "is_system": False, "balance": "0", "limit_override": None, "limit_override_until_ms": None},
        ]
        ledger = MutualCreditLedger(default_limit, accounts)
        completed_trades = []
        for step_idx in range(25):
            now_ms = step_idx * 5
            if completed_trades and rng.randrange(4) == 0:
                orig_id = rng.choice(completed_trades)
                step = {
                    "op": "reverse",
                    "actor": "mem-admin",
                    "now_ms": now_ms,
                    "idempotency_key": f"r-{s_idx}-{step_idx}",
                    "tx_id": f"rev-{s_idx}-{step_idx}",
                    "original_tx_id": orig_id,
                    "amount": str(rng.randint(1, 150)),
                }
            else:
                p, q = rng.sample(["acc-sys", "acc-a", "acc-b", "acc-c"], 2)
                step = {
                    "op": "post_trade",
                    "actor": "mem-gen",
                    "now_ms": now_ms,
                    "idempotency_key": f"k-{s_idx}-{step_idx}",
                    "tx_id": f"tx-{s_idx}-{step_idx}",
                    "payer": p,
                    "payee": q,
                    "amount": str(rng.randint(1, 150)),
                }
            res = ledger.execute_step(step)
            total_steps += 1
            if res["ok"] and step["op"] == "post_trade":
                completed_trades.append(step["tx_id"])
            # Replay identical step to verify LED-4 idempotency
            if res["ok"]:
                replay_res = ledger.execute_step(step)
                assert replay_res["ok"] and replay_res["replayed"] is True
                assert replay_res["balances"] == res["balances"]
            ledger.check_invariants()
    return total_steps


def qualify(money_binary_arg: str | None = None) -> dict:
    model = strict_json((ROOT / "mutual-credit-model.json").read_bytes())
    schema = strict_json((ROOT / "mutual-credit-model.schema.json").read_bytes())
    vectors_doc = strict_json((ROOT / "mutual-credit-vectors.json").read_bytes())

    Draft202012Validator.check_schema(schema)
    validator = Draft202012Validator(schema)
    validator.validate(model)
    validator.validate(vectors_doc)

    for rel, pinned in model["source_blobs"].items():
        actual = git_blob_sha1(REPO_ROOT / rel)
        if actual != pinned:
            raise AssertionError(f"source blob mismatch for {rel}: {actual} != {pinned}")

    if model["baseline"] != vectors_doc["baseline"]:
        raise AssertionError("baseline mismatch between model and vectors")

    all_bounded_checks = []
    scenario_ids = set()
    total_steps = 0
    for sc in vectors_doc["scenarios"]:
        if sc["id"] in scenario_ids:
            raise AssertionError(f"duplicate scenario id: {sc['id']}")
        scenario_ids.add(sc["id"])
        ledger = MutualCreditLedger(parse_canonical_int(sc["default_credit_limit"]), sc["accounts"])
        ledger.check_invariants()
        for idx, step in enumerate(sc["steps"]):
            got = ledger.execute_step(step)
            want = step["expected"]
            if got != want:
                raise AssertionError(f"scenario {sc['id']} step {idx} mismatch: got {got}, want {want}")
            total_steps += 1
        all_bounded_checks.extend(ledger.bounded_checks)

    cross_check_go_bounded(
        all_bounded_checks,
        Path(money_binary_arg) if money_binary_arg is not None else None,
    )

    snap_ids = set()
    for snap in vectors_doc["ledger_snapshots"]:
        if snap["id"] in snap_ids:
            raise AssertionError(f"duplicate snapshot id: {snap['id']}")
        snap_ids.add(snap["id"])
        ok, findings = verify_ledger_snapshot(snap)
        if ok != snap["expected_ok"] or findings != snap["expected_findings"]:
            raise AssertionError(
                f"snapshot {snap['id']} mismatch: got ({ok}, {findings}), expected ({snap['expected_ok']}, {snap['expected_findings']})"
            )

    randomized_steps = run_randomized_ledger_invariants()

    controls = 0
    for raw in (b'{"a":1,"a":2}', b'{"a":NaN}', b'{"a":1.0}', b'"\\ud800"', b'{} {}'):
        try:
            strict_json(raw)
        except ValueError:
            controls += 1
        else:
            raise AssertionError("bad JSON accepted")

    for mutate in (
        lambda d: d.update(baseline=d["baseline"] + "\n"),
        lambda d: d["scenarios"][0]["accounts"][0].update(balance="01"),
        lambda d: d["scenarios"][0]["steps"][0].update(extra=True),
        lambda d: d["ledger_snapshots"][0].update(expected_ok="true"),
    ):
        bad = copy.deepcopy(vectors_doc)
        mutate(bad)
        try:
            validator.validate(bad)
        except ValidationError:
            controls += 1
        else:
            raise AssertionError("invalid schema mutation accepted")

    bad_model = copy.deepcopy(model)
    bad_model["contracts"]["effective_limit"]["system_account_exempt"] = "yes"
    bad_model["constants"]["max_balance"] = "0"
    try:
        validator.validate(bad_model)
    except ValidationError:
        controls += 1
    else:
        raise AssertionError("invalid model mutation accepted")

    # Corrupted expected balance detection control
    bad_step = copy.deepcopy(vectors_doc["scenarios"][0]["steps"][0])
    bad_step["expected"]["balances"]["acc-alice"] = "-99"
    test_ledger = MutualCreditLedger(
        parse_canonical_int(vectors_doc["scenarios"][0]["default_credit_limit"]),
        vectors_doc["scenarios"][0]["accounts"],
    )
    if test_ledger.execute_step(bad_step) == bad_step["expected"]:
        raise AssertionError("corrupted expected balance accepted")
    controls += 1

    return {
        "scenarios": len(scenario_ids),
        "scenario_steps": total_steps,
        "go_bounded_checks": len(all_bounded_checks),
        "ledger_snapshots": len(snap_ids),
        "randomized_steps": randomized_steps,
        "negative_controls": controls,
    }


if __name__ == "__main__":
    print(json.dumps(qualify(sys.argv[1] if len(sys.argv) == 2 else None), sort_keys=True))
