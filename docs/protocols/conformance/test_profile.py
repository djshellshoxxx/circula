"""Static CPS-019 consistency checks. Execution evidence comes from CI logs."""
import re
import unittest
from pathlib import Path

from jsonschema import Draft202012Validator

from reference import strict_json

PROTO = Path(__file__).resolve().parent.parent
ROOT = PROTO.parents[1]


def check_profile(profile, contract, root):
    proto = root / "docs/protocols"
    runner = (root / "scripts/run-protocol-conformance.sh").read_text().splitlines()
    commands = {line.strip() for line in runner if not line.lstrip().startswith("#")}
    workflow = (root / ".github/workflows/ci.yml").read_text()
    if not re.search(r"^ +run: bash scripts/run-protocol-conformance.sh --with-rust$", workflow, re.M):
        raise ValueError("missing CI invocation of the cross-language runner")
    required = {
        "python3 -B -m unittest discover -s docs/protocols/conformance -v",
        "cargo test --locked --workspace",
        "go test -count=1 ./internal/protocolcheck/...",
    }
    if not required <= commands:
        raise ValueError(f"missing runner commands: {sorted(required - commands)}")
    workspace = (root / "sdk/rust/Cargo.toml").read_text()
    modules = {m["id"]: m for m in contract["modules"] if m["id"] != "profile"}
    ids = [row["id"] for row in profile["modules"]]
    if len(ids) != len(set(ids)) or set(ids) != modules.keys():
        raise ValueError("profile must cover each non-profile module exactly once")

    for row in profile["modules"]:
        name = row["id"]
        module = modules[name]
        if row["volume"] != module["cps_volume"] or set(row["vectors"]) != set(module["vectors"]):
            raise ValueError(f"{name}: volume or vector mismatch")
        if set(row["python"] + row["node"]) != set(module["conformance"]):
            raise ValueError(f"{name}: conformance files differ from registry")
        for rel in row["vectors"] + module["conformance"]:
            if not (proto / rel).is_file():
                raise ValueError(f"{name}: missing {rel}")
        for rel in module["conformance"]:
            if rel.startswith("conformance/test_") and rel.endswith(".py"):
                if not re.search(r"^ +def test_\w+\(", (proto / rel).read_text(), re.M):
                    raise ValueError(f"{name}: no unittest in {rel}")
                continue
            interpreter = "node" if rel.endswith(".mjs") else "python3 -B"
            cmd = f"{interpreter} docs/protocols/{rel}"
            if not any(line == cmd or line.startswith(cmd + " ") for line in commands):
                raise ValueError(f"{name}: missing command for {rel}")

        # Capacity has no direct Go model replay. Atomicity requires durable storage.
        if not row["go"] and name != "capacity":
            raise ValueError(f"{name}: missing Go evidence")
        if not row["rust"] and name != "atomicity":
            raise ValueError(f"{name}: missing Rust evidence")
        for entry in row["go"]:
            path, test = entry.split("#")
            package = Path(path).parent.as_posix()
            text = (root / path).read_text()
            if not re.search(rf"^func {re.escape(test)}\(\w+ \*testing\.T\)", text, re.M):
                raise ValueError(f"{name}: missing Go test {entry}")
            if package != "internal/protocolcheck":
                if f"run_go_boundary ./{package} {test}" not in commands:
                    raise ValueError(f"{name}: missing boundary invocation for {test}")
                if not any(vector in text for vector in row["vectors"]):
                    raise ValueError(f"{name}: no shared vector reference in {path}")
        for entry in row["rust"]:
            path, test = entry.split("#")
            text = (root / path).read_text()
            crate = Path(path).parents[1].name
            if f'"crates/{crate}"' not in workspace:
                raise ValueError(f"{name}: {crate} absent from Cargo workspace")
            if not re.search(rf"^#\[test\]\s+fn {re.escape(test)}\(\)", text, re.M):
                raise ValueError(f"{name}: missing Rust test {entry}")


class ProfileTests(unittest.TestCase):
    def test_ci_boundaries(self):
        schema = strict_json((PROTO / "conformance-profile.schema.json").read_bytes())
        Draft202012Validator.check_schema(schema)
        profile = strict_json((PROTO / "conformance-profile.json").read_bytes())
        Draft202012Validator(schema).validate(profile)
        contract = strict_json((ROOT / "docs/protocols/interface-contract.json").read_bytes())
        check_profile(profile, contract, ROOT)

        with self.assertRaisesRegex(ValueError, "exactly once"):
            check_profile(dict(profile, modules=profile["modules"][:-1]), contract, ROOT)
        row = next(item for item in profile["modules"] if item["id"] == "money")
        row["rust"][0] = row["rust"][0].split("#")[0] + "#missing_test"
        with self.assertRaisesRegex(ValueError, "missing Rust test"):
            check_profile(profile, contract, ROOT)


if __name__ == "__main__":
    unittest.main()
