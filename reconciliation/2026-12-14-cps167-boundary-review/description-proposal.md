## Summary

Recover Circula's language-neutral protocol specifications and add offline conformance models/tooling, subordinate to existing specifications and owner decisions. At reviewed head `73b5cea3aaaf35e9eff0362d15e87fff695a8b63`, this PR adds 51 files under `docs/protocols`: 12 Markdown documents, 21 JSON models/schemas, 15 Python files, two explicitly ignored Go adapters, and one JavaScript qualification file. Application runtime, existing workflows and main requirements are unchanged relative to main `29a2a2714bf426e642245fa445b905baaa4a36a9`.

The Go adapters call the recovered pure economic implementation for synthetic fixtures; they are not application APIs or activation commands. PR #163 remains unadopted. No economic policy, scheduler, ledger architecture, future-module activation, licensing or deployment decision is implied.

## Qualification and limits

See MACHINE-READABLE.md for checkpoint-specific source hashes, commands, reported results and limitations. Those historical checkpoints are not a blanket qualification of the current combined head. Reported Go/Python differentials used an isolated temporary Go1.23.2 module with a reduced directive; they do not establish required Go1.26.12 repository-module qualification.

Current hosted workflow does not invoke the CPS Python/JavaScript suites; both Go adapters use `//go:build ignore`, so ordinary package discovery does not compile them. Hosted application CI therefore must not be presented as CPS conformance qualification. Exact-head independent qualification and review remain open. Keep draft until the existing owner reconciles these gaps and substantive policy/disclosure decisions.

## Next owner actions

- Label initial no-adapter/no-runner statements in CPS-018–019 and the no-Go-execution statement in CPS-006 as historical recovery checkpoints; link their applicable later evidence.
- Qualify the exact published combination: strict models/schema and semantic suites, maintained Python and JavaScript entrypoints, and both Go adapters on the repository-required toolchain with verified GOMOD/source binding.
- Preserve source/fixture hashes, runtime/dependency versions, commands, negative controls and complete results. Keep bounded source reviews, temporary-module experiments, application CI and formal acceptance distinct.
