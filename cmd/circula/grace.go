package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"
)

// shutdownRollbackDrain bounds how long shutdown waits after cancelling
// in-flight request contexts and closing connections for active handlers to
// unwind and complete SQLite ROLLBACK before the database is closed (ARC-016).
const shutdownRollbackDrain = 2 * time.Second

// graceFor is the shutdown grace period: the configured shutdown-grace or the
// 10 s default (ARC-016).
func graceFor(cfg *Config) time.Duration {
	if cfg != nil && cfg.ShutdownGrace > 0 {
		return cfg.ShutdownGrace
	}
	return shutdownGracePeriod
}

func isOpsProbePath(path string) bool {
	return path == "/healthz" || path == "/readyz" || path == "/metrics"
}

// serveHTTPWithGrace serves srv on ln until ctx is cancelled or Serve/ServeTLS
// fails, then drains or aborts in-flight requests under ARC-016:
//
//  1. Mark the server not ready and reject any newly arriving non-probe
//     requests with 503.
//  2. Call srv.Shutdown with the configured grace timeout so in-flight
//     postings can complete cleanly within grace.
//  3. If grace expires with requests still in flight, cancel the server's
//     BaseContext (aborting uncommitted SQLite writes into ROLLBACK), call
//     srv.Close to sever active client connections so no stalled handler can
//     deliver a late 2xx, and wait up to shutdownRollbackDrain for active
//     handlers to unwind before returning to caller teardown (st.Close).
func serveHTTPWithGrace(
	ctx context.Context,
	srv *http.Server,
	ln net.Listener,
	useTLS bool,
	grace time.Duration,
	logger *slog.Logger,
	setReady func(bool),
) error {
	if grace <= 0 {
		grace = shutdownGracePeriod
	}

	reqCtx, cancelReqs := context.WithCancel(context.Background())
	defer cancelReqs()

	var (
		mu           sync.Mutex
		shuttingDown bool
		active       int
		drained      chan struct{}
	)

	baseHandler := srv.Handler
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if shuttingDown {
			mu.Unlock()
			if isOpsProbePath(r.URL.Path) {
				baseHandler.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Connection", "close")
			http.Error(w, "server shutting down", http.StatusServiceUnavailable)
			return
		}
		active++
		mu.Unlock()
		defer func() {
			mu.Lock()
			active--
			if active == 0 && drained != nil {
				close(drained)
				drained = nil
			}
			mu.Unlock()
		}()
		baseHandler.ServeHTTP(w, r)
	})
	srv.BaseContext = func(net.Listener) context.Context { return reqCtx }

	if setReady != nil {
		setReady(true)
	}
	serveErr := make(chan error, 1)
	go func() {
		if useTLS {
			serveErr <- srv.ServeTLS(ln, "", "")
			return
		}
		serveErr <- srv.Serve(ln)
	}()

	var runErr error
	serveReturned := false
	select {
	case <-ctx.Done():
		if logger != nil {
			logger.Info("shutdown requested")
		}
	case err := <-serveErr:
		serveReturned = true
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = err
		}
	}

	mu.Lock()
	shuttingDown = true
	mu.Unlock()
	if setReady != nil {
		setReady(false)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if shutdownErr := srv.Shutdown(shutdownCtx); shutdownErr != nil {
		if logger != nil {
			logger.Error("shutdown grace period expired with in-flight requests; cancelling active requests and closing connections",
				"grace", grace, "error", shutdownErr)
		}
		cancelReqs()
		if closeErr := srv.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) && logger != nil {
			logger.Error("force-closing HTTP server after shutdown grace expired", "error", closeErr)
		}
		if runErr == nil {
			runErr = fmt.Errorf("shutdown: %w", shutdownErr)
		}
	}

	if !serveReturned {
		if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) && runErr == nil {
			runErr = err
		}
	}

	mu.Lock()
	var waitCh chan struct{}
	if active > 0 {
		waitCh = make(chan struct{})
		drained = waitCh
	}
	mu.Unlock()
	if waitCh != nil {
		timer := time.NewTimer(shutdownRollbackDrain)
		select {
		case <-waitCh:
			timer.Stop()
		case <-timer.C:
			if logger != nil {
				logger.Error("in-flight handlers did not finish unwinding within rollback drain window",
					"grace", grace, "rollback_drain", shutdownRollbackDrain)
			}
		}
	}

	return runErr
}
