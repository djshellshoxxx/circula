package disclosure

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	// WitnessScopeDomainV1 is the domain separation prefix for BlindedScopeID.
	WitnessScopeDomainV1 = "circula.witness.scope.v1\n"

	// WitnessAnchorSchemaV1 identifies the schema version of WitnessCheckpointSummary.
	WitnessAnchorSchemaV1 = "circula.witness.anchor.v1"

	// WitnessAnchorDomainV1 is the raw domain separation prefix for witness cosigning.
	WitnessAnchorDomainV1 = "circula.witness.anchor.v1\n"

	// DefaultMaxAnchorFileBytes bounds FileAnchorStore size (4 MiB).
	DefaultMaxAnchorFileBytes int64 = 4 * 1024 * 1024
)

var (
	// ErrInvalidWitnessSummary indicates a malformed WitnessCheckpointSummary.
	ErrInvalidWitnessSummary = errors.New("disclosure: invalid witness checkpoint summary")

	// ErrInvalidQuorumConfig indicates an invalid threshold, duplicate witness ID,
	// duplicate public key, or invalid public key in a QuorumWitnessCoordinator.
	ErrInvalidQuorumConfig = errors.New("disclosure: invalid witness quorum configuration")

	// ErrDuplicateWitness indicates duplicate witness IDs in attestations or cosigners.
	ErrDuplicateWitness = errors.New("disclosure: duplicate witness ID")

	// ErrUnknownWitness indicates an attestation or cosigner not in the trusted roster.
	ErrUnknownWitness = errors.New("disclosure: unknown witness ID")

	// ErrInsufficientQuorum indicates fewer than M verified unique attestations.
	ErrInsufficientQuorum = errors.New("disclosure: insufficient witness quorum")

	// ErrRollbackDetected indicates audit_seq, ledger_seq, or backup_seq regressed.
	ErrRollbackDetected = errors.New("disclosure: witness checkpoint rollback detected")

	// ErrEquivocationDetected indicates conflicting audit_hash or state_root at equal sequence.
	ErrEquivocationDetected = errors.New("disclosure: witness split-view equivocation detected")

	// ErrScopeMismatch indicates comparing checkpoints for different blinded scope IDs.
	ErrScopeMismatch = errors.New("disclosure: witness blinded scope mismatch")

	// ErrDuplicateCheckpoint indicates a non-advancing replay of the latest checkpoint.
	ErrDuplicateCheckpoint = errors.New("disclosure: checkpoint does not advance sequence")

	// ErrSymlinkRejected indicates a symlink was detected at a FileAnchorStore path.
	ErrSymlinkRejected = errors.New("disclosure: symlink rejected for anchor store")

	// ErrNotRegularFile indicates a non-regular file (directory, FIFO, socket, etc.).
	ErrNotRegularFile = errors.New("disclosure: anchor store path is not a regular file")

	// ErrAnchorStoreOversized indicates the anchor file exceeds its configured byte limit.
	ErrAnchorStoreOversized = errors.New("disclosure: anchor store file exceeds maximum size")
)

// BlindedScopeID derives an opaque, unlinkable external witness scope identifier:
//
//	hex(SHA-256("circula.witness.scope.v1\n"
//	  || U64_BE(len(scopeSalt)) || scopeSalt
//	  || U64_BE(len(networkID)) || networkID))
//
// External witnesses anchor and monitor monotonic checkpoint progression using
// BlindedScopeID without learning internal network UUIDv7s, slugs, member
// counts, or transaction data.
func BlindedScopeID(networkID string, scopeSalt []byte) (string, error) {
	if networkID == "" || hasControlChars(networkID) {
		return "", errors.New("disclosure: networkID must be non-empty without control characters")
	}
	if len(scopeSalt) != FieldSaltSize {
		return "", ErrInvalidSaltLength
	}
	if statecommit.IsAllZeroBytes(scopeSalt) {
		return "", ErrWeakSalt
	}
	buf := make([]byte, 0, len(WitnessScopeDomainV1)+16+len(scopeSalt)+len(networkID))
	buf = append(buf, WitnessScopeDomainV1...)
	buf = statecommit.AppendBytes(buf, scopeSalt)
	buf = statecommit.AppendString(buf, networkID)
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:]), nil
}

