"""CPS-001/002: execute the three pinned direct SUM queries on synthetic SQLite."""
import hashlib
import random
import re
import sqlite3
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PIN = "7f3c9445493242815bfb59a0d2c0d4e823e5f6f8"
CAP = 1 << 62
METHODS = ("BalanceMismatches", "txProblemsFast", "reversalMismatchesFast")


def queries(source):
    blob = hashlib.sha1(b"blob " + str(len(source)).encode() + b"\0" + source).hexdigest()
    if blob != PIN:
        raise ValueError("source pin mismatch")
    text = source.decode("utf-8")
    return [re.search(r"func \(t \*txImpl\) " + name + r"\(.*?t\.query\(`([^`]+)`", text, re.S)[1] for name in METHODS]


def observe(db, sql, index, values, cached, status, amount=0):
    db.executescript("DELETE FROM accounts; DELETE FROM entries; DELETE FROM transactions;")
    db.executemany("INSERT INTO accounts VALUES (?,?,?)", [("a", "net", cached), ("foreign", "other", 99)])
    db.executemany("INSERT INTO transactions VALUES (?,?,?,?,?,?,?,?,?,?)", [
        ("t", "net", status, "trade", "a", "b", None, amount, cached, 1),
        ("foreign", "other", "completed", "trade", "foreign", "b", None, 0, 99, 1)])
    if index != 2:
        db.executemany(
            "INSERT INTO entries VALUES (?,?,?,?,?,?)",
            [(str(i), "net", "a", "t", v, 1) for i, v in enumerate(values)]
            + [
                ("f", "other", "foreign", "foreign", 99, 1),
                # Cross-network entry sharing account_id/tx_id must be excluded by network_id join guard.
                ("f_cross", "other", "a", "t", 77, 1),
            ],
        )
        expected = [("a", cached, sum(values))] if index == 0 and cached != sum(values) else []
        if index == 1:
            payer_legs = sum(1 for v in values if v == -amount)
            min_seq = 1 if values else None
            max_seq = 1 if values else None
            expected = [("t", status, "a", "b", amount, 1, len(values), sum(values), payer_legs, 0, min_seq, max_seq)]
    else:
        db.executemany(
            "INSERT INTO transactions VALUES (?,?,?,?,?,?,?,?,?,?)",
            [("r" + str(i), "net", "completed", "reversal", "b", "a", "t", v, 0, 1) for i, v in enumerate(values)]
            + [
                ("ignored1", "net", "proposed", "reversal", "b", "a", "t", 17, 0, 1),
                ("ignored2", "net", "completed", "trade", "a", "b", "t", 19, 0, 1),
                # Cross-network reversal referencing same original_tx_id must be excluded by network_id guard.
                ("ignored3", "other", "completed", "reversal", "b", "a", "t", 23, 0, 1),
            ],
        )
        rev_sum = sum(values)
        flagged = (
            cached != rev_sum
            or cached < 0
            or cached > amount
            or (amount > 0 and status == "reversed" and cached != amount)
            or (amount > 0 and status != "reversed" and cached == amount)
        )
        expected = [("t", status, amount, cached, rev_sum)] if flagged else []
        # The non-reversal ignored2 has amount=19, status=completed, reversed_total=0, no reversal children.
    try:
        actual = db.execute(sql, ("net",)).fetchall()
    except sqlite3.OperationalError as exc:
        if "integer overflow" not in str(exc):
            raise
        return "overflow"
    if actual != expected:
        raise AssertionError((METHODS[index], actual, expected))
    return "exact"


def run():
    source = (ROOT / "internal/store/sqlite_verify.go").read_bytes()
    sqls = queries(source)
    try:
        queries(source + b" ")
    except ValueError as exc:
        if str(exc) != "source pin mismatch":
            raise
    else:
        raise AssertionError("modified source accepted")
    rng = random.Random(167)
    db = sqlite3.connect(":memory:")
    try:
        db.executescript("""CREATE TABLE accounts(id TEXT PRIMARY KEY, network_id TEXT, balance INTEGER);
CREATE TABLE entries(id TEXT PRIMARY KEY, network_id TEXT, account_id TEXT, tx_id TEXT, amount INTEGER, ledger_seq INTEGER);
CREATE TABLE transactions(id TEXT PRIMARY KEY, network_id TEXT, status TEXT, kind TEXT, payer_account_id TEXT, payee_account_id TEXT, original_tx_id TEXT, amount INTEGER, reversed_total INTEGER, ledger_seq INTEGER);""")
        for index, sql in enumerate(sqls):
            fixed = [([], 0), ([], 1), ([1, -1], 0), ([2, -1], 0), ([CAP, -CAP], 0)]
            generated = [([rng.randint(0 if index == 2 else -10000, 10000) for _ in range(rng.randrange(9))], rng.randint(-10000, 10000)) for _ in range(1000)]
            for i, (values, cached) in enumerate(fixed + generated):
                status = ("completed", "disputed", "reversed", "proposed", "cancelled")[i % 5]
                if observe(db, sql, index, values, cached, status) != "exact":
                    raise AssertionError("unexpected overflow in representable fixture")
            if index == 2:
                # Explicitly qualify hardened positive-amount reversal status/range predicates.
                for st, amt, rt, vals in [
                    ("reversed", 100, 100, [40, 60]),
                    ("reversed", 100, 50, [50]),
                    ("completed", 100, 100, [100]),
                    ("completed", 100, 50, [50]),
                    ("completed", 100, -1, [-1]),
                    ("completed", 100, 101, [101]),
                ]:
                    if observe(db, sql, index, vals, rt, st, amount=amt) != "exact":
                        raise AssertionError("unexpected overflow in reversal predicate fixture")
            if observe(db, sql, index, [CAP, CAP], 0, "completed") != "overflow":
                raise AssertionError("positive overflow missed")
            if index != 2:
                if observe(db, sql, index, [-CAP, -CAP, -1], 0, "completed") != "overflow":
                    raise AssertionError("negative overflow missed")
                cancellation = observe(db, sql, index, [CAP, CAP, -CAP, -CAP], 0, "completed")
            else:
                cancellation = "not applicable to positive reversals"
            print(f"{METHODS[index]}: 1005 exact; positive overflow; negative overflow={'yes' if index != 2 else 'n/a'}; cancellation={cancellation}")
    finally:
        db.close()
    print("source mutation refused; SQLite", sqlite3.sqlite_version, "source", PIN)


if __name__ == "__main__":
    run()
