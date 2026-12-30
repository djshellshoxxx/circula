package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/privacyapp"
	"github.com/djshellshoxxx/circula/internal/recoveryapp"
)

const (
	envRetentionEnforceInterval = "CIRCULA_RETENTION_ENFORCE_INTERVAL"
	envRetentionDataClass       = "CIRCULA_RETENTION_DATA_CLASS"
	envRetentionDays            = "CIRCULA_RETENTION_DAYS"
	envRetentionNetworkID       = "CIRCULA_RETENTION_NETWORK_ID"

	retentionJobName          = "privacy_retention_readiness"
	retentionJobOperatorLabel = "serve-retention-job"
	defaultRetentionDays      = 30
)

// RetentionAndReadinessSummary captures the privacy-minimal outcome of one
// retention enforcement and distributed-recovery readiness cycle.
type RetentionAndReadinessSummary struct {
	RetentionReport       *privacyapp.RetentionReport               `json:"retention_report"`
	ExpiredMessagesPurged int64                                     `json:"expired_messages_purged"`
	ActiveOperatorKeys    int                                       `json:"active_operator_keys"`
	RequiredQuorum        int                                       `json:"required_quorum"`
	QuorumReady           bool                                      `json:"quorum_ready"`
	UnavailableTolerance  int                                       `json:"unavailable_tolerance"`
	MigrationCompatible   bool                                      `json:"migration_compatible"`
	MigrationReport       *recoveryapp.MigrationCompatibilityReport `json:"migration_report,omitempty"`
	CheckedAt             time.Time                                 `json:"checked_at"`
}

type retentionJobSchedule struct {
	Enabled  bool
	Interval time.Duration
	Policies []privacyapp.RetentionPolicy
}

func init() {
	extraPeriodicJobs = append(extraPeriodicJobs, buildRetentionPeriodicJobs)
}

func buildRetentionPeriodicJobs(j *jobRunner) []periodicJob {
	return buildRetentionPeriodicJobsFromEnv(j, os.LookupEnv)
}

func parseRetentionJobSchedule(lookup func(string) (string, bool)) (retentionJobSchedule, error) {
	rawInterval, ok := lookup(envRetentionEnforceInterval)
	rawInterval = strings.TrimSpace(rawInterval)
	if !ok || rawInterval == "" || strings.EqualFold(rawInterval, "off") || rawInterval == "0" || rawInterval == "0s" {
		return retentionJobSchedule{Enabled: false}, nil
	}
	interval, err := time.ParseDuration(rawInterval)
	if err != nil || interval <= 0 {
		return retentionJobSchedule{}, fmt.Errorf("%s must be a positive duration (got %q)", envRetentionEnforceInterval, rawInterval)
	}

	days := defaultRetentionDays
	if rawDays, hasDays := lookup(envRetentionDays); hasDays && strings.TrimSpace(rawDays) != "" {
		parsed, perr := strconv.Atoi(strings.TrimSpace(rawDays))
		if perr != nil || parsed <= 0 || parsed > privacyapp.MaxRetentionDays {
			return retentionJobSchedule{}, fmt.Errorf("%s must be an integer in 1..%d (got %q)", envRetentionDays, privacyapp.MaxRetentionDays, rawDays)
		}
		days = parsed
	}

	networkID := ""
	if rawNet, hasNet := lookup(envRetentionNetworkID); hasNet {
		networkID = strings.TrimSpace(rawNet)
	}

	var classes []privacyapp.RetentionClass
	if rawClasses, hasClasses := lookup(envRetentionDataClass); hasClasses && strings.TrimSpace(rawClasses) != "" {
		for _, part := range splitCSV(rawClasses) {
			cls := privacyapp.RetentionClass(part)
			if !cls.Valid() {
				return retentionJobSchedule{}, fmt.Errorf("%s contains unsupported data class %q", envRetentionDataClass, part)
			}
			if cls == privacyapp.DataClassExpiredSessions && networkID != "" {
				return retentionJobSchedule{}, fmt.Errorf("%s=%s cannot be combined with %s", envRetentionDataClass, cls, envRetentionNetworkID)
			}
			classes = append(classes, cls)
		}
	}
	if len(classes) == 0 {
		classes = []privacyapp.RetentionClass{privacyapp.DataClassEphemeralMessages}
	}

	policies := make([]privacyapp.RetentionPolicy, 0, len(classes))
	for _, cls := range classes {
		policies = append(policies, privacyapp.RetentionPolicy{
			NetworkID:     networkID,
			DataClass:     cls,
			RetentionDays: days,
		})
	}
	return retentionJobSchedule{
		Enabled:  true,
		Interval: interval,
		Policies: policies,
	}, nil
}

