"""CPS-001/002: execute the three pinned direct SUM queries on synthetic SQLite."""
import hashlib
import random
import re
import sqlite3
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
PIN = "5049513fc8eb943ab861a6fcfe06fbb75f3bdad1"
CAP = 1 << 62
METHODS = ("BalanceMismatches", "TxProblems", "ReversalMismatches")


def queries(source):
    blob = hashlib.sha1(b"blob " + str(len(source)).encode() + b"\0" + source).hexdigest()
    if blob != PIN:
        raise ValueError("source pin mismatch")
    text = source.decode("utf-8")
    return [re.search(r"func \(t \*txImpl\) " + name + r"\(.*?t\.query\(`([^`]+)`", text, re.S)[1] for name in METHODS]


def observe(db, sql, index, values, cached, status):
    db.executescript("DELETE FROM accounts; DELETE FROM entries; DELETE FROM transactions;")
    db.executemany("INSERT INTO accounts VALUES (?,?,?)", [("a", "net", cached), ("foreign", "other", 99)])
    db.executemany("INSERT INTO transactions VALUES (?,?,?,?,?,?,?)", [
        ("t", "net", status, "trade", None, 0, cached),
        ("foreign", "other", "completed", "trade", None, 0, 99)])
    if index != 2:
        db.executemany("INSERT INTO entries VALUES (?,?,?,?)", [(str(i), "a", "t", v) for i, v in enumerate(values)] + [("f", "foreign", "foreign", 99)])
        expected = [("a", cached, sum(values))] if index == 0 and cached != sum(values) else []
        if index == 1:
            expected = [("t", status, len(values), sum(values))]
    else:
        db.executemany("INSERT INTO transactions VALUES (?,?,?,?,?,?,?)", [
            ("r" + str(i), "net", "completed", "reversal", "t", v, 0) for i, v in enumerate(values)] + [
            ("ignored1", "net", "proposed", "reversal", "t", 17, 0),
            ("ignored2", "net", "completed", "trade", "t", 19, 0),
            ("ignored3", "other", "completed", "reversal", "foreign", 23, 0)])
        expected = [("t", cached, sum(values))] if cached != sum(values) else []
        # The non-reversal ignored2 has no completed reversal children and zero reversed_total.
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
CREATE TABLE entries(id TEXT PRIMARY KEY, account_id TEXT, tx_id TEXT, amount INTEGER);
CREATE TABLE transactions(id TEXT PRIMARY KEY, network_id TEXT, status TEXT, kind TEXT, original_tx_id TEXT, amount INTEGER, reversed_total INTEGER);""")
        for index, sql in enumerate(sqls):
            fixed = [([], 0), ([], 1), ([1, -1], 0), ([2, -1], 0), ([CAP, -CAP], 0)]
            generated = [([rng.randint(0 if index == 2 else -10000, 10000) for _ in range(rng.randrange(9))], rng.randint(-10000, 10000)) for _ in range(1000)]
            for i, (values, cached) in enumerate(fixed + generated):
                status = ("completed", "disputed", "reversed", "proposed", "cancelled")[i % 5]
                if observe(db, sql, index, values, cached, status) != "exact":
                    raise AssertionError("unexpected overflow in representable fixture")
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
