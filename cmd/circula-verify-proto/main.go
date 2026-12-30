// Command circula-verify-proto is a standalone, offline, zero-database
// verification CLI for Circula ledger snapshots, audit anchors, external
// checkpoint histories, best-effort audit mirrors, administrative transition
// evidence, and selective Merkle inclusion proofs.
package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/disclosure"
	"github.com/djshellshoxxx/circula/internal/statecommit"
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
	case "state-checkpoint":
		return runStateCheckpoint(rest, stdout, stderr)
	case "disclosure":
		return runDisclosure(rest, stdout, stderr)
	case "export-zip":
		return runExportZip(rest, stdout, stderr)
	case "sqlite-copy":
		return runSQLiteCopy(rest, stdout, stderr)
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
	_, _ = fmt.Fprintln(w, "  histories          [-input <file>] [-events <file>] [-checkpoint-keys <file.json>] [<file>]")
	_, _ = fmt.Fprintln(w, "  mirror             [-mirror <file>] [-events <file>] [-checkpoints <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  admin-transitions  [-input <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  selective          [-input <file>] [-checkpoint-keys <file.json>] [<file>]")
	_, _ = fmt.Fprintln(w, "  state-checkpoint   -checkpoint-keys <file.json> [-input <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  disclosure         (-pubkey <hex> | -pubkey-file <file>) -audience <aud> -network-commitment <hex> [-issuer <id>] [-now-ms <ms>] [-input <file>] [<file>]")
	_, _ = fmt.Fprintln(w, "  export-zip         -path <archive.zip|dir> [-anchor <file>] [-anchor-key-file <file>] [-checkpoint <file>] [-checkpoint-keys <file>]")
	_, _ = fmt.Fprintln(w, "  sqlite-copy        -db <copy.db> -network <network-id> [-anchor <file>] [-anchor-key-file <file>] [-checkpoint <file>] [-checkpoint-keys <file>] [-check-admin] [-emit-commitment]")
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

type trustedSignerEntry struct {
	SignerID     string `json:"signer_id"`
	PublicKeyHex string `json:"public_key_hex"`
}

type checkpointKeysConfig struct {
	SignerID       string               `json:"signer_id,omitempty"`
	PublicKeyHex   string               `json:"public_key_hex,omitempty"`
	Threshold      int                  `json:"threshold,omitempty"`
	Signers        map[string]string    `json:"signers,omitempty"`
	TrustedSigners []trustedSignerEntry `json:"trusted_signers,omitempty"`
}

type loadedCheckpointKeys struct {
	isQuorum      bool
	threshold     int
	singleID      string
	singlePubHex  string
	quorumSigners map[string]string
}

func loadCheckpointKeysFile(path string) (*loadedCheckpointKeys, error) {
	raw, err := readBoundedRegularFile(path, maxKeyFileBytes)
	if err != nil {
		return nil, err
	}
	var cfg checkpointKeysConfig
	if err := decodeStrictJSON(raw, &cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", filepath.Base(path), err)
	}
	hasSingle := cfg.SignerID != "" || cfg.PublicKeyHex != ""
	hasQuorum := cfg.Threshold != 0 || len(cfg.Signers) > 0 || len(cfg.TrustedSigners) > 0
	if hasSingle && hasQuorum {
		return nil, fmt.Errorf("%s must specify either single signer (signer_id + public_key_hex) or quorum (threshold + signers/trusted_signers), not both", filepath.Base(path))
	}
	if !hasSingle && !hasQuorum {
		return nil, fmt.Errorf("%s contains no trusted checkpoint signer configuration", filepath.Base(path))
	}
	if hasSingle {
		if cfg.SignerID == "" || cfg.PublicKeyHex == "" {
			return nil, fmt.Errorf("%s single signer requires both signer_id and public_key_hex", filepath.Base(path))
		}
		return &loadedCheckpointKeys{
			isQuorum:     false,
			threshold:    1,
			singleID:     cfg.SignerID,
			singlePubHex: cfg.PublicKeyHex,
		}, nil
	}
	if len(cfg.Signers) > 0 && len(cfg.TrustedSigners) > 0 {
		return nil, fmt.Errorf("%s must specify either signers or trusted_signers, not both", filepath.Base(path))
	}
	signers := make(map[string]string)
	if len(cfg.Signers) > 0 {
		for k, v := range cfg.Signers {
			signers[k] = v
		}
	} else {
		for _, entry := range cfg.TrustedSigners {
			if entry.SignerID == "" {
				return nil, fmt.Errorf("%s trusted_signers entry has empty signer_id", filepath.Base(path))
			}
			if _, dup := signers[entry.SignerID]; dup {
				return nil, fmt.Errorf("%s duplicate trusted signer_id %q", filepath.Base(path), entry.SignerID)
			}
			signers[entry.SignerID] = entry.PublicKeyHex
		}
	}
	return &loadedCheckpointKeys{
		isQuorum:      true,
		threshold:     cfg.Threshold,
		quorumSigners: signers,
	}, nil
}

