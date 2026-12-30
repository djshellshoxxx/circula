package statebridge

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

const (
	// AuthenticatedExportSchemaVersion identifies self-contained offline state
	// export bundles produced by ExportAuthenticatedState.
	AuthenticatedExportSchemaVersion = "circula.authenticated_state.export.v1"

	// DefaultMaxCheckpointLogBytes bounds checkpoint log reads (32 MiB).
	DefaultMaxCheckpointLogBytes int64 = 32 << 20
	// DefaultMaxKeyFileBytes bounds key and trusted-signer config reads (64 KiB).
	DefaultMaxKeyFileBytes int64 = 64 << 10
)

var (
	// ErrCheckpointLogEmpty indicates no verified checkpoints existed for the target network.
	ErrCheckpointLogEmpty = errors.New("statebridge: no checkpoints found for network")
	// ErrCheckpointFormatMismatch indicates a checkpoint entry format did not match the trusted key mode.
	ErrCheckpointFormatMismatch = errors.New("statebridge: checkpoint format does not match trusted key configuration")
	// ErrInvalidExportBundle indicates an invalid or unsupported AuthenticatedStateExport bundle.
	ErrInvalidExportBundle = errors.New("statebridge: invalid authenticated state export")
)

// SignCommitmentSingle builds a validated StateCheckpointPayload from commitment
// and signs it under strict RFC 8032 Ed25519 via signer.
func SignCommitmentSingle(
	commitment *statecommit.StateCommitment,
	signer *statecommit.Ed25519CheckpointSigner,
	backupSeq, createdAtMs int64,
) (statecommit.SignedStateCheckpoint, error) {
	if signer == nil {
		return statecommit.SignedStateCheckpoint{}, fmt.Errorf("%w: nil signer", ErrInvalidOptions)
	}
	payload, err := statecommit.NewStateCheckpointPayload(commitment, backupSeq, createdAtMs)
	if err != nil {
		return statecommit.SignedStateCheckpoint{}, err
	}
	return signer.SignStateCheckpoint(payload)
}

// SignCommitmentQuorum builds a validated StateCheckpointPayload from commitment
// and collects Ed25519 attestations from every supplied signer into a
// QuorumStateCheckpoint.
func SignCommitmentQuorum(
	commitment *statecommit.StateCommitment,
	signers []*statecommit.Ed25519CheckpointSigner,
	backupSeq, createdAtMs int64,
) (statecommit.QuorumStateCheckpoint, error) {
	if len(signers) == 0 {
		return statecommit.QuorumStateCheckpoint{}, fmt.Errorf("%w: at least one signer is required", ErrInvalidOptions)
	}
	payload, err := statecommit.NewStateCheckpointPayload(commitment, backupSeq, createdAtMs)
	if err != nil {
		return statecommit.QuorumStateCheckpoint{}, err
	}
	qc := statecommit.NewQuorumStateCheckpoint(payload)
	seenIDs := make(map[string]struct{}, len(signers))
	for _, s := range signers {
		if s == nil {
			return statecommit.QuorumStateCheckpoint{}, fmt.Errorf("%w: nil signer in quorum list", ErrInvalidOptions)
		}
		if _, dup := seenIDs[s.SignerID()]; dup {
			return statecommit.QuorumStateCheckpoint{}, fmt.Errorf("%w: %q", statecommit.ErrDuplicateSigner, s.SignerID())
		}
		seenIDs[s.SignerID()] = struct{}{}
		signed, err := s.SignStateCheckpoint(payload)
		if err != nil {
			return statecommit.QuorumStateCheckpoint{}, err
		}
		if err := qc.PushSigned(signed); err != nil {
			return statecommit.QuorumStateCheckpoint{}, err
		}
	}
	return qc, nil
}

// TrustedSignerEntry describes one trusted Ed25519 verifying key in JSON.
type TrustedSignerEntry struct {
	SignerID     string `json:"signer_id"`
	PublicKeyHex string `json:"public_key_hex"`
}

type trustedKeysJSON struct {
	SignerID       string               `json:"signer_id,omitempty"`
	PublicKeyHex   string               `json:"public_key_hex,omitempty"`
	Threshold      int                  `json:"threshold,omitempty"`
	Signers        map[string]string    `json:"signers,omitempty"`
	TrustedSigners []TrustedSignerEntry `json:"trusted_signers,omitempty"`
}

// TrustedKeys represents either a single trusted Ed25519 witness key or an
// M-of-N quorum configuration, matching cmd/circula-verify-proto's
// -checkpoint-keys JSON schema.
type TrustedKeys struct {
	IsQuorum      bool
	Threshold     int
	SingleID      string
	SinglePubHex  string
	QuorumSigners map[string]string
}

// NewSingleTrustedKeys builds a TrustedKeys configuration for one Ed25519 witness.
func NewSingleTrustedKeys(signerID, pubHex string) (*TrustedKeys, error) {
	if signerID == "" {
		return nil, statecommit.ErrEmptySignerID
	}
	if !statecommit.IsLowerHex64(pubHex) {
		return nil, fmt.Errorf("%w: public key must be 64 lowercase hex characters", statecommit.ErrInvalidPublicKey)
	}
	if _, err := statecommit.ParseEd25519PublicKeyHex(pubHex); err != nil {
		return nil, err
	}
	return &TrustedKeys{
		IsQuorum:     false,
		Threshold:    1,
		SingleID:     signerID,
		SinglePubHex: pubHex,
	}, nil
}

// NewQuorumTrustedKeys builds a TrustedKeys configuration for an M-of-N witness quorum.
func NewQuorumTrustedKeys(threshold int, signers map[string]string) (*TrustedKeys, error) {
	tk := &TrustedKeys{
		IsQuorum:      true,
		Threshold:     threshold,
		QuorumSigners: make(map[string]string, len(signers)),
	}
	for k, v := range signers {
		tk.QuorumSigners[k] = v
	}
	if _, err := tk.QuorumVerifier(); err != nil {
		return nil, err
	}
	return tk, nil
}

// LoadTrustedKeysFile reads and validates a trusted witness key JSON file
// (rejecting symlinks, non-regular files, and oversized files).
func LoadTrustedKeysFile(path string) (*TrustedKeys, error) {
	raw, err := readBoundedRegularFile(path, DefaultMaxKeyFileBytes)
	if err != nil {
		return nil, err
	}
	return ParseTrustedKeysJSON(raw)
}

