// Package web serves the server-rendered HTML UI (docs/specs/08-ux-accessibility.md).
// It translates HTTP forms into service calls and holds no business rules.
package web

import (
	"crypto/rand"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/httpx"
	"github.com/djshellshoxxx/circula/internal/logx"
	"github.com/djshellshoxxx/circula/internal/service"
)

//go:embed templates/*.html static/*
var assets embed.FS

// Options tunes the handler. The zero value is safe for production.
type Options struct {
	// SetupSecret, when non-empty, must be entered to create a network
	// (FR-002 bootstrap) and stops working after the first network it
	// created, durably (survives restarts until `circula setup-reset`, SEC-028). Empty: any signed-in person may create a network.
	SetupSecret string
	// Edge carries the Secure-cookie, HSTS and trusted-proxy policy shared with
	// the JSON API. The zero value trusts no forwarding header.
	Edge httpx.Edge
	// PublicBaseURL, when set, is the origin used in invitation links and the
	// only Origin accepted for form posts (CSRF defence behind proxies that
	// rewrite Host).
	PublicBaseURL string
	// SessionIdle and SessionMax mirror the service's session lifetimes; they
	// only drive the expiry warning (UX-030). Zero disables the warning.
	SessionIdle, SessionMax time.Duration
	// CSRFKey is the HMAC key for form tokens; random per process when nil.
	CSRFKey []byte
	// Clock is used only to label invitations as expired; default wall clock.
	Clock domain.Clock
	// Logger receives the application log (SEC-020); default slog.Default().
	// It is always wrapped by logx, which redacts credentials and escapes
	// control characters.
	Logger *slog.Logger
	// Limits tunes the in-process rate limits (SEC-006). Zero fields keep the
	// built-in defaults.
	Limits Limits
	// Optional application bridges wired by the composition root (cmd/circula/serve.go).
	// Nil values degrade cleanly so existing unit tests and minimal harnesses work unchanged.
	Econ     EconWebBridge
	Privacy  PrivacyWebBridge
	State    StateWebBridge
	Recovery RecoveryWebBridge
}

// Limit is one fixed-window rate limit: at most Max events per Window for
// one key. A zero Max or Window selects the built-in default.
type Limit struct {
	Max    int
	Window time.Duration
}

// Limits are the HTML adapter's rate limits (SEC-006), operator-configurable
// through `circula serve` settings (docs/ops/configuration.md). They add to
// the service's per-login throttle, which is not configurable here.
type Limits struct {
	SigninAddress Limit // failed sign-ins, recovery and second-factor attempts per client address; default 20 per minute
	SigninAccount Limit // failed sign-ins and recoveries per client address and login; default 5 per minute
	PasswordCheck Limit // wrong current passwords and second-factor codes of a signed-in person; default 5 per 10 minutes
	Register      Limit // account creations per client address; default 10 per minute
	Setup         Limit // wrong setup secrets per client address; default 10 per 10 minutes
	Join          Limit // join requests on a network's join page, per person and per address; default 10 per 10 minutes (invitation acceptance is not counted here)
}

// DefaultLimits are the limits used for zero fields of Options.Limits.
var DefaultLimits = Limits{
	SigninAddress: Limit{20, time.Minute}, SigninAccount: Limit{5, time.Minute},
	PasswordCheck: Limit{5, 10 * time.Minute}, Register: Limit{10, time.Minute},
	Setup: Limit{10, 10 * time.Minute}, Join: Limit{10, 10 * time.Minute},
}

// limiterFor builds the limiter for l, falling back to def.
func limiterFor(l, def Limit) *limiter {
	if l.Max <= 0 || l.Window < time.Second {
		l = def
	}
	return newLimiter(l.Max, int(l.Window/time.Second))
}

type server struct {
	svc   *service.Service
	opts  Options
	log   *slog.Logger
	key   []byte
	pages map[string]*pageTemplate
	csrf  httpx.CSRF
	// Failure counters: per client address, per client+login, and per signed-in
	// person for password-change guesses. reg and setup count every attempt.
	ipFail, acctFail, pwFail, reg, setup, join *limiter
	setupUsed                                  atomic.Bool // in-process fast path; the durable flag is the service's (SEC-028)
	setupMu                                    sync.Mutex  // serialises check, create and mark so one secret creates one network
	mux                                        *http.ServeMux
}

// NewHandler returns the UI handler. Mount it at /.
func NewHandler(svc *service.Service) http.Handler { return NewHandlerWith(svc, Options{}) }

// NewHandlerWith is NewHandler with options.
func NewHandlerWith(svc *service.Service, opts Options) http.Handler {
	s := newServer(svc, opts)
	return s.wrap(s.mux)
}

func newServer(svc *service.Service, opts Options) *server {
	lim, def := opts.Limits, DefaultLimits
	s := &server{svc: svc, opts: opts, key: opts.CSRFKey, log: logx.New(opts.Logger),
		ipFail: limiterFor(lim.SigninAddress, def.SigninAddress), acctFail: limiterFor(lim.SigninAccount, def.SigninAccount),
		pwFail: limiterFor(lim.PasswordCheck, def.PasswordCheck), reg: limiterFor(lim.Register, def.Register),
		setup: limiterFor(lim.Setup, def.Setup), join: limiterFor(lim.Join, def.Join)}
	if len(s.key) == 0 {
		s.key = make([]byte, 32)
		if _, err := rand.Read(s.key); err != nil {
			panic("web: no randomness: " + err.Error())
		}
	}
	s.csrf = httpx.CSRF{Key: s.key}
	if s.opts.Clock == nil {
		s.opts.Clock = wallClock{}
	}
	s.pages = mustLoadTemplates()
	s.mux = http.NewServeMux()
	static, _ := fs.Sub(assets, "static")
	s.mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusNoContent)
	})
	s.mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	s.routes()
	return s
}

func (s *server) routes() {
	s.authRoutes()
	s.accountRoutes()
	s.homeRoutes()
	s.tradeRoutes()
	s.disputeRoutes()
	s.notifyRoutes()
	s.adminRoutes()
	for _, f := range extraRoutes {
		f(s)
	}
	s.mux.HandleFunc("/", s.notFoundOrRoot)
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }
