package statecommit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"slices"
)

// MaxBalance bounds the magnitude of any cached account balance (±2^62),
// matching Circula's domain money bound.
const MaxBalance int64 = 1 << 62

var (
	// ErrInvalidAccount indicates a structurally invalid account (e.g. empty ID).
	ErrInvalidAccount = errors.New("statecommit: invalid account")

	// ErrDuplicateAccount indicates two AccountState records shared an AccountID.
	ErrDuplicateAccount = errors.New("statecommit: duplicate account_id")

	// ErrInvalidSystemAccount indicates zero or multiple IsSystem accounts in a
	// non-empty account set.
	ErrInvalidSystemAccount = errors.New("statecommit: non-empty snapshot must have exactly one system account")

	// ErrBalanceOutOfBounds indicates an account balance outside ±MaxBalance.
	ErrBalanceOutOfBounds = errors.New("statecommit: account balance exceeds ±MaxBalance")

	// ErrBalanceAdjustment indicates an account's cached Balance disagrees with
	// the exact big.Int sum of its Entries (unauthorized balance adjustment).
	ErrBalanceAdjustment = errors.New("statecommit: cached account balance does not match entry sum")

	// ErrConservationViolation indicates that network account balances or ledger
	// entries fail exact big.Int zero-sum conservation.
	ErrConservationViolation = errors.New("statecommit: zero-sum conservation violated")

	// ErrEntryTampered indicates a malformed, duplicated, zero-amount,
	// self-loop, single-sided, or unbalanced EntryRecord.
	ErrEntryTampered = errors.New("statecommit: ledger entry tampered or unbalanced")

	// ErrUnknownAccount indicates an EntryRecord references an AccountID absent
	// from the snapshot's account set.
	ErrUnknownAccount = errors.New("statecommit: entry references unknown account_id")

	// ErrSequenceViolation indicates a negative, duplicate, gapped, unordered,
	// out-of-range, or regressed LedgerSeq or AuditSeq.
	ErrSequenceViolation = errors.New("statecommit: sequence invariant violated")

	// ErrInvalidAuditHash indicates a malformed audit hash (must be 64 lowercase
	// hex characters when audit_seq > 0, or empty when audit_seq == 0).
	ErrInvalidAuditHash = errors.New("statecommit: invalid audit hash")

	// ErrCommitmentMismatch indicates a snapshot's recomputed StateCommitment
	// does not match the expected StateCommitment.
	ErrCommitmentMismatch = errors.New("statecommit: state commitment mismatch")

	// ErrCrossNetworkReplay indicates a commitment, transition, or checkpoint
	// from one network_id was presented under a different network_id.
	ErrCrossNetworkReplay = errors.New("statecommit: cross-network replay detected")

	// ErrCrossInstanceReplay indicates a commitment, transition, or checkpoint
	// from one instance_id was presented under a different instance_id.
	ErrCrossInstanceReplay = errors.New("statecommit: cross-instance replay detected")

	// ErrProtocolVersionMismatch indicates a commitment, transition, or
	// checkpoint carried an incompatible protocol_version.
	ErrProtocolVersionMismatch = errors.New("statecommit: protocol version mismatch")

	// ErrTransitionInvalid indicates a malformed LedgerTransition record.
	ErrTransitionInvalid = errors.New("statecommit: invalid ledger transition")

	// ErrTransitionHashMismatch indicates a LedgerTransition's TransitionHash
	// does not match its recomputed domain-separated digest.
	ErrTransitionHashMismatch = errors.New("statecommit: transition hash mismatch")

	// ErrTransitionChainBroken indicates broken PrevCommitmentHash ->
	// NextCommitmentHash continuity across transitions.
	ErrTransitionChainBroken = errors.New("statecommit: transition chain broken")

	// ErrDuplicateTransition indicates a replayed TxID or TransitionHash inside
	// a transition chain.
	ErrDuplicateTransition = errors.New("statecommit: duplicate or replayed transition")
)

// AccountState is the canonical commitment view of one ledger account.
type AccountState struct {
	AccountID string `json:"account_id"`
	IsSystem  bool   `json:"is_system"`
	Balance   int64  `json:"balance"`
}

