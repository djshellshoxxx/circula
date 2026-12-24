// Package service is the ONLY write path to Circula state (ARC-002). HTTP,
// HTML and CLI adapters call it with an authenticated domain.Actor and hold
// no business rules. Every mutating method runs in one store.Update unit that
// also writes the audit event (LED-6) and, where retryable, the idempotency
// record (LED-4).
package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/passwordwork"
	store "github.com/djshellshoxxx/circula/internal/repository"
	"github.com/google/uuid"
)

// Config carries injected dependencies and tunables.
type Config struct {
	Clock domain.Clock // default: wall clock
	IDs   domain.IDGen // default: UUIDv7

	Argon          Argon2Params      // password hashing cost (DEC-006 pending benchmark)
	MinPasswordLen int               // default 12 (SEC-002)
	PasswordDenied func(string) bool // optional breached-password check
	// PasswordWork permits an isolated admission scope for deterministic tests.
	// Application wiring leaves it nil so every service, startup dummy hash and
	// backup derivation shares passwordwork.Process. Capacity counts operations,
	// not the memory requested by historical PHCs; it is never reconfigured here.
	PasswordWork   *passwordwork.Limiter
	SessionIdle    time.Duration // default 30 days (DAT section 9)
	SessionMax     time.Duration // default 90 days
	IdempotencyTTL time.Duration // default 7 days (DAT section 9)

	// Authentication attempt budgets (SEC-006, OPS-008). Zero selects the
	// existing defaults: 5 per login/address or sensitive account operation,
	// 100 per login across addresses, and a 15-minute lock. Configured values
	// may tighten but not disable or loosen these bounds. Changes need restart.
	AuthThrottleAttempts, AuthThrottleGlobalAttempts int
	AuthThrottleLock                                 time.Duration

	// Role-specific session lifetimes (SEC-003, DEC-005). They apply to a
	// person who holds the administrator (Admin*) or dispute reviewer
	// (Reviewer*) role in any network they are a current member of; the
	// shortest applicable value wins and none is ever longer than
	// SessionIdle / SessionMax. Zero means the same as SessionIdle /
	// SessionMax (no role-specific timeout, the default). DEC-005 recommends
	// 60 minutes idle and 12 hours absolute; that is an owner decision and is
	// not applied here.
	AdminSessionIdle, AdminSessionMax       time.Duration
	ReviewerSessionIdle, ReviewerSessionMax time.Duration

	// MaxSignupGrant caps a network's sign-up grant in minor units (SEC-032).
	// Zero selects domain.MaxPolicyAmount, the policy bound that applied
	// before the cap existed (no behaviour change); negative forbids any
	// grant (a cap of zero).
	MaxSignupGrant int64

	// NetworkJoinLimit caps new memberships per network (invitation
	// redemptions and join requests together) within NetworkJoinWindow
	// (SEC-006). Zero or negative disables it (the default).
	NetworkJoinLimit  int
	NetworkJoinWindow time.Duration

	// Abuse limits on open proposals (SA-08). A proposal is "open" while it is
	// proposed and unexpired. Zero selects the default; negative disables.
	MaxOpenRequestsPerPair    int // requests (proposer is payee) from one member to one payer; default 5
	MaxOpenProposalsPerMember int // all open proposals created by one member; default 200

	// ExportsPerHour caps Export calls per member per network per rolling hour
	// (SA-11). Zero selects 30; negative disables. System actors are exempt.
	ExportsPerHour int
	// ExportMaxBytes bounds total uncompressed bytes written by a single
	// public Export call (FR-095). Zero selects DefaultExportMaxBytes (32 MiB);
	// negative disables. Operators may adjust via export-max-bytes (OQ-FR-3).
	ExportMaxBytes int64
	// ExportMaxDuration bounds how long a single public Export read snapshot
	// and streaming phase may run (FR-095). Zero selects
	// DefaultExportMaxDuration (30s); negative disables. Operators may adjust
	// via export-max-duration (OQ-FR-3).
	ExportMaxDuration time.Duration

	// SecretKey, when non-empty, seals TOTP seeds at rest with AES-256-GCM
	// (key = SHA-256 of a domain label and SecretKey). Without it seeds are
	// stored base32-encoded (SEC-007). Changing or losing the key makes sealed
	// seeds unusable: affected people must re-enrol.
	SecretKey []byte
	// RequireMFAForAdmins makes every administrator-only operation fail with
	// forbidden "mfa-enrolment-required" until that person has enabled a second factor.
	RequireMFAForAdmins bool
	// PendingAdjustmentTTL is how long a dual-control adjustment request waits
	// for a second administrator (SEC-011). Zero selects 7 days.
	PendingAdjustmentTTL time.Duration
	// NewAdminApprovalDelay is how long after being granted the administrator
	// role a member may not yet approve or reject a dual-control adjustment
	// (A3-01). Zero selects 24 hours; negative disables the wait.
	NewAdminApprovalDelay time.Duration
	// MaxBreakGlassPer24h caps break-glass sessions opened per network in a
	// rolling 24-hour window before distinct third-operator escalation is
	// required (hard cap is 2x with no bypass). Zero selects
	// domain.BreakGlassDefaultMaxSessions24h (3); negative disables the cap.
	MaxBreakGlassPer24h int
	// BreakGlassCooldown enforces a minimum pause after a session ends on a
	// network before another may open without distinct third-operator
	// escalation. Zero disables the cooldown.
	BreakGlassCooldown time.Duration
	// OperatorAuth configures multi-party operator authorization thresholds
	// (DEC-014, SEC-013, ARC-008, docs/DECISIONS.md section 6). The zero value
	// selects domain.DefaultOperatorAuthPolicy (2-of-3, 24h TTL).
	OperatorAuth domain.OperatorAuthPolicy
	// OnMemberErased, when set, runs after a member's anonymisation committed
	// (SA2-17). Adapters use it to drop what they keep in memory for that
	// person: export artefacts and cached idempotent responses. personID is
	// the person behind the erased membership.
	OnMemberErased func(netID, personID string)
}

