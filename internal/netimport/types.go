// Package netimport implements GOV-022 per-network export archive verification
// and atomic all-or-nothing import into an empty target network.
//
// The package is layered into two independent components:
//   - VerifyArchive / VerifyZipBytes (verify.go): pure archive safety, manifest
//     and SHA-256 verification, exact integer ledger reconciliation, and audit
//     hash-chain verification. It has no database dependency.
//   - ImportVerified / ImportArchive (import.go): atomic BEGIN IMMEDIATE
//     empty-target SQLite import with mandatory in-transaction integrity
//     verification (integrity.CheckLedger) before COMMIT.
package netimport

import (
	"errors"
	"fmt"
	"time"
)

// DefaultMaxBytes is the default uncompressed decompression ceiling (256 MiB)
// enforced per member and across an archive to block ZIP bombs.
const DefaultMaxBytes int64 = 256 << 20

// DefaultMaxFiles is the default ceiling on archive member count.
const DefaultMaxFiles = 64

// ExportSchemaVersion is the only export package layout version supported by
// this verifier and importer (DAT-041).
const ExportSchemaVersion = 1

// Sentinel errors returned (wrapped inside *ValidationError) for programmatic
// classification by callers and tests.
var (
	ErrUnsafeArchive     = errors.New("unsafe export archive")
	ErrArchiveTooLarge   = errors.New("export archive exceeds size limit")
	ErrInvalidManifest   = errors.New("invalid export manifest")
	ErrUnsupportedScope  = errors.New("unsupported export scope")
	ErrUnsupportedFormat = errors.New("unsupported export format")
	ErrFileIntegrity     = errors.New("export file integrity mismatch")
	ErrReconciliation    = errors.New("ledger reconciliation failed")
	ErrAuditChain        = errors.New("audit hash chain verification failed")
	ErrTargetNotEmpty    = errors.New("target network is not empty")
	ErrSchemaVersion     = errors.New("unsupported target database schema")
	ErrPostVerifyFailed  = errors.New("post-import ledger verification failed")
)

// ErrUnsupportedNetworkState signals that import cannot preserve an active lifecycle restriction.
var ErrUnsupportedNetworkState = errors.New("unsupported exported network state")

// ValidationError is a structured, typed verification or import failure.
type ValidationError struct {
	Kind    error
	Code    string
	Message string
	Details []string
}

