package recoveryapp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/djshellshoxxx/circula/internal/statecommit"
)

// RestoreRecoveryChoice names the explicit operator choice when recovering an
// interrupted restore.
type RestoreRecoveryChoice string

const (
	// ChoiceKeepLive verifies and retains the live database file at dbPath.
	ChoiceKeepLive RestoreRecoveryChoice = "keep_live"
	// ChoiceRollbackToPrevious verifies and restores dbPath.pre-restore-swap.
	ChoiceRollbackToPrevious RestoreRecoveryChoice = "rollback_to_previous"
)

// SidecarInfo records existence and size of one database sidecar file.
type SidecarInfo struct {
	Suffix string `json:"suffix"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Mode   string `json:"mode,omitempty"`
}

// CandidateDBInspection reports read-only integrity and commitment results for
// one surviving candidate DB set (live, previous, or partial).
type CandidateDBInspection struct {
	Role            string                     `json:"role"` // live, previous, partial
	Path            string                     `json:"path"`
	Exists          bool                       `json:"exists"`
	SHA256          string                     `json:"sha256,omitempty"`
	Sidecars        []SidecarInfo              `json:"sidecars,omitempty"`
	HasPendingLog   bool                       `json:"has_pending_log"`
	IntegrityCheck  string                     `json:"integrity_check,omitempty"`
	IntegrityOK     bool                       `json:"integrity_ok"`
	SchemaVersion   int                        `json:"schema_version,omitempty"`
	PlatformAuditOK bool                       `json:"platform_audit_ok"`
	AllOK           bool                       `json:"all_ok"`
	Findings        []string                   `json:"findings,omitempty"`
	CommitmentsRoot string                     `json:"commitments_root,omitempty"`
	Commitments     []NetworkStateVerification `json:"commitments,omitempty"`
	InspectError    string                     `json:"inspect_error,omitempty"`
}

// InterruptedRestoreReport diagnoses an interrupted restore without modifying
// or checkpointing any file on disk.
type InterruptedRestoreReport struct {
	DBPath              string                `json:"db_path"`
	InstanceID          string                `json:"instance_id,omitempty"`
	CheckedAt           time.Time             `json:"checked_at"`
	Interrupted         bool                  `json:"interrupted"`
	MarkerPresent       bool                  `json:"marker_present"`
	MarkerValid         bool                  `json:"marker_valid"`
	MarkerError         string                `json:"marker_error,omitempty"`
	Marker              *restoreMarkerFile    `json:"marker,omitempty"`
	PreRestoreSwapFiles []string              `json:"pre_restore_swap_files,omitempty"`
	PartialFiles        []string              `json:"partial_files,omitempty"`
	Live                CandidateDBInspection `json:"live"`
	Previous            CandidateDBInspection `json:"previous"`
	Partial             CandidateDBInspection `json:"partial"`
	Recommendation      string                `json:"recommendation"`
}

// RestoreRecoveryPlan specifies an explicit, verified recovery action for an
// interrupted restore.
type RestoreRecoveryPlan struct {
	Choice            RestoreRecoveryChoice
	TargetDBID        string
	InstanceID        string
	Executor          string
	SingleCheckpoints []statecommit.SignedStateCheckpoint
	QuorumCheckpoints []statecommit.QuorumStateCheckpoint
	CheckpointPubKeys []statecommit.QuorumSigner
	CheckpointQuorum  int
	AllowRollback     bool
	ReceiptPath       string
}

// InterruptedRecoveryReceipt records the attributable result of a completed
// interrupted-restore recovery.
type InterruptedRecoveryReceipt struct {
	Choice                  RestoreRecoveryChoice  `json:"choice"`
	DBPath                  string                 `json:"db_path"`
	TargetDBID              string                 `json:"target_db_id"`
	InstanceID              string                 `json:"instance_id"`
	ChosenSHA256            string                 `json:"chosen_sha256"`
	CeremonyID              string                 `json:"ceremony_id"`
	Operation               string                 `json:"operation"`
	NonceHex                string                 `json:"nonce_hex"`
	VerifiedOperators       []string               `json:"verified_operators"`
	ExecutedBy              string                 `json:"executed_by"`
	ExecutedAt              time.Time              `json:"executed_at"`
	CommitmentsRoot         string                 `json:"commitments_root"`
	CheckpointVerified      bool                   `json:"checkpoint_verified"`
	RollbackOverrideApplied bool                   `json:"rollback_override_applied"`
	Divergences             []CheckpointDivergence `json:"divergences,omitempty"`
	ClearedArtifacts        []string               `json:"cleared_artifacts,omitempty"`
}

// InspectInterruptedRestore inspects dbPath, dbPath.restore-in-progress,
// dbPath.pre-restore-swap (+ -wal/-shm/-journal), and dbPath.restore-partial
// (+ sidecars) strictly without mutating original files. Each surviving DB set
// is copied to a private temporary directory before SQLite opens it.
func InspectInterruptedRestore(ctx context.Context, dbPath, instanceID string, now time.Time) (*InterruptedRestoreReport, error) {
	if dbPath == "" {
		return nil, errors.New("recoveryapp: db_path is required")
	}
	if instanceID == "" {
		instanceID = "default"
	}
	ts := now.UTC()
	rep := &InterruptedRestoreReport{
		DBPath:     dbPath,
		InstanceID: instanceID,
		CheckedAt:  ts,
	}

	markerPath := dbPath + restoreMarkerSuffix
	if fi, err := os.Lstat(markerPath); err == nil {
		rep.Interrupted = true
		rep.MarkerPresent = true
		if fi.Mode()&os.ModeSymlink != 0 {
			rep.MarkerError = "restore marker is a symlink"
		} else if !fi.Mode().IsRegular() {
			rep.MarkerError = "restore marker is not a regular file"
		} else {
			var m restoreMarkerFile
			if derr := readBoundedRegularJSON(markerPath, &m); derr != nil {
				rep.MarkerError = derr.Error()
			} else if m.Version != 1 || m.Database == "" {
				rep.MarkerError = fmt.Sprintf("invalid restore marker version=%d database=%q", m.Version, m.Database)
			} else {
				rep.MarkerValid = true
				rep.Marker = &m
			}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	preBase := dbPath + preSwapSuffix
	partBase := dbPath + partialSuffix
	for _, suffix := range restoreSidecars {
		if _, err := os.Lstat(preBase + suffix); err == nil {
			rep.Interrupted = true
			rep.PreRestoreSwapFiles = append(rep.PreRestoreSwapFiles, preBase+suffix)
		}
		if _, err := os.Lstat(partBase + suffix); err == nil {
			rep.PartialFiles = append(rep.PartialFiles, partBase+suffix)
		}
	}

	tmpDir, err := os.MkdirTemp("", "circula-inspect-interrupted-*")
	if err != nil {
		return nil, err
	}
	defer secureRemoveDir(tmpDir)

	rep.Live = inspectCandidateSet(ctx, "live", dbPath, instanceID, filepath.Join(tmpDir, "live.db"))
	rep.Previous = inspectCandidateSet(ctx, "previous", preBase, instanceID, filepath.Join(tmpDir, "previous.db"))
	rep.Partial = inspectCandidateSet(ctx, "partial", partBase, instanceID, filepath.Join(tmpDir, "partial.db"))

	switch {
	case !rep.Interrupted:
		rep.Recommendation = "no interrupted restore detected"
	case rep.Live.AllOK && rep.Previous.AllOK:
		rep.Recommendation = "both live and previous databases pass integrity/ledger checks; compare commitments_root against external checkpoints before choosing keep_live or rollback_to_previous with a 2-of-3 ceremony"
	case rep.Live.AllOK:
		rep.Recommendation = "live database passes integrity/ledger checks; verify against external checkpoints and recover with choice=keep_live and a 2-of-3 ceremony"
	case rep.Previous.AllOK:
		rep.Recommendation = "previous database passes integrity/ledger checks while live does not; verify against external checkpoints and recover with choice=rollback_to_previous and a 2-of-3 ceremony"
	default:
		rep.Recommendation = "neither live nor previous passes integrity/ledger checks; restore from an authenticated encrypted backup using recovery-restore with a 2-of-3 ceremony"
	}
	return rep, nil
}

func inspectCandidateSet(ctx context.Context, role, srcBase, instanceID, copyBase string) CandidateDBInspection {
	out := CandidateDBInspection{Role: role, Path: srcBase}
	for _, suffix := range restoreSidecars {
		p := srcBase + suffix
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			out.InspectError = err.Error()
			return out
		}
		if suffix == "" {
			out.Exists = true
		} else {
			out.Sidecars = append(out.Sidecars, SidecarInfo{
				Suffix: suffix,
				Path:   p,
				Size:   fi.Size(),
				Mode:   fi.Mode().String(),
			})
			if (suffix == "-wal" || suffix == "-journal") && (!fi.Mode().IsRegular() || fi.Size() > 0) {
				out.HasPendingLog = true
			}
		}
	}
	if !out.Exists {
		return out
	}

	if sum, _, err := sha256RegularFile(srcBase); err != nil {
		out.InspectError = err.Error()
		return out
	} else {
		out.SHA256 = sum
	}

	if err := copyDBSetForInspection(srcBase, copyBase); err != nil {
		out.InspectError = err.Error()
		return out
	}
	state, err := ComputeDBStateCommitments(ctx, copyBase, instanceID)
	if err != nil {
		out.InspectError = err.Error()
		return out
	}
	out.IntegrityCheck = state.IntegrityCheck
	out.IntegrityOK = state.IntegrityOK
	out.SchemaVersion = state.SchemaVersion
	out.PlatformAuditOK = state.PlatformAuditOK
	out.AllOK = state.AllOK
	out.CommitmentsRoot = state.CommitmentsRoot
	out.Commitments = state.Networks
	out.Findings = append(out.Findings, state.PlatformFindings...)
	for _, n := range state.Networks {
		out.Findings = append(out.Findings, n.Findings...)
		if n.CommitmentError != "" {
			out.Findings = append(out.Findings, n.NetworkID+": "+n.CommitmentError)
		}
	}
	return out
}

// RecoverInterruptedRestore safely resolves an interrupted restore after
// verifying the operator's explicit choice (keep_live or rollback_to_previous),
// a valid 2-of-3 Ed25519 recovery ceremony bound to the chosen DB file SHA-256
// and target_db_id, SQLite/ledger/audit integrity, and optional external checkpoints.
func RecoverInterruptedRestore(ctx context.Context, dbPath string, plan RestoreRecoveryPlan, ceremony *PortableRecoveryCeremony, operatorKeys []OperatorSigningKey, now time.Time) (*InterruptedRecoveryReceipt, error) {
	if dbPath == "" || plan.TargetDBID == "" || plan.InstanceID == "" {
		return nil, errors.New("recoveryapp: db_path, target_db_id, and instance_id are required")
	}
	if plan.Choice != ChoiceKeepLive && plan.Choice != ChoiceRollbackToPrevious {
		return nil, fmt.Errorf("recoveryapp: invalid recovery choice %q (want %q or %q)", plan.Choice, ChoiceKeepLive, ChoiceRollbackToPrevious)
	}
	executor, err := validateOperatorLabel(plan.Executor)
	if err != nil {
		return nil, err
	}
	if ceremony == nil {
		return nil, fmt.Errorf("%w: recovering an interrupted restore requires a verified 2-of-3 ceremony", ErrInsufficientQuorum)
	}
	if len(operatorKeys) == 0 {
		return nil, fmt.Errorf("%w: trusted operator keys are required", ErrUnknownOperatorKey)
	}
	ts := time.UnixMilli(now.UTC().UnixMilli()).UTC()

	report, err := InspectInterruptedRestore(ctx, dbPath, plan.InstanceID, ts)
	if err != nil {
		return nil, err
	}
	if !report.Interrupted {
		return nil, fmt.Errorf("recoveryapp: no interrupted restore detected for %s", dbPath)
	}

	var chosenSrc string
	switch plan.Choice {
	case ChoiceKeepLive:
		if !report.Live.Exists {
			return nil, errors.New("recoveryapp: keep_live chosen but live database file does not exist")
		}
		chosenSrc = dbPath
	case ChoiceRollbackToPrevious:
		if !report.Previous.Exists {
			return nil, errors.New("recoveryapp: rollback_to_previous chosen but .pre-restore-swap file does not exist")
		}
		chosenSrc = dbPath + preSwapSuffix
	}

	chosenSHA, _, err := sha256RegularFile(chosenSrc)
	if err != nil {
		return nil, fmt.Errorf("recoveryapp: hash chosen database: %w", err)
	}

	qv, err := VerifyCeremonyQuorum(ceremony, operatorKeys, VerifyCeremonyExpectation{
		AllowedOperations: []string{OpBackupRestore, OpTamperRecovery, OpRollbackOverride},
		BackupSHA256:      chosenSHA,
		TargetDBID:        plan.TargetDBID,
		MinQuorum:         DefaultRequiredQuorum,
	}, ts)
	if err != nil {
		return nil, err
	}

	// Copy chosen DB (+ sidecars) into a private directory beside dbPath and verify
	// schema, SQLite integrity, double-entry conservation, audit chain, and checkpoints.
	targetDir := filepath.Dir(dbPath)
	stageDir, err := os.MkdirTemp(targetDir, ".circula-resume-stage-*")
	if err != nil {
		return nil, err
	}
	defer secureRemoveDir(stageDir)
	stagedDB := filepath.Join(stageDir, "chosen.db")
	if err := copyDBSetForInspection(chosenSrc, stagedDB); err != nil {
		return nil, err
	}

	allowRollback := plan.AllowRollback || qv.Operation == OpRollbackOverride
	candRes, err := VerifyBackupCandidateAgainstCheckpoints(ctx, stagedDB, VerifyRestoreOptions{
		InstanceID:        plan.InstanceID,
		TargetDBID:        plan.TargetDBID,
		BackupSHA256:      chosenSHA,
		SingleCheckpoints: plan.SingleCheckpoints,
		QuorumCheckpoints: plan.QuorumCheckpoints,
		CheckpointPubKeys: plan.CheckpointPubKeys,
		CheckpointQuorum:  plan.CheckpointQuorum,
		AllowRollback:     allowRollback,
		OverrideCeremony:  ceremony,
		OperatorKeys:      operatorKeys,
		Now:               ts,
	})
	if err != nil {
		return nil, err
	}
	if ceremony.Ceremony.ExpectedCheckpointRoot != "" &&
		!statecommit.EqualHexDigestConstantTime(candRes.State.CommitmentsRoot, ceremony.Ceremony.ExpectedCheckpointRoot) {
		return nil, fmt.Errorf("%w: chosen commitments_root %s != ceremony expected_checkpoint_root %s",
			ErrCheckpointMismatch, candRes.State.CommitmentsRoot, ceremony.Ceremony.ExpectedCheckpointRoot)
	}

	var cleared []string
	if plan.Choice == ChoiceRollbackToPrevious {
		// Replace live DB set with the verified previous DB set safely:
		// move previous files onto live names after clearing old live files,
		// keeping a rollback copy in stageDir until post-verification passes.
		preBase := dbPath + preSwapSuffix
		liveBackupBase := filepath.Join(stageDir, "old-live.db")
		var movedLive, movedPre []string
		restoreMoved := func() {
			for _, suffix := range movedPre {
				_ = os.Rename(dbPath+suffix, preBase+suffix)
			}
			for _, suffix := range movedLive {
				_ = os.Rename(liveBackupBase+suffix, dbPath+suffix)
			}
			_ = syncDirPath(targetDir)
		}
		for _, suffix := range restoreSidecars {
			if _, err := os.Lstat(dbPath + suffix); err == nil {
				if err := os.Rename(dbPath+suffix, liveBackupBase+suffix); err != nil {
					restoreMoved()
					return nil, fmt.Errorf("recoveryapp: stage old live file %s: %w", dbPath+suffix, err)
				}
				movedLive = append(movedLive, suffix)
			}
		}
		_ = syncDirPath(targetDir)
		for _, suffix := range restoreSidecars {
			if _, err := os.Lstat(preBase + suffix); err == nil {
				if err := os.Rename(preBase+suffix, dbPath+suffix); err != nil {
					restoreMoved()
					return nil, fmt.Errorf("recoveryapp: install previous db file %s: %w", preBase+suffix, err)
				}
				movedPre = append(movedPre, suffix)
				cleared = append(cleared, preBase+suffix)
			}
		}
		_ = syncDirPath(targetDir)
		post, err := ComputeDBStateCommitments(ctx, dbPath, plan.InstanceID)
		if err != nil || !post.AllOK || !statecommit.EqualHexDigestConstantTime(post.CommitmentsRoot, candRes.State.CommitmentsRoot) {
			restoreMoved()
			return nil, fmt.Errorf("%w: post-recovery verification failed (err=%v)", ErrCandidateIntegrityFailed, err)
		}
	} else {
		// keep_live: verify live DB directly once more and remove .pre-restore-swap*.
		post, err := ComputeDBStateCommitments(ctx, dbPath, plan.InstanceID)
		if err != nil || !post.AllOK || !statecommit.EqualHexDigestConstantTime(post.CommitmentsRoot, candRes.State.CommitmentsRoot) {
			return nil, fmt.Errorf("%w: live DB failed re-verification (err=%v)", ErrCandidateIntegrityFailed, err)
		}
		preBase := dbPath + preSwapSuffix
		for _, suffix := range restoreSidecars {
			p := preBase + suffix
			if err := os.Remove(p); err == nil {
				cleared = append(cleared, p)
			} else if !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		_ = syncDirPath(targetDir)
	}

	// Remove any .restore-partial* files.
	partBase := dbPath + partialSuffix
	for _, suffix := range restoreSidecars {
		p := partBase + suffix
		if err := os.Remove(p); err == nil {
			cleared = append(cleared, p)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	_ = syncDirPath(targetDir)

	// Clear the interrupted restore marker last.
	markerPath := dbPath + restoreMarkerSuffix
	if err := os.Remove(markerPath); err == nil {
		cleared = append(cleared, markerPath)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	_ = syncDirPath(targetDir)

	receipt := &InterruptedRecoveryReceipt{
		Choice:                  plan.Choice,
		DBPath:                  dbPath,
		TargetDBID:              plan.TargetDBID,
		InstanceID:              plan.InstanceID,
		ChosenSHA256:            chosenSHA,
		CeremonyID:              qv.CeremonyID,
		Operation:               qv.Operation,
		NonceHex:                qv.NonceHex,
		VerifiedOperators:       qv.VerifiedOperators,
		ExecutedBy:              executor,
		ExecutedAt:              ts,
		CommitmentsRoot:         candRes.State.CommitmentsRoot,
		CheckpointVerified:      candRes.CheckpointVerified,
		RollbackOverrideApplied: candRes.RollbackOverrideApplied,
		Divergences:             candRes.Divergences,
		ClearedArtifacts:        cleared,
	}
	if plan.ReceiptPath != "" {
		if err := writeAtomicPrivateJSON(plan.ReceiptPath, receipt); err != nil {
			return receipt, fmt.Errorf("recoveryapp: recovery completed but failed writing receipt: %w", err)
		}
	}
	return receipt, nil
}
