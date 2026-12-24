package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func init() {
	extraCommands["break-glass"] = cmdBreakGlass
	extraUsage = append(extraUsage, "  break-glass open|close|list|grant-admin|report|review|deliver-notices   operator break-glass sessions (SEC-013); see docs/dev/break-glass.md")
}

const breakGlassUsage = `usage:
  circula break-glass open -network SLUG -reason TEXT -operator NAME -second-operator NAME [-ttl 120m] [-notify-delay DUR] [-notify-delay-condition COND] [-escalation-operator NAME -escalation-reason TEXT] [-auth-request ID]
      (ttl is capped at 120m; notify-delay defaults to 0, max 24h, max 72h with -notify-delay-condition)
  circula break-glass close -session ID [-reason TEXT] [-operator NAME]
  circula break-glass list -network SLUG
  circula break-glass grant-admin -network SLUG -login LOGIN -reason TEXT [-session ID] [-operator NAME]
  circula break-glass report -session ID -author NAME -actions TEXT -data-accessed TEXT -remediation resolved|monitoring|follow_up_required [-follow-up TEXT]
  circula break-glass review -session ID -reviewer NAME -outcome compliant|concerns_noted|escalation_required -findings TEXT
  circula break-glass deliver-notices
`

// openOperatorService takes the single-writer lock, opens the database and
// builds the service for an operator command. The returned func releases both.
func openOperatorService(ctx context.Context, cfg *Config, name string, stderr io.Writer) (*service.Service, func(), int) {
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return nil, nil, reportLockError(stderr, err, cfg.Database)
	}
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		_ = lock.Release()
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return nil, nil, exitFailure
	}
	return svc, func() { cleanupSvc(); _ = st.Close(); _ = lock.Release() }, exitOK
}

