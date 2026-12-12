# Independent prelaunch review

Approved for the root-owned isolated serial ECON-IR-01/02 RED/GREEN qualification, with no remaining blocking source or harness finding in the exact bytes below. This is source/prelaunch approval, not a native result, integration approval, policy adoption or activation.

| Item | SHA-256 |
| --- | --- |
| `econ-controller-20261212.py` | `5c66cc0a7e912c204df32c16c3ee753eb36e35d2a8f3406f1aa2c96337bcf4d3` |
| `reviewed-green-controller.go` | `1e4717ecd07c135a74dc48cf5c59f3528d52cb851e94b08268ab70b8c26e2bcd` |
| `frozen/green/internal/econ/input_identity_regression_test.go` | `afb374911423f52b76497bcb309faac41bde7ddb9ddb7b966e1cbc2af2377683` |
| `reviewed-proposal.patch` | `c3eb8739477ec2a79c798b8098289bafd56c383bb5c233a5243b89b466767c40` |
| `sdk-bindings.json` | `068dbda81d289f44636bffd05acb7282926892b4216a8f39e837556ae8b5b74a` |

Baseline is commit `29a2a2714bf426e642245fa445b905baaa4a36a9`, tree `82455a3e102d3271d7f1c85d8594437aaa5a4fe6`. The RED controller hash is `d64ea943bdc7412a2869d1b09e0d463523bef979ebfe63907c457c146fb13968`.

The production change is limited to framing the category sequence with its count, changing the hash domain to `econ.input.v3`, and rejecting MinWindows above the existing 2147483647 counter ceiling. The named private ceiling replaces the equivalent saturation expression. Defaults, supported tuning arithmetic, and pure/unwired scope are preserved. The reviewed GREEN successor differs from the writer's frozen GREEN only in constant-column whitespace.

The collision regression reproduces the independently reviewed accepted one-category/two-category boundary fixture through Validate, NewState and Step. The upper-bound regression exercises Validate, NewState and Step refusal on 64-bit; its variable conversion keeps the source compilable on 32-bit. The supported-ceiling test checks leaving warmup and remaining saturated while moving, and replay/map-order controls check determinism and prior-state preservation. These outcomes are predicted by inspection; none is claimed executed here.

The harness is serial and names only econ and sim package qualification plus gofmt/vet. It binds its own bytes, GREEN/test bytes, RED to baseline Git content, GOMOD/toolchain configuration and the full supplied SDK manifest. It guards all 2274 baseline files, the new test, index/config, baseline HEAD and the protected checkout's tracked bytes. SDK file hashes and file-set membership are checked before and after qualification. Root separately reported official archive-to-SDK verification; this reviewer assessed that binding and its enforcement rather than independently repeating archive extraction or SDK hashing. RED diagnostic matching uses decoded JSON Output strings, so HTML escaping of `<nil>` in test2json's JSON serialization does not cause an incorrect rejection.

Earlier actionable harness findings are corrected: all Git subprocesses now have owned deadlines; normal/timeout paths attempt owned-group cleanup and report absence; timeout output is captured before the failure assertion; and compiled test binaries run from their package directory. The latter is necessary for econ's purity source scan/doc.go check and sim's shipped testdata fixture. RED now requires exactly the two named failures and their intended diagnostics, including the expected v2 collision hash. GREEN requires all named/package terminals to pass in both normal and race modes; formatting, vet, source guards and empty binary/temp checks gate completion.

Limits: subprocess-group absence is scoped to the current namespace, SDK provenance relies on the supplied root-verified manifest, and this is not a general sandbox or integration qualification. No Go, gofmt, compiler, native test, model rerun, application or service was executed by this reviewer. No private environment values were read. No source, product reference, commit, PR, integration, adoption or activation was changed. This review wrote only this file.
