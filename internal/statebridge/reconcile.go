package statebridge

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

// OperatorOnlyWarning explicitly records the trust boundary of local or
// operator-held signing keys.
const OperatorOnlyWarning = "operator-only signatures and local hash chains do NOT prevent malicious operator manipulation; they only provide tamper, rollback, and equivocation detection when signing keys and checkpoint logs are retained independently of the live database host"

// GuaranteeBoundaries explicitly separates prevention, detection, and recovery
// guarantees for auditors and operators.
type GuaranteeBoundaries struct {
	Prevention []string `json:"prevention"`
	Detection  []string `json:"detection"`
	Recovery   []string `json:"recovery"`
}

// DefaultGuaranteeBoundaries returns the baseline prevention/detection/recovery
// matrix for the given achieved guarantee level.
func DefaultGuaranteeBoundaries(level verifyevidence.GuaranteeLevel) GuaranteeBoundaries {
	prevention := []string{
		"read-only SQLite snapshot extraction never modifies database files or WAL state",
		"fail-closed strict RFC 8032 Ed25519 key and signature validation rejects weak/malleable inputs",
		"symlink, non-regular file, and size-bound checks guard external checkpoint and key files",
	}
	detection := []string{
		"exact math/big.Int balance reconstruction detects cached accounts.balance drift",
		"zero-sum conservation and double-entry pair checks detect entry edits, deletions, and unbalanced legs",
		"LED-5 posting_credit_checks witness replay detects forged or breached historical credit limits",
		"audit_events hash chain, delimiter, and audit_heads checks detect local audit tampering",
		"interrupted and orphan transaction checks detect missing completed_at/ledger_seq, missing entries, and entries on unposted rows",
		"deterministic LedgerTransition replay and RFC 6962 consistency proofs detect history rewrites",
	}
	switch level {
	case verifyevidence.GuaranteeExternallyCheckpointed:
		detection = append(detection, "single external Ed25519 checkpoint detects post-checkpoint edits, rollback, truncation, and equivocation relative to that witness (trusts the single witness key)")
	case verifyevidence.GuaranteeQuorumAttested:
		detection = append(detection, "M-of-N quorum Ed25519 checkpoints detect post-checkpoint edits, rollback, truncation, and equivocation unless M or more independent witnesses collude")
	default:
		detection = append(detection, "without verified external checkpoints, operator rewrite of the entire DB and local hashes from genesis cannot be detected")
	}
	recovery := []string{
		"verification is detective and never auto-repairs corrupted ledger state",
		"on failure, freeze writes for the affected network and preserve the DB copy and checkpoint log for investigation",
		"restore only from an authenticated backup whose verified StateCommitment progresses monotonically from externally retained witness checkpoints",
		"rotate any compromised signing keys before resuming checkpoint attestation",
	}
	return GuaranteeBoundaries{
		Prevention: prevention,
		Detection:  detection,
		Recovery:   recovery,
	}
}

// StateCommitmentReport combines the extracted network snapshot, canonical
// StateCommitment, deterministic transition chain, exact reconstruction and
// reservation summaries, anomaly list, and schema-valid VerificationResult.
type StateCommitmentReport struct {
	Network            NetworkInfo                        `json:"network"`
	Context            statecommit.DomainContext          `json:"context"`
	AsOfUnixMs         int64                              `json:"as_of_unix_ms"`
	Commitment         *statecommit.StateCommitment       `json:"commitment,omitempty"`
	GenesisCommitment  string                             `json:"genesis_commitment,omitempty"`
	Transitions        []statecommit.LedgerTransition     `json:"transitions,omitempty"`
	Reservations       []AccountReservationSummary        `json:"reservations"`
	Anomalies          []Anomaly                          `json:"anomalies,omitempty"`
	VerificationResult *verifyevidence.VerificationResult `json:"verification_result"`
	GuaranteeBoundary  GuaranteeBoundaries                `json:"guarantee_boundaries"`
}

