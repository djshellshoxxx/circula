package disclosure

import (
	"encoding/hex"
	"testing"
)

func TestValidateBoundaryCrossingAuditMirror(t *testing.T) {
	validMirror := map[string]any{
		"network_id":  "01950000-0000-7000-8000-000000000010",
		"seq":         int64(42),
		"id":          "01950000-0000-7000-8000-000000000900",
		"occurred_at": "2026-12-30T05:00:00Z",
		"actor_type":  "member",
		"actor_id":    "01950000-0000-7000-8000-000000000101",
		"action":      "transaction.accept",
		"target_type": "transaction",
		"target_id":   "01950000-0000-7000-8000-000000000201",
		"request_id":  "req-000042",
		"prev_hash":   detHex64("mirror-prev"),
		"hash":        detHex64("mirror-head"),
	}
	res := ValidateBoundaryCrossing(TB2ToTB4AuditMirror, validMirror)
	if !res.Allowed || len(res.Violations) != 0 {
		t.Fatalf("expected valid auditMirror payload to pass, got %+v", res)
	}

	// Must block summary_before, summary_after, reason, subject_ids, case-variants, and global secret/PII keys.
	blocked := map[string]any{
		"network_id":     "01950000-0000-7000-8000-000000000010",
		"SUMMARY_BEFORE": `{"status":"proposed"}`,
		"summary_after":  `{"status":"completed"}`,
		"reason":         "private governance reason",
		"subject_ids":    []string{"01950000-0000-7000-8000-000000000101"},
		"email":          "member@example.test",
		"password_hash":  "redacted-hash-placeholder",
		"mfa_secret":     "redacted-mfa-placeholder",
		"raw_person_id":  "01950000-0000-7000-8000-000000000101",
		"extra_unknown":  "nope",
	}
	res = ValidateBoundaryCrossing(TB2ToTB4AuditMirror, blocked)
	if res.Allowed {
		t.Fatalf("expected blocked auditMirror payload to fail")
	}
	if len(res.Violations) < 9 {
		t.Fatalf("expected >= 9 violations, got %d: %+v", len(res.Violations), res.Violations)
	}
}

func TestValidateBoundaryCrossingAuditAnchor(t *testing.T) {
	validAnchor := map[string]any{
		"version":    2,
		"created_at": "2026-12-30T05:00:00Z",
		"db_id":      "0123456789abcdef",
		"networks": []any{
			map[string]any{
				"network_id": "01950000-0000-7000-8000-000000000010",
				"slug":       "coop-north",
				"seq":        int64(42),
				"hash":       detHex64("anchor-net-42"),
			},
		},
		"platform": map[string]any{
			"seq":  int64(10),
			"hash": detHex64("anchor-plat-10"),
		},
		"mac": detHex64("anchor-mac"),
	}
	res := ValidateBoundaryCrossing(TB2ToTB4AuditAnchor, validAnchor)
	if !res.Allowed || len(res.Violations) != 0 {
		t.Fatalf("expected valid auditAnchor payload to pass, got %+v", res)
	}

	// Smuggled private fields inside networks[] rejected recursively.
	smuggled := map[string]any{
		"version": 2,
		"networks": []any{
			map[string]any{
				"network_id": "01950000-0000-7000-8000-000000000010",
				"seq":        int64(42),
				"hash":       detHex64("anchor-net-42"),
				"member_id":  "01950000-0000-7000-8000-000000000101",
				"balance":    int64(1250),
			},
		},
	}
	res = ValidateBoundaryCrossing(TB2ToTB4AuditAnchor, smuggled)
	if res.Allowed || len(res.Violations) != 2 {
		t.Fatalf("expected 2 violations for smuggled auditAnchor fields, got %+v", res)
	}
}

