package protocolcheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func decodeHex32(t *testing.T, label, s string) [32]byte {
	t.Helper()
	raw, err := statecommit.DecodeStrictLowerHex(s, 32)
	if err != nil {
		t.Fatalf("%s: decode 32-byte lower hex %q: %v", label, s, err)
	}
	var out [32]byte
	copy(out[:], raw)
	return out
}

func assertStatecommitError(t *testing.T, id string, got error, wantName string) {
	t.Helper()
	wantMap := map[string]error{
		"ErrInvalidDomainContext":    statecommit.ErrInvalidDomainContext,
		"ErrInvalidAccount":          statecommit.ErrInvalidAccount,
		"ErrDuplicateAccount":        statecommit.ErrDuplicateAccount,
		"ErrInvalidSystemAccount":    statecommit.ErrInvalidSystemAccount,
		"ErrBalanceOutOfBounds":      statecommit.ErrBalanceOutOfBounds,
		"ErrBalanceAdjustment":       statecommit.ErrBalanceAdjustment,
		"ErrConservationViolation":   statecommit.ErrConservationViolation,
		"ErrEntryTampered":           statecommit.ErrEntryTampered,
		"ErrUnknownAccount":          statecommit.ErrUnknownAccount,
		"ErrSequenceViolation":       statecommit.ErrSequenceViolation,
		"ErrInvalidAuditHash":        statecommit.ErrInvalidAuditHash,
		"ErrCommitmentMismatch":      statecommit.ErrCommitmentMismatch,
		"ErrCrossNetworkReplay":      statecommit.ErrCrossNetworkReplay,
		"ErrCrossInstanceReplay":     statecommit.ErrCrossInstanceReplay,
		"ErrProtocolVersionMismatch": statecommit.ErrProtocolVersionMismatch,
		"ErrInvalidMerkleProof":      statecommit.ErrInvalidMerkleProof,
		"ErrMerkleProofFailed":       statecommit.ErrMerkleProofFailed,
		"ErrTransitionInvalid":       statecommit.ErrTransitionInvalid,
		"ErrTransitionHashMismatch":  statecommit.ErrTransitionHashMismatch,
		"ErrTransitionChainBroken":   statecommit.ErrTransitionChainBroken,
		"ErrDuplicateTransition":     statecommit.ErrDuplicateTransition,
		"ErrAuditHashEquivocation":   statecommit.ErrAuditHashEquivocation,
	}
	wantErr, ok := wantMap[wantName]
	if !ok {
		t.Fatalf("%s: unknown expected_error %q", id, wantName)
	}
	if !errors.Is(got, wantErr) {
		t.Fatalf("%s: got error %v, want errors.Is(..., %v)", id, got, wantErr)
	}
}