// ParseTrustedKeysJSON strictly parses single or M-of-N trusted witness keys JSON.
func ParseTrustedKeysJSON(raw []byte) (*TrustedKeys, error) {
	var cfg trustedKeysJSON
	if err := decodeStrictJSON(raw, &cfg); err != nil {
		return nil, fmt.Errorf("statebridge: decode trusted keys: %w", err)
	}
	hasSingle := cfg.SignerID != "" || cfg.PublicKeyHex != ""
	hasQuorum := cfg.Threshold != 0 || len(cfg.Signers) > 0 || len(cfg.TrustedSigners) > 0
	if hasSingle && hasQuorum {
		return nil, fmt.Errorf("%w: specify either single signer or quorum, not both", ErrInvalidOptions)
	}
	if !hasSingle && !hasQuorum {
		return nil, fmt.Errorf("%w: empty trusted keys configuration", ErrInvalidOptions)
	}
	if hasSingle {
		return NewSingleTrustedKeys(cfg.SignerID, cfg.PublicKeyHex)
	}
	if len(cfg.Signers) > 0 && len(cfg.TrustedSigners) > 0 {
		return nil, fmt.Errorf("%w: specify either signers or trusted_signers, not both", ErrInvalidOptions)
	}
	signers := make(map[string]string)
	if len(cfg.Signers) > 0 {
		for k, v := range cfg.Signers {
			signers[k] = v
		}
	} else {
		for _, entry := range cfg.TrustedSigners {
			if entry.SignerID == "" {
				return nil, statecommit.ErrEmptySignerID
			}
			if _, dup := signers[entry.SignerID]; dup {
				return nil, fmt.Errorf("%w: %q", statecommit.ErrDuplicateTrustedSigner, entry.SignerID)
			}
			signers[entry.SignerID] = entry.PublicKeyHex
		}
	}
	return NewQuorumTrustedKeys(cfg.Threshold, signers)
}

// SingleVerifier returns a strict Ed25519 single-signer verifier.
func (tk *TrustedKeys) SingleVerifier() (*statecommit.Ed25519CheckpointVerifier, error) {
	if tk == nil || tk.IsQuorum {
		return nil, fmt.Errorf("%w: expected single-signer trusted keys", ErrInvalidOptions)
	}
	if !statecommit.IsLowerHex64(tk.SinglePubHex) {
		return nil, fmt.Errorf("%w: public key must be 64 lowercase hex characters", statecommit.ErrInvalidPublicKey)
	}
	pub, err := statecommit.ParseEd25519PublicKeyHex(tk.SinglePubHex)
	if err != nil {
		return nil, err
	}
	return statecommit.NewEd25519CheckpointVerifierWithID(pub, tk.SingleID)
}

// QuorumVerifier returns a strict fail-closed M-of-N Ed25519 quorum verifier.
func (tk *TrustedKeys) QuorumVerifier() (*statecommit.Ed25519QuorumVerifier, error) {
	if tk == nil || !tk.IsQuorum {
		return nil, fmt.Errorf("%w: expected quorum trusted keys", ErrInvalidOptions)
	}
	ids := make([]string, 0, len(tk.QuorumSigners))
	for id := range tk.QuorumSigners {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	qSigners := make([]statecommit.QuorumSigner, 0, len(ids))
	for _, id := range ids {
		pubHex := tk.QuorumSigners[id]
		if !statecommit.IsLowerHex64(pubHex) {
			return nil, fmt.Errorf("%w: signer %q public key must be 64 lowercase hex characters", statecommit.ErrInvalidPublicKey, id)
		}
		pub, err := statecommit.ParseEd25519PublicKeyHex(pubHex)
		if err != nil {
			return nil, fmt.Errorf("signer %q: %w", id, err)
		}
		qSigners = append(qSigners, statecommit.QuorumSigner{
			SignerID:  id,
			PublicKey: pub,
		})
	}
	return statecommit.NewEd25519QuorumVerifier(qSigners, tk.Threshold)
}

// LoadEd25519SignerFile reads a 32-byte RFC 8032 Ed25519 seed from a hardened
// regular non-symlink file (either 64 lowercase hex characters or JSON
// {"signer_id": "...", "seed_hex": "..."}), scrubs the input buffer before
// returning, and binds the signer to signerID.
func LoadEd25519SignerFile(path, signerID string) (*statecommit.Ed25519CheckpointSigner, error) {
	raw, err := readBoundedRegularFile(path, DefaultMaxKeyFileBytes)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%w: key file is empty", ErrInvalidOptions)
	}
	seedHex := string(trimmed)
	resolvedID := signerID
	if trimmed[0] == '{' {
		var doc struct {
			SignerID string `json:"signer_id"`
			SeedHex  string `json:"seed_hex"`
		}
		if err := decodeStrictJSON(trimmed, &doc); err != nil {
			return nil, fmt.Errorf("statebridge: decode signer key JSON: %w", err)
		}
		seedHex = doc.SeedHex
		if resolvedID == "" {
			resolvedID = doc.SignerID
		}
	}
	seedBytes, err := statecommit.DecodeStrictLowerHex(seedHex, ed25519.SeedSize)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid 32-byte lowercase hex ed25519 seed: %v", ErrInvalidOptions, err)
	}
	var seed [ed25519.SeedSize]byte
	copy(seed[:], seedBytes)
	clear(seedBytes)
	defer clear(seed[:])
	if resolvedID == "" {
		return statecommit.NewEd25519CheckpointSignerFromSeed(seed), nil
	}
	return statecommit.NewEd25519CheckpointSignerFromSeedWithID(seed, resolvedID)
}

// CheckpointLogEntry is one line in the hardened append-only JSONL external
// checkpoint store.
type CheckpointLogEntry struct {
	Format string                             `json:"format"` // "single" or "quorum"
	Single *statecommit.SignedStateCheckpoint `json:"single,omitempty"`
	Quorum *statecommit.QuorumStateCheckpoint `json:"quorum,omitempty"`
}

func (e CheckpointLogEntry) payload() (statecommit.StateCheckpointPayload, error) {
	switch e.Format {
	case "single":
		if e.Single == nil || e.Quorum != nil {
			return statecommit.StateCheckpointPayload{}, ErrCheckpointFormatMismatch
		}
		return e.Single.Payload, nil
	case "quorum":
		if e.Quorum == nil || e.Single != nil {
			return statecommit.StateCheckpointPayload{}, ErrCheckpointFormatMismatch
		}
		return e.Quorum.Payload, nil
	default:
		return statecommit.StateCheckpointPayload{}, fmt.Errorf("%w: unknown format %q", ErrCheckpointFormatMismatch, e.Format)
	}
}

// FileCheckpointLog is a hardened, append-only JSONL external checkpoint log.
// It rejects symlinks and non-regular files, enforces bounded reads, and writes
// updates atomically with fsync.
type FileCheckpointLog struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
}

// OpenFileCheckpointLog returns a FileCheckpointLog bound to path with
// DefaultMaxCheckpointLogBytes as the read size ceiling.
func OpenFileCheckpointLog(path string) (*FileCheckpointLog, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: checkpoint log path is required", ErrInvalidOptions)
	}
	return &FileCheckpointLog{
		path:     path,
		maxBytes: DefaultMaxCheckpointLogBytes,
	}, nil
}

// SetMaxBytes overrides the maximum accepted file size for ReadAll and Append.
func (l *FileCheckpointLog) SetMaxBytes(n int64) error {
	if n <= 0 {
		return fmt.Errorf("%w: maxBytes must be positive", ErrInvalidOptions)
	}
	l.mu.Lock()
	l.maxBytes = n
	l.mu.Unlock()
	return nil
}

// ReadAll reads and strictly decodes every entry from the JSONL checkpoint log.
// It rejects symlinks, non-regular files, oversized files, and malformed lines.
func (l *FileCheckpointLog) ReadAll() ([]CheckpointLogEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.readAllLocked()
}

func (l *FileCheckpointLog) readAllLocked() ([]CheckpointLogEntry, error) {
	raw, err := readBoundedRegularFile(l.path, l.maxBytes)
	if err != nil {
		return nil, err
	}
	return parseCheckpointLogBytes(raw)
}

