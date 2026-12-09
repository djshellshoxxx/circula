package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func init() {
	extraCommands["break-glass"] = cmdBreakGlass
	extraUsage = append(extraUsage, "  break-glass open|confirm|close|list|grant-admin|operator   operator break-glass sessions, two-person (SEC-013); see docs/dev/break-glass.md")
}

// Secrets of the break-glass commands (DEC-014 two-person rule). Each is read
// from its environment variable or, when that is unset, from the next line of
// stdin, in the order the usage gives. Never from the command line, never
// printed back, never logged.
const (
	breakGlassPasswordEnv              = envPrefix + "BREAK_GLASS_PASSWORD"
	breakGlassCodeEnv                  = envPrefix + "BREAK_GLASS_CODE"
	breakGlassSponsorPasswordEnv       = envPrefix + "BREAK_GLASS_SPONSOR_PASSWORD"
	breakGlassSecondSponsorPasswordEnv = envPrefix + "BREAK_GLASS_SECOND_SPONSOR_PASSWORD"
)

const breakGlassUsage = `usage:
  circula break-glass open -network SLUG -reason TEXT -operator NAME -second-operator NAME [-ttl 4h]
      the session grants nothing until the second operator confirms it; prints a one-time confirmation code
      stdin or env: your password (` + breakGlassPasswordEnv + `)
  circula break-glass confirm -session ID -operator NAME
      run by the second operator, in their own shell session
      stdin or env, in this order: your password (` + breakGlassPasswordEnv + `), the code (` + breakGlassCodeEnv + `)
  circula break-glass close -session ID [-reason TEXT]
  circula break-glass list -network SLUG
  circula break-glass grant-admin -network SLUG -login LOGIN -reason TEXT
  circula break-glass operator add -name NAME [-sponsor NAME [-second-sponsor NAME]]
      sponsors: none for the first operator, the first for the second, two for every later one
      stdin or env, in this order: the new operator's password (` + breakGlassPasswordEnv + `),
      then each sponsor's (` + breakGlassSponsorPasswordEnv + `, ` + breakGlassSecondSponsorPasswordEnv + `)
  circula break-glass operator disable -name NAME -by NAME -reason TEXT
      stdin or env: the password of -by (` + breakGlassPasswordEnv + `)
  circula break-glass operator list
  (ttl is capped at 4h and counts from opening; the confirmation window is 15 minutes)
`

// secretReader reads each secret from its environment variable or the next
// stdin line. One buffered reader serves every line, so several secrets can
// be piped in order.
type secretReader struct {
	in *bufio.Reader
}

func (r *secretReader) next(env, what string) (string, error) {
	if v, ok := os.LookupEnv(env); ok && v != "" {
		return v, nil
	}
	if r.in == nil {
		r.in = bufio.NewReader(os.Stdin)
	}
	line, err := r.in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read %s from stdin: %w", what, err)
	}
	v := strings.TrimRight(line, "\r\n")
	if v == "" {
		return "", fmt.Errorf("no %s: set %s or give it on stdin", what, env)
	}
	return v, nil
}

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

type breakGlassFlags struct {
	network, reason, operator, second, session, login string
	name, sponsor, secondSponsor, by                  string
	ttl                                               time.Duration
}

// breakGlassCheck validates the flags of one subcommand; false means usage.
func breakGlassCheck(sub string, f *breakGlassFlags, stderr io.Writer) bool {
	need := func(msg string, ok bool) bool {
		if !ok {
			fmt.Fprintf(stderr, "circula: break-glass %s: %s\n", sub, msg)
		}
		return ok
	}
	switch sub {
	case "open":
		return need("-network, -reason, -operator and -second-operator are required",
			f.network != "" && f.reason != "" && f.operator != "" && f.second != "")
	case "confirm":
		return need("-session and -operator are required", f.session != "" && f.operator != "")
	case "close":
		return need("-session is required", f.session != "")
	case "list":
		return need("-network is required", f.network != "")
	case "grant-admin":
		return need("-network, -login and -reason are required", f.network != "" && f.login != "" && f.reason != "")
	case "operator add":
		return need("-name is required; -second-sponsor needs -sponsor", f.name != "" && (f.secondSponsor == "" || f.sponsor != ""))
	case "operator disable":
		return need("-name, -by and -reason are required", f.name != "" && f.by != "" && f.reason != "")
	case "operator list":
		return true
	}
	fmt.Fprint(stderr, breakGlassUsage)
	return false
}

