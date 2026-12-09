package repository

import (
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
)

// ImportRepo populates an empty target database with one exported network in a
// single transaction (GOV-022, Option A). It refuses any non-empty target.
type ImportRepo interface {
	// IsDatabaseEmpty reports whether networks, persons, members, accounts,
	// transactions, and audit_events are all empty.
	IsDatabaseEmpty() (bool, error)
	// ImportNetwork writes the validated export bundle into an empty target
	// inside the caller's transaction, preserving historical IDs, sequences,
	// audit hashes, and historical credit-limit witnesses.
	ImportNetwork(b ImportBundle) error
}

// ImportBundle holds the complete validated dataset for a single exported
// network ready for atomic insertion.
type ImportBundle struct {
	Network      *domain.Network
	Policies     []ImportedPolicy
	Persons      []ImportedPerson
	Members      []ImportedMember
	Erasures     []ImportedErasure
	Roles        []ImportedRole
	Accounts     []ImportedAccount
	Listings     []ImportedListing
	Transactions []ImportedTx
	StatusEvents []ImportedStatusEvent
	Disputes     []ImportedDispute
	AuditEvents  []*domain.AuditEvent
	Signals      []ImportedSignal
	Objections   []ImportedObjection
}

// ImportedPolicy is one versioned network policy row.
type ImportedPolicy struct {
	Version     int
	PolicyJSON  string
	ChangedBy   string
	Reason      string
	EffectiveAt time.Time
}

// ImportedPerson is a locked placeholder person row created during import so
// imported members cannot sign in until reset or re-invited by an operator.
type ImportedPerson struct {
	ID                 string
	Login              string
	PasswordHash       string
	CreatedAt          time.Time
	MustChangePassword bool
}

// ImportedMember is one member row belonging to the imported network.
type ImportedMember struct {
	ID          string
	PersonID    string
	DisplayName string
	Status      domain.MemberStatus
	JoinMethod  string
	DefaultFlag bool
	JoinedAt    time.Time
	DepartedAt  *time.Time
}

// ImportedErasure records an anonymised/erased member preserved across import.
type ImportedErasure struct {
	MemberID     string
	PersonID     string
	ErasedAt     time.Time
	PersonErased bool
}

// ImportedRole is one historical or active role assignment.
type ImportedRole struct {
	ID        string
	MemberID  string
	Role      domain.Role
	GrantedAt time.Time
	GrantedBy string
	RevokedAt *time.Time
}

// ImportedAccount is one system or member account.
type ImportedAccount struct {
	ID                 string
	MemberID           string
	IsSystem           bool
	Balance            int64
	LimitOverride      *int64
	LimitOverrideUntil *time.Time
}

// ImportedListing is one offer or request listing.
type ImportedListing struct {
	ID          string
	MemberID    string
	Type        domain.ListingType
	Title       string
	Description string
	Price       *int64
	Status      domain.ListingStatus
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ImportedTx is one transaction together with its ledger entries (for posted
// statuses) and reconstructed credit check witnesses.
type ImportedTx struct {
	ID                   string
	Kind                 domain.TxKind
	Status               domain.TxStatus
	PayerAccountID       string
	PayeeAccountID       string
	Amount               int64
	ListingID            string
	Note                 string
	Reason               string
	OriginalTxID         string
	RelatedTxID          string
	CreatedBy            string
	AcceptedBy           string
	ReversedTotal        int64
	ProposedAt           time.Time
	ExpiresAt            *time.Time
	CompletedAt          *time.Time
	LedgerSeq            int64
	DisputeDeadlineAt    *time.Time
	DisputePolicyVersion *int
	Entries              []ImportedEntry
}

// ImportedEntry is one ledger entry belonging to a posted transaction, plus an
// optional historical credit check witness when Amount < 0.
type ImportedEntry struct {
	ID          string
	AccountID   string
	Amount      int64
	LedgerSeq   int64
	PostedAt    time.Time
	CreditCheck *PostingCreditCheck
}

// ImportedStatusEvent is one transaction status transition event.
type ImportedStatusEvent struct {
	ID         string
	TxID       string
	FromStatus string
	ToStatus   string
	ActorID    string
	RequestID  string
	OccurredAt time.Time
}

// ImportedDispute is one dispute bound to its historical policy version.
type ImportedDispute struct {
	ID             string
	TxID           string
	OpenedBy       string
	Category       string
	Statement      string
	Status         domain.DisputeStatus
	Outcome        *domain.DisputeOutcome
	ReversalAmount int64
	ReviewerID     string
	Rationale      string
	OpenedAt       time.Time
	DecidedAt      *time.Time
	PolicyVersion  int
}

// ImportedSignal is one open or resolved activity signal.
type ImportedSignal struct {
	ID               string
	Kind             string
	MemberID         string
	OtherMemberID    string
	PeriodStart      time.Time
	WindowMS         int64
	Observed         int
	Threshold        int
	RaisedAt         time.Time
	ResolvedAt       *time.Time
	ResolvedBy       string
	Outcome          string
	ResolutionReason string
}

// ImportedObjection is one member policy objection row.
type ImportedObjection struct {
	ID            string
	PolicyVersion int
	MemberID      string
	Reason        string
	CreatedAt     time.Time
}
