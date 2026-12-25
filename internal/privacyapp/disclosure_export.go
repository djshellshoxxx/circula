package privacyapp

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	// DefaultDisclosureTTL is the default validity window after issuance (or
	// after the delayed-disclosure release timestamp) when TTL is zero.
	DefaultDisclosureTTL = 24 * time.Hour

	// networkScopeDomainV1 domain-separates the 32-byte salt derived from
	// ScopeKey for deterministic NetworkCommitmentID computation.
	networkScopeDomainV1 = "circula.disclosure.netscope.v1\n"

	// instanceDigestDomainV1 domain-separates the non-identifying instance ID
	// folded into canonical StateCommitment roots.
	instanceDigestDomainV1 = "circula.instance.v1\n"
)

var (
	// ErrInvalidRequest indicates missing or malformed request arguments.
	ErrInvalidRequest = errors.New("privacyapp: invalid request")

	// ErrNotFound indicates a referenced network, member, trade, or audit event
	// does not exist in the target scope.
	ErrNotFound = errors.New("privacyapp: record not found")

	// ErrDisclosureDelayed indicates a bundle cannot be verified/released yet
	// because its signed delayed-disclosure embargo window has not elapsed.
	ErrDisclosureDelayed = errors.New("privacyapp: disclosure is delayed until embargo elapses")

	// ErrPurposeMismatch indicates a verified bundle's purpose did not match
	// the verifier's expected purpose.
	ErrPurposeMismatch = errors.New("privacyapp: disclosure purpose mismatch")
)

// AuthorizationError reports a fail-closed disclosure authorization refusal
// using only minimal-disclosure machine-readable codes.
type AuthorizationError struct {
	Decision disclosure.AuthorizationDecision
}

func (e *AuthorizationError) Error() string {
	return fmt.Sprintf("privacyapp: disclosure denied: %s", e.Decision.DenialCode)
}

// SelectiveExportRequest specifies inputs for ExportSelectiveDisclosure.
type SelectiveExportRequest struct {
	NetworkID       string
	Purpose         disclosure.DisclosurePurpose
	Audience        string
	RequestedFields []string
	ScopeKey        []byte
	TTL             time.Duration
	DelayWindow     time.Duration
	Nonce           string

	// Authorization context cross-checked fail-closed against live SQLite state.
	Authenticated            bool
	ActorRole                disclosure.ActorRole
	ActorMemberID            string
	ActorNetworkID           string
	ActorIsBreakGlass        bool
	MFACompliant             bool
	SubjectMemberID          string
	SubjectConsent           bool
	ConflictWithSubject      bool
	Reason                   string
	SecondaryApproverID      string
	SecondaryApproverTenured bool

	// Optional target record selectors (depending on Purpose).
	TradeID  string
	AuditID  string
	UnitCode string
}

// SelectiveExportResult contains the signed disclosure bundle and
// metadata-minimal audit receipt. It never contains unselected field values,
// unused salts, or raw member identifiers.
type SelectiveExportResult struct {
	Bundle              *disclosure.DisclosureBundle `json:"bundle"`
	DelayedUntilMs      int64                        `json:"delayed_until_ms,omitempty"`
	SubjectPseudonym    string                       `json:"subject_pseudonym,omitempty"`
	AuditLogID          string                       `json:"audit_log_id"`
	DisclosedFieldCount int                          `json:"disclosed_field_count"`
}

// VerifyExportOptions defines verifier expectations for
// VerifySelectiveDisclosureBundle.
type VerifyExportOptions struct {
	ExpectedPurpose             disclosure.DisclosurePurpose
	ExpectedAudience            string
	ExpectedNetworkCommitmentID string
	ExpectedIssuerID            string
	PublicKey                   [ed25519.PublicKeySize]byte
	DelayedUntilMs              int64
}

// NetworkCommitmentID derives a deterministic, blinded 64-hex network
// commitment identifier from networkID and scopeKey without revealing
// networkID directly.
func NetworkCommitmentID(networkID string, scopeKey []byte) (string, error) {
	if len(scopeKey) < disclosure.MinScopeKeySize || statecommit.IsAllZeroBytes(scopeKey) {
		return "", disclosure.ErrInvalidScopeKey
	}
	mac := hmac.New(sha256.New, scopeKey)
	mac.Write([]byte(networkScopeDomainV1))
	salt := mac.Sum(nil)
	defer clear(salt)
	return disclosure.BlindedScopeID(networkID, salt)
}

