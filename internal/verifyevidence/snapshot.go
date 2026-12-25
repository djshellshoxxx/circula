package verifyevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

// LedgerSnapshot is a self-contained, database-independent representation of
// one network's ledger state, credit witnesses, and audit chain for offline
// verification.
type LedgerSnapshot struct {
	SchemaVersion                    string                  `json:"schema_version,omitempty"`
	NetworkID                        string                  `json:"network_id"`
	NetworkLedgerSeq                 int64                   `json:"network_ledger_seq"`
	PolicyVersion                    int                     `json:"policy_version"`
	Policies                         []PolicySnapshot        `json:"policies"`
	Accounts                         []AccountSnapshot       `json:"accounts"`
	Transactions                     []TransactionSnapshot   `json:"transactions"`
	Entries                          []EntrySnapshot         `json:"entries"`
	CreditWitnesses                  []CreditWitnessSnapshot `json:"credit_witnesses,omitempty"`
	AuditEvents                      []AuditEventSnapshot    `json:"audit_events,omitempty"`
	AuditHead                        *AuditHeadSnapshot      `json:"audit_head,omitempty"`
	ExpectedAccountDigest            *AccountDigest          `json:"expected_account_digest,omitempty"`
	LegacyAuditWithoutHead           bool                    `json:"legacy_audit_without_head,omitempty"`
	LegacyCreditLimitsWithoutWitness bool                    `json:"legacy_credit_limits_without_witness,omitempty"`
}

// PolicySnapshot captures one immutable network policy version needed for
// historical credit-limit replay and bound validation.
type PolicySnapshot struct {
	Version              int   `json:"version"`
	Decimals             int   `json:"decimals"`
	DefaultCreditLimit   int64 `json:"default_credit_limit"`
	MaxTxAmount          int64 `json:"max_tx_amount,omitempty"`
	SignupGrant          int64 `json:"signup_grant,omitempty"`
	DualControlThreshold int64 `json:"dual_control_threshold,omitempty"`
	EffectiveAtUnixMs    int64 `json:"effective_at_unix_ms,omitempty"`
}

// AccountSnapshot represents one ledger account in a network snapshot.
type AccountSnapshot struct {
	ID                       string `json:"id"`
	NetworkID                string `json:"network_id"`
	MemberID                 string `json:"member_id,omitempty"`
	IsSystem                 bool   `json:"is_system"`
	Balance                  int64  `json:"balance"`
	LimitOverride            *int64 `json:"limit_override,omitempty"`
	LimitOverrideUntilUnixMs *int64 `json:"limit_override_until_unix_ms,omitempty"`
}

// TransactionSnapshot represents one transaction row in a network snapshot.
type TransactionSnapshot struct {
	ID                string `json:"id"`
	NetworkID         string `json:"network_id"`
	Kind              string `json:"kind"`
	Status            string `json:"status"`
	PayerAccountID    string `json:"payer_account_id"`
	PayeeAccountID    string `json:"payee_account_id"`
	Amount            int64  `json:"amount"`
	OriginalTxID      string `json:"original_tx_id,omitempty"`
	ReversedTotal     int64  `json:"reversed_total"`
	LedgerSeq         int64  `json:"ledger_seq"`
	CompletedAtUnixMs *int64 `json:"completed_at_unix_ms,omitempty"`
}

// EntrySnapshot represents one immutable ledger entry row in a network snapshot.
type EntrySnapshot struct {
	ID             string `json:"id"`
	NetworkID      string `json:"network_id"`
	TxID           string `json:"tx_id"`
	AccountID      string `json:"account_id"`
	Amount         int64  `json:"amount"`
	LedgerSeq      int64  `json:"ledger_seq"`
	PostedAtUnixMs int64  `json:"posted_at_unix_ms"`
}

// CreditWitnessSnapshot represents one immutable posting_credit_checks row.
type CreditWitnessSnapshot struct {
	EntryID                  string `json:"entry_id"`
	NetworkID                string `json:"network_id"`
	LegacyUnverified         bool   `json:"legacy_unverified,omitempty"`
	CheckedAtUnixMs          *int64 `json:"checked_at_unix_ms,omitempty"`
	PolicyVersion            *int   `json:"policy_version,omitempty"`
	BalanceBefore            *int64 `json:"balance_before,omitempty"`
	IsSystem                 *bool  `json:"is_system,omitempty"`
	LimitOverride            *int64 `json:"limit_override,omitempty"`
	LimitOverrideUntilUnixMs *int64 `json:"limit_override_until_unix_ms,omitempty"`
	EffectiveLimit           *int64 `json:"effective_limit,omitempty"`
}

// AuditEventSnapshot represents one hash-chained audit event row.
type AuditEventSnapshot struct {
	ID               string   `json:"id"`
	NetworkID        string   `json:"network_id"`
	Seq              int64    `json:"seq"`
	OccurredAtUnixMs int64    `json:"occurred_at_unix_ms"`
	ActorType        string   `json:"actor_type"`
	ActorID          string   `json:"actor_id"`
	Action           string   `json:"action"`
	TargetType       string   `json:"target_type"`
	TargetID         string   `json:"target_id"`
	RequestID        string   `json:"request_id"`
	IdemRef          string   `json:"idem_ref"`
	SummaryBefore    string   `json:"summary_before"`
	SummaryAfter     string   `json:"summary_after"`
	Reason           string   `json:"reason"`
	SubjectIDs       []string `json:"subject_ids"`
	PrevHash         string   `json:"prev_hash"`
	Hash             string   `json:"hash"`
}

