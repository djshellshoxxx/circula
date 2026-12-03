// Package mail sends notice e-mail over SMTP with the standard library only
// (OPS-029). It is deliberately small and strict:
//
//   - TLS is required: implicit TLS (ModeTLS) or STARTTLS (ModeStartTLS). A
//     server that does not offer STARTTLS is refused before any credential or
//     message is sent. There is no plaintext mode and no option to skip
//     certificate verification.
//   - Credentials are sent only on a connection that is already encrypted.
//   - Header values are never taken from member input: the subject and body
//     come from a fixed catalogue (catalog.go), addresses are validated and
//     any CR, LF or NUL is refused.
//   - Errors carry a fixed class only, never the server's reply text, the
//     address or the password, so a log line cannot leak them.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// TLS modes.
const (
	ModeStartTLS = "starttls"
	ModeTLS      = "tls"
)

// Error classes recorded in the outbox (a closed vocabulary, safe to log).
const (
	ClassConnect   = "connect"
	ClassTLS       = "tls"
	ClassNoTLS     = "starttls-unsupported"
	ClassAuth      = "auth"
	ClassTemporary = "temporary"
	ClassPermanent = "permanent"
	ClassProtocol  = "protocol"
	// ClassConfig is a reply that blames this installation (sender refused,
	// authentication required, greeting refused), not the message.
	ClassConfig = "config"
)

// maxServerBytes caps what one connection may send to us.
const maxServerBytes = 1 << 20

// Error is a send failure. Permanent failures are never retried.
type Error struct {
	Class     string
	Permanent bool
}

func (e *Error) Error() string { return "mail: " + e.Class }

// IsPermanent reports whether err is a failure that retrying cannot fix.
func IsPermanent(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Permanent
}

// Class returns the error class of err, or ClassProtocol when unknown.
func Class(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Class
	}
	return ClassProtocol
}

// Config configures a Sender.
type Config struct {
	Host     string
	Port     int
	Mode     string // ModeStartTLS or ModeTLS
	Username string // optional; Password is then required
	Password string
	From     string // bare address
	Hello    string // EHLO name; default "localhost"
	Timeout  time.Duration

	// RootCAs replaces the system pool. It exists for tests that run a local
	// server with a generated certificate; it can only add trust anchors,
	// verification itself cannot be switched off.
	RootCAs *x509.CertPool
}

// Message is one outgoing mail. Subject and Body must come from the catalogue.
type Message struct {
	To        string
	Subject   string
	Body      string
	MessageID string // local part; the domain of From is appended
	Date      time.Time
}

// Sender sends one message.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// SMTP is the net/smtp sender.
type SMTP struct{ cfg Config }

// New validates cfg and returns a sender.
func New(cfg Config) (*SMTP, error) {
	if cfg.Mode == "" {
		cfg.Mode = ModeStartTLS
	}
	if cfg.Mode != ModeStartTLS && cfg.Mode != ModeTLS {
		return nil, errors.New("mail: tls mode must be starttls or tls")
	}
	if cfg.Host == "" || strings.ContainsAny(cfg.Host, " \r\n\x00/") {
		return nil, errors.New("mail: invalid host")
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return nil, errors.New("mail: invalid port")
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, errors.New("mail: username and password go together")
	}
	if hasCtl(cfg.Username) || hasCtl(cfg.Hello) {
		return nil, errors.New("mail: control character in setting")
	}
	from, err := ValidateAddress(cfg.From)
	if err != nil {
		return nil, errors.New("mail: invalid from address")
	}
	cfg.From = from
	if cfg.Hello == "" {
		cfg.Hello = "localhost"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	return &SMTP{cfg: cfg}, nil
}

// Send delivers m. The whole exchange is bounded by the timeout and ctx.
func (s *SMTP) Send(ctx context.Context, m Message) error {
	to, err := ValidateAddress(m.To)
	if err != nil {
		return &Error{Class: ClassPermanent, Permanent: true}
	}
	if hasCtl(m.Subject) || m.MessageID == "" || hasCtl(m.MessageID) || strings.ContainsAny(m.MessageID, "<>@ ") {
		return &Error{Class: ClassPermanent, Permanent: true}
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	if s.cfg.Username != "" {
		// Only reachable on an encrypted connection (connect enforces it).
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := c.Auth(auth); err != nil {
			return classify(err, stageAuth)
		}
	}
	if err := c.Mail(s.cfg.From); err != nil {
		return classify(err, stageMail)
	}
	if err := c.Rcpt(to); err != nil {
		return classify(err, stageMessage)
	}
	w, err := c.Data()
	if err != nil {
		return classify(err, stageMessage)
	}
	if _, err := w.Write(s.render(to, m)); err != nil {
		return classify(err, stageMessage)
	}
	if err := w.Close(); err != nil {
		return classify(err, stageMessage)
	}
	_ = c.Quit()
	return nil
}

func (s *SMTP) tlsConfig() *tls.Config {
	return &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12, RootCAs: s.cfg.RootCAs}
}

// connect returns a client whose connection is encrypted and verified.
func (s *SMTP) connect(ctx context.Context) (*smtp.Client, error) {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	d := net.Dialer{Timeout: s.cfg.Timeout}
	raw, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, &Error{Class: ClassConnect}
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	// A hostile or broken server cannot make us read without bound.
	var conn net.Conn = &limitConn{Conn: raw, left: maxServerBytes}
	if s.cfg.Mode == ModeTLS {
		tc := tls.Client(conn, s.tlsConfig())
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, &Error{Class: ClassTLS}
		}
		conn = tc
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return nil, classify(err, stageSession)
	}
	if err := c.Hello(s.cfg.Hello); err != nil {
		_ = c.Close()
		return nil, classify(err, stageSession)
	}
	if s.cfg.Mode == ModeStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			_ = c.Close()
			return nil, &Error{Class: ClassNoTLS}
		}
		if err := c.StartTLS(s.tlsConfig()); err != nil {
			_ = c.Close()
			return nil, &Error{Class: ClassTLS}
		}
	}
	if _, ok := c.TLSConnectionState(); !ok {
		_ = c.Close()
		return nil, &Error{Class: ClassNoTLS}
	}
	return c, nil
}

