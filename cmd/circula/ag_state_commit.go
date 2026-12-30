package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

const maxOfflineExportBytes int64 = 64 << 20 // 64 MiB

func init() {
	extraCommands["state-commit"] = cmdStateCommit
	extraCommands["state-reconcile"] = cmdStateReconcile
	extraCommands["evidence-export"] = cmdEvidenceExport
	extraCommands["state-verify-offline"] = cmdStateVerifyOffline
	extraUsage = append(extraUsage,
		"  evidence-export -network X -out FILE [-format bundle|snapshot|state-checkpoint] [-instance-id ID] [-sign-key-file FILE] [-signer-id ID] [-backup-seq N]  export offline verifiable state bundle (read-only)",
		"  state-commit [-network X] [-instance-id ID] [-sign-key-file FILE] [-signer-id ID] [-backup-seq N] [-append-checkpoints FILE] [-out FILE] [-json]  compute canonical state commitment and ledger reconciliation (read-only)",
		"  state-reconcile -checkpoints FILE -pubkeys FILE [-network X] [-instance-id ID] [-quorum N] [-json]  reconcile live SQLite against external signed checkpoints (read-only)",
		"  state-verify-offline -in FILE [-pubkeys FILE] [-quorum N] [-json]  verify an exported authenticated state bundle offline with zero database access",
	)
}

type stateCommitCLIOutput struct {
	Reports          []*statebridge.StateCommitmentReport `json:"reports"`
	SignedCheckpoint *statecommit.SignedStateCheckpoint   `json:"signed_checkpoint,omitempty"`
}