// BuildStateCommitmentFromDB extracts one network from SQLite read-only,
// independently reconstructs all balances and invariants, computes the
// canonical StateCommitment and deterministic LedgerTransition chain, and
// returns a complete report including verifyevidence.VerificationResult.
func BuildStateCommitmentFromDB(ctx context.Context, db *sql.DB, networkRef string, opts ExtractOptions) (*StateCommitmentReport, error) {
	state, err := ExtractNetworkSnapshot(ctx, db, networkRef, opts)
	if err != nil {
		return nil, err
	}
	return ReconcileExtractedState(state)
}

// BuildEvidenceBundleFromDB builds a portable verifyevidence.EvidenceBundle
// from SQLite read-only and verifies it immediately via
// verifyevidence.VerifyEvidenceBundle.
func BuildEvidenceBundleFromDB(ctx context.Context, db *sql.DB, networkRef string, opts ExtractOptions) (*verifyevidence.EvidenceBundle, *verifyevidence.VerificationResult, error) {
	state, err := ExtractNetworkSnapshot(ctx, db, networkRef, opts)
	if err != nil {
		return nil, nil, err
	}
	snapCopy := state.Snapshot
	bundle := &verifyevidence.EvidenceBundle{
		SchemaVersion: verifyevidence.EvidenceSchemaVersion,
		Snapshot:      &snapCopy,
	}
	res := verifyevidence.VerifyEvidenceBundle(*bundle, verifyevidence.BundleVerifyOptions{})
	appendResultRisk(res, OperatorOnlyWarning)
	appendAnomalyFailures(res, state.Network.ID, state.ExtractAnomalies)
	appendAnomalyFailures(res, state.Network.ID, detectInterruptedOrOrphanAnomalies(state))
	if len(state.OrphanSubjects) > 0 {
		for _, osRef := range state.OrphanSubjects {
			appendFailure(res, verifyevidence.ErrAuditChainBroken, "audit", "critical", state.Network.ID,
				"audit_subject", osRef, "DAT-030",
				fmt.Sprintf("orphan audit_subjects row %s references missing audit_event", osRef))
		}
	}
	return bundle, res, nil
}