// AuditHeadSnapshot represents one audit_heads row.
type AuditHeadSnapshot struct {
	NetworkID string `json:"network_id"`
	Seq       int64  `json:"seq"`
	Hash      string `json:"hash"`
}

func (e AuditEventSnapshot) toDomain() *domain.AuditEvent {
	return &domain.AuditEvent{
		ID:            e.ID,
		NetworkID:     e.NetworkID,
		Seq:           e.Seq,
		OccurredAt:    time.UnixMilli(e.OccurredAtUnixMs).UTC(),
		ActorType:     domain.ActorType(e.ActorType),
		ActorID:       e.ActorID,
		Action:        e.Action,
		TargetType:    e.TargetType,
		TargetID:      e.TargetID,
		RequestID:     e.RequestID,
		IdemRef:       e.IdemRef,
		SummaryBefore: e.SummaryBefore,
		SummaryAfter:  e.SummaryAfter,
		Reason:        e.Reason,
		SubjectIDs:    append([]string(nil), e.SubjectIDs...),
		PrevHash:      e.PrevHash,
		Hash:          e.Hash,
	}
}

// ComputeAccountDigest computes the deterministic per-account balance digest
// matching internal/service/export.go byte-for-byte: SHA-256 of lines
// "<account_id>,<balance>\n" for all accounts with Balance != 0 sorted in
// ascending UTF-8 byte order of account ID.
func ComputeAccountDigest(accounts []AccountSnapshot) AccountDigest {
	sorted := make([]AccountSnapshot, len(accounts))
	copy(sorted, accounts)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	h := sha256.New()
	var nonZero int64
	for _, a := range sorted {
		if a.Balance != 0 {
			nonZero++
			_, _ = fmt.Fprintf(h, "%s,%d\n", a.ID, a.Balance)
		}
	}
	return AccountDigest{
		NonZero: nonZero,
		SHA256:  hex.EncodeToString(h.Sum(nil)),
	}
}