// Service implements all use cases. It is safe for concurrent use.
type Service struct {
	st        store.Store
	cfg       Config
	dummyHash string // for constant-effort login of unknown users (SEC-005)

	frozen frozenSet // networks refusing writes after a ledger failure (freeze.go)
	obs    Observer  // optional metrics observer (observe.go)
	unit   unitStats // counters of the write unit in progress (serialised by the store gate)
	// onSignalFailure reports activity signal evaluations that failed in a
	// committed unit (SEC-026, signals.go); nil ignores them.
	onSignalFailure func(netID, kind string, err error)
}

// New builds a Service over st, filling defaults.
func New(st store.Store, cfg Config) (*Service, error) {
	if err := configureAuthThrottle(&cfg); err != nil {
		return nil, err
	}
	if cfg.Clock == nil {
		cfg.Clock = wallClock{}
	}
	if cfg.IDs == nil {
		cfg.IDs = uuidV7{}
	}
	if cfg.Argon == (Argon2Params{}) {
		cfg.Argon = DefaultArgon2Params()
	}
	if cfg.PasswordWork == nil {
		cfg.PasswordWork = passwordwork.Process()
	}
	if cfg.MinPasswordLen == 0 {
		cfg.MinPasswordLen = 12
	}
	if cfg.SessionIdle == 0 {
		cfg.SessionIdle = 30 * 24 * time.Hour
	}
	if cfg.SessionMax == 0 {
		cfg.SessionMax = 90 * 24 * time.Hour
	}
	if cfg.IdempotencyTTL == 0 {
		cfg.IdempotencyTTL = 7 * 24 * time.Hour
	}
	cfg.AdminSessionIdle = roleLifetime(cfg.AdminSessionIdle, cfg.SessionIdle)
	cfg.AdminSessionMax = roleLifetime(cfg.AdminSessionMax, cfg.SessionMax)
	cfg.ReviewerSessionIdle = roleLifetime(cfg.ReviewerSessionIdle, cfg.SessionIdle)
	cfg.ReviewerSessionMax = roleLifetime(cfg.ReviewerSessionMax, cfg.SessionMax)
	switch {
	case cfg.MaxSignupGrant < 0:
		cfg.MaxSignupGrant = 0 // the operator forbids sign-up grants
	case cfg.MaxSignupGrant == 0 || cfg.MaxSignupGrant > domain.MaxPolicyAmount:
		cfg.MaxSignupGrant = domain.MaxPolicyAmount
	}
	if cfg.NetworkJoinWindow <= 0 {
		cfg.NetworkJoinLimit = 0
	}
	if cfg.MaxOpenRequestsPerPair == 0 {
		cfg.MaxOpenRequestsPerPair = 5
	}
	if cfg.MaxOpenProposalsPerMember == 0 {
		cfg.MaxOpenProposalsPerMember = 200
	}
	if cfg.ExportsPerHour == 0 {
		cfg.ExportsPerHour = 30
	}
	if cfg.ExportMaxBytes == 0 {
		cfg.ExportMaxBytes = DefaultExportMaxBytes
	}
	if cfg.ExportMaxDuration == 0 {
		cfg.ExportMaxDuration = DefaultExportMaxDuration
	}
	if cfg.PendingAdjustmentTTL <= 0 {
		cfg.PendingAdjustmentTTL = 7 * 24 * time.Hour
	}
	if cfg.NewAdminApprovalDelay == 0 {
		cfg.NewAdminApprovalDelay = DefaultNewAdminApprovalDelay
	}
	if cfg.MaxBreakGlassPer24h == 0 {
		cfg.MaxBreakGlassPer24h = domain.BreakGlassDefaultMaxSessions24h
	}
	if cfg.BreakGlassCooldown < 0 {
		cfg.BreakGlassCooldown = 0
	}
	if cfg.OperatorAuth == (domain.OperatorAuthPolicy{}) {
		cfg.OperatorAuth = domain.DefaultOperatorAuthPolicy()
	} else if cfg.OperatorAuth.RequestTTL == 0 {
		cfg.OperatorAuth.RequestTTL = domain.DefaultOperatorAuthTTL
	}
	if err := cfg.OperatorAuth.Validate(); err != nil {
		return nil, err
	}
	s := &Service{st: st, cfg: cfg}
	work, err := cfg.PasswordWork.Acquire(context.Background())
	if err != nil {
		return nil, err
	}
	defer work.Release()
	h, err := hashPassword(context.Background(), work, "dummy-password-for-timing", cfg.Argon)
	if err != nil {
		return nil, err
	}
	s.dummyHash = h
	return s, nil
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now().UTC() }