// WitnessCheckpointSummary is a privacy-minimized public verification record
// carrying zero PII, zero amounts, zero member IDs, and zero raw network UUIDs.
type WitnessCheckpointSummary struct {
	SchemaVersion  string `json:"schema_version"`
	BlindedScopeID string `json:"blinded_scope_id"`
	AuditSeq       int64  `json:"audit_seq"`
	AuditHash      string `json:"audit_hash"`
	LedgerSeq      int64  `json:"ledger_seq"`
	BackupSeq      int64  `json:"backup_seq"`
	StateRoot      string `json:"state_root"`
	CreatedAtMs    int64  `json:"created_at_ms"`
}

// Validate checks that s conforms to circula.witness.anchor.v1 invariants.
func (s WitnessCheckpointSummary) Validate() error {
	if s.SchemaVersion != WitnessAnchorSchemaV1 {
		return fmt.Errorf("%w: unsupported schema_version %q", ErrInvalidWitnessSummary, s.SchemaVersion)
	}
	if !statecommit.IsLowerHex64(s.BlindedScopeID) {
		return fmt.Errorf("%w: blinded_scope_id must be 64 lowercase hex", ErrInvalidWitnessSummary)
	}
	if s.AuditSeq < 0 {
		return fmt.Errorf("%w: negative audit_seq", ErrInvalidWitnessSummary)
	}
	if s.AuditSeq == 0 {
		if s.AuditHash != "" {
			return fmt.Errorf("%w: audit_hash must be empty when audit_seq is 0", ErrInvalidWitnessSummary)
		}
	} else {
		if !statecommit.IsLowerHex64(s.AuditHash) {
			return fmt.Errorf("%w: audit_hash must be 64 lowercase hex when audit_seq > 0", ErrInvalidWitnessSummary)
		}
	}
	if s.LedgerSeq < 0 {
		return fmt.Errorf("%w: negative ledger_seq", ErrInvalidWitnessSummary)
	}
	if s.BackupSeq < 0 {
		return fmt.Errorf("%w: negative backup_seq", ErrInvalidWitnessSummary)
	}
	if !statecommit.IsLowerHex64(s.StateRoot) {
		return fmt.Errorf("%w: state_root must be 64 lowercase hex", ErrInvalidWitnessSummary)
	}
	if s.CreatedAtMs <= 0 {
		return fmt.Errorf("%w: created_at_ms must be positive", ErrInvalidWitnessSummary)
	}
	return nil
}

// CanonicalWitnessBytes encodes the canonical length-prefixed binary signing
// preimage for WitnessCheckpointSummary:
//
//	"circula.witness.anchor.v1\n"
//	|| lp(schema_version)
//	|| lp(blinded_scope_id)
//	|| I64_BE(audit_seq)
//	|| lp(audit_hash)
//	|| I64_BE(ledger_seq)
//	|| I64_BE(backup_seq)
//	|| lp(state_root)
//	|| I64_BE(created_at_ms)
func CanonicalWitnessBytes(summary WitnessCheckpointSummary) ([]byte, error) {
	if err := summary.Validate(); err != nil {
		return nil, err
	}
	buf := make([]byte, 0, 256)
	buf = append(buf, WitnessAnchorDomainV1...)
	buf = statecommit.AppendString(buf, summary.SchemaVersion)
	buf = statecommit.AppendString(buf, summary.BlindedScopeID)
	buf = statecommit.AppendInt64(buf, summary.AuditSeq)
	buf = statecommit.AppendString(buf, summary.AuditHash)
	buf = statecommit.AppendInt64(buf, summary.LedgerSeq)
	buf = statecommit.AppendInt64(buf, summary.BackupSeq)
	buf = statecommit.AppendString(buf, summary.StateRoot)
	buf = statecommit.AppendInt64(buf, summary.CreatedAtMs)
	return buf, nil
}

