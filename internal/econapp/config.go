package econapp

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/integrity"
	"github.com/google/uuid"
)

// Approved owner parameters from docs/DECISIONS.md section 6 (2026-12-16).
// Optional mechanisms remain disabled by default until explicitly authorized.
const (
	DefaultPolicyVersion        = "v1"
	DefaultProbationDays        = econ.Owner20261216ProbationDays
	ApprovedInitialAllowanceNum = econ.Owner20261216InitialAllowanceNum
	ApprovedInitialAllowanceDen = econ.Owner20261216InitialAllowanceDen
)

// Audit action identifiers written by this package.
const (
	ActEconPolicyUpdated = "econ.policy_updated"
	ActSponsorshipPosted = "sponsorship.posted"
	ActPromoGrantPosted  = "promo_grant.posted"
)

// Sentinel errors returned by internal/econapp operations.
var (
	ErrDisabled             = errors.New("econapp: feature disabled by network economic policy")
	ErrUnauthorized         = errors.New("econapp: authorized_by is required")
	ErrInvalidConfig        = errors.New("econapp: invalid economic policy config")
	ErrGuaranteesBlocked    = errors.New("econapp: optional guarantees are disabled by default and require explicit governance override")
	ErrNotFound             = errors.New("econapp: record not found")
	ErrDebtOnlyViolation    = errors.New("econapp: debt-only invariant violated")
	ErrInsufficientCapacity = errors.New("econapp: sponsor has insufficient credit capacity")
	ErrIdempotencyConflict  = errors.New("econapp: idempotency key reused with different parameters")
	ErrBudgetExceeded       = errors.New("econapp: promotional grant budget exceeded")
	ErrReconciliationFailed = errors.New("econapp: economic reconciliation failed")
)

const idempotencyTTL = 30 * 24 * time.Hour

// EconPolicyConfig mirrors the per-network econ_policy_configs table.
// Every optional mechanism defaults to false (0) so approved defaults remain
// untouched until explicitly authorized.
type EconPolicyConfig struct {
	NetworkID           string `json:"network_id"`
	SponsorshipEnabled  bool   `json:"sponsorship_enabled"`
	ProbationEnabled    bool   `json:"probation_enabled"`
	GuaranteesEnabled   bool   `json:"guarantees_enabled"`
	ReferenceTradeMinor int64  `json:"reference_trade_minor"`
	ProbationDays       int    `json:"probation_days"`
	GraduatedLimitMinor int64  `json:"graduated_limit_minor"`
	MaxMemberLimitMinor int64  `json:"max_member_limit_minor"`
	PromoBudgetMinor    int64  `json:"promo_budget_minor"`
	PolicyVersion       string `json:"policy_version"`
	AuthorizedBy        string `json:"authorized_by"`
	UpdatedAt           int64  `json:"updated_at"` // UTC Unix ms
}

// DefaultEconPolicyConfig returns the 100%-disabled-by-default config for a network.
func DefaultEconPolicyConfig(networkID string) EconPolicyConfig {
	return EconPolicyConfig{
		NetworkID:           networkID,
		SponsorshipEnabled:  false,
		ProbationEnabled:    false,
		GuaranteesEnabled:   false,
		ReferenceTradeMinor: 0,
		ProbationDays:       DefaultProbationDays,
		GraduatedLimitMinor: 0,
		MaxMemberLimitMinor: 0,
		PromoBudgetMinor:    0,
		PolicyVersion:       DefaultPolicyVersion,
	}
}

// InitialAllowanceMinor returns the approved 2026-12-16 initial negative-balance
// allowance (0.5 * ReferenceTradeMinor, truncated toward zero via
// econ.Owner20261216ProbationPolicy). Returns 0 when ReferenceTradeMinor == 0.
func (c EconPolicyConfig) InitialAllowanceMinor() (int64, error) {
	if c.ReferenceTradeMinor == 0 {
		return 0, nil
	}
	if c.ReferenceTradeMinor < 0 || c.ReferenceTradeMinor > econ.MaxCreditPolicyAmount {
		return 0, fmt.Errorf("%w: reference_trade_minor out of range", ErrInvalidConfig)
	}
	// Construct with approved 1/2 ratio; fill graduated/max temporarily solely
	// to evaluate floor(reference * 1 / 2) via Owner20261216ProbationPolicy.
	p := econ.Owner20261216ProbationPolicy(nonEmpty(c.PolicyVersion, DefaultPolicyVersion), c.ReferenceTradeMinor, c.ReferenceTradeMinor)
	p.MaxMemberLimitMinor = c.ReferenceTradeMinor
	return p.InitialAllowanceMinor()
}