// VerifySnapshot performs pure offline verification of a single network's
// ledger snapshot, enforcing CPS-002 §9.1 invariants, exact big.Int balance
// and conservation checks, ±MaxBalance and policy bounds, posting legs,
// ledger_seq monotonicity, reversal caps and statuses, historical credit-limit
// witness replay, AuditHash chain & audit_heads integrity, and delimiter safety.
func VerifySnapshot(snap LedgerSnapshot) *VerificationResult {
	res := newResult()
	scope := scopeLabel(snap.NetworkID)

	res.addTrustAssumption(WarnLocalHashChainOnly)
	res.addTrustAssumption("snapshot verification evaluates only the supplied offline data without external witness attestation")
	res.addResidualRisk("a malicious operator with database write access could rewrite all ledger rows, audit hashes, and audit_heads consistently")

	res.addCheck("snapshot.schema_and_bounds")
	if snap.SchemaVersion != "" && snap.SchemaVersion != EvidenceSchemaVersion {
		res.addFailure(ErrSchemaUnsupported, "input", "critical", scope, "snapshot", snap.NetworkID, "CPS-017",
			fmt.Sprintf("unsupported snapshot schema_version %q", snap.SchemaVersion))
	}
	if snap.NetworkID == "" {
		res.addFailure(ErrInputInvalid, "input", "critical", "unknown", "network", "", "ARC-007",
			"snapshot network_id must be non-empty")
	}
	if snap.NetworkLedgerSeq < 0 {
		res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "network", snap.NetworkID, "DAT-016",
			fmt.Sprintf("network ledger_seq %d must be non-negative", snap.NetworkLedgerSeq))
	}
	if snap.PolicyVersion < 1 {
		res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "network", snap.NetworkID, "DOM-030",
			fmt.Sprintf("network policy_version %d must be >= 1", snap.PolicyVersion))
	}

	// Validate policies and index by version.
	policiesByVersion := make(map[int]PolicySnapshot, len(snap.Policies))
	for _, p := range snap.Policies {
		if p.Version < 1 {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "DOM-030",
				fmt.Sprintf("policy version %d must be >= 1", p.Version))
			continue
		}
		if _, dup := policiesByVersion[p.Version]; dup {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "DOM-030",
				fmt.Sprintf("duplicate policy version %d", p.Version))
			continue
		}
		if p.Decimals < 0 || p.Decimals > domain.MaxDecimals {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "DEC-050",
				fmt.Sprintf("policy v%d decimals %d outside 0..%d", p.Version, p.Decimals, domain.MaxDecimals))
		}
		if p.DefaultCreditLimit < 0 || p.DefaultCreditLimit > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "CPS-002",
				fmt.Sprintf("policy v%d default_credit_limit %d outside 0..%d", p.Version, p.DefaultCreditLimit, domain.MaxPolicyAmount))
		}
		if p.MaxTxAmount < 0 || p.MaxTxAmount > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "CPS-002",
				fmt.Sprintf("policy v%d max_tx_amount %d outside 0..%d", p.Version, p.MaxTxAmount, domain.MaxPolicyAmount))
		}
		if p.SignupGrant < 0 || p.SignupGrant > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "CPS-002",
				fmt.Sprintf("policy v%d signup_grant %d outside 0..%d", p.Version, p.SignupGrant, domain.MaxPolicyAmount))
		}
		if p.DualControlThreshold < 0 || p.DualControlThreshold > domain.MaxPolicyAmount {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "policy", fmt.Sprintf("v%d", p.Version), "CPS-002",
				fmt.Sprintf("policy v%d dual_control_threshold %d outside 0..%d", p.Version, p.DualControlThreshold, domain.MaxPolicyAmount))
		}
		policiesByVersion[p.Version] = p
	}
	if len(snap.Policies) > 0 && snap.PolicyVersion >= 1 {
		if _, ok := policiesByVersion[snap.PolicyVersion]; !ok {
			res.addFailure(ErrAdminPolicyViolation, "policy", "critical", scope, "network", snap.NetworkID, "DOM-030",
				fmt.Sprintf("active policy_version %d not present in snapshot policies", snap.PolicyVersion))
		}
	}

	// Validate accounts, system account uniqueness, balance bounds, and override bounds.
	res.addCheck("snapshot.accounts_and_system")
	accountsByID := make(map[string]AccountSnapshot, len(snap.Accounts))
	var systemAccounts int
	var totalBalances big.Int
	var tmpBig big.Int
	for _, a := range snap.Accounts {
		if a.ID == "" {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "account", "", "DAT-002", "account id must be non-empty")
			continue
		}
		if _, dup := accountsByID[a.ID]; dup {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "account", a.ID, "DAT-002", "duplicate account id "+a.ID)
			continue
		}
		if a.NetworkID != snap.NetworkID {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "account", a.ID, "ARC-007",
				fmt.Sprintf("account %s belongs to network %q, expected %q", a.ID, a.NetworkID, snap.NetworkID))
		}
		if a.IsSystem {
			systemAccounts++
			if a.MemberID != "" {
				res.addFailure(ErrSystemAccountViolation, "ledger", "critical", scope, "account", a.ID, "DOM-026",
					fmt.Sprintf("system account %s must not have member_id %q", a.ID, a.MemberID))
			}
		} else if a.MemberID == "" {
			res.addFailure(ErrSystemAccountViolation, "ledger", "critical", scope, "account", a.ID, "DOM-004",
				fmt.Sprintf("non-system account %s must have a member_id", a.ID))
		}
		if a.Balance > domain.MaxBalance || a.Balance < -domain.MaxBalance {
			res.addFailure(ErrBalanceBoundExceeded, "ledger", "critical", scope, "account", a.ID, "A3-03",
				fmt.Sprintf("account %s cached balance %d exceeds bound +-%d", a.ID, a.Balance, domain.MaxBalance))
		}
		if a.LimitOverride != nil && (*a.LimitOverride < 0 || *a.LimitOverride > domain.MaxPolicyAmount) {
			res.addFailure(ErrCreditLimitViolation, "ledger", "critical", scope, "account", a.ID, "CPS-002",
				fmt.Sprintf("account %s limit_override %d outside 0..%d", a.ID, *a.LimitOverride, domain.MaxPolicyAmount))
		}
		if a.LimitOverride == nil && a.LimitOverrideUntilUnixMs != nil {
			res.addFailure(ErrCreditLimitViolation, "ledger", "critical", scope, "account", a.ID, "CPS-002",
				fmt.Sprintf("account %s has limit_override_until without limit_override", a.ID))
		}
		accountsByID[a.ID] = a
		totalBalances.Add(&totalBalances, tmpBig.SetInt64(a.Balance))
	}
	if systemAccounts != 1 {
		res.addFailure(ErrSystemAccountViolation, "ledger", "critical", scope, "network", snap.NetworkID, "DOM-026",
			fmt.Sprintf("network must have exactly 1 system account, found %d", systemAccounts))
	}

	// Validate transactions and index by ID.
	res.addCheck("snapshot.transactions_and_double_entry")
	txsByID := make(map[string]TransactionSnapshot, len(snap.Transactions))
	for _, tx := range snap.Transactions {
		if tx.ID == "" {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", "", "DAT-002", "transaction id must be non-empty")
			continue
		}
		if _, dup := txsByID[tx.ID]; dup {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "DAT-002", "duplicate transaction id "+tx.ID)
			continue
		}
		if tx.NetworkID != snap.NetworkID {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "ARC-007",
				fmt.Sprintf("transaction %s belongs to network %q, expected %q", tx.ID, tx.NetworkID, snap.NetworkID))
		}
		if tx.Status == "accepted" {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "DEC-036",
				fmt.Sprintf("transaction %s has forbidden persisted status 'accepted'", tx.ID))
		} else if !isValidPersistedTxStatus(tx.Status) {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "DOM-010",
				fmt.Sprintf("transaction %s has unknown status %q", tx.ID, tx.Status))
		}
		if !isValidTxKind(tx.Kind) {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "transaction", tx.ID, "DOM-009",
				fmt.Sprintf("transaction %s has unknown kind %q", tx.ID, tx.Kind))
		}
		if tx.Amount <= 0 {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-7",
				fmt.Sprintf("transaction %s amount %d must be strictly positive", tx.ID, tx.Amount))
		}
		if tx.PayerAccountID == tx.PayeeAccountID {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
				fmt.Sprintf("transaction %s payer and payee account %s must differ", tx.ID, tx.PayerAccountID))
		}
		if _, ok := accountsByID[tx.PayerAccountID]; !ok {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
				fmt.Sprintf("transaction %s references unknown payer account %s", tx.ID, tx.PayerAccountID))
		}
		if _, ok := accountsByID[tx.PayeeAccountID]; !ok {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
				fmt.Sprintf("transaction %s references unknown payee account %s", tx.ID, tx.PayeeAccountID))
		}
		if tx.Kind == string(domain.KindReversal) && tx.OriginalTxID == "" {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-019",
				fmt.Sprintf("reversal transaction %s missing original_tx_id", tx.ID))
		}
		if tx.Kind != string(domain.KindReversal) && tx.OriginalTxID != "" {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-019",
				fmt.Sprintf("non-reversal transaction %s must not carry original_tx_id %s", tx.ID, tx.OriginalTxID))
		}
		txsByID[tx.ID] = tx
	}

	// Validate entries, accumulate per-account sums and network entry sum using exact big.Int.
	entriesByID := make(map[string]EntrySnapshot, len(snap.Entries))
	entriesByTx := make(map[string][]EntrySnapshot, len(snap.Transactions))
	entrySumByAccount := make(map[string]*big.Int, len(snap.Accounts))
	var totalEntries big.Int
	var maxEntrySeq int64

	for _, e := range snap.Entries {
		if e.ID == "" {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "entry", "", "DAT-002", "entry id must be non-empty")
			continue
		}
		if _, dup := entriesByID[e.ID]; dup {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "entry", e.ID, "DAT-002", "duplicate entry id "+e.ID)
			continue
		}
		entriesByID[e.ID] = e
		if e.NetworkID != snap.NetworkID {
			res.addFailure(ErrInputInvalid, "ledger", "critical", scope, "entry", e.ID, "ARC-007",
				fmt.Sprintf("entry %s belongs to network %q, expected %q", e.ID, e.NetworkID, snap.NetworkID))
		}
		if e.Amount == 0 {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "entry", e.ID, "LED-7",
				fmt.Sprintf("entry %s amount must be non-zero", e.ID))
		}
		if e.LedgerSeq <= 0 {
			res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "entry", e.ID, "DAT-016",
				fmt.Sprintf("entry %s ledger_seq %d must be strictly positive", e.ID, e.LedgerSeq))
		} else if e.LedgerSeq > maxEntrySeq {
			maxEntrySeq = e.LedgerSeq
		}
		if _, ok := accountsByID[e.AccountID]; !ok {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "entry", e.ID, "LED-3",
				fmt.Sprintf("entry %s references unknown account %s", e.ID, e.AccountID))
		}
		if _, ok := txsByID[e.TxID]; !ok {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "entry", e.ID, "LED-1",
				fmt.Sprintf("orphaned entry %s references missing transaction %s", e.ID, e.TxID))
		}
		entriesByTx[e.TxID] = append(entriesByTx[e.TxID], e)
		accSum := entrySumByAccount[e.AccountID]
		if accSum == nil {
			accSum = new(big.Int)
			entrySumByAccount[e.AccountID] = accSum
		}
		accSum.Add(accSum, tmpBig.SetInt64(e.Amount))
		totalEntries.Add(&totalEntries, tmpBig.SetInt64(e.Amount))
	}

	if snap.NetworkLedgerSeq < maxEntrySeq {
		res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "network", snap.NetworkID, "DAT-016",
			fmt.Sprintf("network ledger_seq %d is behind max entry ledger_seq %d", snap.NetworkLedgerSeq, maxEntrySeq))
	}

	// Verify per-transaction double-entry legs and monotonic posted ledger_seq.
	seenTxSeq := make(map[int64]string)
	var txSum, posAmt, negAmt big.Int
	for _, tx := range snap.Transactions {
		es := entriesByTx[tx.ID]
		posted := isSnapshotPostedStatus(tx.Status)
		if !posted {
			if len(es) != 0 {
				res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
					fmt.Sprintf("unposted transaction %s (%s) must have 0 entries, found %d", tx.ID, tx.Status, len(es)))
			}
			if tx.LedgerSeq != 0 {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "transaction", tx.ID, "DAT-016",
					fmt.Sprintf("unposted transaction %s (%s) must have ledger_seq 0, found %d", tx.ID, tx.Status, tx.LedgerSeq))
			}
			continue
		}
		if tx.LedgerSeq <= 0 {
			res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "transaction", tx.ID, "DAT-016",
				fmt.Sprintf("posted transaction %s (%s) must have positive ledger_seq, found %d", tx.ID, tx.Status, tx.LedgerSeq))
		} else {
			if tx.LedgerSeq > snap.NetworkLedgerSeq {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "transaction", tx.ID, "DAT-016",
					fmt.Sprintf("transaction %s ledger_seq %d exceeds network ledger_seq %d", tx.ID, tx.LedgerSeq, snap.NetworkLedgerSeq))
			}
			if otherTx, exists := seenTxSeq[tx.LedgerSeq]; exists {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "transaction", tx.ID, "DAT-016",
					fmt.Sprintf("duplicate posted ledger_seq %d shared by transactions %s and %s", tx.LedgerSeq, otherTx, tx.ID))
			} else {
				seenTxSeq[tx.LedgerSeq] = tx.ID
			}
		}

		txSum.SetInt64(0)
		for _, e := range es {
			txSum.Add(&txSum, tmpBig.SetInt64(e.Amount))
		}
		if len(es) != 2 || txSum.Sign() != 0 {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
				fmt.Sprintf("posted transaction %s (%s) has %d entries summing to %s", tx.ID, tx.Status, len(es), txSum.String()))
			continue
		}
		posAmt.SetInt64(tx.Amount)
		negAmt.Neg(&posAmt)
		var payerLeg, payeeLeg int
		for _, e := range es {
			tmpBig.SetInt64(e.Amount)
			if e.AccountID == tx.PayerAccountID && tmpBig.Cmp(&negAmt) == 0 {
				payerLeg++
			}
			if e.AccountID == tx.PayeeAccountID && tmpBig.Cmp(&posAmt) == 0 {
				payeeLeg++
			}
			if tx.LedgerSeq > 0 && e.LedgerSeq != tx.LedgerSeq {
				res.addFailure(ErrLedgerSeqViolation, "ledger", "critical", scope, "entry", e.ID, "DAT-016",
					fmt.Sprintf("entry %s ledger_seq %d does not match transaction %s ledger_seq %d", e.ID, e.LedgerSeq, tx.ID, tx.LedgerSeq))
			}
		}
		if payerLeg != 1 || payeeLeg != 1 {
			res.addFailure(ErrDoubleEntryViolation, "ledger", "critical", scope, "transaction", tx.ID, "LED-1",
				fmt.Sprintf("posted transaction %s (%s) entries do not match payer %s (-%d) and payee %s (+%d)",
					tx.ID, tx.Status, tx.PayerAccountID, tx.Amount, tx.PayeeAccountID, tx.Amount))
		}
	}

	// Verify cached balances vs entry sums (LED-3) and zero-sum totals (LED-1).
	res.addCheck("snapshot.balance_derivability_and_conservation")
	var zeroBig, cachedBig big.Int
	for _, a := range snap.Accounts {
		sum := entrySumByAccount[a.ID]
		if sum == nil {
			sum = &zeroBig
		}
		if cachedBig.SetInt64(a.Balance).Cmp(sum) != 0 {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "account", a.ID, "LED-3",
				fmt.Sprintf("account %s cached balance %d != exact entry sum %s", a.ID, a.Balance, sum.String()))
		}
	}
	if totalBalances.Sign() != 0 || totalEntries.Sign() != 0 {
		res.addFailure(ErrConservationViolation, "ledger", "critical", scope, "network", snap.NetworkID, "LED-1",
			fmt.Sprintf("network totals not zero: balances=%s entries=%s", totalBalances.String(), totalEntries.String()))
	}

	// Verify reversal accounting and status consistency (DOM-020 / DEC-040).
	res.addCheck("snapshot.reversals")
	revSumByOrig := make(map[string]*big.Int)
	for _, tx := range snap.Transactions {
		if tx.Kind != string(domain.KindReversal) {
			continue
		}
		orig, ok := txsByID[tx.OriginalTxID]
		if !ok {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-019",
				fmt.Sprintf("reversal %s references missing original transaction %s", tx.ID, tx.OriginalTxID))
			continue
		}
		if orig.Kind == string(domain.KindReversal) {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-019",
				fmt.Sprintf("reversal %s cannot reverse another reversal %s", tx.ID, orig.ID))
		}
		if tx.PayerAccountID != orig.PayeeAccountID || tx.PayeeAccountID != orig.PayerAccountID {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-019",
				fmt.Sprintf("reversal %s accounts (%s -> %s) do not invert original %s (%s -> %s)",
					tx.ID, tx.PayerAccountID, tx.PayeeAccountID, orig.ID, orig.PayerAccountID, orig.PayeeAccountID))
		}
		if tx.Status == string(domain.TxCompleted) {
			s := revSumByOrig[tx.OriginalTxID]
			if s == nil {
				s = new(big.Int)
				revSumByOrig[tx.OriginalTxID] = s
			}
			s.Add(s, tmpBig.SetInt64(tx.Amount))
		}
	}
	for _, tx := range snap.Transactions {
		if tx.Kind == string(domain.KindReversal) {
			continue
		}
		revSum := revSumByOrig[tx.ID]
		if revSum == nil {
			revSum = &zeroBig
		}
		if tmpBig.SetInt64(tx.ReversedTotal).Cmp(revSum) != 0 {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-020",
				fmt.Sprintf("transaction %s reversed_total %d != sum of completed reversals %s", tx.ID, tx.ReversedTotal, revSum.String()))
		}
		if tx.ReversedTotal < 0 || tx.ReversedTotal > tx.Amount {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DEC-040",
				fmt.Sprintf("transaction %s reversed_total %d outside 0..%d", tx.ID, tx.ReversedTotal, tx.Amount))
		}
		if tx.Amount > 0 {
			if tx.Status == string(domain.TxReversed) && tx.ReversedTotal != tx.Amount {
				res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DEC-040",
					fmt.Sprintf("transaction %s has status reversed but reversed_total %d != amount %d", tx.ID, tx.ReversedTotal, tx.Amount))
			}
			if tx.Status != string(domain.TxReversed) && tx.ReversedTotal == tx.Amount {
				res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DEC-040",
					fmt.Sprintf("transaction %s has reversed_total %d == amount %d but status is %s", tx.ID, tx.ReversedTotal, tx.Amount, tx.Status))
			}
		}
		if tx.ReversedTotal > 0 && !isSnapshotPostedStatus(tx.Status) {
			res.addFailure(ErrReversalMismatch, "ledger", "critical", scope, "transaction", tx.ID, "DOM-020",
				fmt.Sprintf("unposted transaction %s (%s) has non-zero reversed_total %d", tx.ID, tx.Status, tx.ReversedTotal))
		}
	}

	// Historical credit-limit replay (LED-5 / migration 0024).
	if !snap.LegacyCreditLimitsWithoutWitness {
		verifySnapshotCreditLimits(snap, accountsByID, policiesByVersion, entriesByID, res)
	}

	// Audit chain, delimiter safety, and audit_head verification (LED-6 / CPS-013 §2-3).
	auditRes := verifyAuditChainSlice(snap.NetworkID, snap.AuditEvents, snap.AuditHead, snap.LegacyAuditWithoutHead)
	res.merge(auditRes)

	// Deterministic AccountDigest matching service/export.go.
	res.addCheck("snapshot.account_digest")
	digest := ComputeAccountDigest(snap.Accounts)
	res.AccountDigest = &digest
	if snap.ExpectedAccountDigest != nil {
		if digest.NonZero != snap.ExpectedAccountDigest.NonZero || !ctEqualString(digest.SHA256, snap.ExpectedAccountDigest.SHA256) {
			res.addFailure(ErrBalanceMismatch, "ledger", "critical", scope, "network", snap.NetworkID, "GOV-022",
				fmt.Sprintf("computed account digest (nonzero=%d sha256=%s) != expected (nonzero=%d sha256=%s)",
					digest.NonZero, digest.SHA256, snap.ExpectedAccountDigest.NonZero, snap.ExpectedAccountDigest.SHA256))
		}
	}

	res.Stats["accounts"] = int64(len(snap.Accounts))
	res.Stats["transactions"] = int64(len(snap.Transactions))
	res.Stats["entries"] = int64(len(snap.Entries))
	res.Stats["audit_events"] = int64(len(snap.AuditEvents))

	return res.finalize(GuaranteeSelfConsistentOnly)
}

