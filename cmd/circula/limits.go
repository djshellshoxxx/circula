package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

// Operator limit raises (SEC-011 option B.1). Administrators cannot raise a
// member's credit limit, the default credit limit or the sign-up grant by more
// than the dual-control threshold in one step; these commands can, inside a
// live break-glass session of the network (A3-04), with a reason, audited at
// platform and network scope.

func init() {
	extraCommands["credit-limit"] = cmdCreditLimit
	extraCommands["network-limits"] = cmdNetworkLimits
	extraUsage = append(extraUsage,
		"  credit-limit   operator: set a member's credit limit, for raises above the dual-control threshold (SEC-011); needs an open break-glass session",
		"  network-limits operator: raise the default credit limit or sign-up grant above the dual-control threshold (SEC-011); needs an open break-glass session")
}

func cmdCreditLimit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network, login, reason, expires, session, operator string
	var limit int64
	cfg, rest, code, done := resolveFlags("credit-limit", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network slug")
		fs.StringVar(&login, "login", "", "login of the member")
		fs.Int64Var(&limit, "limit-minor", -1, "new credit limit in minor units (e.g. cents)")
		fs.StringVar(&expires, "expires", "", "optional end of the override, RFC 3339 (e.g. 2027-01-31T00:00:00Z)")
		fs.StringVar(&reason, "reason", "", "documented reason")
		fs.StringVar(&session, "session", "", "optional live break-glass session id (required when multiple sessions are open)")
		fs.StringVar(&operator, "operator", "", "optional operator label for audit attribution")
	})
	if done {
		return code
	}
	if !noExtraArgs("credit-limit", rest, stderr) { // an unquoted "-reason fraud suspected" would audit "fraud"
		return exitUsage
	}
	if network == "" || login == "" || reason == "" || limit < 0 {
		fmt.Fprintln(stderr, "circula: credit-limit: -network, -login, -limit-minor and -reason are required")
		return exitUsage
	}
	in := service.OperatorCreditLimitInput{Network: network, SessionID: session, Login: login, Limit: limit, Reason: reason}
	if expires != "" {
		at, err := time.Parse(time.RFC3339, expires)
		if err != nil {
			fmt.Fprintf(stderr, "circula: credit-limit: -expires: %v\n", err)
			return exitUsage
		}
		in.ExpiresAt = &at
	}
	return runOperator(ctx, cfg, "credit-limit", stderr, func(ctx context.Context, svc *service.Service) error {
		if err := svc.OperatorSetCreditLimit(ctx, domain.OperatorActor("cli-credit-limit", operator), in); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "credit limit of %s in %s set to %d minor units\n", login, network, limit)
		return nil
	})
}

func cmdNetworkLimits(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network, reason, session, operator string
	var def, grant int64
	var confirm bool
	cfg, rest, code, done := resolveFlags("network-limits", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network slug")
		fs.Int64Var(&def, "default-limit-minor", -1, "new default credit limit in minor units")
		fs.Int64Var(&grant, "signup-grant-minor", -1, "new sign-up grant in minor units")
		fs.BoolVar(&confirm, "confirm-open-grant-risk", false, "confirm a sign-up grant in open join mode (SEC-032)")
		fs.StringVar(&reason, "reason", "", "documented reason")
		fs.StringVar(&session, "session", "", "optional live break-glass session id (required when multiple sessions are open)")
		fs.StringVar(&operator, "operator", "", "optional operator label for audit attribution")
	})
	if done {
		return code
	}
	if !noExtraArgs("network-limits", rest, stderr) {
		return exitUsage
	}
	if network == "" || reason == "" || (def < 0 && grant < 0) {
		fmt.Fprintln(stderr, "circula: network-limits: -network, -reason and -default-limit-minor or -signup-grant-minor are required")
		return exitUsage
	}
	in := service.OperatorNetworkLimitsInput{Network: network, SessionID: session, ConfirmOpenGrantRisk: confirm, Reason: reason}
	if def >= 0 {
		in.DefaultCreditLimit = &def
	}
	if grant >= 0 {
		in.SignupGrant = &grant
	}
	return runOperator(ctx, cfg, "network-limits", stderr, func(ctx context.Context, svc *service.Service) error {
		if err := svc.OperatorSetNetworkLimits(ctx, domain.OperatorActor("cli-network-limits", operator), in); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "limits of %s changed\n", network)
		return nil
	})
}

// runOperator opens the service under the writer lock for one operator command
// and reports a service refusal as a failure.
func runOperator(ctx context.Context, cfg *Config, name string, stderr io.Writer, fn func(context.Context, *service.Service) error) int {
	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, name, stderr)
	if release == nil {
		return code
	}
	defer release()
	if err := fn(ctx, svc); err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	return exitOK
}
