package mail

import (
	"context"
	"strings"
	"testing"
	"time"
)

func msg(to string) Message {
	subject, body := Render("trade.proposed", "https://circula.example.org")
	return Message{To: to, Subject: subject, Body: body, MessageID: "circula.abc123", Date: time.Unix(1_700_000_000, 0)}
}

func mustNew(t *testing.T, c Config) *SMTP {
	t.Helper()
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSendOverStartTLS(t *testing.T) {
	srv := newFakeServer(t, false, true)
	cfg := srv.config()
	cfg.Username, cfg.Password = "user", "Zq81canary-password"
	if err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org")); err != nil {
		t.Fatal(err)
	}
	got := srv.got()
	if len(got) != 1 {
		t.Fatalf("messages = %d", len(got))
	}
	for _, want := range []string{"Message-ID: <circula.abc123@example.org>", "To: ana@example.org", "Subject: Circula: A trade needs your attention", "https://circula.example.org/"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("message lacks %q:\n%s", want, got[0])
		}
	}
	if srv.authSeen != 1 || !srv.authWasTLS[0] {
		t.Fatalf("AUTH must happen once and only inside TLS: seen=%d tls=%v", srv.authSeen, srv.authWasTLS)
	}
	for _, c := range srv.plainCmds {
		if strings.HasPrefix(strings.ToUpper(c), "AUTH") || strings.HasPrefix(strings.ToUpper(c), "MAIL") {
			t.Fatalf("command sent before TLS: %q", c)
		}
	}
}

func TestSendOverImplicitTLS(t *testing.T) {
	srv := newFakeServer(t, true, false)
	cfg := srv.config()
	cfg.Username, cfg.Password = "user", "Zq81canary-password"
	if err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org")); err != nil {
		t.Fatal(err)
	}
	if len(srv.got()) != 1 || srv.authSeen != 1 {
		t.Fatalf("messages=%d auth=%d", len(srv.got()), srv.authSeen)
	}
}

// STARTTLS refused: nothing is sent and no credential crosses the wire.
func TestStartTLSNotOfferedSendsNothing(t *testing.T) {
	srv := newFakeServer(t, false, false)
	cfg := srv.config()
	cfg.Username, cfg.Password = "user", "Zq81canary-password"
	err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org"))
	if Class(err) != ClassNoTLS || IsPermanent(err) {
		t.Fatalf("err = %v", err)
	}
	if len(srv.got()) != 0 || srv.authSeen != 0 {
		t.Fatalf("sent anyway: messages=%d auth=%d", len(srv.got()), srv.authSeen)
	}
	for _, c := range srv.plainCmds {
		u := strings.ToUpper(c)
		if strings.HasPrefix(u, "AUTH") || strings.HasPrefix(u, "MAIL") || strings.HasPrefix(u, "RCPT") || strings.Contains(c, "Zq81canary") {
			t.Fatalf("plaintext command: %q", c)
		}
	}
}

// A certificate the client does not trust is refused: verification cannot be
// switched off.
func TestUntrustedCertificateRefused(t *testing.T) {
	srv := newFakeServer(t, false, true)
	cfg := srv.config()
	cfg.RootCAs = nil // system roots: the test certificate is unknown
	err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org"))
	if Class(err) != ClassTLS {
		t.Fatalf("err = %v", err)
	}
	if len(srv.got()) != 0 {
		t.Fatal("message sent over an unverified connection")
	}
}

func TestPlainImplicitTLSAgainstPlainServerFails(t *testing.T) {
	srv := newFakeServer(t, false, true)
	cfg := srv.config()
	cfg.Mode = ModeTLS // the server speaks plaintext first
	if err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org")); Class(err) != ClassTLS {
		t.Fatalf("err = %v", err)
	}
}

func TestTemporaryAndPermanentClasses(t *testing.T) {
	srv := newFakeServer(t, false, true)
	srv.set(func(s *fakeServer) { s.rcptCode = "451 try later" })
	err := mustNew(t, srv.config()).Send(context.Background(), msg("ana@example.org"))
	if Class(err) != ClassTemporary || IsPermanent(err) {
		t.Fatalf("4xx: %v", err)
	}
	srv.set(func(s *fakeServer) { s.rcptCode = "550 no such user <ana@example.org>" })
	err = mustNew(t, srv.config()).Send(context.Background(), msg("ana@example.org"))
	if Class(err) != ClassPermanent || !IsPermanent(err) {
		t.Fatalf("5xx: %v", err)
	}
	if strings.Contains(err.Error(), "ana@example.org") || strings.Contains(err.Error(), "no such user") {
		t.Fatalf("server text leaked into the error: %v", err)
	}
	srv.set(func(s *fakeServer) { s.rcptCode = "250 ok" })
	srv.set(func(s *fakeServer) { s.dataCode = "554 rejected" })
	if err := mustNew(t, srv.config()).Send(context.Background(), msg("ana@example.org")); !IsPermanent(err) {
		t.Fatalf("data 5xx: %v", err)
	}
}

// A rejected login is a configuration fault: keep the mail.
func TestAuthFailureIsNotPermanent(t *testing.T) {
	srv := newFakeServer(t, false, true)
	srv.set(func(s *fakeServer) { s.authCode = "535 bad credentials" })
	cfg := srv.config()
	cfg.Username, cfg.Password = "user", "Zq81canary-password"
	err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org"))
	if Class(err) != ClassAuth || IsPermanent(err) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "Zq81canary") {
		t.Fatal("password in error")
	}
}

