// Command circula-verify-proto is a standalone, offline, zero-database
// verification CLI for Circula ledger snapshots, audit anchors, external
// checkpoint histories, best-effort audit mirrors, administrative transition
// evidence, and selective Merkle inclusion proofs.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

const (
	exitOK           = 0
	exitUsage        = 2
	exitVerifyFailed = 3

	maxInputBytes   int64 = 64 << 20 // 64 MiB
	maxKeyFileBytes int64 = 64 << 10 // 64 KiB
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(stderr)
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}

	sub := args[0]
	rest := args[1:]
	switch sub {
	case "snapshot":
		return runSnapshot(rest, stdout, stderr)
	case "anchor":
		return runAnchor(rest, stdout, stderr)
	case "histories":
		return runHistories(rest, stdout, stderr)
	case "mirror":
		return runMirror(rest, stdout, stderr)
	case "admin-transitions":
		return runAdminTransitions(rest, stdout, stderr)
	case "selective":
		return runSelective(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "circula-verify-proto: unknown subcommand %q\n", sub)
		printUsage(stderr)
		return exitUsage
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "usage: circula-verify-proto <subcommand> [flags] [file]")
	_, _ = fmt.Fprintln(w, "subcommands:")
	_, _ = fmt.Fprintln(w, "  snapshot           [-input <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  anchor             [-anchor <file>] [-events <file>] [-key-file <file>] [-db-id <id>] [<file>]")
	_, _ = fmt.Fprintln(w, "  histories          [-input <file>] [-events <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  mirror             [-mirror <file>] [-events <file>] [-checkpoints <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  admin-transitions  [-input <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  selective          [-input <file>] [<file>]")
}

func emitResult(stdout, stderr io.Writer, res *verifyevidence.VerificationResult) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(res); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto: encode result: %v\n", err)
		return exitUsage
	}
	if res.OK {
		return exitOK
	}
	return exitVerifyFailed
}

func resolveSinglePath(flagVal string, positional []string, sub string, stderr io.Writer) (string, bool) {
	if flagVal != "" && len(positional) > 0 {
		fmt.Fprintf(stderr, "circula-verify-proto %s: specify input via flag or positional argument, not both\n", sub)
		return "", false
	}
	if flagVal != "" {
		return flagVal, true
	}
	if len(positional) == 1 {
		return positional[0], true
	}
	fmt.Fprintf(stderr, "circula-verify-proto %s: exactly one input file path is required\n", sub)
	return "", false
}

func runSnapshot(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path to ledger snapshot JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*input, fs.Args(), "snapshot", stderr)
	if !ok {
		return exitUsage
	}
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto snapshot: %v\n", err)
		return exitUsage
	}
	var snap verifyevidence.LedgerSnapshot
	if err := decodeStrictJSON(raw, &snap); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto snapshot: decode %s: %v\n", filepath.Base(path), err)
		return exitUsage
	}
	return emitResult(stdout, stderr, verifyevidence.VerifySnapshot(snap))
}

func runAnchor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("anchor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	anchorPath := fs.String("anchor", "", "path to audit-anchor v2 JSON")
	eventsPath := fs.String("events", "", "optional path to audit events JSON")
	keyFile := fs.String("key-file", "", "optional path to HMAC key file")
	dbID := fs.String("db-id", "", "optional expected 16-hex database id")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*anchorPath, fs.Args(), "anchor", stderr)
	if !ok {
		return exitUsage
	}
	anchorRaw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto anchor: %v\n", err)
		return exitUsage
	}
	var key []byte
	if *keyFile != "" {
		rawKey, err := readBoundedRegularFile(*keyFile, maxKeyFileBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto anchor: key-file: %v\n", err)
			return exitUsage
		}
		key = bytes.TrimRight(rawKey, "\r\n")
		if len(key) == 0 {
			fmt.Fprintln(stderr, "circula-verify-proto anchor: key-file is empty")
			return exitUsage
		}
	}
	var events []verifyevidence.AuditEventSnapshot
	if *eventsPath != "" {
		events, err = loadAuditEventsFile(*eventsPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto anchor: events: %v\n", err)
			return exitUsage
		}
	}
	return emitResult(stdout, stderr, verifyevidence.VerifyAuditAnchorV2(anchorRaw, key, *dbID, events))
}

type historiesEnvelope struct {
	Observations []verifyevidence.CheckpointObservation `json:"observations"`
	AuditEvents  []verifyevidence.AuditEventSnapshot    `json:"audit_events,omitempty"`
}

