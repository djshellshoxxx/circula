# Prepared Linux V2 inventory repair

This is a new local profile with `PREPARED_NOT_OPEN` and `launch_authorized: false`. It supersedes the controller preparation used by failed Linux run `52030912097`; it does not change the production candidate or qualify native Go results.

That run reached candidate preparation and failed its inventory-order comparison before staging and before any Go test. Retained `23.stdout` contains exactly ten modified tracked paths followed by seven untracked paths. Git groups those categories, while the expected inventory sorts all seventeen paths together. The new `fileident_link_*` additions fall between tracked paths alphabetically, exposing the ordering mismatch.

The repair sorts the actual complete porcelain lines by their pathname before comparing them with the unchanged sorted expected list. Status columns, path spellings, duplicates, missing paths, and extra paths remain significant. The staged inventory comparison remains unchanged and strict. Runtime cleanup, resource admission, source/SDK integrity, GoList, normal/race oracles, and final gates remain exact to the executed Linux V1 controller.

The candidate remains tree `942eb30bec25c5a236aaeb8d6af31b91702f837a`, 2,710 tracked paths, seventeen unchanged payloads, and ten original `6e7c999b7c02ff4f3f85256b68235c8f923a921f` preimages. Each Linux amd64 CGO-enabled normal/race mode requires 27 root passes and 31 subtest passes: 58 test identities plus one package terminal, with zero skips or failures.

The 33 author tests include a private real-Git fixture using the ten original preimage files and seventeen candidate payload copies. Its actual porcelain bytes match the retained failed-run status output exactly. Both that fixture and the retained-RAW controller mock pass unstaged and staged inventory gates and stop at the next pinned-tree gate. They do not establish the real source tree or native compilation. Negative controls reject duplicate, missing, wrong-status, rogue-path, and staged-order inventories.

`git-fixture-evidence/` retains all seven private Git command receipts and fourteen complete RAW streams. These are local synthetic fixture observations. The controller runtime and Go/SDK/native controls were not launched.

The V2 prefix is `reconciliation/2026-12-26-backup216-singlelink-repair/linux-profile-v2`, workflow `.github/workflows/circula-backup216-singlelink-linux-native-v2.yml`, and exact launch message `Qualify isolated PR216 confirmed link callers Linux V2 20261226`. Root retains fresh claim, publication, and launch authority. Independent prelaunch review is required; the previous native failure and Windows result remain separately recorded.
