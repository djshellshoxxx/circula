#!/usr/bin/env python3
"""Source-only retention-link review; does not invoke Go, native jobs, or SDKs."""
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
OLD = ROOT.parent / "circula-backup216-singlelink-repair-20261226/native-profile"
NEW_TEST = ROOT / "zz_retention_windows_links_test.go"
FROZEN_SHA256 = "a3421a329f3ee626fccf0857f482c202c3be4f939f7396b806cf8690f5927533"


def pin(path):
    payload = path.read_bytes()
    return {
        "path": str(path),
        "bytes": len(payload),
        "lines": len(payload.splitlines()),
        "sha256": hashlib.sha256(payload).hexdigest(),
        "git_blob_sha1": hashlib.sha1(
            b"blob " + str(len(payload)).encode("ascii") + b"\0" + payload
        ).hexdigest(),
    }


candidate = json.loads((OLD / "candidate.json").read_text())
assert candidate["candidate_tree"] == "942eb30bec25c5a236aaeb8d6af31b91702f837a"
assert len(candidate["modified"]) == 10
assert len(candidate["added"]) == 7
assert len(candidate["payloads"]) == 17
preserved = []
for name, expected in sorted(candidate["payloads"].items()):
    original = pin(OLD / name)
    copied = pin(ROOT / "native-profile" / name)
    assert original["sha256"] == expected, name
    assert copied["sha256"] == expected, name
    destination = candidate["added"].get(name, name)
    preserved.append({
        "payload": name,
        "repository_path": "cmd/circula/" + destination,
        "sha256": expected,
        "bytes": original["bytes"],
        "lines": original["lines"],
        "new_profile_identical": True,
    })

test_pin = pin(NEW_TEST)
assert test_pin["sha256"] == FROZEN_SHA256
source = NEW_TEST.read_text()
checks = {
    "windows_build_constraint": source.startswith("//go:build windows\n"),
    "one_test_root": source.count("func TestRetentionWindowsRefusesRealSymlinks(t *testing.T)") == 1,
    "two_explicit_cases": all(s in source for s in (
        '{"real_regular_target", true}', '{"dangling_target", false}',
    )),
    "no_fixture_skip": "t.Skip" not in source,
    "actual_file_symlink_required": 'os.Symlink(target, older)' in source and
        't.Fatalf("real Windows file symlink fixture is required: %v", err)' in source,
    "real_migrated_snapshot_helper": "seedDatabase(t, root)" in source and
        source.count("retentionWriteVerifiedPlainFixture(") == 2,
    "deep_keeper_witness": all(s in source for s in (
        "verifyOneBackupAt(context.Background(), keeper, cfg", "!report.OK",
        "!report.DeepVerified", "report.DeepLedger == nil",
        'report.DeepLedger.Status != "ok"', 'report.DeepLedger.PlatformAudit != "ok"',
    )),
    "actual_positive_keeper_admission": "requireCurrentRetentionKeeper(context.Background(), dir, regularPlan, regularPrune, nil)" in source,
    "actual_post_symlink_planning": source.index("os.Symlink(target, older)") <
        source.index("plan, err := planBackupRetention(dir, retentionPolicy{Daily: 1}, now)"),
    "planner_link_prune_and_healthy_keeper": all(s in source for s in (
        'item.Action != "prune" || !item.IsSymlink || item.Healthy',
        'item.Action != "keep" || !item.Healthy || item.IsSymlink',
        "plan.HealthyTotal != 1 || plan.HealthyKept != 1",
    )),
    "exact_symlink_specific_error_and_no_removed": all(s in source for s in (
        'wantError := "refusing to prune symlink " + filepath.Base(older)',
        'err == nil || err.Error() != wantError || len(removed) != 0',
    )),
    "link_identity_resolved_before_apply": source.index("os.SameFile(linkInfo, confirmedInfo)") <
        source.index("removed, err := applyRetentionPlan(dir, plan, false)"),
    "link_identity_and_readlink_preserved": all(s in source for s in (
        "!os.SameFile(linkInfo, afterInfo)", "got != linkTarget", "os.Readlink(older)",
    )),
    "target_witness_before_and_after_apply": source.count("\n\t\t\trequireTarget()") == 2,
    "regular_target_identity_bytes_and_dangling_absence": all(s in source for s in (
        "!os.SameFile(victimInfo, followedInfo)", "!bytes.Equal(got, victimBytes)",
        "os.Lstat(target)", "os.Stat(older)", "!errors.Is(err, os.ErrNotExist)",
    )),
    "keeper_manifest_anchor_and_older_manifest_byte_preservation":
        '[]string{keeper, keeper + ".manifest.json", anchor, older + ".manifest.json"}' in source and
        "!bytes.Equal(got, want)" in source,
    "no_new_dependencies": all(s not in source for s in (
        '"syscall"', '"reflect"', '"unsafe"', '"golang.org/', '"github.com/',
    )),
}
assert all(checks.values()), checks

tree_proof = json.loads((ROOT / "tree-proof.json").read_text())
assert tree_proof["baseline_tree"] == candidate["candidate_tree"]
assert tree_proof["candidate_tree"] == "5a955b8fd67ada5f69a5470e76da0b2cd6dbd0de"
assert tree_proof["blob"] == test_pin["git_blob_sha1"]
assert tree_proof["sha256"] == test_pin["sha256"]
for index, command in enumerate(tree_proof["native_git_commands"]):
    assert command["exit"] == 0
    for stream in ("stdout", "stderr"):
        assert pin(ROOT / f"tree-{index:02d}.{stream}")["sha256"] == command[f"{stream}_sha256"]