// ReconcileExtractedState verifies an ExtractedNetworkState independently of
// SQLite using both verifyevidence.VerifySnapshot and
// statecommit.BuildStateCommitment + LedgerTransition chain verification.
func ReconcileExtractedState(state *ExtractedNetworkState) (*StateCommitmentReport, error) {
	if state == nil {
		return nil, fmt.Errorf("%w: nil extracted state", ErrInvalidOptions)
	}
	res := verifyevidence.VerifySnapshot(state.Snapshot)
	appendResultCheck(res, "statebridge.untrusted_storage_reconstruction")
	appendResultAssumption(res, "SQLite was treated as untrusted storage; every account balance was reconstructed independently from raw entries using exact math/big.Int arithmetic")
	appendResultRisk(res, OperatorOnlyWarning)

	anomalies := slices.Clone(state.ExtractAnomalies)
	anomalies = append(anomalies, detectInterruptedOrOrphanAnomalies(state)...)

	// Record orphan audit_subjects rows as anomalies and failures.
	for _, ref := range state.OrphanSubjects {
		anomalies = append(anomalies, Anomaly{
			Code:       string(verifyevidence.ErrAuditChainBroken),
			Severity:   "critical",
			EntityType: "audit_subject",
			EntityID:   ref,
			Invariant:  "DAT-030",
			Message:    fmt.Sprintf("audit_subjects row %s references missing audit_event", ref),
		})
	}

	// Surface invalid network status.
	switch state.Network.Status {
	case string(domain.NetworkSetup), string(domain.NetworkActive), string(domain.NetworkClosed):
	default:
		anomalies = append(anomalies, Anomaly{
			Code:       string(verifyevidence.ErrInputInvalid),
			Severity:   "critical",
			EntityType: "network",
			EntityID:   state.Network.ID,
			Invariant:  "DOM-002",
			Message:    fmt.Sprintf("network %s has unknown status %q", state.Network.ID, state.Network.Status),
		})
	}

	// Fold extraction/interrupted/orphan anomalies into VerificationResult.
	appendAnomalyFailures(res, state.Network.ID, anomalies)

	// Build and verify canonical StateCommitment.
	appendResultCheck(res, "statebridge.state_commitment")
	commit, cErr := statecommit.BuildStateCommitment(state.CommitInput)
	if cErr != nil {
		anomalies = append(anomalies, Anomaly{
			Code:       classifyStateCommitFailure(cErr),
			Severity:   "critical",
			EntityType: "state_commitment",
			EntityID:   state.Network.ID,
			Invariant:  "CPS-013§6",
			Message:    cErr.Error(),
		})
		appendFailure(res, verifyevidence.FailureCode(classifyStateCommitFailure(cErr)),
			"state_commitment", "critical", state.Network.ID, "state_commitment", state.Network.ID, "CPS-013§6", cErr.Error())
	}

	// Build deterministic LedgerTransition chain from genesis to current state.
	var genesisHash string
	var transitions []statecommit.LedgerTransition
	if cErr == nil && commit != nil {
		appendResultCheck(res, "statebridge.transition_chain")
		gHash, trs, tErr := BuildTransitionChain(state.CommitInput, state.Snapshot.Transactions, state.Snapshot.AuditEvents)
		if tErr != nil {
			anomalies = append(anomalies, Anomaly{
				Code:       string(verifyevidence.ErrStateCommitmentInvalid),
				Severity:   "critical",
				EntityType: "transition_chain",
				EntityID:   state.Network.ID,
				Invariant:  "CPS-013§6",
				Message:    tErr.Error(),
			})
			appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
				"state_commitment", "critical", state.Network.ID, "transition_chain", state.Network.ID, "CPS-013§6", tErr.Error())
		} else {
			genesisHash = gHash
			transitions = trs
			if err := statecommit.VerifyTransitionChain(genesisHash, state.Context, transitions); err != nil {
				anomalies = append(anomalies, Anomaly{
					Code:       string(verifyevidence.ErrStateCommitmentInvalid),
					Severity:   "critical",
					EntityType: "transition_chain",
					EntityID:   state.Network.ID,
					Invariant:  "CPS-013§6",
					Message:    err.Error(),
				})
				appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
					"state_commitment", "critical", state.Network.ID, "transition_chain", state.Network.ID, "CPS-013§6", err.Error())
			} else if len(transitions) > 0 && !statecommit.EqualHexDigestConstantTime(transitions[len(transitions)-1].NextCommitmentHash, commit.CommitmentHash) {
				msg := "transition chain head commitment does not match final StateCommitment"
				anomalies = append(anomalies, Anomaly{
					Code:       string(verifyevidence.ErrStateCommitmentInvalid),
					Severity:   "critical",
					EntityType: "transition_chain",
					EntityID:   state.Network.ID,
					Invariant:  "CPS-013§6",
					Message:    msg,
				})
				appendFailure(res, verifyevidence.ErrStateCommitmentInvalid,
					"state_commitment", "critical", state.Network.ID, "transition_chain", state.Network.ID, "CPS-013§6", msg)
			}
		}
	}

	// Copy VerifySnapshot failures as anomalies for unified inspection when callers
	// read report.Anomalies directly (avoiding duplicates for identical messages).
	seenMsg := make(map[string]struct{}, len(anomalies))
	for _, a := range anomalies {
		seenMsg[a.Code+"|"+a.EntityID+"|"+a.Message] = struct{}{}
	}
	for _, f := range res.Failures {
		k := string(f.Code) + "|" + f.EntityID + "|" + f.Message
		if _, exists := seenMsg[k]; exists {
			continue
		}
		seenMsg[k] = struct{}{}
		anomalies = append(anomalies, Anomaly{
			Code:       string(f.Code),
			Severity:   f.Severity,
			EntityType: f.EntityType,
			EntityID:   f.EntityID,
			Invariant:  f.Invariant,
			Message:    f.Message,
		})
	}

	return &StateCommitmentReport{
		Network:            state.Network,
		Context:            state.Context,
		AsOfUnixMs:         state.AsOfUnixMs,
		Commitment:         commit,
		GenesisCommitment:  genesisHash,
		Transitions:        transitions,
		Reservations:       slices.Clone(state.Reservations),
		Anomalies:          anomalies,
		VerificationResult: res,
		GuaranteeBoundary:  DefaultGuaranteeBoundaries(res.GuaranteeLevel),
	}, nil
}