func TestValidateBoundaryCrossingBlindedWitness(t *testing.T) {
	validWitness := map[string]any{
		"schema_version":   WitnessAnchorSchemaV1,
		"blinded_scope_id": detHex64("witness-scope"),
		"audit_seq":        int64(42),
		"audit_hash":       detHex64("audit-42"),
		"ledger_seq":       int64(17),
		"backup_seq":       int64(5),
		"state_root":       detHex64("state-17"),
		"created_at_ms":    int64(1765886400000),
		"attestations": []any{
			map[string]any{
				"witness_id":    "witness-alpha-01",
				"signature_hex": detHex64("sig-a") + detHex64("sig-b"),
			},
		},
	}
	res := ValidateBoundaryCrossing(TB2ToTB7BlindedWitness, validWitness)
	if !res.Allowed || len(res.Violations) != 0 {
		t.Fatalf("expected valid blinded witness payload to pass, got %+v", res)
	}

	// Reject raw network_id, slug, member_id, account_id, amount, balance, reason, request_id, idem_ref, PII/secrets, and nested smuggling.
	forbiddenKeys := []string{
		"network_id", "slug", "member_id", "account_id", "amount", "balance",
		"reason", "request_id", "idem_ref", "email", "phone", "ip_address",
		"api_token", "session_token", "raw_person_id",
	}
	for _, k := range forbiddenKeys {
		payload := map[string]any{
			"schema_version":   WitnessAnchorSchemaV1,
			"blinded_scope_id": detHex64("witness-scope"),
			k:                  "leaked-value",
		}
		r := ValidateBoundaryCrossing(TB2ToTB7BlindedWitness, payload)
		if r.Allowed {
			t.Fatalf("expected TB2ToTB7BlindedWitness to reject %q", k)
		}
	}

	// Nested smuggling inside typed slice ([]map[string]string) caught via reflection.
	nestedSmuggle := map[string]any{
		"schema_version":   WitnessAnchorSchemaV1,
		"blinded_scope_id": detHex64("witness-scope"),
		"attestations": []map[string]string{
			{
				"witness_id":    "witness-alpha-01",
				"signature_hex": detHex64("sig-a") + detHex64("sig-b"),
				"network_id":    "01950000-0000-7000-8000-000000000010",
			},
		},
	}
	res = ValidateBoundaryCrossing(TB2ToTB7BlindedWitness, nestedSmuggle)
	if res.Allowed {
		t.Fatalf("expected nested network_id inside typed slice to be rejected")
	}
}

func TestValidateBoundaryCrossingMemberAuditView(t *testing.T) {
	validMemberView := map[string]any{
		"id":             "01950000-0000-7000-8000-000000000901",
		"network_id":     "01950000-0000-7000-8000-000000000010",
		"seq":            int64(42),
		"occurred_at":    "2026-12-30T05:00:00Z",
		"actor_type":     "member",
		"actor_id":       "01950000-0000-7000-8000-000000000101",
		"action":         "transaction.accept",
		"target_type":    "transaction",
		"target_id":      "01950000-0000-7000-8000-000000000201",
		"summary_before": `{"status":"proposed","amount":"2500"}`,
		"summary_after": map[string]any{
			"status":             "completed",
			"transaction_status": "completed",
			"effective_limit":    "5000",
		},
	}
	res := ValidateBoundaryCrossing(TB2ToMemberAuditView, validMemberView)
	if !res.Allowed || len(res.Violations) != 0 {
		t.Fatalf("expected valid member audit view to pass, got %+v", res)
	}

	// Block prev_hash, hash, subject_ids, request_id, idem_ref, and non-allowlisted summary keys (both map and JSON string).
	badMemberView := map[string]any{
		"id":             "01950000-0000-7000-8000-000000000901",
		"prev_hash":      detHex64("prev"),
		"hash":           detHex64("head"),
		"subject_ids":    []string{"01950000-0000-7000-8000-000000000102"},
		"request_id":     "req-0001",
		"idem_ref":       "idem-0001",
		"summary_before": `{"status":"proposed","counterparty_id":"01950000-0000-7000-8000-000000000102"}`,
		"summary_after": map[string]any{
			"status": "completed",
			"note":   "private note",
		},
	}
	res = ValidateBoundaryCrossing(TB2ToMemberAuditView, badMemberView)
	if res.Allowed {
		t.Fatalf("expected bad member audit view to fail")
	}
	if len(res.Violations) != 7 {
		t.Fatalf("expected 7 violations, got %d: %+v", len(res.Violations), res.Violations)
	}

	// Free-text non-JSON summary_after string rejected fail-closed.
	freeText := map[string]any{
		"id":            "01950000-0000-7000-8000-000000000901",
		"summary_after": "unstructured admin free text",
	}
	if r := ValidateBoundaryCrossing(TB2ToMemberAuditView, freeText); r.Allowed {
		t.Fatalf("expected non-JSON summary_after to fail closed")
	}
}