// TestRound2Draft202012SchemasAndDocuments compiles and validates all 6 new
// Round 2 protocol schemas and documents using Draft 2020-12 jsonschema/v6.
func TestRound2Draft202012SchemasAndDocuments(t *testing.T) {
	pairs := []struct {
		schema string
		doc    string
	}{
		{"state-commitment-v1.schema.json", "state-commitment-v1-vectors.json"},
		{"checkpoint-bundle-v1.schema.json", "checkpoint-bundle-v1-vectors.json"},
		{"admin-transitions-v1.schema.json", "admin-transitions-v1-vectors.json"},
		{"verification-flows.schema.json", "verification-flows.json"},
	}

	for _, p := range pairs {
		t.Run(p.doc, func(t *testing.T) {
			sch := compileProtocolSchema(t, p.schema, "")
			raw, err := os.ReadFile(filepath.Join(protocolDir(t), p.doc))
			if err != nil {
				t.Fatalf("read %s: %v", p.doc, err)
			}
			inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("unmarshal %s: %v", p.doc, err)
			}
			if err := sch.Validate(inst); err != nil {
				t.Fatalf("schema %s rejected %s: %v", p.schema, p.doc, err)
			}
			// Negative control: unknown top-level field must be rejected.
			if m, ok := inst.(map[string]any); ok {
				m["unexpected_round2_field"] = true
				if err := sch.Validate(m); err == nil {
					t.Fatalf("schema %s accepted unexpected_round2_field in %s", p.schema, p.doc)
				}
			}
		})
	}

	// Validate CPS-016-atomicity-model.json and CPS-017-interoperability-model.json
	// against protocol-models.schema.json (without mutating the pinned file on disk).
	pmRaw, err := os.ReadFile(filepath.Join(protocolDir(t), "protocol-models.schema.json"))
	if err != nil {
		t.Fatalf("read protocol-models.schema.json: %v", err)
	}
	var pmMap map[string]any
	if err := json.Unmarshal(pmRaw, &pmMap); err != nil {
		t.Fatalf("unmarshal protocol-models.schema.json: %v", err)
	}
	props := pmMap["properties"].(map[string]any)
	volProp := props["volume"].(map[string]any)
	volEnum := append([]any(nil), volProp["enum"].([]any)...)
	volProp["enum"] = append(volEnum, "CPS-016", "CPS-017")
	extBytes, err := json.Marshal(pmMap)
	if err != nil {
		t.Fatalf("marshal extended protocol-models schema: %v", err)
	}
	extInst, err := jsonschema.UnmarshalJSON(bytes.NewReader(extBytes))
	if err != nil {
		t.Fatalf("unmarshal extended schema: %v", err)
	}
	c := jsonschema.NewCompiler()
	c.UseRegexpEngine(func(s string) (jsonschema.Regexp, error) {
		translated := strings.ReplaceAll(s, `$(?![\s\S])`, `\z`)
		return regexp.Compile(translated)
	})
	const extURI = "https://circula.protocol/schemas/protocol-models.round2-ext.schema.json"
	if err := c.AddResource(extURI, extInst); err != nil {
		t.Fatalf("add extended schema resource: %v", err)
	}
	extSchema, err := c.Compile(extURI)
	if err != nil {
		t.Fatalf("compile extended protocol-models schema: %v", err)
	}
	untouchedSchema := compileProtocolSchema(t, "protocol-models.schema.json", "")
	repoRoot := filepath.Join(protocolDir(t), "..", "..")

	for _, tc := range []struct {
		file   string
		volume string
	}{
		{"CPS-016-atomicity-model.json", "CPS-016"},
		{"CPS-017-interoperability-model.json", "CPS-017"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(protocolDir(t), tc.file))
			if err != nil {
				t.Fatalf("read %s: %v", tc.file, err)
			}
			inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("unmarshal %s: %v", tc.file, err)
			}
			if err := extSchema.Validate(inst); err != nil {
				t.Fatalf("extended protocol-models schema rejected %s: %v", tc.file, err)
			}
			// Prove 100% structural fidelity against untouched pinned schema on disk.
			var projected map[string]any
			if err := json.Unmarshal(raw, &projected); err != nil {
				t.Fatalf("unmarshal projected %s: %v", tc.file, err)
			}
			if projected["volume"] != tc.volume {
				t.Fatalf("%s volume = %v, want %s", tc.file, projected["volume"], tc.volume)
			}
			projected["volume"] = "CPS-011"
			assertJSONValidates(t, untouchedSchema, tc.file+"/projected", projected)

			// Verify every referenced source file and related vector file exists.
			for _, rawRef := range projected["source_refs"].([]any) {
				refFile := rawRef.(map[string]any)["file"].(string)
				if _, err := os.Stat(filepath.Join(repoRoot, refFile)); err != nil {
					t.Fatalf("%s: missing source_ref file %s: %v", tc.file, refFile, err)
				}
			}
			for _, rawVec := range projected["related_vectors"].([]any) {
				vecFile := rawVec.(string)
				if _, err := os.Stat(filepath.Join(protocolDir(t), vecFile)); err != nil {
					t.Fatalf("%s: missing related_vector %s: %v", tc.file, vecFile, err)
				}
			}
		})
	}
}

