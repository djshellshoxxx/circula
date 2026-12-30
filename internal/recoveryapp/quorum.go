package recoveryapp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/store"
)

const (
	// DomainRecoveryCeremonyV1 domain-separates canonical Ed25519 signing
	// payloads for distributed recovery authorization ceremonies.
	DomainRecoveryCeremonyV1 = "circula.recovery.ceremony.v1\n"

	// DomainKeyRotationBindingV1 domain-separates the binding digest placed in
	// BackupSHA256 for operator_key_rotate ceremonies.
	DomainKeyRotationBindingV1 = "circula.recovery.key-rotate.v1\n"

	// DomainKeyRevocationBindingV1 domain-separates the binding digest placed in
	// BackupSHA256 for operator_key_revoke ceremonies.
	DomainKeyRevocationBindingV1 = "circula.recovery.key-revoke.v1\n"

	// DomainCommitmentsRootV1 domain-separates multi-network StateCommitment
	// bundle roots bound into ExpectedCheckpointRoot.
	DomainCommitmentsRootV1 = "circula.recovery.commitments-root.v1\n"

	// DefaultRequiredQuorum is the default M-of-N recovery threshold (2-of-3).
	DefaultRequiredQuorum = 2

	// DefaultCeremonyTTL is the default validity window for proposed ceremonies.
	DefaultCeremonyTTL = time.Hour

	// MaxCeremonyTTL caps ceremony validity windows at 7 days.
	MaxCeremonyTTL = 7 * 24 * time.Hour

	// PortableCeremonyVersion is the current JSON schema version for portable
	// offline ceremony bundles.
	PortableCeremonyVersion = 1

	// Operator key statuses (matching 0040_recovery_quorum.sql).
	KeyStatusActive  = "active"
	KeyStatusRevoked = "revoked"

	// Recovery ceremony operations (matching 0040_recovery_quorum.sql).
	OpBackupRestore     = "backup_restore"
	OpOperatorKeyRotate = "operator_key_rotate"
	OpOperatorKeyRevoke = "operator_key_revoke"
	OpTamperRecovery    = "tamper_recovery"
	OpRollbackOverride  = "rollback_override"

	// Recovery ceremony statuses (matching 0040_recovery_quorum.sql).
	CeremonyPending   = "pending"
	CeremonyApproved  = "approved"
	CeremonyExecuted  = "executed"
	CeremonyCancelled = "cancelled"
	CeremonyExpired   = "expired"
)

var (
	// ErrInvalidOperation indicates an unsupported recovery ceremony operation.
	ErrInvalidOperation = errors.New("recoveryapp: invalid recovery ceremony operation")
	// ErrInvalidQuorum indicates a quorum threshold below 2 or unmet by valid signatures.
	ErrInvalidQuorum = errors.New("recoveryapp: required quorum must be at least 2")
	// ErrInsufficientQuorum indicates fewer than required distinct valid approvals.
	ErrInsufficientQuorum = errors.New("recoveryapp: insufficient valid distinct operator approvals")
	// ErrCeremonyExpired indicates the ceremony expiry timestamp has elapsed.
	ErrCeremonyExpired = errors.New("recoveryapp: recovery ceremony has expired")
	// ErrCeremonyNotExecutable indicates a ceremony is executed, cancelled, or expired.
	ErrCeremonyNotExecutable = errors.New("recoveryapp: recovery ceremony is not in an executable state")
	// ErrCeremonyMismatch indicates a ceremony field does not match the requested action.
	ErrCeremonyMismatch = errors.New("recoveryapp: recovery ceremony binding mismatch")
	// ErrDuplicateApproval indicates repeated operator_label or pubkey_hex approval.
	ErrDuplicateApproval = errors.New("recoveryapp: duplicate operator approval rejected")
	// ErrUnknownOperatorKey indicates an approval came from an unregistered key.
	ErrUnknownOperatorKey = errors.New("recoveryapp: unknown operator signing key")
	// ErrRevokedOperatorKey indicates an approval came from a revoked operator key.
	ErrRevokedOperatorKey = errors.New("recoveryapp: revoked operator signing key rejected")
	// ErrExcludedOperatorKey indicates a target key tried to approve its own rotation or revocation.
	ErrExcludedOperatorKey = errors.New("recoveryapp: target operator key cannot approve its own rotation or revocation")
	// ErrInvalidHexField indicates a malformed lowercase hex digest or nonce.
	ErrInvalidHexField = errors.New("recoveryapp: invalid lowercase hex field")
)

// OperatorSigningKey mirrors a row in operator_signing_keys (migration 0040).
type OperatorSigningKey struct {
	ID            string     `json:"id"`
	OperatorLabel string     `json:"operator_label"`
	PubKeyHex     string     `json:"pubkey_hex"`
	Status        string     `json:"status"`
	RegisteredAt  time.Time  `json:"registered_at"`
	RevokedAt     *time.Time `json:"revoked_at,omitempty"`
	RevokedReason string     `json:"revoked_reason,omitempty"`
	RotatedFromID string     `json:"rotated_from_id,omitempty"`
}

// RecoveryCeremony mirrors a row in recovery_ceremonies (migration 0040).
type RecoveryCeremony struct {
	ID                     string     `json:"id"`
	Operation              string     `json:"operation"`
	BackupSHA256           string     `json:"backup_sha256,omitempty"`
	TargetDBID             string     `json:"target_db_id"`
	ExpectedCheckpointRoot string     `json:"expected_checkpoint_root,omitempty"`
	RequiredQuorum         int        `json:"required_quorum"`
	NonceHex               string     `json:"nonce_hex"`
	Status                 string     `json:"status"`
	Reason                 string     `json:"reason"`
	ProposedBy             string     `json:"proposed_by"`
	CreatedAt              time.Time  `json:"created_at"`
	ExpiresAt              time.Time  `json:"expires_at"`
	ExecutedAt             *time.Time `json:"executed_at,omitempty"`
	ExecutedBy             string     `json:"executed_by,omitempty"`
}

// RecoveryCeremonyPayload holds the canonical signed fields of a ceremony.
type RecoveryCeremonyPayload struct {
	CeremonyID             string `json:"ceremony_id"`
	Operation              string `json:"operation"`
	BackupSHA256           string `json:"backup_sha256"`
	TargetDBID             string `json:"target_db_id"`
	ExpectedCheckpointRoot string `json:"expected_checkpoint_root"`
	RequiredQuorum         int    `json:"required_quorum"`
	NonceHex               string `json:"nonce_hex"`
	ExpiresAtMs            int64  `json:"expires_at_ms"`
}

// Payload extracts the canonical signed payload from c.
func (c RecoveryCeremony) Payload() RecoveryCeremonyPayload {
	return RecoveryCeremonyPayload{
		CeremonyID:             c.ID,
		Operation:              c.Operation,
		BackupSHA256:           c.BackupSHA256,
		TargetDBID:             c.TargetDBID,
		ExpectedCheckpointRoot: c.ExpectedCheckpointRoot,
		RequiredQuorum:         c.RequiredQuorum,
		NonceHex:               c.NonceHex,
		ExpiresAtMs:            c.ExpiresAt.UTC().UnixMilli(),
	}
}

// RecoveryApproval mirrors a row in recovery_ceremony_approvals (migration 0040).
type RecoveryApproval struct {
	ID            string    `json:"id"`
	CeremonyID    string    `json:"ceremony_id"`
	OperatorLabel string    `json:"operator_label"`
	PubKeyHex     string    `json:"pubkey_hex"`
	SignatureHex  string    `json:"signature_hex"`
	ApprovedAt    time.Time `json:"approved_at"`
}