func verifySnapshotCreditLimits(
	snap LedgerSnapshot,
	accountsByID map[string]AccountSnapshot,
	policiesByVersion map[int]PolicySnapshot,
	entriesByID map[string]EntrySnapshot,
	res *VerificationResult,
) {
	scope := scopeLabel(snap.NetworkID)
	res.addCheck("snapshot.historical_credit_limits")

	witnessByEntry := make(map[string]CreditWitnessSnapshot, len(snap.CreditWitnesses))
	for _, w := range snap.CreditWitnesses {
		if w.EntryID == "" {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "credit_witness", "", "LED-5",
				"credit witness has empty entry_id")
			continue
		}
		if _, dup := witnessByEntry[w.EntryID]; dup {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "credit_witness", w.EntryID, "LED-5",
				"duplicate credit witness for entry "+w.EntryID)
			continue
		}
		if w.NetworkID != snap.NetworkID {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "credit_witness", w.EntryID, "LED-5",
				fmt.Sprintf("credit witness for entry %s belongs to network %q, expected %q", w.EntryID, w.NetworkID, snap.NetworkID))
		}
		if _, exists := entriesByID[w.EntryID]; !exists {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "credit_witness", w.EntryID, "LED-5",
				"credit witness references missing entry "+w.EntryID)
		}
		witnessByEntry[w.EntryID] = w
	}

	sortedEntries := make([]EntrySnapshot, len(snap.Entries))
	copy(sortedEntries, snap.Entries)
	sort.Slice(sortedEntries, func(i, j int) bool {
		if sortedEntries[i].AccountID != sortedEntries[j].AccountID {
			return sortedEntries[i].AccountID < sortedEntries[j].AccountID
		}
		if sortedEntries[i].LedgerSeq != sortedEntries[j].LedgerSeq {
			return sortedEntries[i].LedgerSeq < sortedEntries[j].LedgerSeq
		}
		return sortedEntries[i].ID < sortedEntries[j].ID
	})

	var maxBal, minBal, balance, amt, next, limitFloor big.Int
	maxBal.SetInt64(domain.MaxBalance)
	minBal.SetInt64(-domain.MaxBalance)
	var curAcct string
	var legacyDebits, checkedDebits, systemDebits, unverifiableDebits int64

	for _, e := range sortedEntries {
		if e.AccountID != curAcct {
			curAcct = e.AccountID
			balance.SetInt64(0)
		}
		next.Add(&balance, amt.SetInt64(e.Amount))
		if next.Cmp(&maxBal) > 0 || next.Cmp(&minBal) < 0 {
			res.addFailure(ErrBalanceBoundExceeded, "ledger", "critical", scope, "account", e.AccountID, "A3-03",
				fmt.Sprintf("entry %s leaves account %s at %s outside bound +-%d", e.ID, e.AccountID, next.String(), domain.MaxBalance))
		}
		w, hasWitness := witnessByEntry[e.ID]
		if e.Amount >= 0 {
			if hasWitness {
				res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
					fmt.Sprintf("non-debit entry %s must not carry credit witness", e.ID))
			}
			balance.Set(&next)
			continue
		}
		if !hasWitness {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("forward debit entry %s has no immutable credit witness", e.ID))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		if w.LegacyUnverified {
			if w.CheckedAtUnixMs != nil || w.PolicyVersion != nil || w.BalanceBefore != nil ||
				w.IsSystem != nil || w.LimitOverride != nil || w.LimitOverrideUntilUnixMs != nil || w.EffectiveLimit != nil {
				res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
					fmt.Sprintf("legacy unverified marker for entry %s must not contain invented decision inputs", e.ID))
			}
			legacyDebits++
			balance.Set(&next)
			continue
		}
		if w.CheckedAtUnixMs == nil || w.PolicyVersion == nil || w.BalanceBefore == nil || w.IsSystem == nil || w.EffectiveLimit == nil {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s is missing required decision inputs", e.ID))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		if *w.EffectiveLimit < 0 || *w.EffectiveLimit > domain.MaxPolicyAmount {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s has out-of-range effective_limit %d", e.ID, *w.EffectiveLimit))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		if w.LimitOverride != nil && (*w.LimitOverride < 0 || *w.LimitOverride > domain.MaxPolicyAmount) {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s has out-of-range limit_override %d", e.ID, *w.LimitOverride))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		if w.LimitOverride == nil && w.LimitOverrideUntilUnixMs != nil {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s has limit_override_until without limit_override", e.ID))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		acct, acctExists := accountsByID[e.AccountID]
		if !acctExists || *w.CheckedAtUnixMs != e.PostedAtUnixMs || *w.IsSystem != acct.IsSystem {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s does not match entry posting time or account system flag", e.ID))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		pol, polExists := policiesByVersion[*w.PolicyVersion]
		if !polExists {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s references missing policy version %d", e.ID, *w.PolicyVersion))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		var overrideUntil *time.Time
		if w.LimitOverrideUntilUnixMs != nil {
			t := time.UnixMilli(*w.LimitOverrideUntilUnixMs).UTC()
			overrideUntil = &t
		}
		checkedAt := time.UnixMilli(*w.CheckedAtUnixMs).UTC()
		payer := domain.Account{LimitOverride: w.LimitOverride, LimitOverrideExpires: overrideUntil}
		recomputedLimit := payer.EffectiveLimit(pol.DefaultCreditLimit, checkedAt)
		if recomputedLimit < 0 || recomputedLimit != *w.EffectiveLimit {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s effective_limit %d != recomputed %d", e.ID, *w.EffectiveLimit, recomputedLimit))
			unverifiableDebits++
			balance.Set(&next)
			continue
		}
		if !balance.IsInt64() || balance.Int64() != *w.BalanceBefore {
			res.addFailure(ErrCreditWitnessInvalid, "ledger", "critical", scope, "entry", e.ID, "LED-5",
				fmt.Sprintf("credit witness for entry %s balance_before %d != reconstructed %s", e.ID, *w.BalanceBefore, balance.String()))
		}
		if *w.IsSystem {
			systemDebits++
		} else {
			checkedDebits++
			limitFloor.SetInt64(-recomputedLimit)
			if next.Cmp(&limitFloor) < 0 {
				res.addFailure(ErrCreditLimitViolation, "ledger", "critical", scope, "entry", e.ID, "LED-5",
					fmt.Sprintf("debit entry %s leaves account %s at %s below effective limit %d", e.ID, e.AccountID, next.String(), recomputedLimit))
			}
		}
		balance.Set(&next)
	}

	res.Stats["checked_debits"] = checkedDebits
	res.Stats["system_debits"] = systemDebits
	res.Stats["legacy_unverified_debits"] = legacyDebits
	res.Stats["unverifiable_debits"] = unverifiableDebits
	covStatus := "complete"
	if legacyDebits > 0 || unverifiableDebits > 0 {
		covStatus = "partial"
	}
	res.HistoricalLimitCoverage = &HistoricalLimitCoverage{
		Status:                 covStatus,
		CheckedDebits:          checkedDebits,
		SystemDebits:           systemDebits,
		LegacyUnverifiedDebits: legacyDebits,
		UnverifiableDebits:     unverifiableDebits,
	}
	if legacyDebits > 0 {
		res.addResidualRisk(fmt.Sprintf("%d historical debit(s) carry legacy_unverified markers; historical credit-limit coverage is partial", legacyDebits))
	}
}

