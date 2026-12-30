package web

import (
	"errors"
	"fmt"
	"html/template"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/econ"
	"github.com/djshellshoxxx/circula/internal/econapp"
	"github.com/djshellshoxxx/circula/internal/service"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/economics", s.netH(s.econOverviewPage))
		s.mux.HandleFunc("GET /n/{slug}/sponsorship", s.netH(s.sponsorshipPage))
		s.mux.HandleFunc("POST /n/{slug}/sponsorship", s.netH(s.sponsorshipPost))
		s.mux.HandleFunc("GET /n/{slug}/admin/economics", s.adminH(s.adminEconPage))
		s.mux.HandleFunc("POST /n/{slug}/admin/economics/policy", s.adminH(s.adminEconPolicyPost))
		s.mux.HandleFunc("POST /n/{slug}/admin/economics/promo-grant", s.adminH(s.adminEconPromoGrantPost))
	})
}

const anonymousPoolOptionValue = "anonymous_pool"

type econPolicySummaryVM struct {
	PolicyVersion      string
	SponsorshipEnabled bool
	ProbationEnabled   bool
	GuaranteesEnabled  bool
	ReferenceTrade     string
	InitialAllowance   string
	ProbationDays      int
	GraduatedLimit     string
	MaxMemberLimit     string
	PromoBudget        string
	AuthorizedBy       string
	UpdatedAt          template.HTML
}

type econStandingVM struct {
	Status                   string
	Balance                  balanceVM
	EffectiveLimit           string
	ReservedOutgoing         string
	AvailableCapacity        string
	Probationary             bool
	ProbationStatus          string
	LimitReason              string
	VerifiedTrades           int64
	VerifiedDistinctPartners int64
	AbuseFlaggedTrades       int
	CoarseReasons            []string
	TrustSufficient          bool
	TrustTier                string
	TrustScore               string
	TrustEligibleTrades      int64
	Reliability              string
	Breadth                  string
	StandingComponent        string
	SponsorshipComponent     string
	SponsorshipUplift        string
	PrivacyModeParity        string
}

type econCirculationVM struct {
	Suppressed            bool
	TotalPositive         string
	TotalNegative         string
	SystemBalance         string
	TotalCreditCapacity   string
	TotalDebtUtilized     string
	UtilizationRate       string
	UtilizationStatus     string
	VelocityDefined       bool
	VelocityRate          string
	ParticipationRate     string
	TwoWayBalance         string
	ConcentrationHHI      int64
	NearLimitCount        int64
	AtLimitCount          int64
	CohortSuppressed      bool
	CohortEligibleMembers int64
	CohortActivatedRate   string
	CohortTwoWayRate      string
	CohortGraduatedRate   string
	CohortMeanDiversity   string
}

type econOverviewData struct {
	BridgeAttached   bool
	IsAdmin          bool
	IsActive         bool
	EvaluatedAt      template.HTML
	ZeroSumOK        bool
	BalancesSumExact string
	EntriesSumExact  string
	HasStanding      bool
	Standing         econStandingVM
	Circulation      econCirculationVM
	Abuse            econapp.AbuseWindowSummary
	Policy           econPolicySummaryVM
}

type indebtedPeerRow struct {
	MemberID     string
	DisplayName  string
	DebtCeiling  string
	DebtMinor    int64
	Probationary bool
}

type sponsorshipPageData struct {
	BridgeAttached     bool
	IsAdmin            bool
	IsActive           bool
	SponsorshipEnabled bool
	ProbationEnabled   bool
	Card               *balanceCard
	FallbackBalance    *balanceVM
	IndebtedPeers      []indebtedPeerRow
	RecipientOptions   []option
	HasIndebtedPeers   bool
	MaxPoolDebt        string
}

type adminEconReconcileVM struct {
	CheckedAt           template.HTML
	OK                  bool
	ZeroSumOK           bool
	BalancesSumExact    string
	EntriesSumExact     string
	AccountCount        int
	PostedTxCount       int
	SponsorshipCount    int
	SponsorshipTotal    string
	SponsorshipTainted  int
	SponsorshipCycles   int
	PromoGrantCount     int
	PromoGrantSpent     string
	PromoBudget         string
	PromoBudgetRemain   string
	WitnessedEconDebits int
	AuditEvents         int
	AbuseSummary        *econapp.AbuseWindowSummary
	Findings            []string
}

type adminEconPageData struct {
	BridgeAttached        bool
	Policy                econPolicySummaryVM
	Reconcile             *adminEconReconcileVM
	Members               []option
	HasMembers            bool
	PromoBudgetConfigured bool
}

func formatBP(bp int64) string {
	neg := bp < 0
	if neg {
		bp = -bp
	}
	whole := bp / 100
	frac := bp % 100
	if neg {
		return fmt.Sprintf("−%d.%02d%%", whole, frac)
	}
	return fmt.Sprintf("%d.%02d%%", whole, frac)
}

func fmtEconAmount(v int64, dec int, currency string) string {
	return minus(domain.FormatAmount(v, dec)) + " " + unitFor(currency, v, dec)
}

func safeAvailableMinor(balance, effectiveLimit, reservedOutgoing int64) int64 {
	avail := new(big.Int).Add(big.NewInt(balance), big.NewInt(effectiveLimit))
	avail.Sub(avail, big.NewInt(reservedOutgoing))
	if avail.Sign() <= 0 {
		return 0
	}
	if !avail.IsInt64() {
		return econ.MaxCreditPolicyAmount
	}
	return avail.Int64()
}

func trustTierLabel(tier string) string {
	switch tier {
	case econ.TrustTierHigh:
		return "High confidence"
	case econ.TrustTierModerate:
		return "Moderate confidence"
	case econ.TrustTierLow:
		return "Low confidence"
	default:
		return "Insufficient settled trade history"
	}
}

func limitReasonLabel(reason string) string {
	switch reason {
	case "probation":
		return "Initial probationary allowance (0.5x reference trade)"
	case "graduated":
		return "Graduated member limit"
	case "graduated-trust-adjusted":
		return "Graduated limit with bounded trust adjustment"
	case "graduated-with-guarantee":
		return "Graduated limit with peer guarantee backing"
	case "admin-override":
		return "Administrator credit-limit override"
	case "admin-override-capped":
		return "Administrator credit-limit override (capped at hard maximum)"
	case "default-flagged":
		return "Restricted to zero limit (default flag active)"
	case "suspended":
		return "Restricted to zero limit (membership suspended)"
	case "default-flagged-and-suspended":
		return "Restricted to zero limit (default flag active and membership suspended)"
	default:
		if reason == "" {
			return "Standard policy limit"
		}
		return strings.ReplaceAll(reason, "-", " ")
	}
}

