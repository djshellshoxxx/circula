package verifyevidence

import (
	"fmt"
	"sort"
)

// ForkKind classifies a detected fork, equivocation, or cross-sequence contradiction.
type ForkKind string

const (
	ForkKindAuditHashEquivocation ForkKind = "audit_hash_equivocation"
	ForkKindLedgerSeqConflict     ForkKind = "ledger_seq_conflict"
	ForkKindLedgerSeqInversion    ForkKind = "ledger_seq_inversion"
	ForkKindBackupSeqInversion    ForkKind = "backup_seq_inversion"
	ForkKindChainHashDivergence   ForkKind = "chain_hash_divergence"
	ForkKindChainPrevHashDiverge  ForkKind = "chain_prev_hash_divergence"
)

// ForkEvidence describes one concrete conflicting pair of checkpoint
// observations or audit chain records that cannot belong to a single linear
// history.
type ForkEvidence struct {
	Kind       ForkKind `json:"kind"`
	Scope      string   `json:"scope"`
	SeqA       int64    `json:"seq_a"`
	SeqB       int64    `json:"seq_b"`
	LedgerSeqA int64    `json:"ledger_seq_a,omitempty"`
	LedgerSeqB int64    `json:"ledger_seq_b,omitempty"`
	BackupSeqA int64    `json:"backup_seq_a,omitempty"`
	BackupSeqB int64    `json:"backup_seq_b,omitempty"`
	HashA      string   `json:"hash_a,omitempty"`
	HashB      string   `json:"hash_b,omitempty"`
	IndexA     int      `json:"index_a"`
	IndexB     int      `json:"index_b"`
	SourceA    string   `json:"source_a,omitempty"`
	SourceB    string   `json:"source_b,omitempty"`
	SignersA   []string `json:"signers_a,omitempty"`
	SignersB   []string `json:"signers_b,omitempty"`
	Detail     string   `json:"detail"`
}

// ForkAnalysisResult summarizes multi-source checkpoint fork graph analysis or
// two-history audit chain fork detection alongside a schema-valid
// VerificationResult.
type ForkAnalysisResult struct {
	ForkDetected    bool                `json:"fork_detected"`
	ScopesAnalyzed  []string            `json:"scopes_analyzed"`
	CommonPrefixSeq int64               `json:"common_prefix_seq,omitempty"`
	ForkSeq         int64               `json:"fork_seq,omitempty"`
	Compatible      bool                `json:"compatible"`
	Forks           []ForkEvidence      `json:"forks"`
	Result          *VerificationResult `json:"result"`
}

