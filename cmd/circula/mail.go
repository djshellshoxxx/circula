package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"strconv"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/mail"
	"github.com/djshellshoxxx/circula/internal/service"
)

// E-mail delivery of notices (OPS-029). Off unless mail-enabled=true.

// mailSettingDefs are appended to settingDefs.
var mailSettingDefs = []settingDef{
	{key: "mail-enabled", def: "false", help: "send notices by e-mail through a durable queue (OPS-029); off by default; requires mail-host and mail-from and a TLS connection"},
	{key: "mail-host", help: "SMTP server host name; its certificate is verified against the system roots (no skip-verify option)"},
	{key: "mail-port", help: "SMTP server port (default: 587 for mail-tls=starttls, 465 for mail-tls=tls)"},
	{key: "mail-tls", def: "starttls", help: "starttls: upgrade with STARTTLS and refuse a server that does not offer it; tls: implicit TLS from the first byte. There is no plaintext mode"},
	{key: "mail-username", help: "SMTP login; sent only after TLS is established; set together with mail-password-file"},
	{key: "mail-password-file", help: "file holding the SMTP password (never an inline value, flag or environment variable); must not be readable by group or others"},
	{key: "mail-from", help: "sender address of notice mail (a plain address such as circula@example.org)"},
	{key: "mail-interval", def: "1m", help: "time between queue passes; 10s to 1h"},
}

func init() { settingDefs = append(settingDefs, mailSettingDefs...) }

// parseMailSettings fills the mail fields of cfg from the effective values.
func parseMailSettings(cfg *Config, get func(string) string, fail func(string, string, ...any)) {
	if b, err := strconv.ParseBool(get("mail-enabled")); err != nil {
		fail("mail-enabled", "must be true or false")
		return
	} else {
		cfg.MailEnabled = b
	}
	cfg.MailHost, cfg.MailUsername, cfg.MailFrom = get("mail-host"), get("mail-username"), get("mail-from")
	cfg.MailTLS = get("mail-tls")
	if cfg.MailTLS != mail.ModeStartTLS && cfg.MailTLS != mail.ModeTLS {
		fail("mail-tls", "must be starttls or tls; plaintext is not supported")
	}
	if v := get("mail-port"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			fail("mail-port", "must be a port number from 1 to 65535")
		}
		cfg.MailPort = n
	} else if cfg.MailTLS == mail.ModeTLS {
		cfg.MailPort = 465
	} else {
		cfg.MailPort = 587
	}
	cfg.MailInterval = parseDuration(get("mail-interval"), "mail-interval", fail, 10*time.Second, time.Hour)
	if !cfg.MailEnabled {
		return
	}
	if cfg.MailHost == "" {
		fail("mail-host", "required when mail-enabled=true")
	}
	if _, err := mail.ValidateAddress(cfg.MailFrom); err != nil {
		fail("mail-from", "required when mail-enabled=true, as a plain address such as circula@example.org")
	}
	if cfg.MailUsername != "" && get("mail-password-file") == "" {
		fail("mail-password-file", "required when mail-username is set")
	}
	if cfg.MailUsername == "" && get("mail-password-file") != "" {
		fail("mail-username", "required when mail-password-file is set")
	}
}

// loadMailPassword reads the SMTP password file. Unlike the 16-character
// secrets, an SMTP password has whatever length the provider issued.
func loadMailPassword(cfg *Config, vals map[string]resolved) error {
	file := vals["mail-password-file"].value
	if file == "" {
		return nil
	}
	v, err := readSecretFile(file)
	if err != nil {
		return &settingError{key: "mail-password-file", msg: err.Error()}
	}
	if v == "" {
		return &settingError{key: "mail-password-file", msg: "file is empty"}
	}
	cfg.MailPassword = v
	return nil
}

// newMailSender builds the SMTP sender from cfg.
func newMailSender(cfg *Config) (mail.Sender, error) {
	return mail.New(mail.Config{Host: cfg.MailHost, Port: cfg.MailPort, Mode: cfg.MailTLS,
		Username: cfg.MailUsername, Password: cfg.MailPassword, From: cfg.MailFrom})
}