// EntryRecord is the canonical commitment view of one immutable ledger entry.
type EntryRecord struct {
	EntryID    string `json:"entry_id"`
	TxID       string `json:"tx_id"`
	AccountID  string `json:"account_id"`
	LedgerSeq  int64  `json:"ledger_seq"`
	Amount     int64  `json:"amount"`
	PostedAtMs int64  `json:"posted_at_ms"`
}

// AuditAnchorPoint is one sequential point on the scope's audit hash chain.
type AuditAnchorPoint struct {
	Seq  int64  `json:"seq"`
	Hash string `json:"hash"`
}

// LedgerSnapshotInput is the full, self-contained snapshot of one network scope
// used to derive and verify a canonical StateCommitment.
type LedgerSnapshotInput struct {
	Context   DomainContext      `json:"context"`
	LedgerSeq int64              `json:"ledger_seq"`
	Accounts  []AccountState     `json:"accounts"`
	Entries   []EntryRecord      `json:"entries"`
	Audit     []AuditAnchorPoint `json:"audit"`
}

// StateCommitment is the canonical cryptographic commitment to a network's
// verified accounts, entries, and audit chain state.
type StateCommitment struct {
	ProtocolVersion string `json:"protocol_version"`
	InstanceID      string `json:"instance_id"`
	NetworkID       string `json:"network_id"`
	LedgerSeq       int64  `json:"ledger_seq"`
	AuditSeq        int64  `json:"audit_seq"`
	AuditHash       string `json:"audit_hash"`
	AccountCount    int64  `json:"account_count"`
	EntryCount      int64  `json:"entry_count"`
	AccountsRoot    string `json:"accounts_root"`
	EntriesRoot     string `json:"entries_root"`
	AuditRoot       string `json:"audit_root"`
	CommitmentHash  string `json:"commitment_hash"`
}

// DomainContext extracts the commitment's DomainContext binding.
func (c StateCommitment) DomainContext() DomainContext {
	return DomainContext{
		ProtocolVersion: c.ProtocolVersion,
		InstanceID:      c.InstanceID,
		NetworkID:       c.NetworkID,
	}
}

// HashAccountLeaf computes the domain-separated Merkle leaf hash for an AccountState.
func HashAccountLeaf(a AccountState) [32]byte {
	buf := make([]byte, 0, 8+len(a.AccountID)+1+8)
	buf = AppendString(buf, a.AccountID)
	buf = AppendBool(buf, a.IsSystem)
	buf = AppendInt64(buf, a.Balance)
	return HashMerkleLeaf(MerkleDomainAccountV1, buf)
}

// HashEntryLeaf computes the domain-separated Merkle leaf hash for an EntryRecord.
func HashEntryLeaf(e EntryRecord) [32]byte {
	buf := make([]byte, 0, 24+len(e.EntryID)+len(e.TxID)+len(e.AccountID)+24)
	buf = AppendString(buf, e.EntryID)
	buf = AppendString(buf, e.TxID)
	buf = AppendString(buf, e.AccountID)
	buf = AppendInt64(buf, e.LedgerSeq)
	buf = AppendInt64(buf, e.Amount)
	buf = AppendInt64(buf, e.PostedAtMs)
	return HashMerkleLeaf(MerkleDomainEntryV1, buf)
}

// HashAuditLeaf computes the domain-separated Merkle leaf hash for an AuditAnchorPoint.
func HashAuditLeaf(p AuditAnchorPoint) [32]byte {
	buf := make([]byte, 0, 16+len(p.Hash))
	buf = AppendInt64(buf, p.Seq)
	buf = AppendString(buf, p.Hash)
	return HashMerkleLeaf(MerkleDomainAuditV1, buf)
}