func verifyAuditChainSlice(scopeNetID string, events []AuditEventSnapshot, head *AuditHeadSnapshot, legacyWithoutHead bool) *VerificationResult {
	res := newResult()
	scope := scopeLabel(scopeNetID)
	res.addCheck("audit.hash_chain_and_delimiters")
	res.addTrustAssumption(WarnLocalHashChainOnly)

	var after int64
	prev := ""
	for _, ev := range events {
		entityID := ev.ID
		if entityID == "" {
			entityID = fmt.Sprintf("%s:%d", scope, ev.Seq)
		}
		if ev.NetworkID != scopeNetID {
			res.addFailure(ErrAuditChainBroken, "audit", "critical", scope, "audit_event", entityID, "CPS-013",
				fmt.Sprintf("audit event %s has network_id %q, expected %q", entityID, ev.NetworkID, scopeNetID))
		}
		// CPS-013 §2.2 delimiter safety: no field may contain 0x1F; no SubjectID may contain ','.
		if badField := findAuditDelimiterViolation(ev); badField != "" {
			res.addFailure(ErrAuditDelimiterViolation, "audit", "critical", scope, "audit_event", entityID, "CPS-013§2.2",
				fmt.Sprintf("audit event %s contains forbidden framing delimiter in field %s", entityID, badField))
		}
		if ev.Seq != after+1 {
			res.addFailure(ErrAuditSequenceGap, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("audit sequence gap: got seq %d, expected %d", ev.Seq, after+1))
		}
		if !ctEqualString(ev.PrevHash, prev) {
			res.addFailure(ErrAuditChainBroken, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("audit event %d prev_hash does not match previous event hash", ev.Seq))
		}
		wantHash := integrity.AuditHash(ev.toDomain())
		if !ctEqualString(wantHash, ev.Hash) {
			res.addFailure(ErrAuditHashMismatch, "audit", "critical", scope, "audit_event", entityID, "DAT-030",
				fmt.Sprintf("audit event %d content hash mismatch", ev.Seq))
		}
		after, prev = ev.Seq, ev.Hash
	}

	if !legacyWithoutHead {
		res.addCheck("audit.head_consistency")
		switch {
		case head == nil && after > 0:
			res.addFailure(ErrAuditHeadMismatch, "audit", "critical", scope, "audit_head", scope, "SA-09",
				fmt.Sprintf("audit head missing while chain ends at seq %d", after))
		case head != nil && head.NetworkID != "" && head.NetworkID != scopeNetID:
			res.addFailure(ErrAuditHeadMismatch, "audit", "critical", scope, "audit_head", scope, "SA-09",
				fmt.Sprintf("audit head network_id %q does not match scope %q", head.NetworkID, scopeNetID))
		case head != nil && head.Seq <= 0:
			res.addFailure(ErrAuditHeadMismatch, "audit", "critical", scope, "audit_head", scope, "SA-09",
				fmt.Sprintf("audit head has invalid non-positive seq %d", head.Seq))
		case head != nil && (head.Seq != after || !ctEqualString(head.Hash, prev)):
			res.addFailure(ErrAuditHeadMismatch, "audit", "critical", scope, "audit_head", scope, "SA-09",
				fmt.Sprintf("audit chain ends at seq %d but recorded head is seq %d (or hash differs)", after, head.Seq))
		}
	}
	return res.finalize(GuaranteeSelfConsistentOnly)
}

