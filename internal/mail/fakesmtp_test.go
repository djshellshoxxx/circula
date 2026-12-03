package mail

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer is a small SMTP server for tests. Its certificate is generated
// at run time; clients trust it only through Config.RootCAs.
type fakeServer struct {
	t        *testing.T
	ln       net.Listener
	cert     tls.Certificate
	pool     *x509.CertPool
	implicit bool // implicit TLS
	offerTLS bool // advertise STARTTLS (explicit mode)
	rcptCode string
	dataCode string
	authCode string
	mailCode string // reply to MAIL FROM; default 250
	greeting string // default 220
	flood    bool   // send an endless unterminated line after connecting

	mu          sync.Mutex
	messages    []string
	plainCmds   []string // commands seen before the connection was encrypted
	authSeen    int
	authWasTLS  []bool
	connections int
}

func newFakeServer(t *testing.T, implicit, offerTLS bool) *fakeServer {
	t.Helper()
	cert, pool := testCert(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{t: t, ln: ln, cert: cert, pool: pool, implicit: implicit, offerTLS: offerTLS,
		rcptCode: "250 ok", dataCode: "250 queued", authCode: "235 ok", mailCode: "250 ok", greeting: "220 fake ESMTP"}
	t.Cleanup(func() { _ = ln.Close() })
	go s.serve()
	return s
}

func testCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	_ = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func (s *fakeServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeServer) config() Config {
	mode := ModeStartTLS
	if s.implicit {
		mode = ModeTLS
	}
	return Config{Host: "127.0.0.1", Port: s.port(), Mode: mode, From: "circula@example.org",
		Timeout: 5 * time.Second, RootCAs: s.pool}
}

func (s *fakeServer) set(f func(*fakeServer)) { s.mu.Lock(); f(s); s.mu.Unlock() }

func (s *fakeServer) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.connections++
		s.mu.Unlock()
		go s.handle(c)
	}
}

func (s *fakeServer) handle(raw net.Conn) {
	defer func() { _ = raw.Close() }()
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	var conn net.Conn = raw //nolint:staticcheck // interface needed: reassigned to a TLS conn
	encrypted := false
	if s.implicit {
		conn = tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12})
		encrypted = true
	}
	r := bufio.NewReader(conn)
	say := func(l string) { _, _ = fmt.Fprintf(conn, "%s\r\n", l) }
	s.mu.Lock()
	flood, greeting, rcptCode, dataCode, authCode, mailCode := s.flood, s.greeting, s.rcptCode, s.dataCode, s.authCode, s.mailCode
	s.mu.Unlock()
	if flood {
		chunk := []byte(strings.Repeat("a", 4096))
		for {
			if _, err := conn.Write(chunk); err != nil {
				return
			}
		}
	}
	say(greeting)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if !encrypted {
			s.mu.Lock()
			s.plainCmds = append(s.plainCmds, line)
			s.mu.Unlock()
		}
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			say("250-fake")
			if s.offerTLS && !encrypted {
				say("250-STARTTLS")
			}
			say("250 AUTH PLAIN")
		case cmd == "STARTTLS":
			say("220 go ahead")
			conn = tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12})
			r = bufio.NewReader(conn)
			encrypted = true
		case strings.HasPrefix(cmd, "AUTH"):
			s.mu.Lock()
			s.authSeen++
			s.authWasTLS = append(s.authWasTLS, encrypted)
			s.mu.Unlock()
			say(authCode)
		case strings.HasPrefix(cmd, "MAIL"):
			say(mailCode)
		case strings.HasPrefix(cmd, "RCPT"):
			say(rcptCode)
		case cmd == "DATA":
			say("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			if strings.HasPrefix(dataCode, "250") {
				s.mu.Lock()
				s.messages = append(s.messages, b.String())
				s.mu.Unlock()
			}
			say(dataCode)
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *fakeServer) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.messages...)
}