func cmdBreakGlass(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, breakGlassUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	if sub == "operator" {
		if len(rest) == 0 {
			fmt.Fprint(stderr, breakGlassUsage)
			return exitUsage
		}
		sub, rest = "operator "+rest[0], rest[1:]
	}
	name := "break-glass " + sub
	var f breakGlassFlags
	cfg, extra, code, done := resolveFlags(name, rest, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&f.network, "network", "", "network slug")
		fs.StringVar(&f.reason, "reason", "", "documented reason")
		fs.StringVar(&f.operator, "operator", "", "registered name of the operator acting (open: you; confirm: you, the second operator)")
		fs.StringVar(&f.second, "second-operator", "", "registered name of the operator who must confirm the session (SEC-013); not you")
		fs.StringVar(&f.session, "session", "", "break-glass session id")
		fs.StringVar(&f.login, "login", "", "login of the member to receive a temporary admin role")
		fs.StringVar(&f.name, "name", "", "operator name (operator add, operator disable)")
		fs.StringVar(&f.sponsor, "sponsor", "", "registered operator approving an enrolment")
		fs.StringVar(&f.secondSponsor, "second-sponsor", "", "second registered operator approving an enrolment")
		fs.StringVar(&f.by, "by", "", "registered operator disabling another (or themself)")
		fs.DurationVar(&f.ttl, "ttl", domain.BreakGlassDefaultTTL, "session length; at most 4h, longer values are reduced to 4h")
	})
	if done {
		return code
	}
	if !noExtraArgs(name, extra, stderr) {
		return exitUsage
	}
	if !breakGlassCheck(sub, &f, stderr) {
		return exitUsage
	}
	// Secrets are read before the database is touched.
	var sr secretReader
	var secrets []string
	want := map[string][][2]string{
		"open":             {{breakGlassPasswordEnv, "password"}},
		"confirm":          {{breakGlassPasswordEnv, "password"}, {breakGlassCodeEnv, "confirmation code"}},
		"operator disable": {{breakGlassPasswordEnv, "password of -by"}},
	}[sub]
	if sub == "operator add" {
		want = [][2]string{{breakGlassPasswordEnv, "password of the new operator"}}
		if f.sponsor != "" {
			want = append(want, [2]string{breakGlassSponsorPasswordEnv, "password of -sponsor"})
		}
		if f.secondSponsor != "" {
			want = append(want, [2]string{breakGlassSecondSponsorPasswordEnv, "password of -second-sponsor"})
		}
	}
	for _, w := range want {
		v, err := sr.next(w[0], w[1])
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitUsage
		}
		secrets = append(secrets, v)
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, name, stderr)
	if release == nil {
		return code
	}
	defer release()
	actor := domain.SystemActor("cli-break-glass")
	if err := runBreakGlass(ctx, svc, actor, sub, &f, secrets, stdout); err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	return exitOK
}

func runBreakGlass(ctx context.Context, svc *service.Service, actor domain.Actor, sub string, f *breakGlassFlags, secrets []string, stdout io.Writer) error {
	switch sub {
	case "open":
		b, code, err := svc.OpenBreakGlass(ctx, actor, service.OpenBreakGlassInput{Network: f.network, Operator: f.operator,
			Password: secrets[0], SecondOperator: f.second, Reason: f.reason, TTL: f.ttl})
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "break-glass session %s requested for %s; it grants nothing until %s confirms it\n", b.ID, b.NetworkID, b.SecondOperator)
		fmt.Fprintf(stdout, "confirmation code (shown once; give it only to %s): %s\n", b.SecondOperator, code)
		fmt.Fprintf(stdout, "confirm by %s; expires %s\n", b.ConfirmBy.Format(time.RFC3339), b.ExpiresAt.Format(time.RFC3339))
		fmt.Fprintf(stdout, "%s runs: circula break-glass confirm -session %s -operator %q\n", b.SecondOperator, b.ID, b.SecondOperator)
	case "confirm":
		b, err := svc.ConfirmBreakGlass(ctx, actor, service.ConfirmBreakGlassInput{SessionID: f.session, Operator: f.operator,
			Password: secrets[0], Code: secrets[1]})
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "break-glass session %s confirmed by %s; live until %s\n", b.ID, b.SecondOperator, b.ExpiresAt.Format(time.RFC3339))
	case "close":
		b, err := svc.CloseBreakGlass(ctx, actor, f.session, f.reason)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "break-glass session %s closed\n", b.ID)
	case "list":
		bs, err := svc.ListBreakGlassOperator(ctx, actor, f.network, service.Page{Limit: 200})
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATUS\tOPERATOR\tSECOND OPERATOR\tOPENED\tCONFIRMED\tEXPIRES\tREASON")
		for _, b := range bs {
			second := b.SecondOperator
			if second == "" {
				second = "-" // opened before the second operator was recorded
			}
			confirmed := "-"
			if b.ConfirmedAt != nil {
				confirmed = b.ConfirmedAt.Format(time.RFC3339)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", b.ID, b.Status(now), b.OperatorLabel, second,
				b.OpenedAt.Format(time.RFC3339), confirmed, b.ExpiresAt.Format(time.RFC3339), b.Reason)
		}
		return tw.Flush()
	case "grant-admin":
		b, err := svc.GrantBreakGlassAdmin(ctx, actor, service.GrantBreakGlassInput{Network: f.network, Login: f.login, Reason: f.reason})
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "%s holds the admin role in %s until %s (session %s)\n", f.login, f.network, b.ExpiresAt.Format(time.RFC3339), b.ID)
	case "operator add":
		in := service.EnrollOperatorInput{Name: f.name, Password: secrets[0]}
		for i, sp := range []string{f.sponsor, f.secondSponsor} {
			if sp != "" {
				in.Sponsors = append(in.Sponsors, service.OperatorCredential{Name: sp, Password: secrets[1+i]})
			}
		}
		o, err := svc.EnrollPlatformOperator(ctx, actor, in)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "platform operator %q enrolled (%s)\n", o.Name, o.ID)
	case "operator disable":
		o, err := svc.DisablePlatformOperator(ctx, actor, f.name, service.OperatorCredential{Name: f.by, Password: secrets[0]}, f.reason)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "platform operator %q disabled\n", o.Name)
	case "operator list":
		ops, err := svc.ListPlatformOperators(ctx, actor)
		if err != nil {
			return err
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSTATUS\tENROLLED\tDISABLED")
		for _, o := range ops {
			disabled := "-"
			if o.DisabledAt != nil {
				disabled = o.DisabledAt.Format(time.RFC3339)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", o.Name, o.Status, o.CreatedAt.Format(time.RFC3339), disabled)
		}
		return tw.Flush()
	}
	return nil
}