// ToProbationPolicy constructs an econ.ProbationPolicy rooted in the approved
// 2026-12-16 parameters (1/2 reference trade initial allowance, 30-day default
// probation, guarantees disabled unless explicitly enabled with caps supplied).
func (c EconPolicyConfig) ToProbationPolicy() (econ.ProbationPolicy, error) {
	p := econ.Owner20261216ProbationPolicy(nonEmpty(c.PolicyVersion, DefaultPolicyVersion), c.ReferenceTradeMinor, c.GraduatedLimitMinor)
	p.ProbationDays = c.ProbationDays
	p.MaxMemberLimitMinor = c.MaxMemberLimitMinor
	p.OptionalGuaranteesEnabled = c.GuaranteesEnabled
	if err := p.Validate(); err != nil {
		return econ.ProbationPolicy{}, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	return p, nil
}

// ValidateIncentiveWeightDirection checks that an ActivityPolicy satisfies the
// approved 2026-12-16 ordinal direction (listings < trades, positive bonuses
// for unique counterparties and items, diminishing repeat returns, and strict
// aggregate listing cap when requireStrictListingCap is true).
func ValidateIncentiveWeightDirection(p econ.ActivityPolicy, requireStrictListingCap bool) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	if requireStrictListingCap {
		maxListing := new(big.Int).Mul(big.NewInt(int64(p.MaxListingsCounted)), big.NewInt(p.ListingWeight))
		if maxListing.Cmp(big.NewInt(p.TradeWeight)) >= 0 {
			return fmt.Errorf("%w: MaxListingsCounted*ListingWeight must be < TradeWeight", ErrInvalidConfig)
		}
	}
	return nil
}

// SetEconPolicyConfigInput specifies an attributable, audited update to
// econ_policy_configs.
type SetEconPolicyConfigInput struct {
	NetworkIDOrSlug         string
	Config                  EconPolicyConfig
	AuthorizedBy            string
	Reason                  string
	AllowGuaranteesOverride bool
}

