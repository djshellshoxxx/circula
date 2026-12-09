//go:build unix

package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
)

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("log-level %q must be debug, info, warn or error", raw)
	}
}

// reloadLogLevel re-reads log-level from configPath (when non-empty) or
// CIRCULA_LOG_LEVEL (env overrides file, matching Resolve precedence). Invalid
// values log an error and keep the previous level unchanged.
func reloadLogLevel(lv *slog.LevelVar, configPath string, lookup lookupEnv, logger *slog.Logger) {
	if lv == nil {
		return
	}
	raw := ""
	source := ""
	if configPath != "" {
		vals, err := readConfigFile(configPath)
		if err != nil {
			logger.Error("log-level reload failed; keeping the previous level", "error", err)
			return
		}
		if v, ok := vals["log-level"]; ok && v != "" {
			raw = v
			source = "file"
		} else {
			raw = "info"
			source = "default"
		}
	}
	if v, ok := lookup(envName("log-level")); ok && v != "" {
		raw = v
		source = "env"
	}
	if raw == "" {
		return
	}
	next, err := parseLogLevel(raw)
	if err != nil {
		logger.Error("log-level reload failed; keeping the previous level", "source", source, "error", err)
		return
	}
	prev := lv.Level()
	lv.Set(next)
	logger.Info("log level reloaded", "previous", prev.String(), "level", next.String(), "source", source)
}

// reloadLogLevelOnSIGHUP updates lv on every SIGHUP until the returned stop is called.
func reloadLogLevelOnSIGHUP(lv *slog.LevelVar, configPath string, logger *slog.Logger) (stop func()) {
	if lv == nil {
		return func() {}
	}
	ch := make(chan os.Signal, 1)
	done := make(chan struct{})
	var wg sync.WaitGroup
	signal.Notify(ch, syscall.SIGHUP)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ch:
				reloadLogLevel(lv, configPath, os.LookupEnv, logger)
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
		wg.Wait()
	}
}