type round2StateCommitmentDoc struct {
	EmptyMerkleRootHex        string `json:"empty_merkle_root_hex"`
	SnapshotCommitmentVectors []struct {
		ID                             string                          `json:"id"`
		Operation                      string                          `json:"operation"`
		Snapshot                       statecommit.LedgerSnapshotInput `json:"snapshot"`
		ExpectedCommitment             *statecommit.StateCommitment    `json:"expected_commitment"`
		CanonicalCommitmentPreimageHex string                          `json:"canonical_commitment_preimage_hex"`
		ExpectedValid                  bool                            `json:"expected_valid"`
		ExpectedError                  *string                         `json:"expected_error"`
	} `json:"snapshot_commitment_vectors"`
	MerkleInclusionVectors []struct {
		ID               string   `json:"id"`
		LeavesHex        []string `json:"leaves_hex"`
		ExpectedTreeSize int      `json:"expected_tree_size"`
		ExpectedRootHex  string   `json:"expected_root_hex"`
		Proof            struct {
			LeafIndex int      `json:"leaf_index"`
			TreeSize  int      `json:"tree_size"`
			LeafHash  string   `json:"leaf_hash"`
			AuditPath []string `json:"audit_path"`
		} `json:"proof"`
		ExpectedValid bool    `json:"expected_valid"`
		ExpectedError *string `json:"expected_error"`
	} `json:"merkle_inclusion_vectors"`
	MerkleConsistencyVectors []struct {
		ID        string   `json:"id"`
		LeavesHex []string `json:"leaves_hex"`
		Proof     struct {
			OldSize   int      `json:"old_size"`
			NewSize   int      `json:"new_size"`
			OldRoot   string   `json:"old_root"`
			NewRoot   string   `json:"new_root"`
			ProofPath []string `json:"proof_path"`
		} `json:"proof"`
		ExpectedValid bool    `json:"expected_valid"`
		ExpectedError *string `json:"expected_error"`
	} `json:"merkle_consistency_vectors"`
	TransitionChainVectors []struct {
		ID                              string                         `json:"id"`
		Context                         statecommit.DomainContext      `json:"context"`
		GenesisCommitmentHash           string                         `json:"genesis_commitment_hash"`
		Transitions                     []statecommit.LedgerTransition `json:"transitions"`
		CanonicalTransitionPreimagesHex []string                       `json:"canonical_transition_preimages_hex"`
		ExpectedValid                   bool                           `json:"expected_valid"`
		ExpectedError                   *string                        `json:"expected_error"`
	} `json:"transition_chain_vectors"`
}

