package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/djshellshoxxx/circula/internal/domain"
)

func splitSessionIDs(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// cmdResetPassword is the operator's account recovery (SEC-008): it sets a
// random temporary password for --login, ends every session, API token and
// recovery code of that person, forces a password change at the next sign-in
// and records an audit event as the system actor with the mandatory reason.
// The temporary password goes to stdout exactly once and is never logged.
func cmdResetPassword(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var login, reason, session, operator string
	cfg, rest, code, done := resolveFlags("reset-password", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&login, "login", "", "login of the person whose password is reset (required)")
		fs.StringVar(&reason, "reason", "", "why the reset is done, recorded in the audit log (required)")
		fs.StringVar(&session, "session", "", "optional comma-separated live break-glass session id(s) for administered networks")
		fs.StringVar(&operator, "operator", "", "optional operator label for audit attribution")
	})
	if done {
		return code
	}
	if !noExtraArgs("reset-password", rest, stderr) {
		return exitUsage
	}
	if login == "" || reason == "" {
		fmt.Fprintln(stderr, "usage: circula reset-password -login <login> -reason <text> [-session <id[,id...]>] [-operator <name>]")
		fmt.Fprintln(stderr, "circula: reset-password: -login and -reason are required")
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	// Writes: refuse while `serve` (or another command) holds the database.
	lock, err := acquireLock(lockPath(cfg.Database))
	if err != nil {
		return reportLockError(stderr, err, cfg.Database)
	}
	defer func() { _ = lock.Release() }()
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: reset-password: %v\n", err)
		return exitFailure
	}
	defer cleanupSvc()
	defer func() { _ = st.Close() }()
	temp, err := svc.OperatorResetPasswordWithSessions(ctx, domain.OperatorActor("cli-reset-password", operator), login, reason, splitSessionIDs(session)...)
	if err != nil {
		fmt.Fprintf(stderr, "circula: reset-password: %v\n", err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "temporary password for %s (shown once; the person must change it at next sign-in):\n%s\n", login, temp)
	return exitOK
}
