package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func init() {
	extraCommands["account-status"] = cmdAccountStatus
	extraUsage = append(extraUsage, "  account-status -login X -operator NAME -reason TEXT [-session ID] [-json]  minimal account recovery state (audited)")
}

type accountStatusCLIReport struct {
	*service.OperatorAccountStatusResult
	AuditTrustNotice string `json:"audit_trust_notice"`
}

func cmdAccountStatus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var login, operator, reason, session string
	var asJSON bool
	cfg, rest, code, done := resolveFlags("account-status", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&login, "login", "", "login of the person to inspect (required)")
		fs.StringVar(&operator, "operator", "", "operator label recorded in the audit log (required)")
		fs.StringVar(&reason, "reason", "", "documented reason recorded in the audit log (required)")
		fs.StringVar(&session, "session", "", "optional comma-separated live break-glass session id(s) for administered networks")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("account-status", rest, stderr) {
		return exitUsage
	}
	if strings.TrimSpace(login) == "" || strings.TrimSpace(operator) == "" || strings.TrimSpace(reason) == "" {
		fmt.Fprintln(stderr, "usage: circula account-status -login LOGIN -operator NAME -reason \"WHY\" [-session ID[,ID...]] [-json]")
		fmt.Fprintln(stderr, "circula: account-status: -login, -operator and -reason are required")
		return exitUsage
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, "account-status", stderr)
	if release == nil {
		return code
	}
	defer release()

	res, err := svc.OperatorAccountStatus(ctx, domain.OperatorActor("cli-account-status", operator), service.OperatorAccountStatusInput{
		Login:              login,
		Reason:             reason,
		BreakGlassSessions: splitSessionIDs(session),
	})
	if err != nil {
		fmt.Fprintf(stderr, "circula: account-status: %v\n", err)
		return exitFailure
	}

	rep := accountStatusCLIReport{
		OperatorAccountStatusResult: res,
		AuditTrustNotice:            auditTrustNotice,
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return exitOK
	}
	writeAccountStatusText(stdout, rep)
	return exitOK
}

func writeAccountStatusText(w io.Writer, rep accountStatusCLIReport) {
	r := rep.OperatorAccountStatusResult
	fmt.Fprintf(w, "person_id: %s\n", r.PersonID)
	fmt.Fprintf(w, "must_change_password: %t\n", r.MustChangePassword)
	fmt.Fprintf(w, "mfa_enabled: %t\n", r.MFAEnabled)
	fmt.Fprintf(w, "recovery_codes_remaining: %d\n", r.RecoveryCodesRemaining)
	fmt.Fprintf(w, "mfa_recovery_codes_remaining: %d\n", r.MFARecoveryCodesRemaining)
	fmt.Fprintf(w, "active_sessions: %d\n", r.ActiveSessions)
	if r.LoginLocked && r.LockedUntil != nil {
		fmt.Fprintf(w, "login_locked: true (until %s)\n", r.LockedUntil.UTC().Format(time.RFC3339))
	} else {
		fmt.Fprintf(w, "login_locked: false\n")
	}
	fmt.Fprintf(w, "admin_network_count: %d\n", r.AdminNetworkCount)
	if len(r.AdministeredNetworkIDs) > 0 {
		fmt.Fprintf(w, "administered_network_ids: %s\n", strings.Join(r.AdministeredNetworkIDs, ", "))
	}
	ms := r.MembershipSummary
	fmt.Fprintf(w, "memberships: total=%d active=%d suspended=%d departed=%d pending=%d\n",
		ms.Total, ms.Active, ms.Suspended, ms.Departed, ms.Pending)
	fmt.Fprintf(w, "pending_deferred_erasures: %d\n", r.PendingDeferredErasures)
	fmt.Fprintf(w, "break_glass_required_for_recovery: %t\n", r.BreakGlassRequiredForRecovery)
	if len(r.RecoveryReadinessNotes) > 0 {
		fmt.Fprintln(w, "recovery_readiness_notes:")
		for _, n := range r.RecoveryReadinessNotes {
			fmt.Fprintf(w, "  - %s\n", n)
		}
	}
	fmt.Fprintf(w, "audit_trust_notice: %s\n", rep.AuditTrustNotice)
}