type uuidV7 struct{}

func (uuidV7) New() string {
	id, err := uuid.NewV7()
	if err != nil {
		panic(fmt.Sprintf("uuid: %v", err)) // entropy source failure is unrecoverable
	}
	return id.String()
}

// now returns the injected time truncated to the stored millisecond precision.
func (s *Service) now() time.Time { return s.cfg.Clock.Now().UTC().Truncate(time.Millisecond) }

func (s *Service) id() string { return s.cfg.IDs.New() }

// randToken returns n random bytes as base64url (no padding).
func randToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b64.EncodeToString(b), nil
}

// update and view are thin wrappers so call sites read uniformly.
func (s *Service) update(ctx context.Context, fn func(store.Tx) error) error {
	var stats unitStats
	err := s.st.Update(ctx, s.asOf(func(tx store.Tx) error {
		s.unit = unitStats{}
		ferr := fn(tx)
		stats = s.unit
		return ferr
	}))
	s.observePostingUnit(stats, err)
	if err != nil { // rolled back: nothing happened, nothing to report
		return err
	}
	if s.obs != nil {
		if stats.posts > 0 {
			s.obs.Posted(stats.posts)
		}
		if stats.replays > 0 {
			s.obs.Replayed(stats.replays)
		}
	}
	if h := s.onSignalFailure; h != nil {
		for _, f := range stats.signalFailures {
			h(f.netID, f.kind, f.err)
		}
	}
	return nil
}

func (s *Service) view(ctx context.Context, fn func(store.Tx) error) error {
	return s.st.View(ctx, s.asOf(fn))
}

// asOf pins each unit of work to the service clock, so a policy version whose
// notice period has not run out yet is not in force (GOV-003).
func (s *Service) asOf(fn func(store.Tx) error) func(store.Tx) error {
	return func(tx store.Tx) error {
		if r, ok := tx.(store.GovRepo); ok {
			r.SetAsOf(s.now())
		}
		return fn(tx)
	}
}

// Page is a keyset pagination request: items strictly after AfterID in the
// listing's documented order. Limit 0 means the default (100); max 500.
type Page struct {
	AfterID string
	// BeforeID is supported by the session inventory to retrieve the previous
	// page. It is mutually exclusive with AfterID.
	BeforeID string
	Limit    int
}