func cmdStateCommit(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network, instanceID, signKeyFile, signerID, appendCP, outPath string
	var backupSeq int64
	var asJSON bool
	cfg, rest, code, done := resolveFlags("state-commit", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network id or slug (default: all networks)")
		fs.StringVar(&instanceID, "instance-id", statebridge.DefaultInstanceID, "instance identifier bound into DomainContext")
		fs.StringVar(&signKeyFile, "sign-key-file", "", "optional file containing Ed25519 32-byte hex seed or signer JSON")
		fs.StringVar(&signerID, "signer-id", "", "optional signer_id override when signing a checkpoint")
		fs.Int64Var(&backupSeq, "backup-seq", 0, "monotonic backup sequence number for signed checkpoints")
		fs.StringVar(&appendCP, "append-checkpoints", "", "optional external JSONL checkpoint log to append the signed checkpoint to")
		fs.StringVar(&outPath, "out", "", "optional output file path for JSON report")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("state-commit", rest, stderr) {
		return exitUsage
	}
	if appendCP != "" && signKeyFile == "" {
		fmt.Fprintln(stderr, "circula: state-commit: -append-checkpoints requires -sign-key-file")
		return exitUsage
	}
	if backupSeq < 0 {
		fmt.Fprintln(stderr, "circula: state-commit: -backup-seq must be non-negative")
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	db, err := openReadOnly(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-commit: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	nets, err := statebridge.ResolveNetworks(ctx, db, network)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-commit: %v\n", err)
		return exitFailure
	}
	if len(nets) == 0 {
		if network != "" {
			fmt.Fprintf(stderr, "circula: state-commit: no network matches %q\n", network)
		} else {
			fmt.Fprintln(stderr, "circula: state-commit: no networks found")
		}
		return exitFailure
	}
	if signKeyFile != "" && len(nets) != 1 {
		fmt.Fprintln(stderr, "circula: state-commit: -sign-key-file requires selecting exactly one network with -network")
		return exitUsage
	}

	now := time.Now().UTC()
	opts := statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       now,
	}

	var signer *statecommit.Ed25519CheckpointSigner
	if signKeyFile != "" {
		signer, err = statebridge.LoadEd25519SignerFile(signKeyFile, signerID)
		if err != nil {
			fmt.Fprintf(stderr, "circula: state-commit: sign-key-file: %v\n", err)
			return exitFailure
		}
		defer signer.Close()
	}

	reports := make([]*statebridge.StateCommitmentReport, 0, len(nets))
	anyFailed := false
	for _, n := range nets {
		rep, rerr := statebridge.BuildStateCommitmentFromDB(ctx, db, n.ID, opts)
		if rerr != nil {
			fmt.Fprintf(stderr, "circula: state-commit: network %s: %v\n", n.Slug, rerr)
			return exitFailure
		}
		if rep.VerificationResult == nil || !rep.VerificationResult.OK {
			anyFailed = true
		}
		reports = append(reports, rep)
	}

	var signed *statecommit.SignedStateCheckpoint
	if signer != nil && len(reports) == 1 && reports[0].Commitment != nil && !anyFailed {
		sc, serr := statebridge.SignCommitmentSingle(reports[0].Commitment, signer, backupSeq, now.UnixMilli())
		if serr != nil {
			fmt.Fprintf(stderr, "circula: state-commit: sign checkpoint: %v\n", serr)
			return exitFailure
		}
		signed = &sc
		if appendCP != "" {
			cpLog, lerr := statebridge.OpenFileCheckpointLog(appendCP)
			if lerr != nil {
				fmt.Fprintf(stderr, "circula: state-commit: checkpoint log: %v\n", lerr)
				return exitFailure
			}
			if aerr := cpLog.AppendSingle(sc); aerr != nil {
				fmt.Fprintf(stderr, "circula: state-commit: append checkpoint: %v\n", aerr)
				return exitFailure
			}
		}
	} else if signer != nil && anyFailed {
		fmt.Fprintln(stderr, "circula: state-commit: refusing to sign checkpoint because verification failed")
	}

	out := stateCommitCLIOutput{
		Reports:          reports,
		SignedCheckpoint: signed,
	}
	if outPath != "" {
		b, merr := json.MarshalIndent(out, "", "  ")
		if merr != nil {
			fmt.Fprintf(stderr, "circula: state-commit: marshal output: %v\n", merr)
			return exitFailure
		}
		if werr := writeAtomicPrivateFile(outPath, append(b, '\n')); werr != nil {
			fmt.Fprintf(stderr, "circula: state-commit: write %s: %v\n", outPath, werr)
			return exitFailure
		}
	}

	if asJSON {
		writeIndentedJSON(stdout, out)
	} else {
		for _, rep := range reports {
			status := "ok"
			if !rep.VerificationResult.OK {
				status = "FAILED"
			}
			commitHash := ""
			var ledgerSeq, auditSeq int64
			if rep.Commitment != nil {
				commitHash = rep.Commitment.CommitmentHash
				ledgerSeq = rep.Commitment.LedgerSeq
				auditSeq = rep.Commitment.AuditSeq
			}
			fmt.Fprintf(stdout, "network %s (%s): %s guarantee=%s ledger_seq=%d audit_seq=%d commitment=%s anomalies=%d\n",
				rep.Network.Slug, rep.Network.ID, status, rep.VerificationResult.GuaranteeLevel,
				ledgerSeq, auditSeq, commitHash, len(rep.Anomalies))
			for _, a := range rep.Anomalies {
				fmt.Fprintf(stdout, "  - [%s] %s (%s/%s): %s\n", a.Code, a.Invariant, a.EntityType, a.EntityID, a.Message)
			}
		}
		if signed != nil {
			fmt.Fprintf(stdout, "signed_checkpoint: signer=%s ledger_seq=%d backup_seq=%d\n",
				signed.SignerID, signed.Payload.LedgerSeq, signed.Payload.BackupSeq)
		}
	}
	if anyFailed {
		return exitLedgerFailed
	}
	return exitOK
}

func cmdStateReconcile(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var checkpointsPath, pubkeysPath, network, instanceID string
	var quorumFlag int
	var asJSON bool
	cfg, rest, code, done := resolveFlags("state-reconcile", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&checkpointsPath, "checkpoints", "", "path to external JSONL checkpoint log (required)")
		fs.StringVar(&pubkeysPath, "pubkeys", "", "path to trusted Ed25519 single or M-of-N quorum keys JSON (required)")
		fs.StringVar(&network, "network", "", "network id or slug (required if database has multiple networks)")
		fs.StringVar(&instanceID, "instance-id", statebridge.DefaultInstanceID, "instance identifier bound into DomainContext")
		fs.IntVar(&quorumFlag, "quorum", 0, "optional minimum M-of-N quorum threshold override (must not weaken pubkeys policy)")
		fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	})
	if done {
		return code
	}
	if !noExtraArgs("state-reconcile", rest, stderr) {
		return exitUsage
	}
	if checkpointsPath == "" || pubkeysPath == "" {
		fmt.Fprintln(stderr, "circula: state-reconcile: -checkpoints and -pubkeys are required")
		return exitUsage
	}
	if quorumFlag < 0 {
		fmt.Fprintln(stderr, "circula: state-reconcile: -quorum must be non-negative")
		return exitUsage
	}

	keys, err := loadTrustedKeysWithQuorum(pubkeysPath, quorumFlag)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-reconcile: pubkeys: %v\n", err)
		return exitFailure
	}
	cpLog, err := statebridge.OpenFileCheckpointLog(checkpointsPath)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-reconcile: checkpoints: %v\n", err)
		return exitFailure
	}
	entries, err := cpLog.ReadAll()
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-reconcile: read checkpoints: %v\n", err)
		return exitFailure
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	db, err := openReadOnly(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-reconcile: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	nets, err := statebridge.ResolveNetworks(ctx, db, network)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-reconcile: %v\n", err)
		return exitFailure
	}
	if len(nets) == 0 {
		fmt.Fprintf(stderr, "circula: state-reconcile: no network matches %q\n", network)
		return exitFailure
	}
	if network == "" && len(nets) > 1 {
		fmt.Fprintln(stderr, "circula: state-reconcile: multiple networks found; specify -network")
		return exitUsage
	}

	opts := statebridge.ExtractOptions{
		InstanceID: instanceID,
		AsOf:       time.Now().UTC(),
	}
	rep, err := statebridge.ReconcileDBAgainstCheckpoints(ctx, db, nets[0].ID, opts, entries, keys)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-reconcile: %v\n", err)
		return exitFailure
	}

	if asJSON {
		writeIndentedJSON(stdout, rep)
	} else {
		status := "ok"
		if !rep.VerificationResult.OK {
			status = "FAILED"
		}
		fmt.Fprintf(stdout, "reconcile network %s (%s): %s guarantee=%s checkpoints=%d entries_consistent=%t audit_consistent=%t\n",
			rep.Network.Slug, rep.Network.ID, status, rep.VerificationResult.GuaranteeLevel,
			rep.CheckpointsChecked, rep.EntriesConsistent, rep.AuditConsistent)
		fmt.Fprintf(stdout, "prevention: %s\n", strings.Join(rep.GuaranteeBoundary.Prevention, "; "))
		fmt.Fprintf(stdout, "detection: %s\n", strings.Join(rep.GuaranteeBoundary.Detection, "; "))
		fmt.Fprintf(stdout, "recovery: %s\n", strings.Join(rep.GuaranteeBoundary.Recovery, "; "))
		for _, a := range rep.Anomalies {
			fmt.Fprintf(stdout, "  - [%s] %s (%s/%s): %s\n", a.Code, a.Invariant, a.EntityType, a.EntityID, a.Message)
		}
	}
	if !rep.VerificationResult.OK {
		return exitLedgerFailed
	}
	return exitOK
}

