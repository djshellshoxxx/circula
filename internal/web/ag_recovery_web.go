package web

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"

	"github.com/djshellshoxxx/circula/internal/recoveryapp"
)

const agRecoveryCeremonyLimit = 50

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/governance/accountability", s.netH(s.agGovernanceAccountabilityPage))
		s.mux.HandleFunc("GET /n/{slug}/admin/recovery-quorum", s.adminH(s.agAdminRecoveryQuorumPage))
	})
}

type agOperatorKeyRow struct {
	ID            string
	OperatorLabel string
	Fingerprint   string
	Status        string
	RegisteredAt  template.HTML
	RevokedAt     template.HTML
	RevokedReason string
	RotatedFromID string
}

type agCeremonyRow struct {
	ID             string
	Operation      string
	Status         string
	ApprovalCount  int
	RequiredQuorum int
	ApproverLabels string
	ProposedBy     string
	CreatedAt      template.HTML
	ExpiresAt      template.HTML
	ExecutedAt     template.HTML
	ExecutedBy     string
}

type agMigrationVM struct {
	CurrentVersion  int
	ExpectedVersion int
	Compatible      bool
	Contiguous      bool
	NewerThanBinary bool
	PendingCount    int
	MismatchCount   int
	DryRunTested    bool
	DryRunOK        bool
	CheckedAt       template.HTML
}

type agBreakGlassDiagRow struct {
	ID            string
	OperatorLabel string
	OpenedAt      template.HTML
	ExpiresAt     template.HTML
	ClosedAt      template.HTML
	Live          bool
	HasReport     bool
	ReportStatus  string
	OverdueReport bool
	ReviewCount   int
}

type agBreakGlassDiagVM struct {
	TotalSessions         int
	LiveSessions          int
	OverdueReports        int
	SessionsWithoutReview int
	PendingNotices        int
	Sessions              []agBreakGlassDiagRow
}

type agOperatorAuthDiagRow struct {
	ID                 string
	Operation          string
	Status             string
	ApprovalCount      int
	RequiredApprovals  int
	TotalOperators     int
	SingleOperatorMode bool
	ProposedBy         string
	CreatedAt          template.HTML
	ExpiresAt          template.HTML
}

type agOperatorAuthDiagVM struct {
	PendingCount  int
	ApprovedCount int
	ConsumedCount int
	RejectedCount int
	ExpiredCount  int
	Requests      []agOperatorAuthDiagRow
}

type agRecoveryQuorumDiagVM struct {
	ActiveKeys         int
	RevokedKeys        int
	PendingCeremonies  int
	ApprovedCeremonies int
	ExecutedCeremonies int
}

type agLedgerDiagRow struct {
	Slug               string
	LedgerSeq          int64
	AuditEvents        int64
	FindingCount       int
	HasCommitmentError bool
	CommitmentShort    string
}

type agLedgerDiagVM struct {
	NetworksChecked       int
	NetworksWithAnomalies int
	TotalFindings         int
	Rows                  []agLedgerDiagRow
}

type agIncidentVM struct {
	PrivacyNotice             string
	InspectedAt               template.HTML
	Clean                     bool
	IntegrityOK               bool
	IntegrityCheck            string
	ForeignKeyViolations      int64
	PlatformAuditOK           bool
	PlatformAuditEvents       int64
	PlatformAuditFindingCount int
	CommitmentsRoot           string
	BreakGlass                agBreakGlassDiagVM
	OperatorAuth              agOperatorAuthDiagVM
	RecoveryQuorum            agRecoveryQuorumDiagVM
	Ledger                    agLedgerDiagVM
}

type agRecoveryPageData struct {
	IsAdmin              bool
	CanViewAdmin         bool
	BridgeConfigured     bool
	RequiredQuorum       int
	ActiveKeyCount       int
	RevokedKeyCount      int
	QuorumReady          bool
	UnavailableTolerance int
	QuorumStatusLabel    string
	ToleranceSummary     string
	OperatorKeys         []agOperatorKeyRow
	Ceremonies           []agCeremonyRow
	Migration            *agMigrationVM
	Incident             *agIncidentVM
}

func (s *server) agGovernanceAccountabilityPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.renderAGRecoveryPage(w, r, c, false)
}

func (s *server) agAdminRecoveryQuorumPage(w http.ResponseWriter, r *http.Request, c *rc) {
	s.renderAGRecoveryPage(w, r, c, true)
}

