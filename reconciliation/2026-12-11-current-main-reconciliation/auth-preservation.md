# Current auth preservation — independent source review

Source: main29a2a2714bf426e642245fa445b905baaa4a36a9, tree82455a3e102d3271d7f1c85d8594437aaa5a4fe6. Reviewer: /root/current_auth_preservation. Root reconciled the returned text with the current tree bindings. No source changes or execution.

Both production files exactly match the complete original3dee91a30f430ebc8b550fc234e3bcef2285da5d preimages, including Git blobs:
- password.go:1e7dbdedc8f636e735d1d0f069933300590b795b
- recovery.go:4324859860923407d92ba2ee480321537cd104b8

[password.go L167–186](https://github.com/djshellshoxxx/circula/blob/29a2a2714bf426e642245fa445b905baaa4a36a9/internal/service/password.go#L167-L186) still increments padding only for a remainder reaching half the target memory. For stored memory48/time5 and target64/time6, modeled work240+128=368 is below384. The preserved any-nonzero-remainder ceiling produces432. This is arithmetic/source evidence, not measured timing or current runtime equality. Wrong-password sign-in still calls it atL221–232.

[recovery.go L458–517](https://github.com/djshellshoxxx/circula/blob/29a2a2714bf426e642245fa445b905baaa4a36a9/internal/service/recovery.go#L458-L517) reads explicit sessions into a pointer map, calls closeExpired at486–490, then assigns b=chosen at494 without re-resolving. The old proposal calls resolveBreakGlassSession(tx,m.NetworkID,chosen.ID) after cleanup and refuses errors before credential mutation. The current [strict resolver L444–463](https://github.com/djshellshoxxx/circula/blob/29a2a2714bf426e642245fa445b905baaa4a36a9/internal/service/breakglass.go#L444-L463), blob3ecad5b8bb929aa0cdf2321c333cfb3acd7147a9, still checks network, closed state and expiry; its presence does not repair the bypassing pointer branch.

Current cir_fnd_03_auth_test.go blob58a1fe9c3c0398ab567355615bedabc6c9892918 has the legacy Argon table atL439–476 but not padding_rounds_up_small_remainder. The current complete nontruncated2412-entry tree contains no cir_fnd_03_expiry_race_test.go. Filename absence is not a complete semantic test census; production preimage identity independently establishes the missing changes. The newer TestCIRFND03BreakGlassCannotReinstateSuspendedBreakGlassGrantee atL72 must be preserved, not overwritten by the old full test postimage.

Current [TODO L13–17](https://github.com/djshellshoxxx/circula/blob/29a2a2714bf426e642245fa445b905baaa4a36a9/docs/TODO.md#L13-L17) records reinstatement repaired and broader Threads/parameter-padding and invitation retry409/lost-token UX followups. Those are distinct requirements. This review makes no policy/UX choice. HANDOFF has no PR156-specific completed-correction entry; historical policy assertions are not newly adopted authority.

Reviewer inspected the earlier repair.patch and proposal.json once. They bind baseline3dee to proposed treee3082e4a1b1977ece1a0ab693f67245f50b932db, recorded patch SHA256 c992da0109c524333b6dacd5278fbc30ed2a29cdbdd299ce28b6e860e2139a2c. This report does not recreate or rehash that artifact or rerun its tests. Owner should compose the applicable production hunks/regressions once with current tests/history and qualify the exact published tree.

Separately root observed current render.go blob3855a78396d9c6380461d6c8cfb38c2bb1ae6c3f still has the admin-members lastadmin mapping without the previously isolated effective CanAdmin correction. Its older seven-name HTTP runtime proof remains tied to old34d, not this current main.

No native tests, code writes, SMTP, policy activation or remote product mutation. Historical passes do not qualify current main.