// CanonicalStateCommitmentBytes encodes every committed field of c (excluding
// CommitmentHash itself) using domain-separated length-prefixed binary framing.
func CanonicalStateCommitmentBytes(c StateCommitment) []byte {
	capHint := len(DomainStateCommitmentV1) +
		24 + len(c.ProtocolVersion) + len(c.InstanceID) + len(c.NetworkID) +
		8 + 8 + 8 + len(c.AuditHash) + 8 + 8 +
		24 + len(c.AccountsRoot) + len(c.EntriesRoot) + len(c.AuditRoot)
	out := make([]byte, 0, capHint)
	out = append(out, DomainStateCommitmentV1...)
	out = AppendDomainContext(out, c.DomainContext())
	out = AppendInt64(out, c.LedgerSeq)
	out = AppendInt64(out, c.AuditSeq)
	out = AppendString(out, c.AuditHash)
	out = AppendInt64(out, c.AccountCount)
	out = AppendInt64(out, c.EntryCount)
	out = AppendString(out, c.AccountsRoot)
	out = AppendString(out, c.EntriesRoot)
	out = AppendString(out, c.AuditRoot)
	return out
}

// ComputeCommitmentHash returns the lowercase 64-hex SHA-256 commitment digest
// over CanonicalStateCommitmentBytes(c).
func ComputeCommitmentHash(c StateCommitment) string {
	sum := sha256.Sum256(CanonicalStateCommitmentBytes(c))
	return hex.EncodeToString(sum[:])
}

