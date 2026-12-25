package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/econapp"
)

func init() {
	extraCommands["econ-inspect"] = cmdEconInspect
	extraCommands["econ-reconcile"] = cmdEconReconcile
	extraCommands["econ-params"] = cmdEconParams
	extraUsage = append(extraUsage,
		"  econ-inspect [-network X] [-json]  read-only economic policy, circulation metrics and cohort participation summary",
		"  econ-reconcile [-network X] [-json]  verify zero-sum ledger, debt-only sponsorship bounds, promo budget and audit chain",
		"  econ-params [-network X] [-apply] [-authorized-by X] [-reason X] [-json]  inspect or update opt-in economic policy configuration (audited)")
}

// diagnosticStandingPolicy builds a structurally valid evaluation policy for
// read-only CLI inspection without asserting any unapproved production weights.
func diagnosticStandingPolicy(cfg econapp.EconPolicyConfig) econ.EconomicStandingPolicy {
	ref := cfg.ReferenceTradeMinor
	if ref < 2 {
		ref = 1000
	}
	grad := cfg.GraduatedLimitMinor
	if grad < ref/2 {
		grad = ref
	}
	maxLim := cfg.MaxMemberLimitMinor
	if maxLim < grad {
		maxLim = grad
	}
	prob := econ.Owner20261216ProbationPolicy(cfg.PolicyVersion, ref, grad)
	prob.ProbationDays = cfg.ProbationDays
	prob.MaxMemberLimitMinor = maxLim
	prob.OptionalGuaranteesEnabled = false // CLI inspection never assumes guarantees enabled.

	return econ.EconomicStandingPolicy{
		Probation: prob,
		TrustLimit: econ.TrustLimitSchedule{
			Enabled: false,
		},
		Trust: econ.TrustPolicy{
			Version:                cfg.PolicyVersion,
			MinEligibleTrades:      4,
			PriorPositive:          1,
			PriorTotal:             2,
			ReliabilityWeightBP:    5000,
			BreadthWeightBP:        2000,
			StandingWeightBP:       2000,
			SponsorshipWeightBP:    1000,
			MaxSponsorshipWeightBP: 2000,
			TargetDistinctPartners: 4,
			MaxSponsorshipUpliftBP: 5000,
			DisputePenaltyBP:       2000,
			ReversalPenaltyBP:      1000,
		},
		Sponsorship: econ.SponsorshipPolicy{
			Version: cfg.PolicyVersion,
			DegreeWeightsBP: econ.DegreeWeightsBP{
				Hop1:          2500,
				Hop2:          5000,
				Hop3Plus:      7500,
				AnonymousPool: 10000,
			},
			MinDistinctRecipients:        2,
			MaxSingleRecipientShareBP:    6000,
			RepeatPairDecayNum:           1,
			RepeatPairDecayDen:           2,
			MaxPairSponsorshipsPerWindow: 2,
			MaxCycleLength:               4,
			MinSponsorSettledTrades:      1,
			MinSponsorAccountDays:        0,
			AllowProbationarySponsor:     !cfg.ProbationEnabled,
			AllowProbationaryRecipient:   true,
			ListingParticipationWeightBP: 2000,
			PointsPerTrustBP:             1,
			MaxTrustUpliftBP:             1000,
		},
		Participation: econ.ParticipationPolicy{
			Activity: econ.ActivityPolicy{
				Version:              cfg.PolicyVersion,
				ListingWeight:        1,
				TradeWeight:          10,
				NewCounterpartyBonus: 5,
				UniqueItemBonus:      3,
				RepeatDecayNum:       1,
				RepeatDecayDen:       2,
				MaxRepeatsCounted:    2,
				MaxListingsCounted:   5,
			},
			StrictAggregateListingCap:        true,
			MinTradeValueMinor:               1,
			MinDistinctPartnersForActivation: 1,
			MinDistinctPartnersForGraduation: 2,
			DormancyWindowDays:               30,
			ReactivationCooldownDays:         60,
			TargetPartnersForFullDiversity:   4,
			TargetItemsForFullDiversity:      4,
			MinCohort:                        10,
		},
		Abuse: econ.AbusePolicy{
			Version:                   cfg.PolicyVersion,
			RollingWindowDays:         30,
			MinAccountAgeDays:         0,
			MinDistinctCounterparties: 1,
			MaxPairTradesPerWindow:    5,
			WashAmountToleranceBP:     500,
			MaxCycleLength:            5,
			MaxDustSplitTradesPerDay:  5,
			ListingSpamMinListings:    20,
			MaxInternalClusterRatioBP: 9000,
			CohortMaxAgeDays:          14,
		},
	}
}

