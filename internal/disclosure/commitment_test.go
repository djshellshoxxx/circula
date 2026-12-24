package disclosure

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func detSalt(label string) []byte {
	sum := sha256.Sum256([]byte("test-salt:" + label))
	return sum[:]
}

func detHex64(label string) string {
	sum := sha256.Sum256([]byte("test-hex64:" + label))
	return hex.EncodeToString(sum[:])
}

func TestPublicVerificationContextValidation(t *testing.T) {
	validGenesis := PublicVerificationContext{
		ProtocolVersion:      ProtocolVersionV1,
		NetworkCommitmentID:  detHex64("net-1"),
		LedgerSeq:            0,
		AuditSeq:             0,
		AuditHash:            "",
		StateRoot:            detHex64("state-0"),
		ConservationVerified: true,
	}
	if err := validGenesis.Validate(); err != nil {
		t.Fatalf("expected valid genesis context, got %v", err)
	}

	validLive := PublicVerificationContext{
		ProtocolVersion:      ProtocolVersionV1,
		NetworkCommitmentID:  detHex64("net-1"),
		LedgerSeq:            17,
		AuditSeq:             42,
		AuditHash:            detHex64("audit-42"),
		StateRoot:            detHex64("state-17"),
		ConservationVerified: true,
	}
	if err := validLive.Validate(); err != nil {
		t.Fatalf("expected valid live context, got %v", err)
	}

	cases := []struct {
		name string
		mod  func(c *PublicVerificationContext)
	}{
		{"wrong protocol", func(c *PublicVerificationContext) { c.ProtocolVersion = "circula.disclosure.v2" }},
		{"uppercase network commitment", func(c *PublicVerificationContext) { c.NetworkCommitmentID = strings.ToUpper(c.NetworkCommitmentID) }},
		{"raw uuid network id rejected", func(c *PublicVerificationContext) { c.NetworkCommitmentID = "01950000-0000-7000-8000-000000000010" }},
		{"negative ledger_seq", func(c *PublicVerificationContext) { c.LedgerSeq = -1 }},
		{"negative audit_seq", func(c *PublicVerificationContext) { c.AuditSeq = -1 }},
		{"audit_seq 0 with hash", func(c *PublicVerificationContext) { c.AuditSeq = 0; c.AuditHash = detHex64("bad") }},
		{"audit_seq > 0 empty hash", func(c *PublicVerificationContext) { c.AuditSeq = 1; c.AuditHash = "" }},
		{"invalid state_root", func(c *PublicVerificationContext) { c.StateRoot = "not-hex" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := validLive
			tc.mod(&c)
			if err := c.Validate(); !errors.Is(err, ErrInvalidPublicContext) {
				t.Fatalf("expected ErrInvalidPublicContext, got %v", err)
			}
		})
	}
}