// BuildStateCommitment validates all domain, sequence, audit, and exact big.Int
// accounting invariants on in, canonicalizes accounts, entries, and audit
// points, builds their RFC 6962 Merkle roots, and computes CommitmentHash.
func BuildStateCommitment(in LedgerSnapshotInput) (*StateCommitment, error) {
	if err := in.Context.Validate(); err != nil {
		return nil, err
	}
	if in.LedgerSeq < 0 {
		return nil, fmt.Errorf("%w: negative ledger_seq %d", ErrSequenceViolation, in.LedgerSeq)
	}

	// 1. Validate accounts and record known IDs.
	accountsByID := make(map[string]AccountState, len(in.Accounts))
	systemCount := 0
	accountsTotal := new(big.Int)
	for _, a := range in.Accounts {
		if a.AccountID == "" {
			return nil, fmt.Errorf("%w: empty account_id", ErrInvalidAccount)
		}
		if _, dup := accountsByID[a.AccountID]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateAccount, a.AccountID)
		}
		if a.Balance > MaxBalance || a.Balance < -MaxBalance {
			return nil, fmt.Errorf("%w: account %q balance %d", ErrBalanceOutOfBounds, a.AccountID, a.Balance)
		}
		if a.IsSystem {
			systemCount++
		}
		accountsByID[a.AccountID] = a
		accountsTotal.Add(accountsTotal, big.NewInt(a.Balance))
	}
	if len(in.Accounts) > 0 && systemCount != 1 {
		return nil, fmt.Errorf("%w: found %d system accounts", ErrInvalidSystemAccount, systemCount)
	}

	// 2. Validate entries, group by TxID, and accumulate exact big.Int sums.
	seenEntryIDs := make(map[string]struct{}, len(in.Entries))
	acctSums := make(map[string]*big.Int, len(in.Accounts))
	for id := range accountsByID {
		acctSums[id] = new(big.Int)
	}
	type txGroup struct {
		count     int
		ledgerSeq int64
		firstAcct string
		sum       *big.Int
	}
	txGroups := make(map[string]*txGroup, len(in.Entries)/2)
	entriesTotal := new(big.Int)

	for _, e := range in.Entries {
		if e.EntryID == "" || e.TxID == "" || e.AccountID == "" {
			return nil, fmt.Errorf("%w: empty entry_id, tx_id, or account_id", ErrEntryTampered)
		}
		if _, dup := seenEntryIDs[e.EntryID]; dup {
			return nil, fmt.Errorf("%w: duplicate entry_id %q", ErrEntryTampered, e.EntryID)
		}
		seenEntryIDs[e.EntryID] = struct{}{}

		if e.Amount == 0 {
			return nil, fmt.Errorf("%w: entry %q has zero amount", ErrEntryTampered, e.EntryID)
		}
		if e.LedgerSeq <= 0 || e.LedgerSeq > in.LedgerSeq {
			return nil, fmt.Errorf("%w: entry %q ledger_seq %d outside 1..%d", ErrSequenceViolation, e.EntryID, e.LedgerSeq, in.LedgerSeq)
		}
		acctSum, ok := acctSums[e.AccountID]
		if !ok {
			return nil, fmt.Errorf("%w: entry %q references %q", ErrUnknownAccount, e.EntryID, e.AccountID)
		}

		amt := big.NewInt(e.Amount)
		acctSum.Add(acctSum, amt)
		entriesTotal.Add(entriesTotal, amt)

		g, exists := txGroups[e.TxID]
		if !exists {
			txGroups[e.TxID] = &txGroup{
				count:     1,
				ledgerSeq: e.LedgerSeq,
				firstAcct: e.AccountID,
				sum:       new(big.Int).Set(amt),
			}
		} else {
			if e.LedgerSeq != g.ledgerSeq {
				return nil, fmt.Errorf("%w: tx %q has mismatched ledger_seq %d vs %d", ErrSequenceViolation, e.TxID, g.ledgerSeq, e.LedgerSeq)
			}
			if e.AccountID == g.firstAcct {
				return nil, fmt.Errorf("%w: tx %q posts both entries to the same account %q", ErrEntryTampered, e.TxID, e.AccountID)
			}
			g.count++
			g.sum.Add(g.sum, amt)
		}
	}

	// 3. Enforce per-TxID pair balance and unique contiguous LedgerSeq 1..in.LedgerSeq.
	seqToTx := make(map[int64]string, len(txGroups))
	for txID, g := range txGroups {
		if g.count != 2 {
			return nil, fmt.Errorf("%w: tx %q has %d entries (must be 2)", ErrEntryTampered, txID, g.count)
		}
		if g.sum.Sign() != 0 {
			return nil, fmt.Errorf("%w: tx %q entries sum to %s (must be 0)", ErrEntryTampered, txID, g.sum.String())
		}
		if prevTx, dupSeq := seqToTx[g.ledgerSeq]; dupSeq {
			return nil, fmt.Errorf("%w: duplicate ledger_seq %d shared by tx %q and %q", ErrSequenceViolation, g.ledgerSeq, prevTx, txID)
		}
		seqToTx[g.ledgerSeq] = txID
	}
	if int64(len(seqToTx)) != in.LedgerSeq {
		return nil, fmt.Errorf("%w: expected %d contiguous ledger sequences (1..%d), found %d",
			ErrSequenceViolation, in.LedgerSeq, in.LedgerSeq, len(seqToTx))
	}

	// 4. Enforce exact big.Int per-account balance reconciliation and zero-sum conservation.
	for _, a := range in.Accounts {
		want := acctSums[a.AccountID]
		got := big.NewInt(a.Balance)
		if got.Cmp(want) != 0 {
			return nil, fmt.Errorf("%w: account %q cached=%s entries_sum=%s",
				ErrBalanceAdjustment, a.AccountID, got.String(), want.String())
		}
	}
	if accountsTotal.Sign() != 0 {
		return nil, fmt.Errorf("%w: accounts sum=%s (must be 0)", ErrConservationViolation, accountsTotal.String())
	}
	if entriesTotal.Sign() != 0 {
		return nil, fmt.Errorf("%w: entries sum=%s (must be 0)", ErrConservationViolation, entriesTotal.String())
	}

	// 5. Validate audit chain points: strictly contiguous 1..N with valid 64-hex hashes.
	var auditSeq int64
	var auditHash string
	for i, p := range in.Audit {
		wantSeq := int64(i + 1)
		if p.Seq != wantSeq {
			return nil, fmt.Errorf("%w: audit[%d].seq=%d, want %d (must be ordered, unique, and contiguous from 1)",
				ErrSequenceViolation, i, p.Seq, wantSeq)
		}
		if !isValidLowerHex64(p.Hash) {
			return nil, fmt.Errorf("%w: audit[%d] seq=%d has invalid 64-hex hash", ErrInvalidAuditHash, i, p.Seq)
		}
		auditSeq = p.Seq
		auditHash = p.Hash
	}

	// 6. Canonicalize copies without mutating caller slices and compute Merkle roots.
	sortedAccounts := slices.Clone(in.Accounts)
	slices.SortFunc(sortedAccounts, func(a, b AccountState) int {
		return cmp.Compare(a.AccountID, b.AccountID)
	})
	accountLeaves := make([][32]byte, len(sortedAccounts))
	for i, a := range sortedAccounts {
		accountLeaves[i] = HashAccountLeaf(a)
	}
	accountsRoot := MerkleRoot(accountLeaves)

	sortedEntries := slices.Clone(in.Entries)
	slices.SortFunc(sortedEntries, func(a, b EntryRecord) int {
		if c := cmp.Compare(a.LedgerSeq, b.LedgerSeq); c != 0 {
			return c
		}
		if c := cmp.Compare(a.TxID, b.TxID); c != 0 {
			return c
		}
		return cmp.Compare(a.EntryID, b.EntryID)
	})
	entryLeaves := make([][32]byte, len(sortedEntries))
	for i, e := range sortedEntries {
		entryLeaves[i] = HashEntryLeaf(e)
	}
	entriesRoot := MerkleRoot(entryLeaves)

	auditLeaves := make([][32]byte, len(in.Audit))
	for i, p := range in.Audit {
		auditLeaves[i] = HashAuditLeaf(p)
	}
	auditRoot := MerkleRoot(auditLeaves)

	out := &StateCommitment{
		ProtocolVersion: in.Context.ProtocolVersion,
		InstanceID:      in.Context.InstanceID,
		NetworkID:       in.Context.NetworkID,
		LedgerSeq:       in.LedgerSeq,
		AuditSeq:        auditSeq,
		AuditHash:       auditHash,
		AccountCount:    int64(len(sortedAccounts)),
		EntryCount:      int64(len(sortedEntries)),
		AccountsRoot:    hex.EncodeToString(accountsRoot[:]),
		EntriesRoot:     hex.EncodeToString(entriesRoot[:]),
		AuditRoot:       hex.EncodeToString(auditRoot[:]),
	}
	out.CommitmentHash = ComputeCommitmentHash(*out)
	return out, nil
}