// WitnessAttestation records one independent witness cosignature over a summary.
type WitnessAttestation struct {
	WitnessID    string `json:"witness_id"`
	SignatureHex string `json:"signature_hex"`
}

// WitnessRecord bundles a privacy-minimized WitnessCheckpointSummary with its
// M-of-N witness attestations.
type WitnessRecord struct {
	Summary      WitnessCheckpointSummary `json:"summary"`
	Attestations []WitnessAttestation     `json:"attestations"`
}

// TrustedWitness binds a witness identifier to its validated Ed25519 public key.
type TrustedWitness struct {
	WitnessID string
	PublicKey [ed25519.PublicKeySize]byte
}

// WitnessCosigner is the provider-independent abstraction for an external
// witness signer (local Ed25519 key, hardware module, KMS, peer steward, or
// C2SP-style witness service).
type WitnessCosigner interface {
	WitnessID() string
	PublicKey() [ed25519.PublicKeySize]byte
	Cosign(summary WitnessCheckpointSummary) (WitnessAttestation, error)
}

// CheckpointAnchorStore is the provider-independent, blockchain-agnostic
// abstraction for storing and querying witnessed checkpoint anchors (local file,
// remote witness mirror, transparency log, or optional external timestamp store).
type CheckpointAnchorStore interface {
	Publish(ctx context.Context, record WitnessRecord) error
	Latest(ctx context.Context, blindedScopeID string) (*WitnessRecord, error)
	History(ctx context.Context, blindedScopeID string) ([]WitnessRecord, error)
}

// Ed25519WitnessCosigner is a portable, stdlib-only WitnessCosigner using
// strict RFC 8032 Ed25519 signatures over CanonicalWitnessBytes.
type Ed25519WitnessCosigner struct {
	mu        sync.RWMutex
	witnessID string
	priv      ed25519.PrivateKey
	pub       [ed25519.PublicKeySize]byte
	closed    bool
}

// NewEd25519WitnessCosigner constructs an Ed25519WitnessCosigner from a 32-byte seed.
func NewEd25519WitnessCosigner(witnessID string, seed []byte) (*Ed25519WitnessCosigner, error) {
	if witnessID == "" || len(witnessID) > 128 || hasControlChars(witnessID) {
		return nil, errors.New("disclosure: witnessID must be 1..128 chars without control characters")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, ErrInvalidSeed
	}
	if statecommit.IsAllZeroBytes(seed) {
		return nil, ErrWeakSalt
	}
	seedCopy := make([]byte, ed25519.SeedSize)
	copy(seedCopy, seed)
	priv := ed25519.NewKeyFromSeed(seedCopy)
	clear(seedCopy)

	pubBytes := priv.Public().(ed25519.PublicKey)
	pk, err := statecommit.ParseEd25519PublicKey(pubBytes)
	if err != nil {
		clear(priv)
		return nil, fmt.Errorf("%w: %w", ErrInvalidPublicKey, err)
	}

	return &Ed25519WitnessCosigner{
		witnessID: witnessID,
		priv:      priv,
		pub:       pk.Bytes(),
	}, nil
}

// WitnessID returns the witness's stable identifier.
func (w *Ed25519WitnessCosigner) WitnessID() string {
	return w.witnessID
}

// PublicKey returns a copy of the witness's 32-byte Ed25519 public key.
func (w *Ed25519WitnessCosigner) PublicKey() [ed25519.PublicKeySize]byte {
	return w.pub
}

// String returns a redacted representation that never prints private key bytes.
func (w *Ed25519WitnessCosigner) String() string {
	if w == nil {
		return "<nil Ed25519WitnessCosigner>"
	}
	return fmt.Sprintf("Ed25519WitnessCosigner{witness_id:%q, public_key:%s, private_key:[REDACTED]}", w.witnessID, hex.EncodeToString(w.pub[:]))
}