// ExportSelectiveDisclosure evaluates fail-closed authorization against live
// SQLite state, extracts only allowlisted fields, builds an RFC 6962 salted
// Merkle tree, signs a canonical circula.disclosure.v1 DisclosureBundle (with
// optional delayed-disclosure embargo bound into IssuedAtMs), and appends a
// metadata-minimal row to disclosure_audit_log.
func ExportSelectiveDisclosure(
	ctx context.Context,
	db *sql.DB,
	req SelectiveExportRequest,
	signer *disclosure.BundleSigner,
	now time.Time,
) (*SelectiveExportResult, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database handle", ErrInvalidRequest)
	}
	if signer == nil {
		return nil, fmt.Errorf("%w: nil bundle signer", ErrInvalidRequest)
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return nil, fmt.Errorf("%w: timestamp must be positive UTC", ErrInvalidRequest)
	}
	if req.DelayWindow < 0 {
		return nil, fmt.Errorf("%w: negative delay window", ErrInvalidRequest)
	}
	if req.TTL < 0 {
		return nil, fmt.Errorf("%w: negative TTL", ErrInvalidRequest)
	}
	ttl := req.TTL
	if ttl == 0 {
		ttl = DefaultDisclosureTTL
	}
	if len(req.ScopeKey) < disclosure.MinScopeKeySize || statecommit.IsAllZeroBytes(req.ScopeKey) {
		return nil, disclosure.ErrInvalidScopeKey
	}

	nonce := req.Nonce
	if nonce == "" {
		var err error
		nonce, err = generateNonce()
		if err != nil {
			return nil, err
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	authzReq, err := buildAuthzRequest(ctx, tx, req, nowMs, ttl, nonce)
	if err != nil {
		return nil, err
	}
	decision := disclosure.AuthorizeDisclosure(authzReq)
	if !decision.Allowed {
		return nil, &AuthorizationError{Decision: decision}
	}

	// Defense-in-depth validation against the global denylist and purpose allowlist.
	for _, field := range decision.AllowedFields {
		if err := disclosure.ValidateDisclosedField(req.Purpose, field); err != nil {
			return nil, err
		}
	}

	netCommitID, err := NetworkCommitmentID(req.NetworkID, req.ScopeKey)
	if err != nil {
		return nil, err
	}

	netState, err := computeNetworkStateSummary(ctx, tx, req.NetworkID, nowMs)
	if err != nil {
		return nil, err
	}

	candidates, subjectPseudonym, err := extractCandidateFields(ctx, tx, req, netCommitID, netState, nowMs)
	if err != nil {
		return nil, err
	}

	// Ensure every requested field is present in candidates.
	candidateSet := make(map[string]struct{}, len(candidates))
	for _, c := range candidates {
		if err := disclosure.ValidateDisclosedField(req.Purpose, c.Name); err != nil {
			return nil, err
		}
		candidateSet[c.Name] = struct{}{}
	}
	for _, f := range decision.AllowedFields {
		if _, ok := candidateSet[f]; !ok {
			return nil, fmt.Errorf("%w: field %q unavailable for target record", ErrInvalidRequest, f)
		}
	}

	// Attach fresh CSPRNG 32-byte non-zero salts to every committed leaf.
	for i := range candidates {
		salt, err := disclosure.GenerateSalt()
		if err != nil {
			return nil, err
		}
		candidates[i].Salt = salt
	}
	defer func() {
		for i := range candidates {
			clear(candidates[i].Salt)
		}
	}()

	tree, err := disclosure.BuildFieldTree(candidates)
	if err != nil {
		return nil, err
	}
	disclosed, err := tree.SelectDisclosedFields(req.Purpose, decision.AllowedFields)
	if err != nil {
		return nil, err
	}

	var delayedUntilMs int64
	bundleIssuedAtMs := nowMs
	if req.DelayWindow > 0 {
		delayMs := req.DelayWindow.Milliseconds()
		if delayMs <= 0 {
			return nil, fmt.Errorf("%w: delay window must be at least 1ms when positive", ErrInvalidRequest)
		}
		if nowMs > (1<<62)-delayMs {
			return nil, fmt.Errorf("%w: delay window overflow", ErrInvalidRequest)
		}
		delayedUntilMs = nowMs + delayMs
		// Cryptographically bind the embargo timestamp into the signed bundle's
		// IssuedAtMs field so neither sidecar tampering nor offline verifiers
		// can bypass delayed release.
		bundleIssuedAtMs = delayedUntilMs
	}
	ttlMs := ttl.Milliseconds()
	if ttlMs <= 0 || bundleIssuedAtMs > (1<<62)-ttlMs {
		return nil, fmt.Errorf("%w: validity window overflow", ErrInvalidRequest)
	}
	bundleExpiresAtMs := bundleIssuedAtMs + ttlMs

	unsigned := &disclosure.DisclosureBundle{
		SchemaVersion:       disclosure.ProtocolVersionV1,
		ProtocolVersion:     disclosure.ProtocolVersionV1,
		NetworkCommitmentID: netCommitID,
		Purpose:             req.Purpose,
		Audience:            req.Audience,
		IssuedAtMs:          bundleIssuedAtMs,
		ExpiresAtMs:         bundleExpiresAtMs,
		Nonce:               nonce,
		PublicContext: disclosure.PublicVerificationContext{
			ProtocolVersion:      disclosure.ProtocolVersionV1,
			NetworkCommitmentID:  netCommitID,
			LedgerSeq:            netState.ledgerSeq,
			AuditSeq:             netState.auditSeq,
			AuditHash:            netState.auditHash,
			StateRoot:            netState.stateRootHex,
			ConservationVerified: netState.netSumZero,
		},
		FieldsRoot:      tree.Root(),
		DisclosedFields: disclosed,
	}

	signed, err := signer.SignBundle(unsigned)
	if err != nil {
		return nil, err
	}

	// Self-verify before committing the audit record.
	if err := disclosure.VerifyBundle(signed, disclosure.VerifyBundleOptions{
		ExpectedAudience:            req.Audience,
		ExpectedNetworkCommitmentID: netCommitID,
		ExpectedIssuerID:            signer.IssuerID(),
		NowMs:                       bundleIssuedAtMs,
		PublicKey:                   signer.PublicKey(),
	}); err != nil {
		return nil, err
	}

	auditLogID, err := newRecordID()
	if err != nil {
		return nil, err
	}
	logPseudonym := subjectPseudonym
	if logPseudonym == "" {
		logPseudonym = netCommitID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO disclosure_audit_log (
			id, network_id, purpose, audience, subject_pseudonym,
			bundle_root_hex, disclosed_field_count, issuer_id, delayed_until, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		auditLogID,
		req.NetworkID,
		string(req.Purpose),
		req.Audience,
		logPseudonym,
		signed.FieldsRoot,
		len(signed.DisclosedFields),
		signed.IssuerID,
		delayedUntilMs,
		nowMs,
	); err != nil {
		return nil, fmt.Errorf("privacyapp: record disclosure audit log: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &SelectiveExportResult{
		Bundle:              signed,
		DelayedUntilMs:      delayedUntilMs,
		SubjectPseudonym:    subjectPseudonym,
		AuditLogID:          auditLogID,
		DisclosedFieldCount: len(signed.DisclosedFields),
	}, nil
}

// VerifySelectiveDisclosureBundle verifies a disclosure bundle offline with
// zero database access: checks expected purpose, delayed-disclosure embargo
// timestamp, strict Ed25519 signature, forbidden-field absence, purpose
// allowlist, salted commitments, and RFC 6962 field inclusion proofs.
func VerifySelectiveDisclosureBundle(bundle *disclosure.DisclosureBundle, opts VerifyExportOptions, now time.Time) error {
	if bundle == nil {
		return disclosure.ErrInvalidBundle
	}
	nowMs := now.UTC().UnixMilli()
	if nowMs <= 0 {
		return fmt.Errorf("%w: verification timestamp must be positive UTC", ErrInvalidRequest)
	}
	if opts.ExpectedPurpose != "" {
		if !opts.ExpectedPurpose.Valid() || !statecommit.ConstantTimeEqualStrings(string(bundle.Purpose), string(opts.ExpectedPurpose)) {
			return ErrPurposeMismatch
		}
	}
	if opts.DelayedUntilMs < 0 {
		return fmt.Errorf("%w: negative delayed_until_ms", ErrInvalidRequest)
	}
	if opts.DelayedUntilMs > 0 && nowMs < opts.DelayedUntilMs {
		return fmt.Errorf("%w: release at %d", ErrDisclosureDelayed, opts.DelayedUntilMs)
	}
	if bundle.IssuedAtMs > 0 && nowMs < bundle.IssuedAtMs {
		return fmt.Errorf("%w: %w", ErrDisclosureDelayed, disclosure.ErrBundleNotYetValid)
	}

	return disclosure.VerifyBundle(bundle, disclosure.VerifyBundleOptions{
		ExpectedAudience:            opts.ExpectedAudience,
		ExpectedNetworkCommitmentID: opts.ExpectedNetworkCommitmentID,
		ExpectedIssuerID:            opts.ExpectedIssuerID,
		NowMs:                       nowMs,
		PublicKey:                   opts.PublicKey,
	})
}

type actorDBState struct {
	exists            bool
	networkID         string
	status            disclosure.MembershipStatus
	mustChangePass    bool
	mfaEnabled        bool
	isBreakGlass      bool
	hasAdminRole      bool
	hasReviewerRole   bool
	hasConflictOnItem bool
}

func resolveActorDBState(ctx context.Context, tx *sql.Tx, networkID, memberID, tradeID string, nowMs int64) (actorDBState, error) {
	var st actorDBState
	var rawStatus string
	var mustChange int
	var erasedID sql.NullString
	var mfaEnabled sql.NullInt64

	err := tx.QueryRowContext(ctx, `
		SELECT m.network_id, m.status, p.must_change_password, me.member_id, pm.enabled
		FROM members m
		JOIN persons p ON p.id = m.person_id
		LEFT JOIN member_erasures me ON me.member_id = m.id
		LEFT JOIN person_mfa pm ON pm.person_id = p.id
		WHERE m.id = ?`, memberID).
		Scan(&st.networkID, &rawStatus, &mustChange, &erasedID, &mfaEnabled)
	if errors.Is(err, sql.ErrNoRows) {
		st.status = disclosure.StatusNonMember
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.exists = true
	st.mustChangePass = mustChange != 0
	st.mfaEnabled = mfaEnabled.Valid && mfaEnabled.Int64 != 0
	if erasedID.Valid {
		st.status = disclosure.StatusErased
	} else {
		switch rawStatus {
		case "active":
			st.status = disclosure.StatusActive
		case "pending":
			st.status = disclosure.StatusPending
		case "suspended":
			st.status = disclosure.StatusSuspended
		case "departed":
			st.status = disclosure.StatusDeparted
		default:
			st.status = disclosure.StatusNone
		}
	}

	// Check live break-glass grants for this member in the target network.
	var bgCount int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM break_glass_grants g
		JOIN break_glass_sessions s ON s.id = g.session_id
		WHERE g.member_id = ? AND g.network_id = ?
		  AND s.closed_at IS NULL AND s.expires_at > ?`,
		memberID, networkID, nowMs).Scan(&bgCount); err != nil {
		return st, err
	}
	st.isBreakGlass = bgCount > 0

	// Check active role assignments in the target network.
	rows, err := tx.QueryContext(ctx, `
		SELECT role FROM role_assignments
		WHERE member_id = ? AND network_id = ? AND revoked_at IS NULL`,
		memberID, networkID)
	if err != nil {
		return st, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var role string
		if err := rows.Scan(&role); err != nil {
			return st, err
		}
		switch role {
		case "admin":
			st.hasAdminRole = true
		case "reviewer":
			st.hasReviewerRole = true
		}
	}
	if err := rows.Err(); err != nil {
		return st, err
	}

	// Check conflict-of-interest on the target trade if specified.
	if tradeID != "" {
		var conflictCount int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(*)
			FROM transactions t
			LEFT JOIN accounts pa ON pa.id = t.payer_account_id
			LEFT JOIN accounts pb ON pb.id = t.payee_account_id
			LEFT JOIN disputes d ON d.network_id = t.network_id AND d.tx_id = t.id
			WHERE t.network_id = ? AND t.id = ?
			  AND (pa.member_id = ? OR pb.member_id = ? OR d.opened_by = ?)`,
			networkID, tradeID, memberID, memberID, memberID).Scan(&conflictCount); err != nil {
			return st, err
		}
		st.hasConflictOnItem = conflictCount > 0
	}

	return st, nil
}

func buildAuthzRequest(
	ctx context.Context,
	tx *sql.Tx,
	req SelectiveExportRequest,
	nowMs int64,
	ttl time.Duration,
	nonce string,
) (disclosure.DisclosureAuthzRequest, error) {
	actorNetworkID := req.ActorNetworkID
	actorRole := req.ActorRole
	actorStatus := disclosure.StatusNone
	actorIsBreakGlass := req.ActorIsBreakGlass
	actorMustChange := false
	mfaCompliant := false
	conflict := req.ConflictWithSubject

	if req.ActorMemberID != "" {
		st, err := resolveActorDBState(ctx, tx, req.NetworkID, req.ActorMemberID, req.TradeID, nowMs)
		if err != nil {
			return disclosure.DisclosureAuthzRequest{}, err
		}
		actorStatus = st.status
		actorMustChange = st.mustChangePass
		if st.isBreakGlass {
			actorIsBreakGlass = true
		}
		// Only substitute DB network when caller omitted it; never mask a cross-tenant mismatch.
		if actorNetworkID == "" && st.exists {
			actorNetworkID = st.networkID
		}
		// Verify privileged roles exist in live role_assignments (fail closed).
		switch actorRole {
		case disclosure.RoleNetworkAdministrator:
			if !st.hasAdminRole {
				actorRole = disclosure.RoleMember
			}
		case disclosure.RoleDisputeReviewer:
			if !st.hasReviewerRole {
				actorRole = disclosure.RoleMember
			}
		}
		// Require both caller claim and DB-enabled MFA for compliance disclosures.
		mfaCompliant = req.MFACompliant && st.mfaEnabled
		if st.hasConflictOnItem {
			conflict = true
		}
	}

	// Count live distinct active administrators for dual-control enforcement.
	var activeAdminCount int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT ra.member_id)
		FROM role_assignments ra
		JOIN members m ON m.id = ra.member_id AND m.network_id = ra.network_id
		LEFT JOIN member_erasures me ON me.member_id = m.id
		WHERE ra.network_id = ? AND ra.role = 'admin' AND ra.revoked_at IS NULL
		  AND m.status = 'active' AND me.member_id IS NULL`,
		req.NetworkID).Scan(&activeAdminCount); err != nil {
		return disclosure.DisclosureAuthzRequest{}, err
	}
	multiAdmin := activeAdminCount >= 2

	secondaryID := req.SecondaryApproverID
	secondaryTenured := req.SecondaryApproverTenured
	if multiAdmin && secondaryID != "" {
		sec, err := resolveActorDBState(ctx, tx, req.NetworkID, secondaryID, req.TradeID, nowMs)
		if err != nil {
			return disclosure.DisclosureAuthzRequest{}, err
		}
		if !sec.exists || sec.networkID != req.NetworkID || sec.status != disclosure.StatusActive ||
			!sec.hasAdminRole || sec.isBreakGlass || sec.mustChangePass || sec.hasConflictOnItem {
			secondaryID = ""
			secondaryTenured = false
		}
	}

	ttlMs := ttl.Milliseconds()
	if ttlMs <= 0 {
		ttlMs = DefaultDisclosureTTL.Milliseconds()
	}

	return disclosure.DisclosureAuthzRequest{
		Purpose:                  req.Purpose,
		NetworkID:                req.NetworkID,
		Audience:                 req.Audience,
		IssuedAtMs:               nowMs,
		ExpiresAtMs:              nowMs + ttlMs,
		NowMs:                    nowMs,
		Nonce:                    nonce,
		RequestedFields:          req.RequestedFields,
		Authenticated:            req.Authenticated,
		ActorRole:                actorRole,
		ActorStatus:              actorStatus,
		ActorMemberID:            req.ActorMemberID,
		ActorNetworkID:           actorNetworkID,
		ActorIsBreakGlass:        actorIsBreakGlass,
		ActorMustChangePassword:  actorMustChange,
		MFACompliant:             mfaCompliant,
		SubjectMemberID:          req.SubjectMemberID,
		SubjectConsent:           req.SubjectConsent,
		ConflictWithSubject:      conflict,
		Reason:                   req.Reason,
		MultiAdminNetwork:        multiAdmin,
		SecondaryApproverID:      secondaryID,
		SecondaryApproverTenured: secondaryTenured,
	}, nil
}

type networkPolicyMinimal struct {
	CurrencyName       string `json:"currency_name"`
	DefaultCreditLimit int64  `json:"default_credit_limit"`
}

func queryLatestNetworkPolicy(ctx context.Context, tx *sql.Tx, networkID string) (networkPolicyMinimal, error) {
	var raw string
	err := tx.QueryRowContext(ctx, `
		SELECT policy_json FROM network_policies
		WHERE network_id = ?
		ORDER BY version DESC LIMIT 1`, networkID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return networkPolicyMinimal{CurrencyName: "credit"}, nil
	}
	if err != nil {
		return networkPolicyMinimal{}, err
	}
	var pol networkPolicyMinimal
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		return networkPolicyMinimal{}, fmt.Errorf("privacyapp: decode network policy: %w", err)
	}
	if pol.CurrencyName == "" {
		pol.CurrencyName = "credit"
	}
	return pol, nil
}

type networkStateSummary struct {
	ledgerSeq          int64
	auditSeq           int64
	auditHash          string
	accountCount       int64
	entryCount         int64
	netSumZero         bool
	limitsVerified     bool
	auditChainVerified bool
	stateRootHex       string
	unitCode           string
	defaultCreditLimit int64
}

func computeNetworkStateSummary(ctx context.Context, tx *sql.Tx, networkID string, nowMs int64) (networkStateSummary, error) {
	var out networkStateSummary
	err := tx.QueryRowContext(ctx, `SELECT ledger_seq FROM networks WHERE id = ?`, networkID).Scan(&out.ledgerSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("%w: network", ErrNotFound)
	}
	if err != nil {
		return out, err
	}

	pol, err := queryLatestNetworkPolicy(ctx, tx, networkID)
	if err != nil {
		return out, err
	}
	out.unitCode = pol.CurrencyName
	out.defaultCreditLimit = pol.DefaultCreditLimit

	// Derive a non-identifying instance ID from the earliest audit event.
	instanceID := "circula-local"
	var firstAuditID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM audit_events ORDER BY occurred_at, network_id, seq LIMIT 1`).Scan(&firstAuditID)
	if err == nil {
		h := sha256.New()
		h.Write([]byte(instanceDigestDomainV1))
		h.Write([]byte(firstAuditID))
		instanceID = hex.EncodeToString(h.Sum(nil)[:8])
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}

	// Accounts: zero-sum conservation, limits check, and Merkle root.
	accRows, err := tx.QueryContext(ctx, `
		SELECT id, is_system, balance, limit_override, limit_override_until
		FROM accounts WHERE network_id = ? ORDER BY id`, networkID)
	if err != nil {
		return out, err
	}
	defer func() { _ = accRows.Close() }()

	total := new(big.Int)
	limitsOK := true
	var accLeaves [][32]byte
	for accRows.Next() {
		var id string
		var isSysInt int
		var bal int64
		var overrideLim, overrideUntil sql.NullInt64
		if err := accRows.Scan(&id, &isSysInt, &bal, &overrideLim, &overrideUntil); err != nil {
			return out, err
		}
		isSys := isSysInt != 0
		total.Add(total, big.NewInt(bal))
		if !isSys {
			effLim := computeEffectiveLimit(pol.DefaultCreditLimit, overrideLim, overrideUntil, nowMs)
			if big.NewInt(bal).Cmp(new(big.Int).Neg(big.NewInt(effLim))) < 0 {
				limitsOK = false
			}
		}
		accLeaves = append(accLeaves, statecommit.HashAccountLeaf(statecommit.AccountState{
			AccountID: id,
			IsSystem:  isSys,
			Balance:   bal,
		}))
	}
	if err := accRows.Err(); err != nil {
		return out, err
	}
	if err := accRows.Close(); err != nil {
		return out, err
	}
	out.accountCount = int64(len(accLeaves))
	out.netSumZero = total.Sign() == 0
	out.limitsVerified = limitsOK

	// Entries: Merkle root and count.
	entryRows, err := tx.QueryContext(ctx, `
		SELECT id, tx_id, account_id, ledger_seq, amount, posted_at
		FROM entries WHERE network_id = ? ORDER BY ledger_seq, id`, networkID)
	if err != nil {
		return out, err
	}
	defer func() { _ = entryRows.Close() }()

	var entryLeaves [][32]byte
	for entryRows.Next() {
		var e statecommit.EntryRecord
		if err := entryRows.Scan(&e.EntryID, &e.TxID, &e.AccountID, &e.LedgerSeq, &e.Amount, &e.PostedAtMs); err != nil {
			return out, err
		}
		entryLeaves = append(entryLeaves, statecommit.HashEntryLeaf(e))
	}
	if err := entryRows.Err(); err != nil {
		return out, err
	}
	if err := entryRows.Close(); err != nil {
		return out, err
	}
	out.entryCount = int64(len(entryLeaves))

	// Audit chain: continuity check, head comparison, and Merkle root.
	auditRows, err := tx.QueryContext(ctx, `
		SELECT seq, prev_hash, hash FROM audit_events
		WHERE network_id = ? ORDER BY seq`, networkID)
	if err != nil {
		return out, err
	}
	defer func() { _ = auditRows.Close() }()

	var auditLeaves [][32]byte
	auditOK := true
	expectedSeq := int64(1)
	expectedPrev := ""
	for auditRows.Next() {
		var seq int64
		var prevHash, hash string
		if err := auditRows.Scan(&seq, &prevHash, &hash); err != nil {
			return out, err
		}
		if seq != expectedSeq || !statecommit.ConstantTimeEqualStrings(prevHash, expectedPrev) || !statecommit.IsLowerHex64(hash) {
			auditOK = false
		}
		expectedSeq = seq + 1
		expectedPrev = hash
		out.auditSeq = seq
		out.auditHash = hash
		auditLeaves = append(auditLeaves, statecommit.HashAuditLeaf(statecommit.AuditAnchorPoint{
			Seq:  seq,
			Hash: hash,
		}))
	}
	if err := auditRows.Err(); err != nil {
		return out, err
	}
	if err := auditRows.Close(); err != nil {
		return out, err
	}

	// Cross-check against audit_heads when present.
	var headSeq int64
	var headHash string
	err = tx.QueryRowContext(ctx, `SELECT seq, hash FROM audit_heads WHERE network_id = ?`, networkID).Scan(&headSeq, &headHash)
	if err == nil {
		if headSeq != out.auditSeq || !statecommit.ConstantTimeEqualStrings(headHash, out.auditHash) {
			auditOK = false
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out.auditChainVerified = auditOK

	accRoot := statecommit.MerkleRoot(accLeaves)
	entryRoot := statecommit.MerkleRoot(entryLeaves)
	auditRoot := statecommit.MerkleRoot(auditLeaves)

	sc := statecommit.StateCommitment{
		ProtocolVersion: statecommit.ProtocolVersionV1,
		InstanceID:      instanceID,
		NetworkID:       networkID,
		LedgerSeq:       out.ledgerSeq,
		AuditSeq:        out.auditSeq,
		AuditHash:       out.auditHash,
		AccountCount:    out.accountCount,
		EntryCount:      out.entryCount,
		AccountsRoot:    hex.EncodeToString(accRoot[:]),
		EntriesRoot:     hex.EncodeToString(entryRoot[:]),
		AuditRoot:       hex.EncodeToString(auditRoot[:]),
	}
	out.stateRootHex = statecommit.ComputeCommitmentHash(sc)
	return out, nil
}

func computeEffectiveLimit(defaultLimit int64, override, overrideUntil sql.NullInt64, nowMs int64) int64 {
	if override.Valid && (!overrideUntil.Valid || overrideUntil.Int64 > nowMs) {
		return override.Int64
	}
	return defaultLimit
}

func extractCandidateFields(
	ctx context.Context,
	tx *sql.Tx,
	req SelectiveExportRequest,
	netCommitID string,
	state networkStateSummary,
	nowMs int64,
) ([]disclosure.FieldInput, string, error) {
	fieldMap := map[string]string{}
	var subjectPseudonym string

	addBalanceFields := func(memberID string, includeAsOf bool) error {
		var bal int64
		var overrideLim, overrideUntil sql.NullInt64
		err := tx.QueryRowContext(ctx, `
			SELECT balance, limit_override, limit_override_until
			FROM accounts WHERE network_id = ? AND member_id = ? AND is_system = 0`,
			req.NetworkID, memberID).Scan(&bal, &overrideLim, &overrideUntil)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: member account", ErrNotFound)
		}
		if err != nil {
			return err
		}
		effLim := computeEffectiveLimit(state.defaultCreditLimit, overrideLim, overrideUntil, nowMs)
		pseudo, err := disclosure.DeriveScopedPseudonym(req.ScopeKey, req.NetworkID, req.Audience, memberID)
		if err != nil {
			return err
		}
		subjectPseudonym = pseudo
		fieldMap["pseudonym"] = pseudo
		fieldMap["balance"] = strconv.FormatInt(bal, 10)
		fieldMap["effective_limit"] = strconv.FormatInt(effLim, 10)
		fieldMap["ledger_seq"] = strconv.FormatInt(state.ledgerSeq, 10)
		if includeAsOf {
			fieldMap["as_of_ms"] = strconv.FormatInt(nowMs, 10)
		}
		return nil
	}

	addTradeFields := func(tradeID, subjectMemberID string, includeCounterparty bool) error {
		if tradeID == "" {
			return fmt.Errorf("%w: trade ID required", ErrInvalidRequest)
		}
		var amount int64
		var status string
		var completedAt, ledgerSeq sql.NullInt64
		var payerMember, payeeMember sql.NullString
		var payerAcct, payeeAcct string
		err := tx.QueryRowContext(ctx, `
			SELECT t.amount, t.status, t.completed_at, t.ledger_seq,
			       t.payer_account_id, t.payee_account_id,
			       pa.member_id, pb.member_id
			FROM transactions t
			JOIN accounts pa ON pa.id = t.payer_account_id AND pa.network_id = t.network_id
			JOIN accounts pb ON pb.id = t.payee_account_id AND pb.network_id = t.network_id
			WHERE t.network_id = ? AND t.id = ?`,
			req.NetworkID, tradeID).
			Scan(&amount, &status, &completedAt, &ledgerSeq, &payerAcct, &payeeAcct, &payerMember, &payeeMember)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: trade", ErrNotFound)
		}
		if err != nil {
			return err
		}
		var counterpartySubject string
		switch {
		case subjectMemberID != "" && payerMember.Valid && payerMember.String == subjectMemberID:
			if payeeMember.Valid {
				counterpartySubject = payeeMember.String
			} else {
				counterpartySubject = "system:" + payeeAcct
			}
		case subjectMemberID != "" && payeeMember.Valid && payeeMember.String == subjectMemberID:
			if payerMember.Valid {
				counterpartySubject = payerMember.String
			} else {
				counterpartySubject = "system:" + payerAcct
			}
		default:
			return fmt.Errorf("%w: trade not associated with subject", ErrNotFound)
		}

		pseudo, err := disclosure.DeriveScopedPseudonym(req.ScopeKey, req.NetworkID, req.Audience, subjectMemberID)
		if err != nil {
			return err
		}
		tradeRef, err := disclosure.DeriveScopedPseudonym(req.ScopeKey, req.NetworkID, req.Audience, "tx:"+tradeID)
		if err != nil {
			return err
		}
		subjectPseudonym = pseudo
		fieldMap["trade_ref"] = tradeRef
		fieldMap["pseudonym"] = pseudo
		if includeCounterparty {
			cpPseudo, err := disclosure.DeriveScopedPseudonym(req.ScopeKey, req.NetworkID, req.Audience, counterpartySubject)
			if err != nil {
				return err
			}
			fieldMap["counterparty_pseudonym"] = cpPseudo
		}
		fieldMap["amount"] = strconv.FormatInt(amount, 10)
		unitCode := req.UnitCode
		if unitCode == "" {
			unitCode = state.unitCode
		}
		fieldMap["unit_code"] = unitCode
		fieldMap["status"] = status
		var seqVal int64
		if ledgerSeq.Valid {
			seqVal = ledgerSeq.Int64
		}
		fieldMap["ledger_seq"] = strconv.FormatInt(seqVal, 10)
		var compVal int64
		if completedAt.Valid {
			compVal = completedAt.Int64
		}
		fieldMap["completed_at_ms"] = strconv.FormatInt(compVal, 10)
		return nil
	}

	addAuditFields := func(auditID, subjectMemberID string, includePrevAndTarget bool) error {
		if auditID == "" {
			return fmt.Errorf("%w: audit ID required", ErrInvalidRequest)
		}
		var seq, occurredAt int64
		var hash, prevHash, action, targetType, actorID, targetID string
		err := tx.QueryRowContext(ctx, `
			SELECT seq, hash, prev_hash, action, target_type, occurred_at, actor_id, target_id
			FROM audit_events
			WHERE network_id = ? AND id = ?`,
			req.NetworkID, auditID).
			Scan(&seq, &hash, &prevHash, &action, &targetType, &occurredAt, &actorID, &targetID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: audit event", ErrNotFound)
		}
		if err != nil {
			return err
		}
		if subjectMemberID != "" {
			var subjectLinked int
			if err := tx.QueryRowContext(ctx, `
				SELECT COUNT(*) FROM audit_subjects
				WHERE audit_id = ? AND network_id = ? AND member_id = ?`,
				auditID, req.NetworkID, subjectMemberID).Scan(&subjectLinked); err != nil {
				return err
			}
			if subjectLinked == 0 && actorID != subjectMemberID && targetID != subjectMemberID {
				return fmt.Errorf("%w: audit event not associated with subject", ErrNotFound)
			}
			pseudo, err := disclosure.DeriveScopedPseudonym(req.ScopeKey, req.NetworkID, req.Audience, subjectMemberID)
			if err != nil {
				return err
			}
			subjectPseudonym = pseudo
			if includePrevAndTarget {
				fieldMap["subject_pseudonym"] = pseudo
			} else {
				fieldMap["pseudonym"] = pseudo
			}
		}
		fieldMap["audit_seq"] = strconv.FormatInt(seq, 10)
		fieldMap["audit_hash"] = hash
		if includePrevAndTarget {
			fieldMap["prev_hash"] = prevHash
			fieldMap["target_type"] = targetType
		}
		fieldMap["action"] = action
		fieldMap["occurred_at_ms"] = strconv.FormatInt(occurredAt, 10)
		return nil
	}

	switch req.Purpose {
	case disclosure.PurposeBalanceAttestation:
		if err := addBalanceFields(req.SubjectMemberID, true); err != nil {
			return nil, "", err
		}

	case disclosure.PurposeSingleTradeProof:
		if err := addTradeFields(req.TradeID, req.SubjectMemberID, true); err != nil {
			return nil, "", err
		}

	case disclosure.PurposeAuditInclusionProof:
		if err := addAuditFields(req.AuditID, req.SubjectMemberID, true); err != nil {
			return nil, "", err
		}

	case disclosure.PurposeConservationProof:
		fieldMap["network_commitment_id"] = netCommitID
		fieldMap["ledger_seq"] = strconv.FormatInt(state.ledgerSeq, 10)
		fieldMap["account_count"] = strconv.FormatInt(state.accountCount, 10)
		fieldMap["entry_count"] = strconv.FormatInt(state.entryCount, 10)
		fieldMap["net_sum_zero"] = strconv.FormatBool(state.netSumZero)
		fieldMap["limits_verified"] = strconv.FormatBool(state.limitsVerified)
		fieldMap["audit_chain_verified"] = strconv.FormatBool(state.auditChainVerified)
		fieldMap["as_of_ms"] = strconv.FormatInt(nowMs, 10)

	case disclosure.PurposeAuthorizedComplianceMinimal:
		if req.SubjectMemberID != "" {
			if err := addBalanceFields(req.SubjectMemberID, false); err != nil {
				return nil, "", err
			}
		}
		if req.TradeID != "" {
			if err := addTradeFields(req.TradeID, req.SubjectMemberID, false); err != nil {
				return nil, "", err
			}
		}
		if req.AuditID != "" {
			if err := addAuditFields(req.AuditID, req.SubjectMemberID, false); err != nil {
				return nil, "", err
			}
		}

	default:
		return nil, "", disclosure.ErrInvalidPurpose
	}

	names := make([]string, 0, len(fieldMap))
	for k := range fieldMap {
		names = append(names, k)
	}
	sort.Strings(names)

	out := make([]disclosure.FieldInput, 0, len(names))
	for _, name := range names {
		out = append(out, disclosure.FieldInput{
			Name:  name,
			Value: fieldMap[name],
		})
	}
	return out, subjectPseudonym, nil
}

func newRecordID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("privacyapp: generate UUIDv7: %w", err)
	}
	return id.String(), nil
}

func generateNonce() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("privacyapp: CSPRNG failure: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}