func TestCommitFieldSaltingAndRejections(t *testing.T) {
	saltA := detSalt("a")
	saltB := detSalt("b")

	c1, err := CommitField("amount", "100", saltA)
	if err != nil {
		t.Fatalf("CommitField failed: %v", err)
	}
	// Independently verify exact SHA-256 preimage bytes.
	var pre []byte
	pre = append(pre, "circula.field.commit.v1\n"...)
	pre = binary.BigEndian.AppendUint64(pre, uint64(len("amount")))
	pre = append(pre, "amount"...)
	pre = binary.BigEndian.AppendUint64(pre, uint64(len("100")))
	pre = append(pre, "100"...)
	pre = binary.BigEndian.AppendUint64(pre, uint64(len(saltA)))
	pre = append(pre, saltA...)
	want := sha256.Sum256(pre)
	if c1 != hex.EncodeToString(want[:]) {
		t.Fatalf("commitment mismatch: got %s want %x", c1, want)
	}

	// Same low-entropy value with different 32-byte salt yields distinct commitment.
	c2, err := CommitField("amount", "100", saltB)
	if err != nil {
		t.Fatalf("CommitField failed: %v", err)
	}
	if c1 == c2 {
		t.Fatalf("distinct salts must not collide")
	}

	// Reject short, empty, oversized, and all-zero salts.
	if _, err := CommitField("amount", "100", nil); !errors.Is(err, ErrInvalidSaltLength) {
		t.Fatalf("nil salt: got %v", err)
	}
	if _, err := CommitField("amount", "100", saltA[:31]); !errors.Is(err, ErrInvalidSaltLength) {
		t.Fatalf("31-byte salt: got %v", err)
	}
	if _, err := CommitField("amount", "100", append(saltA, 0x01)); !errors.Is(err, ErrInvalidSaltLength) {
		t.Fatalf("33-byte salt: got %v", err)
	}
	if _, err := CommitField("amount", "100", make([]byte, 32)); !errors.Is(err, ErrWeakSalt) {
		t.Fatalf("all-zero salt: got %v", err)
	}

	// Reject invalid field names and oversized values.
	if _, err := CommitField("", "100", saltA); !errors.Is(err, ErrInvalidFieldName) {
		t.Fatalf("empty name: got %v", err)
	}
	if _, err := CommitField("Amount", "100", saltA); !errors.Is(err, ErrInvalidFieldName) {
		t.Fatalf("uppercase name: got %v", err)
	}
	if _, err := CommitField("amount", strings.Repeat("x", MaxFieldValueBytes+1), saltA); err == nil {
		t.Fatalf("expected oversized value error")
	}

	// Unconditionally reject all 12 global forbidden fields (including case/space variants).
	for _, forbidden := range ForbiddenFields() {
		if _, err := CommitField(forbidden, "synthetic", saltA); !errors.Is(err, ErrForbiddenField) {
			t.Fatalf("forbidden field %q: got %v", forbidden, err)
		}
		if _, err := CommitField(" "+strings.ToUpper(forbidden)+" ", "synthetic", saltA); !errors.Is(err, ErrForbiddenField) {
			t.Fatalf("uppercase forbidden field %q: got %v", forbidden, err)
		}
	}
}

func TestGenerateSalt(t *testing.T) {
	s1, err := GenerateSalt()
	if err != nil {
		t.Fatalf("GenerateSalt failed: %v", err)
	}
	s2, err := GenerateSalt()
	if err != nil {
		t.Fatalf("GenerateSalt failed: %v", err)
	}
	if len(s1) != FieldSaltSize || len(s2) != FieldSaltSize {
		t.Fatalf("unexpected salt lengths: %d, %d", len(s1), len(s2))
	}
	if bytes.Equal(s1, s2) {
		t.Fatalf("two random 256-bit salts should not be equal")
	}
}