func cmdBreakGlass(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, breakGlassUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	name := "break-glass " + sub
	var network, reason, operator, second, session, login string
	var delayCond, escOp, escReason, authRequest string
	var author, actions, dataAccessed, remediation, followUp string
	var reviewer, outcome, findings string
	var ttl, notifyDelay time.Duration
	cfg, rest, code, done := resolveFlags(name, rest, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network slug")
		fs.StringVar(&reason, "reason", "", "documented reason")
		fs.StringVar(&operator, "operator", "", "name of the operator opening the session")
		fs.StringVar(&second, "second-operator", "", "name of the second staff member who approved the session (SEC-013); must differ from -operator")
		fs.StringVar(&session, "session", "", "break-glass session id")
		fs.StringVar(&login, "login", "", "login of the member to receive a temporary admin role")
		fs.DurationVar(&ttl, "ttl", domain.BreakGlassDefaultTTL, "session length; at most 120m, longer values are reduced to 120m")
		fs.DurationVar(&notifyDelay, "notify-delay", 0, "optional delay before admin notice delivery (max 24h; max 72h with -notify-delay-condition)")
		fs.StringVar(&delayCond, "notify-delay-condition", "", "documented condition code allowing notification deferral up to 72h")
		fs.StringVar(&escOp, "escalation-operator", "", "distinct third operator authorizing escalation past abuse-protection guard")
		fs.StringVar(&escReason, "escalation-reason", "", "reason for escalating past abuse-protection guard")
		fs.StringVar(&authRequest, "auth-request", "", "optional approved operator authorization request id (break_glass_open) to consume atomically")
		fs.StringVar(&author, "author", "", "operator authoring the post-emergency accountability report")
		fs.StringVar(&actions, "actions", "", "summary of actions performed during the session")
		fs.StringVar(&dataAccessed, "data-accessed", "", "summary of data accessed during the session")
		fs.StringVar(&remediation, "remediation", "", "remediation status: resolved, monitoring, or follow_up_required")
		fs.StringVar(&followUp, "follow-up", "", "optional follow-up notes for the accountability report")
		fs.StringVar(&reviewer, "reviewer", "", "independent operator reviewing the completed session")
		fs.StringVar(&outcome, "outcome", "", "review outcome: compliant, concerns_noted, or escalation_required")
		fs.StringVar(&findings, "findings", "", "findings from the independent review")
	})
	if done {
		return code
	}
	if !noExtraArgs(name, rest, stderr) {
		return exitUsage
	}
	switch sub {
	case "open":
		if network == "" || reason == "" || operator == "" || second == "" {
			fmt.Fprintln(stderr, "circula: break-glass open: -network, -reason, -operator and -second-operator are required")
			return exitUsage
		}
	case "close":
		if session == "" {
			fmt.Fprintln(stderr, "circula: break-glass close: -session is required")
			return exitUsage
		}
	case "list":
		if network == "" {
			fmt.Fprintln(stderr, "circula: break-glass list: -network is required")
			return exitUsage
		}
	case "grant-admin":
		if network == "" || login == "" || reason == "" {
			fmt.Fprintln(stderr, "circula: break-glass grant-admin: -network, -login and -reason are required")
			return exitUsage
		}
	case "report":
		if session == "" || author == "" || actions == "" || dataAccessed == "" || remediation == "" {
			fmt.Fprintln(stderr, "circula: break-glass report: -session, -author, -actions, -data-accessed and -remediation are required")
			return exitUsage
		}
	case "review":
		if session == "" || reviewer == "" || outcome == "" || findings == "" {
			fmt.Fprintln(stderr, "circula: break-glass review: -session, -reviewer, -outcome and -findings are required")
			return exitUsage
		}
	case "deliver-notices":
	default:
		fmt.Fprint(stderr, breakGlassUsage)
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, name, stderr)
	if release == nil {
		return code
	}
	defer release()
	actor := domain.OperatorActor("cli-break-glass", operator)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	switch sub {
	case "open":
		b, err := svc.OpenBreakGlass(ctx, actor, service.OpenBreakGlassInput{
			Network:              network,
			Operator:             operator,
			SecondOperator:       second,
			Reason:               reason,
			TTL:                  ttl,
			NotifyDelay:          notifyDelay,
			NotifyDelayCondition: delayCond,
			EscalationOperator:   escOp,
			EscalationReason:     escReason,
			AuthRequestID:        authRequest,
		})
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "break-glass session %s open for %s until %s\n", b.ID, b.NetworkID, b.ExpiresAt.Format(time.RFC3339))
	case "close":
		b, err := svc.CloseBreakGlass(ctx, actor, session, reason)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "break-glass session %s closed\n", b.ID)
	case "list":
		items, err := svc.ListBreakGlassAccountabilityOperator(ctx, actor, network, service.Page{Limit: 200})
		if err != nil {
			return fail(err)
		}
		now := time.Now().UTC()
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tOPERATOR\tSECOND OPERATOR\tREPORT\tREVIEWS\tOPENED\tEXPIRES\tREASON")
		for _, item := range items {
			b := item.Session
			second := b.SecondOperator
			if second == "" {
				second = "-" // opened before the second operator was recorded
			}
			repStatus := "n/a"
			switch {
			case item.Report != nil:
				repStatus = "submitted(" + item.Report.RemediationStatus + ")"
			case item.Overdue:
				repStatus = "overdue"
			case b.Status(now) != "open":
				repStatus = "due"
			}
			revSummary := fmt.Sprintf("op=%d,admin=%d", len(item.OperatorReviews), len(item.AdminReviews))
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", b.ID, b.Status(now), b.OperatorLabel, second,
				repStatus, revSummary, b.OpenedAt.Format(time.RFC3339), b.ExpiresAt.Format(time.RFC3339), b.Reason)
		}
		_ = tw.Flush()
	case "grant-admin":
		b, err := svc.GrantBreakGlassAdmin(ctx, actor, service.GrantBreakGlassInput{Network: network, SessionID: session, Login: login, Reason: reason})
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "%s holds the admin role in %s until %s (session %s)\n", login, network, b.ExpiresAt.Format(time.RFC3339), b.ID)
	case "report":
		rep, err := svc.SubmitBreakGlassReport(ctx, actor, service.BreakGlassReportInput{
			SessionID:           session,
			AuthorOperator:      author,
			ActionsSummary:      actions,
			DataAccessedSummary: dataAccessed,
			RemediationStatus:   remediation,
			FollowUpNotes:       followUp,
		})
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "break-glass report %s submitted for session %s (%s)\n", rep.ID, rep.SessionID, rep.RemediationStatus)
	case "review":
		rev, err := svc.ReviewBreakGlassSession(ctx, actor, service.BreakGlassReviewInput{
			SessionID:        session,
			ReviewerOperator: reviewer,
			Outcome:          outcome,
			Findings:         findings,
		})
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "break-glass review %s recorded for session %s (%s)\n", rev.ID, rev.SessionID, rev.Outcome)
	case "deliver-notices":
		n, err := svc.DeliverDueBreakGlassNotices(ctx, actor)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "delivered %d due break-glass notice(s)\n", n)
	}
	return exitOK
}
