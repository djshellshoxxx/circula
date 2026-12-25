package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/djshellshoxxx/circula/internal/recoveryapp"
	"github.com/djshellshoxxx/circula/internal/statecommit"
)

func init() {
	extraCommands["recovery-quorum"] = cmdRecoveryQuorum
	extraCommands["recovery-restore"] = cmdRecoveryRestore
	extraCommands["recovery-resume"] = cmdRecoveryResume
	extraCommands["incident-investigate"] = cmdIncidentInvestigate
	extraUsage = append(extraUsage,
		"  incident-investigate [-instance-id ID] [-checkpoints FILE] [-pubkeys FILE] [-quorum N] [-check-migrations] [-json]  read-only privacy-preserving incident and migration compatibility report",
		"  recovery-quorum register-key|rotate-key|revoke-key|propose|approve|verify|list  2-of-3 Ed25519 recovery authorization ceremonies",
		"  recovery-restore -backup FILE -ceremony-file FILE -keys-file FILE -target-db-id ID -instance-id ID -operator NAME [-target PATH] [-checkpoint FILE] [-checkpoint-pubkeys FILE] [-checkpoint-quorum N] [-receipt-out FILE] [-json]  execute 2-of-3 authorized checkpoint-verified restore",
		"  recovery-resume [-inspect|-apply] [-choose keep_live|rollback_to_previous] [-ceremony-file FILE] [-keys-file FILE] [-target-db-id ID] [-instance-id ID] [-operator NAME] [-checkpoint FILE] [-checkpoint-pubkeys FILE] [-checkpoint-quorum N] [-allow-rollback] [-receipt-out FILE] [-json]  inspect or recover an interrupted restore",
	)
}

const recoveryQuorumUsage = `usage:
  circula recovery-quorum register-key -operator NAME -pubkey HEX [-json]
  circula recovery-quorum rotate-key -old-key-id ID -operator NAME -pubkey HEX -reason TEXT -ceremony-file FILE [-json]
  circula recovery-quorum revoke-key -key-id ID -reason TEXT -ceremony-file FILE [-json]
  circula recovery-quorum propose -operation OP -target-db-id ID -reason TEXT -operator NAME (-backup FILE | -backup-sha256 HEX | -old-key-id ID [-new-pubkey HEX]) [-expected-root HEX] [-quorum N] [-ttl D] [-ceremony-file FILE] [-offline] [-json]
  circula recovery-quorum approve (-ceremony-id ID | -ceremony-file FILE) -operator NAME (-key-file FILE | -pubkey HEX -signature HEX) [-out FILE] [-json]
  circula recovery-quorum verify -ceremony-file FILE [-keys-file FILE] [-operation OP] [-target-db-id ID] [-backup FILE | -backup-sha256 HEX] [-expected-root HEX] [-min-quorum N] [-json]
  circula recovery-quorum list [-status STATUS] [-keys] [-active-only] [-limit N] [-json]
`

func writeAGJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return exitFailure
	}
	return exitOK
}

// loadEd25519PrivateKeyFile loads a strict 32-byte seed or 64-byte private key
// (raw bytes or trimmed hex) from a regular non-symlink file.
func loadEd25519PrivateKeyFile(path string) (ed25519.PrivateKey, error) {
	b, err := readBoundedRegularFile(path, 256)
	if err != nil {
		return nil, err
	}
	defer clear(b)
	trimmed := strings.TrimSpace(string(b))
	if len(trimmed) == ed25519.SeedSize*2 || len(trimmed) == ed25519.PrivateKeySize*2 {
		if raw, err := hex.DecodeString(trimmed); err == nil {
			defer clear(raw)
			switch len(raw) {
			case ed25519.SeedSize:
				return ed25519.NewKeyFromSeed(raw), nil
			case ed25519.PrivateKeySize:
				cp := make(ed25519.PrivateKey, ed25519.PrivateKeySize)
				copy(cp, raw)
				return cp, nil
			}
		}
	}
	switch len(b) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(b), nil
	case ed25519.PrivateKeySize:
		cp := make(ed25519.PrivateKey, ed25519.PrivateKeySize)
		copy(cp, b)
		return cp, nil
	default:
		return nil, errors.New("signing key file must contain a 32-byte seed, 64-byte private key, or their hex encoding")
	}
}