// TestRound2StateCommitmentVectorsAgainstStatecommit executes every single
// vector in docs/protocols/state-commitment-v1-vectors.json directly against
// production internal/statecommit functions.
func TestRound2StateCommitmentVectorsAgainstStatecommit(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(protocolDir(t), "state-commitment-v1-vectors.json"))
	if err != nil {
		t.Fatalf("read state-commitment-v1-vectors.json: %v", err)
	}
	var doc round2StateCommitmentDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal state-commitment-v1-vectors.json: %v", err)
	}

	emptyRoot := statecommit.EmptyMerkleRoot()
	if gotEmpty := hex.EncodeToString(emptyRoot[:]); gotEmpty != doc.EmptyMerkleRootHex {
		t.Fatalf("EmptyMerkleRoot() = %s, want %s", gotEmpty, doc.EmptyMerkleRootHex)
	}

	// 1. Snapshot commitment vectors.
	for _, v := range doc.SnapshotCommitmentVectors {
		t.Run("snapshot/"+v.ID, func(t *testing.T) {
			switch v.Operation {
			case "build":
				got, err := statecommit.BuildStateCommitment(v.Snapshot)
				if v.ExpectedValid {
					if err != nil {
						t.Fatalf("BuildStateCommitment failed: %v", err)
					}
					if v.ExpectedCommitment == nil || *got != *v.ExpectedCommitment {
						t.Fatalf("StateCommitment mismatch:\ngot:  %+v\nwant: %+v", got, v.ExpectedCommitment)
					}
					if v.CanonicalCommitmentPreimageHex != "" {
						gotPre := hex.EncodeToString(statecommit.CanonicalStateCommitmentBytes(*got))
						if gotPre != v.CanonicalCommitmentPreimageHex {
							t.Fatalf("canonical preimage mismatch:\ngot:  %s\nwant: %s", gotPre, v.CanonicalCommitmentPreimageHex)
						}
					}
					if err := statecommit.VerifyStateCommitment(v.Snapshot, got); err != nil {
						t.Fatalf("VerifyStateCommitment on built commitment failed: %v", err)
					}
				} else {
					if err == nil {
						t.Fatalf("expected error %v, got nil", *v.ExpectedError)
					}
					assertStatecommitError(t, v.ID, err, *v.ExpectedError)
				}
			case "verify":
				err := statecommit.VerifyStateCommitment(v.Snapshot, v.ExpectedCommitment)
				if v.ExpectedValid {
					if err != nil {
						t.Fatalf("VerifyStateCommitment failed: %v", err)
					}
				} else {
					if err == nil {
						t.Fatalf("expected error %v, got nil", *v.ExpectedError)
					}
					assertStatecommitError(t, v.ID, err, *v.ExpectedError)
				}
			default:
				t.Fatalf("unknown operation %q", v.Operation)
			}
		})
	}

	// 2. RFC 6962 Merkle inclusion vectors.
	for _, v := range doc.MerkleInclusionVectors {
		t.Run("inclusion/"+v.ID, func(t *testing.T) {
			leaves := make([][32]byte, len(v.LeavesHex))
			for i, h := range v.LeavesHex {
				leaves[i] = decodeHex32(t, v.ID+"/leaf", h)
			}
			expectedRoot := decodeHex32(t, v.ID+"/root", v.ExpectedRootHex)
			if gotRoot := statecommit.MerkleRoot(leaves); gotRoot != expectedRoot {
				t.Fatalf("MerkleRoot mismatch: got %x want %x", gotRoot, expectedRoot)
			}
			auditPath := make([][32]byte, len(v.Proof.AuditPath))
			for i, h := range v.Proof.AuditPath {
				auditPath[i] = decodeHex32(t, v.ID+"/path", h)
			}
			proof := &statecommit.InclusionProof{
				LeafIndex: v.Proof.LeafIndex,
				TreeSize:  v.Proof.TreeSize,
				LeafHash:  decodeHex32(t, v.ID+"/leaf_hash", v.Proof.LeafHash),
				AuditPath: auditPath,
			}
			err := statecommit.VerifyInclusionProofAgainst(proof, v.ExpectedTreeSize, expectedRoot)
			if v.ExpectedValid {
				if err != nil {
					t.Fatalf("VerifyInclusionProofAgainst failed: %v", err)
				}
				recomp, err := statecommit.ComputeInclusionProof(leaves, v.Proof.LeafIndex)
				if err != nil {
					t.Fatalf("ComputeInclusionProof failed: %v", err)
				}
				if recomp.LeafHash != proof.LeafHash || !slices.Equal(recomp.AuditPath, proof.AuditPath) {
					t.Fatalf("recomputed inclusion proof differed from fixture")
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v, got nil", *v.ExpectedError)
				}
				assertStatecommitError(t, v.ID, err, *v.ExpectedError)
			}
		})
	}

	// 3. RFC 6962 Merkle consistency vectors.
	for _, v := range doc.MerkleConsistencyVectors {
		t.Run("consistency/"+v.ID, func(t *testing.T) {
			leaves := make([][32]byte, len(v.LeavesHex))
			for i, h := range v.LeavesHex {
				leaves[i] = decodeHex32(t, v.ID+"/leaf", h)
			}
			proofPath := make([][32]byte, len(v.Proof.ProofPath))
			for i, h := range v.Proof.ProofPath {
				proofPath[i] = decodeHex32(t, v.ID+"/proof_path", h)
			}
			proof := &statecommit.ConsistencyProof{
				OldSize:   v.Proof.OldSize,
				NewSize:   v.Proof.NewSize,
				OldRoot:   decodeHex32(t, v.ID+"/old_root", v.Proof.OldRoot),
				NewRoot:   decodeHex32(t, v.ID+"/new_root", v.Proof.NewRoot),
				ProofPath: proofPath,
			}
			err := statecommit.VerifyConsistencyProof(proof)
			if v.ExpectedValid {
				if err != nil {
					t.Fatalf("VerifyConsistencyProof failed: %v", err)
				}
				recomp, err := statecommit.ComputeConsistencyProof(leaves, v.Proof.OldSize)
				if err != nil {
					t.Fatalf("ComputeConsistencyProof failed: %v", err)
				}
				if recomp.OldRoot != proof.OldRoot || recomp.NewRoot != proof.NewRoot || !slices.Equal(recomp.ProofPath, proof.ProofPath) {
					t.Fatalf("recomputed consistency proof differed from fixture")
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v, got nil", *v.ExpectedError)
				}
				assertStatecommitError(t, v.ID, err, *v.ExpectedError)
			}
		})
	}

	// 4. Authenticated LedgerTransition chain vectors.
	for _, v := range doc.TransitionChainVectors {
		t.Run("transition/"+v.ID, func(t *testing.T) {
			err := statecommit.VerifyTransitionChain(v.GenesisCommitmentHash, v.Context, v.Transitions)
			if v.ExpectedValid {
				if err != nil {
					t.Fatalf("VerifyTransitionChain failed: %v", err)
				}
				for i, wantPre := range v.CanonicalTransitionPreimagesHex {
					gotPre := hex.EncodeToString(statecommit.CanonicalTransitionBytes(v.Transitions[i]))
					if gotPre != wantPre {
						t.Fatalf("transition[%d] preimage mismatch:\ngot:  %s\nwant: %s", i, gotPre, wantPre)
					}
					gotHash := statecommit.ComputeTransitionHash(v.Transitions[i])
					if gotHash != v.Transitions[i].TransitionHash {
						t.Fatalf("transition[%d] hash mismatch: got %s want %s", i, gotHash, v.Transitions[i].TransitionHash)
					}
				}
			} else {
				if err == nil {
					t.Fatalf("expected error %v, got nil", *v.ExpectedError)
				}
				assertStatecommitError(t, v.ID, err, *v.ExpectedError)
			}
		})
	}
}