func (k *loadedCheckpointKeys) toCheckpointSignatureVerifier() (verifyevidence.CheckpointSignatureVerifier, error) {
	if !k.isQuorum {
		return verifyevidence.NewSingleKeyCheckpointVerifier(k.singleID, k.singlePubHex)
	}
	return verifyevidence.NewQuorumCheckpointVerifier(k.threshold, k.quorumSigners)
}

func (k *loadedCheckpointKeys) toStateCheckpointSingleVerifier() (*statecommit.Ed25519CheckpointVerifier, error) {
	if !statecommit.IsLowerHex64(k.singlePubHex) {
		return nil, fmt.Errorf("%w: public_key_hex must be 64 lowercase hex", statecommit.ErrInvalidPublicKey)
	}
	pub, err := statecommit.ParseEd25519PublicKeyHex(k.singlePubHex)
	if err != nil {
		return nil, err
	}
	return statecommit.NewEd25519CheckpointVerifierWithID(pub, k.singleID)
}

func (k *loadedCheckpointKeys) toStateCheckpointQuorumVerifier() (*statecommit.Ed25519QuorumVerifier, error) {
	ids := make([]string, 0, len(k.quorumSigners))
	for id := range k.quorumSigners {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	qSigners := make([]statecommit.QuorumSigner, 0, len(ids))
	for _, id := range ids {
		pubHex := k.quorumSigners[id]
		if !statecommit.IsLowerHex64(pubHex) {
			return nil, fmt.Errorf("%w: signer %q public_key_hex must be 64 lowercase hex", statecommit.ErrInvalidPublicKey, id)
		}
		pub, err := statecommit.ParseEd25519PublicKeyHex(pubHex)
		if err != nil {
			return nil, fmt.Errorf("signer %q: %w", id, err)
		}
		qSigners = append(qSigners, statecommit.QuorumSigner{
			SignerID:  id,
			PublicKey: pub,
		})
	}
	return statecommit.NewEd25519QuorumVerifier(qSigners, k.threshold)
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
		defer clear(rawKey)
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
	keysPath := fs.String("checkpoint-keys", "", "optional path to trusted Ed25519 checkpoint signer or quorum keys JSON")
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

	var sigVerifier verifyevidence.CheckpointSignatureVerifier
	if *keysPath != "" {
		loaded, err := loadCheckpointKeysFile(*keysPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto histories: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		sigVerifier, err = loaded.toCheckpointSignatureVerifier()
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto histories: checkpoint-keys: %v\n", err)
			return exitUsage
		}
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
		return emitResult(stdout, stderr, verifyevidence.DetectInconsistentHistoriesWithChain(observations, events, sigVerifier))
	}
	return emitResult(stdout, stderr, verifyevidence.DetectInconsistentHistories(observations, sigVerifier))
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
	keysPath := fs.String("checkpoint-keys", "", "optional path to trusted Ed25519 checkpoint signer or quorum keys JSON")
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
	var sigVerifier verifyevidence.CheckpointSignatureVerifier
	if *keysPath != "" {
		loaded, err := loadCheckpointKeysFile(*keysPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto selective: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		sigVerifier, err = loaded.toCheckpointSignatureVerifier()
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto selective: checkpoint-keys: %v\n", err)
			return exitUsage
		}
	}
	return emitResult(stdout, stderr, verifyevidence.VerifySelectiveInclusionWithVerifier(bundle, verifyevidence.NewStatecommitInclusionVerifier(), sigVerifier))
}

type signedStateCheckpointEnvelope struct {
	Previous    *statecommit.SignedStateCheckpoint  `json:"previous,omitempty"`
	Candidate   *statecommit.SignedStateCheckpoint  `json:"candidate,omitempty"`
	Checkpoints []statecommit.SignedStateCheckpoint `json:"checkpoints,omitempty"`
	Snapshot    *statecommit.LedgerSnapshotInput    `json:"snapshot,omitempty"`
}

type quorumStateCheckpointEnvelope struct {
	Previous    *statecommit.QuorumStateCheckpoint  `json:"previous,omitempty"`
	Candidate   *statecommit.QuorumStateCheckpoint  `json:"candidate,omitempty"`
	Checkpoints []statecommit.QuorumStateCheckpoint `json:"checkpoints,omitempty"`
	Snapshot    *statecommit.LedgerSnapshotInput    `json:"snapshot,omitempty"`
}

func runStateCheckpoint(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("state-checkpoint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path to SignedStateCheckpoint or QuorumStateCheckpoint JSON")
	keysPath := fs.String("checkpoint-keys", "", "path to trusted Ed25519 signer or M-of-N quorum keys JSON (required)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if *keysPath == "" {
		fmt.Fprintln(stderr, "circula-verify-proto state-checkpoint: -checkpoint-keys is required")
		return exitUsage
	}
	path, ok := resolveSinglePath(*input, fs.Args(), "state-checkpoint", stderr)
	if !ok {
		return exitUsage
	}
	loadedKeys, err := loadCheckpointKeysFile(*keysPath)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: checkpoint-keys: %v\n", err)
		return exitUsage
	}
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: %v\n", err)
		return exitUsage
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: %s is empty\n", filepath.Base(path))
		return exitUsage
	}

	if loadedKeys.isQuorum {
		quorumVerifier, err := loadedKeys.toStateCheckpointQuorumVerifier()
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		var checkpoints []statecommit.QuorumStateCheckpoint
		var snap *statecommit.LedgerSnapshotInput
		if trimmed[0] == '[' {
			if err := decodeStrictJSON(trimmed, &checkpoints); err != nil {
				fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: decode %s: %v\n", filepath.Base(path), err)
				return exitUsage
			}
		} else {
			var single statecommit.QuorumStateCheckpoint
			if err := decodeStrictJSON(trimmed, &single); err == nil {
				checkpoints = []statecommit.QuorumStateCheckpoint{single}
			} else {
				var env quorumStateCheckpointEnvelope
				if err2 := decodeStrictJSON(trimmed, &env); err2 != nil {
					fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: decode %s: %v\n", filepath.Base(path), err2)
					return exitUsage
				}
				if env.Previous != nil && env.Candidate != nil {
					checkpoints = []statecommit.QuorumStateCheckpoint{*env.Previous, *env.Candidate}
				} else {
					checkpoints = env.Checkpoints
				}
				snap = env.Snapshot
			}
		}
		return emitResult(stdout, stderr, verifyevidence.VerifyQuorumStateCheckpoints(checkpoints, quorumVerifier, loadedKeys.threshold, snap))
	}

	singleVerifier, err := loadedKeys.toStateCheckpointSingleVerifier()
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: checkpoint-keys: %v\n", err)
		return exitUsage
	}
	var checkpoints []statecommit.SignedStateCheckpoint
	var snap *statecommit.LedgerSnapshotInput
	if trimmed[0] == '[' {
		if err := decodeStrictJSON(trimmed, &checkpoints); err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: decode %s: %v\n", filepath.Base(path), err)
			return exitUsage
		}
	} else {
		var single statecommit.SignedStateCheckpoint
		if err := decodeStrictJSON(trimmed, &single); err == nil {
			checkpoints = []statecommit.SignedStateCheckpoint{single}
		} else {
			var env signedStateCheckpointEnvelope
			if err2 := decodeStrictJSON(trimmed, &env); err2 != nil {
				fmt.Fprintf(stderr, "circula-verify-proto state-checkpoint: decode %s: %v\n", filepath.Base(path), err2)
				return exitUsage
			}
			if env.Previous != nil && env.Candidate != nil {
				checkpoints = []statecommit.SignedStateCheckpoint{*env.Previous, *env.Candidate}
			} else {
				checkpoints = env.Checkpoints
			}
			snap = env.Snapshot
		}
	}
	return emitResult(stdout, stderr, verifyevidence.VerifySignedStateCheckpoints(checkpoints, singleVerifier, snap))
}