func parseCheckpointLogBytes(raw []byte) ([]CheckpointLogEntry, error) {
	lines := bytes.Split(raw, []byte("\n"))
	var out []CheckpointLogEntry
	for i, line := range lines {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			continue
		}
		var entry CheckpointLogEntry
		if err := decodeStrictJSON(trimmed, &entry); err != nil {
			return nil, fmt.Errorf("statebridge: checkpoint log line %d: %w", i+1, err)
		}
		if _, err := entry.payload(); err != nil {
			return nil, fmt.Errorf("statebridge: checkpoint log line %d: %w", i+1, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

// AppendSingle validates and appends a SignedStateCheckpoint atomically with
// fsync. It rejects format regressions, sequence rollbacks, and equivocation
// against prior entries for the same (instance_id, network_id).
func (l *FileCheckpointLog) AppendSingle(cp statecommit.SignedStateCheckpoint) error {
	return l.appendEntry(CheckpointLogEntry{Format: "single", Single: &cp})
}

// AppendQuorum validates and appends a QuorumStateCheckpoint atomically with
// fsync. It rejects sequence rollbacks and equivocation against prior entries
// for the same (instance_id, network_id).
func (l *FileCheckpointLog) AppendQuorum(cp statecommit.QuorumStateCheckpoint) error {
	return l.appendEntry(CheckpointLogEntry{Format: "quorum", Quorum: &cp})
}

func (l *FileCheckpointLog) appendEntry(entry CheckpointLogEntry) error {
	payload, err := entry.payload()
	if err != nil {
		return err
	}
	if err := statecommit.ValidateStateCheckpointInvariants(payload); err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	var existing []byte
	var existingEntries []CheckpointLogEntry
	if linfo, statErr := os.Lstat(l.path); statErr == nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("statebridge: checkpoint log %s must not be a symlink", filepath.Base(l.path))
		}
		if !linfo.Mode().IsRegular() {
			return fmt.Errorf("statebridge: checkpoint log %s is not a regular file", filepath.Base(l.path))
		}
		raw, err := readBoundedRegularFile(l.path, l.maxBytes)
		if err != nil {
			return err
		}
		existing = raw
		existingEntries, err = parseCheckpointLogBytes(raw)
		if err != nil {
			return err
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}

	// Refuse rollback or equivocation relative to the newest entry for this scope.
	for i := len(existingEntries) - 1; i >= 0; i-- {
		prev, err := existingEntries[i].payload()
		if err != nil {
			return err
		}
		if prev.Context.InstanceID != payload.Context.InstanceID || prev.Context.NetworkID != payload.Context.NetworkID {
			continue
		}
		if err := checkStateProgressionPayloads(prev, payload); err != nil {
			return err
		}
		break
	}

	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	buf.Grow(len(existing) + len(line) + 2)
	buf.Write(existing)
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		buf.WriteByte('\n')
	}
	buf.Write(line)
	buf.WriteByte('\n')
	if int64(buf.Len()) > l.maxBytes {
		return fmt.Errorf("statebridge: checkpoint log exceeds maxBytes (%d)", l.maxBytes)
	}
	return writeAtomicPrivateFile(l.path, buf.Bytes())
}

// CheckpointReconcileReport summarizes reconciling live SQLite state against an
// external checkpoint log and trusted Ed25519 keys.
type CheckpointReconcileReport struct {
	Network            NetworkInfo                         `json:"network"`
	Context            statecommit.DomainContext           `json:"context"`
	CheckpointsChecked int                                 `json:"checkpoints_checked"`
	SkippedOtherNets   int                                 `json:"skipped_other_networks"`
	LatestCheckpoint   *statecommit.StateCheckpointPayload `json:"latest_checkpoint,omitempty"`
	LiveCommitment     *statecommit.StateCommitment        `json:"live_commitment,omitempty"`
	EntriesConsistent  bool                                `json:"entries_consistency_ok"`
	AuditConsistent    bool                                `json:"audit_consistency_ok"`
	Reservations       []AccountReservationSummary         `json:"reservations"`
	Anomalies          []Anomaly                           `json:"anomalies,omitempty"`
	VerificationResult *verifyevidence.VerificationResult  `json:"verification_result"`
	GuaranteeBoundary  GuaranteeBoundaries                 `json:"guarantee_boundaries"`
}

// ReconcileDBAgainstCheckpoints reconciles live SQLite state against an
// external checkpoint log and trusted Ed25519 witness keys (single or M-of-N
// quorum), detecting unauthorized post-checkpoint SQLite edits, rollback or
// truncation, equivocation across checkpoint history, and transition chain or
// RFC 6962 consistency proof violations.
func ReconcileDBAgainstCheckpoints(
	ctx context.Context,
	db *sql.DB,
	networkRef string,
	opts ExtractOptions,
	logEntries []CheckpointLogEntry,
	keys *TrustedKeys,
) (*CheckpointReconcileReport, error) {
	if keys == nil {
		return nil, fmt.Errorf("%w: trusted keys are required", ErrInvalidOptions)
	}
	state, err := ExtractNetworkSnapshot(ctx, db, networkRef, opts)
	if err != nil {
		return nil, err
	}
	base, err := ReconcileExtractedState(state)
	if err != nil {
		return nil, err
	}
	res := base.VerificationResult
	anomalies := slices.Clone(base.Anomalies)
	scope := state.Network.ID

	appendResultCheck(res, "statebridge.external_checkpoint_reconcile")
	appendResultRisk(res, OperatorOnlyWarning)

	// Prepare strict verifier(s) before inspecting any checkpoint bytes.
	var singleVerifier *statecommit.Ed25519CheckpointVerifier
	var quorumVerifier *statecommit.Ed25519QuorumVerifier
	if keys.IsQuorum {
		quorumVerifier, err = keys.QuorumVerifier()
		if err != nil {
			return nil, err
		}
		if keys.Threshold >= 2 {
			appendResultAssumption(res, fmt.Sprintf("quorum state checkpoints verified via strict RFC 8032 Ed25519 (%d-of-%d); assumes fewer than %d witnesses collude with the operator", keys.Threshold, len(keys.QuorumSigners), keys.Threshold))
		} else {
			appendResultAssumption(res, "threshold-1 quorum checkpoint verified via strict RFC 8032 Ed25519; assumes the single witness key is independent of the operator")
			appendResultRisk(res, "threshold-1 checkpointing trusts a single witness key; configure threshold >= 2 for M-of-N quorum resistance")
		}
	} else {
		singleVerifier, err = keys.SingleVerifier()
		if err != nil {
			return nil, err
		}
		appendResultAssumption(res, "single-witness state checkpoints verified via strict RFC 8032 Ed25519; assumes the witness key is independent of the operator")
		appendResultRisk(res, "single-witness checkpointing trusts that the witness key was not compromised alongside the operator; use an M-of-N quorum for stronger trust minimization")
	}

	recordErr := func(code verifyevidence.FailureCode, entityType, entityID, invariant, msg string) {
		anomalies = append(anomalies, Anomaly{
			Code:       string(code),
			Severity:   "critical",
			EntityType: entityType,
			EntityID:   entityID,
			Invariant:  invariant,
			Message:    msg,
		})
		appendFailure(res, code, "checkpoint", "critical", scope, entityType, entityID, invariant, msg)
	}

	// Authenticate matching checkpoints FIRST and verify domain bindings.
	type verifiedCP struct {
		payload statecommit.StateCheckpointPayload
		single  *statecommit.SignedStateCheckpoint
		quorum  *statecommit.QuorumStateCheckpoint
	}
	var matching []verifiedCP
	skippedOther := 0
	for i, entry := range logEntries {
		p, pErr := entry.payload()
		if pErr != nil {
			recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.3", pErr.Error())
			continue
		}
		if p.Context.NetworkID != state.Network.ID {
			skippedOther++
			continue
		}
		// Reject protocol_version / instance_id mismatch for this network immediately.
		if p.Context.ProtocolVersion != state.Context.ProtocolVersion {
			recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6",
				fmt.Sprintf("checkpoint protocol_version %q != live %q", p.Context.ProtocolVersion, state.Context.ProtocolVersion))
			continue
		}
		if p.Context.InstanceID != state.Context.InstanceID {
			recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6",
				fmt.Sprintf("checkpoint instance_id %q != live %q (cross-instance replay)", p.Context.InstanceID, state.Context.InstanceID))
			continue
		}

		if keys.IsQuorum {
			if entry.Format != "quorum" || entry.Quorum == nil {
				recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.3",
					fmt.Sprintf("%s: expected quorum checkpoint entry", ErrCheckpointFormatMismatch))
				continue
			}
			sigBad := false
			for _, att := range entry.Quorum.Attestations {
				if _, derr := statecommit.DecodeStrictLowerHex(att.SignatureHex, ed25519.SignatureSize); derr != nil {
					recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d:%s", i, att.SignerID), "CPS-013§6.3",
						"attestation signature_hex is not canonical 128 lowercase hex")
					sigBad = true
				}
			}
			if sigBad {
				continue
			}
			if _, verr := quorumVerifier.VerifyStateCheckpoint(*entry.Quorum); verr != nil {
				recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.3", verr.Error())
				continue
			}
			if ierr := statecommit.ValidateStateCheckpointInvariants(p); ierr != nil {
				recordErr(verifyevidence.ErrStateCommitmentInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.4", ierr.Error())
				continue
			}
			cpCopy := *entry.Quorum
			matching = append(matching, verifiedCP{payload: p, quorum: &cpCopy})
		} else {
			if entry.Format != "single" || entry.Single == nil {
				recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.3",
					fmt.Sprintf("%s: expected single checkpoint entry", ErrCheckpointFormatMismatch))
				continue
			}
			if _, derr := statecommit.DecodeStrictLowerHex(entry.Single.SignatureHex, ed25519.SignatureSize); derr != nil {
				recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.3",
					"signature_hex is not canonical 128 lowercase hex")
				continue
			}
			if verr := singleVerifier.VerifyStateCheckpoint(*entry.Single); verr != nil {
				recordErr(verifyevidence.ErrCheckpointSignatureInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.3", verr.Error())
				continue
			}
			if ierr := statecommit.ValidateStateCheckpointInvariants(p); ierr != nil {
				recordErr(verifyevidence.ErrStateCommitmentInvalid, "checkpoint", fmt.Sprintf("entry#%d", i), "CPS-013§6.4", ierr.Error())
				continue
			}
			cpCopy := *entry.Single
			matching = append(matching, verifiedCP{payload: p, single: &cpCopy})
		}
	}

	if len(matching) == 0 {
		recordErr(verifyevidence.ErrInputInvalid, "checkpoint_log", scope, "CPS-013§6",
			fmt.Sprintf("%s: %s", ErrCheckpointLogEmpty, scope))
	}

	// Verify consecutive monotonic progression and global non-equivocation across ALL checkpoints.
	if len(matching) > 1 {
		appendResultCheck(res, "statebridge.checkpoint_progression_and_equivocation")
		for i := 1; i < len(matching); i++ {
			var perr error
			if keys.IsQuorum {
				perr = statecommit.VerifyQuorumStateCheckpointProgression(*matching[i-1].quorum, *matching[i].quorum, quorumVerifier)
			} else {
				perr = statecommit.VerifyStateCheckpointProgression(*matching[i-1].single, *matching[i].single, singleVerifier)
			}
			if perr != nil {
				recordErr(classifyCheckpointError(perr), "checkpoint", fmt.Sprintf("progression#%d->%d", i-1, i), "CPS-013§6.4", perr.Error())
			}
		}
	}

	seenByLedger := make(map[int64]statecommit.StateCheckpointPayload, len(matching))
	seenByAudit := make(map[int64]statecommit.StateCheckpointPayload, len(matching))
	for _, m := range matching {
		p := m.payload
		if prev, exists := seenByLedger[p.LedgerSeq]; exists {
			if p.EntryCount != prev.EntryCount || !statecommit.EqualHexDigestConstantTime(p.EntriesRoot, prev.EntriesRoot) {
				recordErr(verifyevidence.ErrEquivocationDetected, "checkpoint", fmt.Sprintf("ledger_seq:%d", p.LedgerSeq), "CPS-013§6.4",
					fmt.Sprintf("equivocation: conflicting checkpoints at ledger_seq=%d (entries_root or entry_count diverged)", p.LedgerSeq))
			}
			if p.AuditSeq == prev.AuditSeq && (p.AccountCount != prev.AccountCount ||
				!statecommit.EqualHexDigestConstantTime(p.AccountsRoot, prev.AccountsRoot) ||
				!statecommit.EqualHexDigestConstantTime(p.CommitmentHash, prev.CommitmentHash)) {
				recordErr(verifyevidence.ErrEquivocationDetected, "checkpoint", fmt.Sprintf("ledger_seq:%d,audit_seq:%d", p.LedgerSeq, p.AuditSeq), "CPS-013§6.4",
					fmt.Sprintf("equivocation: conflicting commitment_hash at (ledger_seq=%d, audit_seq=%d)", p.LedgerSeq, p.AuditSeq))
			}
		} else {
			seenByLedger[p.LedgerSeq] = p
		}
		if prev, exists := seenByAudit[p.AuditSeq]; exists {
			if !statecommit.EqualHexDigestConstantTime(p.AuditHash, prev.AuditHash) ||
				!statecommit.EqualHexDigestConstantTime(p.AuditRoot, prev.AuditRoot) {
				recordErr(verifyevidence.ErrEquivocationDetected, "checkpoint", fmt.Sprintf("audit_seq:%d", p.AuditSeq), "CPS-013§6.4",
					fmt.Sprintf("equivocation: conflicting audit_hash or audit_root at audit_seq=%d", p.AuditSeq))
			}
		} else {
			seenByAudit[p.AuditSeq] = p
		}
	}

	var latestPayload *statecommit.StateCheckpointPayload
	entriesConsistent := false
	auditConsistent := false

	// Compare live SQLite state against the highest verified checkpoint anchor.
	if len(matching) > 0 {
		// Pick the last entry as anchor (or highest ledger_seq/audit_seq if out-of-order,
		// noting progression check already failed on regression).
		last := matching[len(matching)-1].payload
		for _, m := range matching {
			if m.payload.LedgerSeq > last.LedgerSeq || (m.payload.LedgerSeq == last.LedgerSeq && m.payload.AuditSeq > last.AuditSeq) {
				last = m.payload
			}
		}
		lastCopy := last
		latestPayload = &lastCopy

		appendResultCheck(res, "statebridge.live_vs_checkpoint_consistency")
		live := base.Commitment
		if live != nil {
			// Rollback / truncation detection.
			if live.LedgerSeq < last.LedgerSeq {
				recordErr(verifyevidence.ErrRollbackDetected, "network", scope, "CPS-013§6.4",
					fmt.Sprintf("rollback/truncation detected: live ledger_seq=%d < checkpoint ledger_seq=%d", live.LedgerSeq, last.LedgerSeq))
			}
			if live.AuditSeq < last.AuditSeq {
				recordErr(verifyevidence.ErrRollbackDetected, "network", scope, "CPS-013§6.4",
					fmt.Sprintf("rollback/truncation detected: live audit_seq=%d < checkpoint audit_seq=%d", live.AuditSeq, last.AuditSeq))
			}
			if live.EntryCount < last.EntryCount {
				recordErr(verifyevidence.ErrRollbackDetected, "network", scope, "CPS-013§6.4",
					fmt.Sprintf("rollback/truncation detected: live entry_count=%d < checkpoint entry_count=%d", live.EntryCount, last.EntryCount))
			}

			// Exact same-sequence comparison detects unauthorized post-checkpoint SQLite edits.
			if live.LedgerSeq == last.LedgerSeq {
				if live.EntryCount != last.EntryCount || !statecommit.EqualHexDigestConstantTime(live.EntriesRoot, last.EntriesRoot) {
					recordErr(verifyevidence.ErrEquivocationDetected, "state_commitment", scope, "CPS-013§6.4",
						fmt.Sprintf("unauthorized post-checkpoint modification at ledger_seq=%d: entries_root or entry_count mismatch", last.LedgerSeq))
				}
			}
			if live.LedgerSeq == last.LedgerSeq && live.AuditSeq == last.AuditSeq {
				if !statecommit.EqualHexDigestConstantTime(live.CommitmentHash, last.CommitmentHash) ||
					!statecommit.EqualHexDigestConstantTime(live.AccountsRoot, last.AccountsRoot) ||
					!statecommit.EqualHexDigestConstantTime(live.AuditRoot, last.AuditRoot) ||
					!statecommit.EqualHexDigestConstantTime(live.AuditHash, last.AuditHash) {
					recordErr(verifyevidence.ErrEquivocationDetected, "state_commitment", scope, "CPS-013§6.4",
						fmt.Sprintf("unauthorized post-checkpoint SQLite modification at (ledger_seq=%d, audit_seq=%d): commitment_hash mismatch", last.LedgerSeq, last.AuditSeq))
				}
			}

			// RFC 6962 append-only consistency proof on entries tree.
			if live.EntryCount >= last.EntryCount {
				oldRoot, rErr := hex32(last.EntriesRoot)
				newRoot, nErr := hex32(live.EntriesRoot)
				if rErr != nil || nErr != nil {
					recordErr(verifyevidence.ErrStateCommitmentInvalid, "merkle_entries", scope, "RFC6962",
						"invalid 64-hex entries_root")
				} else {
					proof, cErr := ComputeEntriesConsistencyProof(state.CommitInput, int(last.EntryCount))
					if cErr != nil {
						recordErr(verifyevidence.ErrStateCommitmentInvalid, "merkle_entries", scope, "RFC6962", cErr.Error())
					} else if vErr := statecommit.VerifyConsistencyProofAgainst(proof, int(last.EntryCount), int(live.EntryCount), oldRoot, newRoot); vErr != nil {
						recordErr(verifyevidence.ErrEquivocationDetected, "merkle_entries", scope, "RFC6962",
							fmt.Sprintf("entries prefix modified/deleted/reordered since checkpoint ledger_seq=%d: %v", last.LedgerSeq, vErr))
					} else {
						entriesConsistent = true
					}
				}
			}

			// Audit anchor point equality + RFC 6962 consistency proof on audit tree.
			if live.AuditSeq >= last.AuditSeq {
				if last.AuditSeq > 0 {
					idx := int(last.AuditSeq - 1)
					if idx < len(state.CommitInput.Audit) {
						if !statecommit.EqualHexDigestConstantTime(state.CommitInput.Audit[idx].Hash, last.AuditHash) {
							recordErr(verifyevidence.ErrEquivocationDetected, "audit_event", fmt.Sprintf("%s:%d", scope, last.AuditSeq), "CPS-013§6.4",
								fmt.Sprintf("audit_hash at seq=%d diverged from external checkpoint", last.AuditSeq))
						}
					}
				}
				oldRoot, rErr := hex32(last.AuditRoot)
				newRoot, nErr := hex32(live.AuditRoot)
				if rErr != nil || nErr != nil {
					recordErr(verifyevidence.ErrStateCommitmentInvalid, "merkle_audit", scope, "RFC6962",
						"invalid 64-hex audit_root")
				} else {
					proof, cErr := ComputeAuditConsistencyProof(state.CommitInput, int(last.AuditSeq))
					if cErr != nil {
						recordErr(verifyevidence.ErrStateCommitmentInvalid, "merkle_audit", scope, "RFC6962", cErr.Error())
					} else if vErr := statecommit.VerifyConsistencyProofAgainst(proof, int(last.AuditSeq), int(live.AuditSeq), oldRoot, newRoot); vErr != nil {
						recordErr(verifyevidence.ErrEquivocationDetected, "merkle_audit", scope, "RFC6962",
							fmt.Sprintf("audit prefix modified/deleted/reordered since checkpoint audit_seq=%d: %v", last.AuditSeq, vErr))
					} else {
						auditConsistent = true
					}
				}
			}
		}
	}

	// Determine final guarantee level strictly fail-closed.
	level := verifyevidence.GuaranteeFailed
	if res.OK && len(res.Failures) == 0 {
		if keys.IsQuorum && keys.Threshold >= 2 {
			level = verifyevidence.GuaranteeQuorumAttested
		} else {
			level = verifyevidence.GuaranteeExternallyCheckpointed
		}
	}
	res.GuaranteeLevel = level
	res.Stats["checkpoints_checked"] = int64(len(matching))

	return &CheckpointReconcileReport{
		Network:            state.Network,
		Context:            state.Context,
		CheckpointsChecked: len(matching),
		SkippedOtherNets:   skippedOther,
		LatestCheckpoint:   latestPayload,
		LiveCommitment:     base.Commitment,
		EntriesConsistent:  entriesConsistent,
		AuditConsistent:    auditConsistent,
		Reservations:       base.Reservations,
		Anomalies:          anomalies,
		VerificationResult: res,
		GuaranteeBoundary:  DefaultGuaranteeBoundaries(level),
	}, nil
}