func cmdEvidenceExport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var network, outPath, format, instanceID, signKeyFile, signerID string
	var backupSeq int64
	cfg, rest, code, done := resolveFlags("evidence-export", args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&network, "network", "", "network id or slug (required)")
		fs.StringVar(&outPath, "out", "", "output JSON file path (required)")
		fs.StringVar(&format, "format", "bundle", "output format: bundle, snapshot, or state-checkpoint")
		fs.StringVar(&instanceID, "instance-id", statebridge.DefaultInstanceID, "instance identifier bound into DomainContext")
		fs.StringVar(&signKeyFile, "sign-key-file", "", "optional Ed25519 signer seed file (32-byte lowercase hex or JSON)")
		fs.StringVar(&signerID, "signer-id", "", "optional signer_id override")
		fs.Int64Var(&backupSeq, "backup-seq", 0, "monotonic backup sequence number for signed checkpoints")
	})
	if done {
		return code
	}
	if !noExtraArgs("evidence-export", rest, stderr) {
		return exitUsage
	}
	if network == "" || outPath == "" {
		fmt.Fprintln(stderr, "circula: evidence-export: -network and -out are required")
		return exitUsage
	}
	if backupSeq < 0 {
		fmt.Fprintln(stderr, "circula: evidence-export: -backup-seq must be non-negative")
		return exitUsage
	}
	switch format {
	case "bundle", "snapshot", "state-checkpoint":
	default:
		fmt.Fprintf(stderr, "circula: evidence-export: unsupported -format %q (want bundle, snapshot, or state-checkpoint)\n", format)
		return exitUsage
	}
	if format == "state-checkpoint" && signKeyFile == "" {
		fmt.Fprintln(stderr, "circula: evidence-export: -format state-checkpoint requires -sign-key-file")
		return exitUsage
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()

	db, err := openReadOnly(cfg.Database)
	if err != nil {
		fmt.Fprintf(stderr, "circula: evidence-export: %v\n", err)
		return exitFailure
	}
	defer func() { _ = db.Close() }()

	var signer *statecommit.Ed25519CheckpointSigner
	if signKeyFile != "" {
		signer, err = statebridge.LoadEd25519SignerFile(signKeyFile, signerID)
		if err != nil {
			fmt.Fprintf(stderr, "circula: evidence-export: sign-key-file: %v\n", err)
			return exitFailure
		}
		defer signer.Close()
	}

	opts := statebridge.ExportOptions{
		ExtractOptions: statebridge.ExtractOptions{
			InstanceID: instanceID,
			AsOf:       time.Now().UTC(),
		},
		BackupSeq: backupSeq,
		Signer:    signer,
	}
	exp, err := statebridge.ExportAuthenticatedState(ctx, db, network, opts)
	if err != nil {
		fmt.Fprintf(stderr, "circula: evidence-export: %v\n", err)
		return exitFailure
	}

	var payload any
	switch format {
	case "bundle":
		payload = exp
	case "snapshot":
		payload = exp.Snapshot
	case "state-checkpoint":
		if exp.SingleCheckpoint == nil {
			fmt.Fprintln(stderr, "circula: evidence-export: signed checkpoint was not produced")
			return exitFailure
		}
		commitIn := statebridge.SnapshotToCommitInput(exp.Snapshot, exp.ProtocolVersion, exp.InstanceID)
		payload = statebridge.StateCheckpointEnvelope{
			Checkpoints: []statecommit.SignedStateCheckpoint{*exp.SingleCheckpoint},
			Snapshot:    &commitIn,
		}
	}

	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "circula: evidence-export: marshal: %v\n", err)
		return exitFailure
	}
	if err := writeAtomicPrivateFile(outPath, append(b, '\n')); err != nil {
		fmt.Fprintf(stderr, "circula: evidence-export: write %s: %v\n", outPath, err)
		return exitFailure
	}
	fmt.Fprintf(stdout, "exported %s (%s) network=%s ledger_seq=%d guarantee=%s commitment=%s\n",
		outPath, format, exp.NetworkSlug, exp.Commitment.LedgerSeq,
		exp.VerificationResult.GuaranteeLevel, exp.Commitment.CommitmentHash)
	if !exp.VerificationResult.OK {
		return exitLedgerFailed
	}
	return exitOK
}