func findAuditDelimiterViolation(e AuditEventSnapshot) string {
	fields := []struct {
		name  string
		value string
	}{
		{"prev_hash", e.PrevHash},
		{"id", e.ID},
		{"network_id", e.NetworkID},
		{"actor_type", e.ActorType},
		{"actor_id", e.ActorID},
		{"action", e.Action},
		{"target_type", e.TargetType},
		{"target_id", e.TargetID},
		{"request_id", e.RequestID},
		{"idem_ref", e.IdemRef},
		{"summary_before", e.SummaryBefore},
		{"summary_after", e.SummaryAfter},
		{"reason", e.Reason},
	}
	for _, f := range fields {
		if hasUnitSeparator(f.value) {
			return f.name
		}
	}
	for _, subj := range e.SubjectIDs {
		if hasUnitSeparator(subj) || strings.IndexByte(subj, ',') >= 0 {
			return "subject_ids"
		}
	}
	return ""
}

func isValidPersistedTxStatus(s string) bool {
	switch s {
	case string(domain.TxProposed), string(domain.TxCompleted), string(domain.TxDeclined),
		string(domain.TxCancelled), string(domain.TxExpired), string(domain.TxDisputed), string(domain.TxReversed):
		return true
	default:
		return false
	}
}

func isSnapshotPostedStatus(s string) bool {
	return s == string(domain.TxCompleted) || s == string(domain.TxDisputed) || s == string(domain.TxReversed)
}

func isValidTxKind(k string) bool {
	switch k {
	case string(domain.KindTrade), string(domain.KindReversal), string(domain.KindAdjustment), string(domain.KindGrant):
		return true
	default:
		return false
	}
}