type round2BundleScope struct {
	ScopeID             string `json:"scope_id"`
	AuditSeq            int64  `json:"audit_seq"`
	AuditHash           string `json:"audit_hash"`
	LedgerSeq           int64  `json:"ledger_seq"`
	StateCommitmentHash string `json:"state_commitment_hash"`
}

type round2BundlePayload struct {
	ProtocolVersion string              `json:"protocol_version"`
	DBID            string              `json:"db_id"`
	CheckpointSeq   int64               `json:"checkpoint_seq"`
	PrevBundleHash  string              `json:"prev_bundle_hash"`
	BackupSeq       int64               `json:"backup_seq"`
	CreatedAtMs     int64               `json:"created_at_ms"`
	Scopes          []round2BundleScope `json:"scopes"`
}

type round2SignedBundle struct {
	Payload      round2BundlePayload `json:"payload"`
	SignerID     string              `json:"signer_id"`
	SignatureHex string              `json:"signature_hex"`
}

type round2BundleVectorsDoc struct {
	DomainPrefix    string `json:"domain_prefix"`
	DomainPrefixHex string `json:"domain_prefix_hex"`
	Signers         []struct {
		SignerID  string `json:"signer_id"`
		Trusted   bool   `json:"trusted"`
		SeedHex   string `json:"seed_hex"`
		PublicHex string `json:"public_hex"`
	} `json:"signers"`
	PreimageVectors []struct {
		ID                   string              `json:"id"`
		Payload              round2BundlePayload `json:"payload"`
		CanonicalPreimageHex string              `json:"canonical_preimage_hex"`
		BundleHash           string              `json:"bundle_hash"`
	} `json:"preimage_vectors"`
	SingleSignerVectors []struct {
		ID             string             `json:"id"`
		TrustedSigners []string           `json:"trusted_signers"`
		Bundle         round2SignedBundle `json:"bundle"`
		ExpectedValid  bool               `json:"expected_valid"`
		ExpectedError  *string            `json:"expected_error"`
	} `json:"single_signer_vectors"`
	QuorumVectors []struct {
		ID             string   `json:"id"`
		TrustedSigners []string `json:"trusted_signers"`
		Threshold      int      `json:"threshold"`
		Bundle         struct {
			Payload      round2BundlePayload `json:"payload"`
			Attestations []struct {
				SignerID     string `json:"signer_id"`
				SignatureHex string `json:"signature_hex"`
			} `json:"attestations"`
		} `json:"bundle"`
		ExpectedValid           bool     `json:"expected_valid"`
		ExpectedVerifiedSigners []string `json:"expected_verified_signers"`
		ExpectedError           *string  `json:"expected_error"`
	} `json:"quorum_vectors"`
	ProgressionVectors []struct {
		ID             string             `json:"id"`
		TrustedSigners []string           `json:"trusted_signers"`
		Previous       round2SignedBundle `json:"previous"`
		Candidate      round2SignedBundle `json:"candidate"`
		ExpectedValid  bool               `json:"expected_valid"`
		ExpectedError  *string            `json:"expected_error"`
	} `json:"progression_vectors"`
}

func encodeRound2BundlePayload(p round2BundlePayload) []byte {
	var out []byte
	out = append(out, "circula.checkpoint.bundle.v1\n"...)
	out = statecommit.AppendString(out, p.ProtocolVersion)
	out = statecommit.AppendString(out, p.DBID)
	out = statecommit.AppendInt64(out, p.CheckpointSeq)
	out = statecommit.AppendString(out, p.PrevBundleHash)
	out = statecommit.AppendInt64(out, p.BackupSeq)
	out = statecommit.AppendInt64(out, p.CreatedAtMs)
	out = binary.BigEndian.AppendUint64(out, uint64(len(p.Scopes)))
	for _, sc := range p.Scopes {
		out = statecommit.AppendString(out, sc.ScopeID)
		out = statecommit.AppendInt64(out, sc.AuditSeq)
		out = statecommit.AppendString(out, sc.AuditHash)
		out = statecommit.AppendInt64(out, sc.LedgerSeq)
		out = statecommit.AppendString(out, sc.StateCommitmentHash)
	}
	return out
}