// AuthenticatedStateExport is a self-contained offline verification bundle
// combining LedgerSnapshot, StateCommitment, deterministic transition chain,
// optional signed/quorum checkpoint, reservation summary, and verification result.
type AuthenticatedStateExport struct {
	SchemaVersion      string                             `json:"schema_version"`
	ExportedAtMs       int64                              `json:"exported_at_ms"`
	InstanceID         string                             `json:"instance_id"`
	ProtocolVersion    string                             `json:"protocol_version"`
	NetworkSlug        string                             `json:"network_slug"`
	Snapshot           verifyevidence.LedgerSnapshot      `json:"snapshot"`
	Commitment         statecommit.StateCommitment        `json:"commitment"`
	GenesisCommitment  string                             `json:"genesis_commitment"`
	Transitions        []statecommit.LedgerTransition     `json:"transitions,omitempty"`
	SingleCheckpoint   *statecommit.SignedStateCheckpoint `json:"single_checkpoint,omitempty"`
	QuorumCheckpoint   *statecommit.QuorumStateCheckpoint `json:"quorum_checkpoint,omitempty"`
	Reservations       []AccountReservationSummary        `json:"reservations"`
	Anomalies          []Anomaly                          `json:"anomalies,omitempty"`
	VerificationResult *verifyevidence.VerificationResult `json:"verification_result"`
	GuaranteeBoundary  GuaranteeBoundaries                `json:"guarantee_boundaries"`
}