// AnalyzeCheckpointForks evaluates an arbitrary UNORDERED set of checkpoint
// observations collected from multiple witnesses, clients, or exports across
// one or more scopes.
//
// Unlike DetectInconsistentHistories (which expects chronological input order
// to flag rollbacks), AnalyzeCheckpointForks is order-independent: it verifies
// cryptographic signatures FIRST (fail-closed when sigVerifier != nil), checks
// payload invariants, and builds the per-scope compatibility graph to detect
// pairwise audit_hash equivocation and cross-sequence contradictions.
func AnalyzeCheckpointForks(observations []CheckpointObservation, sigVerifier CheckpointSignatureVerifier) *ForkAnalysisResult {
	res := newResult()
	out := &ForkAnalysisResult{
		ScopesAnalyzed: []string{},
		Forks:          []ForkEvidence{},
		Result:         res,
	}

	res.addCheck("fork.checkpoint_payload_invariants")
	if len(observations) == 0 {
		res.addTrustAssumption("multi-source checkpoint fork analysis requires externally retained checkpoint observations")
		res.addFailure(ErrInputInvalid, "history", "critical", "checkpoints", "checkpoint", "", "CPS-013§6.4",
			"at least one checkpoint observation is required")
		out.Result = res.finalize(GuaranteeFailed)
		return out
	}

	// Step 1: Verify cryptographic signatures FIRST (fail-closed).
	allSigned := sigVerifier != nil
	allQuorum := sigVerifier != nil
	if sigVerifier != nil {
		res.addCheck("fork.checkpoint_signatures")
		for i, obs := range observations {
			id := checkpointLabel(obs, i)
			sr, err := sigVerifier.VerifyCheckpoint(obs)
			if err != nil || !sr.Verified {
				detail := sr.Detail
				if err != nil {
					detail = err.Error()
				}
				if detail == "" {
					detail = "checkpoint signature verification failed"
				}
				res.addTrustAssumption("external checkpoint signatures were verified against the supplied CheckpointSignatureVerifier before fork graph evaluation")
				res.addFailure(ErrCheckpointSignatureInvalid, "history", "critical", scopeLabel(obs.Payload.NetworkID), "checkpoint", id, "CPS-013§6.3",
					fmt.Sprintf("checkpoint %s failed signature verification: %s", id, detail))
				allSigned = false
				allQuorum = false
				continue
			}
			if !sr.Quorum {
				allQuorum = false
			}
		}
	} else {
		res.addTrustAssumption(WarnUnsignedCheckpoint)
		res.addResidualRisk(WarnUnsignedCheckpoint)
	}

	// Step 2: Validate payload invariants and partition by scope without assuming arrival order.
	type indexedObs struct {
		idx int
		obs CheckpointObservation
	}
	byScope := make(map[string][]indexedObs)
	scopeKeys := make([]string, 0)
	for i, obs := range observations {
		p := obs.Payload
		scope := scopeLabel(p.NetworkID)
		id := checkpointLabel(obs, i)
		valid := true
		if p.AuditSeq < 0 || p.LedgerSeq < 0 || p.BackupSeq < 0 {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
				fmt.Sprintf("checkpoint %s has negative sequence (audit=%d ledger=%d backup=%d)", id, p.AuditSeq, p.LedgerSeq, p.BackupSeq))
			valid = false
		}
		if (p.AuditSeq == 0) != (p.AuditHash == "") {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.4",
				fmt.Sprintf("checkpoint %s violates (audit_seq == 0) == (audit_hash == \"\")", id))
			valid = false
		}
		if p.AuditSeq > 0 && !validLowerHex64(p.AuditHash) {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.2",
				fmt.Sprintf("checkpoint %s audit_hash must be 64 lowercase hex characters", id))
			valid = false
		}
		if p.NetworkID == "" && p.LedgerSeq != 0 {
			res.addFailure(ErrInputInvalid, "history", "critical", scope, "checkpoint", id, "CPS-013§6.2",
				fmt.Sprintf("platform checkpoint %s must have ledger_seq 0, got %d", id, p.LedgerSeq))
			valid = false
		}
		if valid {
			if _, exists := byScope[p.NetworkID]; !exists {
				scopeKeys = append(scopeKeys, p.NetworkID)
			}
			byScope[p.NetworkID] = append(byScope[p.NetworkID], indexedObs{idx: i, obs: obs})
		}
	}
	sort.Strings(scopeKeys)

	// Step 3: Order-independent all-pairs compatibility graph analysis per scope.
	res.addCheck("fork.multi_source_equivocation_graph")
	for _, netID := range scopeKeys {
		scope := scopeLabel(netID)
		out.ScopesAnalyzed = append(out.ScopesAnalyzed, scope)
		items := byScope[netID]
		if len(items) < 2 {
			res.addResidualRisk(fmt.Sprintf("scope %s has only %d observation; collect observations from >= 2 independent witnesses or clients to detect split-view equivocation", scope, len(items)))
			continue
		}

		for i := 0; i < len(items); i++ {
			for j := i + 1; j < len(items); j++ {
				a, b := items[i], items[j]
				pa, pb := a.obs.Payload, b.obs.Payload
				ida, idb := checkpointLabel(a.obs, a.idx), checkpointLabel(b.obs, b.idx)

				switch pa.AuditSeq {
				case pb.AuditSeq:
					if !ctEqualString(pa.AuditHash, pb.AuditHash) {
						detail := fmt.Sprintf("split-view equivocation at audit_seq=%d: %s and %s attest different audit_hash values", pa.AuditSeq, ida, idb)
						ev := ForkEvidence{
							Kind:       ForkKindAuditHashEquivocation,
							Scope:      scope,
							SeqA:       pa.AuditSeq,
							SeqB:       pb.AuditSeq,
							LedgerSeqA: pa.LedgerSeq,
							LedgerSeqB: pb.LedgerSeq,
							BackupSeqA: pa.BackupSeq,
							BackupSeqB: pb.BackupSeq,
							HashA:      pa.AuditHash,
							HashB:      pb.AuditHash,
							IndexA:     a.idx,
							IndexB:     b.idx,
							SourceA:    a.obs.Source,
							SourceB:    b.obs.Source,
							SignersA:   extractObservationSigners(a.obs),
							SignersB:   extractObservationSigners(b.obs),
							Detail:     detail,
						}
						out.Forks = append(out.Forks, ev)
						if out.ForkSeq == 0 || pa.AuditSeq < out.ForkSeq {
							out.ForkSeq = pa.AuditSeq
						}
						res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", idb, "CPS-013§6.4", detail)
					} else if pa.LedgerSeq != pb.LedgerSeq {
						detail := fmt.Sprintf("cross-sequence conflict at identical (audit_seq=%d, audit_hash): ledger_seq differs (%d in %s vs %d in %s)",
							pa.AuditSeq, pa.LedgerSeq, ida, pb.LedgerSeq, idb)
						ev := ForkEvidence{
							Kind:       ForkKindLedgerSeqConflict,
							Scope:      scope,
							SeqA:       pa.AuditSeq,
							SeqB:       pb.AuditSeq,
							LedgerSeqA: pa.LedgerSeq,
							LedgerSeqB: pb.LedgerSeq,
							BackupSeqA: pa.BackupSeq,
							BackupSeqB: pb.BackupSeq,
							HashA:      pa.AuditHash,
							HashB:      pb.AuditHash,
							IndexA:     a.idx,
							IndexB:     b.idx,
							SourceA:    a.obs.Source,
							SourceB:    b.obs.Source,
							SignersA:   extractObservationSigners(a.obs),
							SignersB:   extractObservationSigners(b.obs),
							Detail:     detail,
						}
						out.Forks = append(out.Forks, ev)
						if out.ForkSeq == 0 || pa.AuditSeq < out.ForkSeq {
							out.ForkSeq = pa.AuditSeq
						}
						res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "checkpoint", idb, "LED-6", detail)
					}

				default:
					earlier, later := a, b
					if pa.AuditSeq > pb.AuditSeq {
						earlier, later = b, a
					}
					pe, pl := earlier.obs.Payload, later.obs.Payload
					ide, idl := checkpointLabel(earlier.obs, earlier.idx), checkpointLabel(later.obs, later.idx)
					if pe.LedgerSeq > pl.LedgerSeq {
						detail := fmt.Sprintf("cross-sequence contradiction: %s has lower audit_seq (%d < %d in %s) but higher ledger_seq (%d > %d)",
							ide, pe.AuditSeq, pl.AuditSeq, idl, pe.LedgerSeq, pl.LedgerSeq)
						ev := ForkEvidence{
							Kind:       ForkKindLedgerSeqInversion,
							Scope:      scope,
							SeqA:       pe.AuditSeq,
							SeqB:       pl.AuditSeq,
							LedgerSeqA: pe.LedgerSeq,
							LedgerSeqB: pl.LedgerSeq,
							BackupSeqA: pe.BackupSeq,
							BackupSeqB: pl.BackupSeq,
							HashA:      pe.AuditHash,
							HashB:      pl.AuditHash,
							IndexA:     earlier.idx,
							IndexB:     later.idx,
							SourceA:    earlier.obs.Source,
							SourceB:    later.obs.Source,
							SignersA:   extractObservationSigners(earlier.obs),
							SignersB:   extractObservationSigners(later.obs),
							Detail:     detail,
						}
						out.Forks = append(out.Forks, ev)
						if out.ForkSeq == 0 || pl.AuditSeq < out.ForkSeq {
							out.ForkSeq = pl.AuditSeq
						}
						res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", idl, "CPS-013§6.4", detail)
					}
					if pe.BackupSeq > pl.BackupSeq {
						detail := fmt.Sprintf("cross-sequence contradiction: %s has lower audit_seq (%d < %d in %s) but higher backup_seq (%d > %d)",
							ide, pe.AuditSeq, pl.AuditSeq, idl, pe.BackupSeq, pl.BackupSeq)
						ev := ForkEvidence{
							Kind:       ForkKindBackupSeqInversion,
							Scope:      scope,
							SeqA:       pe.AuditSeq,
							SeqB:       pl.AuditSeq,
							LedgerSeqA: pe.LedgerSeq,
							LedgerSeqB: pl.LedgerSeq,
							BackupSeqA: pe.BackupSeq,
							BackupSeqB: pl.BackupSeq,
							HashA:      pe.AuditHash,
							HashB:      pl.AuditHash,
							IndexA:     earlier.idx,
							IndexB:     later.idx,
							SourceA:    earlier.obs.Source,
							SourceB:    later.obs.Source,
							SignersA:   extractObservationSigners(earlier.obs),
							SignersB:   extractObservationSigners(later.obs),
							Detail:     detail,
						}
						out.Forks = append(out.Forks, ev)
						if out.ForkSeq == 0 || pl.AuditSeq < out.ForkSeq {
							out.ForkSeq = pl.AuditSeq
						}
						res.addFailure(ErrRollbackDetected, "history", "critical", scope, "checkpoint", idl, "CPS-013§6.4", detail)
					}
				}
			}
		}
	}

	out.ForkDetected = len(out.Forks) > 0
	res.Stats["observations"] = int64(len(observations))
	res.Stats["scopes"] = int64(len(scopeKeys))
	res.Stats["forks_detected"] = int64(len(out.Forks))

	switch {
	case allQuorum:
		res.addTrustAssumption("quorum checkpoint attestations were verified via the supplied CheckpointSignatureVerifier; fork-freedom assumes fewer than M witnesses collude with the operator")
		out.Result = res.finalize(GuaranteeQuorumAttested)
	case allSigned:
		res.addTrustAssumption("external checkpoint signatures were verified via the supplied CheckpointSignatureVerifier; fork-freedom assumes witness keys are independent of the operator")
		res.addResidualRisk("single-witness checkpointing trusts that the witness key was not compromised alongside the operator; use an M-of-N quorum for stronger trust minimization")
		out.Result = res.finalize(GuaranteeExternallyCheckpointed)
	default:
		out.Result = res.finalize(GuaranteeSelfConsistentOnly)
	}
	out.Compatible = out.Result.OK && !out.ForkDetected
	return out
}

