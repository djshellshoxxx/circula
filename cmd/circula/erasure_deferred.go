package main

import (
	"context"
	"fmt"
	"io"
)

func init() {
	extraCommands["erasure"] = cmdErasure
	extraUsage = append(extraUsage, "  erasure process-deferred    run deferred erasures whose dispute is closed (SEC-018)")
}

const erasureUsage = "usage: circula erasure process-deferred [-database PATH ...]\n" +
	"  runs each deferred erasure again; those still blocked by a dispute stay deferred. Safe to repeat.\n"

// cmdErasure is the operator entry point for deferred erasure (SEC-018). It
// only runs ProcessDeferredErasures; no erasure is triggered by a dispute.
func cmdErasure(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "process-deferred" {
		fmt.Fprint(stderr, erasureUsage)
		return exitUsage
	}
	cfg, rest, code, done := resolveFlags("erasure process-deferred", args[1:], stderr, nil)
	if done {
		return code
	}
	if !noExtraArgs("erasure process-deferred", rest, stderr) {
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	svc, release, code := openOperatorService(ctx, cfg, "erasure process-deferred", stderr)
	if release == nil {
		return code
	}
	defer release()
	rep, err := svc.ProcessDeferredErasures(ctx)
	if rep != nil {
		fmt.Fprintf(stdout, "deferred erasures: %d processed, %d still blocked\n", rep.Processed, rep.Blocked)
	}
	if err != nil {
		fmt.Fprintf(stderr, "circula: erasure process-deferred: %v\n", err)
		return exitFailure
	}
	return exitOK
}
