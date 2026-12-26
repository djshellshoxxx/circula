# QA-041 constant-scope repair

Target: `internal/testutil/seed_report_test.go`, based on the qualified prior per-argument repair with SHA-256 `8f158b89638031d70fbce781eeeae8ac058e25054fe2bae61624e98103978e31`. This increment is limited to constant scope and its controls. The prior repair's 14 existing planted controls and eight per-argument controls, including all expectations and assertions, are preserved byte for byte. All 15 new scope controls are unchanged from the initial scope draft. Per-argument reporting obligations, call-target exclusion and the basic-conversion whitelist are unchanged.

The file-wide constant-name map incorrectly exempts a nonconstant seed when any constant in the file has the same spelling, even if that constant belongs to another function, an expired block, or a shadowed declaration. The candidate retains `parser.SkipObjectResolution` and uses supported `go/types` bindings instead of the deprecated parser object-resolution API. After confirming a relevant rand import, it checks this one parsed file with a `types.Info.Uses` map and a `types.Config` that has an error callback and no importer. `isConstExpr` recognizes an identifier only when its use maps to a `*types.Const`. Recursive checks receive the same uses map. The file-wide constant collection is removed.

## Regression controls

`regression-controls.txt` is an appendable Go source fragment containing `TestQA041SeedDetectorRespectsConstantScope`. The candidate ends with that fragment's exact bytes. Append the fragment unchanged to the qualified prior source to form RED; use the candidate source for GREEN. The new function has eight negatives expecting one violation and seven positives expecting zero. Each negative is expected to expose the old name-map defect by reporting `got 0 violations` while expecting one; all seven positives are expected to pass on both sources. These are expected outcomes, not execution results.

Exact sanitized RED failure names:

- `TestQA041SeedDetectorRespectsConstantScope/unrelated_function_constant`
- `TestQA041SeedDetectorRespectsConstantScope/expired_nested_block_constant`
- `TestQA041SeedDetectorRespectsConstantScope/package_constant_shadowed_by_parameter`
- `TestQA041SeedDetectorRespectsConstantScope/package_constant_shadowed_by_short_declaration`
- `TestQA041SeedDetectorRespectsConstantScope/package_constant_shadowed_by_var_declaration`
- `TestQA041SeedDetectorRespectsConstantScope/package_constant_shadowed_by_range_variable`
- `TestQA041SeedDetectorRespectsConstantScope/package_constant_shadowed_by_closure_parameter`
- `TestQA041SeedDetectorRespectsConstantScope/PCG_second_argument_masked_by_constant`

Exact sanitized positive names, expected to pass on RED and GREEN:

- `TestQA041SeedDetectorRespectsConstantScope/package_constant_declared_after_function`
- `TestQA041SeedDetectorRespectsConstantScope/local_constant`
- `TestQA041SeedDetectorRespectsConstantScope/nested_block_constant_within_scope`
- `TestQA041SeedDetectorRespectsConstantScope/captured_local_constant`
- `TestQA041SeedDetectorRespectsConstantScope/constant_conversion_arithmetic`
- `TestQA041SeedDetectorRespectsConstantScope/logged_shadowing_parameter`
- `TestQA041SeedDetectorRespectsConstantScope/PCG_first_argument_logged_second_named_constant`

Fixture declarations follow valid Go lexical scoping. As with the prior controls, fixtures are parsed rather than compiled; the logging cases intentionally retain the undefined `tb` type. The expired-block and unrelated-function examples consume their local constants so they do not introduce unused local declarations.

## Partial type information and remaining limits

The `go/types` call is intentionally incomplete per-file binding collection for the narrow purpose of classifying local constant identifiers. Its error callback allows collection to continue through unavailable imports, undefined fixture types and other checking errors; both checker return values are explicitly discarded. No importer is configured, so this check performs no package loading, file I/O or network access. Invalid call targets do not prevent the Go checker from examining their argument uses, which lets local seed bindings be collected despite unavailable rand imports. Only a positively identified `*types.Const` receives the named-constant exemption. A missing binding is treated as nonconstant.

Ignoring errors here does not mean that fixture or source programs passed full type checking, compiled, or were accepted as valid source. Syntax errors still fail at parsing. The compiler and the full normal module guard must validate the actual candidate. No lint suppression is introduced. This supported binding approach avoids both deprecated `ast.Ident.Obj`/parser object resolution and a much larger custom lexical scope walker.

Imported constants and constants declared in another file remain unresolved and can be treated as nonconstant. The constant-expression helper remains an approximation. Its basic-conversion name whitelist is unchanged: a shadowing function named `int64` called with a constant argument can still be accepted as a constant expression. This repair makes no claim to fix that separate semantic limit.

Logged input matching still compares identifier names rather than bound objects, so unrelated same-name identifiers can satisfy a log obligation. Logging receiver validation, rand import/selector receiver ambiguity, dot imports, aliases, mutations, runtime-value equivalence, inter-function dataflow, and control-flow/timing relationships between a constructor and a log remain outside this check. One logged input name satisfies each nonconstant expression; the detector does not require every constituent input name to be logged. Existing top-level-function and closure traversal behavior remains unchanged.

## Preserved draft and verification status

`deprecated-draft.go.txt` preserves the initial, untested scope draft exactly. That draft used deprecated parser object binding and is not adoptable. `notes-before-types.md` preserves its accompanying notes exactly as historical evidence; those notes do not describe the current candidate. The current `seed_report_test.go` uses `go/types` and remains untested locally.

Python standard-library byte assertions and text/diff review verified the source binding, exact fragment suffix, preservation of both prior test functions and all 15 new scope controls, and the intended limited edits. No native Go test or native gofmt was run: no Golang toolchain or gofmt is available locally. Hosted RED/GREEN tests, the prior-control preservation run, formatting and other package/module checks remain the coordinator's responsibility. No test or formatting success is claimed here. No publish, ref or workflow action was performed by this writer.

SHA-256 bindings before hosted formatting or execution:

- Qualified prior `circula-currentmain-preservation-20261225/repair/seed_report_test.go`: `8f158b89638031d70fbce781eeeae8ac058e25054fe2bae61624e98103978e31`
- Current `seed_report_test.go`: `3e906502b7b2d9166ded2ff6ad184b33a7da21c6bd10960191d11993a1a4418e`
- Unchanged `regression-controls.txt`: `5191d98ef680e3be1256fdf87452e7bf5c8545d52b26cdee6f7c6fee88e073d3`
- In-memory RED concatenation (qualified prior source plus exact new fragment): `77a1998ae7a3f996b3293a511c1c352608528d3b0038c1d33929a1742205d94f`
- Preserved `deprecated-draft.go.txt`: `e05e81975f6b3c42653ff51af39a58a5c19fa16325fbb4f9b76a7f6b75593348`
- Preserved `notes-before-types.md`: `1cf1181142f191a34ecad8ccc618e882cbe2e4ffa98c27ca1a2b6c5f69779eeb`