// TestRound2CheckpointBundleVectorsCryptoAndFraming verifies canonical binary
// framing, ComputeBundleHash, strict Ed25519 signatures, cross-domain rejection,
// and 2-of-3 quorum rules for docs/protocols/checkpoint-bundle-v1-vectors.json
// directly against internal/statecommit Ed25519 primitives.
func TestRound2CheckpointBundleVectorsCryptoAndFraming(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(protocolDir(t), "checkpoint-bundle-v1-vectors.json"))
	if err != nil {
		t.Fatalf("read checkpoint-bundle-v1-vectors.json: %v", err)
	}
	var doc round2BundleVectorsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal checkpoint-bundle-v1-vectors.json: %v", err)
	}

	if gotHex := hex.EncodeToString([]byte(doc.DomainPrefix)); gotHex != doc.DomainPrefixHex {
		t.Fatalf("domain_prefix_hex mismatch: got %s want %s", gotHex, doc.DomainPrefixHex)
	}

	pubByID := make(map[string]statecommit.Ed25519PublicKey, len(doc.Signers))
	for _, s := range doc.Signers {
		pk, err := statecommit.ParseEd25519PublicKeyHex(s.PublicHex)
		if err != nil {
			t.Fatalf("signer %s ParseEd25519PublicKeyHex: %v", s.SignerID, err)
		}
		seedArr := decodeHex32(t, "signer/"+s.SignerID, s.SeedHex)
		cs, err := statecommit.NewEd25519CheckpointSignerFromSeedWithID(seedArr, s.SignerID)
		if err != nil {
			t.Fatalf("signer %s NewEd25519CheckpointSignerFromSeedWithID: %v", s.SignerID, err)
		}
		defer cs.Close()
		if cs.PublicKey().Hex() != s.PublicHex {
			t.Fatalf("signer %s derived pubkey %s != fixture %s", s.SignerID, cs.PublicKey().Hex(), s.PublicHex)
		}
		pubByID[s.SignerID] = pk
	}

	for _, v := range doc.PreimageVectors {
		t.Run("preimage/"+v.ID, func(t *testing.T) {
			msg := encodeRound2BundlePayload(v.Payload)
			if gotPre := hex.EncodeToString(msg); gotPre != v.CanonicalPreimageHex {
				t.Fatalf("preimage mismatch:\ngot:  %s\nwant: %s", gotPre, v.CanonicalPreimageHex)
			}
			sum := sha256.Sum256(msg)
			if gotHash := hex.EncodeToString(sum[:]); gotHash != v.BundleHash {
				t.Fatalf("bundle_hash mismatch: got %s want %s", gotHash, v.BundleHash)
			}
		})
	}

	for _, v := range doc.SingleSignerVectors {
		t.Run("single/"+v.ID, func(t *testing.T) {
			trusted := make(map[string]statecommit.Ed25519PublicKey, len(v.TrustedSigners))
			for _, id := range v.TrustedSigners {
				trusted[id] = pubByID[id]
			}
			sigBytes, err := statecommit.DecodeStrictLowerHex(v.Bundle.SignatureHex, 64)
			if err != nil {
				t.Fatalf("decode signature_hex: %v", err)
			}
			msg := encodeRound2BundlePayload(v.Bundle.Payload)
			var gotErr string
			if len(v.TrustedSigners) == 1 && v.Bundle.SignerID != v.TrustedSigners[0] {
				gotErr = "SignerIdMismatch"
			} else if pk, ok := trusted[v.Bundle.SignerID]; !ok {
				gotErr = "UnknownSigner"
			} else if err := statecommit.VerifyStrict(pk, msg, sigBytes); err != nil {
				gotErr = "InvalidSignature"
			}
			if v.ExpectedValid {
				if gotErr != "" {
					t.Fatalf("expected valid single bundle, got %s", gotErr)
				}
			} else if gotErr != *v.ExpectedError {
				t.Fatalf("got error %q, want %q", gotErr, *v.ExpectedError)
			}
		})
	}

	for _, v := range doc.QuorumVectors {
		t.Run("quorum/"+v.ID, func(t *testing.T) {
			trusted := make(map[string]statecommit.Ed25519PublicKey, len(v.TrustedSigners))
			for _, id := range v.TrustedSigners {
				trusted[id] = pubByID[id]
			}
			msg := encodeRound2BundlePayload(v.Bundle.Payload)
			seen := make(map[string]bool)
			var verified []string
			var gotErr string
			for _, att := range v.Bundle.Attestations {
				if seen[att.SignerID] {
					gotErr = "DuplicateSigner"
					break
				}
				pk, ok := trusted[att.SignerID]
				if !ok {
					gotErr = "UnknownSigner"
					break
				}
				sigBytes, err := statecommit.DecodeStrictLowerHex(att.SignatureHex, 64)
				if err != nil {
					gotErr = "InvalidSignatureEncoding"
					break
				}
				if err := statecommit.VerifyStrict(pk, msg, sigBytes); err != nil {
					gotErr = "InvalidSignature"
					break
				}
				seen[att.SignerID] = true
				verified = append(verified, att.SignerID)
			}
			if gotErr == "" && len(verified) < v.Threshold {
				gotErr = "InsufficientQuorum"
			}
			if v.ExpectedValid {
				if gotErr != "" {
					t.Fatalf("expected valid quorum bundle, got %s", gotErr)
				}
				if !slices.Equal(verified, v.ExpectedVerifiedSigners) {
					t.Fatalf("verified signers = %v, want %v", verified, v.ExpectedVerifiedSigners)
				}
			} else if gotErr != *v.ExpectedError {
				t.Fatalf("got error %q, want %q", gotErr, *v.ExpectedError)
			}
		})
	}

	for _, v := range doc.ProgressionVectors {
		t.Run("progression_sigs/"+v.ID, func(t *testing.T) {
			for label, b := range map[string]round2SignedBundle{"previous": v.Previous, "candidate": v.Candidate} {
				pk, ok := pubByID[b.SignerID]
				if !ok {
					t.Fatalf("%s unknown signer %s", label, b.SignerID)
				}
				sigBytes, err := statecommit.DecodeStrictLowerHex(b.SignatureHex, 64)
				if err != nil {
					t.Fatalf("%s decode sig: %v", label, err)
				}
				if err := statecommit.VerifyStrict(pk, encodeRound2BundlePayload(b.Payload), sigBytes); err != nil {
					t.Fatalf("%s Ed25519 signature invalid: %v", label, err)
				}
			}
		})
	}
}