func separationBucketLabel(bucket string) string {
	switch bucket {
	case "hop1":
		return "Direct trade partner (hop 1)"
	case "hop2":
		return "Second-degree trade neighbor (hop 2)"
	case "hop3_plus":
		return "Distant network member (hop 3+)"
	case "anonymous_pool":
		return "Anonymous debt pool"
	default:
		return bucket
	}
}

func buildPolicySummaryVM(c *rc, cfg econapp.EconPolicyConfig) econPolicySummaryVM {
	dec := c.Net.Policy.Decimals
	cur := c.Net.Policy.CurrencyName
	initAllow, err := cfg.InitialAllowanceMinor()
	if err != nil {
		initAllow = 0
	}
	ver := cfg.PolicyVersion
	if ver == "" {
		ver = econapp.DefaultPolicyVersion
	}
	vm := econPolicySummaryVM{
		PolicyVersion:      ver,
		SponsorshipEnabled: cfg.SponsorshipEnabled,
		ProbationEnabled:   cfg.ProbationEnabled,
		GuaranteesEnabled:  cfg.GuaranteesEnabled,
		ReferenceTrade:     fmtEconAmount(cfg.ReferenceTradeMinor, dec, cur),
		InitialAllowance:   fmtEconAmount(initAllow, dec, cur),
		ProbationDays:      cfg.ProbationDays,
		GraduatedLimit:     fmtEconAmount(cfg.GraduatedLimitMinor, dec, cur),
		MaxMemberLimit:     fmtEconAmount(cfg.MaxMemberLimitMinor, dec, cur),
		PromoBudget:        fmtEconAmount(cfg.PromoBudgetMinor, dec, cur),
		AuthorizedBy:       cfg.AuthorizedBy,
	}
	if cfg.UpdatedAt > 0 {
		vm.UpdatedAt = c.when(time.UnixMilli(cfg.UpdatedAt).UTC())
	}
	return vm
}

