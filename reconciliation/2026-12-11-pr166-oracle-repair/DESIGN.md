# Isolated SEC-005 oracle repair proposal

Repository: djshellshoxxx/circula. Pinned main: 29a2a2714bf426e642245fa445b905baaa4a36a9.

TEST-ONLY source proposal. No production code, dependency files, branch, commit, PR, deployment, or existing worktree was changed. The active integration claim remains with the parent and was not transferred.

## Exact source and scope

The preimage and postimage trees each contain only these owned paths:

| Path | Verified preimage Git blob |
| --- | --- |
| internal/web/sec005_invitation_uniform_test.go | 18d04d23ac79ff37ca09849af7f8ea42014dd681 |
| internal/api/sec005_invitation_uniform_test.go | 222b5467fadb92e5aab40f7aa560dd23fc1be41b |

Read-only supporting source was fetched at that same commit: internal/web/helpers_test.go (414ec961cde495f8faa47426c49a39d37240ef53), internal/web/h_auth.go (3dd45025de506c7245641bd2578894da94362d41), templates/base.html (f5ced8695e56c586b14a40565fa09a1a2ea4f97f), templates/join.html (190e7af766a8d2595b5ab440860394c0f78e3bd7), and templates/join_anon.html (d3882864477a28002d9e950380663e29ceef800b).

## Web oracle

The old oracle globally erased /join/{token} and encoded next values. Consequently a visible URL, comment, offsite link, or unrelated attribute could vanish before the token assertion.

The proposed helper uses only encoding/xml, html, io, and existing imports. A tolerant XML RawToken walk locates lexical source spans, without normalizing or rewriting the document. Each original span is HTML-unescaped once and its token occurrences counted. Only an unprefixed form action exactly equal to /join/{token}, or an unprefixed a href exactly equal to /login?next={escapedJoin} or /register?next={escapedJoin}, grants one occurrence exemption. Duplicate attribute names grant no exemption. Extra raw occurrences on that same tag remain detectable. Parsed comments and source text grant no exemptions. A guard prevents fake start tags in common raw-text/RCDATA elements from granting exemptions. A decoding error fails closed.

The raw-text guard exits only for an actual nonempty lexical closing tag beginning with </, with an unprefixed matching name; synthetic XML end tokens from a self-closing flag and prefixed closing names cannot exit that context. Plaintext never exits.

TestSEC005EchoesTokenContexts covers legitimate signed-in form markup including boolean attributes; legitimate local login/registration next links including lowercase slash escaping; visible join URL/encoded next; visible anchor text; comments; unrelated attributes on the same tag; fake markup in an attribute; wrong elements; ordinary join href; offsite/network-path URLs; extra query text; duplicate attributes; script, textarea and noscript contexts; prefixed closing tags and self-closing flags in script/style/textarea; an actual script-closing positive control; escaped markup; numeric entities; and a malformed suffix.

## API oracle

The old body comparison masked the unknown baseline's token while the raw assertion ran only for tokens[1:]. The proposal extracts the existing invitation-format/raw-substring policy into sec005EchoesToken and calls it inside accept, immediately after obtaining the raw body, before decode/masking. The unknown baseline and every subsequent response therefore pass through the same check. Malformed caller text keeps its existing exemption.

TestSEC005EchoesTokenRawProblem covers an unknown-baseline echo, another state echo, redacted response, token-free response, and the existing malformed-text exemption. Its explicit baseline-only fixture distinguishes an unknown echo from a redacted used response.

## Checks and limitations

The writer performed source inspection and preimage Git-blob identity verification only. git diff --no-index --check emitted no whitespace diagnostics (exit 1 denotes differing trees). No Go compiler, gofmt, Go tests, race tests, application process, package installation, SQL fixture, SMTP, mail, or deployed system was invoked by the writer. Runtime correctness and formatting remain for independent review and an authorized valid toolchain. The parent reported /usr/bin/go is not a Go compiler and is preparing a separate isolated SDK/controller.

The XML locator is deliberately bounded to the current server-rendered templates; it is not a complete HTML5 DOM parser. Its error policy can report an echo for malformed markup even if the raw token is absent. The existing token values are nonempty URL-safe invitation tokens plus the fixed malformed fixture. No claim is made about arbitrary user-supplied token encodings or full browser parsing equivalence.

A web RED control can reuse the new contexts test with the exact old sec005EchoesToken helper; remove unused encoding/xml and io imports in that control. The API raw-predicate tests alone do not establish call-site coverage: the original gap was an omitted baseline invocation, not an incorrect raw predicate. A meaningful API omission RED control must restore that call-site omission in an orchestration or injected-response test. Do not report a helper-only API RED as proof of repairing the original omission.

## Commands and tool actions used by the writer

Read-only GitHub tool calls: github_fetch_file for the two owned paths and the five supporting paths, always with ref 29a2a2714bf426e642245fa445b905baaa4a36a9; github_fetch for the pinned internal/web and internal/web/templates directory listings. No GitHub mutation tool was called.

All file writes used apply_patch beneath this isolated directory. Shell commands used:

```text
rg --files oracle-proposal-20261211
git diff --no-index --check oracle-proposal-20261211/preimage oracle-proposal-20261211/postimage
git hash-object oracle-proposal-20261211/preimage/internal/web/sec005_invitation_uniform_test.go oracle-proposal-20261211/preimage/internal/api/sec005_invitation_uniform_test.go
sed -n '70,255p' oracle-proposal-20261211/postimage/internal/web/sec005_invitation_uniform_test.go
diff -u --label a/internal/web/sec005_invitation_uniform_test.go --label b/internal/web/sec005_invitation_uniform_test.go oracle-proposal-20261211/preimage/internal/web/sec005_invitation_uniform_test.go oracle-proposal-20261211/postimage/internal/web/sec005_invitation_uniform_test.go
diff -u --label a/internal/api/sec005_invitation_uniform_test.go --label b/internal/api/sec005_invitation_uniform_test.go oracle-proposal-20261211/preimage/internal/api/sec005_invitation_uniform_test.go oracle-proposal-20261211/postimage/internal/api/sec005_invitation_uniform_test.go
```

The two unified diffs are concatenated as proposal.patch; no patch was applied to another tree.