func TestFieldTreeRFC6962SelectiveDisclosure(t *testing.T) {
	// Test RFC 6962 inclusion proofs across power-of-two and non-power-of-two tree sizes.
	for _, n := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 15, 16, 17} {
		t.Run(fmt.Sprintf("leaves=%d", n), func(t *testing.T) {
			inputs := make([]FieldInput, n)
			for i := 0; i < n; i++ {
				// Deliberately insert in reverse order to confirm canonical sorting.
				idx := n - 1 - i
				inputs[i] = FieldInput{
					Name:  fmt.Sprintf("field_%02d", idx),
					Value: fmt.Sprintf("val-%d", idx),
					Salt:  detSalt(fmt.Sprintf("n=%d-i=%d", n, idx)),
				}
			}
			tree, err := BuildFieldTree(inputs)
			if err != nil {
				t.Fatalf("BuildFieldTree(%d): %v", n, err)
			}
			if tree.Len() != n {
				t.Fatalf("Len() = %d, want %d", tree.Len(), n)
			}

			// Rebuilding from commitments in forward order must yield identical root.
			commits := make([]FieldCommitment, n)
			for i := 0; i < n; i++ {
				name := fmt.Sprintf("field_%02d", i)
				c, ok := tree.Commitment(name)
				if !ok {
					t.Fatalf("missing commitment for %s", name)
				}
				commits[i] = FieldCommitment{Name: name, Commitment: c}
			}
			treeFromCommits, err := BuildFieldTreeFromCommitments(commits)
			if err != nil {
				t.Fatalf("BuildFieldTreeFromCommitments: %v", err)
			}
			if tree.Root() != treeFromCommits.Root() {
				t.Fatalf("root mismatch: %s != %s", tree.Root(), treeFromCommits.Root())
			}

			for i := 0; i < n; i++ {
				name := fmt.Sprintf("field_%02d", i)
				commit, _ := tree.Commitment(name)
				proof, err := tree.InclusionProof(name)
				if err != nil {
					t.Fatalf("InclusionProof(%s): %v", name, err)
				}
				if proof.LeafIndex != i || proof.TotalLeaves != n {
					t.Fatalf("unexpected proof indices: %+v", proof)
				}
				if err := VerifyFieldInclusion(commit, proof, tree.Root()); err != nil {
					t.Fatalf("VerifyFieldInclusion(%s): %v", name, err)
				}

				// Negative control: wrong leaf index.
				if n > 1 {
					badIdx := proof
					badIdx.LeafIndex = (i + 1) % n
					if err := VerifyFieldInclusion(commit, badIdx, tree.Root()); !errors.Is(err, ErrInvalidInclusionProof) {
						t.Fatalf("wrong leaf_index should fail, got %v", err)
					}
				}
				// Negative control: extra hash appended to audit path.
				extra := proof
				extra.AuditPath = append(append([]string(nil), proof.AuditPath...), detHex64("extra"))
				if err := VerifyFieldInclusion(commit, extra, tree.Root()); !errors.Is(err, ErrInvalidInclusionProof) {
					t.Fatalf("extra audit path hash should fail, got %v", err)
				}
				// Negative control: truncated audit path.
				if len(proof.AuditPath) > 0 {
					trunc := proof
					trunc.AuditPath = proof.AuditPath[:len(proof.AuditPath)-1]
					if err := VerifyFieldInclusion(commit, trunc, tree.Root()); !errors.Is(err, ErrInvalidInclusionProof) {
						t.Fatalf("truncated audit path should fail, got %v", err)
					}
				}
			}
		})
	}

	// Selective disclosure: commit 6 trade fields including counterparty_id and note,
	// reveal ONLY amount and status!
	tradeTree, err := BuildFieldTree([]FieldInput{
		{Name: "amount", Value: "2500", Salt: detSalt("trade-amount")},
		{Name: "status", Value: "completed", Salt: detSalt("trade-status")},
		{Name: "counterparty_id", Value: "01950000-0000-7000-8000-000000000102", Salt: detSalt("trade-cp")},
		{Name: "note", Value: "community repair work", Salt: detSalt("trade-note")},
		{Name: "trade_ref", Value: "01950000-0000-7000-8000-000000000201", Salt: detSalt("trade-ref")},
		{Name: "ledger_seq", Value: "17", Salt: detSalt("trade-seq")},
	})
	if err != nil {
		t.Fatalf("BuildFieldTree(trade): %v", err)
	}
	disclosed, err := tradeTree.SelectDisclosedFields(PurposeSingleTradeProof, []string{"status", "amount"})
	if err != nil {
		t.Fatalf("SelectDisclosedFields: %v", err)
	}
	if len(disclosed) != 2 || disclosed[0].Name != "amount" || disclosed[1].Name != "status" {
		t.Fatalf("expected sorted [amount, status], got %+v", disclosed)
	}
	for _, f := range disclosed {
		if err := VerifyFieldInclusion(f.Commitment, f.Proof, tradeTree.Root()); err != nil {
			t.Fatalf("selective proof failed for %s: %v", f.Name, err)
		}
	}
	// Attempting to selectively disclose counterparty_id or note under single_trade_proof fails!
	if _, err := tradeTree.SelectDisclosedFields(PurposeSingleTradeProof, []string{"amount", "counterparty_id"}); !errors.Is(err, ErrFieldNotAllowlisted) {
		t.Fatalf("expected ErrFieldNotAllowlisted for counterparty_id, got %v", err)
	}
	if _, err := tradeTree.SelectDisclosedFields(PurposeSingleTradeProof, []string{"amount", "note"}); !errors.Is(err, ErrFieldNotAllowlisted) {
		t.Fatalf("expected ErrFieldNotAllowlisted for note, got %v", err)
	}
}