// detectInterruptedOrOrphanAnomalies flags transaction lifecycle, metadata,
// entry-attachment, and ledger sequence anomalies that indicate interrupted
// commits or direct SQLite row edits.
func detectInterruptedOrOrphanAnomalies(state *ExtractedNetworkState) []Anomaly {
	var out []Anomaly

	entriesByTx := make(map[string][]verifyevidence.EntrySnapshot, len(state.Snapshot.Transactions))
	for _, e := range state.Snapshot.Entries {
		entriesByTx[e.TxID] = append(entriesByTx[e.TxID], e)
	}

	txByID := make(map[string]verifyevidence.TransactionSnapshot, len(state.Snapshot.Transactions))
	var maxTxSeq int64
	for _, t := range state.Snapshot.Transactions {
		txByID[t.ID] = t
		es := entriesByTx[t.ID]
		meta, hasMeta := state.TxMeta[t.ID]
		posted := isPostedStatus(t.Status)
		if posted {
			if len(es) == 0 {
				out = append(out, Anomaly{
					Code:       "E_INTERRUPTED_TX",
					Severity:   "critical",
					EntityType: "transaction",
					EntityID:   t.ID,
					Invariant:  "LED-1",
					Message:    fmt.Sprintf("posted transaction %s (%s) has no ledger entries", t.ID, t.Status),
				})
			}
			if hasMeta && !meta.CompletedAtSet {
				out = append(out, Anomaly{
					Code:       "E_INTERRUPTED_TX",
					Severity:   "critical",
					EntityType: "transaction",
					EntityID:   t.ID,
					Invariant:  "DOM-010",
					Message:    fmt.Sprintf("posted transaction %s (%s) is missing completed_at timestamp", t.ID, t.Status),
				})
			}
			if hasMeta && (!meta.LedgerSeqSet || meta.LedgerSeq <= 0) {
				out = append(out, Anomaly{
					Code:       "E_INTERRUPTED_TX",
					Severity:   "critical",
					EntityType: "transaction",
					EntityID:   t.ID,
					Invariant:  "DAT-016",
					Message:    fmt.Sprintf("posted transaction %s (%s) is missing positive ledger_seq", t.ID, t.Status),
				})
			}
			if t.LedgerSeq > maxTxSeq {
				maxTxSeq = t.LedgerSeq
			}
		} else {
			if len(es) > 0 {
				out = append(out, Anomaly{
					Code:       "E_ORPHAN_TX_ENTRIES",
					Severity:   "critical",
					EntityType: "transaction",
					EntityID:   t.ID,
					Invariant:  "LED-1",
					Message:    fmt.Sprintf("unposted transaction %s (%s) unexpectedly has %d ledger entries", t.ID, t.Status, len(es)),
				})
			}
			if hasMeta && meta.CompletedAtSet {
				out = append(out, Anomaly{
					Code:       "E_INTERRUPTED_TX",
					Severity:   "critical",
					EntityType: "transaction",
					EntityID:   t.ID,
					Invariant:  "DOM-010",
					Message:    fmt.Sprintf("unposted transaction %s (%s) unexpectedly has completed_at set", t.ID, t.Status),
				})
			}
			if hasMeta && meta.LedgerSeqSet && meta.LedgerSeq != 0 {
				out = append(out, Anomaly{
					Code:       "E_INTERRUPTED_TX",
					Severity:   "critical",
					EntityType: "transaction",
					EntityID:   t.ID,
					Invariant:  "DAT-016",
					Message:    fmt.Sprintf("unposted transaction %s (%s) unexpectedly has ledger_seq=%d", t.ID, t.Status, meta.LedgerSeq),
				})
			}
		}
	}

	// Detect orphan entries referencing missing transactions.
	for _, e := range state.Snapshot.Entries {
		if _, ok := txByID[e.TxID]; !ok {
			out = append(out, Anomaly{
				Code:       "E_ORPHAN_ENTRY",
				Severity:   "critical",
				EntityType: "entry",
				EntityID:   e.ID,
				Invariant:  "LED-1",
				Message:    fmt.Sprintf("orphan entry %s references missing transaction %s", e.ID, e.TxID),
			})
		}
	}

	// Detect network ledger_seq ahead of max posted tx sequence (gap or truncation).
	if state.Network.LedgerSeq != maxTxSeq {
		out = append(out, Anomaly{
			Code:       string(verifyevidence.ErrLedgerSeqViolation),
			Severity:   "critical",
			EntityType: "network",
			EntityID:   state.Network.ID,
			Invariant:  "DAT-016",
			Message:    fmt.Sprintf("network ledger_seq=%d does not match max posted transaction ledger_seq=%d", state.Network.LedgerSeq, maxTxSeq),
		})
	}

	// Detect accounts whose exact reconstructed entry sum disagrees with cached balance.
	for _, r := range state.Reservations {
		if !r.BalanceMatches {
			out = append(out, Anomaly{
				Code:       string(verifyevidence.ErrBalanceMismatch),
				Severity:   "critical",
				EntityType: "account",
				EntityID:   r.AccountID,
				Invariant:  "LED-3",
				Message:    fmt.Sprintf("account %s cached balance %d != reconstructed entry sum %s", r.AccountID, r.CachedBalance, r.ReconstructedBalance),
			})
		}
	}
	return out
}