// GoString returns a redacted representation for %#v formatting.
func (w *Ed25519WitnessCosigner) GoString() string {
	return w.String()
}

// Close zeroizes the witness's private key buffer using clear().
func (w *Ed25519WitnessCosigner) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	clear(w.priv)
	w.priv = nil
	w.closed = true
}

// Cosign validates summary and returns an Ed25519 attestation over CanonicalWitnessBytes.
func (w *Ed25519WitnessCosigner) Cosign(summary WitnessCheckpointSummary) (WitnessAttestation, error) {
	preimage, err := CanonicalWitnessBytes(summary)
	if err != nil {
		return WitnessAttestation{}, err
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed || len(w.priv) != ed25519.PrivateKeySize {
		return WitnessAttestation{}, ErrSignerClosed
	}
	sig := ed25519.Sign(w.priv, preimage)
	return WitnessAttestation{
		WitnessID:    w.witnessID,
		SignatureHex: hex.EncodeToString(sig),
	}, nil
}

// QuorumWitnessCoordinator enforces M-of-N witness cosigning, strict Ed25519
// verification, rollback detection, and split-view equivocation detection.
type QuorumWitnessCoordinator struct {
	threshold int
	trusted   map[string]statecommit.Ed25519PublicKey
}

// NewQuorumWitnessCoordinator creates an M-of-N witness quorum verifier.
// It rejects threshold < 1 or > N, empty or duplicate witness IDs, invalid
// Ed25519 public keys, and duplicate public keys across distinct witness IDs.
func NewQuorumWitnessCoordinator(threshold int, trusted []TrustedWitness) (*QuorumWitnessCoordinator, error) {
	if len(trusted) == 0 || threshold < 1 || threshold > len(trusted) {
		return nil, fmt.Errorf("%w: threshold %d invalid for %d witnesses", ErrInvalidQuorumConfig, threshold, len(trusted))
	}
	byID := make(map[string]statecommit.Ed25519PublicKey, len(trusted))
	seenKeys := make(map[[ed25519.PublicKeySize]byte]struct{}, len(trusted))
	for _, tw := range trusted {
		if tw.WitnessID == "" || len(tw.WitnessID) > 128 || hasControlChars(tw.WitnessID) {
			return nil, fmt.Errorf("%w: invalid witness_id %q", ErrInvalidQuorumConfig, tw.WitnessID)
		}
		if _, dup := byID[tw.WitnessID]; dup {
			return nil, fmt.Errorf("%w: duplicate witness_id %q", ErrInvalidQuorumConfig, tw.WitnessID)
		}
		pk, err := statecommit.ParseEd25519PublicKey(tw.PublicKey[:])
		if err != nil {
			return nil, fmt.Errorf("%w: witness %q: %w", ErrInvalidQuorumConfig, tw.WitnessID, fmt.Errorf("%w: %w", ErrInvalidPublicKey, err))
		}
		rawKey := pk.Bytes()
		if _, dupKey := seenKeys[rawKey]; dupKey {
			return nil, fmt.Errorf("%w: duplicate public key for witness %q", ErrInvalidQuorumConfig, tw.WitnessID)
		}
		byID[tw.WitnessID] = pk
		seenKeys[rawKey] = struct{}{}
	}
	return &QuorumWitnessCoordinator{
		threshold: threshold,
		trusted:   byID,
	}, nil
}

// Threshold returns the required quorum threshold M.
func (q *QuorumWitnessCoordinator) Threshold() int {
	return q.threshold
}

// TrustedCount returns the total number of trusted witnesses N.
func (q *QuorumWitnessCoordinator) TrustedCount() int {
	return len(q.trusted)
}

// Collect gathers cosignatures from cosigners over summary, sorts attestations
// by WitnessID ascending for deterministic serialization, and verifies the
// resulting WitnessRecord against the M-of-N quorum policy.
func (q *QuorumWitnessCoordinator) Collect(summary WitnessCheckpointSummary, cosigners []WitnessCosigner) (WitnessRecord, error) {
	if err := summary.Validate(); err != nil {
		return WitnessRecord{}, err
	}
	seen := make(map[string]struct{}, len(cosigners))
	attestations := make([]WitnessAttestation, 0, len(cosigners))
	for _, c := range cosigners {
		if c == nil {
			return WitnessRecord{}, fmt.Errorf("%w: nil cosigner", ErrInvalidQuorumConfig)
		}
		id := c.WitnessID()
		expectedKey, ok := q.trusted[id]
		if !ok {
			return WitnessRecord{}, fmt.Errorf("%w: %q", ErrUnknownWitness, id)
		}
		if _, dup := seen[id]; dup {
			return WitnessRecord{}, fmt.Errorf("%w: %q", ErrDuplicateWitness, id)
		}
		expectedRaw := expectedKey.Bytes()
		gotKey := c.PublicKey()
		if !statecommit.EqualBytesConstantTime(expectedRaw[:], gotKey[:]) {
			return WitnessRecord{}, fmt.Errorf("%w: cosigner %q public key does not match trusted roster", ErrInvalidPublicKey, id)
		}
		seen[id] = struct{}{}
		att, err := c.Cosign(summary)
		if err != nil {
			return WitnessRecord{}, err
		}
		if att.WitnessID != id {
			return WitnessRecord{}, fmt.Errorf("%w: attestation witness_id %q != cosigner %q", ErrUnknownWitness, att.WitnessID, id)
		}
		attestations = append(attestations, att)
	}
	sort.Slice(attestations, func(i, j int) bool {
		return attestations[i].WitnessID < attestations[j].WitnessID
	})
	rec := WitnessRecord{
		Summary:      summary,
		Attestations: attestations,
	}
	if err := q.VerifyRecord(rec); err != nil {
		return WitnessRecord{}, err
	}
	return rec, nil
}

// VerifyRecord verifies record fail-closed:
//   - validates record.Summary,
//   - rejects duplicate witness IDs,
//   - rejects unknown witness IDs,
//   - rejects ANY invalid, malformed, malleable, or small-order signature (no silent skipping),
//   - requires at least M verified unique trusted witness attestations.
func (q *QuorumWitnessCoordinator) VerifyRecord(record WitnessRecord) error {
	preimage, err := CanonicalWitnessBytes(record.Summary)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(record.Attestations))
	for _, att := range record.Attestations {
		pub, ok := q.trusted[att.WitnessID]
		if !ok {
			return fmt.Errorf("%w: %q", ErrUnknownWitness, att.WitnessID)
		}
		if _, dup := seen[att.WitnessID]; dup {
			return fmt.Errorf("%w: %q", ErrDuplicateWitness, att.WitnessID)
		}
		seen[att.WitnessID] = struct{}{}

		sigBytes, err := statecommit.DecodeStrictLowerHex(att.SignatureHex, ed25519.SignatureSize)
		if err != nil {
			return fmt.Errorf("%w: witness %q", ErrInvalidSignature, att.WitnessID)
		}
		if err := pub.VerifyStrict(preimage, sigBytes); err != nil {
			return fmt.Errorf("%w: witness %q", ErrInvalidSignature, att.WitnessID)
		}
	}
	if len(seen) < q.threshold {
		return fmt.Errorf("%w: verified %d of %d required", ErrInsufficientQuorum, len(seen), q.threshold)
	}
	return nil
}