// ExportOptions configures ExportAuthenticatedState.
type ExportOptions struct {
	ExtractOptions
	BackupSeq     int64
	Signer        *statecommit.Ed25519CheckpointSigner
	QuorumSigners []*statecommit.Ed25519CheckpointSigner
}

// ExportAuthenticatedState extracts a network read-only from SQLite, verifies
// all invariants, builds its canonical StateCommitment and transition chain,
// optionally signs a single or quorum checkpoint, and returns a self-contained
// AuthenticatedStateExport verifiable completely offline with zero DB access.
func ExportAuthenticatedState(ctx context.Context, db *sql.DB, networkRef string, opts ExportOptions) (*AuthenticatedStateExport, error) {
	if opts.Signer != nil && len(opts.QuorumSigners) > 0 {
		return nil, fmt.Errorf("%w: specify either Signer or QuorumSigners, not both", ErrInvalidOptions)
	}
	norm := opts.ExtractOptions.normalized()
	state, err := ExtractNetworkSnapshot(ctx, db, networkRef, norm)
	if err != nil {
		return nil, err
	}
	rep, err := ReconcileExtractedState(state)
	if err != nil {
		return nil, err
	}
	if rep.Commitment == nil {
		return nil, fmt.Errorf("statebridge: cannot export authenticated state without valid commitment (%d anomaly/ies)", len(rep.Anomalies))
	}

	exp := &AuthenticatedStateExport{
		SchemaVersion:      AuthenticatedExportSchemaVersion,
		ExportedAtMs:       norm.AsOf.UnixMilli(),
		InstanceID:         state.Context.InstanceID,
		ProtocolVersion:    state.Context.ProtocolVersion,
		NetworkSlug:        state.Network.Slug,
		Snapshot:           state.Snapshot,
		Commitment:         *rep.Commitment,
		GenesisCommitment:  rep.GenesisCommitment,
		Transitions:        rep.Transitions,
		Reservations:       rep.Reservations,
		Anomalies:          rep.Anomalies,
		VerificationResult: rep.VerificationResult,
		GuaranteeBoundary:  rep.GuaranteeBoundary,
	}

	if opts.Signer != nil {
		sc, err := SignCommitmentSingle(rep.Commitment, opts.Signer, opts.BackupSeq, norm.AsOf.UnixMilli())
		if err != nil {
			return nil, err
		}
		exp.SingleCheckpoint = &sc
		appendResultAssumption(exp.VerificationResult, "bundle carries a single Ed25519 state checkpoint; offline verification requires pinning the trusted witness public key out-of-band")
		if exp.VerificationResult.OK {
			exp.VerificationResult.GuaranteeLevel = verifyevidence.GuaranteeExternallyCheckpointed
		}
		exp.GuaranteeBoundary = DefaultGuaranteeBoundaries(exp.VerificationResult.GuaranteeLevel)
	} else if len(opts.QuorumSigners) > 0 {
		qc, err := SignCommitmentQuorum(rep.Commitment, opts.QuorumSigners, opts.BackupSeq, norm.AsOf.UnixMilli())
		if err != nil {
			return nil, err
		}
		exp.QuorumCheckpoint = &qc
		appendResultAssumption(exp.VerificationResult, fmt.Sprintf("bundle carries %d Ed25519 quorum attestations; offline verification requires pinning the M-of-N trusted witness set out-of-band", len(qc.Attestations)))
		if exp.VerificationResult.OK && len(qc.Attestations) >= 2 {
			exp.VerificationResult.GuaranteeLevel = verifyevidence.GuaranteeQuorumAttested
		} else if exp.VerificationResult.OK {
			exp.VerificationResult.GuaranteeLevel = verifyevidence.GuaranteeExternallyCheckpointed
		}
		exp.GuaranteeBoundary = DefaultGuaranteeBoundaries(exp.VerificationResult.GuaranteeLevel)
	}

	return exp, nil
}