func isPostedStatus(status string) bool {
	return status == string(domain.TxCompleted) ||
		status == string(domain.TxDisputed) ||
		status == string(domain.TxReversed)
}

func classifyStateCommitFailure(err error) string {
	switch {
	case errors.Is(err, statecommit.ErrBalanceAdjustment):
		return string(verifyevidence.ErrBalanceMismatch)
	case errors.Is(err, statecommit.ErrConservationViolation):
		return string(verifyevidence.ErrConservationViolation)
	case errors.Is(err, statecommit.ErrEntryTampered), errors.Is(err, statecommit.ErrUnknownAccount):
		return string(verifyevidence.ErrDoubleEntryViolation)
	case errors.Is(err, statecommit.ErrSequenceViolation):
		return string(verifyevidence.ErrLedgerSeqViolation)
	default:
		return string(verifyevidence.ErrStateCommitmentInvalid)
	}
}

// ComputeGenesisCommitment computes the zero-balance, zero-entry, zero-audit
// genesis StateCommitment for a snapshot's account set under ctx.
func ComputeGenesisCommitment(ctx statecommit.DomainContext, accounts []statecommit.AccountState) (*statecommit.StateCommitment, error) {
	genesisAccounts := make([]statecommit.AccountState, len(accounts))
	for i, a := range accounts {
		genesisAccounts[i] = statecommit.AccountState{
			AccountID: a.AccountID,
			IsSystem:  a.IsSystem,
			Balance:   0,
		}
	}
	return statecommit.BuildStateCommitment(statecommit.LedgerSnapshotInput{
		Context:   ctx,
		LedgerSeq: 0,
		Accounts:  genesisAccounts,
	})
}