// VerifyProgression verifies cryptographic quorums on BOTH prev and candidate
// before checking monotonic progression and split-view non-equivocation.
func (q *QuorumWitnessCoordinator) VerifyProgression(prev, candidate WitnessRecord) error {
	if err := q.VerifyRecord(prev); err != nil {
		return fmt.Errorf("previous witness record invalid: %w", err)
	}
	if err := q.VerifyRecord(candidate); err != nil {
		return fmt.Errorf("candidate witness record invalid: %w", err)
	}
	return VerifySummaryProgression(prev.Summary, candidate.Summary)
}

// VerifySummaryProgression enforces same blinded scope, non-decreasing
// audit_seq/ledger_seq/backup_seq (rollback detection), and identical
// audit_hash/state_root whenever audit_seq or ledger_seq are equal
// (split-view equivocation detection).
func VerifySummaryProgression(prev, candidate WitnessCheckpointSummary) error {
	if err := prev.Validate(); err != nil {
		return err
	}
	if err := candidate.Validate(); err != nil {
		return err
	}
	if !statecommit.ConstantTimeEqualStrings(prev.BlindedScopeID, candidate.BlindedScopeID) {
		return ErrScopeMismatch
	}
	if candidate.AuditSeq < prev.AuditSeq {
		return fmt.Errorf("%w: audit_seq %d -> %d", ErrRollbackDetected, prev.AuditSeq, candidate.AuditSeq)
	}
	if candidate.LedgerSeq < prev.LedgerSeq {
		return fmt.Errorf("%w: ledger_seq %d -> %d", ErrRollbackDetected, prev.LedgerSeq, candidate.LedgerSeq)
	}
	if candidate.BackupSeq < prev.BackupSeq {
		return fmt.Errorf("%w: backup_seq %d -> %d", ErrRollbackDetected, prev.BackupSeq, candidate.BackupSeq)
	}
	if candidate.AuditSeq == prev.AuditSeq && !statecommit.ConstantTimeEqualStrings(prev.AuditHash, candidate.AuditHash) {
		return fmt.Errorf("%w: conflicting audit_hash at audit_seq %d", ErrEquivocationDetected, candidate.AuditSeq)
	}
	if candidate.LedgerSeq == prev.LedgerSeq && !statecommit.ConstantTimeEqualStrings(prev.StateRoot, candidate.StateRoot) {
		return fmt.Errorf("%w: conflicting state_root at ledger_seq %d", ErrEquivocationDetected, candidate.LedgerSeq)
	}
	return nil
}

