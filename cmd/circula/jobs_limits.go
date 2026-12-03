package main

import (
	"context"
	"errors"
)

// purgeAndWarn is the hourly maintenance job: it purges expired rows (SA-12),
// sends credit-limit warnings (UX-012) and raises activity signals (SEC-026).
// Every step always runs; a failure in one does not skip the others, and all
// errors are reported.
func (j *jobRunner) purgeAndWarn(ctx context.Context) error {
	// GOV-012: record sign-in activity before purge deletes idle sessions.
	ierr := j.inactivity(ctx)
	perr := j.purge(ctx)
	n, werr := j.svc.RunLimitWarnings(ctx)
	if werr == nil && n > 0 {
		j.logger.Info("limit warnings sent", "count", n)
	}
	serr := j.signals(ctx)
	return errors.Join(ierr, perr, werr, serr)
}

// signals raises velocity and reciprocal-trade signals for administrators and
// dispute reviewers (SEC-026). It runs here, after trades have committed, and
// never inside a trade's unit of work, so a signal can never block a trade.
func (j *jobRunner) signals(ctx context.Context) error {
	n, err := j.svc.RunActivitySignals(ctx)
	if err == nil && n > 0 {
		j.logger.Info("activity signals raised", "count", n)
	}
	return err
}

// inactivity flags members under each network's inactivity rule (GOV-012).
func (j *jobRunner) inactivity(ctx context.Context) error {
	n, err := j.svc.RunInactivityRule(ctx)
	if err == nil && n > 0 {
		j.logger.Info("members flagged inactive", "count", n)
	}
	return err
}
