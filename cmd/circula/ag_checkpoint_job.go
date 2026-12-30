package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

const (
	envCheckpointInterval    = envPrefix + "CHECKPOINT_INTERVAL"
	envCheckpointLogFile     = envPrefix + "CHECKPOINT_LOG_FILE"
	envCheckpointSignKeyFile = envPrefix + "CHECKPOINT_SIGN_KEY_FILE"
	envCheckpointSignerID    = envPrefix + "CHECKPOINT_SIGNER_ID"
	envCheckpointInstanceID  = envPrefix + "CHECKPOINT_INSTANCE_ID"
	envCheckpointNetwork     = envPrefix + "CHECKPOINT_NETWORK"

	defaultCheckpointInterval = time.Hour
)

func init() {
	extraPeriodicJobs = append(extraPeriodicJobs, func(j *jobRunner) []periodicJob {
		return checkpointPeriodicJobsFromEnv(j, os.LookupEnv)
	})
}

// CheckpointJobOptions configures one verifiable state reconciliation and
// optional signed checkpointing cycle.
//
// Trust boundary: operator-held signing keys and local checkpoint logs provide
// tamper, rollback, and equivocation detection when checkpoint logs and
// verifying public keys are retained independently of the live database host.
// They do NOT prevent a malicious operator acting alone from altering live
// database state prior to external anchoring.
type CheckpointJobOptions struct {
	InstanceID        string
	NetworkFilter     string // empty reconciles all networks
	SignKeyFile       string // optional Ed25519 seed file (paired with CheckpointLogFile)
	SignerID          string // optional signer_id override
	CheckpointLogFile string // optional external append-only JSONL FileCheckpointLog
}

// NetworkCheckpointResult captures the reconciliation and optional checkpoint
// signing outcome for one network within a RunCheckpointCycle execution.
type NetworkCheckpointResult struct {
	NetworkID          string                             `json:"network_id"`
	NetworkSlug        string                             `json:"network_slug"`
	Verified           bool                               `json:"verified"`
	Anomalies          []statebridge.Anomaly              `json:"anomalies,omitempty"`
	Commitment         *statecommit.StateCommitment       `json:"commitment,omitempty"`
	CheckpointAppended bool                               `json:"checkpoint_appended"`
	SignedCheckpoint   *statecommit.SignedStateCheckpoint `json:"signed_checkpoint,omitempty"`
	RefusedSignReason  string                             `json:"refused_sign_reason,omitempty"`
	Error              string                             `json:"error,omitempty"`
}

// CheckpointCycleSummary summarizes one execution of RunCheckpointCycle across
// all resolved networks.
type CheckpointCycleSummary struct {
	RanAtMs             int64                     `json:"ran_at_ms"`
	NetworksChecked     int                       `json:"networks_checked"`
	NetworksVerified    int                       `json:"networks_verified"`
	AnomaliesFound      int                       `json:"anomalies_found"`
	CheckpointsAppended int                       `json:"checkpoints_appended"`
	Networks            []NetworkCheckpointResult `json:"networks,omitempty"`
	Errors              []string                  `json:"errors,omitempty"`
}