// VerifyAuthenticatedStateExport verifies an AuthenticatedStateExport bundle
// completely offline with ZERO database access. Embedded VerificationResult
// fields are never trusted; every invariant, commitment, transition chain,
// reservation balance, and optional checkpoint signature is recomputed from scratch.
func VerifyAuthenticatedStateExport(bundle *AuthenticatedStateExport, keys *TrustedKeys) (*verifyevidence.VerificationResult, error) {
	if bundle == nil {
		return nil, fmt.Errorf("%w: nil export bundle", ErrInvalidExportBundle)
	}
	res := verifyevidence.VerifySnapshot(bundle.Snapshot)
	appendResultCheck(res, "statebridge.offline_export_schema")
	appendResultRisk(res, OperatorOnlyWarning)
	appendResultAssumption(res, "offline verification ignores any embedded verification_result and recomputes all ledger invariants, state commitments, and transition proofs from scratch with zero database access")

	scope := bundle.Snapshot.NetworkID
	if scope == "" {
		scope = "unknown"
	}
	if bundle.SchemaVersion != AuthenticatedExportSchemaVersion {
		appendFailure(res, verifyevidence.ErrSchemaUnsupported, "export", "critical", scope, "export_bundle", "", "CPS-017",
			fmt.Sprintf("unsupported export schema_version %q", bundle.SchemaVersion))
	}
	if bundle.SingleCheckpoint != nil && bundle.QuorumCheckpoint != nil {
		appendFailure(res, verifyevidence.ErrInputInvalid, "export", "critical", scope, "export_bundle", "", "CPS-013§6",
			"export bundle must not contain both single_checkpoint and quorum_checkpoint")
	}

	// Reconstruct statecommit.LedgerSnapshotInput strictly from bundle.Snapshot.
	commitIn := snapshotToCommitInput(bundle.Snapshot, bundle.ProtocolVersion, bundle.InstanceID)

	appendResultCheck(res, "statebridge.offline_state_commitment")
	if err := statecommit.VerifyStateCommitment(commitIn, &bundle.Commitment); err != nil {
		appendFailure(res, verifyevidence.FailureCode(classifyStateCommitFailure(err)),
			"state_commitment", "critical", scope, "state_commitment", bundle.Snapshot.NetworkID, "CPS-013§6", err.Error())
	}

	// Re-verify genesis commitment and deterministic transition chain.
	appendResultCheck(res, "statebridge.offline_transition_chain")
	if genesis, gErr := ComputeGenesisCommitment(commitIn.Context, commitIn.Accounts); gErr != nil {
		appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
			"state_commitment", "critical", scope, "genesis_commitment", scope, "CPS-013§6", gErr.Error())
	} else if !statecommit.EqualHexDigestConstantTime(bundle.GenesisCommitment, genesis.CommitmentHash) {
		appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
			"state_commitment", "critical", scope, "genesis_commitment", scope, "CPS-013§6",
			"exported genesis_commitment does not match zero-balance snapshot accounts")
	} else if int64(len(bundle.Transitions)) != bundle.Commitment.LedgerSeq {
		appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
			"state_commitment", "critical", scope, "transition_chain", scope, "CPS-013§6",
			fmt.Sprintf("exported transition count %d does not match ledger_seq %d", len(bundle.Transitions), bundle.Commitment.LedgerSeq))
	} else if err := statecommit.VerifyTransitionChain(bundle.GenesisCommitment, commitIn.Context, bundle.Transitions); err != nil {
		appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
			"state_commitment", "critical", scope, "transition_chain", scope, "CPS-013§6", err.Error())
	} else if len(bundle.Transitions) > 0 && !statecommit.EqualHexDigestConstantTime(bundle.Transitions[len(bundle.Transitions)-1].NextCommitmentHash, bundle.Commitment.CommitmentHash) {
		appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
			"state_commitment", "critical", scope, "transition_chain", scope, "CPS-013§6",
			"final transition next_commitment_hash does not match exported commitment_hash")
	}

	// Re-check reservation balances against exact entry reconstruction from snapshot.
	appendResultCheck(res, "statebridge.offline_reservation_reconciliation")
	if err := verifyExportedReservations(bundle.Snapshot, bundle.Reservations); err != nil {
		appendFailure(res, verifyevidence.ErrBalanceMismatch,
			"ledger", "critical", scope, "reservations", scope, "LED-3", err.Error())
	}
	appendResultAssumption(res, "reserved_outgoing and pending_incoming figures rely on the exported created_by/expires_at view as of as_of_unix_ms because VerifySnapshot's portable TransactionSnapshot schema omits those fields")

	// Re-check interrupted/orphan transaction anomalies using Snapshot data alone.
	snapState := &ExtractedNetworkState{
		Network:  NetworkInfo{ID: bundle.Snapshot.NetworkID, Status: "active", LedgerSeq: bundle.Snapshot.NetworkLedgerSeq},
		Snapshot: bundle.Snapshot,
	}
	appendAnomalyFailures(res, scope, detectInterruptedOrOrphanAnomalies(snapState))

	// Checkpoint signature verification (fail-closed if keys supplied).
	achieved := verifyevidence.GuaranteeSelfConsistentOnly
	switch {
	case keys != nil:
		appendResultCheck(res, "statebridge.offline_checkpoint_signature")
		if keys.IsQuorum {
			if bundle.QuorumCheckpoint == nil {
				appendFailure(res, verifyevidence.ErrCheckpointSignatureInvalid,
					"checkpoint", "critical", scope, "quorum_checkpoint", scope, "CPS-013§6.3",
					"trusted quorum keys supplied but export contains no quorum_checkpoint")
			} else {
				qv, err := keys.QuorumVerifier()
				if err != nil {
					return nil, err
				}
				qRes := verifyevidence.VerifyQuorumStateCheckpoints(
					[]statecommit.QuorumStateCheckpoint{*bundle.QuorumCheckpoint},
					qv, keys.Threshold, &commitIn,
				)
				mergeVerificationResult(res, qRes)
				if qRes.OK {
					achieved = qRes.GuaranteeLevel
				}
			}
		} else {
			if bundle.SingleCheckpoint == nil {
				appendFailure(res, verifyevidence.ErrCheckpointSignatureInvalid,
					"checkpoint", "critical", scope, "single_checkpoint", scope, "CPS-013§6.3",
					"trusted single witness key supplied but export contains no single_checkpoint")
			} else {
				sv, err := keys.SingleVerifier()
				if err != nil {
					return nil, err
				}
				sRes := verifyevidence.VerifySignedStateCheckpoints(
					[]statecommit.SignedStateCheckpoint{*bundle.SingleCheckpoint},
					sv, &commitIn,
				)
				mergeVerificationResult(res, sRes)
				if sRes.OK {
					achieved = sRes.GuaranteeLevel
				}
			}
		}
	case bundle.SingleCheckpoint != nil || bundle.QuorumCheckpoint != nil:
		appendResultRisk(res, "export carries checkpoint signature(s), but no trusted public keys were provided; signature(s) were NOT verified and guarantee is capped at self_consistent_only")
	}

	if !res.OK || len(res.Failures) > 0 {
		res.OK = false
		res.GuaranteeLevel = verifyevidence.GuaranteeFailed
	} else {
		res.GuaranteeLevel = achieved
	}
	return res, nil
}