func (s *server) renderAGRecoveryPage(w http.ResponseWriter, r *http.Request, c *rc, isAdmin bool) {
	title := "Operator accountability and recovery quorum"
	if isAdmin {
		title = "Distributed recovery and incident diagnostics"
	}

	d := &agRecoveryPageData{
		IsAdmin:        isAdmin,
		CanViewAdmin:   c.isAdmin(),
		RequiredQuorum: recoveryapp.DefaultRequiredQuorum,
	}

	if s.opts.Recovery == nil {
		s.render(w, r, c, "ag_recovery_quorum", http.StatusOK, &page{
			Title: title,
			D:     d,
		})
		return
	}

	ctx := r.Context()
	now := s.opts.Clock.Now().UTC()

	keys, err := s.opts.Recovery.ListOperatorKeys(ctx, false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ceremonies, err := s.opts.Recovery.ListCeremonies(ctx, "", agRecoveryCeremonyLimit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	mig, err := s.opts.Recovery.MigrationCompatibility(ctx, now)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	d.BridgeConfigured = true

	keyRows := make([]agOperatorKeyRow, 0, len(keys))
	for _, k := range keys {
		switch k.Status {
		case recoveryapp.KeyStatusActive:
			d.ActiveKeyCount++
		case recoveryapp.KeyStatusRevoked:
			d.RevokedKeyCount++
		}
		row := agOperatorKeyRow{
			ID:            k.ID,
			OperatorLabel: k.OperatorLabel,
			Fingerprint:   agTruncateFingerprint(k.PubKeyHex),
			Status:        k.Status,
			RegisteredAt:  c.when(k.RegisteredAt),
			RevokedReason: k.RevokedReason,
			RotatedFromID: k.RotatedFromID,
		}
		if k.RevokedAt != nil {
			row.RevokedAt = c.when(*k.RevokedAt)
		}
		keyRows = append(keyRows, row)
	}
	d.OperatorKeys = keyRows

	d.QuorumReady, d.UnavailableTolerance, d.QuorumStatusLabel, d.ToleranceSummary =
		agSummarizeQuorumReadiness(d.ActiveKeyCount, d.RequiredQuorum)

	cerRows := make([]agCeremonyRow, 0, len(ceremonies))
	for _, b := range ceremonies {
		cer := b.Ceremony
		approvers := make([]string, 0, len(b.Approvals))
		for _, a := range b.Approvals {
			if lbl := strings.TrimSpace(a.OperatorLabel); lbl != "" {
				approvers = append(approvers, lbl)
			}
		}
		row := agCeremonyRow{
			ID:             cer.ID,
			Operation:      cer.Operation,
			Status:         cer.Status,
			ApprovalCount:  len(b.Approvals),
			RequiredQuorum: cer.RequiredQuorum,
			ApproverLabels: strings.Join(approvers, ", "),
			ProposedBy:     cer.ProposedBy,
			CreatedAt:      c.when(cer.CreatedAt),
			ExpiresAt:      c.when(cer.ExpiresAt),
			ExecutedBy:     cer.ExecutedBy,
		}
		if cer.ExecutedAt != nil {
			row.ExecutedAt = c.when(*cer.ExecutedAt)
		}
		cerRows = append(cerRows, row)
	}
	d.Ceremonies = cerRows

	if mig != nil {
		d.Migration = &agMigrationVM{
			CurrentVersion:  mig.Applied,
			ExpectedVersion: mig.Known,
			Compatible:      mig.Compatible,
			Contiguous:      mig.Contiguous,
			NewerThanBinary: mig.NewerThanBinary,
			PendingCount:    len(mig.Pending),
			MismatchCount:   len(mig.Mismatches),
			DryRunTested:    mig.DryRunTested,
			DryRunOK:        mig.DryRunOK,
			CheckedAt:       c.when(mig.CheckedAt),
		}
	}

	if isAdmin {
		rep, err := s.opts.Recovery.Investigate(ctx, c.Net.Slug, now)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if rep != nil {
			d.Incident = agBuildIncidentVM(c, rep)
		}
	}

	s.render(w, r, c, "ag_recovery_quorum", http.StatusOK, &page{
		Title: title,
		D:     d,
	})
}

func agTruncateFingerprint(hexStr string) string {
	s := strings.TrimSpace(hexStr)
	if len(s) <= 20 {
		return s
	}
	return s[:12] + "..." + s[len(s)-8:]
}

func agSummarizeQuorumReadiness(activeKeys, requiredQuorum int) (ready bool, tolerance int, statusLabel, summary string) {
	if requiredQuorum < 2 {
		requiredQuorum = recoveryapp.DefaultRequiredQuorum
	}
	if activeKeys < requiredQuorum {
		unit := "keys"
		if activeKeys == 1 {
			unit = "key"
		}
		return false, 0,
			"Not ready (below quorum threshold)",
			fmt.Sprintf("%d active %s — at least %d distinct active operator keys are required to satisfy the %d-of-3 recovery quorum.", activeKeys, unit, requiredQuorum, requiredQuorum)
	}
	tolerance = activeKeys - requiredQuorum
	if tolerance == 0 {
		return true, 0,
			"Degraded (no unavailability tolerance)",
			fmt.Sprintf("%d active keys — meets the %d-of-%d threshold, but cannot survive an unavailable operator; register a third key for 2-of-3 resilience.", activeKeys, requiredQuorum, activeKeys)
	}
	opWord := "operators"
	if tolerance == 1 {
		opWord = "operator"
	}
	return true, tolerance,
		fmt.Sprintf("Ready (%d-of-%d quorum met)", requiredQuorum, activeKeys),
		fmt.Sprintf("%d active keys — can survive %d unavailable %s while meeting the %d-of-%d quorum threshold.", activeKeys, tolerance, opWord, requiredQuorum, activeKeys)
}

func agBuildIncidentVM(c *rc, rep *recoveryapp.IncidentReport) *agIncidentVM {
	notice := strings.TrimSpace(rep.PrivacyNotice)
	if notice == "" {
		notice = recoveryapp.PrivacyNoticeText
	}
	vm := &agIncidentVM{
		PrivacyNotice:             notice,
		InspectedAt:               c.when(rep.InspectedAt),
		Clean:                     rep.Clean,
		IntegrityOK:               rep.IntegrityOK,
		IntegrityCheck:            rep.IntegrityCheck,
		ForeignKeyViolations:      rep.ForeignKeyViolations,
		PlatformAuditOK:           rep.PlatformAuditOK,
		PlatformAuditEvents:       rep.PlatformAuditEvents,
		PlatformAuditFindingCount: len(rep.PlatformAuditFindings),
		CommitmentsRoot:           agTruncateFingerprint(rep.CommitmentsRoot),
		BreakGlass: agBreakGlassDiagVM{
			TotalSessions:         rep.BreakGlass.TotalSessions,
			LiveSessions:          rep.BreakGlass.LiveSessions,
			OverdueReports:        rep.BreakGlass.OverdueReports,
			SessionsWithoutReview: rep.BreakGlass.SessionsWithoutReview,
			PendingNotices:        rep.BreakGlass.PendingNotices,
		},
		OperatorAuth: agOperatorAuthDiagVM{
			PendingCount:  rep.OperatorAuth.PendingCount,
			ApprovedCount: rep.OperatorAuth.ApprovedCount,
			ConsumedCount: rep.OperatorAuth.ConsumedCount,
			RejectedCount: rep.OperatorAuth.RejectedCount,
			ExpiredCount:  rep.OperatorAuth.ExpiredCount,
		},
		RecoveryQuorum: agRecoveryQuorumDiagVM{
			ActiveKeys:         rep.RecoveryQuorum.ActiveKeys,
			RevokedKeys:        rep.RecoveryQuorum.RevokedKeys,
			PendingCeremonies:  rep.RecoveryQuorum.PendingCeremonies,
			ApprovedCeremonies: rep.RecoveryQuorum.ApprovedCeremonies,
			ExecutedCeremonies: rep.RecoveryQuorum.ExecutedCeremonies,
		},
	}

	for _, s := range rep.BreakGlass.Sessions {
		row := agBreakGlassDiagRow{
			ID:            s.ID,
			OperatorLabel: s.OperatorLabel,
			OpenedAt:      c.when(s.OpenedAt),
			ExpiresAt:     c.when(s.ExpiresAt),
			Live:          s.Live,
			HasReport:     s.HasReport,
			ReportStatus:  s.ReportStatus,
			OverdueReport: s.OverdueReport,
			ReviewCount:   s.ReviewCount,
		}
		if s.ClosedAt != nil {
			row.ClosedAt = c.when(*s.ClosedAt)
		}
		vm.BreakGlass.Sessions = append(vm.BreakGlass.Sessions, row)
	}

	for _, req := range rep.OperatorAuth.Requests {
		vm.OperatorAuth.Requests = append(vm.OperatorAuth.Requests, agOperatorAuthDiagRow{
			ID:                 req.ID,
			Operation:          req.Operation,
			Status:             req.Status,
			ApprovalCount:      req.ApprovalCount,
			RequiredApprovals:  req.RequiredApprovals,
			TotalOperators:     req.TotalOperators,
			SingleOperatorMode: req.SingleOperatorMode,
			ProposedBy:         req.ProposedBy,
			CreatedAt:          c.when(req.CreatedAt),
			ExpiresAt:          c.when(req.ExpiresAt),
		})
	}

	vm.Ledger.NetworksChecked = len(rep.LedgerAnomalies)
	for _, la := range rep.LedgerAnomalies {
		findings := len(la.Findings)
		hasErr := strings.TrimSpace(la.CommitmentError) != ""
		if hasErr {
			findings++
		}
		if findings > 0 {
			vm.Ledger.NetworksWithAnomalies++
			vm.Ledger.TotalFindings += findings
		}
		vm.Ledger.Rows = append(vm.Ledger.Rows, agLedgerDiagRow{
			Slug:               la.Slug,
			LedgerSeq:          la.LedgerSeq,
			AuditEvents:        la.AuditEvents,
			FindingCount:       findings,
			HasCommitmentError: hasErr,
			CommitmentShort:    agTruncateFingerprint(la.CommitmentHash),
		})
	}

	return vm
}
