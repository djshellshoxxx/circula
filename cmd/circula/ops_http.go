package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
)

// opsServer wires the HTTP edge: request policy (ID, body limit, deadline),
// observability, the operational endpoints and the mounted API and UI.
type opsServer struct {
	cfg     *Config
	db      *sql.DB
	logger  *slog.Logger
	metrics *metrics
	ready   atomic.Bool  // set once serving starts, cleared on shutdown
	maint   *maintenance // nil disables maintenance mode (tests)
	frozen  func() int   // number of frozen networks; nil means none
}

// gated puts the maintenance gate in front of h (OPS-024).
func (o *opsServer) gated(h http.Handler, api bool) http.Handler {
	if o.maint == nil {
		return h
	}
	return o.maint.gate(h, api)
}

// routeOf maps a request path to a route template label. Only fixed templates
// are returned, so metric labels cannot carry identifiers from the path.
func routeOf(p string) string {
	switch {
	case strings.HasPrefix(p, "/api/"):
		return "/api/"
	case p == "/healthz", p == "/readyz", p == "/metrics":
		return p
	default:
		return "/"
	}
}

// routes assembles the handler tree. /api/ and / receive the API and UI with
// the request deadline; the operational endpoints do not.
func (o *opsServer) routes(api, web http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", o.bounded(o.gated(api, true)))
	mux.Handle("/", o.bounded(o.gated(web, false)))
	mux.HandleFunc("/healthz", o.healthz)
	mux.HandleFunc("/readyz", o.readyz)
	mux.HandleFunc("/metrics", o.metricsAccess(o.serveMetrics))
	return o.observe(mux)
}

// observe is the outermost middleware: panic recovery, request ID, body size
// limit, metrics and a structured access log. The log records the route
// template, never the raw path, query, headers or body.
func (o *opsServer) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := r.Header.Get("X-Request-Id")
		if !validRequestID(reqID) {
			reqID = newRequestID()
			r.Header.Set("X-Request-Id", reqID)
		}
		w.Header().Set("X-Request-Id", reqID)
		route := routeOf(r.URL.Path)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		r.Body = http.MaxBytesReader(rec, r.Body, o.cfg.MaxBodyBytes)
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				o.logger.Error("panic recovered", "request_id", reqID, "route", route, "stack", string(debug.Stack()))
				if !rec.wrote {
					http.Error(rec, "internal error", http.StatusInternalServerError)
				}
			}
			d := time.Since(start)
			o.metrics.observe(route, rec.status, d)
			level := slog.LevelInfo
			if route == "/healthz" || route == "/readyz" || route == "/metrics" {
				level = slog.LevelDebug
			}
			o.logger.Log(r.Context(), level, "request", "request_id", reqID, "method", r.Method,
				"route", route, "status", rec.status, "duration_ms", d.Milliseconds())
		}()
		next.ServeHTTP(rec, r)
	})
}

// bounded applies the request deadline to the context and the response write
// deadline. Streaming responses longer than the deadline are cut off; export
// routes use export-timeout when configured.
func (o *opsServer) bounded(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		timeout := o.requestTimeoutFor(r)
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout + 5*time.Second))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (o *opsServer) requestTimeoutFor(r *http.Request) time.Duration {
	if o.cfg == nil {
		return 0
	}
	if o.cfg.ExportTimeout > 0 && isExportRoute(r) {
		return o.cfg.ExportTimeout
	}
	return o.cfg.RequestTimeout
}

func isExportRoute(r *http.Request) bool {
	p := r.URL.Path
	switch r.Method {
	case http.MethodPost:
		if p == "/api/v1/exports" {
			return true
		}
		return strings.HasPrefix(p, "/n/") && (strings.HasSuffix(p, "/admin/exports") || strings.HasSuffix(p, "/export"))
	case http.MethodGet:
		return strings.HasPrefix(p, "/api/v1/exports/") && strings.HasSuffix(p, "/artefact")
	}
	return false
}

// healthz is the coarse liveness and database check (OPS-013). It reports the
// database reachability and whether the schema matches this binary. It never
// includes member, network, balance or configuration data.
func (o *opsServer) healthz(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r) {
		return
	}
	status, code := "ok", http.StatusOK
	if err := o.probeDB(r.Context()); err != nil {
		status, code = "unavailable", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status, "version": version})
}

