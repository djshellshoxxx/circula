//go:build !unix

package main

import "log/slog"

func reloadLogLevelOnSIGHUP(*slog.LevelVar, string, *slog.Logger) func() {
	return func() {}
}
