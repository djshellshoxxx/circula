"""Offline CPS fixture qualification. Run explicitly with jsonschema 4.x installed."""
import copy
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator
from reference import check_model, strict_json

ROOT = Path(__file__).resolve().parent.parent
PAIRS = {
    "reward-vector.schema.json": ("reward-vectors.json", "reward-boundary-vectors.json"),
    "transaction-model.schema.json": ("transaction-model.json",),
    "workflow-graphs.schema.json": ("workflow-graphs.json",),
}


def load(name):
    return strict_json((ROOT / name).read_bytes())


def validator(name):
    schema = load(name)
    if schema.get("$schema") != "https://json-schema.org/draft/2020-12/schema":
        raise ValueError("unexpected schema dialect")
    Draft202012Validator.check_schema(schema)
    return Draft202012Validator(schema)


def check_graphs(model):
    graph_ids = set()
    for graph in model["graphs"]:
        if graph["id"] in graph_ids:
            raise ValueError("duplicate graph id")
        graph_ids.add(graph["id"])
        node_ids = {node["id"] for node in graph["nodes"]}
        if len(node_ids) != len(graph["nodes"]):
            raise ValueError("duplicate node id")
        edges = set()
        for edge in graph["edges"]:
            if edge["from"] not in node_ids or edge["to"] not in node_ids:
                raise ValueError("dangling edge")
            key = (edge["from"], edge["to"], edge["condition"])
            if key in edges:
                raise ValueError("duplicate edge")
            edges.add(key)


class SchemaQualification(unittest.TestCase):
    def test_existing_fixtures(self):
        for schema, names in PAIRS.items():
            v = validator(schema)
            for name in names:
                with self.subTest(name=name):
                    v.validate(load(name))
        check_model(load("transaction-model.json"))
        check_graphs(load("workflow-graphs.json"))

    def test_reward_noncanonical_amounts(self):
        v = validator("reward-vector.schema.json")
        data = load("reward-vectors.json")
        for value in ("-0", "01", "0000000000000000001", "-0000000000000000001",
                      "9223372036854775808", "-9223372036854775809", "+1", "1\n", "1.0", "١"):
            for field in ("base", "member_remaining", "category_remaining", "budget_remaining"):
                with self.subTest(value=value, field=field):
                    fixture = copy.deepcopy(data)
                    fixture["vectors"][0]["input"][field] = value
                    self.assertFalse(v.is_valid(fixture))
        for value in ("0000000000000000001", "-1", "9223372036854775808"):
            for field in ("uncapped", "amount"):
                with self.subTest(value=value, field=field):
                    fixture = copy.deepcopy(data)
                    fixture["vectors"][0]["expected"][field] = value
                    self.assertFalse(v.is_valid(fixture))

    def test_reward_valid_boundaries(self):
        v = validator("reward-vector.schema.json")
        data = load("reward-vectors.json")
        for value in ("0", "1", "-1", "1000000000000000000", "9223372036854775807", "-9223372036854775808"):
            with self.subTest(value=value):
                data["vectors"][0]["input"]["base"] = value
                v.validate(data)

    def test_baseline_must_be_exact(self):
        for schema, name in (("transaction-model.schema.json", "transaction-model.json"),
                             ("workflow-graphs.schema.json", "workflow-graphs.json")):
            with self.subTest(name=name):
                data = load(name)
                data["baseline"] += "\n"
                self.assertFalse(validator(schema).is_valid(data))

    def test_graph_semantic_negatives(self):
        v = validator("workflow-graphs.schema.json")
        for case in ("graph", "node", "edge", "endpoint"):
            with self.subTest(case=case):
                data = load("workflow-graphs.json")
                graph = data["graphs"][0]
                if case == "graph":
                    data["graphs"].append(copy.deepcopy(graph))
                elif case == "node":
                    graph["nodes"].append(copy.deepcopy(graph["nodes"][0]))
                elif case == "edge":
                    graph["edges"].append(copy.deepcopy(graph["edges"][0]))
                else:
                    graph["edges"][0]["to"] = "absent"
                v.validate(data)
                with self.assertRaises(ValueError):
                    check_graphs(data)

    def test_transition_semantic_negatives(self):
        v = validator("transaction-model.schema.json")
        for case in ("endpoint", "ambiguous", "terminal", "unreachable"):
            with self.subTest(case=case):
                data = load("transaction-model.json")
                transition = data["transitions"][0]
                if case == "endpoint":
                    transition["to"] = "absent"
                elif case == "ambiguous":
                    data["transitions"].append(dict(transition, to="completed"))
                elif case == "terminal":
                    data["transitions"].append({"from": "expired", "event": "retry", "to": "proposed", "effect": "reserve"})
                else:
                    data["states"].append("unreachable")
                v.validate(data)
                with self.assertRaises(ValueError):
                    check_model(data)

    def test_strict_json_negatives(self):
        for raw in (b'{"a":{"x":1,"x":2}}', b'{} {}', b'"\xff"', b'"\\ud800"', b'Infinity', b'1.0',
                    b'[' * 66 + b'0' + b']' * 66, b' ' * (1024 * 1024 + 1)):
            with self.subTest(raw=raw[:32]):
                with self.assertRaises(ValueError):
                    strict_json(raw)


if __name__ == "__main__":
    unittest.main()