// VerifyStateCommitment recomputes the commitment from in from scratch and
// compares domain bindings, counts, all Merkle roots, and CommitmentHash in
// constant time.
func VerifyStateCommitment(in LedgerSnapshotInput, expected *StateCommitment) error {
	if expected == nil {
		return fmt.Errorf("%w: expected commitment is nil", ErrCommitmentMismatch)
	}
	if err := in.Context.Validate(); err != nil {
		return err
	}
	if expected.ProtocolVersion != in.Context.ProtocolVersion {
		return fmt.Errorf("%w: expected %q, snapshot has %q",
			ErrProtocolVersionMismatch, expected.ProtocolVersion, in.Context.ProtocolVersion)
	}
	if expected.InstanceID != in.Context.InstanceID {
		return fmt.Errorf("%w: expected %q, snapshot has %q",
			ErrCrossInstanceReplay, expected.InstanceID, in.Context.InstanceID)
	}
	if expected.NetworkID != in.Context.NetworkID {
		return fmt.Errorf("%w: expected %q, snapshot has %q",
			ErrCrossNetworkReplay, expected.NetworkID, in.Context.NetworkID)
	}
	if err := validateStateCommitmentShape(*expected); err != nil {
		return err
	}

	actual, err := BuildStateCommitment(in)
	if err != nil {
		return err
	}

	if actual.LedgerSeq != expected.LedgerSeq ||
		actual.AuditSeq != expected.AuditSeq ||
		actual.AccountCount != expected.AccountCount ||
		actual.EntryCount != expected.EntryCount {
		return fmt.Errorf("%w: sequence or count mismatch", ErrCommitmentMismatch)
	}

	auditHashOK := EqualHexDigestConstantTime(actual.AuditHash, expected.AuditHash)
	accountsRootOK := EqualHexDigestConstantTime(actual.AccountsRoot, expected.AccountsRoot)
	entriesRootOK := EqualHexDigestConstantTime(actual.EntriesRoot, expected.EntriesRoot)
	auditRootOK := EqualHexDigestConstantTime(actual.AuditRoot, expected.AuditRoot)
	commitHashOK := EqualHexDigestConstantTime(actual.CommitmentHash, expected.CommitmentHash)
	if !auditHashOK || !accountsRootOK || !entriesRootOK || !auditRootOK || !commitHashOK {
		return fmt.Errorf("%w: digest or root mismatch", ErrCommitmentMismatch)
	}
	return nil
}