type econInspectOutput struct {
	PolicySource     string                          `json:"policy_source"`
	NetworkID        string                          `json:"network_id"`
	NetworkSlug      string                          `json:"network_slug"`
	EvaluatedAt      time.Time                       `json:"evaluated_at"`
	Config           econapp.EconPolicyConfig        `json:"config"`
	ZeroSumOK        bool                            `json:"zero_sum_ok"`
	BalancesSumExact string                          `json:"balances_sum_exact"`
	EntriesSumExact  string                          `json:"entries_sum_exact"`
	Circulation      econ.CirculationMetrics         `json:"circulation"`
	Cohort           econ.CohortParticipationMetrics `json:"cohort"`
	AbuseSummary     econapp.AbuseWindowSummary      `json:"abuse_summary"`
}

func resolveCLINetwork(ctx context.Context, db *sql.DB, requested string) (string, error) {
	if s := strings.TrimSpace(requested); s != "" {
		return s, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT slug FROM networks ORDER BY slug LIMIT 2`)
	if err != nil {
		return "", err
	}
	defer func() { _ = rows.Close() }()
	var slugs []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return "", err
		}
		slugs = append(slugs, slug)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(slugs) {
	case 0:
		return "", errors.New("no networks exist in database")
	case 1:
		return slugs[0], nil
	default:
		return "", errors.New("multiple networks exist; pass -network <slug-or-id>")
	}
}

func cmdEconInspect(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network string
	var asJSON bool
	cfg, rest, code, done := resolveFlags("econ-inspect", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network slug or ID (optional when only one network exists)")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("econ-inspect", rest, stderr) {
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	db, err := openReadOnly(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-inspect: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	target, err := resolveCLINetwork(ctx, db, network)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-inspect: %v\n", err)
		return exitUsage
	}
	econCfg, err := econapp.GetEconPolicyConfig(ctx, db, target)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-inspect: %v\n", err)
		return exitFailure
	}
	rep, err := econapp.EvaluateNetworkEconomicsWithOptions(
		ctx, db, target, diagnosticStandingPolicy(econCfg), time.Now().UTC(),
		econapp.EvalOptions{IncludeReviewerCodes: false},
	)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-inspect: %v\n", err)
		return exitFailure
	}

	out := econInspectOutput{
		PolicySource:     "diagnostic_inspection_only",
		NetworkID:        rep.NetworkID,
		NetworkSlug:      rep.NetworkSlug,
		EvaluatedAt:      rep.EvaluatedAt,
		Config:           rep.Config,
		ZeroSumOK:        rep.ZeroSumOK,
		BalancesSumExact: rep.BalancesSumExact,
		EntriesSumExact:  rep.EntriesSumExact,
		Circulation:      rep.Circulation,
		Cohort:           rep.Cohort,
		AbuseSummary:     rep.AbuseSummary,
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return exitOK
	}
	fmt.Fprintf(stdout, "network: %s (%s)\n", out.NetworkSlug, out.NetworkID)
	fmt.Fprintf(stdout, "policy_version: %s sponsorship_enabled=%t probation_enabled=%t guarantees_enabled=%t\n",
		out.Config.PolicyVersion, out.Config.SponsorshipEnabled, out.Config.ProbationEnabled, out.Config.GuaranteesEnabled)
	fmt.Fprintf(stdout, "reference_trade_minor: %d probation_days: %d graduated_limit_minor: %d max_member_limit_minor: %d promo_budget_minor: %d\n",
		out.Config.ReferenceTradeMinor, out.Config.ProbationDays, out.Config.GraduatedLimitMinor, out.Config.MaxMemberLimitMinor, out.Config.PromoBudgetMinor)
	fmt.Fprintf(stdout, "zero_sum_ok: %t (balances=%s entries=%s)\n", out.ZeroSumOK, out.BalancesSumExact, out.EntriesSumExact)
	fmt.Fprintf(stdout, "circulation: suppressed=%t status=%s utilization_bp=%d velocity_defined=%t velocity_bp=%d hhi=%d\n",
		out.Circulation.Suppressed, out.Circulation.UtilizationStatus, out.Circulation.AggregateUtilizationBP,
		out.Circulation.VelocityDefined, out.Circulation.VelocityBP, out.Circulation.ConcentrationHHI)
	fmt.Fprintf(stdout, "cohort: suppressed=%t eligible_members=%d activated_rate_bp=%d two_way_rate_bp=%d\n",
		out.Cohort.Suppressed, out.Cohort.EligibleMembers, out.Cohort.ActivatedRateBP, out.Cohort.TwoWayRateBP)
	fmt.Fprintf(stdout, "abuse_summary: qualified=%d deferred=%d denied=%d\n",
		out.AbuseSummary.QualifiedTrades, out.AbuseSummary.DeferredTrades, out.AbuseSummary.DeniedTrades)
	return exitOK
}

func cmdEconReconcile(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network string
	var asJSON bool
	cfg, rest, code, done := resolveFlags("econ-reconcile", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network slug or ID (optional when only one network exists)")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("econ-reconcile", rest, stderr) {
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	db, err := openReadOnly(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-reconcile: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	target, err := resolveCLINetwork(ctx, db, network)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-reconcile: %v\n", err)
		return exitUsage
	}
	rep, err := econapp.ReconcileNetworkEconomics(ctx, db, target, time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-reconcile: %v\n", err)
		return exitFailure
	}
	// Attach ABU-001 summary when evaluation succeeds.
	if econRep, err := econapp.EvaluateNetworkEconomicsWithOptions(
		ctx, db, target, diagnosticStandingPolicy(rep.Config), rep.CheckedAt,
		econapp.EvalOptions{IncludeReviewerCodes: false},
	); err == nil {
		s := econRep.AbuseSummary
		rep.AbuseSummary = &s
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		status := "ok"
		if !rep.OK {
			status = "FAILED"
		}
		fmt.Fprintf(stdout, "reconcile %s (%s): %s\n", rep.NetworkSlug, rep.NetworkID, status)
		fmt.Fprintf(stdout, "zero_sum_ok: %t (balances=%s entries=%s)\n", rep.ZeroSumOK, rep.BalancesSumExact, rep.EntriesSumExact)
		fmt.Fprintf(stdout, "sponsorships: count=%d total_minor=%d tainted=%d cycle_legs=%d\n",
			rep.SponsorshipCount, rep.SponsorshipTotalMinor, rep.SponsorshipTainted, rep.SponsorshipCycleLegs)
		fmt.Fprintf(stdout, "promo_grants: count=%d spent_minor=%d budget_minor=%d remaining_minor=%d\n",
			rep.PromoGrantCount, rep.PromoGrantSpentMinor, rep.PromoBudgetMinor, rep.PromoBudgetRemainMinor)
		fmt.Fprintf(stdout, "witnessed_econ_debits: %d audit_events: %d\n", rep.WitnessedEconDebits, rep.AuditEvents)
		if rep.AbuseSummary != nil {
			fmt.Fprintf(stdout, "abuse_summary: qualified=%d deferred=%d denied=%d\n",
				rep.AbuseSummary.QualifiedTrades, rep.AbuseSummary.DeferredTrades, rep.AbuseSummary.DeniedTrades)
		}
		for _, f := range rep.Findings {
			fmt.Fprintf(stdout, "  - %s\n", f)
		}
	}
	if !rep.OK {
		return exitLedgerFailed
	}
	return exitOK
}

func cmdEconParams(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var (
		network                 string
		apply                   bool
		authorizedBy            string
		reason                  string
		sponsorshipEnabled      bool
		probationEnabled        bool
		guaranteesEnabled       bool
		allowGuaranteesOverride bool
		referenceTrade          int64
		probationDays           int
		graduatedLimit          int64
		maxLimit                int64
		promoBudget             int64
		policyVersion           string
		asJSON                  bool
	)
	visited := make(map[string]bool)
	fs := newFlagSet("econ-params", stderr)
	sf := bindSettingFlags(fs)
	fs.StringVar(&network, "network", "", "network slug or ID (optional when only one network exists)")
	fs.BoolVar(&apply, "apply", false, "persist changes (requires -authorized-by and -reason; audited)")
	fs.StringVar(&authorizedBy, "authorized-by", "", "attributable operator/governance actor authorizing the change")
	fs.StringVar(&reason, "reason", "", "documented reason for the configuration change")
	fs.BoolVar(&sponsorshipEnabled, "sponsorship-enabled", false, "enable opt-in debt-only Sponsorship Credit")
	fs.BoolVar(&probationEnabled, "probation-enabled", false, "enable opt-in probationary credit limits")
	fs.BoolVar(&guaranteesEnabled, "guarantees-enabled", false, "enable optional peer guarantees (blocked without -allow-guarantees-override)")
	fs.BoolVar(&allowGuaranteesOverride, "allow-guarantees-override", false, "explicit governance override required to enable guarantees")
	fs.Int64Var(&referenceTrade, "reference-trade", 0, "reference trade minor units (approved initial allowance is 0.5x)")
	fs.IntVar(&probationDays, "probation-days", econapp.DefaultProbationDays, "probation duration in days (approved default 30)")
	fs.Int64Var(&graduatedLimit, "graduated-limit", 0, "graduated member credit limit in minor units")
	fs.Int64Var(&maxLimit, "max-limit", 0, "hard maximum member credit limit in minor units")
	fs.Int64Var(&promoBudget, "promo-budget", 0, "total promotional grant budget in minor units")
	fs.StringVar(&policyVersion, "policy-version", econapp.DefaultPolicyVersion, "policy version label")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	fs.Visit(func(f *flag.Flag) { visited[f.Name] = true })
	if !noExtraArgs("econ-params", fs.Args(), stderr) {
		return exitUsage
	}
	cfg, _, err := sf.Resolve(os.LookupEnv, false)
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return exitUsage
	}

	if apply {
		if strings.TrimSpace(authorizedBy) == "" || strings.TrimSpace(reason) == "" {
			fmt.Fprintln(stderr, "circula: econ-params: -apply requires non-empty -authorized-by and -reason")
			return exitUsage
		}
		if visited["guarantees-enabled"] && guaranteesEnabled && !allowGuaranteesOverride {
			fmt.Fprintln(stderr, "circula: econ-params: enabling guarantees requires explicit -allow-guarantees-override")
			return exitUsage
		}
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	var db *sql.DB
	if apply {
		db, err = openRaw(cfg.Database)
	} else {
		db, err = openReadOnly(cfg.Database)
	}
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-params: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	target, err := resolveCLINetwork(ctx, db, network)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-params: %v\n", err)
		return exitUsage
	}
	current, err := econapp.GetEconPolicyConfig(ctx, db, target)
	if err != nil {
		fmt.Fprintf(stderr, "circula: econ-params: %v\n", err)
		return exitFailure
	}

	result := current
	if apply {
		next := current
		if visited["sponsorship-enabled"] {
			next.SponsorshipEnabled = sponsorshipEnabled
		}
		if visited["probation-enabled"] {
			next.ProbationEnabled = probationEnabled
		}
		if visited["guarantees-enabled"] {
			next.GuaranteesEnabled = guaranteesEnabled
		}
		if visited["reference-trade"] {
			next.ReferenceTradeMinor = referenceTrade
		}
		if visited["probation-days"] {
			next.ProbationDays = probationDays
		}
		if visited["graduated-limit"] {
			next.GraduatedLimitMinor = graduatedLimit
		}
		if visited["max-limit"] {
			next.MaxMemberLimitMinor = maxLimit
		}
		if visited["promo-budget"] {
			next.PromoBudgetMinor = promoBudget
		}
		if visited["policy-version"] {
			next.PolicyVersion = policyVersion
		}
		result, err = econapp.SetEconPolicyConfig(ctx, db, econapp.SetEconPolicyConfigInput{
			NetworkIDOrSlug:         target,
			Config:                  next,
			AuthorizedBy:            authorizedBy,
			Reason:                  reason,
			AllowGuaranteesOverride: allowGuaranteesOverride,
		}, time.Now().UTC())
		if err != nil {
			fmt.Fprintf(stderr, "circula: econ-params: %v\n", err)
			return exitFailure
		}
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
		return exitOK
	}
	mode := "inspect"
	if apply {
		mode = "updated"
	}
	fmt.Fprintf(stdout, "econ-params (%s) network=%s version=%s\n", mode, result.NetworkID, result.PolicyVersion)
	fmt.Fprintf(stdout, "sponsorship_enabled=%t probation_enabled=%t guarantees_enabled=%t\n",
		result.SponsorshipEnabled, result.ProbationEnabled, result.GuaranteesEnabled)
	fmt.Fprintf(stdout, "reference_trade_minor=%d probation_days=%d graduated_limit_minor=%d max_member_limit_minor=%d promo_budget_minor=%d\n",
		result.ReferenceTradeMinor, result.ProbationDays, result.GraduatedLimitMinor, result.MaxMemberLimitMinor, result.PromoBudgetMinor)
	if result.AuthorizedBy != "" {
		fmt.Fprintf(stdout, "authorized_by=%s updated_at=%d\n", result.AuthorizedBy, result.UpdatedAt)
	}
	return exitOK
}