func runDisclosure(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("disclosure", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "path to circula.disclosure.v1 bundle JSON")
	pubkeyHex := fs.String("pubkey", "", "issuer Ed25519 public key (64 lowercase hex)")
	pubkeyFile := fs.String("pubkey-file", "", "path to file containing issuer Ed25519 public key (64 lowercase hex)")
	audience := fs.String("audience", "", "expected verifier audience (required)")
	netCommit := fs.String("network-commitment", "", "expected 64-hex network commitment ID (required)")
	issuerID := fs.String("issuer", "", "optional expected issuer_id")
	nowMs := fs.Int64("now-ms", 0, "verification timestamp in unix milliseconds (defaults to current UTC time)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if (*pubkeyHex == "" && *pubkeyFile == "") || (*pubkeyHex != "" && *pubkeyFile != "") {
		fmt.Fprintln(stderr, "circula-verify-proto disclosure: specify exactly one of -pubkey or -pubkey-file")
		return exitUsage
	}
	if *audience == "" {
		fmt.Fprintln(stderr, "circula-verify-proto disclosure: -audience is required")
		return exitUsage
	}
	if *netCommit == "" {
		fmt.Fprintln(stderr, "circula-verify-proto disclosure: -network-commitment is required")
		return exitUsage
	}
	if *nowMs < 0 {
		fmt.Fprintln(stderr, "circula-verify-proto disclosure: -now-ms must be non-negative")
		return exitUsage
	}
	path, ok := resolveSinglePath(*input, fs.Args(), "disclosure", stderr)
	if !ok {
		return exitUsage
	}

	resolvedPubHex := *pubkeyHex
	if *pubkeyFile != "" {
		rawPub, err := readBoundedRegularFile(*pubkeyFile, maxKeyFileBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto disclosure: pubkey-file: %v\n", err)
			return exitUsage
		}
		resolvedPubHex = strings.TrimSpace(string(rawPub))
	}
	pubBytes, err := statecommit.DecodeStrictLowerHex(resolvedPubHex, ed25519.PublicKeySize)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto disclosure: invalid issuer public key hex: %v\n", err)
		return exitUsage
	}
	var pubArr [ed25519.PublicKeySize]byte
	copy(pubArr[:], pubBytes)

	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto disclosure: %v\n", err)
		return exitUsage
	}
	var bundle disclosure.DisclosureBundle
	if err := decodeStrictJSON(raw, &bundle); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto disclosure: decode %s: %v\n", filepath.Base(path), err)
		return exitUsage
	}

	verifyNow := *nowMs
	if verifyNow == 0 {
		verifyNow = time.Now().UTC().UnixMilli()
	}
	opts := disclosure.VerifyBundleOptions{
		ExpectedAudience:            *audience,
		ExpectedNetworkCommitmentID: *netCommit,
		ExpectedIssuerID:            *issuerID,
		NowMs:                       verifyNow,
		PublicKey:                   pubArr,
	}
	return emitResult(stdout, stderr, verifyevidence.VerifyDisclosureBundle(&bundle, opts))
}