func (s *server) econOverviewPage(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.opts.Econ == nil {
		s.render(w, r, c, "ag_econ_overview", http.StatusOK, &page{
			Title: "Network Economics",
			D: &econOverviewData{
				BridgeAttached: false,
				IsAdmin:        c.isAdmin(),
				IsActive:       c.isActive(),
			},
		})
		return
	}

	now := s.opts.Clock.Now().UTC()
	rep, err := s.opts.Econ.Evaluate(r.Context(), c.netID(), now)
	if err != nil {
		s.log.Error("econ overview evaluate failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}

	dec := c.Net.Policy.Decimals
	cur := c.Net.Policy.CurrencyName

	data := &econOverviewData{
		BridgeAttached:   true,
		IsAdmin:          c.isAdmin(),
		IsActive:         c.isActive(),
		EvaluatedAt:      c.when(rep.EvaluatedAt),
		ZeroSumOK:        rep.ZeroSumOK,
		BalancesSumExact: rep.BalancesSumExact,
		EntriesSumExact:  rep.EntriesSumExact,
		Abuse:            rep.AbuseSummary,
		Policy:           buildPolicySummaryVM(c, rep.Config),
		Circulation: econCirculationVM{
			Suppressed:            rep.Circulation.Suppressed,
			TotalPositive:         fmtEconAmount(rep.Circulation.TotalPositiveMinor, dec, cur),
			TotalNegative:         fmtEconAmount(rep.Circulation.TotalNegativeMinor, dec, cur),
			SystemBalance:         fmtEconAmount(rep.Circulation.SystemBalanceMinor, dec, cur),
			TotalCreditCapacity:   fmtEconAmount(rep.Circulation.TotalCreditCapacityMinor, dec, cur),
			TotalDebtUtilized:     fmtEconAmount(rep.Circulation.TotalDebtUtilizedMinor, dec, cur),
			UtilizationRate:       formatBP(rep.Circulation.AggregateUtilizationBP),
			UtilizationStatus:     rep.Circulation.UtilizationStatus,
			VelocityDefined:       rep.Circulation.VelocityDefined,
			VelocityRate:          formatBP(rep.Circulation.VelocityBP),
			ParticipationRate:     formatBP(rep.Circulation.ParticipationRateBP),
			TwoWayBalance:         formatBP(rep.Circulation.TwoWayBalanceBP),
			ConcentrationHHI:      rep.Circulation.ConcentrationHHI,
			NearLimitCount:        rep.Circulation.NearLimitCount,
			AtLimitCount:          rep.Circulation.AtLimitCount,
			CohortSuppressed:      rep.Cohort.Suppressed,
			CohortEligibleMembers: rep.Cohort.EligibleMembers,
			CohortActivatedRate:   formatBP(rep.Cohort.ActivatedRateBP),
			CohortTwoWayRate:      formatBP(rep.Cohort.TwoWayRateBP),
			CohortGraduatedRate:   formatBP(rep.Cohort.GraduatedRateBP),
			CohortMeanDiversity:   formatBP(rep.Cohort.MeanDiversityBP),
		},
	}

	for _, st := range rep.MemberStandings {
		if st.MemberID != c.Me.ID {
			continue
		}
		avail := safeAvailableMinor(st.BalanceMinor, st.EffectiveLimitMinor, st.ReservedOutgoingMinor)
		var probStatus string
		switch {
		case !rep.Config.ProbationEnabled:
			if st.Probationary {
				probStatus = fmt.Sprintf("Probation policy disabled (default-off); within %d-day diagnostic onboarding window", rep.Config.ProbationDays)
			} else {
				probStatus = fmt.Sprintf("Probation policy disabled (default-off); past %d-day diagnostic onboarding window", rep.Config.ProbationDays)
			}
		case st.Probationary:
			probStatus = fmt.Sprintf("Probationary (%d-day probation period active; 0.5x reference trade initial allowance applies)", rep.Config.ProbationDays)
		default:
			probStatus = "Graduated (probation requirements satisfied)"
		}

		data.HasStanding = true
		data.Standing = econStandingVM{
			Status:                   memberStatusLabel(domain.MemberStatus(st.Status)),
			Balance:                  makeBalance(st.BalanceMinor, dec, cur),
			EffectiveLimit:           fmtEconAmount(st.EffectiveLimitMinor, dec, cur),
			ReservedOutgoing:         fmtEconAmount(st.ReservedOutgoingMinor, dec, cur),
			AvailableCapacity:        fmtEconAmount(avail, dec, cur),
			Probationary:             st.Probationary,
			ProbationStatus:          probStatus,
			LimitReason:              limitReasonLabel(st.Limit.Reason),
			VerifiedTrades:           st.VerifiedTrades,
			VerifiedDistinctPartners: st.VerifiedDistinctPartners,
			AbuseFlaggedTrades:       st.AbuseFlaggedTrades,
			CoarseReasons:            append([]string(nil), st.CoarseReasons...),
			TrustSufficient:          st.Trust.SufficientEvidence,
			TrustTier:                trustTierLabel(st.Trust.ConfidenceTier),
			TrustScore:               formatBP(st.Trust.ScoreBP),
			TrustEligibleTrades:      st.Trust.EligibleTrades,
			Reliability:              formatBP(st.Trust.ReliabilityBP),
			Breadth:                  formatBP(st.Trust.BreadthBP),
			StandingComponent:        formatBP(st.Trust.StandingBP),
			SponsorshipComponent:     formatBP(st.Trust.SponsorshipBP),
			SponsorshipUplift:        formatBP(st.SponsorshipTrustUpliftBP),
			PrivacyModeParity:        "Privacy mode never reduces your trust score or credit limit.",
		}
		break
	}

	s.render(w, r, c, "ag_econ_overview", http.StatusOK, &page{
		Title: "Network Economics",
		D:     data,
	})
}

func (s *server) buildSponsorshipData(r *http.Request, c *rc) (*sponsorshipPageData, *econapp.NetworkEconomicReport, error) {
	d := &sponsorshipPageData{
		BridgeAttached: s.opts.Econ != nil,
		IsAdmin:        c.isAdmin(),
		IsActive:       c.isActive(),
	}
	if s.opts.Econ == nil {
		return d, nil, nil
	}

	now := s.opts.Clock.Now().UTC()
	rep, err := s.opts.Econ.Evaluate(r.Context(), c.netID(), now)
	if err != nil {
		return nil, nil, err
	}
	d.SponsorshipEnabled = rep.Config.SponsorshipEnabled
	d.ProbationEnabled = rep.Config.ProbationEnabled

	dec := c.Net.Policy.Decimals
	cur := c.Net.Policy.CurrencyName

	if bal, balErr := s.svc.GetBalance(r.Context(), c.actor, c.netID()); balErr == nil {
		d.Card = makeCard(bal, cur)
	}

	// Build indebted peer list only for active members (respecting directory visibility).
	var maxDebt int64
	if c.isActive() {
		activeByID := make(map[string]string)
		nameCounts := make(map[string]int)
		if dir, dirErr := c.activeMembers(); dirErr == nil {
			for _, e := range dir {
				if e.MemberID != c.Me.ID {
					activeByID[e.MemberID] = e.DisplayName
					nameCounts[e.DisplayName]++
				}
			}
		}
		resolver := c.memberNames()
		for _, st := range rep.MemberStandings {
			if st.MemberID == c.Me.ID {
				if d.Card == nil {
					fb := makeBalance(st.BalanceMinor, dec, cur)
					d.FallbackBalance = &fb
				}
				continue
			}
			if st.Status != "active" || st.BalanceMinor >= 0 {
				continue
			}
			debt, ok := domain.AddChecked(0, -st.BalanceMinor)
			if !ok || debt <= 0 {
				continue
			}
			name, ok := activeByID[st.MemberID]
			if !ok {
				name = resolver.of(st.MemberID)
			}
			if nameCounts[name] > 1 {
				name = fmt.Sprintf("%s (%s)", name, memberRef(st.MemberID))
			}
			if debt > maxDebt {
				maxDebt = debt
			}
			d.IndebtedPeers = append(d.IndebtedPeers, indebtedPeerRow{
				MemberID:     st.MemberID,
				DisplayName:  name,
				DebtCeiling:  fmtEconAmount(debt, dec, cur),
				DebtMinor:    debt,
				Probationary: st.Probationary,
			})
		}
		sort.Slice(d.IndebtedPeers, func(i, j int) bool {
			if d.IndebtedPeers[i].DisplayName != d.IndebtedPeers[j].DisplayName {
				return d.IndebtedPeers[i].DisplayName < d.IndebtedPeers[j].DisplayName
			}
			return d.IndebtedPeers[i].MemberID < d.IndebtedPeers[j].MemberID
		})
	} else {
		for _, st := range rep.MemberStandings {
			if st.MemberID == c.Me.ID && d.Card == nil {
				fb := makeBalance(st.BalanceMinor, dec, cur)
				d.FallbackBalance = &fb
				break
			}
		}
	}

	d.HasIndebtedPeers = len(d.IndebtedPeers) > 0
	if maxDebt > 0 {
		d.MaxPoolDebt = fmtEconAmount(maxDebt, dec, cur)
	}

	opts := []option{
		{Value: "", Label: "Choose a recipient or anonymous debt pool"},
	}
	if d.HasIndebtedPeers {
		opts = append(opts, option{
			Value: anonymousPoolOptionValue,
			Label: fmt.Sprintf("Anonymous debt pool (privacy-preserving; max single debt %s)", d.MaxPoolDebt),
		})
	} else {
		opts = append(opts, option{
			Value: anonymousPoolOptionValue,
			Label: "Anonymous debt pool (privacy-preserving)",
		})
	}
	for _, peer := range d.IndebtedPeers {
		opts = append(opts, option{
			Value: peer.MemberID,
			Label: fmt.Sprintf("%s — debt ceiling %s", peer.DisplayName, peer.DebtCeiling),
		})
	}
	d.RecipientOptions = opts
	return d, rep, nil
}

func (s *server) sponsorshipPage(w http.ResponseWriter, r *http.Request, c *rc) {
	d, _, err := s.buildSponsorshipData(r, c)
	if err != nil {
		s.log.Error("sponsorship page load failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}
	s.render(w, r, c, "ag_sponsorship", http.StatusOK, &page{
		Title: "Sponsorship Credit",
		D:     d,
	})
}

func selectAnonymousPoolRecipient(standings []econapp.MemberStandingSummary, sponsorID string, amount int64) (string, bool) {
	var bestCoveringID string
	var bestCoveringDebt int64
	var bestAnyID string
	var bestAnyDebt int64

	for _, st := range standings {
		if st.MemberID == sponsorID || st.Status != "active" || st.BalanceMinor >= 0 {
			continue
		}
		debt, ok := domain.AddChecked(0, -st.BalanceMinor)
		if !ok || debt <= 0 {
			continue
		}
		if debt > bestAnyDebt || (debt == bestAnyDebt && (bestAnyID == "" || st.MemberID < bestAnyID)) {
			bestAnyDebt = debt
			bestAnyID = st.MemberID
		}
		if debt >= amount {
			if debt > bestCoveringDebt || (debt == bestCoveringDebt && (bestCoveringID == "" || st.MemberID < bestCoveringID)) {
				bestCoveringDebt = debt
				bestCoveringID = st.MemberID
			}
		}
	}
	if bestCoveringID != "" {
		return bestCoveringID, true
	}
	if bestAnyID != "" {
		return bestAnyID, true
	}
	return "", false
}

func (s *server) renderSponsorshipError(w http.ResponseWriter, r *http.Request, c *rc, status int, v map[string]string, summary string, fe []fieldErr) {
	d, _, err := s.buildSponsorshipData(r, c)
	if err != nil {
		s.log.Error("sponsorship error re-render failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}
	s.render(w, r, c, "ag_sponsorship", status, &page{
		Title:   "Sponsorship Credit",
		D:       d,
		V:       v,
		Summary: summary,
		Errors:  fe,
	})
}

func (s *server) sponsorshipPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if !c.isActive() {
		s.fail(w, r, domain.Forbidden("only active members can donate Sponsorship Credit"))
		return
	}
	if s.svc.IsFrozen(c.netID()) {
		s.renderError(w, r, errFrozen)
		return
	}
	if s.opts.Econ == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}

	v := formValues(r)
	dec := c.Net.Policy.Decimals
	cur := c.Net.Policy.CurrencyName

	var fe []fieldErr
	rawRecip := strings.TrimSpace(v["recipient_member_id"])
	anonymousPool := rawRecip == anonymousPoolOptionValue || v["anonymous_pool"] == "1"

	if rawRecip == "" && !anonymousPool {
		fe = append(fe, fieldErr{Field: "recipient_member_id", Text: "Choose an indebted member or the anonymous debt pool."})
	} else if !anonymousPool {
		if rawRecip == c.Me.ID {
			fe = append(fe, fieldErr{Field: "recipient_member_id", Text: "You cannot sponsor your own account."})
		} else if _, ok := c.activeOther(rawRecip); !ok {
			fe = append(fe, fieldErr{Field: "recipient_member_id", Text: "Choose an active member in this network."})
		}
	}

	amount, amtErr := domain.ParseAmount(v["amount"], dec)
	if amtErr != nil || amount <= 0 {
		fe = append(fe, fieldErr{
			Field: "amount",
			Text:  fmt.Sprintf("Enter a positive amount with up to %d decimal place(s), for example %s.", dec, domain.FormatAmount(1250, dec)),
		})
	}

	reason := strings.TrimSpace(v["reason"])
	if len(reason) > 300 {
		fe = append(fe, fieldErr{Field: "reason", Text: "Keep the note to 300 characters or fewer."})
	}

	if len(fe) > 0 {
		s.renderSponsorshipError(w, r, c, http.StatusBadRequest, v, "Fix the highlighted fields and submit again.", fe)
		return
	}

	now := s.opts.Clock.Now().UTC()
	targetMemberID := rawRecip
	if anonymousPool && (targetMemberID == "" || targetMemberID == anonymousPoolOptionValue) {
		rep, evalErr := s.opts.Econ.Evaluate(r.Context(), c.netID(), now)
		if evalErr != nil {
			s.log.Error("sponsorship anonymous pool evaluate failed", "request_id", reqID(r), "err", evalErr)
			s.fail(w, r, evalErr)
			return
		}
		if !rep.Config.SponsorshipEnabled {
			s.renderSponsorshipError(w, r, c, http.StatusConflict, v,
				"Sponsorship Credit is currently disabled by this network's economic policy (default-off). An administrator must enable it before donations can be posted.",
				nil)
			return
		}
		picked, ok := selectAnonymousPoolRecipient(rep.MemberStandings, c.Me.ID, amount)
		if !ok {
			s.renderSponsorshipError(w, r, c, http.StatusConflict, v,
				"No active network members currently carry debt eligible for the anonymous debt pool.",
				[]fieldErr{{Field: "recipient_member_id", Text: "No active peer currently has a negative balance."}})
			return
		}
		targetMemberID = picked
	}

	res, err := s.opts.Econ.PostSponsorship(r.Context(), econapp.SponsorshipDonationInput{
		NetworkIDOrSlug:   c.netID(),
		SponsorMemberID:   c.Me.ID,
		RecipientMemberID: targetMemberID,
		AmountMinor:       amount,
		AnonymousPool:     anonymousPool,
		Reason:            reason,
		IdempotencyKey:    idemKey(r),
	}, now)
	if err != nil {
		status, summary, mapped := mapSponsorshipError(err)
		if status != 0 {
			s.renderSponsorshipError(w, r, c, status, v, summary, mapped)
			return
		}
		s.log.Error("sponsorship post failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}

	taintText := "cycle-tainted: no"
	if res.Tainted {
		if res.TaintReason != "" {
			taintText = fmt.Sprintf("cycle-tainted: yes (%s)", strings.ReplaceAll(res.TaintReason, "_", " "))
		} else {
			taintText = "cycle-tainted: yes"
		}
	}
	replaySuffix := ""
	if res.Replayed {
		replaySuffix = " (idempotent replay)"
	}

	var flash string
	if res.AnonymousPool {
		flash = fmt.Sprintf(
			"Sponsorship Credit posted to the anonymous debt pool: reduced debt by %s (degree bucket: %s, %s, points awarded: %d)%s.",
			fmtEconAmount(res.AmountMinor, dec, cur),
			separationBucketLabel(res.SeparationBucket),
			taintText,
			res.PointsAwarded,
			replaySuffix,
		)
	} else {
		recipName := c.memberNames().of(res.RecipientMemberID)
		remDebt, _ := domain.AddChecked(0, -res.RecipientBalanceAfter)
		flash = fmt.Sprintf(
			"Sponsorship Credit posted for %s: reduced debt by %s, remaining recipient debt %s (degree bucket: %s, %s, points awarded: %d)%s.",
			recipName,
			fmtEconAmount(res.AmountMinor, dec, cur),
			fmtEconAmount(remDebt, dec, cur),
			separationBucketLabel(res.SeparationBucket),
			taintText,
			res.PointsAwarded,
			replaySuffix,
		)
	}
	s.setFlash(w, r, flash)
	http.Redirect(w, r, c.base()+"/sponsorship", http.StatusSeeOther)
}

func mapSponsorshipError(err error) (int, string, []fieldErr) {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, econapp.ErrDisabled):
		if strings.Contains(msg, "sponsorship_enabled") {
			return http.StatusConflict,
				"Sponsorship Credit is currently disabled by this network's economic policy (default-off). An administrator must enable it before donations can be posted.",
				nil
		}
		return http.StatusConflict,
			"Sponsorship Credit cannot be posted while the network or member account is not active.",
			nil
	case errors.Is(err, econapp.ErrDebtOnlyViolation):
		switch {
		case strings.Contains(msg, "self-sponsorship"):
			return http.StatusBadRequest,
				"You cannot sponsor your own account.",
				[]fieldErr{{Field: "recipient_member_id", Text: "Choose another active member or the anonymous debt pool."}}
		case strings.Contains(msg, "has no debt"):
			return http.StatusConflict,
				"Sponsorship Credit is strictly debt-only and cannot be posted to a member who carries no debt.",
				[]fieldErr{{Field: "recipient_member_id", Text: "The selected member currently has no debt to reduce."}}
		case strings.Contains(msg, "exceeds recipient debt"):
			return http.StatusConflict,
				"That donation exceeds the recipient's current debt ceiling. Sponsorship Credit can only reduce debt toward zero and never creates a positive balance.",
				[]fieldErr{{Field: "amount", Text: "Enter an amount less than or equal to the recipient's current debt."}}
		default:
			return http.StatusBadRequest,
				"Sponsorship Credit must be a positive amount within the recipient's current debt.",
				[]fieldErr{{Field: "amount", Text: "Enter a positive amount within the recipient's debt ceiling."}}
		}
	case errors.Is(err, econapp.ErrInsufficientCapacity):
		return http.StatusConflict,
			"You do not have enough available credit capacity for this sponsorship after existing pending proposals and credit limits.",
			[]fieldErr{{Field: "amount", Text: "Enter a smaller amount within your available credit capacity."}}
	case errors.Is(err, econapp.ErrIdempotencyConflict):
		return http.StatusConflict,
			"This form submission key was already used with different details. Reload the page and try again.",
			nil
	case errors.Is(err, econapp.ErrNotFound):
		return http.StatusBadRequest,
			"The selected member could not be found in this network.",
			[]fieldErr{{Field: "recipient_member_id", Text: "Choose an active member in this network."}}
	case errors.Is(err, econapp.ErrInvalidConfig):
		return http.StatusBadRequest,
			"This sponsorship request could not be accepted under the current network economic policy.",
			nil
	default:
		return 0, "", nil
	}
}

func (c *rc) adminAllActiveMemberOptions() []option {
	var members []*domain.Member
	after := ""
	for {
		pg, err := c.s.svc.AdminMemberPage(c.ctx, c.actor, c.netID(), []domain.MemberStatus{domain.MemberActive},
			service.MemberPageQuery{AfterID: after, Limit: 500})
		if err != nil {
			break
		}
		members = append(members, pg.Members...)
		if !pg.HasNext || len(pg.Members) == 0 {
			break
		}
		after = pg.Members[len(pg.Members)-1].ID
	}
	counts := make(map[string]int, len(members))
	for _, m := range members {
		counts[m.DisplayName]++
	}
	sort.Slice(members, func(i, j int) bool {
		if members[i].DisplayName != members[j].DisplayName {
			return members[i].DisplayName < members[j].DisplayName
		}
		return members[i].ID < members[j].ID
	})
	opts := make([]option, 0, len(members)+1)
	opts = append(opts, option{Value: "", Label: "Choose an active member"})
	for _, m := range members {
		lbl := m.DisplayName
		if counts[lbl] > 1 {
			lbl = fmt.Sprintf("%s (%s)", lbl, memberRef(m.ID))
		}
		opts = append(opts, option{Value: m.ID, Label: lbl})
	}
	return opts
}

func adminEconFormDefaults(cfg econapp.EconPolicyConfig, rec *econapp.ReconciliationReport, dec int) map[string]string {
	ver := cfg.PolicyVersion
	if ver == "" {
		ver = econapp.DefaultPolicyVersion
	}
	budgetCeiling := cfg.PromoBudgetMinor
	if rec != nil && rec.PromoBudgetRemainMinor > 0 {
		budgetCeiling = rec.PromoBudgetRemainMinor
	}
	v := map[string]string{
		"reference_trade":  domain.FormatAmount(cfg.ReferenceTradeMinor, dec),
		"probation_days":   strconv.Itoa(cfg.ProbationDays),
		"graduated_limit":  domain.FormatAmount(cfg.GraduatedLimitMinor, dec),
		"max_member_limit": domain.FormatAmount(cfg.MaxMemberLimitMinor, dec),
		"promo_budget":     domain.FormatAmount(cfg.PromoBudgetMinor, dec),
		"policy_version":   ver,
		"budget_ceiling":   domain.FormatAmount(budgetCeiling, dec),
	}
	if cfg.SponsorshipEnabled {
		v["sponsorship_enabled"] = "1"
	}
	if cfg.ProbationEnabled {
		v["probation_enabled"] = "1"
	}
	if cfg.GuaranteesEnabled {
		v["guarantees_enabled"] = "1"
	}
	return v
}

func (s *server) loadAdminEconData(r *http.Request, c *rc) (*adminEconPageData, econapp.EconPolicyConfig, *econapp.ReconciliationReport, error) {
	if s.opts.Econ == nil {
		return &adminEconPageData{BridgeAttached: false}, econapp.EconPolicyConfig{}, nil, nil
	}
	now := s.opts.Clock.Now().UTC()
	cfg, err := s.opts.Econ.GetConfig(r.Context(), c.netID())
	if err != nil {
		return nil, econapp.EconPolicyConfig{}, nil, err
	}
	rec, err := s.opts.Econ.Reconcile(r.Context(), c.netID(), now)
	if err != nil {
		return nil, econapp.EconPolicyConfig{}, nil, err
	}

	dec := c.Net.Policy.Decimals
	cur := c.Net.Policy.CurrencyName
	members := c.adminAllActiveMemberOptions()

	data := &adminEconPageData{
		BridgeAttached:        true,
		Policy:                buildPolicySummaryVM(c, cfg),
		Members:               members,
		HasMembers:            len(members) > 1,
		PromoBudgetConfigured: cfg.PromoBudgetMinor > 0,
		Reconcile: &adminEconReconcileVM{
			CheckedAt:           c.when(rec.CheckedAt),
			OK:                  rec.OK,
			ZeroSumOK:           rec.ZeroSumOK,
			BalancesSumExact:    rec.BalancesSumExact,
			EntriesSumExact:     rec.EntriesSumExact,
			AccountCount:        rec.AccountCount,
			PostedTxCount:       rec.PostedTxCount,
			SponsorshipCount:    rec.SponsorshipCount,
			SponsorshipTotal:    fmtEconAmount(rec.SponsorshipTotalMinor, dec, cur),
			SponsorshipTainted:  rec.SponsorshipTainted,
			SponsorshipCycles:   rec.SponsorshipCycleLegs,
			PromoGrantCount:     rec.PromoGrantCount,
			PromoGrantSpent:     fmtEconAmount(rec.PromoGrantSpentMinor, dec, cur),
			PromoBudget:         fmtEconAmount(rec.PromoBudgetMinor, dec, cur),
			PromoBudgetRemain:   fmtEconAmount(rec.PromoBudgetRemainMinor, dec, cur),
			WitnessedEconDebits: rec.WitnessedEconDebits,
			AuditEvents:         rec.AuditEvents,
			AbuseSummary:        rec.AbuseSummary,
			Findings:            append([]string(nil), rec.Findings...),
		},
	}
	return data, cfg, rec, nil
}

func (s *server) adminEconPage(w http.ResponseWriter, r *http.Request, c *rc) {
	data, cfg, rec, err := s.loadAdminEconData(r, c)
	if err != nil {
		s.log.Error("admin economics load failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}
	var vals map[string]string
	if data.BridgeAttached {
		vals = adminEconFormDefaults(cfg, rec, c.Net.Policy.Decimals)
	}
	s.render(w, r, c, "ag_admin_econ", http.StatusOK, &page{
		Title: "Economic Controls",
		D:     data,
		V:     vals,
	})
}

func adminAttribution(c *rc) string {
	if c.Me != nil && strings.TrimSpace(c.Me.DisplayName) != "" {
		return strings.TrimSpace(c.Me.DisplayName)
	}
	if c.Me != nil && c.Me.ID != "" {
		return c.Me.ID
	}
	return c.actor.PersonID
}

func (s *server) renderAdminEconError(w http.ResponseWriter, r *http.Request, c *rc, status int, vals map[string]string, summary string, fe []fieldErr) {
	data, _, _, err := s.loadAdminEconData(r, c)
	if err != nil {
		s.log.Error("admin economics error re-render failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}
	s.render(w, r, c, "ag_admin_econ", status, &page{
		Title:   "Economic Controls",
		D:       data,
		V:       vals,
		Summary: summary,
		Errors:  fe,
	})
}

func parseNonNegativeAmountField(r *http.Request, v map[string]string, field string, dec int, fallback int64, label string) (int64, *fieldErr) {
	if !r.PostForm.Has(field) {
		return fallback, nil
	}
	raw := strings.TrimSpace(v[field])
	if raw == "" {
		return 0, nil
	}
	val, err := domain.ParseAmount(raw, dec)
	if err != nil || val < 0 {
		return 0, &fieldErr{
			Field: field,
			Text:  fmt.Sprintf("%s must be a non-negative amount with up to %d decimal place(s).", label, dec),
		}
	}
	return val, nil
}

func (s *server) adminEconPolicyPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.svc.IsFrozen(c.netID()) {
		s.renderError(w, r, errFrozen)
		return
	}
	if s.opts.Econ == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}

	cur, err := s.opts.Econ.GetConfig(r.Context(), c.netID())
	if err != nil {
		s.log.Error("admin econ policy read failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}

	v := formValues(r)
	dec := c.Net.Policy.Decimals
	currency := c.Net.Policy.CurrencyName

	// Preserve policy reason under its unique form key and keep defaults for missing keys.
	vals := adminEconFormDefaults(cur, nil, dec)
	for _, k := range []string{
		"sponsorship_enabled", "probation_enabled", "guarantees_enabled", "allow_guarantees_override",
		"reference_trade", "probation_days", "graduated_limit", "max_member_limit", "promo_budget", "policy_version",
	} {
		if r.PostForm.Has(k) {
			vals[k] = v[k]
		} else if k == "sponsorship_enabled" || k == "probation_enabled" || k == "guarantees_enabled" || k == "allow_guarantees_override" {
			vals[k] = ""
		}
	}
	vals["policy_reason"] = v["reason"]

	next := cur
	next.SponsorshipEnabled = v["sponsorship_enabled"] == "1"
	next.ProbationEnabled = v["probation_enabled"] == "1"
	next.GuaranteesEnabled = v["guarantees_enabled"] == "1"
	allowGuaranteesOverride := v["allow_guarantees_override"] == "1"

	var fe []fieldErr
	if val, ferr := parseNonNegativeAmountField(r, v, "reference_trade", dec, cur.ReferenceTradeMinor, "Reference trade"); ferr != nil {
		fe = append(fe, *ferr)
	} else {
		next.ReferenceTradeMinor = val
	}
	if val, ferr := parseNonNegativeAmountField(r, v, "graduated_limit", dec, cur.GraduatedLimitMinor, "Graduated credit limit"); ferr != nil {
		fe = append(fe, *ferr)
	} else {
		next.GraduatedLimitMinor = val
	}
	if val, ferr := parseNonNegativeAmountField(r, v, "max_member_limit", dec, cur.MaxMemberLimitMinor, "Maximum member credit limit"); ferr != nil {
		fe = append(fe, *ferr)
	} else {
		next.MaxMemberLimitMinor = val
	}
	if val, ferr := parseNonNegativeAmountField(r, v, "promo_budget", dec, cur.PromoBudgetMinor, "Promotional grant budget"); ferr != nil {
		fe = append(fe, *ferr)
	} else {
		next.PromoBudgetMinor = val
	}

	if r.PostForm.Has("probation_days") {
		rawDays := strings.TrimSpace(v["probation_days"])
		if rawDays == "" {
			next.ProbationDays = econapp.DefaultProbationDays
		} else {
			days, convErr := strconv.Atoi(rawDays)
			if convErr != nil || days < 0 || days > econ.MaxProbationDays {
				fe = append(fe, fieldErr{
					Field: "probation_days",
					Text:  fmt.Sprintf("Probation duration must be a whole number of days between 0 and %d (approved default is %d).", econ.MaxProbationDays, econapp.DefaultProbationDays),
				})
			} else {
				next.ProbationDays = days
			}
		}
	}

	if r.PostForm.Has("policy_version") {
		pv := strings.TrimSpace(v["policy_version"])
		if pv == "" {
			pv = econapp.DefaultPolicyVersion
		}
		if len(pv) > 40 {
			fe = append(fe, fieldErr{Field: "policy_version", Text: "Policy version label must be 40 characters or fewer."})
		} else {
			next.PolicyVersion = pv
		}
	}

	if next.GuaranteesEnabled && !allowGuaranteesOverride {
		fe = append(fe, fieldErr{
			Field: "guarantees_enabled",
			Text:  "Optional peer guarantees are disabled by default and require checking the explicit governance override confirmation.",
		})
	}

	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		fe = append(fe, fieldErr{Field: "policy_reason", Text: "Enter a documented reason for the economic policy audit record."})
	} else if len(reason) > 500 {
		fe = append(fe, fieldErr{Field: "policy_reason", Text: "Keep the policy change reason to 500 characters or fewer."})
	}

	if len(fe) > 0 {
		s.renderAdminEconError(w, r, c, http.StatusBadRequest, vals, "Fix the highlighted economic policy fields and try again.", fe)
		return
	}

	updated, err := s.opts.Econ.SetConfig(r.Context(), econapp.SetEconPolicyConfigInput{
		NetworkIDOrSlug:         c.netID(),
		Config:                  next,
		AuthorizedBy:            adminAttribution(c),
		Reason:                  reason,
		AllowGuaranteesOverride: allowGuaranteesOverride,
	}, s.opts.Clock.Now().UTC())
	if err != nil {
		status, summary, mapped := mapAdminPolicyError(err)
		if status != 0 {
			s.renderAdminEconError(w, r, c, status, vals, summary, mapped)
			return
		}
		s.log.Error("admin econ policy update failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}

	s.setFlash(w, r, fmt.Sprintf(
		"Economic policy updated (version %s): Sponsorship Credit %s, Probation %s (%d days), Guarantees %s, Promotional budget %s.",
		updated.PolicyVersion,
		enabledWord(updated.SponsorshipEnabled),
		enabledWord(updated.ProbationEnabled),
		updated.ProbationDays,
		enabledWord(updated.GuaranteesEnabled),
		fmtEconAmount(updated.PromoBudgetMinor, dec, currency),
	))
	http.Redirect(w, r, c.base()+"/admin/economics", http.StatusSeeOther)
}

func enabledWord(b bool) string {
	if b {
		return "enabled"
	}
	return "disabled"
}

func mapAdminPolicyError(err error) (int, string, []fieldErr) {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, econapp.ErrGuaranteesBlocked):
		return http.StatusBadRequest,
			"Optional peer guarantees are disabled by default and require explicit governance override confirmation.",
			[]fieldErr{{Field: "guarantees_enabled", Text: "Confirm the governance override or leave optional guarantees disabled."}}
	case errors.Is(err, econapp.ErrBudgetExceeded):
		return http.StatusConflict,
			"Promotional grant budget cannot be reduced below the total already disbursed.",
			[]fieldErr{{Field: "promo_budget", Text: "Enter a promotional budget at least equal to already-disbursed grants."}}
	case errors.Is(err, econapp.ErrInvalidConfig):
		switch {
		case strings.Contains(msg, "reference_trade"):
			return http.StatusBadRequest,
				"Check the reference trade setting.",
				[]fieldErr{{Field: "reference_trade", Text: "Enabling probation requires a positive reference trade amount."}}
		case strings.Contains(msg, "graduated_limit") || strings.Contains(msg, "initial allowance"):
			return http.StatusBadRequest,
				"Graduated credit limit must be at least the 0.5x reference-trade initial allowance and no greater than the maximum member limit.",
				[]fieldErr{{Field: "graduated_limit", Text: "Set a graduated limit >= 0.5x reference trade and <= maximum member limit."}}
		case strings.Contains(msg, "max_member_limit") || strings.Contains(msg, "maxmemberlimit"):
			return http.StatusBadRequest,
				"Maximum member credit limit must be at least the graduated credit limit.",
				[]fieldErr{{Field: "max_member_limit", Text: "Set a maximum member limit >= graduated limit."}}
		case strings.Contains(msg, "probation_days") || strings.Contains(msg, "probationdays"):
			return http.StatusBadRequest,
				"Check the probation duration.",
				[]fieldErr{{Field: "probation_days", Text: "Enter a valid non-negative probation duration in days."}}
		case strings.Contains(msg, "reason"):
			return http.StatusBadRequest,
				"Enter a documented reason for the economic policy audit record.",
				[]fieldErr{{Field: "policy_reason", Text: "A reason is required for audit attribution."}}
		default:
			return http.StatusBadRequest,
				"The economic policy values did not satisfy network safety bounds. Review limits and probation settings and try again.",
				nil
		}
	default:
		return 0, "", nil
	}
}

func (s *server) adminEconPromoGrantPost(w http.ResponseWriter, r *http.Request, c *rc) {
	if s.svc.IsFrozen(c.netID()) {
		s.renderError(w, r, errFrozen)
		return
	}
	if s.opts.Econ == nil {
		s.renderError(w, r, http.StatusServiceUnavailable)
		return
	}

	cfg, err := s.opts.Econ.GetConfig(r.Context(), c.netID())
	if err != nil {
		s.log.Error("admin promo grant read config failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}

	v := formValues(r)
	dec := c.Net.Policy.Decimals
	currency := c.Net.Policy.CurrencyName

	// Keep policy form values at current persisted config while preserving grant form submissions.
	vals := adminEconFormDefaults(cfg, nil, dec)
	vals["member_id"] = v["member_id"]
	vals["amount"] = v["amount"]
	if r.PostForm.Has("budget_ceiling") {
		vals["budget_ceiling"] = v["budget_ceiling"]
	}
	if v["debt_only"] == "1" {
		vals["debt_only"] = "1"
	}
	vals["grant_reason"] = v["reason"]

	var fe []fieldErr
	memberID := strings.TrimSpace(v["member_id"])
	var recipientName string
	if memberID == "" {
		fe = append(fe, fieldErr{Field: "member_id", Text: "Choose an active member to receive the promotional grant."})
	} else if m := c.findMember(memberID); m == nil || m.Status != domain.MemberActive {
		fe = append(fe, fieldErr{Field: "member_id", Text: "Choose an active member in this network."})
	} else {
		recipientName = m.DisplayName
	}

	amount, amtErr := domain.ParseAmount(v["amount"], dec)
	if amtErr != nil || amount <= 0 {
		fe = append(fe, fieldErr{
			Field: "amount",
			Text:  fmt.Sprintf("Enter a positive grant amount with up to %d decimal place(s).", dec),
		})
	}

	var budgetCeiling int64
	if rawBudget := strings.TrimSpace(v["budget_ceiling"]); rawBudget != "" {
		parsedBudget, bErr := domain.ParseAmount(rawBudget, dec)
		if bErr != nil || parsedBudget <= 0 {
			fe = append(fe, fieldErr{
				Field: "budget_ceiling",
				Text:  fmt.Sprintf("Budget ceiling must be a positive amount with up to %d decimal place(s).", dec),
			})
		} else {
			budgetCeiling = parsedBudget
		}
	}

	reason := strings.TrimSpace(v["reason"])
	if reason == "" {
		fe = append(fe, fieldErr{Field: "grant_reason", Text: "Enter a documented reason for disbursing this promotional grant."})
	} else if len(reason) > 500 {
		fe = append(fe, fieldErr{Field: "grant_reason", Text: "Keep the grant reason to 500 characters or fewer."})
	}

	if len(fe) > 0 {
		s.renderAdminEconError(w, r, c, http.StatusBadRequest, vals, "Fix the highlighted promotional grant fields and try again.", fe)
		return
	}

	if cfg.PromoBudgetMinor <= 0 {
		s.renderAdminEconError(w, r, c, http.StatusConflict, vals,
			"No promotional grant budget is configured for this network. Set a positive promotional budget in the economic policy form above first.",
			[]fieldErr{{Field: "budget_ceiling", Text: "Network promotional budget is currently zero."}})
		return
	}
	if budgetCeiling > 0 && budgetCeiling > cfg.PromoBudgetMinor {
		s.renderAdminEconError(w, r, c, http.StatusConflict, vals,
			fmt.Sprintf("The specified budget ceiling exceeds the network's configured promotional budget (%s). Raise the network promotional budget in the policy form first.", fmtEconAmount(cfg.PromoBudgetMinor, dec, currency)),
			[]fieldErr{{Field: "budget_ceiling", Text: "Enter a budget ceiling within the configured network promotional budget."}})
		return
	}
	if budgetCeiling > 0 && amount > budgetCeiling {
		s.renderAdminEconError(w, r, c, http.StatusConflict, vals,
			"The grant amount exceeds the specified per-member budget ceiling.",
			[]fieldErr{{Field: "amount", Text: "Enter a grant amount less than or equal to the budget ceiling."}})
		return
	}

	debtOnly := v["debt_only"] == "1"
	in := econapp.PromoGrantInput{
		NetworkIDOrSlug: c.netID(),
		MemberID:        memberID,
		AmountMinor:     amount,
		DebtOnly:        debtOnly,
		Reason:          reason,
		AuthorizedBy:    adminAttribution(c),
		IdempotencyKey:  idemKey(r),
	}
	if budgetCeiling > 0 {
		ver := strings.TrimSpace(cfg.PolicyVersion)
		if ver == "" {
			ver = econapp.DefaultPolicyVersion
		}
		in.Policy = &econ.PromoGrantPolicy{
			Version:           ver,
			CampaignID:        "network-promo",
			PerMemberCapMinor: budgetCeiling,
			DebtRepaymentOnly: debtOnly,
			AllowProbationary: !cfg.ProbationEnabled,
		}
	}

	res, err := s.opts.Econ.PostPromoGrant(r.Context(), in, s.opts.Clock.Now().UTC())
	if err != nil {
		status, summary, mapped := mapPromoGrantError(err)
		if status != 0 {
			s.renderAdminEconError(w, r, c, status, vals, summary, mapped)
			return
		}
		s.log.Error("admin promo grant post failed", "request_id", reqID(r), "err", err)
		s.fail(w, r, err)
		return
	}

	modeSuffix := ""
	if res.DebtOnly {
		modeSuffix = " (debt repayment only)"
	}
	replaySuffix := ""
	if res.Replayed {
		replaySuffix = " (idempotent replay)"
	}
	s.setFlash(w, r, fmt.Sprintf(
		"Funded promotional grant disbursed to %s: %s%s; remaining network promotional budget %s%s.",
		recipientName,
		fmtEconAmount(res.AmountMinor, dec, currency),
		modeSuffix,
		fmtEconAmount(res.BudgetAfterMinor, dec, currency),
		replaySuffix,
	))
	http.Redirect(w, r, c.base()+"/admin/economics", http.StatusSeeOther)
}

func mapPromoGrantError(err error) (int, string, []fieldErr) {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, econapp.ErrBudgetExceeded):
		if strings.Contains(msg, "no promo_budget_minor") {
			return http.StatusConflict,
				"No promotional grant budget is configured for this network. Set a positive promotional budget in the economic policy form first.",
				[]fieldErr{{Field: "budget_ceiling", Text: "Configure a network promotional budget above before disbursing grants."}}
		}
		if strings.Contains(msg, "member_cap") || strings.Contains(msg, "per_member") {
			return http.StatusConflict,
				"This promotional grant exceeds the per-member budget ceiling.",
				[]fieldErr{{Field: "amount", Text: "Enter an amount within the member's remaining grant ceiling."}}
		}
		return http.StatusConflict,
			"This promotional grant exceeds the remaining network promotional budget.",
			[]fieldErr{{Field: "amount", Text: "Enter an amount within the remaining network promotional budget."}}
	case errors.Is(err, econapp.ErrDebtOnlyViolation):
		return http.StatusConflict,
			"Debt-only promotional grants can only reduce an existing negative balance toward zero.",
			[]fieldErr{{Field: "amount", Text: "Enter an amount within the recipient's current debt, or uncheck debt-only."}}
	case errors.Is(err, econapp.ErrDisabled):
		return http.StatusConflict,
			"Promotional grants cannot be disbursed while the network or member account is not active.",
			nil
	case errors.Is(err, econapp.ErrIdempotencyConflict):
		return http.StatusConflict,
			"This form submission key was already used with different details. Reload the page and try again.",
			nil
	case errors.Is(err, econapp.ErrNotFound):
		return http.StatusBadRequest,
			"The selected member could not be found in this network.",
			[]fieldErr{{Field: "member_id", Text: "Choose an active member in this network."}}
	case errors.Is(err, econapp.ErrInvalidConfig):
		switch {
		case strings.Contains(msg, string(econ.PromoDeniedProbationary)):
			return http.StatusConflict,
				"The selected member is still inside the network's probation period and is not yet eligible for a promotional grant.",
				[]fieldErr{{Field: "member_id", Text: "Wait until the member graduates from probation before disbursing a promotional grant."}}
		case strings.Contains(msg, string(econ.PromoDeniedMemberCap)):
			return http.StatusConflict,
				"The selected member has already reached the per-member promotional grant ceiling.",
				[]fieldErr{{Field: "member_id", Text: "Choose another member or raise the per-member ceiling within the network budget."}}
		case strings.Contains(msg, string(econ.PromoDeniedInsufficientTrades)),
			strings.Contains(msg, string(econ.PromoDeniedInsufficientPartners)):
			return http.StatusConflict,
				"The selected member has not yet satisfied the settled trade requirements for this promotional grant.",
				[]fieldErr{{Field: "member_id", Text: "Choose a member who meets the campaign eligibility requirements."}}
		default:
			return http.StatusBadRequest,
				"The promotional grant could not be accepted under the current network economic policy.",
				nil
		}
	default:
		return 0, "", nil
	}
}