func sha256FileHex(path string) (string, error) {
	fi, err := os.Lstat(path) // #nosec G703 -- operator-supplied file path; Lstat does not follow symlinks.
	if err != nil {
		return "", err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlink %s", filepath.Base(path))
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	f, err := os.Open(path) // #nosec G703 -- verified regular non-symlink file.
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func loadCheckpointInputs(cpFile, pkFile string) ([]statecommit.SignedStateCheckpoint, []statecommit.QuorumStateCheckpoint, []statecommit.QuorumSigner, error) {
	if cpFile == "" {
		return nil, nil, nil, nil
	}
	bundle, err := recoveryapp.LoadCheckpointBundle(cpFile)
	if err != nil {
		return nil, nil, nil, err
	}
	if pkFile == "" {
		return nil, nil, nil, errors.New("-checkpoint-pubkeys / -pubkeys is required when checkpoints are supplied")
	}
	pks, err := recoveryapp.LoadCheckpointPubKeysFile(pkFile)
	if err != nil {
		return nil, nil, nil, err
	}
	return bundle.SingleCheckpoints, bundle.QuorumCheckpoints, pks, nil
}

func cmdRecoveryQuorum(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, recoveryQuorumUsage)
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprint(stdout, recoveryQuorumUsage)
		return exitOK
	}
	sub, rest := args[0], args[1:]
	name := "recovery-quorum " + sub

	var (
		operator, pubKeyHex, oldKeyID, keyID, newPubKeyHex, reason string
		opName, targetDBID, backupFile, backupSHA, expectedRoot    string
		ceremonyID, ceremonyFile, keysFile, keyFile, sigHex        string
		outFile, status                                            string
		quorum, minQuorum, limit                                   int
		ttl                                                        time.Duration
		offline, listKeys, activeOnly, asJSON                      bool
	)
	fs := newFlagSet(name, stderr)
	sf := bindSettingFlags(fs)
	fs.StringVar(&operator, "operator", "", "operator label")
	fs.StringVar(&pubKeyHex, "pubkey", "", "strict 64-lowercase-hex Ed25519 public key")
	fs.StringVar(&oldKeyID, "old-key-id", "", "existing operator signing key id for rotation/revocation")
	fs.StringVar(&keyID, "key-id", "", "operator signing key id to revoke")
	fs.StringVar(&newPubKeyHex, "new-pubkey", "", "new 64-lowercase-hex Ed25519 public key for rotation proposal binding")
	fs.StringVar(&reason, "reason", "", "documented operator reason")
	fs.StringVar(&opName, "operation", "", "ceremony operation (backup_restore, operator_key_rotate, operator_key_revoke, tamper_recovery, rollback_override)")
	fs.StringVar(&targetDBID, "target-db-id", "", "logical target database identifier")
	fs.StringVar(&backupFile, "backup", "", "backup file whose SHA-256 is bound to the ceremony")
	fs.StringVar(&backupSHA, "backup-sha256", "", "64-lowercase-hex SHA-256 (or key-operation binding digest)")
	fs.StringVar(&expectedRoot, "expected-root", "", "optional expected commitments_root 64-hex digest")
	fs.StringVar(&ceremonyID, "ceremony-id", "", "database ceremony id")
	fs.StringVar(&ceremonyFile, "ceremony-file", "", "path to portable ceremony JSON bundle")
	fs.StringVar(&keysFile, "keys-file", "", "path to offline trusted operator keys JSON bundle")
	fs.StringVar(&keyFile, "key-file", "", "path to operator Ed25519 private key file (never pass key on CLI)")
	fs.StringVar(&sigHex, "signature", "", "precomputed 128-lowercase-hex Ed25519 signature")
	fs.StringVar(&outFile, "out", "", "output file for updated portable ceremony JSON")
	fs.StringVar(&status, "status", "", "filter ceremonies by status")
	fs.IntVar(&quorum, "quorum", recoveryapp.DefaultRequiredQuorum, "required distinct approvals (>= 2)")
	fs.IntVar(&minQuorum, "min-quorum", recoveryapp.DefaultRequiredQuorum, "minimum required quorum when verifying (>= 2)")
	fs.IntVar(&limit, "limit", 100, "maximum rows to return")
	fs.DurationVar(&ttl, "ttl", recoveryapp.DefaultCeremonyTTL, "ceremony validity window (<= 168h)")
	fs.BoolVar(&offline, "offline", false, "propose ceremony offline without writing to database")
	fs.BoolVar(&listKeys, "keys", false, "list registered operator signing keys")
	fs.BoolVar(&activeOnly, "active-only", false, "list only active operator signing keys")
	fs.BoolVar(&asJSON, "json", false, "emit JSON output")
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs(name, fs.Args(), stderr) {
		return exitUsage
	}
	isOfflineOp := (sub == "propose" && offline) ||
		(sub == "approve" && ceremonyFile != "" && ceremonyID == "") ||
		(sub == "verify" && keysFile != "")
	cfg := &Config{}
	if !isOfflineOp {
		var err error
		cfg, _, err = sf.Resolve(os.LookupEnv, false)
		if err != nil {
			fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
			return exitUsage
		}
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()
	now := time.Now().UTC()

	switch sub {
	case "register-key":
		if cfg.Database == "" || operator == "" || pubKeyHex == "" {
			fmt.Fprintln(stderr, "circula: recovery-quorum register-key: -database, -operator, and -pubkey are required")
			return exitUsage
		}
		lock, err := acquireLock(cfg.Database + ".lock")
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		defer func() { _ = lock.Release() }()
		k, err := recoveryapp.RegisterOperatorKeyAt(ctx, cfg.Database, operator, pubKeyHex, now)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		if asJSON {
			return writeAGJSON(stdout, k)
		}
		fmt.Fprintf(stdout, "registered operator key %s (%s)\n", k.ID, k.OperatorLabel)
		return exitOK

	case "rotate-key":
		if cfg.Database == "" || oldKeyID == "" || operator == "" || pubKeyHex == "" || reason == "" || ceremonyFile == "" {
			fmt.Fprintln(stderr, "circula: recovery-quorum rotate-key: -database, -old-key-id, -operator, -pubkey, -reason, and -ceremony-file are required")
			return exitUsage
		}
		bundle, err := recoveryapp.LoadPortableCeremony(ceremonyFile)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		lock, err := acquireLock(cfg.Database + ".lock")
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		defer func() { _ = lock.Release() }()
		k, err := recoveryapp.RotateOperatorKeyAt(ctx, cfg.Database, oldKeyID, operator, pubKeyHex, reason, bundle, now)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		if asJSON {
			return writeAGJSON(stdout, k)
		}
		fmt.Fprintf(stdout, "rotated operator key %s -> %s (%s)\n", oldKeyID, k.ID, k.OperatorLabel)
		return exitOK

	case "revoke-key":
		if cfg.Database == "" || keyID == "" || reason == "" || ceremonyFile == "" {
			fmt.Fprintln(stderr, "circula: recovery-quorum revoke-key: -database, -key-id, -reason, and -ceremony-file are required")
			return exitUsage
		}
		bundle, err := recoveryapp.LoadPortableCeremony(ceremonyFile)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		lock, err := acquireLock(cfg.Database + ".lock")
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		defer func() { _ = lock.Release() }()
		if err := recoveryapp.RevokeOperatorKeyAt(ctx, cfg.Database, keyID, reason, bundle, now); err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		if asJSON {
			return writeAGJSON(stdout, map[string]any{"revoked_key_id": keyID, "status": recoveryapp.KeyStatusRevoked, "ceremony_id": bundle.Ceremony.ID})
		}
		fmt.Fprintf(stdout, "revoked operator key %s\n", keyID)
		return exitOK

	case "propose":
		if opName == "" || targetDBID == "" || reason == "" || operator == "" {
			fmt.Fprintln(stderr, "circula: recovery-quorum propose: -operation, -target-db-id, -reason, and -operator are required")
			return exitUsage
		}
		digest := backupSHA
		switch {
		case backupFile != "" && digest != "":
			fmt.Fprintln(stderr, "circula: recovery-quorum propose: supply either -backup or -backup-sha256, not both")
			return exitUsage
		case backupFile != "":
			var err error
			digest, err = sha256FileHex(backupFile)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		case opName == recoveryapp.OpOperatorKeyRotate && digest == "":
			if oldKeyID == "" || newPubKeyHex == "" {
				fmt.Fprintln(stderr, "circula: recovery-quorum propose: operator_key_rotate requires -old-key-id and -new-pubkey (or -backup-sha256)")
				return exitUsage
			}
			digest = recoveryapp.KeyRotationBinding(oldKeyID, newPubKeyHex)
		case opName == recoveryapp.OpOperatorKeyRevoke && digest == "":
			if oldKeyID == "" {
				fmt.Fprintln(stderr, "circula: recovery-quorum propose: operator_key_revoke requires -old-key-id (or -backup-sha256)")
				return exitUsage
			}
			digest = recoveryapp.KeyRevocationBinding(oldKeyID)
		}
		in := recoveryapp.ProposeCeremonyInput{
			Operation:              opName,
			BackupSHA256:           digest,
			TargetDBID:             targetDBID,
			ExpectedCheckpointRoot: expectedRoot,
			RequiredQuorum:         quorum,
			Reason:                 reason,
			ProposedBy:             operator,
			TTL:                    ttl,
		}
		var (
			cer *recoveryapp.RecoveryCeremony
			err error
		)
		if offline || cfg.Database == "" {
			cer, err = recoveryapp.ProposeRecoveryCeremony(ctx, nil, in, now)
		} else {
			lock, lerr := acquireLock(cfg.Database + ".lock")
			if lerr != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, lerr)
				return exitFailure
			}
			defer func() { _ = lock.Release() }()
			cer, err = recoveryapp.ProposeRecoveryCeremonyAt(ctx, cfg.Database, in, now)
		}
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		bundle := &recoveryapp.PortableRecoveryCeremony{
			Version:   recoveryapp.PortableCeremonyVersion,
			Ceremony:  *cer,
			Approvals: []recoveryapp.RecoveryApproval{},
		}
		if ceremonyFile != "" {
			if err := recoveryapp.SavePortableCeremony(ceremonyFile, bundle); err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		}
		if asJSON {
			return writeAGJSON(stdout, bundle)
		}
		fmt.Fprintf(stdout, "proposed recovery ceremony %s (%s, quorum=%d, expires=%s)\n",
			cer.ID, cer.Operation, cer.RequiredQuorum, cer.ExpiresAt.Format(time.RFC3339))
		return exitOK

	case "approve":
		if operator == "" || (ceremonyID == "" && ceremonyFile == "") {
			fmt.Fprintln(stderr, "circula: recovery-quorum approve: -operator and (-ceremony-id or -ceremony-file) are required")
			return exitUsage
		}
		if keyFile == "" && (pubKeyHex == "" || sigHex == "") {
			fmt.Fprintln(stderr, "circula: recovery-quorum approve: supply -key-file OR both -pubkey and -signature")
			return exitUsage
		}
		var (
			bundle *recoveryapp.PortableRecoveryCeremony
			err    error
		)
		if ceremonyFile != "" {
			bundle, err = recoveryapp.LoadPortableCeremony(ceremonyFile)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		} else {
			if cfg.Database == "" {
				fmt.Fprintln(stderr, "circula: recovery-quorum approve: -database is required with -ceremony-id")
				return exitUsage
			}
			bundle, err = recoveryapp.GetPortableCeremonyAt(ctx, cfg.Database, ceremonyID)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		}
		var app *recoveryapp.RecoveryApproval
		if keyFile != "" {
			priv, err := loadEd25519PrivateKeyFile(keyFile)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
			defer clear(priv)
			app, err = recoveryapp.SignRecoveryApproval(bundle.Ceremony, operator, priv, now)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		} else {
			app = &recoveryapp.RecoveryApproval{
				CeremonyID:    bundle.Ceremony.ID,
				OperatorLabel: operator,
				PubKeyHex:     pubKeyHex,
				SignatureHex:  sigHex,
				ApprovedAt:    now,
			}
		}
		if ceremonyID != "" && cfg.Database != "" {
			lock, lerr := acquireLock(cfg.Database + ".lock")
			if lerr != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, lerr)
				return exitFailure
			}
			defer func() { _ = lock.Release() }()
			updated, err := recoveryapp.VerifyAndRecordApprovalAt(ctx, cfg.Database, ceremonyID, *app, now)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
			bundle.Ceremony = *updated
			bundle.Approvals = append(bundle.Approvals, *app)
		} else {
			// Offline approval update: check no duplicate operator/pubkey before appending.
			for _, ex := range bundle.Approvals {
				if ex.OperatorLabel == app.OperatorLabel || ex.PubKeyHex == app.PubKeyHex {
					fmt.Fprintf(stderr, "circula: %s: %v\n", name, recoveryapp.ErrDuplicateApproval)
					return exitFailure
				}
			}
			bundle.Approvals = append(bundle.Approvals, *app)
			if len(bundle.Approvals) >= bundle.Ceremony.RequiredQuorum && bundle.Ceremony.Status == recoveryapp.CeremonyPending {
				bundle.Ceremony.Status = recoveryapp.CeremonyApproved
			}
			dst := outFile
			if dst == "" {
				dst = ceremonyFile
			}
			if err := recoveryapp.SavePortableCeremony(dst, bundle); err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		}
		if asJSON {
			return writeAGJSON(stdout, bundle)
		}
		fmt.Fprintf(stdout, "recorded approval by %s for ceremony %s (approvals=%d/%d status=%s)\n",
			app.OperatorLabel, bundle.Ceremony.ID, len(bundle.Approvals), bundle.Ceremony.RequiredQuorum, bundle.Ceremony.Status)
		return exitOK

	case "verify":
		if ceremonyFile == "" {
			fmt.Fprintln(stderr, "circula: recovery-quorum verify: -ceremony-file is required")
			return exitUsage
		}
		bundle, err := recoveryapp.LoadPortableCeremony(ceremonyFile)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		var keys []recoveryapp.OperatorSigningKey
		if keysFile != "" {
			keys, err = recoveryapp.LoadOperatorKeysFile(keysFile)
		} else if cfg.Database != "" {
			keys, err = recoveryapp.ListOperatorKeysAt(ctx, cfg.Database, false)
		} else {
			fmt.Fprintln(stderr, "circula: recovery-quorum verify: -keys-file or -database is required")
			return exitUsage
		}
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		digest := backupSHA
		if backupFile != "" {
			digest, err = sha256FileHex(backupFile)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
		}
		exp := recoveryapp.VerifyCeremonyExpectation{
			BackupSHA256:           digest,
			TargetDBID:             targetDBID,
			ExpectedCheckpointRoot: expectedRoot,
			MinQuorum:              minQuorum,
		}
		if opName != "" {
			exp.AllowedOperations = []string{opName}
		}
		qv, err := recoveryapp.VerifyCeremonyQuorum(bundle, keys, exp, now)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		if asJSON {
			return writeAGJSON(stdout, qv)
		}
		fmt.Fprintf(stdout, "verified ceremony %s: %d/%d operators (%s)\n",
			qv.CeremonyID, len(qv.VerifiedOperators), qv.RequiredQuorum, strings.Join(qv.VerifiedOperators, ", "))
		return exitOK

	case "list":
		if cfg.Database == "" {
			fmt.Fprintln(stderr, "circula: recovery-quorum list: -database is required")
			return exitUsage
		}
		if listKeys {
			keys, err := recoveryapp.ListOperatorKeysAt(ctx, cfg.Database, activeOnly)
			if err != nil {
				fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
				return exitFailure
			}
			if asJSON {
				return writeAGJSON(stdout, keys)
			}
			for _, k := range keys {
				fmt.Fprintf(stdout, "%s  %s  %s  %s\n", k.ID, k.OperatorLabel, k.Status, k.PubKeyHex)
			}
			return exitOK
		}
		cers, err := recoveryapp.ListRecoveryCeremoniesAt(ctx, cfg.Database, status, limit)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		if asJSON {
			return writeAGJSON(stdout, cers)
		}
		for _, c := range cers {
			fmt.Fprintf(stdout, "%s  %s  %s  approvals=%d/%d  target=%s\n",
				c.Ceremony.ID, c.Ceremony.Operation, c.Ceremony.Status, len(c.Approvals), c.Ceremony.RequiredQuorum, c.Ceremony.TargetDBID)
		}
		return exitOK

	default:
		fmt.Fprint(stderr, recoveryQuorumUsage)
		return exitUsage
	}
}