// BuildTransitionChain replays every posted transaction in LedgerSeq order
// (1..in.LedgerSeq) from the zero-balance genesis commitment, computing and
// binding a deterministic chain of statecommit.LedgerTransition records.
func BuildTransitionChain(
	in statecommit.LedgerSnapshotInput,
	txs []verifyevidence.TransactionSnapshot,
	auditEvents []verifyevidence.AuditEventSnapshot,
) (string, []statecommit.LedgerTransition, error) {
	genesis, err := ComputeGenesisCommitment(in.Context, in.Accounts)
	if err != nil {
		return "", nil, fmt.Errorf("compute genesis commitment: %w", err)
	}
	if in.LedgerSeq == 0 {
		return genesis.CommitmentHash, nil, nil
	}

	entriesBySeq := make(map[int64][]statecommit.EntryRecord, int(in.LedgerSeq))
	for _, e := range in.Entries {
		entriesBySeq[e.LedgerSeq] = append(entriesBySeq[e.LedgerSeq], e)
	}
	txBySeq := make(map[int64]verifyevidence.TransactionSnapshot, len(txs))
	for _, t := range txs {
		if t.LedgerSeq > 0 {
			if _, dup := txBySeq[t.LedgerSeq]; dup {
				return "", nil, fmt.Errorf("duplicate transaction ledger_seq %d", t.LedgerSeq)
			}
			txBySeq[t.LedgerSeq] = t
		}
	}

	// Map each target_id to the highest audit_seq referencing it so the audit
	// prefix advances monotonically with each transaction.
	maxAuditSeqByTarget := make(map[string]int64, len(auditEvents))
	for _, ev := range auditEvents {
		if ev.TargetID != "" && ev.Seq > maxAuditSeqByTarget[ev.TargetID] {
			maxAuditSeqByTarget[ev.TargetID] = ev.Seq
		}
	}

	runningBal := make(map[string]*big.Int, len(in.Accounts))
	stepAccounts := make([]statecommit.AccountState, len(in.Accounts))
	for i, a := range in.Accounts {
		runningBal[a.AccountID] = new(big.Int)
		stepAccounts[i] = statecommit.AccountState{
			AccountID: a.AccountID,
			IsSystem:  a.IsSystem,
			Balance:   0,
		}
	}

	var stepEntries []statecommit.EntryRecord
	auditCount := 0
	prevHash := genesis.CommitmentHash
	transitions := make([]statecommit.LedgerTransition, 0, int(in.LedgerSeq))

	for seq := int64(1); seq <= in.LedgerSeq; seq++ {
		tx, ok := txBySeq[seq]
		if !ok {
			return "", nil, fmt.Errorf("missing transaction row for ledger_seq %d", seq)
		}
		es := entriesBySeq[seq]
		if len(es) != 2 {
			return "", nil, fmt.Errorf("ledger_seq %d has %d entries (expected 2)", seq, len(es))
		}
		slices.SortFunc(es, func(a, b statecommit.EntryRecord) int {
			return cmp.Compare(a.EntryID, b.EntryID)
		})
		for _, e := range es {
			b, exists := runningBal[e.AccountID]
			if !exists {
				return "", nil, fmt.Errorf("entry %s references unknown account %s", e.EntryID, e.AccountID)
			}
			b.Add(b, big.NewInt(e.Amount))
			if !b.IsInt64() {
				return "", nil, fmt.Errorf("running balance overflow for account %s at ledger_seq %d", e.AccountID, seq)
			}
		}
		for i := range stepAccounts {
			stepAccounts[i].Balance = runningBal[stepAccounts[i].AccountID].Int64()
		}
		stepEntries = append(stepEntries, es...)

		if targetSeq := maxAuditSeqByTarget[tx.ID]; targetSeq > int64(auditCount) && int(targetSeq) <= len(in.Audit) {
			auditCount = int(targetSeq)
		}
		if seq == in.LedgerSeq {
			auditCount = len(in.Audit)
		}

		stepInput := statecommit.LedgerSnapshotInput{
			Context:   in.Context,
			LedgerSeq: seq,
			Accounts:  stepAccounts,
			Entries:   stepEntries,
			Audit:     in.Audit[:auditCount],
		}
		nextCommit, err := statecommit.BuildStateCommitment(stepInput)
		if err != nil {
			return "", nil, fmt.Errorf("build step commitment at ledger_seq %d: %w", seq, err)
		}
		entriesDigest, err := statecommit.ComputeTransitionEntriesDigest(es[0], es[1])
		if err != nil {
			return "", nil, fmt.Errorf("compute entries digest at ledger_seq %d: %w", seq, err)
		}

		tr := statecommit.LedgerTransition{
			Context:            in.Context,
			PrevCommitmentHash: prevHash,
			NextCommitmentHash: nextCommit.CommitmentHash,
			TxID:               tx.ID,
			TxKind:             tx.Kind,
			LedgerSeq:          seq,
			PayerAccountID:     tx.PayerAccountID,
			PayeeAccountID:     tx.PayeeAccountID,
			Amount:             tx.Amount,
			EntriesDigest:      entriesDigest,
			AuditSeq:           nextCommit.AuditSeq,
			AuditHash:          nextCommit.AuditHash,
		}
		tr.TransitionHash = statecommit.ComputeTransitionHash(tr)
		transitions = append(transitions, tr)
		prevHash = nextCommit.CommitmentHash
	}

	return genesis.CommitmentHash, transitions, nil
}