func TestValidateBoundaryCrossingExternalVerifierAndEdgeCases(t *testing.T) {
	validExternal := map[string]any{
		"schema_version":        ProtocolVersionV1,
		"protocol_version":      ProtocolVersionV1,
		"network_commitment_id": detHex64("net-commit"),
		"purpose":               string(PurposeBalanceAttestation),
		"audience":              "auditor.example.test",
		"issued_at_ms":          int64(1765886400000),
		"expires_at_ms":         int64(1765890000000),
		"nonce":                 "nonce-ext-0123456789ab",
		"fields_root":           detHex64("fields-root"),
		"disclosed_fields": []any{
			map[string]any{
				"name":       "balance",
				"value":      "1250",
				"salt_hex":   detHex64("salt-1"),
				"commitment": detHex64("commit-1"),
			},
		},
	}
	if r := ValidateBoundaryCrossing(TB2ToExternalVerifier, validExternal); !r.Allowed {
		t.Fatalf("expected valid external verifier payload to pass, got %+v", r)
	}

	// Blinded 64-hex network_id is allowed; raw UUIDv7 network_id is rejected.
	blindedNet := map[string]any{
		"network_id": detHex64("blinded-net"),
	}
	if r := ValidateBoundaryCrossing(TB2ToExternalVerifier, blindedNet); !r.Allowed {
		t.Fatalf("expected blinded 64-hex network_id to be allowed, got %+v", r)
	}
	rawNet := map[string]any{
		"network_id": "01950000-0000-7000-8000-000000000010",
	}
	if r := ValidateBoundaryCrossing(TB2ToExternalVerifier, rawNet); r.Allowed || r.Violations[0].Code != "raw_network_id" {
		t.Fatalf("expected raw UUIDv7 network_id to fail with raw_network_id, got %+v", r)
	}

	// All 12 global forbidden fields rejected both as keys and as disclosed_fields[].name.
	for _, forbidden := range ForbiddenFields() {
		if r := ValidateBoundaryCrossing(TB2ToExternalVerifier, map[string]any{forbidden: "val"}); r.Allowed {
			t.Fatalf("expected TB2ToExternalVerifier to reject key %q", forbidden)
		}
		nested := map[string]any{
			"disclosed_fields": []any{
				map[string]any{"name": forbidden, "value": "val"},
			},
		}
		if r := ValidateBoundaryCrossing(TB2ToExternalVerifier, nested); r.Allowed {
			t.Fatalf("expected TB2ToExternalVerifier to reject disclosed_fields name %q", forbidden)
		}
	}

	// Unknown boundary, empty payload, and excessive nesting depth all fail closed.
	if r := ValidateBoundaryCrossing(TrustBoundary("unknown_boundary"), map[string]any{"a": 1}); r.Allowed {
		t.Fatalf("expected unknown boundary to fail closed")
	}
	if r := ValidateBoundaryCrossing(TB2ToTB7BlindedWitness, nil); r.Allowed {
		t.Fatalf("expected nil payload to fail closed")
	}
	if r := ValidateBoundaryCrossing(TB2ToTB7BlindedWitness, map[string]any{}); r.Allowed {
		t.Fatalf("expected empty payload to fail closed")
	}

	// Build depth > maxCompartmentDepth nested map.
	deep := map[string]any{"value": "leaf"}
	for i := 0; i <= maxCompartmentDepth+2; i++ {
		deep = map[string]any{"public_context": deep}
	}
	deepRes := ValidateBoundaryCrossing(TB2ToExternalVerifier, deep)
	if deepRes.Allowed {
		t.Fatalf("expected excessive depth to fail closed")
	}
	foundDepth := false
	for _, v := range deepRes.Violations {
		if v.Code == "max_depth_exceeded" {
			foundDepth = true
		}
	}
	if !foundDepth {
		t.Fatalf("expected max_depth_exceeded violation, got %+v", deepRes.Violations)
	}
}