// readyz reports whether the instance accepts traffic: started, not shutting
// down, database reachable and schema current.
func (o *opsServer) readyz(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r) {
		return
	}
	status, code := "ready", http.StatusOK
	if !o.ready.Load() || o.probeDB(r.Context()) != nil {
		status, code = "not-ready", http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]string{"status": status})
}

// probeDB pings the database and checks the schema version.
func (o *opsServer) probeDB(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := o.db.PingContext(ctx); err != nil {
		return err
	}
	cur, err := appliedSchemaVersion(ctx, o.db)
	if err != nil {
		return err
	}
	if cur != binarySchemaVersion() {
		return errSchemaMismatch
	}
	return nil
}

// forwardingHeaders are set by reverse proxies. /metrics refuses any request
// that carries one, because a proxy on the same host would otherwise present
// a loopback source address and publish the endpoint (SA-15).
var forwardingHeaders = []string{"X-Forwarded-For", "Forwarded", "X-Forwarded-Host", "X-Forwarded-Proto",
	"X-Forwarded-Port", "X-Real-Ip", "Via", "X-Original-Forwarded-For"}

// metricsAccess admits only clients from the configured internal ranges
// (OPS-013) that are not a proxy hop, and, when metrics-token is configured,
// only requests presenting it as a bearer token. The token is the control
// that does not depend on how a proxy is set up; configure it whenever a
// proxy runs on the same host.
func (o *opsServer) metricsAccess(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Every value counts: Header.Get returns only the first, and a client
		// can send an empty first line that a proxy (HAProxy "option
		// forwardfor") leaves in place while it appends its own.
		for _, h := range forwardingHeaders {
			for _, v := range r.Header.Values(h) {
				if v != "" {
					http.Error(w, "forbidden", http.StatusForbidden)
					return
				}
			}
		}
		if !o.internal(r.RemoteAddr) || o.fromTrustedProxy(r.RemoteAddr) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o.cfg.MetricsToken != "" {
			scheme, tok, found := strings.Cut(r.Header.Get("Authorization"), " ")
			want := sha256.Sum256([]byte(o.cfg.MetricsToken))
			got := sha256.Sum256([]byte(strings.TrimSpace(tok)))
			if !found || !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
				w.Header().Set("WWW-Authenticate", `Bearer realm="circula-metrics"`)
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}

// fromTrustedProxy reports whether the TCP peer is a configured reverse
// proxy: a proxy hop is never an internal scraper.
func (o *opsServer) fromTrustedProxy(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range o.cfg.TrustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (o *opsServer) internal(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range o.cfg.MetricsAllow {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (o *opsServer) serveMetrics(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r) {
		return
	}
	now := time.Now().UTC()
	cur, _ := appliedSchemaVersion(r.Context(), o.db)
	dyn := dynamicMetrics{
		version:    version,
		schemaCur:  cur,
		schemaPend: binarySchemaVersion() - cur,
		dbBytes:    fileSize(o.cfg.Database),
		walBytes:   fileSize(o.cfg.Database + "-wal"),
		now:        now,
	}
	if o.cfg != nil {
		if free, total, ok := diskSpace(o.cfg.Database); ok {
			dyn.disks = append(dyn.disks, diskUsage{mount: "database", freeBytes: free, totalBytes: total})
		}
		if free, total, ok := diskSpace(o.cfg.BackupDir); ok {
			dyn.disks = append(dyn.disks, diskUsage{mount: "backup", freeBytes: free, totalBytes: total})
		}
	}
	if o.maint != nil {
		dyn.maintenance, _ = o.maint.state()
	}
	if o.frozen != nil {
		dyn.frozen = o.frozen()
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	o.metrics.write(w, dyn)
}

func fileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func allowMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// requestIDPattern is the caller-supplied X-Request-Id the edge keeps. It is
// the form the JSON API and the UI accept (internal/api ridPattern,
// internal/web reqIDPattern): an id they would replace must be replaced here
// too, or the access log and the error "reference" disagree (SEC-020).
var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// validRequestID accepts a caller-supplied ID only in requestIDPattern form.
func validRequestID(id string) bool { return requestIDPattern.MatchString(id) }

func newRequestID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "req-unavailable"
	}
	return hex.EncodeToString(b)
}

// statusRecorder captures the status code and passes Flush and Unwrap through.
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wrote {
		s.status = code
		s.wrote = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.wrote = true
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