func runExportZip(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("export-zip", flag.ContinueOnError)
	fs.SetOutput(stderr)
	archivePath := fs.String("path", "", "path to Circula export .zip archive or extracted directory")
	anchorPath := fs.String("anchor", "", "optional path to audit-anchor v2 JSON")
	anchorKeyFile := fs.String("anchor-key-file", "", "optional path to audit-anchor HMAC key file")
	checkpointPath := fs.String("checkpoint", "", "optional path to checkpoint observation(s) JSON")
	checkpointKeysPath := fs.String("checkpoint-keys", "", "optional path to trusted Ed25519 checkpoint signer or quorum keys JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	path, ok := resolveSinglePath(*archivePath, fs.Args(), "export-zip", stderr)
	if !ok {
		return exitUsage
	}
	if err := validateNoFollowPath(path, true); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto export-zip: %v\n", err)
		return exitUsage
	}
	if *anchorKeyFile != "" && *anchorPath == "" {
		fmt.Fprintln(stderr, "circula-verify-proto export-zip: -anchor-key-file requires -anchor")
		return exitUsage
	}
	if *checkpointKeysPath != "" && *checkpointPath == "" {
		fmt.Fprintln(stderr, "circula-verify-proto export-zip: -checkpoint-keys requires -checkpoint")
		return exitUsage
	}

	opts := verifyevidence.ExportVerifyOptions{}
	if *anchorPath != "" {
		rawAnchor, err := readBoundedRegularFile(*anchorPath, maxInputBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto export-zip: anchor: %v\n", err)
			return exitUsage
		}
		opts.AnchorJSON = rawAnchor
	}
	if *anchorKeyFile != "" {
		rawKey, err := readBoundedRegularFile(*anchorKeyFile, maxKeyFileBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto export-zip: anchor-key-file: %v\n", err)
			return exitUsage
		}
		defer clear(rawKey)
		key := bytes.TrimRight(rawKey, "\r\n")
		if len(key) == 0 {
			fmt.Fprintln(stderr, "circula-verify-proto export-zip: anchor-key-file is empty")
			return exitUsage
		}
		opts.AnchorHMACKey = key
	}
	if *checkpointPath != "" {
		obs, err := loadCheckpointObservationsFile(*checkpointPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto export-zip: checkpoint: %v\n", err)
			return exitUsage
		}
		opts.Checkpoints = obs
	}
	if *checkpointKeysPath != "" {
		loaded, err := loadCheckpointKeysFile(*checkpointKeysPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto export-zip: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		sigVerifier, err := loaded.toCheckpointSignatureVerifier()
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto export-zip: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		opts.SigVerifier = sigVerifier
	}

	return emitResult(stdout, stderr, verifyevidence.VerifyExportPackage(path, opts))
}

func runSQLiteCopy(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sqlite-copy", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbFlag := fs.String("db", "", "path to copied Circula SQLite database file (opened strictly read-only)")
	networkID := fs.String("network", "", "target network ID to verify (required)")
	anchorPath := fs.String("anchor", "", "optional path to audit-anchor v2 JSON")
	anchorKeyFile := fs.String("anchor-key-file", "", "optional path to audit-anchor HMAC key file")
	checkpointPath := fs.String("checkpoint", "", "optional path to checkpoint observation(s) JSON")
	checkpointKeysPath := fs.String("checkpoint-keys", "", "optional path to trusted Ed25519 checkpoint signer or quorum keys JSON")
	checkAdmin := fs.Bool("check-admin", false, "also verify administrative governance transitions (dual control, break-glass, disputes, policy)")
	emitCommitment := fs.Bool("emit-commitment", false, "also compute canonical statecommit.StateCommitment (emitted on stderr)")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if strings.TrimSpace(*networkID) == "" {
		fmt.Fprintln(stderr, "circula-verify-proto sqlite-copy: -network is required")
		return exitUsage
	}
	dbPath, ok := resolveSinglePath(*dbFlag, fs.Args(), "sqlite-copy", stderr)
	if !ok {
		return exitUsage
	}
	if err := validateNoFollowPath(dbPath, false); err != nil {
		fmt.Fprintf(stderr, "circula-verify-proto sqlite-copy: %v\n", err)
		return exitUsage
	}
	if *anchorKeyFile != "" && *anchorPath == "" {
		fmt.Fprintln(stderr, "circula-verify-proto sqlite-copy: -anchor-key-file requires -anchor")
		return exitUsage
	}
	if *checkpointKeysPath != "" && *checkpointPath == "" {
		fmt.Fprintln(stderr, "circula-verify-proto sqlite-copy: -checkpoint-keys requires -checkpoint")
		return exitUsage
	}

	opts := verifyevidence.SQLiteVerifyOptions{
		NetworkID:      *networkID,
		CheckAdmin:     *checkAdmin,
		EmitCommitment: *emitCommitment,
	}
	if *anchorPath != "" {
		rawAnchor, err := readBoundedRegularFile(*anchorPath, maxInputBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto sqlite-copy: anchor: %v\n", err)
			return exitUsage
		}
		opts.AnchorJSON = rawAnchor
	}
	if *anchorKeyFile != "" {
		rawKey, err := readBoundedRegularFile(*anchorKeyFile, maxKeyFileBytes)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto sqlite-copy: anchor-key-file: %v\n", err)
			return exitUsage
		}
		defer clear(rawKey)
		key := bytes.TrimRight(rawKey, "\r\n")
		if len(key) == 0 {
			fmt.Fprintln(stderr, "circula-verify-proto sqlite-copy: anchor-key-file is empty")
			return exitUsage
		}
		opts.AnchorHMACKey = key
	}
	if *checkpointPath != "" {
		obs, err := loadCheckpointObservationsFile(*checkpointPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto sqlite-copy: checkpoint: %v\n", err)
			return exitUsage
		}
		opts.Checkpoints = obs
	}
	if *checkpointKeysPath != "" {
		loaded, err := loadCheckpointKeysFile(*checkpointKeysPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto sqlite-copy: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		sigVerifier, err := loaded.toCheckpointSignatureVerifier()
		if err != nil {
			fmt.Fprintf(stderr, "circula-verify-proto sqlite-copy: checkpoint-keys: %v\n", err)
			return exitUsage
		}
		opts.SigVerifier = sigVerifier
	}

	res, commitment := verifyevidence.VerifySQLiteSnapshotDetailed(dbPath, opts)
	if *emitCommitment && commitment != nil {
		enc := json.NewEncoder(stderr)
		enc.SetIndent("", "  ")
		_ = enc.Encode(commitment)
	}
	return emitResult(stdout, stderr, res)
}

func loadCheckpointObservationsFile(path string) ([]verifyevidence.CheckpointObservation, error) {
	raw, err := readBoundedRegularFile(path, maxInputBytes)
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%s is empty", filepath.Base(path))
	}
	if trimmed[0] == '[' {
		var out []verifyevidence.CheckpointObservation
		if err := decodeStrictJSON(trimmed, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
	var single verifyevidence.CheckpointObservation
	if err := decodeStrictJSON(trimmed, &single); err == nil {
		return []verifyevidence.CheckpointObservation{single}, nil
	}
	var env historiesEnvelope
	if err := decodeStrictJSON(trimmed, &env); err != nil {
		return nil, err
	}
	return env.Observations, nil
}

// validateNoFollowPath rejects symlinks, non-regular files (or directories when
// allowDir is false), and path swaps during open using O_NOFOLLOW.
func validateNoFollowPath(path string, allowDir bool) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("file path is required")
	}
	linfo, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must not be a symlink", filepath.Base(path))
	}
	if allowDir {
		if !linfo.Mode().IsRegular() && !linfo.IsDir() {
			return fmt.Errorf("%s is not a regular file or directory", filepath.Base(path))
		}
	} else if !linfo.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	f, err := os.OpenFile(path, os.O_RDONLY|safeOpenFlags, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	finfo, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(linfo, finfo) {
		return fmt.Errorf("%s changed during open", filepath.Base(path))
	}
	if allowDir {
		if !finfo.Mode().IsRegular() && !finfo.IsDir() {
			return fmt.Errorf("%s is not a regular file or directory", filepath.Base(path))
		}
	} else if !finfo.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	return nil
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