def tree_entries(path):
    result = {}
    for line in path.read_bytes().splitlines():
        metadata, name = line.split(b"\t", 1)
        assert name not in result
        result[name] = metadata
    return result


before_tree = tree_entries(ROOT / "tree-00.stdout")
after_tree = tree_entries(ROOT / "tree-05.stdout")
added_path = b"cmd/circula/zz_retention_windows_links_test.go"
assert len(before_tree) == 2710 and len(after_tree) == 2711
assert set(after_tree) - set(before_tree) == {added_path}
assert all(after_tree[name] == entry for name, entry in before_tree.items())
assert after_tree[added_path] == b"100644 blob " + test_pin["git_blob_sha1"].encode("ascii")
assert (ROOT / "tree-02.stdout").read_text().strip() == test_pin["git_blob_sha1"]
assert (ROOT / "tree-04.stdout").read_text().strip() == tree_proof["candidate_tree"]

report = {
    "task": "CORE-backup216-windows-retention-links-20261226",
    "root_claim": "7781c26d3fc0c7af99a23cbd500111e77dd4e993",
    "reviewer": "/root/retention_links_review",
    "decision": "APPROVED_SOURCE_ONLY",
    "formal_acceptance": False,
    "native_status": "UNEXECUTED",
    "baseline_candidate_tree": candidate["candidate_tree"],
    "new_candidate_tree": tree_proof["candidate_tree"],
    "root_native_git_raw_metadata_independently_reconciled": {
        "raw_output_hashes": True,
        "old_entries_preserved_exactly": 2710,
        "candidate_tracked_paths": 2711,
        "only_added_path": added_path.decode("ascii"),
        "new_entry_mode": "100644",
        "new_entry_git_blob_sha1": test_pin["git_blob_sha1"],
        "proof_file": pin(ROOT / "tree-proof.json"),
        "reviewer_executed_native_git": False,
    },
    "source_pr_head": candidate["baseline"],
    "source_pr_tree": candidate["baseline_tree"],
    "main_observed_only": candidate["main_observed"],
    "new_test": test_pin,
    "review_script": pin(Path(__file__).resolve()),
    "counts": {
        "preserved_payloads": 17,
        "preserved_modified_payloads": 10,
        "preserved_added_payloads": 7,
        "new_payloads": 1,
        "combined_payloads": 18,
        "combined_added_payloads": 8,
        "test_roots_in_new_file": 1,
        "explicit_subtest_cases": 2,
        "baseline_candidate_tracked_paths": 2710,
        "new_tracked_paths_from_reconciled_root_tree_metadata": 2711,
    },
    "preserved_payloads": preserved,
    "source_evidence_checks": checks,
    "review_findings": [{
        "severity": "source_false_positive_risk",
        "finding": "The initial draft compared link identity only after apply; request a pre-apply identity comparison so Windows FileInfo identity is resolved before the boundary.",
        "resolution": "Frozen source takes a second Lstat and compares linkInfo/confirmedInfo with os.SameFile before apply, and compares the original linkInfo to afterInfo after apply.",
        "status": "resolved",
    }],
    "manual_source_assessment": [
        "Current applier's Lstat symlink preflight precedes the current-keeper gate and any removal. Test requires that exact filename-specific error and zero removals.",
        "Fixture uses migrated SQLite snapshots and a valid unsigned rollback anchor; deep verification requires ledger and platform audit success, and actual legacy keeper admission is proved before substitution.",
        "A positive keeper-admission witness is present. The test does not execute a separate positive deletion control.",
        "Distinct fixed timestamps produce deterministic legacy-count selection: older link pruned and newer genuinely recoverable archive kept. No wall-clock-dependent selection or parallel mutation is introduced.",
        "The original TestBackupRetentionRefusesSymlinks and its Windows skip remain byte-identical with all17 prior payloads in the copied profile.",
        "Fixture failures are fatal. Real regular-target and dangling-target symlinks are observed before apply; the link's identity/Readlink, target state, keeper payload/manifest, and global rollback anchor bytes are checked after refusal.",
    ],
    "limits": [
        "Source review and standard-library file hashing only; no Go parsing/formatting/compilation/test, SDK request, native job, browser, controller, or filesystem probe was executed.",
        "No claims about Windows runtime success, fixture privileges, E2E behavior, junctions, other reparse points, ACLs, race resistance, physical erasure, or general filesystem guarantees.",
        "Root alone publishes and executes native Git. Reviewer reconciled supplied raw Git metadata for all2710 preserved entries and the one addition, without invoking Git or proving missing unchanged blob bodies/full checkout/ancestry.",
    ],
}
(ROOT / "review-source.json").write_text(json.dumps(report, indent=2) + "\n")
print(json.dumps({
    "decision": report["decision"], "new_test": test_pin,
    "preserved_payloads": len(preserved), "checks": len(checks),
    "native_status": report["native_status"], "formal_acceptance": False,
    "report": pin(ROOT / "review-source.json"),
}, indent=2))