func verifyStrictAppend(prev, candidate WitnessCheckpointSummary) error {
	if err := VerifySummaryProgression(prev, candidate); err != nil {
		return err
	}
	if candidate.AuditSeq == prev.AuditSeq &&
		candidate.LedgerSeq == prev.LedgerSeq &&
		candidate.BackupSeq == prev.BackupSeq {
		return ErrDuplicateCheckpoint
	}
	return nil
}

func cloneWitnessRecord(r WitnessRecord) WitnessRecord {
	cp := WitnessRecord{
		Summary:      r.Summary,
		Attestations: make([]WitnessAttestation, len(r.Attestations)),
	}
	copy(cp.Attestations, r.Attestations)
	return cp
}

// MemoryAnchorStore is a thread-safe, in-memory CheckpointAnchorStore enforcing
// M-of-N witness quorum verification, append-only monotonicity, and
// split-view equivocation rejection on every write.
type MemoryAnchorStore struct {
	mu       sync.RWMutex
	verifier *QuorumWitnessCoordinator
	records  map[string][]WitnessRecord
}

// NewMemoryAnchorStore constructs a MemoryAnchorStore backed by verifier.
func NewMemoryAnchorStore(verifier *QuorumWitnessCoordinator) (*MemoryAnchorStore, error) {
	if verifier == nil {
		return nil, fmt.Errorf("%w: verifier must not be nil", ErrInvalidQuorumConfig)
	}
	return &MemoryAnchorStore{
		verifier: verifier,
		records:  make(map[string][]WitnessRecord),
	}, nil
}

// Publish verifies record's quorum and monotonic progression, then appends it.
func (s *MemoryAnchorStore) Publish(ctx context.Context, record WitnessRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.verifier.VerifyRecord(record); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	scope := record.Summary.BlindedScopeID
	hist := s.records[scope]
	if len(hist) > 0 {
		if err := verifyStrictAppend(hist[len(hist)-1].Summary, record.Summary); err != nil {
			return err
		}
	}
	s.records[scope] = append(hist, cloneWitnessRecord(record))
	return nil
}