// RunCheckpointCycle opens dbPath strictly read-only, resolves all matching
// networks via statebridge.ResolveNetworks, reconciles each network, detects
// anomalies, refuses to sign any network with anomalies, and — when both an
// Ed25519 signer key file and checkpoint log file are configured — signs a
// SignedStateCheckpoint and appends it to FileCheckpointLog with monotonic
// sequence and rollback/equivocation enforcement.
func RunCheckpointCycle(ctx context.Context, dbPath string, opts CheckpointJobOptions, now time.Time) (*CheckpointCycleSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return nil, fmt.Errorf("state checkpoint cycle: database path is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	instanceID := strings.TrimSpace(opts.InstanceID)
	if instanceID == "" {
		instanceID = statebridge.DefaultInstanceID
	}

	var signer *statecommit.Ed25519CheckpointSigner
	var cpLog *statebridge.FileCheckpointLog
	var existingEntries []statebridge.CheckpointLogEntry

	signKeyFile := strings.TrimSpace(opts.SignKeyFile)
	cpLogPath := strings.TrimSpace(opts.CheckpointLogFile)
	if signKeyFile != "" && cpLogPath != "" {
		var err error
		signer, err = statebridge.LoadEd25519SignerFile(signKeyFile, strings.TrimSpace(opts.SignerID))
		if err != nil {
			return nil, fmt.Errorf("state checkpoint cycle: load signer key: %w", err)
		}
		defer signer.Close()

		cpLog, err = statebridge.OpenFileCheckpointLog(cpLogPath)
		if err != nil {
			return nil, fmt.Errorf("state checkpoint cycle: open checkpoint log: %w", err)
		}
		existingEntries, err = cpLog.ReadAll()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("state checkpoint cycle: read checkpoint log: %w", err)
		}
		if errors.Is(err, fs.ErrNotExist) {
			existingEntries = nil
		}
	}

	db, err := openReadOnly(dbPath)
	if err != nil {
		return nil, fmt.Errorf("state checkpoint cycle: open read-only db: %w", err)
	}
	defer func() { _ = db.Close() }()

	nets, err := statebridge.ResolveNetworks(ctx, db, strings.TrimSpace(opts.NetworkFilter))
	if err != nil {
		return nil, fmt.Errorf("state checkpoint cycle: resolve networks: %w", err)
	}

	extractOpts := statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       now,
	}

	summary := &CheckpointCycleSummary{
		RanAtMs:  now.UnixMilli(),
		Networks: make([]NetworkCheckpointResult, 0, len(nets)),
	}

	for _, n := range nets {
		summary.NetworksChecked++
		netRes := NetworkCheckpointResult{
			NetworkID:   n.ID,
			NetworkSlug: n.Slug,
		}

		rep, rerr := statebridge.BuildStateCommitmentFromDB(ctx, db, n.ID, extractOpts)
		if rerr != nil {
			msg := fmt.Sprintf("network %s (%s): reconcile failed: %v", n.Slug, n.ID, rerr)
			netRes.Error = msg
			summary.Errors = append(summary.Errors, msg)
			summary.Networks = append(summary.Networks, netRes)
			continue
		}

		netRes.Commitment = rep.Commitment
		netRes.Anomalies = rep.Anomalies
		summary.AnomaliesFound += len(rep.Anomalies)

		verified := rep.VerificationResult != nil && rep.VerificationResult.OK && len(rep.Anomalies) == 0 && rep.Commitment != nil
		if !verified {
			netRes.Verified = false
			if signer != nil && cpLog != nil {
				netRes.RefusedSignReason = fmt.Sprintf("refused to sign checkpoint: %d reconciliation anomaly/ies detected", len(rep.Anomalies))
			}
			summary.Networks = append(summary.Networks, netRes)
			continue
		}

		netRes.Verified = true
		summary.NetworksVerified++

		if signer != nil && cpLog != nil {
			nextBackupSeq := nextBackupSeqForScope(existingEntries, instanceID, n.ID)
			sc, serr := statebridge.SignCommitmentSingle(rep.Commitment, signer, nextBackupSeq, now.UnixMilli())
			if serr != nil {
				msg := fmt.Sprintf("network %s (%s): sign checkpoint failed: %v", n.Slug, n.ID, serr)
				netRes.Error = msg
				netRes.RefusedSignReason = msg
				summary.Errors = append(summary.Errors, msg)
				summary.Networks = append(summary.Networks, netRes)
				continue
			}
			if aerr := cpLog.AppendSingle(sc); aerr != nil {
				msg := fmt.Sprintf("network %s (%s): append checkpoint rejected: %v", n.Slug, n.ID, aerr)
				netRes.Error = msg
				netRes.RefusedSignReason = msg
				summary.Errors = append(summary.Errors, msg)
				summary.Networks = append(summary.Networks, netRes)
				continue
			}
			scCopy := sc
			existingEntries = append(existingEntries, statebridge.CheckpointLogEntry{
				Format: "single",
				Single: &scCopy,
			})
			netRes.CheckpointAppended = true
			netRes.SignedCheckpoint = &scCopy
			summary.CheckpointsAppended++
		}

		summary.Networks = append(summary.Networks, netRes)
	}

	return summary, nil
}