// StateCheckpointEnvelope matches cmd/circula-verify-proto's strict JSON
// envelope for `circula-verify-proto state-checkpoint`.
type StateCheckpointEnvelope struct {
	Checkpoints []statecommit.SignedStateCheckpoint `json:"checkpoints,omitempty"`
	Snapshot    *statecommit.LedgerSnapshotInput    `json:"snapshot,omitempty"`
}

// QuorumStateCheckpointEnvelope matches cmd/circula-verify-proto's strict JSON
// envelope for `circula-verify-proto state-checkpoint` with M-of-N keys.
type QuorumStateCheckpointEnvelope struct {
	Checkpoints []statecommit.QuorumStateCheckpoint `json:"checkpoints,omitempty"`
	Snapshot    *statecommit.LedgerSnapshotInput    `json:"snapshot,omitempty"`
}

// SnapshotToCommitInput converts a verifyevidence.LedgerSnapshot into a
// statecommit.LedgerSnapshotInput under (protocolVersion, instanceID).
func SnapshotToCommitInput(snap verifyevidence.LedgerSnapshot, protocolVersion, instanceID string) statecommit.LedgerSnapshotInput {
	return snapshotToCommitInput(snap, protocolVersion, instanceID)
}

func snapshotToCommitInput(snap verifyevidence.LedgerSnapshot, protocolVersion, instanceID string) statecommit.LedgerSnapshotInput {
	if protocolVersion == "" {
		protocolVersion = statecommit.ProtocolVersionV1
	}
	if instanceID == "" {
		instanceID = DefaultInstanceID
	}
	accts := make([]statecommit.AccountState, len(snap.Accounts))
	for i, a := range snap.Accounts {
		accts[i] = statecommit.AccountState{
			AccountID: a.ID,
			IsSystem:  a.IsSystem,
			Balance:   a.Balance,
		}
	}
	ents := make([]statecommit.EntryRecord, len(snap.Entries))
	for i, e := range snap.Entries {
		ents[i] = statecommit.EntryRecord{
			EntryID:    e.ID,
			TxID:       e.TxID,
			AccountID:  e.AccountID,
			LedgerSeq:  e.LedgerSeq,
			Amount:     e.Amount,
			PostedAtMs: e.PostedAtUnixMs,
		}
	}
	audit := make([]statecommit.AuditAnchorPoint, len(snap.AuditEvents))
	for i, ev := range snap.AuditEvents {
		audit[i] = statecommit.AuditAnchorPoint{
			Seq:  ev.Seq,
			Hash: ev.Hash,
		}
	}
	return statecommit.LedgerSnapshotInput{
		Context: statecommit.DomainContext{
			ProtocolVersion: protocolVersion,
			InstanceID:      instanceID,
			NetworkID:       snap.NetworkID,
		},
		LedgerSeq: snap.NetworkLedgerSeq,
		Accounts:  accts,
		Entries:   ents,
		Audit:     audit,
	}
}