// Latest returns the most recently anchored WitnessRecord for blindedScopeID, or nil if none.
func (s *MemoryAnchorStore) Latest(ctx context.Context, blindedScopeID string) (*WitnessRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !statecommit.IsLowerHex64(blindedScopeID) {
		return nil, ErrScopeMismatch
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	hist := s.records[blindedScopeID]
	if len(hist) == 0 {
		return nil, nil
	}
	latest := cloneWitnessRecord(hist[len(hist)-1])
	return &latest, nil
}

// History returns a defensive copy of all anchored records for blindedScopeID.
func (s *MemoryAnchorStore) History(ctx context.Context, blindedScopeID string) ([]WitnessRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !statecommit.IsLowerHex64(blindedScopeID) {
		return nil, ErrScopeMismatch
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	hist := s.records[blindedScopeID]
	out := make([]WitnessRecord, len(hist))
	for i, r := range hist {
		out[i] = cloneWitnessRecord(r)
	}
	return out, nil
}

// FileAnchorStore is a portable, hardened file-backed CheckpointAnchorStore
// storing newline-delimited JSON WitnessRecord entries in a single bounded
// regular file. It rejects symlinks via os.Lstat + O_NOFOLLOW, enforces
// regular files and bounded sizes, validates every stored record on read, and
// rejects rollbacks and split-view equivocation on write.
type FileAnchorStore struct {
	mu       sync.Mutex
	path     string
	verifier *QuorumWitnessCoordinator
	maxBytes int64
}

// NewFileAnchorStore constructs a FileAnchorStore at path with maxBytes cap
// (defaults to DefaultMaxAnchorFileBytes when maxBytes == 0).
func NewFileAnchorStore(path string, verifier *QuorumWitnessCoordinator, maxBytes int64) (*FileAnchorStore, error) {
	if path == "" {
		return nil, errors.New("disclosure: anchor store path must not be empty")
	}
	if verifier == nil {
		return nil, fmt.Errorf("%w: verifier must not be nil", ErrInvalidQuorumConfig)
	}
	if maxBytes < 0 {
		return nil, errors.New("disclosure: maxBytes must be non-negative")
	}
	if maxBytes == 0 {
		maxBytes = DefaultMaxAnchorFileBytes
	}
	return &FileAnchorStore{
		path:     path,
		verifier: verifier,
		maxBytes: maxBytes,
	}, nil
}

// Publish verifies record's quorum and monotonic non-equivocating progression
// against the on-disk history, then atomically persists the updated log.
func (s *FileAnchorStore) Publish(ctx context.Context, record WitnessRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.verifier.VerifyRecord(record); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existingBytes, records, err := s.readAndVerifyLocked()
	if err != nil {
		return err
	}

	scope := record.Summary.BlindedScopeID
	var latestForScope *WitnessRecord
	for i := range records {
		if statecommit.ConstantTimeEqualStrings(records[i].Summary.BlindedScopeID, scope) {
			latestForScope = &records[i]
		}
	}
	if latestForScope != nil {
		if err := verifyStrictAppend(latestForScope.Summary, record.Summary); err != nil {
			return err
		}
	}

	line, err := json.Marshal(cloneWitnessRecord(record))
	if err != nil {
		return err
	}
	line = append(line, '\n')

	newTotal := int64(len(existingBytes)) + int64(len(line))
	if newTotal > s.maxBytes {
		return fmt.Errorf("%w: %d > %d", ErrAnchorStoreOversized, newTotal, s.maxBytes)
	}

	updated := make([]byte, 0, len(existingBytes)+len(line))
	updated = append(updated, existingBytes...)
	updated = append(updated, line...)
	return s.atomicWriteLocked(updated)
}

// Latest returns the most recently persisted WitnessRecord for blindedScopeID, or nil if none.
func (s *FileAnchorStore) Latest(ctx context.Context, blindedScopeID string) (*WitnessRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !statecommit.IsLowerHex64(blindedScopeID) {
		return nil, ErrScopeMismatch
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	_, records, err := s.readAndVerifyLocked()
	if err != nil {
		return nil, err
	}
	var latest *WitnessRecord
	for i := range records {
		if statecommit.ConstantTimeEqualStrings(records[i].Summary.BlindedScopeID, blindedScopeID) {
			cp := cloneWitnessRecord(records[i])
			latest = &cp
		}
	}
	return latest, nil
}

// History returns all persisted WitnessRecords for blindedScopeID in append order.
func (s *FileAnchorStore) History(ctx context.Context, blindedScopeID string) ([]WitnessRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !statecommit.IsLowerHex64(blindedScopeID) {
		return nil, ErrScopeMismatch
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	_, records, err := s.readAndVerifyLocked()
	if err != nil {
		return nil, err
	}
	var out []WitnessRecord
	for _, r := range records {
		if statecommit.ConstantTimeEqualStrings(r.Summary.BlindedScopeID, blindedScopeID) {
			out = append(out, cloneWitnessRecord(r))
		}
	}
	return out, nil
}

func (s *FileAnchorStore) readAndVerifyLocked() ([]byte, []WitnessRecord, error) {
	raw, err := readBoundedRegularFile(s.path, s.maxBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	var records []WitnessRecord
	latestByScope := make(map[string]WitnessCheckpointSummary)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	// Allow lines up to maxBytes (capped cleanly by readBoundedRegularFile).
	bufSize := int(s.maxBytes)
	if bufSize < 64*1024 {
		bufSize = 64 * 1024
	}
	scanner.Buffer(make([]byte, 0, 4096), bufSize+1)

	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var rec WitnessRecord
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rec); err != nil {
			return nil, nil, fmt.Errorf("disclosure: corrupt anchor record line %d: %w", lineNo, err)
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			return nil, nil, fmt.Errorf("disclosure: trailing data in anchor record line %d", lineNo)
		}
		if err := s.verifier.VerifyRecord(rec); err != nil {
			return nil, nil, fmt.Errorf("disclosure: stored anchor line %d failed verification: %w", lineNo, err)
		}
		if prev, ok := latestByScope[rec.Summary.BlindedScopeID]; ok {
			if err := verifyStrictAppend(prev, rec.Summary); err != nil {
				return nil, nil, fmt.Errorf("disclosure: stored anchor line %d failed progression: %w", lineNo, err)
			}
		}
		latestByScope[rec.Summary.BlindedScopeID] = rec.Summary
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	return raw, records, nil
}

func (s *FileAnchorStore) atomicWriteLocked(data []byte) error {
	// Refuse symlink or non-regular target before creating temp file.
	if err := checkTargetNotSymlinkOrNonRegular(s.path); err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".circula-anchor-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Re-verify target path is still not a symlink or non-regular file right before rename.
	if err := checkTargetNotSymlinkOrNonRegular(s.path); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func checkTargetNotSymlinkOrNonRegular(path string) error {
	linfo, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s", ErrSymlinkRejected, filepath.Base(path))
	}
	if !linfo.Mode().IsRegular() {
		return fmt.Errorf("%w: %s", ErrNotRegularFile, filepath.Base(path))
	}
	return nil
}

// readBoundedRegularFile inspects path with os.Lstat, refuses symlinks and
// non-regular files, opens with O_NOFOLLOW|O_NONBLOCK where supported,
// re-checks identity via os.SameFile, and reads at most maxBytes.
func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: %s", ErrSymlinkRejected, filepath.Base(path))
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", ErrNotRegularFile, filepath.Base(path))
	}
	if linfo.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %d > %d", ErrAnchorStoreOversized, linfo.Size(), maxBytes)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|noFollowOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("%w: %s changed during open", ErrNotRegularFile, filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("%w: exceeds %d bytes", ErrAnchorStoreOversized, maxBytes)
	}
	return b, nil
}