func nextBackupSeqForScope(entries []statebridge.CheckpointLogEntry, instanceID, networkID string) int64 {
	var maxSeq int64
	found := false
	for _, entry := range entries {
		var p statecommit.StateCheckpointPayload
		switch entry.Format {
		case "single":
			if entry.Single == nil {
				continue
			}
			p = entry.Single.Payload
		case "quorum":
			if entry.Quorum == nil {
				continue
			}
			p = entry.Quorum.Payload
		default:
			continue
		}
		if p.Context.InstanceID != instanceID || p.Context.NetworkID != networkID {
			continue
		}
		if !found || p.BackupSeq > maxSeq {
			maxSeq = p.BackupSeq
			found = true
		}
	}
	if !found {
		return 1
	}
	return maxSeq + 1
}

// checkpointPeriodicJobsFromEnv builds the opt-in scheduled verifiable state
// commitment and checkpoint job when CIRCULA_CHECKPOINT_INTERVAL or
// CIRCULA_CHECKPOINT_LOG_FILE is configured in the environment. When neither is
// set, it returns nil so default servers and existing tests have zero change.
func checkpointPeriodicJobsFromEnv(j *jobRunner, lookup func(string) (string, bool)) []periodicJob {
	if j == nil || j.cfg == nil || lookup == nil {
		return nil
	}
	rawInterval, hasInterval := lookup(envCheckpointInterval)
	rawLogFile, hasLogFile := lookup(envCheckpointLogFile)
	rawInterval = strings.TrimSpace(rawInterval)
	rawLogFile = strings.TrimSpace(rawLogFile)

	if (!hasInterval || rawInterval == "") && (!hasLogFile || rawLogFile == "") {
		return nil
	}

	interval := defaultCheckpointInterval
	if rawInterval != "" {
		if rawInterval == "0" {
			return nil
		}
		d, err := time.ParseDuration(rawInterval)
		if err != nil {
			if j.logger != nil {
				j.logger.Warn("ignoring invalid verifiable state checkpoint interval", "env", envCheckpointInterval, "error", err)
			}
			return nil
		}
		if d <= 0 {
			return nil
		}
		interval = d
	}

	signKeyFile, _ := lookup(envCheckpointSignKeyFile)
	signerID, _ := lookup(envCheckpointSignerID)
	instanceID, _ := lookup(envCheckpointInstanceID)
	networkFilter, _ := lookup(envCheckpointNetwork)

	instanceID = strings.TrimSpace(instanceID)
	if instanceID == "" {
		instanceID = deriveStateInstanceID(j.cfg.PublicBaseURL)
	}
	opts := CheckpointJobOptions{
		InstanceID:        instanceID,
		NetworkFilter:     strings.TrimSpace(networkFilter),
		SignKeyFile:       strings.TrimSpace(signKeyFile),
		SignerID:          strings.TrimSpace(signerID),
		CheckpointLogFile: rawLogFile,
	}

	return []periodicJob{
		{
			name:     "state-checkpoint",
			interval: interval,
			fn: func(ctx context.Context) error {
				sum, err := RunCheckpointCycle(ctx, j.cfg.Database, opts, j.currentTime().UTC())
				if err != nil {
					return err
				}
				if j.logger != nil {
					j.logger.Info("verifiable state checkpoint cycle completed",
						"networks_checked", sum.NetworksChecked,
						"networks_verified", sum.NetworksVerified,
						"anomalies_found", sum.AnomaliesFound,
						"checkpoints_appended", sum.CheckpointsAppended)
				}
				if sum.AnomaliesFound > 0 || len(sum.Errors) > 0 {
					if j.logger != nil {
						j.logger.Error("verifiable state checkpoint cycle detected anomalies or errors",
							"anomalies_found", sum.AnomaliesFound,
							"error_count", len(sum.Errors))
					}
					return fmt.Errorf("state checkpoint cycle detected %d anomaly/ies and %d error(s)", sum.AnomaliesFound, len(sum.Errors))
				}
				return nil
			},
		},
	}
}
