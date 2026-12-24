package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func init() {
	extraCommands["operator-auth"] = cmdOperatorAuth
	extraUsage = append(extraUsage, "  operator-auth policy|register|revoke|roster|propose|approve|reject|cancel|list|status   multi-party operator authorization (DEC-014, SEC-013)")
}

const operatorAuthUsage = `usage:
  circula operator-auth policy|status
  circula operator-auth register -operator NAME
  circula operator-auth revoke (-operator NAME | -id ID) -reason TEXT
  circula operator-auth roster [-active-only]
  circula operator-auth propose -operation OP -target REF -reason TEXT -operator NAME [-network SLUG] (-params-hash HASH | -params JSON) [-ttl DURATION]
  circula operator-auth approve -request ID -operator NAME -reason TEXT
  circula operator-auth reject -request ID -operator NAME -reason TEXT
  circula operator-auth cancel -request ID -operator NAME -reason TEXT
  circula operator-auth list [-network SLUG] [-status STATUS] [-limit N]
`

func cmdOperatorAuth(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, operatorAuthUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	name := "operator-auth " + sub
	var network, opName, target, paramsHash, paramsJSON, reason, operator, id, requestID, status string
	var activeOnly bool
	var limit int
	var ttl time.Duration
	cfg, rest, code, done := resolveFlags(name, rest, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network slug or id (optional for platform-scoped operations)")
		fs.StringVar(&opName, "operation", "", "operator authorization operation")
		fs.StringVar(&target, "target", "", "target reference bound to this request")
		fs.StringVar(&paramsHash, "params-hash", "", "canonical parameter hash bound to this request")
		fs.StringVar(&paramsJSON, "params", "", "JSON object of parameters to hash canonically")
		fs.StringVar(&reason, "reason", "", "documented reason")
		fs.StringVar(&operator, "operator", "", "operator label")
		fs.StringVar(&id, "id", "", "operator identity id")
		fs.StringVar(&requestID, "request", "", "authorization request id")
		fs.StringVar(&status, "status", "", "filter by request status")
		fs.BoolVar(&activeOnly, "active-only", false, "list only active operator identities")
		fs.IntVar(&limit, "limit", 100, "maximum rows to return")
		fs.DurationVar(&ttl, "ttl", 0, "optional request TTL (<= configured policy TTL)")
	})
	if done {
		return code
	}
	if !noExtraArgs(name, rest, stderr) {
		return exitUsage
	}
	switch sub {
	case "policy", "status", "roster", "list":
	case "register":
		if operator == "" {
			fmt.Fprintln(stderr, "circula: operator-auth register: -operator is required")
			return exitUsage
		}
	case "revoke":
		if (operator == "" && id == "") || reason == "" {
			fmt.Fprintln(stderr, "circula: operator-auth revoke: (-operator or -id) and -reason are required")
			return exitUsage
		}
	case "propose":
		if opName == "" || target == "" || reason == "" || operator == "" || (paramsHash == "" && paramsJSON == "") {
			fmt.Fprintln(stderr, "circula: operator-auth propose: -operation, -target, -reason, -operator and (-params-hash or -params) are required")
			return exitUsage
		}
		if paramsHash != "" && paramsJSON != "" {
			fmt.Fprintln(stderr, "circula: operator-auth propose: supply either -params-hash or -params, not both")
			return exitUsage
		}
	case "approve", "reject", "cancel":
		if requestID == "" || operator == "" || reason == "" {
			fmt.Fprintf(stderr, "circula: operator-auth %s: -request, -operator and -reason are required\n", sub)
			return exitUsage
		}
	default:
		fmt.Fprint(stderr, operatorAuthUsage)
		return exitUsage
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, name, stderr)
	if release == nil {
		return code
	}
	defer release()
	actor := domain.OperatorActor("cli-operator-auth", operator)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}

	switch sub {
	case "policy", "status":
		st, err := svc.OperatorAuthStatus(ctx, actor)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "required_approvals = %d\n", st.Policy.RequiredApprovals)
		fmt.Fprintf(stdout, "total_operators = %d\n", st.Policy.TotalOperators)
		fmt.Fprintf(stdout, "single_operator_mode = %t\n", st.Policy.SingleOperatorMode)
		fmt.Fprintf(stdout, "request_ttl = %s\n", st.Policy.RequestTTL)
		fmt.Fprintf(stdout, "active_operators = %d\n", st.ActiveOperators)
		fmt.Fprintf(stdout, "roster_enforced = %t\n", st.RosterEnforced)
		fmt.Fprintf(stdout, "trust_summary = %s\n", st.TrustSummary)
	case "register":
		op, err := svc.RegisterOperatorIdentity(ctx, actor, operator)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "registered operator %s (%s)\n", op.Label, op.ID)
	case "revoke":
		ref := operator
		if ref == "" {
			ref = id
		}
		op, err := svc.RevokeOperatorIdentity(ctx, actor, ref, reason)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "revoked operator %s (%s)\n", op.Label, op.ID)
	case "roster":
		ops, err := svc.ListOperatorIdentities(ctx, actor, activeOnly)
		if err != nil {
			return fail(err)
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tLABEL\tSTATUS\tREGISTERED\tREVOKED\tREASON")
		for _, op := range ops {
			revAt := "-"
			if op.RevokedAt != nil {
				revAt = op.RevokedAt.Format(time.RFC3339)
			}
			revReason := op.RevokedReason
			if revReason == "" {
				revReason = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", op.ID, op.Label, op.Status, op.RegisteredAt.Format(time.RFC3339), revAt, revReason)
		}
		_ = tw.Flush()
	case "propose":
		hash := paramsHash
		if paramsJSON != "" {
			var m map[string]any
			if err := json.Unmarshal([]byte(paramsJSON), &m); err != nil {
				return fail(fmt.Errorf("invalid -params JSON object: %w", err))
			}
			if m == nil {
				return fail(fmt.Errorf("invalid -params JSON object: expected an object"))
			}
			var err error
			hash, err = domain.HashOperatorAuthParams(m)
			if err != nil {
				return fail(err)
			}
		}
		req, err := svc.ProposeOperatorAuth(ctx, actor, service.ProposeOperatorAuthInput{
			NetworkID:  network,
			Operation:  domain.OperatorAuthOperation(opName),
			TargetRef:  target,
			ParamsHash: hash,
			Reason:     reason,
			Operator:   operator,
			TTL:        ttl,
		})
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "request %s status=%s required=%d/%d single_operator_mode=%t expires=%s\n",
			req.ID, req.Status, req.RequiredApprovals, req.TotalOperators, req.SingleOperatorMode, req.ExpiresAt.Format(time.RFC3339))
		if req.SingleOperatorMode {
			fmt.Fprintf(stdout, "WARNING: %s\n", cfg.OperatorAuth.TrustSummary())
		}
	case "approve":
		req, err := svc.ApproveOperatorAuth(ctx, actor, requestID, operator, reason)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "request %s status=%s\n", req.ID, req.Status)
	case "reject":
		req, err := svc.RejectOperatorAuth(ctx, actor, requestID, operator, reason)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "request %s status=%s\n", req.ID, req.Status)
	case "cancel":
		req, err := svc.CancelOperatorAuth(ctx, actor, requestID, operator, reason)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "request %s status=%s\n", req.ID, req.Status)
	case "list":
		reqs, err := svc.ListOperatorAuthRequests(ctx, actor, network, domain.OperatorAuthStatus(status), service.Page{Limit: limit})
		if err != nil {
			return fail(err)
		}
		now := time.Now().UTC()
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tOPERATION\tNETWORK\tTARGET\tPROPOSED_BY\tTHRESHOLD\tEXPIRES")
		for _, r := range reqs {
			netCol := r.NetworkID
			if netCol == "" {
				netCol = "platform"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%d/%d\t%s\n",
				r.ID, r.EffectiveStatus(now), r.Operation, netCol, r.TargetRef, r.ProposedBy,
				r.RequiredApprovals, r.TotalOperators, r.ExpiresAt.Format(time.RFC3339))
		}
		_ = tw.Flush()
	}
	return exitOK
}