func TestDeriveScopedPseudonymUnlinkability(t *testing.T) {
	scopeKey := detSalt("scope-key-01")
	netID := "01950000-0000-7000-8000-000000000010"
	subjectID := "01950000-0000-7000-8000-000000000101"
	audA := "auditor-alpha.example.test"
	audB := "cooperative-beta.example.test"

	pA, err := DeriveScopedPseudonym(scopeKey, netID, audA, subjectID)
	if err != nil {
		t.Fatalf("DeriveScopedPseudonym A: %v", err)
	}
	pB, err := DeriveScopedPseudonym(scopeKey, netID, audB, subjectID)
	if err != nil {
		t.Fatalf("DeriveScopedPseudonym B: %v", err)
	}
	if len(pA) != 64 || len(pB) != 64 {
		t.Fatalf("expected 64-hex pseudonyms, got %d and %d", len(pA), len(pB))
	}
	if pA == pB {
		t.Fatalf("same subject across different audiences must produce unlinkable pseudonyms")
	}

	// Independently verify exact HMAC-SHA256 bytes.
	var msg []byte
	msg = append(msg, "circula.pseudonym.v1\n"...)
	msg = binary.BigEndian.AppendUint64(msg, uint64(len(netID)))
	msg = append(msg, netID...)
	msg = binary.BigEndian.AppendUint64(msg, uint64(len(audA)))
	msg = append(msg, audA...)
	msg = binary.BigEndian.AppendUint64(msg, uint64(len(subjectID)))
	msg = append(msg, subjectID...)
	mac := hmac.New(sha256.New, scopeKey)
	mac.Write(msg)
	if pA != hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("HMAC mismatch: got %s want %x", pA, mac.Sum(nil))
	}

	// Negative controls.
	if _, err := DeriveScopedPseudonym(scopeKey[:31], netID, audA, subjectID); !errors.Is(err, ErrInvalidScopeKey) {
		t.Fatalf("expected ErrInvalidScopeKey for 31-byte key, got %v", err)
	}
	if _, err := DeriveScopedPseudonym(make([]byte, 32), netID, audA, subjectID); !errors.Is(err, ErrInvalidScopeKey) {
		t.Fatalf("expected ErrInvalidScopeKey for zero key, got %v", err)
	}
	if _, err := DeriveScopedPseudonym(scopeKey, "", audA, subjectID); err == nil {
		t.Fatalf("expected error for empty networkID")
	}
	if _, err := DeriveScopedPseudonym(scopeKey, netID, "", subjectID); err == nil {
		t.Fatalf("expected error for empty audience")
	}
	if _, err := DeriveScopedPseudonym(scopeKey, netID, audA, ""); err == nil {
		t.Fatalf("expected error for empty subjectID")
	}
}

func TestPurposeAllowlistsAndGlobalDenylist(t *testing.T) {
	// Conservation proof must never allow member IDs, pseudonyms, or individual balances.
	for _, disallowed := range []string{"pseudonym", "balance", "effective_limit", "counterparty_id", "member_id"} {
		if err := ValidateDisclosedField(PurposeConservationProof, disallowed); !errors.Is(err, ErrFieldNotAllowlisted) {
			t.Fatalf("conservation_proof should reject %q with ErrFieldNotAllowlisted, got %v", disallowed, err)
		}
	}
	// Balance attestation must allow its exact 5 minimal fields.
	wantBalance := []string{"as_of_ms", "balance", "effective_limit", "ledger_seq", "pseudonym"}
	gotBalance := AllowedFieldsForPurpose(PurposeBalanceAttestation)
	if strings.Join(gotBalance, ",") != strings.Join(wantBalance, ",") {
		t.Fatalf("balance_attestation allowlist = %v, want %v", gotBalance, wantBalance)
	}
	// Every global forbidden field is rejected across every valid purpose.
	allPurposes := []DisclosurePurpose{
		PurposeBalanceAttestation,
		PurposeSingleTradeProof,
		PurposeAuditInclusionProof,
		PurposeConservationProof,
		PurposeAuthorizedComplianceMinimal,
	}
	for _, p := range allPurposes {
		for _, f := range ForbiddenFields() {
			if err := ValidateDisclosedField(p, f); !errors.Is(err, ErrForbiddenField) {
				t.Fatalf("purpose %s should reject forbidden field %s, got %v", p, f, err)
			}
		}
	}
	if AllowedFieldsForPurpose("unknown_purpose") != nil {
		t.Fatalf("unknown purpose should have nil allowlist")
	}
}