func validateStateCommitmentShape(c StateCommitment) error {
	if err := c.DomainContext().Validate(); err != nil {
		return err
	}
	if c.LedgerSeq < 0 || c.AuditSeq < 0 || c.AccountCount < 0 || c.EntryCount < 0 {
		return fmt.Errorf("%w: negative sequence or count in commitment", ErrSequenceViolation)
	}
	if (c.AuditSeq == 0) != (c.AuditHash == "") {
		return fmt.Errorf("%w: audit_hash must be empty iff audit_seq == 0", ErrInvalidAuditHash)
	}
	if c.AuditSeq > 0 && !isValidLowerHex64(c.AuditHash) {
		return fmt.Errorf("%w: non-hex audit_hash in commitment", ErrInvalidAuditHash)
	}
	if !isValidLowerHex64(c.AccountsRoot) ||
		!isValidLowerHex64(c.EntriesRoot) ||
		!isValidLowerHex64(c.AuditRoot) ||
		!isValidLowerHex64(c.CommitmentHash) {
		return fmt.Errorf("%w: malformed 64-hex root or commitment_hash", ErrCommitmentMismatch)
	}
	wantHash := ComputeCommitmentHash(c)
	if !EqualHexDigestConstantTime(c.CommitmentHash, wantHash) {
		return fmt.Errorf("%w: commitment_hash does not match commitment fields", ErrCommitmentMismatch)
	}
	return nil
}

// LedgerTransition is an authenticated hash-chained ledger state transition
// linking PrevCommitmentHash to NextCommitmentHash for one posted transaction.
type LedgerTransition struct {
	Context            DomainContext `json:"context"`
	PrevCommitmentHash string        `json:"prev_commitment_hash"`
	NextCommitmentHash string        `json:"next_commitment_hash"`
	TxID               string        `json:"tx_id"`
	TxKind             string        `json:"tx_kind"`
	LedgerSeq          int64         `json:"ledger_seq"`
	PayerAccountID     string        `json:"payer_account_id"`
	PayeeAccountID     string        `json:"payee_account_id"`
	Amount             int64         `json:"amount"`
	EntriesDigest      string        `json:"entries_digest"`
	AuditSeq           int64         `json:"audit_seq"`
	AuditHash          string        `json:"audit_hash"`
	TransitionHash     string        `json:"transition_hash"`
}

// CanonicalTransitionBytes encodes all authenticated fields of t (excluding
// TransitionHash itself) under DomainLedgerTransitionV1 length-prefixed framing.
func CanonicalTransitionBytes(t LedgerTransition) []byte {
	capHint := len(DomainLedgerTransitionV1) +
		24 + len(t.Context.ProtocolVersion) + len(t.Context.InstanceID) + len(t.Context.NetworkID) +
		16 + len(t.PrevCommitmentHash) + len(t.NextCommitmentHash) +
		16 + len(t.TxID) + len(t.TxKind) + 8 +
		16 + len(t.PayerAccountID) + len(t.PayeeAccountID) + 8 +
		8 + len(t.EntriesDigest) + 8 + 8 + len(t.AuditHash)
	out := make([]byte, 0, capHint)
	out = append(out, DomainLedgerTransitionV1...)
	out = AppendDomainContext(out, t.Context)
	out = AppendString(out, t.PrevCommitmentHash)
	out = AppendString(out, t.NextCommitmentHash)
	out = AppendString(out, t.TxID)
	out = AppendString(out, t.TxKind)
	out = AppendInt64(out, t.LedgerSeq)
	out = AppendString(out, t.PayerAccountID)
	out = AppendString(out, t.PayeeAccountID)
	out = AppendInt64(out, t.Amount)
	out = AppendString(out, t.EntriesDigest)
	out = AppendInt64(out, t.AuditSeq)
	out = AppendString(out, t.AuditHash)
	return out
}