func TestConnectFailure(t *testing.T) {
	srv := newFakeServer(t, false, true)
	cfg := srv.config()
	_ = srv.ln.Close()
	err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org"))
	if Class(err) != ClassConnect || IsPermanent(err) {
		t.Fatalf("err = %v", err)
	}
}

// Header injection: CR, LF and NUL in an address, subject or message id are
// refused before anything is sent.
func TestHeaderInjectionRefused(t *testing.T) {
	srv := newFakeServer(t, false, true)
	s := mustNew(t, srv.config())
	for _, a := range []string{"a@example.org\r\nBcc: x@example.org", "a@example.org\nBcc: x@example.org", "a\x00@example.org", "Ana <a@example.org>", "a@example.org,b@example.org", "a b@example.org", ""} {
		m := msg(a)
		if err := s.Send(context.Background(), m); !IsPermanent(err) {
			t.Errorf("address %q accepted: %v", a, err)
		}
		if _, err := ValidateAddress(a); err == nil {
			t.Errorf("ValidateAddress(%q) accepted", a)
		}
	}
	m := msg("ana@example.org")
	m.Subject = "Hi\r\nBcc: x@example.org"
	if err := s.Send(context.Background(), m); !IsPermanent(err) {
		t.Errorf("subject with CRLF accepted: %v", err)
	}
	m = msg("ana@example.org")
	m.MessageID = "x>\r\nBcc: y"
	if err := s.Send(context.Background(), m); !IsPermanent(err) {
		t.Errorf("message id with CRLF accepted: %v", err)
	}
	if len(srv.got()) != 0 || srv.connections != 0 {
		t.Fatalf("something was sent or dialled: %d messages, %d connections", len(srv.got()), srv.connections)
	}
	for _, from := range []string{"a@example.org\r\nX: y", "Circula <c@example.org>", ""} {
		cfg := srv.config()
		cfg.From = from
		if _, err := New(cfg); err == nil {
			t.Errorf("From %q accepted", from)
		}
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	base := Config{Host: "smtp.example.org", Port: 587, From: "c@example.org"}
	for name, mod := range map[string]func(*Config){
		"mode":      func(c *Config) { c.Mode = "plain" },
		"host":      func(c *Config) { c.Host = "" },
		"port":      func(c *Config) { c.Port = 0 },
		"user-only": func(c *Config) { c.Username = "u" },
		"pass-only": func(c *Config) { c.Password = "p" },
		"user-crlf": func(c *Config) { c.Username, c.Password = "u\r\nx", "p" },
	} {
		c := base
		mod(&c)
		if _, err := New(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := New(base); err != nil {
		t.Fatal(err)
	}
}

// The body is the fixed catalogue text plus the sign-in link: it carries no
// balance, amount or identifier, whatever the kind.
func TestRenderIsFixedText(t *testing.T) {
	for _, k := range []string{"trade.accepted", "dispute.decided", "admin.adjustment", "account.limit_warning", "report.handled", "unknown.kind\r\nBcc: x", "Zq81canary"} {
		subject, body := Render(k, "https://circula.example.org/")
		if strings.ContainsAny(subject, "\r\n") {
			t.Errorf("subject for %q has a line break", k)
		}
		if strings.Contains(subject+body, "Zq81canary") || strings.Contains(subject+body, "Bcc") {
			t.Errorf("kind %q leaked into the text", k)
		}
		if !strings.Contains(body, "https://circula.example.org/\n") {
			t.Errorf("no link in body for %q", k)
		}
	}
}

// M1: a 5xx to MAIL FROM, a 530 or a refused greeting blames the
// configuration, not the message: never permanent.
func TestConfigRepliesAreNotPermanent(t *testing.T) {
	for name, set := range map[string]func(*fakeServer){
		"mail from 550":   func(s *fakeServer) { s.mailCode = "550 sender refused" },
		"mail from 530":   func(s *fakeServer) { s.mailCode = "530 authentication required" },
		"rcpt 530":        func(s *fakeServer) { s.rcptCode = "530 authentication required" },
		"greeting 554":    func(s *fakeServer) { s.greeting = "554 no service" },
		"rcpt 554 policy": nil,
	} {
		srv := newFakeServer(t, false, true)
		if set == nil {
			srv.set(func(s *fakeServer) { s.rcptCode = "554 mailbox refused" })
			err := mustNew(t, srv.config()).Send(context.Background(), msg("ana@example.org"))
			if !IsPermanent(err) {
				t.Errorf("%s: a 5xx to RCPT must be permanent: %v", name, err)
			}
			continue
		}
		srv.set(set)
		err := mustNew(t, srv.config()).Send(context.Background(), msg("ana@example.org"))
		if err == nil || IsPermanent(err) || Class(err) != ClassConfig {
			t.Errorf("%s: class %q permanent=%v err=%v", name, Class(err), IsPermanent(err), err)
		}
	}
}

// L6: a server that never ends a line cannot make the client read without
// bound or hang.
func TestEndlessServerLineIsCapped(t *testing.T) {
	srv := newFakeServer(t, false, true)
	srv.set(func(s *fakeServer) { s.flood = true })
	cfg := srv.config()
	cfg.Timeout = 20 * time.Second
	start := time.Now()
	err := mustNew(t, cfg).Send(context.Background(), msg("ana@example.org"))
	if err == nil || IsPermanent(err) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %v: read was not capped", time.Since(start))
	}
}