type round2AdminVectorsDoc struct {
	Vectors []struct {
		ID                     string                                 `json:"id"`
		Domain                 string                                 `json:"domain"`
		Evidence               verifyevidence.AdminTransitionEvidence `json:"evidence"`
		ExpectedOK             bool                                   `json:"expected_ok"`
		ExpectedGuaranteeLevel verifyevidence.GuaranteeLevel          `json:"expected_guarantee_level"`
		ExpectedFailureCodes   []verifyevidence.FailureCode           `json:"expected_failure_codes"`
	} `json:"vectors"`
}

// TestRound2AdminTransitionsVectorsAgainstVerifyEvidence executes every single
// vector in docs/protocols/admin-transitions-v1-vectors.json directly against
// production internal/verifyevidence.VerifyAdminTransitions and validates every
// emitted VerificationResult against verification-result.schema.json.
func TestRound2AdminTransitionsVectorsAgainstVerifyEvidence(t *testing.T) {
	resultSchema := compileProtocolSchema(t, "verification-result.schema.json", "")
	raw, err := os.ReadFile(filepath.Join(protocolDir(t), "admin-transitions-v1-vectors.json"))
	if err != nil {
		t.Fatalf("read admin-transitions-v1-vectors.json: %v", err)
	}
	var doc round2AdminVectorsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal admin-transitions-v1-vectors.json: %v", err)
	}
	if len(doc.Vectors) < 20 {
		t.Fatalf("expected >= 20 admin transition vectors, got %d", len(doc.Vectors))
	}

	for _, v := range doc.Vectors {
		t.Run(v.ID, func(t *testing.T) {
			res := verifyevidence.VerifyAdminTransitions(v.Evidence)
			assertJSONValidates(t, resultSchema, "AdminTransitions/"+v.ID, res)
			if res.OK != v.ExpectedOK {
				t.Fatalf("OK = %v, want %v (failures: %+v)", res.OK, v.ExpectedOK, res.Failures)
			}
			if res.GuaranteeLevel != v.ExpectedGuaranteeLevel {
				t.Fatalf("GuaranteeLevel = %q, want %q", res.GuaranteeLevel, v.ExpectedGuaranteeLevel)
			}
			gotCodes := make([]verifyevidence.FailureCode, 0, len(res.FailureSummary))
			for code := range res.FailureSummary {
				gotCodes = append(gotCodes, code)
			}
			slices.Sort(gotCodes)
			wantCodes := slices.Clone(v.ExpectedFailureCodes)
			slices.Sort(wantCodes)
			if !slices.Equal(gotCodes, wantCodes) {
				t.Fatalf("failure_summary codes = %v, want %v (failures: %+v)", gotCodes, wantCodes, res.Failures)
			}
		})
	}
}

type round2FlowNode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
}

