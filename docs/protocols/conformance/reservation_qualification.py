"""CPS-004: recovered reservation projection, not transaction authorization."""
import argparse
import hashlib
import random
import re
import sqlite3
from pathlib import Path

from jsonschema import Draft202012Validator

PIN = "9dba57afde0209a8f10a20757aa90c4fb9d2da43"
QUERY = """SELECT COALESCE(SUM(t.amount),0) FROM transactions t
		JOIN accounts pa ON pa.id = t.payer_account_id
		WHERE t.network_id = ? AND t.payer_account_id = ? AND t.status = 'proposed' AND t.kind = 'trade'
		AND t.expires_at > ? AND t.created_by = pa.member_id"""
MAX_AMOUNT = 1 << 50
FIELDS = ("network", "payer", "status", "kind", "expires", "creator", "amount")
SCHEMA = {
    "type": "object", "required": list(FIELDS), "additionalProperties": False,
    "properties": {**{k: {"type": "string"} for k in ("network", "payer", "status", "kind", "creator")},
                   "expires": {"type": ["integer", "null"], "minimum": -1000, "maximum": 1000},
                   "amount": {"type": "integer", "minimum": 1, "maximum": MAX_AMOUNT}},
}


def source_query(source):
    digest = hashlib.sha1(b"blob " + str(len(source)).encode() + b"\0" + source).hexdigest()
    if digest != PIN:
        raise ValueError("source pin mismatch")
    sql = re.search(r"func \(t \*txImpl\) ReservedOutgoing\(.*?t\.row\(`([^`]+)`", source.decode("utf-8"), re.S)[1]
    if sql != QUERY:
        raise ValueError("query mismatch")
    return sql


def row(**changes):
    return {**dict(zip(FIELDS, ("net", "a", "proposed", "trade", 1, "alice", 7))), **changes}


def oracle(rows):
    return sum(r["amount"] for r in rows if r["network"] == "net" and r["payer"] == "a"
               and r["status"] == "proposed" and r["kind"] == "trade"
               and r["expires"] is not None and r["expires"] > 0 and r["creator"] == "alice")


def observe(db, sql, rows, expected):
    for r in rows:
        Draft202012Validator(SCHEMA).validate(r)
        if type(r["amount"]) is not int or (r["expires"] is not None and type(r["expires"]) is not int):
            raise ValueError("non-integer wire representation")
    db.execute("DELETE FROM transactions")
    db.executemany("INSERT INTO transactions VALUES (?,?,?,?,?,?,?)", [tuple(r[k] for k in FIELDS) for r in rows])
    actual = db.execute(sql, ("net", "a", 0)).fetchone()[0]
    if type(actual) is not int or actual != expected:
        raise AssertionError((actual, expected))


def run(sql):
    Draft202012Validator.check_schema(SCHEMA)
    fixed = [([], 0), ([row()], 7), ([row(amount=MAX_AMOUNT)], MAX_AMOUNT),
             ([row(expires=0)], 0), ([row(expires=-1)], 0), ([row(expires=None)], 0),
             ([row(creator="bob")], 0), ([row(network="other")], 0), ([row(payer="b")], 0),
             ([row(kind="grant")], 0), ([row(status="completed")], 0),
             ([row(status="cancelled")], 0), ([row(status="declined")], 0),
             ([row(status="expired")], 0), ([row(), row(amount=11), row(creator="bob")], 18)]
    rng = random.Random(167004)
    with sqlite3.connect(":memory:") as db:
        db.executescript("""CREATE TABLE accounts(id TEXT PRIMARY KEY, member_id TEXT);
        INSERT INTO accounts VALUES ('a','alice'),('b','bob');
        CREATE TABLE transactions(network_id TEXT,payer_account_id TEXT,status TEXT,kind TEXT,expires_at INTEGER,created_by TEXT,amount INTEGER);""")
        for rows, expected in fixed:
            if oracle(rows) != expected:
                raise AssertionError("fixed oracle disagreement")
            observe(db, sql, rows, expected)
        for _ in range(2000):
            rows = [row(network=rng.choice(["net", "other"]), payer=rng.choice(["a", "b"]),
                        status=rng.choice(["proposed", "completed", "cancelled"]), kind=rng.choice(["trade", "grant"]),
                        expires=rng.choice([None, -1, 0, 1, 2]), creator=rng.choice(["alice", "bob"]),
                        amount=rng.randint(1, MAX_AMOUNT)) for _ in range(rng.randrange(24))]
            rows.append(row(amount=rng.randint(1, MAX_AMOUNT)))
            observe(db, sql, rows, oracle(rows))
        # Each mutation removes one predicate, with a fixture that distinguishes it.
        mutations = [("t.network_id = ?", "? IS NOT NULL", row(network="other")),
                     ("t.payer_account_id = ?", "? IS NOT NULL", row(payer="b", creator="bob")),
                     ("t.status = 'proposed'", "1=1", row(status="completed")),
                     ("t.kind = 'trade'", "1=1", row(kind="grant")),
                     ("t.expires_at > ?", "t.expires_at >= ?", row(expires=0)),
                     ("t.created_by = pa.member_id", "1=1", row(creator="bob"))]
        for old, new, witness in mutations:
            assert sql.count(old) == 1
            try:
                observe(db, sql.replace(old, new), [witness], 0)
            except AssertionError:
                pass
            else:
                raise AssertionError("undetected SQL mutation: " + old)
        for invalid in (row(amount=0), row(amount=True), row(amount=MAX_AMOUNT+1), row(expires=1.5), row(extra=1), row(amount=1.0)):
            try:
                observe(db, sql, [invalid], 0)
            except (ValueError, __import__("jsonschema").ValidationError):
                pass
            else:
                raise AssertionError("invalid fixture accepted")
    print("15 fixed, 2000 generated, 6 predicate mutations, 6 fixture refusals; SQLite", sqlite3.sqlite_version)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--extracted-only", action="store_true", help="explicitly omit full-file source pin verification")
    args = parser.parse_args()
    if args.extracted_only:
        print("Extracted SQL only; full-source pin not checked")
        sql = QUERY
    else:
        source = (Path(__file__).resolve().parents[3] / "internal/store/sqlite_account.go").read_bytes()
        sql = source_query(source)
        try:
            source_query(source + b" ")
        except ValueError:
            print("Modified-source refusal passed")
        else:
            raise AssertionError("source mutation accepted")
    run(sql)