// PortableRecoveryCeremony is the offline-transferable JSON ceremony bundle
// that operators can pass between hosts and sign offline before touching a DB.
type PortableRecoveryCeremony struct {
	Version   int                `json:"version"`
	Ceremony  RecoveryCeremony   `json:"ceremony"`
	Approvals []RecoveryApproval `json:"approvals"`
}

// OperatorKeysBundle is the portable JSON format for offline trusted operator
// signing keys files (-keys-file).
type OperatorKeysBundle struct {
	Version int                  `json:"version"`
	Keys    []OperatorSigningKey `json:"keys"`
}

// ProposeCeremonyInput describes parameters for creating a recovery ceremony.
type ProposeCeremonyInput struct {
	ID                     string
	Operation              string
	BackupSHA256           string
	TargetDBID             string
	ExpectedCheckpointRoot string
	RequiredQuorum         int
	NonceHex               string
	Reason                 string
	ProposedBy             string
	TTL                    time.Duration
}

// VerifyCeremonyExpectation constrains what a ceremony must authorize.
type VerifyCeremonyExpectation struct {
	AllowedOperations      []string
	BackupSHA256           string
	TargetDBID             string
	ExpectedCheckpointRoot string
	MinQuorum              int
	ExcludedPubKeys        []string
	ExcludedKeyIDs         []string
}

// QuorumVerificationResult summarizes a passing M-of-N recovery ceremony check.
type QuorumVerificationResult struct {
	CeremonyID        string   `json:"ceremony_id"`
	Operation         string   `json:"operation"`
	TargetDBID        string   `json:"target_db_id"`
	BackupSHA256      string   `json:"backup_sha256,omitempty"`
	NonceHex          string   `json:"nonce_hex"`
	RequiredQuorum    int      `json:"required_quorum"`
	VerifiedOperators []string `json:"verified_operators"`
	VerifiedPubKeys   []string `json:"verified_pubkeys"`
	ActiveKeyCount    int      `json:"active_key_count"`
}

// ValidCeremonyOperation reports whether op is one of the 5 allowed operations.
func ValidCeremonyOperation(op string) bool {
	switch op {
	case OpBackupRestore, OpOperatorKeyRotate, OpOperatorKeyRevoke, OpTamperRecovery, OpRollbackOverride:
		return true
	default:
		return false
	}
}

// CanonicalCeremonyBytes builds the domain-separated, length-prefixed canonical
// signing preimage for a recovery ceremony approval.
func CanonicalCeremonyBytes(p RecoveryCeremonyPayload) []byte {
	capHint := len(DomainRecoveryCeremonyV1) +
		40 + len(p.CeremonyID) + len(p.Operation) + len(p.BackupSHA256) +
		len(p.TargetDBID) + len(p.ExpectedCheckpointRoot) + len(p.NonceHex) + 16
	out := make([]byte, 0, capHint)
	out = append(out, DomainRecoveryCeremonyV1...)
	out = statecommit.AppendString(out, p.CeremonyID)
	out = statecommit.AppendString(out, p.Operation)
	out = statecommit.AppendString(out, p.BackupSHA256)
	out = statecommit.AppendString(out, p.TargetDBID)
	out = statecommit.AppendString(out, p.ExpectedCheckpointRoot)
	out = statecommit.AppendInt64(out, int64(p.RequiredQuorum))
	out = statecommit.AppendString(out, p.NonceHex)
	out = statecommit.AppendInt64(out, p.ExpiresAtMs)
	return out
}

// KeyRotationBinding returns the deterministic SHA-256 hex binding digest for
// an operator_key_rotate ceremony targeting oldKeyID -> newPubKeyHex.
func KeyRotationBinding(oldKeyID, newPubKeyHex string) string {
	buf := make([]byte, 0, len(DomainKeyRotationBindingV1)+16+len(oldKeyID)+len(newPubKeyHex))
	buf = append(buf, DomainKeyRotationBindingV1...)
	buf = statecommit.AppendString(buf, oldKeyID)
	buf = statecommit.AppendString(buf, newPubKeyHex)
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:])
}

// KeyRevocationBinding returns the deterministic SHA-256 hex binding digest for
// an operator_key_revoke ceremony targeting keyID.
func KeyRevocationBinding(keyID string) string {
	buf := make([]byte, 0, len(DomainKeyRevocationBindingV1)+8+len(keyID))
	buf = append(buf, DomainKeyRevocationBindingV1...)
	buf = statecommit.AppendString(buf, keyID)
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:])
}

// ComputeCommitmentsRoot returns a deterministic domain-separated SHA-256 hex
// root over all network state commitments sorted by network_id.
func ComputeCommitmentsRoot(commitments map[string]*statecommit.StateCommitment) string {
	buf := make([]byte, 0, len(DomainCommitmentsRootV1)+8+len(commitments)*96)
	buf = append(buf, DomainCommitmentsRootV1...)
	ids := sortedKeys(commitments)
	buf = statecommit.AppendInt64(buf, int64(len(ids)))
	for _, id := range ids {
		c := commitments[id]
		h := ""
		if c != nil {
			h = c.CommitmentHash
		}
		buf = statecommit.AppendString(buf, id)
		buf = statecommit.AppendString(buf, h)
	}
	sum := sha256.Sum256(buf)
	return hex.EncodeToString(sum[:])
}