func runHistories(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("histories", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path to checkpoint observations JSON")
	eventsPath := fs.String("events", "", "optional path to audit events JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*input, fs.Args(), "histories", stderr)
	if !ok {
		return exitUsage
	}
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto histories: %v\n", err)
		return exitUsage
	}

	var observations []verifyevidence.CheckpointObservation
	var events []verifyevidence.AuditEventSnapshot
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := decodeStrictJSON(trimmed, &observations); err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto histories: decode %s: %v\n", filepath.Base(path), err)
			return exitUsage
		}
	} else {
		var env historiesEnvelope
		if err := decodeStrictJSON(trimmed, &env); err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto histories: decode %s: %v\n", filepath.Base(path), err)
			return exitUsage
		}
		observations = env.Observations
		events = env.AuditEvents
	}
	if *eventsPath != "" {
		extra, err := loadAuditEventsFile(*eventsPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto histories: events: %v\n", err)
			return exitUsage
		}
		events = append(events, extra...)
	}
	if len(events) > 0 {
		return emitResult(stdout, stderr, verifyevidence.DetectInconsistentHistoriesWithChain(observations, events, nil))
	}
	return emitResult(stdout, stderr, verifyevidence.DetectInconsistentHistories(observations, nil))
}

func runMirror(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mirror", flag.ContinueOnError)
	fs.SetOutput(stderr)
	mirrorPath := fs.String("mirror", "", "path to auditMirror JSONL file")
	eventsPath := fs.String("events", "", "optional path to expected audit events JSON")
	cpPath := fs.String("checkpoints", "", "optional path to checkpoint observations JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*mirrorPath, fs.Args(), "mirror", stderr)
	if !ok {
		return exitUsage
	}
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto mirror: %v\n", err)
		return exitUsage
	}
	rawLines := bytes.Split(raw, []byte("\n"))
	var events []verifyevidence.AuditEventSnapshot
	if *eventsPath != "" {
		events, err = loadAuditEventsFile(*eventsPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto mirror: events: %v\n", err)
			return exitUsage
		}
	}
	var checkpoints []verifyevidence.CheckpointObservation
	if *cpPath != "" {
		cpRaw, err := readBoundedRegularFile(*cpPath, maxInputBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto mirror: checkpoints: %v\n", err)
			return exitUsage
		}
		if err := decodeStrictJSON(cpRaw, &checkpoints); err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto mirror: checkpoints decode: %v\n", err)
			return exitUsage
		}
	}
	return emitResult(stdout, stderr, verifyevidence.VerifyMirrorConsistency(rawLines, events, checkpoints))
}

func runAdminTransitions(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("admin-transitions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path to admin transition evidence JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*input, fs.Args(), "admin-transitions", stderr)
	if !ok {
		return exitUsage
	}
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto admin-transitions: %v\n", err)
		return exitUsage
	}
	var ev verifyevidence.AdminTransitionEvidence
	if err := decodeStrictJSON(raw, &ev); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto admin-transitions: decode %s: %v\n", filepath.Base(path), err)
		return exitUsage
	}
	return emitResult(stdout, stderr, verifyevidence.VerifyAdminTransitions(ev))
}

func runSelective(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("selective", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path to selective inclusion bundle JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*input, fs.Args(), "selective", stderr)
	if !ok {
		return exitUsage
	}
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto selective: %v\n", err)
		return exitUsage
	}
	var bundle verifyevidence.SelectiveInclusionBundle
	if err := decodeStrictJSON(raw, &bundle); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto selective: decode %s: %v\n", filepath.Base(path), err)
		return exitUsage
	}
	return emitResult(stdout, stderr, verifyevidence.VerifySelectiveInclusion(bundle, nil))
}

func loadAuditEventsFile(path string) ([]verifyevidence.AuditEventSnapshot, error) {
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		var out []verifyevidence.AuditEventSnapshot
		if err := decodeStrictJSON(trimmed, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	var wrapper struct {
		AuditEvents []verifyevidence.AuditEventSnapshot `json:"audit_events"`
	}
	if err := decodeStrictJSON(trimmed, &wrapper); err != nil {
		return nil, err
	}
	return wrapper.AuditEvents, nil
}

func decodeStrictJSON(raw []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected trailing content")
	}
	return nil
}

// readBoundedRegularFile reads a regular, non-symlink file capped at maxBytes.
// It fails closed on symlinks (including dangling symlinks), directories/FIFOs,
// file swaps during open, and oversized files (including files that grow during read).
func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("file path is required")
	}
	if maxBytes < 0 {
		return nil, fmt.Errorf("invalid maximum file size %d", maxBytes)
	}
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s must not be a symlink", filepath.Base(path))
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	if linfo.Size() > maxBytes {
		return nil, fmt.Errorf("%s exceeds maximum size (%d bytes)", filepath.Base(path), maxBytes)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|safeOpenFlags, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, fmt.Errorf("%s changed during open or is not a regular file", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("%s exceeds maximum size (%d bytes)", filepath.Base(path), maxBytes)
	}
	return b, nil
}