// ComputeTransitionHash computes the lowercase 64-hex SHA-256 digest of
// CanonicalTransitionBytes(t).
func ComputeTransitionHash(t LedgerTransition) string {
	sum := sha256.Sum256(CanonicalTransitionBytes(t))
	return hex.EncodeToString(sum[:])
}

// ComputeTransitionEntriesDigest canonically digests the two balanced entries
// of a single transaction (sorted by EntryID) as an RFC 6962 internal node hash.
func ComputeTransitionEntriesDigest(e1, e2 EntryRecord) (string, error) {
	if e1.EntryID == "" || e2.EntryID == "" || e1.EntryID == e2.EntryID {
		return "", fmt.Errorf("%w: transition entries must have distinct non-empty entry_ids", ErrEntryTampered)
	}
	if e1.TxID == "" || e1.TxID != e2.TxID {
		return "", fmt.Errorf("%w: transition entries must share a non-empty tx_id", ErrEntryTampered)
	}
	if e1.LedgerSeq <= 0 || e1.LedgerSeq != e2.LedgerSeq {
		return "", fmt.Errorf("%w: transition entries must share a positive ledger_seq", ErrSequenceViolation)
	}
	if e1.AccountID == "" || e2.AccountID == "" || e1.AccountID == e2.AccountID {
		return "", fmt.Errorf("%w: transition entries must target distinct accounts", ErrEntryTampered)
	}
	if e1.Amount == 0 || e2.Amount == 0 {
		return "", fmt.Errorf("%w: transition entry amount must be non-zero", ErrEntryTampered)
	}
	sum := new(big.Int).Add(big.NewInt(e1.Amount), big.NewInt(e2.Amount))
	if sum.Sign() != 0 {
		return "", fmt.Errorf("%w: transition entries do not sum to zero", ErrEntryTampered)
	}
	if e1.EntryID > e2.EntryID {
		e1, e2 = e2, e1
	}
	digest := HashMerkleNode(HashEntryLeaf(e1), HashEntryLeaf(e2))
	return hex.EncodeToString(digest[:]), nil
}