func isLowerHexLen(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < n; i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func validateStrictPubKeyHex(pubHex string) (statecommit.Ed25519PublicKey, error) {
	if !statecommit.IsLowerHex64(pubHex) {
		return statecommit.Ed25519PublicKey{}, fmt.Errorf("%w: public key must be 64 lowercase hex characters", statecommit.ErrInvalidPublicKey)
	}
	return statecommit.ParseEd25519PublicKeyHex(pubHex)
}

func validateOperatorLabel(label string) (string, error) {
	trimmed := strings.TrimSpace(label)
	if trimmed == "" {
		return "", errors.New("recoveryapp: operator label must not be empty")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") {
		return "", errors.New("recoveryapp: operator label contains invalid control characters")
	}
	return trimmed, nil
}

// SavePortableCeremony atomically writes bundle to path with 0600 permissions.
func SavePortableCeremony(path string, bundle *PortableRecoveryCeremony) error {
	if bundle == nil {
		return errors.New("recoveryapp: ceremony bundle is nil")
	}
	cp := *bundle
	if cp.Version == 0 {
		cp.Version = PortableCeremonyVersion
	}
	if cp.Approvals == nil {
		cp.Approvals = []RecoveryApproval{}
	}
	return writeAtomicPrivateJSON(path, &cp)
}

// LoadPortableCeremony reads and strictly parses a portable ceremony JSON file.
func LoadPortableCeremony(path string) (*PortableRecoveryCeremony, error) {
	var b PortableRecoveryCeremony
	if err := readBoundedRegularJSON(path, &b); err != nil {
		return nil, err
	}
	if b.Version != PortableCeremonyVersion {
		return nil, fmt.Errorf("recoveryapp: unsupported portable ceremony version %d", b.Version)
	}
	if b.Approvals == nil {
		b.Approvals = []RecoveryApproval{}
	}
	return &b, nil
}

// SaveOperatorKeysFile atomically writes keys to path with 0600 permissions.
func SaveOperatorKeysFile(path string, keys []OperatorSigningKey) error {
	cp := keys
	if cp == nil {
		cp = []OperatorSigningKey{}
	}
	return writeAtomicPrivateJSON(path, &OperatorKeysBundle{
		Version: PortableCeremonyVersion,
		Keys:    cp,
	})
}

// LoadOperatorKeysFile reads and strictly parses an offline operator keys JSON file.
func LoadOperatorKeysFile(path string) ([]OperatorSigningKey, error) {
	var b OperatorKeysBundle
	if err := readBoundedRegularJSON(path, &b); err != nil {
		return nil, err
	}
	if b.Version != PortableCeremonyVersion {
		return nil, fmt.Errorf("recoveryapp: unsupported operator keys bundle version %d", b.Version)
	}
	return b.Keys, nil
}

// RegisterOperatorKey validates a strict RFC 8032 Ed25519 public key and
// inserts it into operator_signing_keys with a hash-chained platform audit row.
func RegisterOperatorKey(ctx context.Context, db *sql.DB, operatorLabel, pubKeyHex string, now time.Time) (*OperatorSigningKey, error) {
	label, err := validateOperatorLabel(operatorLabel)
	if err != nil {
		return nil, err
	}
	if _, err := validateStrictPubKeyHex(pubKeyHex); err != nil {
		return nil, err
	}
	id, err := newID("opk")
	if err != nil {
		return nil, err
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `INSERT INTO operator_signing_keys(id,operator_label,pubkey_hex,status,registered_at,revoked_at,revoked_reason,rotated_from_id)
		VALUES (?,?,?,'active',?,NULL,'','')`, id, label, pubKeyHex, ts.UnixMilli()); err != nil {
		return nil, fmt.Errorf("recoveryapp: register operator key: %w", err)
	}
	if err := appendPlatformAuditTx(ctx, tx, label, "operator.key_registered", "operator_signing_key", id,
		"register operator signing key", nil, map[string]any{"operator_label": label, "pubkey_hex": pubKeyHex}, ts); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &OperatorSigningKey{
		ID:            id,
		OperatorLabel: label,
		PubKeyHex:     pubKeyHex,
		Status:        KeyStatusActive,
		RegisteredAt:  ts,
	}, nil
}

// ListOperatorKeys lists registered operator signing keys ordered deterministically.
func ListOperatorKeys(ctx context.Context, db *sql.DB, activeOnly bool) ([]OperatorSigningKey, error) {
	q := `SELECT id,operator_label,pubkey_hex,status,registered_at,revoked_at,revoked_reason,rotated_from_id
		FROM operator_signing_keys`
	if activeOnly {
		q += ` WHERE status = 'active'`
	}
	q += ` ORDER BY registered_at ASC, id ASC`
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OperatorSigningKey
	for rows.Next() {
		var k OperatorSigningKey
		var reg int64
		var rev sql.NullInt64
		if err := rows.Scan(&k.ID, &k.OperatorLabel, &k.PubKeyHex, &k.Status, &reg, &rev, &k.RevokedReason, &k.RotatedFromID); err != nil {
			return nil, err
		}
		k.RegisteredAt = time.UnixMilli(reg).UTC()
		if rev.Valid {
			t := time.UnixMilli(rev.Int64).UTC()
			k.RevokedAt = &t
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func listOperatorKeysTx(ctx context.Context, tx *sql.Tx) ([]OperatorSigningKey, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,operator_label,pubkey_hex,status,registered_at,revoked_at,revoked_reason,rotated_from_id
		FROM operator_signing_keys ORDER BY registered_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []OperatorSigningKey
	for rows.Next() {
		var k OperatorSigningKey
		var reg int64
		var rev sql.NullInt64
		if err := rows.Scan(&k.ID, &k.OperatorLabel, &k.PubKeyHex, &k.Status, &reg, &rev, &k.RevokedReason, &k.RotatedFromID); err != nil {
			return nil, err
		}
		k.RegisteredAt = time.UnixMilli(reg).UTC()
		if rev.Valid {
			t := time.UnixMilli(rev.Int64).UTC()
			k.RevokedAt = &t
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// RotateOperatorKey rotates oldKeyID to a new strict Ed25519 key under an
// approved M-of-N (default 2-of-3) operator_key_rotate ceremony. The old key
// being rotated is excluded from counting toward its own rotation quorum, so
// any 2 surviving active operators can rotate an unavailable or compromised key.
func RotateOperatorKey(ctx context.Context, db *sql.DB, oldKeyID, newOperatorLabel, newPubKeyHex, reason string, ceremony *PortableRecoveryCeremony, now time.Time) (*OperatorSigningKey, error) {
	oldKeyID = strings.TrimSpace(oldKeyID)
	reason = strings.TrimSpace(reason)
	if oldKeyID == "" || reason == "" {
		return nil, errors.New("recoveryapp: old key id and reason are required for key rotation")
	}
	label, err := validateOperatorLabel(newOperatorLabel)
	if err != nil {
		return nil, err
	}
	if _, err := validateStrictPubKeyHex(newPubKeyHex); err != nil {
		return nil, err
	}
	if ceremony == nil {
		return nil, fmt.Errorf("%w: rotation requires a verified operator_key_rotate ceremony", ErrInsufficientQuorum)
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	keys, err := listOperatorKeysTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	var oldKey *OperatorSigningKey
	for i := range keys {
		if keys[i].ID == oldKeyID {
			oldKey = &keys[i]
			break
		}
	}
	if oldKey == nil {
		return nil, fmt.Errorf("%w: key %q not found", ErrUnknownOperatorKey, oldKeyID)
	}
	if oldKey.Status != KeyStatusActive {
		return nil, fmt.Errorf("%w: key %q is already revoked", ErrRevokedOperatorKey, oldKeyID)
	}

	binding := KeyRotationBinding(oldKeyID, newPubKeyHex)
	qv, err := VerifyCeremonyQuorum(ceremony, keys, VerifyCeremonyExpectation{
		AllowedOperations: []string{OpOperatorKeyRotate},
		BackupSHA256:      binding,
		MinQuorum:         DefaultRequiredQuorum,
		ExcludedPubKeys:   []string{oldKey.PubKeyHex},
		ExcludedKeyIDs:    []string{oldKey.ID},
	}, ts)
	if err != nil {
		return nil, err
	}

	if err := recordExecutedCeremonyTx(ctx, tx, ceremony, qv.VerifiedOperators, strings.Join(qv.VerifiedOperators, ","), ts); err != nil {
		return nil, err
	}

	res, err := tx.ExecContext(ctx, `UPDATE operator_signing_keys SET status = 'revoked', revoked_at = ?, revoked_reason = ? WHERE id = ? AND status = 'active'`,
		ts.UnixMilli(), reason, oldKeyID)
	if err != nil {
		return nil, fmt.Errorf("recoveryapp: revoke rotated key: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, errors.New("recoveryapp: old key could not be revoked (concurrent change or already revoked)")
	}

	newIDStr, err := newID("opk")
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO operator_signing_keys(id,operator_label,pubkey_hex,status,registered_at,revoked_at,revoked_reason,rotated_from_id)
		VALUES (?,?,?,'active',?,NULL,'',?)`, newIDStr, label, newPubKeyHex, ts.UnixMilli(), oldKeyID); err != nil {
		return nil, fmt.Errorf("recoveryapp: insert rotated key: %w", err)
	}

	if err := appendPlatformAuditTx(ctx, tx, strings.Join(qv.VerifiedOperators, ","), "operator.key_rotated", "operator_signing_key", newIDStr,
		reason,
		map[string]any{"old_key_id": oldKeyID, "old_operator_label": oldKey.OperatorLabel, "status": KeyStatusActive},
		map[string]any{"new_key_id": newIDStr, "operator_label": label, "rotated_from_id": oldKeyID, "ceremony_id": ceremony.Ceremony.ID, "quorum": len(qv.VerifiedOperators)},
		ts); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &OperatorSigningKey{
		ID:            newIDStr,
		OperatorLabel: label,
		PubKeyHex:     newPubKeyHex,
		Status:        KeyStatusActive,
		RegisteredAt:  ts,
		RotatedFromID: oldKeyID,
	}, nil
}

// RevokeOperatorKey revokes keyID (one-way active -> revoked) under an
// approved M-of-N (default 2-of-3) operator_key_revoke ceremony excluding the
// key being revoked from approving its own revocation.
func RevokeOperatorKey(ctx context.Context, db *sql.DB, keyID, reason string, ceremony *PortableRecoveryCeremony, now time.Time) error {
	keyID = strings.TrimSpace(keyID)
	reason = strings.TrimSpace(reason)
	if keyID == "" || reason == "" {
		return errors.New("recoveryapp: key id and reason are required for key revocation")
	}
	if ceremony == nil {
		return fmt.Errorf("%w: revocation requires a verified operator_key_revoke ceremony", ErrInsufficientQuorum)
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	keys, err := listOperatorKeysTx(ctx, tx)
	if err != nil {
		return err
	}
	var target *OperatorSigningKey
	for i := range keys {
		if keys[i].ID == keyID {
			target = &keys[i]
			break
		}
	}
	if target == nil {
		return fmt.Errorf("%w: key %q not found", ErrUnknownOperatorKey, keyID)
	}
	if target.Status != KeyStatusActive {
		return fmt.Errorf("%w: key %q is already revoked", ErrRevokedOperatorKey, keyID)
	}

	binding := KeyRevocationBinding(keyID)
	qv, err := VerifyCeremonyQuorum(ceremony, keys, VerifyCeremonyExpectation{
		AllowedOperations: []string{OpOperatorKeyRevoke},
		BackupSHA256:      binding,
		MinQuorum:         DefaultRequiredQuorum,
		ExcludedPubKeys:   []string{target.PubKeyHex},
		ExcludedKeyIDs:    []string{target.ID},
	}, ts)
	if err != nil {
		return err
	}

	if err := recordExecutedCeremonyTx(ctx, tx, ceremony, qv.VerifiedOperators, strings.Join(qv.VerifiedOperators, ","), ts); err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx, `UPDATE operator_signing_keys SET status = 'revoked', revoked_at = ?, revoked_reason = ? WHERE id = ? AND status = 'active'`,
		ts.UnixMilli(), reason, keyID)
	if err != nil {
		return fmt.Errorf("recoveryapp: revoke operator key: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("recoveryapp: key could not be revoked (already revoked)")
	}
	if err := appendPlatformAuditTx(ctx, tx, strings.Join(qv.VerifiedOperators, ","), "operator.key_revoked", "operator_signing_key", keyID,
		reason,
		map[string]any{"operator_label": target.OperatorLabel, "status": KeyStatusActive},
		map[string]any{"operator_label": target.OperatorLabel, "status": KeyStatusRevoked, "ceremony_id": ceremony.Ceremony.ID, "quorum": len(qv.VerifiedOperators)},
		ts); err != nil {
		return err
	}
	return tx.Commit()
}

// ProposeRecoveryCeremony constructs a validated RecoveryCeremony. When db is
// non-nil, it persists the ceremony and appends a hash-chained audit event; when
// db is nil, it returns an offline ceremony suitable for portable JSON signing.
func ProposeRecoveryCeremony(ctx context.Context, db *sql.DB, in ProposeCeremonyInput, now time.Time) (*RecoveryCeremony, error) {
	if !ValidCeremonyOperation(in.Operation) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidOperation, in.Operation)
	}
	quorum := in.RequiredQuorum
	if quorum == 0 {
		quorum = DefaultRequiredQuorum
	}
	if quorum < 2 {
		return nil, fmt.Errorf("%w: got %d", ErrInvalidQuorum, quorum)
	}
	targetDBID := strings.TrimSpace(in.TargetDBID)
	reason := strings.TrimSpace(in.Reason)
	proposedBy, err := validateOperatorLabel(in.ProposedBy)
	if err != nil {
		return nil, err
	}
	if targetDBID == "" {
		return nil, errors.New("recoveryapp: target_db_id is required")
	}
	if reason == "" {
		return nil, errors.New("recoveryapp: reason is required")
	}
	backupSHA := strings.TrimSpace(in.BackupSHA256)
	if backupSHA == "" {
		return nil, fmt.Errorf("%w: backup_sha256 (or key-operation binding digest) is required", ErrInvalidHexField)
	}
	if !statecommit.IsLowerHex64(backupSHA) {
		return nil, fmt.Errorf("%w: backup_sha256 must be 64 lowercase hex characters", ErrInvalidHexField)
	}
	expectedRoot := strings.TrimSpace(in.ExpectedCheckpointRoot)
	if expectedRoot != "" && !statecommit.IsLowerHex64(expectedRoot) {
		return nil, fmt.Errorf("%w: expected_checkpoint_root must be 64 lowercase hex characters", ErrInvalidHexField)
	}

	ttl := in.TTL
	if ttl == 0 {
		ttl = DefaultCeremonyTTL
	}
	if ttl <= 0 || ttl > MaxCeremonyTTL {
		return nil, fmt.Errorf("recoveryapp: ceremony TTL %s must be between 1ms and %s", ttl, MaxCeremonyTTL)
	}

	nonce := strings.TrimSpace(in.NonceHex)
	if nonce == "" {
		var nb [16]byte
		if _, err := rand.Read(nb[:]); err != nil {
			return nil, fmt.Errorf("recoveryapp: generate nonce: %w", err)
		}
		nonce = hex.EncodeToString(nb[:])
	} else if !isLowerHexLen(nonce, 32) {
		return nil, fmt.Errorf("%w: nonce_hex must be 32 lowercase hex characters", ErrInvalidHexField)
	}

	id := strings.TrimSpace(in.ID)
	if id == "" {
		id, err = newID("cer")
		if err != nil {
			return nil, err
		}
	}

	created := time.UnixMilli(now.UTC().UnixMilli()).UTC()
	expires := time.UnixMilli(created.Add(ttl).UnixMilli()).UTC()
	if !expires.After(created) {
		return nil, errors.New("recoveryapp: expires_at must be after created_at")
	}

	cer := &RecoveryCeremony{
		ID:                     id,
		Operation:              in.Operation,
		BackupSHA256:           backupSHA,
		TargetDBID:             targetDBID,
		ExpectedCheckpointRoot: expectedRoot,
		RequiredQuorum:         quorum,
		NonceHex:               nonce,
		Status:                 CeremonyPending,
		Reason:                 reason,
		ProposedBy:             proposedBy,
		CreatedAt:              created,
		ExpiresAt:              expires,
	}

	if db == nil {
		return cer, nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_ceremonies(
		id,operation,backup_sha256,target_db_id,expected_checkpoint_root,required_quorum,
		nonce_hex,status,reason,proposed_by,created_at,expires_at,executed_at,executed_by)
		VALUES (?,?,?,?,?,?,?,'pending',?,?,?,?,NULL,'')`,
		cer.ID, cer.Operation, cer.BackupSHA256, cer.TargetDBID, cer.ExpectedCheckpointRoot,
		cer.RequiredQuorum, cer.NonceHex, cer.Reason, cer.ProposedBy,
		cer.CreatedAt.UnixMilli(), cer.ExpiresAt.UnixMilli()); err != nil {
		return nil, fmt.Errorf("recoveryapp: insert recovery ceremony: %w", err)
	}
	if err := appendPlatformAuditTx(ctx, tx, cer.ProposedBy, "recovery.ceremony_proposed", "recovery_ceremony", cer.ID,
		cer.Reason, nil, map[string]any{
			"operation":       cer.Operation,
			"target_db_id":    cer.TargetDBID,
			"backup_sha256":   cer.BackupSHA256,
			"required_quorum": cer.RequiredQuorum,
			"expires_at_ms":   cer.ExpiresAt.UnixMilli(),
		}, created); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return cer, nil
}

// SignRecoveryApproval signs the canonical ceremony payload using strict RFC
// 8032 Ed25519 and verifies the resulting signature before returning.
func SignRecoveryApproval(ceremony RecoveryCeremony, operatorLabel string, priv ed25519.PrivateKey, now time.Time) (*RecoveryApproval, error) {
	label, err := validateOperatorLabel(operatorLabel)
	if err != nil {
		return nil, err
	}
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("recoveryapp: invalid Ed25519 private key length")
	}
	pubRaw := priv.Public().(ed25519.PublicKey)
	pub, err := statecommit.ParseEd25519PublicKey(pubRaw)
	if err != nil {
		return nil, err
	}
	msg := CanonicalCeremonyBytes(ceremony.Payload())
	sig := ed25519.Sign(priv, msg)
	if err := statecommit.VerifyStrict(pub, msg, sig); err != nil {
		return nil, err
	}
	id, err := newID("apr")
	if err != nil {
		return nil, err
	}
	return &RecoveryApproval{
		ID:            id,
		CeremonyID:    ceremony.ID,
		OperatorLabel: label,
		PubKeyHex:     pub.Hex(),
		SignatureHex:  hex.EncodeToString(sig),
		ApprovedAt:    time.UnixMilli(now.UTC().UnixMilli()).UTC(),
	}, nil
}

func scanCeremony(scan func(dest ...any) error) (RecoveryCeremony, error) {
	var c RecoveryCeremony
	var created, expires int64
	var executed sql.NullInt64
	if err := scan(&c.ID, &c.Operation, &c.BackupSHA256, &c.TargetDBID, &c.ExpectedCheckpointRoot,
		&c.RequiredQuorum, &c.NonceHex, &c.Status, &c.Reason, &c.ProposedBy,
		&created, &expires, &executed, &c.ExecutedBy); err != nil {
		return c, err
	}
	c.CreatedAt = time.UnixMilli(created).UTC()
	c.ExpiresAt = time.UnixMilli(expires).UTC()
	if executed.Valid {
		t := time.UnixMilli(executed.Int64).UTC()
		c.ExecutedAt = &t
	}
	return c, nil
}

func loadCeremonyTx(ctx context.Context, tx *sql.Tx, ceremonyID string) (RecoveryCeremony, error) {
	row := tx.QueryRowContext(ctx, `SELECT id,operation,backup_sha256,target_db_id,expected_checkpoint_root,
		required_quorum,nonce_hex,status,reason,proposed_by,created_at,expires_at,executed_at,executed_by
		FROM recovery_ceremonies WHERE id = ?`, ceremonyID)
	return scanCeremony(row.Scan)
}

func listApprovalsTx(ctx context.Context, tx *sql.Tx, ceremonyID string) ([]RecoveryApproval, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,ceremony_id,operator_label,pubkey_hex,signature_hex,approved_at
		FROM recovery_ceremony_approvals WHERE ceremony_id = ? ORDER BY approved_at ASC, id ASC`, ceremonyID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []RecoveryApproval
	for rows.Next() {
		var a RecoveryApproval
		var at int64
		if err := rows.Scan(&a.ID, &a.CeremonyID, &a.OperatorLabel, &a.PubKeyHex, &a.SignatureHex, &at); err != nil {
			return nil, err
		}
		a.ApprovedAt = time.UnixMilli(at).UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

// VerifyAndRecordApproval strictly verifies an operator's Ed25519 approval
// against the ceremony's canonical payload and the DB's active operator key
// registry, records it append-only, and transitions pending -> approved once
// valid distinct approvals reach required_quorum.
func VerifyAndRecordApproval(ctx context.Context, db *sql.DB, ceremonyID string, approval RecoveryApproval, now time.Time) (*RecoveryCeremony, error) {
	ceremonyID = strings.TrimSpace(ceremonyID)
	if ceremonyID == "" {
		return nil, errors.New("recoveryapp: ceremony_id is required")
	}
	label, err := validateOperatorLabel(approval.OperatorLabel)
	if err != nil {
		return nil, err
	}
	pub, err := validateStrictPubKeyHex(approval.PubKeyHex)
	if err != nil {
		return nil, err
	}
	sig, err := statecommit.DecodeStrictLowerHex(approval.SignatureHex, ed25519.SignatureSize)
	if err != nil {
		return nil, statecommit.ErrInvalidSignatureEncoding
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	cer, err := loadCeremonyTx(ctx, tx, ceremonyID)
	if err != nil {
		return nil, fmt.Errorf("recoveryapp: load ceremony %q: %w", ceremonyID, err)
	}
	if cer.Status != CeremonyPending && cer.Status != CeremonyApproved {
		return nil, fmt.Errorf("%w: status is %q", ErrCeremonyNotExecutable, cer.Status)
	}
	if ts.UnixMilli() >= cer.ExpiresAt.UnixMilli() {
		_, _ = tx.ExecContext(ctx, `UPDATE recovery_ceremonies SET status = 'expired' WHERE id = ? AND status IN ('pending','approved')`, ceremonyID)
		_ = tx.Commit()
		return nil, ErrCeremonyExpired
	}
	if approval.CeremonyID != "" && approval.CeremonyID != ceremonyID {
		return nil, fmt.Errorf("%w: approval bound to %q, expected %q", ErrCeremonyMismatch, approval.CeremonyID, ceremonyID)
	}

	keys, err := listOperatorKeysTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	matchedKey, err := lookupActiveKey(keys, label, approval.PubKeyHex)
	if err != nil {
		return nil, err
	}

	msg := CanonicalCeremonyBytes(cer.Payload())
	if err := statecommit.VerifyStrict(pub, msg, sig); err != nil {
		return nil, err
	}

	existing, err := listApprovalsTx(ctx, tx, ceremonyID)
	if err != nil {
		return nil, err
	}
	for _, e := range existing {
		if e.OperatorLabel == matchedKey.OperatorLabel || e.PubKeyHex == approval.PubKeyHex {
			return nil, fmt.Errorf("%w: operator %q already approved ceremony %q", ErrDuplicateApproval, matchedKey.OperatorLabel, ceremonyID)
		}
	}

	appID := strings.TrimSpace(approval.ID)
	if appID == "" {
		appID, err = newID("apr")
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_ceremony_approvals(id,ceremony_id,operator_label,pubkey_hex,signature_hex,approved_at)
		VALUES (?,?,?,?,?,?)`, appID, ceremonyID, matchedKey.OperatorLabel, approval.PubKeyHex, approval.SignatureHex, ts.UnixMilli()); err != nil {
		return nil, fmt.Errorf("recoveryapp: insert approval: %w", err)
	}

	newCount := len(existing) + 1
	prevStatus := cer.Status
	if cer.Status == CeremonyPending && newCount >= cer.RequiredQuorum {
		if _, err := tx.ExecContext(ctx, `UPDATE recovery_ceremonies SET status = 'approved' WHERE id = ? AND status = 'pending'`, ceremonyID); err != nil {
			return nil, err
		}
		cer.Status = CeremonyApproved
	}

	if err := appendPlatformAuditTx(ctx, tx, matchedKey.OperatorLabel, "recovery.ceremony_approved", "recovery_ceremony", ceremonyID,
		"cryptographic Ed25519 approval recorded",
		map[string]any{"status": prevStatus, "approvals": len(existing)},
		map[string]any{"status": cer.Status, "approvals": newCount, "required_quorum": cer.RequiredQuorum, "pubkey_hex": approval.PubKeyHex},
		ts); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &cer, nil
}

func lookupActiveKey(keys []OperatorSigningKey, label, pubKeyHex string) (*OperatorSigningKey, error) {
	var found *OperatorSigningKey
	for i := range keys {
		if keys[i].PubKeyHex == pubKeyHex {
			if keys[i].Status != KeyStatusActive {
				return nil, fmt.Errorf("%w: %s", ErrRevokedOperatorKey, keys[i].OperatorLabel)
			}
			if keys[i].OperatorLabel != label {
				return nil, fmt.Errorf("%w: operator label %q does not match registered label %q for pubkey", ErrUnknownOperatorKey, label, keys[i].OperatorLabel)
			}
			if found != nil {
				return nil, fmt.Errorf("%w: duplicate active key entry for pubkey", ErrDuplicateApproval)
			}
			found = &keys[i]
		}
	}
	if found == nil {
		return nil, fmt.Errorf("%w: operator %q pubkey not registered as active", ErrUnknownOperatorKey, label)
	}
	return found, nil
}

// VerifyCeremonyQuorum performs fail-closed offline verification of a portable
// recovery ceremony bundle against trusted operator signing keys.
func VerifyCeremonyQuorum(bundle *PortableRecoveryCeremony, keys []OperatorSigningKey, expected VerifyCeremonyExpectation, now time.Time) (*QuorumVerificationResult, error) {
	if bundle == nil {
		return nil, fmt.Errorf("%w: ceremony bundle is nil", ErrInsufficientQuorum)
	}
	cer := bundle.Ceremony
	if cer.ID == "" {
		return nil, errors.New("recoveryapp: ceremony id is empty")
	}
	if !ValidCeremonyOperation(cer.Operation) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidOperation, cer.Operation)
	}
	if cer.RequiredQuorum < 2 {
		return nil, fmt.Errorf("%w: got %d", ErrInvalidQuorum, cer.RequiredQuorum)
	}
	if expected.MinQuorum > 0 && cer.RequiredQuorum < expected.MinQuorum {
		return nil, fmt.Errorf("%w: ceremony quorum %d below required minimum %d", ErrInvalidQuorum, cer.RequiredQuorum, expected.MinQuorum)
	}
	if cer.TargetDBID == "" {
		return nil, errors.New("recoveryapp: ceremony target_db_id is empty")
	}
	if !isLowerHexLen(cer.NonceHex, 32) {
		return nil, fmt.Errorf("%w: ceremony nonce_hex must be 32 lowercase hex characters", ErrInvalidHexField)
	}
	if cer.BackupSHA256 != "" && !statecommit.IsLowerHex64(cer.BackupSHA256) {
		return nil, fmt.Errorf("%w: ceremony backup_sha256 must be 64 lowercase hex characters", ErrInvalidHexField)
	}
	if cer.ExpectedCheckpointRoot != "" && !statecommit.IsLowerHex64(cer.ExpectedCheckpointRoot) {
		return nil, fmt.Errorf("%w: ceremony expected_checkpoint_root must be 64 lowercase hex characters", ErrInvalidHexField)
	}
	if !cer.ExpiresAt.After(cer.CreatedAt) {
		return nil, errors.New("recoveryapp: ceremony expires_at must be after created_at")
	}
	if cer.Status == CeremonyExecuted || cer.Status == CeremonyCancelled || cer.Status == CeremonyExpired {
		return nil, fmt.Errorf("%w: status is %q", ErrCeremonyNotExecutable, cer.Status)
	}
	if now.UTC().UnixMilli() >= cer.ExpiresAt.UTC().UnixMilli() {
		return nil, ErrCeremonyExpired
	}

	if len(expected.AllowedOperations) > 0 {
		allowed := false
		for _, op := range expected.AllowedOperations {
			if cer.Operation == op {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, fmt.Errorf("%w: operation %q not permitted", ErrCeremonyMismatch, cer.Operation)
		}
	}
	if expected.TargetDBID != "" && cer.TargetDBID != expected.TargetDBID {
		return nil, fmt.Errorf("%w: target_db_id %q != expected %q", ErrCeremonyMismatch, cer.TargetDBID, expected.TargetDBID)
	}
	if expected.BackupSHA256 != "" && !statecommit.EqualHexDigestConstantTime(cer.BackupSHA256, expected.BackupSHA256) {
		return nil, fmt.Errorf("%w: backup_sha256 mismatch", ErrCeremonyMismatch)
	}
	if expected.ExpectedCheckpointRoot != "" && !statecommit.EqualHexDigestConstantTime(cer.ExpectedCheckpointRoot, expected.ExpectedCheckpointRoot) {
		return nil, fmt.Errorf("%w: expected_checkpoint_root mismatch", ErrCeremonyMismatch)
	}

	// Count active keys and reject duplicate active public keys across labels.
	activeKeys := 0
	seenActivePub := map[string]string{}
	seenActiveLabel := map[string]string{}
	for _, k := range keys {
		if k.Status != KeyStatusActive {
			continue
		}
		if _, err := validateStrictPubKeyHex(k.PubKeyHex); err != nil {
			return nil, fmt.Errorf("trusted key %q: %w", k.OperatorLabel, err)
		}
		if prev, dup := seenActivePub[k.PubKeyHex]; dup {
			return nil, fmt.Errorf("%w: active pubkey duplicated across %q and %q", ErrDuplicateApproval, prev, k.OperatorLabel)
		}
		seenActivePub[k.PubKeyHex] = k.OperatorLabel
		seenActiveLabel[k.OperatorLabel] = k.PubKeyHex
		activeKeys++
	}

	excludedPubs := make(map[string]struct{}, len(expected.ExcludedPubKeys))
	for _, p := range expected.ExcludedPubKeys {
		excludedPubs[p] = struct{}{}
	}
	excludedIDs := make(map[string]struct{}, len(expected.ExcludedKeyIDs))
	for _, id := range expected.ExcludedKeyIDs {
		excludedIDs[id] = struct{}{}
	}

	msg := CanonicalCeremonyBytes(cer.Payload())
	seenOp := map[string]struct{}{}
	seenPub := map[string]struct{}{}
	verifiedOps := make([]string, 0, len(bundle.Approvals))
	verifiedPubs := make([]string, 0, len(bundle.Approvals))

	for _, app := range bundle.Approvals {
		if app.CeremonyID != "" && app.CeremonyID != cer.ID {
			return nil, fmt.Errorf("%w: approval bound to %q, ceremony is %q", ErrCeremonyMismatch, app.CeremonyID, cer.ID)
		}
		label, err := validateOperatorLabel(app.OperatorLabel)
		if err != nil {
			return nil, err
		}
		pub, err := validateStrictPubKeyHex(app.PubKeyHex)
		if err != nil {
			return nil, fmt.Errorf("operator %q: %w", label, err)
		}
		sig, err := statecommit.DecodeStrictLowerHex(app.SignatureHex, ed25519.SignatureSize)
		if err != nil {
			return nil, fmt.Errorf("operator %q: %w", label, statecommit.ErrInvalidSignatureEncoding)
		}
		if _, dup := seenOp[label]; dup {
			return nil, fmt.Errorf("%w: duplicate operator_label %q", ErrDuplicateApproval, label)
		}
		if _, dup := seenPub[app.PubKeyHex]; dup {
			return nil, fmt.Errorf("%w: duplicate pubkey_hex for operator %q", ErrDuplicateApproval, label)
		}
		seenOp[label] = struct{}{}
		seenPub[app.PubKeyHex] = struct{}{}

		matchedKey, err := lookupActiveKey(keys, label, app.PubKeyHex)
		if err != nil {
			return nil, err
		}
		if _, ex := excludedPubs[matchedKey.PubKeyHex]; ex {
			return nil, fmt.Errorf("%w: %s", ErrExcludedOperatorKey, matchedKey.OperatorLabel)
		}
		if _, ex := excludedIDs[matchedKey.ID]; ex {
			return nil, fmt.Errorf("%w: key %s", ErrExcludedOperatorKey, matchedKey.ID)
		}
		if err := statecommit.VerifyStrict(pub, msg, sig); err != nil {
			return nil, fmt.Errorf("operator %q: %w", matchedKey.OperatorLabel, err)
		}
		verifiedOps = append(verifiedOps, matchedKey.OperatorLabel)
		verifiedPubs = append(verifiedPubs, matchedKey.PubKeyHex)
	}

	if len(verifiedOps) < cer.RequiredQuorum {
		return nil, fmt.Errorf("%w: verified %d, required %d", ErrInsufficientQuorum, len(verifiedOps), cer.RequiredQuorum)
	}
	return &QuorumVerificationResult{
		CeremonyID:        cer.ID,
		Operation:         cer.Operation,
		TargetDBID:        cer.TargetDBID,
		BackupSHA256:      cer.BackupSHA256,
		NonceHex:          cer.NonceHex,
		RequiredQuorum:    cer.RequiredQuorum,
		VerifiedOperators: verifiedOps,
		VerifiedPubKeys:   verifiedPubs,
		ActiveKeyCount:    activeKeys,
	}, nil
}

// MarkCeremonyExecuted re-verifies quorum and expiry under a write transaction
// and transitions ceremonyID to status='executed'.
func MarkCeremonyExecuted(ctx context.Context, db *sql.DB, ceremonyID, executedBy string, now time.Time) error {
	ceremonyID = strings.TrimSpace(ceremonyID)
	executedBy = strings.TrimSpace(executedBy)
	if ceremonyID == "" || executedBy == "" {
		return errors.New("recoveryapp: ceremony_id and executed_by are required")
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	cer, err := loadCeremonyTx(ctx, tx, ceremonyID)
	if err != nil {
		return err
	}
	if cer.Status != CeremonyApproved {
		return fmt.Errorf("%w: ceremony %q status is %q (want approved)", ErrCeremonyNotExecutable, ceremonyID, cer.Status)
	}
	approvals, err := listApprovalsTx(ctx, tx, ceremonyID)
	if err != nil {
		return err
	}
	keys, err := listOperatorKeysTx(ctx, tx)
	if err != nil {
		return err
	}
	qv, err := VerifyCeremonyQuorum(&PortableRecoveryCeremony{
		Version:   PortableCeremonyVersion,
		Ceremony:  cer,
		Approvals: approvals,
	}, keys, VerifyCeremonyExpectation{MinQuorum: DefaultRequiredQuorum}, ts)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE recovery_ceremonies SET status = 'executed', executed_at = ?, executed_by = ? WHERE id = ? AND status = 'approved'`,
		ts.UnixMilli(), executedBy, ceremonyID); err != nil {
		return err
	}
	if err := appendPlatformAuditTx(ctx, tx, executedBy, "recovery.ceremony_executed", "recovery_ceremony", ceremonyID,
		cer.Reason,
		map[string]any{"status": CeremonyApproved},
		map[string]any{"status": CeremonyExecuted, "executed_by": executedBy, "verified_operators": qv.VerifiedOperators},
		ts); err != nil {
		return err
	}
	return tx.Commit()
}

// recordExecutedCeremonyTx persists an offline ceremony (if not already present)
// or verifies an existing DB ceremony matches identically, then marks it executed
// inside tx so nonce_hex enforces single-use replay protection.
func recordExecutedCeremonyTx(ctx context.Context, tx *sql.Tx, bundle *PortableRecoveryCeremony, verifiedOps []string, executedBy string, ts time.Time) error {
	cer := bundle.Ceremony
	existing, err := loadCeremonyTx(ctx, tx, cer.ID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_ceremonies(
			id,operation,backup_sha256,target_db_id,expected_checkpoint_root,required_quorum,
			nonce_hex,status,reason,proposed_by,created_at,expires_at,executed_at,executed_by)
			VALUES (?,?,?,?,?,?,?,'executed',?,?,?,?,?,?)`,
			cer.ID, cer.Operation, cer.BackupSHA256, cer.TargetDBID, cer.ExpectedCheckpointRoot,
			cer.RequiredQuorum, cer.NonceHex, cer.Reason, cer.ProposedBy,
			cer.CreatedAt.UTC().UnixMilli(), cer.ExpiresAt.UTC().UnixMilli(), ts.UnixMilli(), executedBy); err != nil {
			return fmt.Errorf("recoveryapp: record executed ceremony (possible nonce replay): %w", err)
		}
		for _, a := range bundle.Approvals {
			aid := a.ID
			if aid == "" {
				aid, err = newID("apr")
				if err != nil {
					return err
				}
			}
			at := a.ApprovedAt
			if at.IsZero() {
				at = ts
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_ceremony_approvals(id,ceremony_id,operator_label,pubkey_hex,signature_hex,approved_at)
				VALUES (?,?,?,?,?,?)`, aid, cer.ID, a.OperatorLabel, a.PubKeyHex, a.SignatureHex, at.UTC().UnixMilli()); err != nil {
				return fmt.Errorf("recoveryapp: record ceremony approval: %w", err)
			}
		}
	case err != nil:
		return err
	default:
		if existing.Status == CeremonyExecuted || existing.Status == CeremonyCancelled || existing.Status == CeremonyExpired {
			return fmt.Errorf("%w: ceremony %q is already %q", ErrCeremonyNotExecutable, cer.ID, existing.Status)
		}
		if existing.Operation != cer.Operation || existing.BackupSHA256 != cer.BackupSHA256 ||
			existing.TargetDBID != cer.TargetDBID || existing.ExpectedCheckpointRoot != cer.ExpectedCheckpointRoot ||
			existing.RequiredQuorum != cer.RequiredQuorum || existing.NonceHex != cer.NonceHex ||
			existing.ExpiresAt.UTC().UnixMilli() != cer.ExpiresAt.UTC().UnixMilli() {
			return fmt.Errorf("%w: portable ceremony %q conflicts with stored database record", ErrCeremonyMismatch, cer.ID)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE recovery_ceremonies SET status = 'executed', executed_at = ?, executed_by = ? WHERE id = ? AND status IN ('pending','approved')`,
			ts.UnixMilli(), executedBy, cer.ID); err != nil {
			return err
		}
		existingApps, err := listApprovalsTx(ctx, tx, cer.ID)
		if err != nil {
			return err
		}
		havePub := map[string]bool{}
		for _, ea := range existingApps {
			havePub[ea.PubKeyHex] = true
		}
		for _, a := range bundle.Approvals {
			if havePub[a.PubKeyHex] {
				continue
			}
			aid := a.ID
			if aid == "" {
				aid, err = newID("apr")
				if err != nil {
					return err
				}
			}
			at := a.ApprovedAt
			if at.IsZero() {
				at = ts
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_ceremony_approvals(id,ceremony_id,operator_label,pubkey_hex,signature_hex,approved_at)
				VALUES (?,?,?,?,?,?)`, aid, cer.ID, a.OperatorLabel, a.PubKeyHex, a.SignatureHex, at.UTC().UnixMilli()); err != nil {
				return fmt.Errorf("recoveryapp: insert approval for existing ceremony: %w", err)
			}
		}
	}
	return appendPlatformAuditTx(ctx, tx, executedBy, "recovery.ceremony_executed", "recovery_ceremony", cer.ID,
		cer.Reason, nil, map[string]any{"operation": cer.Operation, "verified_operators": verifiedOps, "nonce_hex": cer.NonceHex}, ts)
}

// GetPortableCeremony loads a ceremony and its approvals from db.
func GetPortableCeremony(ctx context.Context, db *sql.DB, ceremonyID string) (*PortableRecoveryCeremony, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	cer, err := loadCeremonyTx(ctx, tx, ceremonyID)
	if err != nil {
		return nil, err
	}
	apps, err := listApprovalsTx(ctx, tx, ceremonyID)
	if err != nil {
		return nil, err
	}
	if apps == nil {
		apps = []RecoveryApproval{}
	}
	return &PortableRecoveryCeremony{
		Version:   PortableCeremonyVersion,
		Ceremony:  cer,
		Approvals: apps,
	}, nil
}

// ListRecoveryCeremonies returns ceremonies and their approvals from db.
func ListRecoveryCeremonies(ctx context.Context, db *sql.DB, status string, limit int) ([]PortableRecoveryCeremony, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT id,operation,backup_sha256,target_db_id,expected_checkpoint_root,
		required_quorum,nonce_hex,status,reason,proposed_by,created_at,expires_at,executed_at,executed_by
		FROM recovery_ceremonies`
	var args []any
	if status != "" {
		q += ` WHERE status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var cers []RecoveryCeremony
	for rows.Next() {
		c, err := scanCeremony(rows.Scan)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		cers = append(cers, c)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]PortableRecoveryCeremony, 0, len(cers))
	for _, c := range cers {
		arows, err := db.QueryContext(ctx, `SELECT id,ceremony_id,operator_label,pubkey_hex,signature_hex,approved_at
			FROM recovery_ceremony_approvals WHERE ceremony_id = ? ORDER BY approved_at ASC, id ASC`, c.ID)
		if err != nil {
			return nil, err
		}
		apps := []RecoveryApproval{}
		for arows.Next() {
			var a RecoveryApproval
			var at int64
			if err := arows.Scan(&a.ID, &a.CeremonyID, &a.OperatorLabel, &a.PubKeyHex, &a.SignatureHex, &at); err != nil {
				_ = arows.Close()
				return nil, err
			}
			a.ApprovedAt = time.UnixMilli(at).UTC()
			apps = append(apps, a)
		}
		if err := arows.Close(); err != nil {
			return nil, err
		}
		if err := arows.Err(); err != nil {
			return nil, err
		}
		out = append(out, PortableRecoveryCeremony{
			Version:   PortableCeremonyVersion,
			Ceremony:  c,
			Approvals: apps,
		})
	}
	return out, nil
}

// --- DB-path convenience wrappers so cmd/circula stays depguard-clean ---

// RegisterOperatorKeyAt opens dbPath via store.Open and registers an operator key.
func RegisterOperatorKeyAt(ctx context.Context, dbPath, operatorLabel, pubKeyHex string, now time.Time) (*OperatorSigningKey, error) {
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	return RegisterOperatorKey(ctx, st.DB(), operatorLabel, pubKeyHex, now)
}

// RotateOperatorKeyAt opens dbPath via store.Open and rotates an operator key.
func RotateOperatorKeyAt(ctx context.Context, dbPath, oldKeyID, newOperatorLabel, newPubKeyHex, reason string, ceremony *PortableRecoveryCeremony, now time.Time) (*OperatorSigningKey, error) {
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	return RotateOperatorKey(ctx, st.DB(), oldKeyID, newOperatorLabel, newPubKeyHex, reason, ceremony, now)
}

// RevokeOperatorKeyAt opens dbPath via store.Open and revokes an operator key.
func RevokeOperatorKeyAt(ctx context.Context, dbPath, keyID, reason string, ceremony *PortableRecoveryCeremony, now time.Time) error {
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	return RevokeOperatorKey(ctx, st.DB(), keyID, reason, ceremony, now)
}

// ListOperatorKeysAt reads operator_signing_keys from dbPath strictly read-only.
func ListOperatorKeysAt(ctx context.Context, dbPath string, activeOnly bool) ([]OperatorSigningKey, error) {
	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ro.Close() }()
	ok, err := ro.tableExists(ctx, "operator_signing_keys")
	if err != nil || !ok {
		return []OperatorSigningKey{}, err
	}
	// Release the single pinned connection (already PRAGMA query_only=ON on a
	// ?mode=ro handle) back to the 1-conn pool before querying ro.db.
	if err := ro.conn.Close(); err != nil {
		return nil, err
	}
	ro.conn = nil
	return ListOperatorKeys(ctx, ro.db, activeOnly)
}

// ProposeRecoveryCeremonyAt opens dbPath via store.Open and records a ceremony.
func ProposeRecoveryCeremonyAt(ctx context.Context, dbPath string, in ProposeCeremonyInput, now time.Time) (*RecoveryCeremony, error) {
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	return ProposeRecoveryCeremony(ctx, st.DB(), in, now)
}

// VerifyAndRecordApprovalAt opens dbPath via store.Open and records an approval.
func VerifyAndRecordApprovalAt(ctx context.Context, dbPath, ceremonyID string, approval RecoveryApproval, now time.Time) (*RecoveryCeremony, error) {
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	return VerifyAndRecordApproval(ctx, st.DB(), ceremonyID, approval, now)
}

// GetPortableCeremonyAt reads a ceremony bundle from dbPath strictly read-only.
func GetPortableCeremonyAt(ctx context.Context, dbPath, ceremonyID string) (*PortableRecoveryCeremony, error) {
	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ro.Close() }()
	if err := ro.conn.Close(); err != nil {
		return nil, err
	}
	ro.conn = nil
	return GetPortableCeremony(ctx, ro.db, ceremonyID)
}

// ListRecoveryCeremoniesAt reads ceremonies from dbPath strictly read-only.
func ListRecoveryCeremoniesAt(ctx context.Context, dbPath, status string, limit int) ([]PortableRecoveryCeremony, error) {
	ro, err := openReadOnlyDB(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ro.Close() }()
	ok, err := ro.tableExists(ctx, "recovery_ceremonies")
	if err != nil || !ok {
		return []PortableRecoveryCeremony{}, err
	}
	if err := ro.conn.Close(); err != nil {
		return nil, err
	}
	ro.conn = nil
	return ListRecoveryCeremonies(ctx, ro.db, status, limit)
}