func (e *ValidationError) Error() string {
	if len(e.Details) == 0 {
		return fmt.Sprintf("netimport [%s]: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("netimport [%s]: %s (%s)", e.Code, e.Message, e.Details[0])
}

func (e *ValidationError) Unwrap() error { return e.Kind }

func fail(kind error, code, format string, args ...any) error {
	return &ValidationError{
		Kind:    kind,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	}
}

func failDetails(kind error, code, msg string, details []string) error {
	return &ValidationError{
		Kind:    kind,
		Code:    code,
		Message: msg,
		Details: details,
	}
}

// VerifyOptions configures archive verification bounds.
type VerifyOptions struct {
	// MaxBytes bounds both single-member and cumulative uncompressed bytes.
	// Zero or negative uses DefaultMaxBytes (256 MiB).
	MaxBytes int64
	// MaxFiles bounds the number of members in the archive.
	// Zero or negative uses DefaultMaxFiles (64).
	MaxFiles int
}

func (o VerifyOptions) maxBytes() int64 {
	if o.MaxBytes <= 0 {
		return DefaultMaxBytes
	}
	return o.MaxBytes
}

func (o VerifyOptions) maxFiles() int {
	if o.MaxFiles <= 0 {
		return DefaultMaxFiles
	}
	return o.MaxFiles
}

// ManifestFile mirrors service.ManifestFile for standalone decoding without
// importing internal/service.
type ManifestFile struct {
	Name   string `json:"name"`
	Rows   int64  `json:"rows"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// AccountDigest mirrors service.AccountDigest.
type AccountDigest struct {
	NonZero int64  `json:"nonzero"`
	SHA256  string `json:"sha256"`
}

// Reconciliation mirrors service.Reconciliation.
type Reconciliation struct {
	Entries      int64          `json:"entries"`
	EntrySum     int64          `json:"entry_sum"`
	BalanceTotal int64          `json:"balance_total"`
	Accounts     *AccountDigest `json:"accounts,omitempty"`
}

// Manifest mirrors service.Manifest.
type Manifest struct {
	SchemaVersion  int             `json:"schema_version"`
	NetworkID      string          `json:"network_id"`
	Scope          string          `json:"scope"`
	Format         string          `json:"format"`
	Decimals       int             `json:"decimals"`
	LedgerSeq      int64           `json:"ledger_seq"`
	GeneratedAt    time.Time       `json:"generated_at"`
	Files          []ManifestFile  `json:"files"`
	Reconciliation *Reconciliation `json:"reconciliation,omitempty"`
}

// Summary reports verified table row counts and ledger headline totals.
type Summary struct {
	Members        int   `json:"members"`
	Roles          int   `json:"roles"`
	Accounts       int   `json:"accounts"`
	Listings       int   `json:"listings"`
	Transactions   int   `json:"transactions"`
	StatusEvents   int   `json:"status_events"`
	Entries        int   `json:"entries"`
	Disputes       int   `json:"disputes"`
	Policies       int   `json:"policies"`
	AuditEvents    int   `json:"audit_events"`
	Signals        int   `json:"signals"`
	NonZeroAccount int64 `json:"nonzero_accounts"`
	TotalRows      int64 `json:"total_rows"`
}

// MemberRecord is one verified row of the exported members table.
type MemberRecord struct {
	ID                 string
	DisplayName        string
	Status             string
	JoinMethod         string
	DefaultFlag        bool
	JoinedAt           int64
	DepartedAt         *int64
	LimitOverride      *int64
	LimitOverrideUntil *int64
}

// RoleRecord is one verified row of the exported role_assignments table.
type RoleRecord struct {
	ID        string
	MemberID  string
	Role      string
	GrantedAt int64
	GrantedBy string
	RevokedAt *int64
}

// AccountRecord is one verified row of the exported accounts table.
type AccountRecord struct {
	ID                 string
	MemberID           string
	IsSystem           bool
	Balance            int64
	LimitOverride      *int64
	LimitOverrideUntil *int64
}

// ListingRecord is one verified row of the exported listings table.
type ListingRecord struct {
	ID          string
	MemberID    string
	Type        string
	Title       string
	Description string
	Price       *int64
	Status      string
	CreatedAt   int64
	UpdatedAt   int64
}

// TransactionRecord is one verified row of the exported transactions table.
type TransactionRecord struct {
	ID             string
	Kind           string
	Status         string
	PayerAccountID string
	PayeeAccountID string
	Amount         int64
	ListingID      string
	Note           string
	Reason         string
	OriginalTxID   string
	RelatedTxID    string
	CreatedBy      string
	AcceptedBy     string
	ReversedTotal  int64
	ProposedAt     int64
	ExpiresAt      *int64
	CompletedAt    *int64
	LedgerSeq      int64
}

// StatusEventRecord is one verified row of the exported transaction_status_events table.
type StatusEventRecord struct {
	ID         string
	TxID       string
	FromStatus string
	ToStatus   string
	ActorID    string
	RequestID  string
	OccurredAt int64
}

// EntryRecord is one verified row of the exported entries table.
type EntryRecord struct {
	ID        string
	TxID      string
	AccountID string
	Amount    int64
	LedgerSeq int64
	PostedAt  int64
}

// DisputeRecord is one verified row of the exported disputes table.
type DisputeRecord struct {
	ID             string
	TxID           string
	OpenedBy       string
	Category       string
	Statement      string
	Status         string
	Outcome        string
	ReversalAmount int64
	ReviewerID     string
	Rationale      string
	OpenedAt       int64
	DecidedAt      *int64
}

// PolicyRecord is one verified row of the exported network_policies table.
type PolicyRecord struct {
	Version     int
	PolicyJSON  string
	ChangedBy   string
	Reason      string
	EffectiveAt int64
}

// AuditRecord is one verified row of the exported audit_events table together
// with the cryptographically verified SubjectIDs committed to by Hash.
type AuditRecord struct {
	ID            string
	Seq           int64
	OccurredAt    int64
	ActorType     string
	ActorID       string
	Action        string
	TargetType    string
	TargetID      string
	RequestID     string
	IdemRef       string
	SummaryBefore string
	SummaryAfter  string
	Reason        string
	PrevHash      string
	Hash          string
	SubjectIDs    []string
}

// SignalRecord is one verified row of the exported activity_signals table.
type SignalRecord struct {
	ID               string
	Kind             string
	MemberID         string
	OtherMemberID    string
	PeriodStart      int64
	WindowMS         int64
	Observed         int64
	Threshold        int64
	RaisedAt         int64
	ResolvedAt       *int64
	ResolvedBy       string
	Outcome          string
	ResolutionReason string
}

// VerifiedArchive holds the fully verified manifest, parsed tables, and
// derived summary of a Circula full JSON export archive.
type VerifiedArchive struct {
	Manifest      Manifest
	Summary       Summary
	DerivedSlug   string
	DerivedStatus string
	DerivedAt     int64

	Members      []MemberRecord
	Roles        []RoleRecord
	Accounts     []AccountRecord
	Listings     []ListingRecord
	Transactions []TransactionRecord
	StatusEvents []StatusEventRecord
	Entries      []EntryRecord
	Disputes     []DisputeRecord
	Policies     []PolicyRecord
	AuditEvents  []AuditRecord
	Signals      []SignalRecord
}

// ImportOptions configures an atomic empty-target network import.
type ImportOptions struct {
	// NetworkName overrides the imported network's display name.
	// Defaults to the effective slug when empty.
	NetworkName string
	// NetworkSlug overrides the imported network's slug.
	// Defaults to the slug derived from the archive's network.created event
	// (or a deterministic imported-<suffix> slug if absent).
	NetworkSlug string
	// Operator, when non-empty, attributes a platform-scope network.imported
	// audit event inside the same atomic import transaction.
	Operator string
	// Verify configures archive verification when called via ImportArchive.
	Verify VerifyOptions
	// Now optionally injects the clock for platform audit timestamps (QA-041).
	Now func() time.Time
	// NewID optionally injects the ID generator for platform audit events.
	NewID func() string
}

// ImportResult describes a committed atomic network import.
type ImportResult struct {
	NetworkID     string  `json:"network_id"`
	NetworkName   string  `json:"network_name"`
	NetworkSlug   string  `json:"network_slug"`
	NetworkStatus string  `json:"network_status"`
	LedgerSeq     int64   `json:"ledger_seq"`
	Operator      string  `json:"operator,omitempty"`
	Summary       Summary `json:"summary"`
}