func TestAnalyzeCorrelationRisk(t *testing.T) {
	// 1. Clean batch across two distinct audiences: unique salts, unique nonces,
	//    distinct pairwise pseudonyms, distinct timestamps, zero raw UUIDv7s.
	cleanA := DisclosureBundle{
		Audience:   "auditor-alpha.example.test",
		IssuedAtMs: 1765886400000,
		Nonce:      "nonce-clean-alpha-0123",
		DisclosedFields: []DisclosedField{
			{Name: "pseudonym", Value: detHex64("pseudo-alpha"), SaltHex: hex.EncodeToString(detSalt("clean-salt-a1"))},
			{Name: "balance", Value: "1250", SaltHex: hex.EncodeToString(detSalt("clean-salt-a2"))},
		},
	}
	cleanB := DisclosureBundle{
		Audience:   "cooperative-beta.example.test",
		IssuedAtMs: 1765886460000,
		Nonce:      "nonce-clean-beta-45678",
		DisclosedFields: []DisclosedField{
			{Name: "pseudonym", Value: detHex64("pseudo-beta"), SaltHex: hex.EncodeToString(detSalt("clean-salt-b1"))},
			{Name: "amount", Value: "2500", SaltHex: hex.EncodeToString(detSalt("clean-salt-b2"))},
		},
	}
	// Same pseudonym disclosed twice to the SAME audience is pairwise-safe and must not false-positive.
	cleanA2 := DisclosureBundle{
		Audience:   "auditor-alpha.example.test",
		IssuedAtMs: 1765886520000,
		Nonce:      "nonce-clean-alpha-9999",
		DisclosedFields: []DisclosedField{
			{Name: "pseudonym", Value: detHex64("pseudo-alpha"), SaltHex: hex.EncodeToString(detSalt("clean-salt-a3"))},
		},
	}
	report := AnalyzeCorrelationRisk([]DisclosureBundle{cleanA, cleanB, cleanA2})
	if !report.Pass || report.HasCritical || report.HasHigh || len(report.Findings) != 0 {
		t.Fatalf("expected clean batch to have 0 findings, got %+v", report)
	}

	// 2. Reused salt within a single bundle -> risk_salt_reuse (critical).
	reusedSalt := hex.EncodeToString(detSalt("reused-salt-01"))
	sameBundleSalt := DisclosureBundle{
		Audience:   "aud-1.example.test",
		IssuedAtMs: 1765886400000,
		Nonce:      "nonce-salt-dup-012345",
		DisclosedFields: []DisclosedField{
			{Name: "amount", Value: "100", SaltHex: reusedSalt},
			{Name: "status", Value: "completed", SaltHex: reusedSalt},
		},
	}
	repSalt := AnalyzeCorrelationRisk([]DisclosureBundle{sameBundleSalt})
	if repSalt.Pass || !repSalt.HasCritical || len(repSalt.Findings) != 1 || repSalt.Findings[0].Code != RiskSaltReuse {
		t.Fatalf("expected critical risk_salt_reuse, got %+v", repSalt)
	}

	// 3. Reused nonce across two bundles -> risk_nonce_reuse (high).
	bNonce1 := cleanA
	bNonce2 := cleanB
	bNonce2.Nonce = bNonce1.Nonce
	repNonce := AnalyzeCorrelationRisk([]DisclosureBundle{bNonce1, bNonce2})
	if repNonce.Pass || !repNonce.HasHigh || len(repNonce.Findings) != 1 || repNonce.Findings[0].Code != RiskNonceReuse {
		t.Fatalf("expected high risk_nonce_reuse, got %+v", repNonce)
	}

	// 4. Identical pseudonym across two distinct audiences -> risk_cross_audience_pseudonym (critical).
	bPseudo1 := cleanA
	bPseudo2 := cleanB
	bPseudo2.DisclosedFields = []DisclosedField{
		{Name: "pseudonym", Value: detHex64("pseudo-alpha"), SaltHex: hex.EncodeToString(detSalt("unique-salt-p2"))},
	}
	repPseudo := AnalyzeCorrelationRisk([]DisclosureBundle{bPseudo1, bPseudo2})
	if repPseudo.Pass || !repPseudo.HasCritical || len(repPseudo.Findings) != 1 || repPseudo.Findings[0].Code != RiskCrossAudiencePseudonym {
		t.Fatalf("expected critical risk_cross_audience_pseudonym, got %+v", repPseudo)
	}

	// 5. Identical exact millisecond issued_at_ms across distinct audiences -> risk_timestamp_correlation (warning).
	bTS1 := cleanA
	bTS2 := cleanB
	bTS2.IssuedAtMs = bTS1.IssuedAtMs
	repTS := AnalyzeCorrelationRisk([]DisclosureBundle{bTS1, bTS2})
	if !repTS.Pass || repTS.HasCritical || repTS.HasHigh || len(repTS.Findings) != 1 ||
		repTS.Findings[0].Code != RiskTimestampCorrelation || repTS.Findings[0].Severity != SeverityWarning {
		t.Fatalf("expected warning risk_timestamp_correlation, got %+v", repTS)
	}

	// 6. Raw UUIDv7 leaked in blinded pseudonym field (high) vs non-blinded trade_ref field (warning).
	bUUIDHigh := DisclosureBundle{
		Audience:   "aud-uuid.example.test",
		IssuedAtMs: 1765886400000,
		Nonce:      "nonce-uuid-high-01234",
		DisclosedFields: []DisclosedField{
			{Name: "pseudonym", Value: "01950000-0000-7000-8000-000000000101", SaltHex: hex.EncodeToString(detSalt("uuid-h"))},
		},
	}
	repUUIDHigh := AnalyzeCorrelationRisk([]DisclosureBundle{bUUIDHigh})
	if repUUIDHigh.Pass || !repUUIDHigh.HasHigh || len(repUUIDHigh.Findings) != 1 ||
		repUUIDHigh.Findings[0].Code != RiskRawUUIDLeak || repUUIDHigh.Findings[0].Severity != SeverityHigh {
		t.Fatalf("expected high risk_raw_uuid_leak on pseudonym, got %+v", repUUIDHigh)
	}

	bUUIDWarn := DisclosureBundle{
		Audience:   "aud-uuid-w.example.test",
		IssuedAtMs: 1765886400000,
		Nonce:      "nonce-uuid-warn-01234",
		DisclosedFields: []DisclosedField{
			{Name: "trade_ref", Value: "01950000-0000-7000-8000-000000000201", SaltHex: hex.EncodeToString(detSalt("uuid-w"))},
		},
	}
	repUUIDWarn := AnalyzeCorrelationRisk([]DisclosureBundle{bUUIDWarn})
	if !repUUIDWarn.Pass || repUUIDWarn.HasHigh || len(repUUIDWarn.Findings) != 1 ||
		repUUIDWarn.Findings[0].Code != RiskRawUUIDLeak || repUUIDWarn.Findings[0].Severity != SeverityWarning {
		t.Fatalf("expected warning risk_raw_uuid_leak on trade_ref, got %+v", repUUIDWarn)
	}
}