type round2FlowEdge struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Condition string `json:"condition"`
	Outcome   string `json:"outcome"`
}

type round2Flow struct {
	ID            string           `json:"id"`
	EntryNode     string           `json:"entry_node"`
	TerminalNodes []string         `json:"terminal_nodes"`
	Nodes         []round2FlowNode `json:"nodes"`
	Edges         []round2FlowEdge `json:"edges"`
}

func checkFlowGraphInvariants(f round2Flow) error {
	nodes := make(map[string]bool, len(f.Nodes))
	for _, n := range f.Nodes {
		if nodes[n.ID] {
			return errors.New("duplicate node id: " + n.ID)
		}
		nodes[n.ID] = true
	}
	if !nodes[f.EntryNode] {
		return errors.New("entry_node missing from nodes: " + f.EntryNode)
	}
	terminals := make(map[string]bool, len(f.TerminalNodes))
	for _, tid := range f.TerminalNodes {
		if !nodes[tid] {
			return errors.New("terminal node missing from nodes: " + tid)
		}
		terminals[tid] = true
	}
	type detKey struct{ from, cond string }
	seen := make(map[detKey]bool, len(f.Edges))
	adj := make(map[string][]string, len(f.Nodes))
	for _, e := range f.Edges {
		if !nodes[e.From] {
			return errors.New("dangling edge source: " + e.From)
		}
		if !nodes[e.To] {
			return errors.New("dangling edge target: " + e.To)
		}
		if terminals[e.From] {
			return errors.New("terminal node has outgoing edge: " + e.From)
		}
		k := detKey{e.From, e.Condition}
		if seen[k] {
			return errors.New("non-deterministic edge from " + e.From + " on " + e.Condition)
		}
		seen[k] = true
		adj[e.From] = append(adj[e.From], e.To)
	}
	reachable := map[string]bool{f.EntryNode: true}
	queue := []string{f.EntryNode}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if !reachable[nxt] {
				reachable[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}
	if len(reachable) != len(nodes) {
		return errors.New("flow contains unreachable nodes")
	}
	return nil
}

// TestRound2VerificationFlowsGraphInvariants verifies determinism, reachability,
// terminal exclusivity, and no dangling edges across all 5 workflows in
// docs/protocols/verification-flows.json plus fail-closed negative controls.
func TestRound2VerificationFlowsGraphInvariants(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(protocolDir(t), "verification-flows.json"))
	if err != nil {
		t.Fatalf("read verification-flows.json: %v", err)
	}
	var doc struct {
		Flows []round2Flow `json:"flows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal verification-flows.json: %v", err)
	}

	gotIDs := make([]string, 0, len(doc.Flows))
	for _, f := range doc.Flows {
		gotIDs = append(gotIDs, f.ID)
		t.Run("flow/"+f.ID, func(t *testing.T) {
			if err := checkFlowGraphInvariants(f); err != nil {
				t.Fatalf("flow %s violated invariant: %v", f.ID, err)
			}
		})
	}
	slices.Sort(gotIDs)
	wantIDs := []string{
		"admin_transition_audit",
		"equivocation_detection",
		"external_checkpoint_anchoring",
		"offline_snapshot_verification",
		"selective_disclosure_verification",
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("verification flow IDs = %v, want %v", gotIDs, wantIDs)
	}

	// Negative controls on checkFlowGraphInvariants.
	base := doc.Flows[0]

	badUnreachable := base
	badUnreachable.Nodes = append(slices.Clone(base.Nodes), round2FlowNode{ID: "orphan", Label: "Orphan", Kind: "check"})
	if err := checkFlowGraphInvariants(badUnreachable); err == nil {
		t.Fatalf("expected unreachable node rejection")
	}

	badDangling := base
	badDangling.Edges = slices.Clone(base.Edges)
	badDangling.Edges[0].To = "missing_node"
	if err := checkFlowGraphInvariants(badDangling); err == nil {
		t.Fatalf("expected dangling edge rejection")
	}

	badNonDet := base
	badNonDet.Edges = append(slices.Clone(base.Edges), base.Edges[0])
	if err := checkFlowGraphInvariants(badNonDet); err == nil {
		t.Fatalf("expected non-deterministic edge rejection")
	}

	badTermExit := base
	badTermExit.Edges = append(slices.Clone(base.Edges), round2FlowEdge{
		From: base.TerminalNodes[0], To: base.EntryNode, Condition: "loop", Outcome: "proceed",
	})
	if err := checkFlowGraphInvariants(badTermExit); err == nil {
		t.Fatalf("expected terminal outgoing edge rejection")
	}
}