// GetEconPolicyConfig returns the network's stored economic policy config, or
// DefaultEconPolicyConfig (100% disabled) when no row has been written yet.
func GetEconPolicyConfig(ctx context.Context, db *sql.DB, networkIDOrSlug string) (EconPolicyConfig, error) {
	if db == nil {
		return EconPolicyConfig{}, fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	net, err := resolveNetwork(ctx, db, networkIDOrSlug)
	if err != nil {
		return EconPolicyConfig{}, err
	}
	return loadEconPolicyConfig(ctx, db, net.ID)
}

func loadEconPolicyConfig(ctx context.Context, q sqlQuerier, netID string) (EconPolicyConfig, error) {
	var c EconPolicyConfig
	var sp, pr, gu int
	err := q.QueryRowContext(ctx, `SELECT network_id, sponsorship_enabled, probation_enabled, guarantees_enabled,
		reference_trade_minor, probation_days, graduated_limit_minor, max_member_limit_minor,
		promo_budget_minor, policy_version, authorized_by, updated_at
		FROM econ_policy_configs WHERE network_id = ?`, netID).Scan(
		&c.NetworkID, &sp, &pr, &gu,
		&c.ReferenceTradeMinor, &c.ProbationDays, &c.GraduatedLimitMinor, &c.MaxMemberLimitMinor,
		&c.PromoBudgetMinor, &c.PolicyVersion, &c.AuthorizedBy, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultEconPolicyConfig(netID), nil
	}
	if err != nil {
		return EconPolicyConfig{}, err
	}
	c.SponsorshipEnabled = sp == 1
	c.ProbationEnabled = pr == 1
	c.GuaranteesEnabled = gu == 1
	return c, nil
}

// SetEconPolicyConfig validates bounds and authorization, checks that
// promo_budget_minor does not fall below already-disbursed promotional grants,
// persists econ_policy_configs, and appends a hash-chained audit_events row
// inside a single atomic BEGIN IMMEDIATE transaction.
func SetEconPolicyConfig(ctx context.Context, db *sql.DB, in SetEconPolicyConfigInput, now time.Time) (EconPolicyConfig, error) {
	if db == nil {
		return EconPolicyConfig{}, fmt.Errorf("%w: nil database handle", ErrInvalidConfig)
	}
	if strings.TrimSpace(in.AuthorizedBy) == "" {
		return EconPolicyConfig{}, ErrUnauthorized
	}
	if strings.TrimSpace(in.Reason) == "" {
		return EconPolicyConfig{}, fmt.Errorf("%w: reason is required", ErrInvalidConfig)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC().Truncate(time.Millisecond)

	cfg := in.Config
	cfg.PolicyVersion = strings.TrimSpace(cfg.PolicyVersion)
	if cfg.PolicyVersion == "" {
		cfg.PolicyVersion = DefaultPolicyVersion
	}
	cfg.AuthorizedBy = strings.TrimSpace(in.AuthorizedBy)
	cfg.UpdatedAt = ms(now)

	if err := validateEconPolicyConfig(cfg, in.AllowGuaranteesOverride); err != nil {
		return EconPolicyConfig{}, err
	}

	conn, release, err := beginImmediate(ctx, db)
	if err != nil {
		return EconPolicyConfig{}, err
	}
	defer release()

	net, err := resolveNetwork(ctx, conn, in.NetworkIDOrSlug)
	if err != nil {
		return EconPolicyConfig{}, err
	}
	cfg.NetworkID = net.ID

	spent, err := sumPromoGrantsNetwork(ctx, conn, net.ID)
	if err != nil {
		return EconPolicyConfig{}, err
	}
	if cfg.PromoBudgetMinor < spent {
		return EconPolicyConfig{}, fmt.Errorf("%w: promo_budget_minor %d is below already-disbursed total %d", ErrBudgetExceeded, cfg.PromoBudgetMinor, spent)
	}

	before, err := loadEconPolicyConfig(ctx, conn, net.ID)
	if err != nil {
		return EconPolicyConfig{}, err
	}

	if _, err := conn.ExecContext(ctx, `INSERT INTO econ_policy_configs(
		network_id, sponsorship_enabled, probation_enabled, guarantees_enabled,
		reference_trade_minor, probation_days, graduated_limit_minor, max_member_limit_minor,
		promo_budget_minor, policy_version, authorized_by, updated_at
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(network_id) DO UPDATE SET
		sponsorship_enabled = excluded.sponsorship_enabled,
		probation_enabled = excluded.probation_enabled,
		guarantees_enabled = excluded.guarantees_enabled,
		reference_trade_minor = excluded.reference_trade_minor,
		probation_days = excluded.probation_days,
		graduated_limit_minor = excluded.graduated_limit_minor,
		max_member_limit_minor = excluded.max_member_limit_minor,
		promo_budget_minor = excluded.promo_budget_minor,
		policy_version = excluded.policy_version,
		authorized_by = excluded.authorized_by,
		updated_at = excluded.updated_at`,
		cfg.NetworkID, b2i(cfg.SponsorshipEnabled), b2i(cfg.ProbationEnabled), b2i(cfg.GuaranteesEnabled),
		cfg.ReferenceTradeMinor, cfg.ProbationDays, cfg.GraduatedLimitMinor, cfg.MaxMemberLimitMinor,
		cfg.PromoBudgetMinor, cfg.PolicyVersion, cfg.AuthorizedBy, cfg.UpdatedAt,
	); err != nil {
		return EconPolicyConfig{}, err
	}

	beforeJSON, err := json.Marshal(before)
	if err != nil {
		return EconPolicyConfig{}, err
	}
	afterJSON, err := json.Marshal(cfg)
	if err != nil {
		return EconPolicyConfig{}, err
	}
	if err := appendAudit(ctx, conn, &domain.AuditEvent{
		NetworkID:     net.ID,
		OccurredAt:    now,
		ActorType:     domain.ActorOperator,
		ActorID:       cfg.AuthorizedBy,
		Action:        ActEconPolicyUpdated,
		TargetType:    "econ_policy_config",
		TargetID:      net.ID,
		SummaryBefore: string(beforeJSON),
		SummaryAfter:  string(afterJSON),
		Reason:        strings.TrimSpace(in.Reason),
	}); err != nil {
		return EconPolicyConfig{}, err
	}

	if err := commitImmediate(ctx, conn); err != nil {
		return EconPolicyConfig{}, err
	}
	return cfg, nil
}

func validateEconPolicyConfig(c EconPolicyConfig, allowGuaranteesOverride bool) error {
	if c.GuaranteesEnabled && !allowGuaranteesOverride {
		return ErrGuaranteesBlocked
	}
	if c.ReferenceTradeMinor < 0 || c.ReferenceTradeMinor > econ.MaxCreditPolicyAmount {
		return fmt.Errorf("%w: reference_trade_minor must be in [0, %d]", ErrInvalidConfig, econ.MaxCreditPolicyAmount)
	}
	if c.ProbationDays < 0 || c.ProbationDays > econ.MaxProbationDays {
		return fmt.Errorf("%w: probation_days must be in [0, %d]", ErrInvalidConfig, econ.MaxProbationDays)
	}
	if c.GraduatedLimitMinor < 0 || c.GraduatedLimitMinor > econ.MaxCreditPolicyAmount {
		return fmt.Errorf("%w: graduated_limit_minor must be in [0, %d]", ErrInvalidConfig, econ.MaxCreditPolicyAmount)
	}
	if c.MaxMemberLimitMinor < 0 || c.MaxMemberLimitMinor > econ.MaxCreditPolicyAmount {
		return fmt.Errorf("%w: max_member_limit_minor must be in [0, %d]", ErrInvalidConfig, econ.MaxCreditPolicyAmount)
	}
	if c.PromoBudgetMinor < 0 || c.PromoBudgetMinor > econ.MaxCreditPolicyAmount {
		return fmt.Errorf("%w: promo_budget_minor must be in [0, %d]", ErrInvalidConfig, econ.MaxCreditPolicyAmount)
	}
	if c.MaxMemberLimitMinor > 0 && c.GraduatedLimitMinor > c.MaxMemberLimitMinor {
		return fmt.Errorf("%w: graduated_limit_minor exceeds max_member_limit_minor", ErrInvalidConfig)
	}
	if c.ProbationEnabled {
		if c.ReferenceTradeMinor < 1 {
			return fmt.Errorf("%w: probation_enabled requires reference_trade_minor > 0", ErrInvalidConfig)
		}
		if c.MaxMemberLimitMinor < c.GraduatedLimitMinor {
			return fmt.Errorf("%w: probation_enabled requires max_member_limit_minor >= graduated_limit_minor", ErrInvalidConfig)
		}
		// Validate against approved 2026-12-16 0.5x initial allowance rule.
		p := econ.Owner20261216ProbationPolicy(c.PolicyVersion, c.ReferenceTradeMinor, c.GraduatedLimitMinor)
		p.ProbationDays = c.ProbationDays
		p.MaxMemberLimitMinor = c.MaxMemberLimitMinor
		if err := p.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidConfig, err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Shared SQLite, ledger, and audit helpers (internal to package econapp).
// ---------------------------------------------------------------------------

type sqlQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type networkRef struct {
	ID        string
	Slug      string
	Status    string
	LedgerSeq int64
	CreatedAt time.Time
}

type accountRow struct {
	ID                 string
	NetworkID          string
	MemberID           string
	IsSystem           bool
	Balance            int64
	LimitOverride      *int64
	LimitOverrideUntil *time.Time
}

func (a accountRow) effectiveLimit(defaultLimit int64, now time.Time) int64 {
	da := domain.Account{
		LimitOverride:        a.LimitOverride,
		LimitOverrideExpires: a.LimitOverrideUntil,
	}
	return da.EffectiveLimit(defaultLimit, now)
}

func resolveNetwork(ctx context.Context, q sqlQuerier, idOrSlug string) (networkRef, error) {
	idOrSlug = strings.TrimSpace(idOrSlug)
	if idOrSlug == "" {
		return networkRef{}, fmt.Errorf("%w: network id or slug is empty", ErrNotFound)
	}
	var n networkRef
	var created int64
	err := q.QueryRowContext(ctx, `SELECT id, slug, status, ledger_seq, created_at FROM networks WHERE id = ?`, idOrSlug).
		Scan(&n.ID, &n.Slug, &n.Status, &n.LedgerSeq, &created)
	if errors.Is(err, sql.ErrNoRows) {
		err = q.QueryRowContext(ctx, `SELECT id, slug, status, ledger_seq, created_at FROM networks WHERE slug = ?`, idOrSlug).
			Scan(&n.ID, &n.Slug, &n.Status, &n.LedgerSeq, &created)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return networkRef{}, fmt.Errorf("%w: network %q", ErrNotFound, idOrSlug)
	}
	if err != nil {
		return networkRef{}, err
	}
	n.CreatedAt = fromMS(created)
	return n, nil
}

func activeNetworkPolicy(ctx context.Context, q sqlQuerier, netID string, at time.Time) (int, domain.Policy, error) {
	var ver int
	var raw string
	err := q.QueryRowContext(ctx, `SELECT version, policy_json FROM network_policies
		WHERE network_id = ? AND effective_at <= ?
		ORDER BY version DESC LIMIT 1`, netID, ms(at)).Scan(&ver, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		// Fall back to the earliest version only if caller provided a synthetic
		// timestamp before network creation? No: fail closed so posting_credit_checks
		// always references a policy version actually in force at checked_at.
		return 0, domain.Policy{}, fmt.Errorf("%w: no network policy in force for network %s at %s", ErrNotFound, netID, at.UTC().Format(time.RFC3339))
	}
	if err != nil {
		return 0, domain.Policy{}, err
	}
	pol := domain.DefaultPolicy()
	if err := json.Unmarshal([]byte(raw), &pol); err != nil {
		return 0, domain.Policy{}, fmt.Errorf("decode network_policies version %d: %w", ver, err)
	}
	return ver, pol, nil
}

func beginImmediate(ctx context.Context, db *sql.DB) (*sql.Conn, func(), error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	// Ensure SQLite safety pragmas are active even when db came from OpenRaw.
	for _, p := range []string{`PRAGMA foreign_keys = 1`, `PRAGMA recursive_triggers = 1`} {
		if _, err := conn.ExecContext(ctx, p); err != nil {
			_ = conn.Close()
			return nil, nil, err
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	backoff := 5 * time.Millisecond
	for {
		_, err = conn.ExecContext(ctx, `BEGIN IMMEDIATE`)
		if err == nil {
			break
		}
		if !isSQLiteBusy(err) || time.Now().After(deadline) || ctx.Err() != nil {
			_ = conn.Close()
			return nil, nil, err
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = conn.Close()
			return nil, nil, ctx.Err()
		case <-timer.C:
		}
		if backoff < 50*time.Millisecond {
			backoff *= 2
		}
	}
	released := false
	release := func() {
		if released {
			return
		}
		released = true
		_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		_ = conn.Close()
	}
	return conn, release, nil
}

func commitImmediate(ctx context.Context, conn *sql.Conn) error {
	_, err := conn.ExecContext(ctx, `COMMIT`)
	return err
}

func isSQLiteBusy(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "sqlite_busy") || strings.Contains(s, "database is locked") || strings.Contains(s, "database table is locked")
}

func appendAudit(ctx context.Context, conn *sql.Conn, e *domain.AuditEvent) error {
	var prevSeq int64
	var prevHash string
	err := conn.QueryRowContext(ctx, `SELECT seq, hash FROM audit_events WHERE network_id = ? ORDER BY seq DESC LIMIT 1`, e.NetworkID).
		Scan(&prevSeq, &prevHash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if e.ID == "" {
		e.ID = newID()
	}
	e.Seq = prevSeq + 1
	e.PrevHash = prevHash
	e.OccurredAt = e.OccurredAt.UTC().Truncate(time.Millisecond)
	subj := append([]string(nil), e.SubjectIDs...)
	sort.Strings(subj)
	e.SubjectIDs = subj
	e.Hash = integrity.AuditHash(e)

	if _, err := conn.ExecContext(ctx, `INSERT INTO audit_events(
		id, network_id, seq, occurred_at, actor_type, actor_id, action, target_type,
		target_id, request_id, idem_ref, summary_before, summary_after, reason, prev_hash, hash
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, e.NetworkID, e.Seq, ms(e.OccurredAt), string(e.ActorType), e.ActorID, e.Action, e.TargetType,
		e.TargetID, e.RequestID, e.IdemRef, e.SummaryBefore, e.SummaryAfter, e.Reason, e.PrevHash, e.Hash,
	); err != nil {
		return err
	}
	for _, m := range subj {
		if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO audit_subjects(audit_id, network_id, member_id) VALUES (?,?,?)`,
			e.ID, e.NetworkID, m); err != nil {
			return err
		}
	}
	_, err = conn.ExecContext(ctx, `INSERT INTO audit_heads(network_id, seq, hash) VALUES (?,?,?)
		ON CONFLICT(network_id) DO UPDATE SET seq = excluded.seq, hash = excluded.hash`,
		e.NetworkID, e.Seq, e.Hash)
	return err
}

func nextLedgerSeq(ctx context.Context, conn *sql.Conn, netID string) (int64, error) {
	if _, err := conn.ExecContext(ctx, `UPDATE networks SET ledger_seq = ledger_seq + 1 WHERE id = ?`, netID); err != nil {
		return 0, err
	}
	var seq int64
	if err := conn.QueryRowContext(ctx, `SELECT ledger_seq FROM networks WHERE id = ?`, netID).Scan(&seq); err != nil {
		return 0, err
	}
	return seq, nil
}

func reservedOutgoingMinor(ctx context.Context, q sqlQuerier, netID, accountID string, now time.Time) (int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT amount FROM transactions
		WHERE network_id = ? AND payer_account_id = ? AND status = 'proposed'
		  AND (expires_at IS NULL OR expires_at > ?)`, netID, accountID, ms(now))
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	total := new(big.Int)
	val := new(big.Int)
	for rows.Next() {
		var amt int64
		if err := rows.Scan(&amt); err != nil {
			return 0, err
		}
		if amt > 0 {
			total.Add(total, val.SetInt64(amt))
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if !total.IsInt64() {
		return 0, econ.ErrOverflow
	}
	return total.Int64(), nil
}

func getIdem(ctx context.Context, q sqlQuerier, netID, actorID, op, key string) (fingerprint, resultRef string, found bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT fingerprint, result_ref FROM idempotency_keys
		WHERE network_id = ? AND actor_id = ? AND operation = ? AND key = ?`, netID, actorID, op, key).
		Scan(&fingerprint, &resultRef)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return fingerprint, resultRef, true, nil
}

func putIdem(ctx context.Context, conn *sql.Conn, netID, actorID, op, key, fingerprint, resultRef string, now time.Time) error {
	_, err := conn.ExecContext(ctx, `INSERT INTO idempotency_keys(
		network_id, actor_id, operation, key, fingerprint, result_ref, created_at, expires_at
	) VALUES (?,?,?,?,?,?,?,?)`,
		netID, actorID, op, key, fingerprint, resultRef, ms(now), ms(now.Add(idempotencyTTL)))
	return err
}

func requestFingerprint(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		_, _ = fmt.Fprintf(h, "%d:%s\x1f", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func mapDegreeToSQL(d econ.DegreeBucket) (string, error) {
	switch d {
	case econ.DegreeHop1:
		return "hop1", nil
	case econ.DegreeHop2:
		return "hop2", nil
	case econ.DegreeHop3Plus:
		return "hop3_plus", nil
	case econ.DegreeAnonymousPool:
		return "anonymous_pool", nil
	default:
		return "", fmt.Errorf("%w: invalid degree bucket %q", ErrInvalidConfig, string(d))
	}
}

func mapSQLToDegree(s string) (econ.DegreeBucket, error) {
	switch s {
	case "hop1":
		return econ.DegreeHop1, nil
	case "hop2":
		return econ.DegreeHop2, nil
	case "hop3_plus":
		return econ.DegreeHop3Plus, nil
	case "anonymous_pool":
		return econ.DegreeAnonymousPool, nil
	default:
		return "", fmt.Errorf("%w: invalid separation_bucket %q", ErrReconciliationFailed, s)
	}
}

func newID() string {
	id, err := uuid.NewV7()
	if err != nil {
		panic(fmt.Sprintf("econapp: uuid: %v", err))
	}
	return id.String()
}

func ms(t time.Time) int64     { return t.UTC().UnixMilli() }
func fromMS(v int64) time.Time { return time.UnixMilli(v).UTC() }
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
func nonEmpty(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullInt64Ptr(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func msPtr(p *time.Time) any {
	if p == nil {
		return nil
	}
	return ms(*p)
}

func dayIndex(origin, at time.Time) int {
	d := at.UTC().Sub(origin.UTC())
	if d <= 0 {
		return 0
	}
	return int(d / (24 * time.Hour))
}

func daysSince(joinedAt, now time.Time) int {
	return dayIndex(joinedAt, now)
}