func buildRetentionPeriodicJobsFromEnv(j *jobRunner, lookup func(string) (string, bool)) []periodicJob {
	if j == nil || j.cfg == nil || strings.TrimSpace(j.cfg.Database) == "" {
		return nil
	}
	sched, err := parseRetentionJobSchedule(lookup)
	if err != nil {
		if j.logger != nil {
			j.logger.Warn("opt-in privacy retention job disabled due to invalid configuration", "error", err)
		}
		return nil
	}
	if !sched.Enabled {
		return nil
	}
	return []periodicJob{{
		name:     retentionJobName,
		interval: sched.Interval,
		fn: func(ctx context.Context) error {
			now := j.currentTime().UTC()
			var errs []error
			for _, pol := range sched.Policies {
				sum, err := RunRetentionAndReadinessCycle(ctx, j.cfg.Database, pol, now)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				if j.logger != nil {
					var pruned int64
					if sum.RetentionReport != nil {
						pruned = sum.RetentionReport.RecordsPruned
					}
					j.logger.Info("privacy retention and recovery readiness cycle completed",
						"data_class", string(pol.DataClass),
						"retention_days", pol.RetentionDays,
						"records_pruned", pruned,
						"expired_messages_purged", sum.ExpiredMessagesPurged,
						"active_operator_keys", sum.ActiveOperatorKeys,
						"quorum_ready", sum.QuorumReady,
						"unavailable_tolerance", sum.UnavailableTolerance,
						"migration_compatible", sum.MigrationCompatible,
					)
					if !sum.QuorumReady {
						j.logger.Warn("distributed recovery quorum below threshold",
							"active_operator_keys", sum.ActiveOperatorKeys,
							"required_quorum", sum.RequiredQuorum,
						)
					}
					if !sum.MigrationCompatible {
						j.logger.Warn("schema migration compatibility check requires attention",
							"migration_compatible", sum.MigrationCompatible,
						)
					}
				}
			}
			return errors.Join(errs...)
		},
	}}
}

// RunRetentionAndReadinessCycle enforces policy via privacyapp.EnforceRetention
// (and purges expired ephemeral ciphertext envelopes when targeting global
// ephemeral messages) without ever deleting ledger entries or audit chain
// events, then runs strictly read-only schema compatibility and active operator
// signing key checks to report distributed recovery readiness.
func RunRetentionAndReadinessCycle(
	ctx context.Context,
	dbPath string,
	policy privacyapp.RetentionPolicy,
	now time.Time,
) (*RetentionAndReadinessSummary, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return nil, errors.New("retention job: database path is required")
	}
	nowUTC := now.UTC()
	if nowUTC.UnixMilli() <= 0 {
		return nil, errors.New("retention job: timestamp must be positive UTC")
	}

	rep, expiredPurged, err := enforceRetentionPass(ctx, dbPath, policy, nowUTC)
	if err != nil {
		return nil, err
	}

	mig, err := recoveryapp.VerifyMigrationCompatibilityAt(ctx, dbPath, nowUTC)
	if err != nil {
		return nil, fmt.Errorf("retention job: verify migration compatibility: %w", err)
	}
	activeKeys, err := listOperatorKeysReadOnly(ctx, dbPath, true)
	if err != nil {
		return nil, fmt.Errorf("retention job: list active operator keys: %w", err)
	}

	activeCount := len(activeKeys)
	reqQuorum := recoveryapp.DefaultRequiredQuorum
	quorumReady := activeCount >= reqQuorum
	tolerance := 0
	if quorumReady {
		tolerance = activeCount - reqQuorum
	}

	return &RetentionAndReadinessSummary{
		RetentionReport:       rep,
		ExpiredMessagesPurged: expiredPurged,
		ActiveOperatorKeys:    activeCount,
		RequiredQuorum:        reqQuorum,
		QuorumReady:           quorumReady,
		UnavailableTolerance:  tolerance,
		MigrationCompatible:   mig != nil && mig.Compatible,
		MigrationReport:       mig,
		CheckedAt:             nowUTC,
	}, nil
}

// enforceRetentionPass opens the raw SQLite handle, runs the audited retention
// sweep (plus expired ephemeral message purge when targeting global ephemeral
// messages), and closes the handle before read-only recovery checks run.
func enforceRetentionPass(
	ctx context.Context,
	dbPath string,
	policy privacyapp.RetentionPolicy,
	nowUTC time.Time,
) (*privacyapp.RetentionReport, int64, error) {
	db, err := openRaw(dbPath)
	if err != nil {
		return nil, 0, fmt.Errorf("retention job: open database: %w", err)
	}
	defer func() { _ = db.Close() }()

	rep, err := privacyapp.EnforceRetention(ctx, db, policy, retentionJobOperatorLabel, false, nowUTC)
	if err != nil {
		return nil, 0, err
	}

	var expiredPurged int64
	if policy.DataClass == privacyapp.DataClassEphemeralMessages && policy.NetworkID == "" {
		n, perr := privacyapp.PurgeExpiredMessages(ctx, db, nowUTC)
		if perr != nil {
			return nil, 0, perr
		}
		expiredPurged = n
	}
	return rep, expiredPurged, nil
}