func cmdRecoveryRestore(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "recovery-restore"
	var (
		backupPath, ceremonyFile, keysFile, targetDBID, instanceID, operator string
		targetPath, ceremonyDB, cpFile, pkFile, receiptOut                   string
		cpQuorum                                                             int
		asJSON                                                               bool
	)
	fs := newFlagSet(name, stderr)
	sf := bindSettingFlags(fs)
	fs.StringVar(&backupPath, "backup", "", "path to encrypted CIRCBK1 (or synthetic plaintext) backup file")
	fs.StringVar(&ceremonyFile, "ceremony-file", "", "path to 2-of-3 approved portable recovery ceremony JSON")
	fs.StringVar(&keysFile, "keys-file", "", "path to trusted operator signing keys JSON")
	fs.StringVar(&targetDBID, "target-db-id", "", "logical target database identifier bound in ceremony")
	fs.StringVar(&instanceID, "instance-id", "", "instance identifier for StateCommitment domain context")
	fs.StringVar(&operator, "operator", "", "attributable executing operator label")
	fs.StringVar(&targetPath, "target", "", "target database path (defaults to configured -database)")
	fs.StringVar(&ceremonyDB, "ceremony-db", "", "optional external ceremony database for single-use nonce tracking")
	fs.StringVar(&cpFile, "checkpoint", "", "optional external checkpoints JSON bundle")
	fs.StringVar(&pkFile, "checkpoint-pubkeys", "", "optional trusted checkpoint signer keys JSON")
	fs.IntVar(&cpQuorum, "checkpoint-quorum", recoveryapp.DefaultRequiredQuorum, "quorum threshold for quorum checkpoints")
	fs.StringVar(&receiptOut, "receipt-out", "", "optional path to write restore receipt JSON")
	fs.BoolVar(&asJSON, "json", false, "emit JSON output")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs(name, fs.Args(), stderr) {
		return exitUsage
	}
	lookup := os.LookupEnv
	if targetPath != "" {
		baseLookup := lookup
		lookup = func(key string) (string, bool) {
			if v, ok := baseLookup(key); ok && v != "" {
				return v, true
			}
			if key == envName("database") {
				return targetPath, true
			}
			return "", false
		}
	}
	cfg, _, err := sf.Resolve(lookup, false)
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return exitUsage
	}
	if targetPath == "" {
		targetPath = cfg.Database
	}
	if backupPath == "" || ceremonyFile == "" || keysFile == "" || targetDBID == "" || instanceID == "" || operator == "" || targetPath == "" {
		fmt.Fprintln(stderr, "circula: recovery-restore: -backup, -ceremony-file, -keys-file, -target-db-id, -instance-id, -operator, and -target (or -database) are required")
		return exitUsage
	}

	ceremony, err := recoveryapp.LoadPortableCeremony(ceremonyFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	keys, err := recoveryapp.LoadOperatorKeysFile(keysFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	singleCPs, quorumCPs, cpPKs, err := loadCheckpointInputs(cpFile, pkFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}

	ctx, stop := withInterrupt(ctx)
	defer stop()
	lock, err := acquireLock(targetPath + ".lock")
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	defer func() { _ = lock.Release() }()

	receipt, err := recoveryapp.ExecuteAuthorizedRestore(ctx, recoveryapp.AuthorizedRestoreOptions{
		BackupPath:          backupPath,
		BackupEncryptionKey: cfg.BackupEncryptionKey,
		TargetDBPath:        targetPath,
		TargetDBID:          targetDBID,
		InstanceID:          instanceID,
		Ceremony:            ceremony,
		CeremonyDBPath:      ceremonyDB,
		OperatorKeys:        keys,
		SingleCheckpoints:   singleCPs,
		QuorumCheckpoints:   quorumCPs,
		CheckpointPubKeys:   cpPKs,
		CheckpointQuorum:    cpQuorum,
		OperatorExecutor:    operator,
		ReceiptPath:         receiptOut,
		Now:                 time.Now().UTC(),
	})
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	if asJSON {
		return writeAGJSON(stdout, receipt)
	}
	fmt.Fprintf(stdout, "restore completed: ceremony=%s operators=%s commitments_root=%s checkpoint_verified=%v\n",
		receipt.CeremonyID, strings.Join(receipt.VerifiedOperators, ","), receipt.RestoredCommitmentsRoot, receipt.CheckpointVerified)
	return exitOK
}

func cmdRecoveryResume(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "recovery-resume"
	var (
		inspectFlag, applyFlag, allowRollback, asJSON                bool
		choose, ceremonyFile, keysFile, targetDBID, instanceID, oper string
		cpFile, pkFile, receiptOut                                   string
		cpQuorum                                                     int
	)
	cfg, rest, code, done := resolveFlags(name, args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&inspectFlag, "inspect", false, "read-only inspection of interrupted restore artifacts")
		fs.BoolVar(&applyFlag, "apply", false, "apply verified recovery choice with 2-of-3 ceremony")
		fs.StringVar(&choose, "choose", "", "explicit recovery choice: keep_live or rollback_to_previous")
		fs.StringVar(&ceremonyFile, "ceremony-file", "", "path to 2-of-3 approved portable recovery ceremony JSON")
		fs.StringVar(&keysFile, "keys-file", "", "path to trusted operator signing keys JSON")
		fs.StringVar(&targetDBID, "target-db-id", "", "logical target database identifier bound in ceremony")
		fs.StringVar(&instanceID, "instance-id", "default", "instance identifier for StateCommitment domain context")
		fs.StringVar(&oper, "operator", "", "attributable executing operator label")
		fs.StringVar(&cpFile, "checkpoint", "", "optional external checkpoints JSON bundle")
		fs.StringVar(&pkFile, "checkpoint-pubkeys", "", "optional trusted checkpoint signer keys JSON")
		fs.IntVar(&cpQuorum, "checkpoint-quorum", recoveryapp.DefaultRequiredQuorum, "quorum threshold for quorum checkpoints")
		fs.BoolVar(&allowRollback, "allow-rollback", false, "allow rollback override when authorized by 2-of-3 rollback_override ceremony")
		fs.StringVar(&receiptOut, "receipt-out", "", "optional path to write recovery receipt JSON")
		fs.BoolVar(&asJSON, "json", false, "emit JSON output")
	})
	if done {
		return code
	}
	if !noExtraArgs(name, rest, stderr) {
		return exitUsage
	}
	if cfg.Database == "" {
		fmt.Fprintln(stderr, "circula: recovery-resume: -database is required")
		return exitUsage
	}
	if inspectFlag && applyFlag {
		fmt.Fprintln(stderr, "circula: recovery-resume: specify either -inspect or -apply, not both")
		return exitUsage
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()
	now := time.Now().UTC()

	if !applyFlag {
		rep, err := recoveryapp.InspectInterruptedRestore(ctx, cfg.Database, instanceID, now)
		if err != nil {
			fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
			return exitFailure
		}
		if asJSON {
			return writeAGJSON(stdout, rep)
		}
		fmt.Fprintf(stdout, "interrupted=%v marker_present=%v live_ok=%v previous_ok=%v recommendation=%s\n",
			rep.Interrupted, rep.MarkerPresent, rep.Live.AllOK, rep.Previous.AllOK, rep.Recommendation)
		return exitOK
	}

	if choose == "" || ceremonyFile == "" || keysFile == "" || targetDBID == "" || oper == "" {
		fmt.Fprintln(stderr, "circula: recovery-resume -apply: -choose, -ceremony-file, -keys-file, -target-db-id, and -operator are required")
		return exitUsage
	}
	ceremony, err := recoveryapp.LoadPortableCeremony(ceremonyFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	keys, err := recoveryapp.LoadOperatorKeysFile(keysFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	singleCPs, quorumCPs, cpPKs, err := loadCheckpointInputs(cpFile, pkFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	lock, err := acquireLock(cfg.Database + ".lock")
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	defer func() { _ = lock.Release() }()

	receipt, err := recoveryapp.RecoverInterruptedRestore(ctx, cfg.Database, recoveryapp.RestoreRecoveryPlan{
		Choice:            recoveryapp.RestoreRecoveryChoice(choose),
		TargetDBID:        targetDBID,
		InstanceID:        instanceID,
		Executor:          oper,
		SingleCheckpoints: singleCPs,
		QuorumCheckpoints: quorumCPs,
		CheckpointPubKeys: cpPKs,
		CheckpointQuorum:  cpQuorum,
		AllowRollback:     allowRollback,
		ReceiptPath:       receiptOut,
	}, ceremony, keys, now)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	if asJSON {
		return writeAGJSON(stdout, receipt)
	}
	fmt.Fprintf(stdout, "recovered interrupted restore: choice=%s ceremony=%s commitments_root=%s\n",
		receipt.Choice, receipt.CeremonyID, receipt.CommitmentsRoot)
	return exitOK
}

func cmdIncidentInvestigate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "incident-investigate"
	var (
		instanceID, cpFile, pkFile string
		cpQuorum                   int
		checkMigrations, asJSON    bool
	)
	cfg, rest, code, done := resolveFlags(name, args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&instanceID, "instance-id", "default", "instance identifier for StateCommitment domain context")
		fs.StringVar(&cpFile, "checkpoints", "", "optional external checkpoints JSON bundle")
		fs.StringVar(&pkFile, "pubkeys", "", "optional trusted checkpoint signer keys JSON")
		fs.IntVar(&cpQuorum, "quorum", recoveryapp.DefaultRequiredQuorum, "quorum threshold for quorum checkpoints")
		fs.BoolVar(&checkMigrations, "check-migrations", false, "verify migration contiguity and dry-run upgrade on an isolated copy")
		fs.BoolVar(&asJSON, "json", false, "emit JSON output")
	})
	if done {
		return code
	}
	if !noExtraArgs(name, rest, stderr) {
		return exitUsage
	}
	if cfg.Database == "" {
		fmt.Fprintln(stderr, "circula: incident-investigate: -database is required")
		return exitUsage
	}
	singleCPs, quorumCPs, cpPKs, err := loadCheckpointInputs(cpFile, pkFile)
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	ctx, stop := withInterrupt(ctx)
	defer stop()

	rep, err := recoveryapp.InvestigateIncident(ctx, cfg.Database, recoveryapp.InvestigateOptions{
		InstanceID:        instanceID,
		SingleCheckpoints: singleCPs,
		QuorumCheckpoints: quorumCPs,
		CheckpointPubKeys: cpPKs,
		CheckpointQuorum:  cpQuorum,
		CheckMigrations:   checkMigrations,
		Now:               time.Now().UTC(),
	})
	if err != nil {
		fmt.Fprintf(stderr, "circula: %s: %v\n", name, err)
		return exitFailure
	}
	if asJSON {
		return writeAGJSON(stdout, rep)
	}
	fmt.Fprintf(stdout, "clean=%v integrity=%s fk_violations=%d schema=v%d/v%d platform_audit_ok=%v overdue_break_glass=%d\n",
		rep.Clean, rep.IntegrityCheck, rep.ForeignKeyViolations, rep.SchemaVersion, rep.BinarySchemaVersion,
		rep.PlatformAuditOK, rep.BreakGlass.OverdueReports)
	return exitOK
}