// VerifyTransitionChain verifies an ordered sequence of LedgerTransitions
// starting from genesisCommitmentHash under ctx.
//
// It detects deleted, reordered, duplicated, substituted, replayed, or
// cross-network/cross-instance transitions, ledger_seq/audit_seq rollback,
// audit_hash equivocation, and broken PrevCommitmentHash -> NextCommitmentHash
// continuity.
func VerifyTransitionChain(genesisCommitmentHash string, ctx DomainContext, transitions []LedgerTransition) error {
	if err := ctx.Validate(); err != nil {
		return err
	}
	if !isValidLowerHex64(genesisCommitmentHash) {
		return fmt.Errorf("%w: genesis commitment hash must be 64 lowercase hex chars", ErrTransitionChainBroken)
	}

	expectedPrevHash := genesisCommitmentHash
	var prevLedgerSeq int64
	var prevAuditSeq int64
	var prevAuditHash string
	seenTxIDs := make(map[string]struct{}, len(transitions))
	seenHashes := make(map[string]struct{}, len(transitions))

	for i, tr := range transitions {
		if tr.Context.ProtocolVersion != ctx.ProtocolVersion {
			return fmt.Errorf("%w: transition[%d] protocol_version %q != %q",
				ErrProtocolVersionMismatch, i, tr.Context.ProtocolVersion, ctx.ProtocolVersion)
		}
		if tr.Context.InstanceID != ctx.InstanceID {
			return fmt.Errorf("%w: transition[%d] instance_id %q != %q",
				ErrCrossInstanceReplay, i, tr.Context.InstanceID, ctx.InstanceID)
		}
		if tr.Context.NetworkID != ctx.NetworkID {
			return fmt.Errorf("%w: transition[%d] network_id %q != %q",
				ErrCrossNetworkReplay, i, tr.Context.NetworkID, ctx.NetworkID)
		}

		if tr.TxID == "" || tr.TxKind == "" ||
			tr.PayerAccountID == "" || tr.PayeeAccountID == "" ||
			tr.PayerAccountID == tr.PayeeAccountID || tr.Amount <= 0 {
			return fmt.Errorf("%w: transition[%d] has invalid tx fields", ErrTransitionInvalid, i)
		}
		if !isValidLowerHex64(tr.PrevCommitmentHash) ||
			!isValidLowerHex64(tr.NextCommitmentHash) ||
			!isValidLowerHex64(tr.EntriesDigest) ||
			!isValidLowerHex64(tr.TransitionHash) {
			return fmt.Errorf("%w: transition[%d] has malformed 64-hex digest", ErrTransitionInvalid, i)
		}
		if tr.AuditSeq < 0 {
			return fmt.Errorf("%w: transition[%d] negative audit_seq %d", ErrSequenceViolation, i, tr.AuditSeq)
		}
		if (tr.AuditSeq == 0) != (tr.AuditHash == "") {
			return fmt.Errorf("%w: transition[%d] audit_hash must be empty iff audit_seq == 0", ErrInvalidAuditHash, i)
		}
		if tr.AuditSeq > 0 && !isValidLowerHex64(tr.AuditHash) {
			return fmt.Errorf("%w: transition[%d] invalid 64-hex audit_hash", ErrInvalidAuditHash, i)
		}

		if _, dup := seenTxIDs[tr.TxID]; dup {
			return fmt.Errorf("%w: transition[%d] repeats tx_id %q", ErrDuplicateTransition, i, tr.TxID)
		}
		if _, dup := seenHashes[tr.TransitionHash]; dup {
			return fmt.Errorf("%w: transition[%d] repeats transition_hash", ErrDuplicateTransition, i)
		}

		wantHash := ComputeTransitionHash(tr)
		if !EqualHexDigestConstantTime(tr.TransitionHash, wantHash) {
			return fmt.Errorf("%w: transition[%d] hash mismatch", ErrTransitionHashMismatch, i)
		}

		if !EqualHexDigestConstantTime(tr.PrevCommitmentHash, expectedPrevHash) {
			return fmt.Errorf("%w: transition[%d] prev_commitment_hash does not match prior commitment", ErrTransitionChainBroken, i)
		}
		if EqualHexDigestConstantTime(tr.PrevCommitmentHash, tr.NextCommitmentHash) {
			return fmt.Errorf("%w: transition[%d] did not advance commitment hash", ErrTransitionChainBroken, i)
		}

		if tr.LedgerSeq <= prevLedgerSeq {
			return fmt.Errorf("%w: transition[%d] ledger_seq rollback or repeat %d -> %d", ErrSequenceViolation, i, prevLedgerSeq, tr.LedgerSeq)
		}
		if tr.LedgerSeq != prevLedgerSeq+1 {
			return fmt.Errorf("%w: transition[%d] ledger_seq gap %d -> %d", ErrSequenceViolation, i, prevLedgerSeq, tr.LedgerSeq)
		}
		if tr.AuditSeq < prevAuditSeq {
			return fmt.Errorf("%w: transition[%d] audit_seq rollback %d -> %d", ErrSequenceViolation, i, prevAuditSeq, tr.AuditSeq)
		}
		if tr.AuditSeq == prevAuditSeq && prevAuditSeq > 0 && !EqualHexDigestConstantTime(tr.AuditHash, prevAuditHash) {
			return fmt.Errorf("%w: transition[%d] audit_hash equivocation at audit_seq %d", ErrAuditHashEquivocation, i, tr.AuditSeq)
		}

		seenTxIDs[tr.TxID] = struct{}{}
		seenHashes[tr.TransitionHash] = struct{}{}
		expectedPrevHash = tr.NextCommitmentHash
		prevLedgerSeq = tr.LedgerSeq
		prevAuditSeq = tr.AuditSeq
		prevAuditHash = tr.AuditHash
	}

	return nil
}