func cmdStateVerifyOffline(_ context.Context, args []string, stdout, stderr io.Writer) int {
	var inPath, pubkeysPath string
	var quorumFlag int
	var asJSON bool
	fs := newFlagSet("state-verify-offline", stderr)
	fs.StringVar(&inPath, "in", "", "path to exported AuthenticatedStateExport JSON bundle (required)")
	fs.StringVar(&pubkeysPath, "pubkeys", "", "optional path to trusted Ed25519 single or M-of-N quorum keys JSON")
	fs.IntVar(&quorumFlag, "quorum", 0, "optional minimum M-of-N quorum threshold override (must not weaken pubkeys policy)")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("state-verify-offline", fs.Args(), stderr) {
		return exitUsage
	}
	if inPath == "" {
		fmt.Fprintln(stderr, "circula: state-verify-offline: -in is required")
		return exitUsage
	}
	if quorumFlag < 0 {
		fmt.Fprintln(stderr, "circula: state-verify-offline: -quorum must be non-negative")
		return exitUsage
	}

	raw, err := readBoundedRegularFile(inPath, maxOfflineExportBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-verify-offline: read %s: %v\n", inPath, err)
		return exitFailure
	}
	var bundle statebridge.AuthenticatedStateExport
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bundle); err != nil {
		fmt.Fprintf(stderr, "circula: state-verify-offline: decode %s: %v\n", inPath, err)
		return exitFailure
	}
	if _, err := dec.Token(); err != io.EOF {
		fmt.Fprintf(stderr, "circula: state-verify-offline: decode %s: unexpected trailing JSON content\n", inPath)
		return exitFailure
	}

	var keys *statebridge.TrustedKeys
	if pubkeysPath != "" {
		keys, err = loadTrustedKeysWithQuorum(pubkeysPath, quorumFlag)
		if err != nil {
			fmt.Fprintf(stderr, "circula: state-verify-offline: pubkeys: %v\n", err)
			return exitFailure
		}
	} else if quorumFlag > 0 {
		fmt.Fprintln(stderr, "circula: state-verify-offline: -quorum requires -pubkeys")
		return exitUsage
	}

	res, err := statebridge.VerifyAuthenticatedStateExport(&bundle, keys)
	if err != nil {
		fmt.Fprintf(stderr, "circula: state-verify-offline: %v\n", err)
		return exitFailure
	}
	if asJSON {
		writeIndentedJSON(stdout, res)
	} else {
		status := "ok"
		if !res.OK {
			status = "FAILED"
		}
		fmt.Fprintf(stdout, "offline verification: %s guarantee=%s failures=%d\n", status, res.GuaranteeLevel, len(res.Failures))
		for _, f := range res.Failures {
			fmt.Fprintf(stdout, "  - [%s] %s (%s/%s): %s\n", f.Code, f.Invariant, f.EntityType, f.EntityID, f.Message)
		}
		if res.GuaranteeLevel == verifyevidence.GuaranteeSelfConsistentOnly {
			fmt.Fprintf(stdout, "note: %s\n", statebridge.OperatorOnlyWarning)
		}
	}
	if !res.OK {
		return exitLedgerFailed
	}
	return exitOK
}

func loadTrustedKeysWithQuorum(path string, quorumFlag int) (*statebridge.TrustedKeys, error) {
	keys, err := statebridge.LoadTrustedKeysFile(path)
	if err != nil {
		return nil, err
	}
	if quorumFlag > 0 {
		if !keys.IsQuorum {
			return nil, fmt.Errorf("-quorum=%d requires a quorum pubkeys file", quorumFlag)
		}
		if quorumFlag < keys.Threshold {
			return nil, fmt.Errorf("-quorum=%d would weaken pubkeys threshold %d", quorumFlag, keys.Threshold)
		}
		keys.Threshold = quorumFlag
		if _, err := keys.QuorumVerifier(); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

func writeIndentedJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