func verifyExportedReservations(snap verifyevidence.LedgerSnapshot, reservations []AccountReservationSummary) error {
	if len(reservations) != len(snap.Accounts) {
		return fmt.Errorf("reservation count %d does not match account count %d", len(reservations), len(snap.Accounts))
	}
	reconstructed := make(map[string]*big.Int, len(snap.Accounts))
	acctsByID := make(map[string]verifyevidence.AccountSnapshot, len(snap.Accounts))
	for _, a := range snap.Accounts {
		reconstructed[a.ID] = new(big.Int)
		acctsByID[a.ID] = a
	}
	var tmp big.Int
	for _, e := range snap.Entries {
		if sum := reconstructed[e.AccountID]; sum != nil {
			sum.Add(sum, tmp.SetInt64(e.Amount))
		}
	}
	seen := make(map[string]struct{}, len(reservations))
	for _, r := range reservations {
		if _, dup := seen[r.AccountID]; dup {
			return fmt.Errorf("duplicate reservation entry for account %s", r.AccountID)
		}
		seen[r.AccountID] = struct{}{}
		a, ok := acctsByID[r.AccountID]
		if !ok {
			return fmt.Errorf("reservation references unknown account %s", r.AccountID)
		}
		if r.CachedBalance != a.Balance || r.IsSystem != a.IsSystem || r.MemberID != a.MemberID {
			return fmt.Errorf("reservation metadata/cached balance mismatch for account %s", r.AccountID)
		}
		wantSum := reconstructed[r.AccountID].String()
		if r.ReconstructedBalance != wantSum {
			return fmt.Errorf("reservation reconstructed balance mismatch for account %s: got %s want %s", r.AccountID, r.ReconstructedBalance, wantSum)
		}
		if !r.BalanceMatches || big.NewInt(a.Balance).Cmp(reconstructed[r.AccountID]) != 0 {
			return fmt.Errorf("account %s cached balance %d does not match reconstructed %s", r.AccountID, a.Balance, wantSum)
		}
	}
	return nil
}

func checkStateProgressionPayloads(prev, cand statecommit.StateCheckpointPayload) error {
	if prev.Context.ProtocolVersion != cand.Context.ProtocolVersion {
		return statecommit.ErrProtocolVersionMismatch
	}
	if cand.AuditSeq < prev.AuditSeq {
		return statecommit.ErrAuditSeqRollback
	}
	if cand.AuditSeq == prev.AuditSeq &&
		(!statecommit.EqualHexDigestConstantTime(prev.AuditHash, cand.AuditHash) ||
			!statecommit.EqualHexDigestConstantTime(prev.AuditRoot, cand.AuditRoot)) {
		return statecommit.ErrAuditHashEquivocation
	}
	if cand.LedgerSeq < prev.LedgerSeq {
		return statecommit.ErrLedgerSeqRollback
	}
	if cand.EntryCount < prev.EntryCount {
		return statecommit.ErrEntryCountRollback
	}
	if cand.LedgerSeq == prev.LedgerSeq &&
		(cand.EntryCount != prev.EntryCount || !statecommit.EqualHexDigestConstantTime(prev.EntriesRoot, cand.EntriesRoot)) {
		return statecommit.ErrCommitmentEquivocation
	}
	if cand.LedgerSeq == prev.LedgerSeq && cand.AuditSeq == prev.AuditSeq &&
		(cand.AccountCount != prev.AccountCount ||
			!statecommit.EqualHexDigestConstantTime(prev.AccountsRoot, cand.AccountsRoot) ||
			!statecommit.EqualHexDigestConstantTime(prev.CommitmentHash, cand.CommitmentHash)) {
		return statecommit.ErrCommitmentEquivocation
	}
	if cand.BackupSeq < prev.BackupSeq {
		return statecommit.ErrBackupSeqRollback
	}
	return nil
}

func classifyCheckpointError(err error) verifyevidence.FailureCode {
	switch {
	case errors.Is(err, statecommit.ErrAuditSeqRollback),
		errors.Is(err, statecommit.ErrLedgerSeqRollback),
		errors.Is(err, statecommit.ErrBackupSeqRollback),
		errors.Is(err, statecommit.ErrEntryCountRollback):
		return verifyevidence.ErrRollbackDetected
	case errors.Is(err, statecommit.ErrAuditHashEquivocation),
		errors.Is(err, statecommit.ErrCommitmentEquivocation):
		return verifyevidence.ErrEquivocationDetected
	case errors.Is(err, statecommit.ErrInvalidSignature),
		errors.Is(err, statecommit.ErrInvalidPublicKey),
		errors.Is(err, statecommit.ErrUnknownSigner),
		errors.Is(err, statecommit.ErrInsufficientQuorum),
		errors.Is(err, statecommit.ErrDuplicateSigner),
		errors.Is(err, statecommit.ErrInvalidPreviousSignature),
		errors.Is(err, statecommit.ErrInvalidCandidateSignature),
		errors.Is(err, statecommit.ErrInvalidPreviousQuorum),
		errors.Is(err, statecommit.ErrInvalidCandidateQuorum):
		return verifyevidence.ErrCheckpointSignatureInvalid
	default:
		return verifyevidence.ErrStateCommitmentInvalid
	}
}

func mergeVerificationResult(dst, src *verifyevidence.VerificationResult) {
	if src == nil {
		return
	}
	for _, c := range src.ChecksExecuted {
		appendResultCheck(dst, c)
	}
	for _, a := range src.TrustAssumptions {
		appendResultAssumption(dst, a)
	}
	for _, r := range src.ResidualRisks {
		appendResultRisk(dst, r)
	}
	for _, f := range src.Failures {
		appendFailure(dst, f.Code, f.Category, f.Severity, f.Scope, f.EntityType, f.EntityID, f.Invariant, f.Message)
	}
	if dst.Stats == nil {
		dst.Stats = map[string]int64{}
	}
	for k, v := range src.Stats {
		dst.Stats[k] += v
	}
}

func hex32(s string) ([32]byte, error) {
	var out [32]byte
	raw, err := statecommit.DecodeStrictLowerHex(s, 32)
	if err != nil {
		return out, err
	}
	copy(out[:], raw)
	return out, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("unexpected trailing JSON content")
	}
	return nil
}

func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: file path is required", ErrInvalidOptions)
	}
	if maxBytes < 0 {
		return nil, fmt.Errorf("%w: invalid maxBytes %d", ErrInvalidOptions, maxBytes)
	}
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("statebridge: %s must not be a symlink", filepath.Base(path))
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("statebridge: %s is not a regular file", filepath.Base(path))
	}
	if linfo.Size() > maxBytes {
		return nil, fmt.Errorf("statebridge: %s exceeds maximum size (%d bytes)", filepath.Base(path), maxBytes)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|safeReadOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("statebridge: %s changed during open or is not a regular file", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("statebridge: %s exceeds maximum size (%d bytes)", filepath.Base(path), maxBytes)
	}
	return b, nil
}

func writeAtomicPrivateFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