// DetectChainFork compares two full or partial audit chain histories claimed
// for the same network_id (for example, served to two different clients or
// recovered from two backups/mirrors). It locates the exact CommonPrefixSeq
// and ForkSeq where the histories diverge (differing Hash or PrevHash at the
// same Seq, or mismatched boundary prev_hash across adjacent partial slices),
// or confirms strict prefix-extension compatibility when one extends the other.
func DetectChainFork(chainA, chainB []AuditEventSnapshot) *ForkAnalysisResult {
	res := newResult()
	out := &ForkAnalysisResult{
		ScopesAnalyzed: []string{},
		Forks:          []ForkEvidence{},
		Result:         res,
	}

	res.addCheck("fork.audit_chain_validation")
	res.addTrustAssumption(WarnLocalHashChainOnly)
	res.addTrustAssumption("chain fork detection compares audit sequence linkage and event digests (prev_hash/hash) between two supplied histories without asserting which branch is authoritative")
	res.addResidualRisk("without an externally signed checkpoint over the canonical history, comparing two chains can prove equivocation occurred but cannot determine which branch reflects legitimate history")

	if len(chainA) == 0 && len(chainB) == 0 {
		res.addFailure(ErrInputInvalid, "history", "critical", "audit", "audit_chain", "", "CPS-013",
			"at least one non-empty audit chain is required for fork detection")
		out.Result = res.finalize(GuaranteeFailed)
		return out
	}

	// Determine unified scope (network_id) and validate both chains belong to it.
	var (
		haveScope bool
		netID     string
	)
	checkScope := func(label string, evs []AuditEventSnapshot) {
		for i, ev := range evs {
			if !haveScope {
				haveScope = true
				netID = ev.NetworkID
				continue
			}
			if ev.NetworkID != netID {
				res.addFailure(ErrInputInvalid, "history", "critical", scopeLabel(netID), "audit_event", auditEventLabel(ev, label, i), "ARC-007",
					fmt.Sprintf("%s event seq %d has network_id %q, expected %q", label, ev.Seq, ev.NetworkID, netID))
			}
		}
	}
	checkScope("chainA", chainA)
	checkScope("chainB", chainB)

	scope := scopeLabel(netID)
	out.ScopesAnalyzed = []string{scope}

	type indexedEvent struct {
		idx int
		ev  AuditEventSnapshot
	}

	validateSingleChain := func(label string, evs []AuditEventSnapshot) map[int64]indexedEvent {
		bySeq := make(map[int64]indexedEvent, len(evs))
		ordered := make([]indexedEvent, 0, len(evs))
		for i, ev := range evs {
			eid := auditEventLabel(ev, label, i)
			if ev.Seq <= 0 {
				res.addFailure(ErrInputInvalid, "audit", "critical", scope, "audit_event", eid, "DAT-030",
					fmt.Sprintf("%s event %s has non-positive seq %d", label, eid, ev.Seq))
				continue
			}
			if !validLowerHex64(ev.Hash) {
				res.addFailure(ErrAuditHashMismatch, "audit", "critical", scope, "audit_event", eid, "DAT-030",
					fmt.Sprintf("%s event seq %d has invalid 64-char lowercase hex hash", label, ev.Seq))
			}
			if ev.Seq == 1 && ev.PrevHash != "" {
				res.addFailure(ErrAuditChainBroken, "audit", "critical", scope, "audit_event", eid, "DAT-030",
					fmt.Sprintf("%s genesis event seq 1 must have empty prev_hash", label))
			}
			if ev.Seq > 1 && !validLowerHex64(ev.PrevHash) {
				res.addFailure(ErrAuditChainBroken, "audit", "critical", scope, "audit_event", eid, "DAT-030",
					fmt.Sprintf("%s event seq %d has invalid 64-char lowercase hex prev_hash", label, ev.Seq))
			}
			if prev, dup := bySeq[ev.Seq]; dup {
				if !ctEqualString(prev.ev.Hash, ev.Hash) || !ctEqualString(prev.ev.PrevHash, ev.PrevHash) {
					detail := fmt.Sprintf("%s contains internal equivocation at seq %d", label, ev.Seq)
					out.Forks = append(out.Forks, ForkEvidence{
						Kind:    ForkKindChainHashDivergence,
						Scope:   scope,
						SeqA:    ev.Seq,
						SeqB:    ev.Seq,
						HashA:   prev.ev.Hash,
						HashB:   ev.Hash,
						IndexA:  prev.idx,
						IndexB:  i,
						SourceA: label,
						SourceB: label,
						Detail:  detail,
					})
					if out.ForkSeq == 0 || ev.Seq < out.ForkSeq {
						out.ForkSeq = ev.Seq
					}
					res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "audit_event", eid, "CPS-013", detail)
				} else {
					res.addFailure(ErrInputInvalid, "audit", "error", scope, "audit_event", eid, "DAT-030",
						fmt.Sprintf("%s contains duplicate event at seq %d", label, ev.Seq))
				}
				continue
			}
			item := indexedEvent{idx: i, ev: ev}
			bySeq[ev.Seq] = item
			ordered = append(ordered, item)
		}
		sort.Slice(ordered, func(i, j int) bool { return ordered[i].ev.Seq < ordered[j].ev.Seq })
		for i := 1; i < len(ordered); i++ {
			if ordered[i].ev.Seq == ordered[i-1].ev.Seq+1 && !ctEqualString(ordered[i].ev.PrevHash, ordered[i-1].ev.Hash) {
				eid := auditEventLabel(ordered[i].ev, label, ordered[i].idx)
				res.addFailure(ErrAuditChainBroken, "audit", "critical", scope, "audit_event", eid, "DAT-030",
					fmt.Sprintf("%s event seq %d prev_hash does not link to seq %d hash", label, ordered[i].ev.Seq, ordered[i-1].ev.Seq))
			}
		}
		return bySeq
	}

	mapA := validateSingleChain("chainA", chainA)
	mapB := validateSingleChain("chainB", chainB)

	// Build sorted union of sequence numbers across both chains.
	res.addCheck("fork.chain_prefix_and_divergence")
	seqSet := make(map[int64]bool, len(mapA)+len(mapB))
	for s := range mapA {
		seqSet[s] = true
	}
	for s := range mapB {
		seqSet[s] = true
	}
	allSeqs := make([]int64, 0, len(seqSet))
	for s := range seqSet {
		allSeqs = append(allSeqs, s)
	}
	sort.Slice(allSeqs, func(i, j int) bool { return allSeqs[i] < allSeqs[j] })

	var overlapping int64
	for _, seq := range allSeqs {
		a, okA := mapA[seq]
		b, okB := mapB[seq]
		if okA && okB {
			overlapping++
			hashEq := ctEqualString(a.ev.Hash, b.ev.Hash)
			prevEq := ctEqualString(a.ev.PrevHash, b.ev.PrevHash)
			if !hashEq || !prevEq {
				kind := ForkKindChainHashDivergence
				detail := fmt.Sprintf("audit chains diverge at seq %d: chainA and chainB report different event hashes", seq)
				if hashEq && !prevEq {
					kind = ForkKindChainPrevHashDiverge
					detail = fmt.Sprintf("audit chains diverge at seq %d: chainA and chainB report different prev_hash links", seq)
				}
				out.Forks = append(out.Forks, ForkEvidence{
					Kind:    kind,
					Scope:   scope,
					SeqA:    seq,
					SeqB:    seq,
					HashA:   a.ev.Hash,
					HashB:   b.ev.Hash,
					IndexA:  a.idx,
					IndexB:  b.idx,
					SourceA: "chainA",
					SourceB: "chainB",
					Detail:  detail,
				})
				if out.ForkSeq == 0 || seq < out.ForkSeq {
					out.ForkSeq = seq
				}
				res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "audit_event", fmt.Sprintf("%s:%d", scope, seq), "CPS-013", detail)
			} else if out.ForkSeq == 0 {
				out.CommonPrefixSeq = seq
			}
			continue
		}

		// Cross-chain boundary linkage check for partial chains meeting at (seq-1, seq).
		if okA && !okB {
			if prevB, hasPrevB := mapB[seq-1]; hasPrevB && !ctEqualString(a.ev.PrevHash, prevB.ev.Hash) {
				detail := fmt.Sprintf("audit chains diverge at boundary seq %d: chainA prev_hash does not match chainB seq %d hash", seq, seq-1)
				out.Forks = append(out.Forks, ForkEvidence{
					Kind:    ForkKindChainPrevHashDiverge,
					Scope:   scope,
					SeqA:    seq,
					SeqB:    seq - 1,
					HashA:   a.ev.PrevHash,
					HashB:   prevB.ev.Hash,
					IndexA:  a.idx,
					IndexB:  prevB.idx,
					SourceA: "chainA",
					SourceB: "chainB",
					Detail:  detail,
				})
				if out.ForkSeq == 0 || seq < out.ForkSeq {
					out.ForkSeq = seq
				}
				res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "audit_event", fmt.Sprintf("%s:%d", scope, seq), "CPS-013", detail)
			}
		}
		if okB && !okA {
			if prevA, hasPrevA := mapA[seq-1]; hasPrevA && !ctEqualString(b.ev.PrevHash, prevA.ev.Hash) {
				detail := fmt.Sprintf("audit chains diverge at boundary seq %d: chainB prev_hash does not match chainA seq %d hash", seq, seq-1)
				out.Forks = append(out.Forks, ForkEvidence{
					Kind:    ForkKindChainPrevHashDiverge,
					Scope:   scope,
					SeqA:    seq - 1,
					SeqB:    seq,
					HashA:   prevA.ev.Hash,
					HashB:   b.ev.PrevHash,
					IndexA:  prevA.idx,
					IndexB:  b.idx,
					SourceA: "chainA",
					SourceB: "chainB",
					Detail:  detail,
				})
				if out.ForkSeq == 0 || seq < out.ForkSeq {
					out.ForkSeq = seq
				}
				res.addFailure(ErrEquivocationDetected, "history", "critical", scope, "audit_event", fmt.Sprintf("%s:%d", scope, seq), "CPS-013", detail)
			}
		}
	}

	if len(chainA) == 0 || len(chainB) == 0 {
		res.addResidualRisk("one of the supplied audit chains is empty; prefix compatibility is vacuous until both histories contain events")
	} else if overlapping == 0 && len(out.Forks) == 0 {
		res.addResidualRisk("supplied partial audit chains cover disjoint sequence ranges; an undetected fork in omitted intermediate events cannot be ruled out")
	}

	out.ForkDetected = len(out.Forks) > 0
	res.Stats["chain_a_events"] = int64(len(chainA))
	res.Stats["chain_b_events"] = int64(len(chainB))
	res.Stats["overlapping_seqs"] = overlapping
	res.Stats["common_prefix_seq"] = out.CommonPrefixSeq
	res.Stats["fork_seq"] = out.ForkSeq
	res.Stats["forks_detected"] = int64(len(out.Forks))

	out.Result = res.finalize(GuaranteeSelfConsistentOnly)
	out.Compatible = out.Result.OK && !out.ForkDetected
	return out
}

func extractObservationSigners(obs CheckpointObservation) []string {
	if len(obs.Attestations) > 0 {
		seen := make(map[string]bool, len(obs.Attestations))
		out := make([]string, 0, len(obs.Attestations))
		for _, att := range obs.Attestations {
			if att.SignerID != "" && !seen[att.SignerID] {
				seen[att.SignerID] = true
				out = append(out, att.SignerID)
			}
		}
		sort.Strings(out)
		return out
	}
	if obs.SignerID != "" {
		return []string{obs.SignerID}
	}
	return nil
}

func auditEventLabel(ev AuditEventSnapshot, chainLabel string, idx int) string {
	if ev.ID != "" {
		return ev.ID
	}
	return fmt.Sprintf("%s#%d:seq%d", chainLabel, idx, ev.Seq)
}