// Stages of the SMTP dialogue, for classifying replies.
const (
	stageSession = "session" // greeting, EHLO
	stageAuth    = "auth"
	stageMail    = "mail"    // MAIL FROM
	stageMessage = "message" // RCPT, DATA, end of data
)

// limitConn fails reads after a byte budget is spent.
type limitConn struct {
	net.Conn
	left int64
}

func (l *limitConn) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, errors.New("mail: server sent too much")
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.Conn.Read(p)
	l.left -= int64(n)
	return n, err
}

// classify maps an smtp error to a fixed class. 4xx is temporary. A 5xx to
// RCPT or DATA is a verdict on the message and permanent, except 530
// (authentication required), which blames the configuration. A 5xx anywhere
// else (greeting, MAIL FROM, login) is a configuration fault: class config
// or auth, never permanent, so the mail is kept. Anything that is not a
// reply is a transient protocol or network problem. The server's text is
// dropped.
func classify(err error, stage string) error {
	var te *textproto.Error
	if !errors.As(err, &te) {
		if stage == stageAuth {
			return &Error{Class: ClassAuth}
		}
		return &Error{Class: ClassProtocol}
	}
	switch {
	case stage == stageAuth:
		return &Error{Class: ClassAuth}
	case te.Code < 500:
		return &Error{Class: ClassTemporary}
	case te.Code == 530 || stage != stageMessage:
		return &Error{Class: ClassConfig}
	}
	return &Error{Class: ClassPermanent, Permanent: true}
}

func (s *SMTP) render(to string, m Message) []byte {
	date := m.Date
	if date.IsZero() {
		date = time.Now()
	}
	domain := s.cfg.From[strings.LastIndexByte(s.cfg.From, '@')+1:]
	var b bytes.Buffer
	h := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	h("From", s.cfg.From)
	h("To", to)
	h("Subject", m.Subject)
	h("Date", date.UTC().Format(time.RFC1123Z))
	h("Message-ID", "<"+m.MessageID+"@"+domain+">")
	h("MIME-Version", "1.0")
	h("Content-Type", "text/plain; charset=utf-8")
	h("Content-Transfer-Encoding", "8bit")
	h("Auto-Submitted", "auto-generated")
	b.WriteString("\r\n")
	b.WriteString(normaliseCRLF(m.Body))
	return b.Bytes()
}

func normaliseCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

func hasCtl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ValidateAddress accepts a bare addr-spec (local@domain) only: no display
// name, no angle brackets, no comments, no control characters, no whitespace.
// This keeps header and SMTP command injection out by construction.
func ValidateAddress(a string) (string, error) {
	if a == "" || len(a) > 254 || hasCtl(a) || strings.ContainsAny(a, " \t<>,;()\"\\[]:") {
		return "", errors.New("mail: invalid address")
	}
	at := strings.LastIndexByte(a, '@')
	if at < 1 || at > 64 || at == len(a)-1 {
		return "", errors.New("mail: invalid address")
	}
	dom := a[at+1:]
	if !strings.Contains(dom, ".") && dom != "localhost" {
		return "", errors.New("mail: invalid address")
	}
	for _, r := range a {
		if r > 0x7e {
			return "", errors.New("mail: invalid address")
		}
	}
	return a, nil
}