// mailJobs is the queue worker row of the job table; empty while mail is off.
func (j *jobRunner) mailJobs() []periodicJob {
	if j.cfg == nil || !j.cfg.MailEnabled {
		return nil
	}
	sender, err := newMailSender(j.cfg)
	if err != nil { // config validation makes this unreachable; never send unchecked
		j.logger.Error("notice mail disabled: invalid mail settings")
		return nil
	}
	return []periodicJob{{"mail", j.cfg.MailInterval, j.mailJob(sender)}}
}

// mailJob sends one bounded batch of queued notices (OPS-029). It logs counts
// and fixed error classes only, never an address, a body or a credential.
func (j *jobRunner) mailJob(sender mail.Sender) func(context.Context) error {
	opts := service.OutboxOptions{Sender: sender, BaseURL: j.cfg.PublicBaseURL, Jitter: randInt63n,
		OnEvent: j.metrics.mailEvent}
	return func(ctx context.Context) error {
		rep, err := j.svc.RunOutbox(ctx, opts)
		if rep.Infra != "" {
			j.logger.Warn("notice mail paused: the mail server or its settings are failing; queued mail is kept", "class", rep.Infra)
		}
		if rep.Dead > 0 {
			j.logger.Error("notice mail could not be delivered and is flagged for the operator; run `circula mail status`", "dead", rep.Dead)
		}
		if rep.Sent+rep.Retried+rep.Dead > 0 {
			j.logger.Info("notice mail pass", slog.Int("sent", rep.Sent), slog.Int("retry", rep.Retried), slog.Int("dead", rep.Dead))
		}
		return err
	}
}

// randInt63n returns a uniform value in [0,n) from the system source; n > 0.
func randInt63n(n int64) int64 {
	if n <= 0 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(n))
	if err != nil {
		return n / 2
	}
	return v.Int64()
}

// cmdMail is the operator's view of notice mail: set or clear the address a
// person is notified at and read the queue counts.
//
//	circula mail set-address -login X -address a@example.org
//	circula mail clear-address -login X
//	circula mail status
func cmdMail(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: circula mail set-address|clear-address|status [flags]")
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	var login, address string
	cfg, _, code, done := resolveFlags("mail "+sub, rest, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&login, "login", "", "login of the person (set-address, clear-address)")
		fs.StringVar(&address, "address", "", "address to notify (set-address)")
	})
	if done {
		return code
	}
	switch sub {
	case "set-address":
		if login == "" || address == "" {
			fmt.Fprintln(stderr, "circula: mail set-address: -login and -address are required")
			return exitUsage
		}
	case "clear-address":
		if login == "" {
			fmt.Fprintln(stderr, "circula: mail clear-address: -login is required")
			return exitUsage
		}
	case "status":
	default:
		fmt.Fprintf(stderr, "circula: mail: unknown subcommand %q\n", sub)
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	// status only reads (a View), so it must work while `serve` holds the
	// database; the writing subcommands take the exclusive lock as usual.
	if sub != "status" {
		lock, err := acquireLock(lockPath(cfg.Database))
		if err != nil {
			return reportLockError(stderr, err, cfg.Database)
		}
		defer func() { _ = lock.Release() }()
	}
	st, svc, cleanupSvc, err := openDatabase(ctx, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "circula: mail %s: %v\n", sub, err)
		return exitFailure
	}
	defer func() { cleanupSvc(); _ = st.Close() }()
	actor := domain.SystemActor("cli-mail")
	switch sub {
	case "set-address":
		err = svc.OperatorSetMailAddress(ctx, actor, login, address)
		if err == nil {
			fmt.Fprintf(stdout, "notices for %s are now also sent by e-mail (when mail-enabled=true)\n", login)
		}
	case "clear-address":
		err = svc.OperatorClearMailAddress(ctx, actor, login)
		if err == nil {
			fmt.Fprintf(stdout, "address of %s removed; its unsent mail is deleted\n", login)
		}
	case "status":
		var c map[string]int
		if c, err = svc.MailQueueStatus(ctx, actor); err == nil {
			fmt.Fprintf(stdout, "mail-enabled = %t\npending = %d\nsent = %d\ndead = %d\n", cfg.MailEnabled, c["pending"], c["sent"], c["dead"])
			if c["dead"] > 0 {
				fmt.Fprintln(stdout, "dead mail could not be delivered; see docs/ops/mail.md")
			}
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "circula: mail %s: %v\n", sub, err)
		return exitFailure
	}
	return exitOK
}