// CanonicalSortedAccounts returns a copy of accounts ordered exactly as
// statecommit.BuildStateCommitment sorts account Merkle leaves.
func CanonicalSortedAccounts(accounts []statecommit.AccountState) []statecommit.AccountState {
	out := slices.Clone(accounts)
	slices.SortFunc(out, func(a, b statecommit.AccountState) int {
		return cmp.Compare(a.AccountID, b.AccountID)
	})
	return out
}

// CanonicalSortedEntries returns a copy of entries ordered exactly as
// statecommit.BuildStateCommitment sorts entry Merkle leaves (so older
// LedgerSeq entries always form an immutable append-only prefix).
func CanonicalSortedEntries(entries []statecommit.EntryRecord) []statecommit.EntryRecord {
	out := slices.Clone(entries)
	slices.SortFunc(out, func(a, b statecommit.EntryRecord) int {
		if c := cmp.Compare(a.LedgerSeq, b.LedgerSeq); c != 0 {
			return c
		}
		if c := cmp.Compare(a.TxID, b.TxID); c != 0 {
			return c
		}
		return cmp.Compare(a.EntryID, b.EntryID)
	})
	return out
}

// ComputeAccountInclusionProof returns an RFC 6962 inclusion proof for accountID.
func ComputeAccountInclusionProof(in statecommit.LedgerSnapshotInput, accountID string) (*statecommit.InclusionProof, error) {
	sorted := CanonicalSortedAccounts(in.Accounts)
	leaves := make([][32]byte, len(sorted))
	idx := -1
	for i, a := range sorted {
		leaves[i] = statecommit.HashAccountLeaf(a)
		if a.AccountID == accountID {
			idx = i
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("%w: account %q not found", statecommit.ErrUnknownAccount, accountID)
	}
	return statecommit.ComputeInclusionProof(leaves, idx)
}

// ComputeEntryInclusionProof returns an RFC 6962 inclusion proof for entryID.
func ComputeEntryInclusionProof(in statecommit.LedgerSnapshotInput, entryID string) (*statecommit.InclusionProof, error) {
	sorted := CanonicalSortedEntries(in.Entries)
	leaves := make([][32]byte, len(sorted))
	idx := -1
	for i, e := range sorted {
		leaves[i] = statecommit.HashEntryLeaf(e)
		if e.EntryID == entryID {
			idx = i
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("%w: entry %q not found", statecommit.ErrEntryTampered, entryID)
	}
	return statecommit.ComputeInclusionProof(leaves, idx)
}

// ComputeAuditInclusionProof returns an RFC 6962 inclusion proof for auditSeq.
func ComputeAuditInclusionProof(in statecommit.LedgerSnapshotInput, auditSeq int64) (*statecommit.InclusionProof, error) {
	leaves := make([][32]byte, len(in.Audit))
	idx := -1
	for i, p := range in.Audit {
		leaves[i] = statecommit.HashAuditLeaf(p)
		if p.Seq == auditSeq {
			idx = i
		}
	}
	if idx < 0 {
		return nil, fmt.Errorf("%w: audit seq %d not found", statecommit.ErrSequenceViolation, auditSeq)
	}
	return statecommit.ComputeInclusionProof(leaves, idx)
}

// ComputeEntriesConsistencyProof returns an RFC 6962 append-only consistency
// proof from the first oldEntryCount canonical entries to all entries in in.
func ComputeEntriesConsistencyProof(in statecommit.LedgerSnapshotInput, oldEntryCount int) (*statecommit.ConsistencyProof, error) {
	sorted := CanonicalSortedEntries(in.Entries)
	leaves := make([][32]byte, len(sorted))
	for i, e := range sorted {
		leaves[i] = statecommit.HashEntryLeaf(e)
	}
	return statecommit.ComputeConsistencyProof(leaves, oldEntryCount)
}

// ComputeAuditConsistencyProof returns an RFC 6962 append-only consistency
// proof from the first oldAuditSeq audit anchor points to all audit points in in.
func ComputeAuditConsistencyProof(in statecommit.LedgerSnapshotInput, oldAuditSeq int) (*statecommit.ConsistencyProof, error) {
	leaves := make([][32]byte, len(in.Audit))
	for i, p := range in.Audit {
		leaves[i] = statecommit.HashAuditLeaf(p)
	}
	return statecommit.ComputeConsistencyProof(leaves, oldAuditSeq)
}

func appendResultCheck(res *verifyevidence.VerificationResult, name string) {
	if !slices.Contains(res.ChecksExecuted, name) {
		res.ChecksExecuted = append(res.ChecksExecuted, name)
	}
}

func appendResultAssumption(res *verifyevidence.VerificationResult, msg string) {
	if msg != "" && !slices.Contains(res.TrustAssumptions, msg) {
		res.TrustAssumptions = append(res.TrustAssumptions, msg)
	}
}

func appendResultRisk(res *verifyevidence.VerificationResult, msg string) {
	if msg != "" && !slices.Contains(res.ResidualRisks, msg) {
		res.ResidualRisks = append(res.ResidualRisks, msg)
	}
}

func appendFailure(res *verifyevidence.VerificationResult, code verifyevidence.FailureCode, category, severity, scope, entityType, entityID, invariant, message string) {
	res.OK = false
	res.GuaranteeLevel = verifyevidence.GuaranteeFailed
	if res.FailureSummary == nil {
		res.FailureSummary = map[verifyevidence.FailureCode]int{}
	}
	res.FailureSummary[code]++
	res.Failures = append(res.Failures, verifyevidence.VerificationFailure{
		Code:       code,
		Category:   category,
		Severity:   severity,
		Scope:      scope,
		EntityType: entityType,
		EntityID:   entityID,
		Invariant:  invariant,
		Message:    message,
	})
}

func appendAnomalyFailures(res *verifyevidence.VerificationResult, scope string, anomalies []Anomaly) {
	for _, a := range anomalies {
		code := verifyevidence.FailureCode(a.Code)
		if code == "" {
			code = verifyevidence.ErrStateCommitmentInvalid
		}
		appendFailure(res, code, "statebridge", a.Severity, scope, a.EntityType, a.EntityID, a.Invariant, a.Message)
	}
}
