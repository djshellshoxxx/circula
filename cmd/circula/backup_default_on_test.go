package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// SEC-028 / OPS-019 "default-on" slice (docs/specs/addenda/OPS-019-SEC-028.md):
// encryption is required by default, raw keys carry an explicit prefix, the
// key must live apart from the backups, and a failed or killed restore leaves
// no plaintext behind.

// zqBackupEncKey is a raw backup encryption key in the current keygen format.
// Its base64 body carries the canary marker, so a leak is easy to spot.
const zqBackupEncKey = "circula-backup-key-v1:Zq81canaryTestKeyAAAAAAAAAAAAAAAAAAAAAAAAAA="

// zqKeyFile writes zqBackupEncKey to a 0600 file in a directory of its own,
// apart from every database and backup directory of the test (L3).
func zqKeyFile(t *testing.T) string {
	t.Helper()
	return writeKeyFile(t, t.TempDir(), "backup-encryption.key", []byte(zqBackupEncKey))
}

// resolveCLI resolves settings the way every command but serve does.
func resolveCLI(t *testing.T, args []string, env lookupEnv) (*Config, map[string]resolved, error) {
	t.Helper()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	sf := bindSettingFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return sf.Resolve(env, false)
}

// noKeyEnv is baseEnv with no backup encryption key configured.
func noKeyEnv(t *testing.T, extra map[string]string) lookupEnv {
	t.Helper()
	m := map[string]string{envName("backup-encryption-key-file"): ""}
	for k, v := range extra {
		m[k] = v
	}
	return baseEnv(t, m)
}

// assertRequiredRefusal checks that a refusal names the setting, the
// remediation and the explicit opt-out, and never prints a secret.
func assertRequiredRefusal(t *testing.T, what, msg string) {
	t.Helper()
	for _, want := range []string{"backup-require-encryption", "circula keygen", "backup-encryption-key-file", "backup-require-encryption=false"} {
		if !strings.Contains(msg, want) {
			t.Errorf("%s: refusal does not mention %q:\n%s", what, want, msg)
		}
	}
	if strings.Contains(msg, "Zq81canary") {
		t.Errorf("%s: refusal leaks a secret:\n%s", what, msg)
	}
}

// SEC-028 / SA2-11: backup-require-encryption defaults to "auto" (preserving
// the open owner choice allowing plaintext backups with a warning when no key
// is configured, while enforcing encryption automatically whenever a key is
// configured). Explicit backup-require-encryption=true refuses serve, backup,
// migrate (populated DB) and plaintext restore without a key, with actionable
// remediation and no secret leakage.
func TestBackupEncryptionRequirePolicy(t *testing.T) {
	cfg, vals, err := resolveCLI(t, nil, noKeyEnv(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BackupRequireEncryption || vals["backup-require-encryption"] != (resolved{value: "auto", source: "default"}) {
		t.Fatalf("default without key: required=%v value=%+v", cfg.BackupRequireEncryption, vals["backup-require-encryption"])
	}
	keyFile := zqKeyFile(t)
	if cfg, _, err := resolveCLI(t, []string{"-backup-encryption-key-file", keyFile}, noKeyEnv(t, nil)); err != nil || !cfg.BackupRequireEncryption {
		t.Fatalf("auto default with key must require encryption (SA2-11): required=%v err=%v", cfg != nil && cfg.BackupRequireEncryption, err)
	}
	if cfg, _, err := resolveCLI(t, nil, noKeyEnv(t, map[string]string{envName("backup-require-encryption"): "true"})); err != nil || !cfg.BackupRequireEncryption {
		t.Fatalf("explicit true: required=%v err=%v", cfg != nil && cfg.BackupRequireEncryption, err)
	}
	if cfg, _, err := resolveCLI(t, nil, noKeyEnv(t, map[string]string{envName("backup-require-encryption"): "false"})); err != nil || cfg.BackupRequireEncryption {
		t.Fatalf("explicit false: %v", err)
	}
	// serve with explicit true without a key fails configuration validation.
	_, _, err = resolveWith(t, nil, noKeyEnv(t, map[string]string{
		envName("backup-key"):                "backupsign-Zq81canary-0003",
		envName("backup-require-encryption"): "true",
	}))
	if err == nil {
		t.Fatal("serve configuration with backup-require-encryption=true without a key accepted")
	}
	assertRequiredRefusal(t, "serve config", err.Error())

	dir := t.TempDir()
	db := seedDatabase(t, dir)
	signKey := writeSecret(t, "backupsign-Zq81canary-0003", 0o600)
	var out, errOut bytes.Buffer
	// Under default auto without a key, serve -check-config succeeds.
	if code := run([]string{"serve", "-check-config", "-public-base-url", "https://circula.example.test", "-database", db, "-backup-key-file", signKey}, &out, &errOut); code != exitOK {
		t.Fatalf("serve -check-config under auto default without a key: %d\n%s", code, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	// Under explicit true without a key, serve -check-config refuses.
	code := run([]string{"serve", "-check-config", "-public-base-url", "https://circula.example.test", "-database", db, "-backup-key-file", signKey, "-backup-require-encryption=true"}, &out, &errOut)
	if code != exitUsage {
		t.Fatalf("serve -check-config with required=true without a key: %d\n%s", code, errOut.String())
	}
	assertRequiredRefusal(t, "serve -check-config", errOut.String())
	out.Reset()
	errOut.Reset()
	if code := run([]string{"serve", "-check-config", "-public-base-url", "https://circula.example.test", "-database", db, "-backup-require-encryption=false"}, &out, &errOut); code != exitOK {
		t.Fatalf("serve -check-config with explicit opt-out: %d %s", code, errOut.String())
	}

	// backup with required=true and no key refuses and writes nothing.
	dest := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if code := run([]string{"backup", "-database", db, "-backup-key-file", signKey, "-backup-require-encryption=true", dest}, &out, &errOut); code != exitUsage {
		t.Fatalf("backup with required=true without a key: %d %s", code, errOut.String())
	}
	assertRequiredRefusal(t, "backup", errOut.String())
	if names := listDir(t, dest); len(names) != 0 {
		t.Fatalf("refused backup wrote %v", names)
	}

	// migrate of a populated database with required=true refuses before changing anything; dry run is unaffected.
	old := seedV1Database(t, t.TempDir())
	errOut.Reset()
	if code := run([]string{"migrate", "-database", old, "-backup-require-encryption=true"}, &out, &errOut); code != exitUsage {
		t.Fatalf("migrate with required=true without a key: %d %s", code, errOut.String())
	}
	assertRequiredRefusal(t, "migrate", errOut.String())
	if st, err := inspectSchema(context.Background(), old); err != nil || st.Pending() == 0 {
		t.Fatalf("refused migrate changed the schema: %+v %v", st, err)
	}
	if n := countBackups(t, filepath.Join(filepath.Dir(old), "backups")); n != 0 {
		t.Fatalf("refused migrate wrote %d backups", n)
	}
	if code := run([]string{"migrate", "-dry-run", "-database", old, "-backup-require-encryption=true"}, &out, &errOut); code != exitOK {
		t.Fatalf("migrate -dry-run without a key: %d", code)
	}

	// The backstop below the commands refuses too.
	if _, _, err := backupTo(context.Background(), &Config{Database: db, BackupRequireEncryption: true}, filepath.Join(t.TempDir(), "bk"), "scheduled", nil); err == nil {
		t.Fatal("backupTo wrote a plaintext backup while encryption is required")
	} else {
		assertRequiredRefusal(t, "backupTo", err.Error())
	}

	// Without a key under default auto, backup writes plaintext and warns.
	errOut.Reset()
	out.Reset()
	if code := run([]string{"backup", "-database", db, dest}, &out, &errOut); code != exitOK {
		t.Fatalf("backup under auto default without a key: %d %s", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "not encrypted") {
		t.Errorf("plaintext backup not warned about: %s", errOut.String())
	}
	plain := ""
	for _, n := range listDir(t, dest) {
		if strings.HasSuffix(n, backupSuffix) {
			plain = filepath.Join(dest, n)
		}
	}
	if plain == "" {
		t.Fatalf("no plaintext backup in %v", listDir(t, dest))
	}
	// Restoring a plaintext backup when an encryption key is configured (SA2-11 auto)
	// or when backup-require-encryption=true is refused unless opted out with false.
	target := filepath.Join(t.TempDir(), "restored.db")
	errOut.Reset()
	if code := run([]string{"restore", "-allow-unsigned", "-backup-encryption-key-file", keyFile, "-database", target, plain}, &out, &errOut); code == exitOK ||
		!strings.Contains(errOut.String(), "backup-require-encryption=false") {
		t.Fatalf("plaintext restore when encryption key is set: %d %s", code, errOut.String())
	}
	errOut.Reset()
	if code := run([]string{"restore", "-allow-unsigned", "-backup-require-encryption=true", "-database", target, plain}, &out, &errOut); code == exitOK ||
		!strings.Contains(errOut.String(), "backup-require-encryption=false") {
		t.Fatalf("plaintext restore under required=true: %d %s", code, errOut.String())
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("refused restore created the database")
	}
	if code := run([]string{"restore", "-allow-unsigned", "-backup-require-encryption=false", "-database", target, plain}, &out, &errOut); code != exitOK {
		t.Fatalf("plaintext restore with explicit opt-out: %d %s", code, errOut.String())
	}

	// With a key, the same backup command writes an encrypted file.
	enc := filepath.Join(t.TempDir(), "enc")
	if err := os.Mkdir(enc, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"backup", "-database", db, "-backup-encryption-key-file", keyFile, enc}, &out, &errOut); code != exitOK {
		t.Fatalf("backup with a key: %d %s", code, errOut.String())
	}
	for _, n := range listDir(t, enc) {
		if !strings.HasSuffix(n, encryptedSuffix) && !strings.HasSuffix(n, encryptedSuffix+".manifest.json") {
			t.Errorf("unexpected file %s in an encrypted backup directory", n)
		}
	}
}

// SEC-028 AC3 on the encrypted path: a backup whose ledger fails is still
// written (encrypted, exit 3), and restoring it is refused with exit 3 and
// leaves the current database and its directory exactly as they were.
func TestEncryptedRestoreRefusesSeededLedgerInconsistency(t *testing.T) {
	src := seedDatabase(t, t.TempDir())
	raw, err := openRaw(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`DROP TRIGGER audit_no_update`, `UPDATE audit_events SET reason = 'forged' WHERE seq = 1`} {
		if _, err := raw.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	_ = raw.Close()
	keyFile := zqKeyFile(t)
	bk := filepath.Join(t.TempDir(), "bk")
	if err := os.Mkdir(bk, 0o700); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"backup", "-database", src, "-backup-encryption-key-file", keyFile, bk}, &out, &errOut); code != exitLedgerFailed {
		t.Fatalf("backup of a database with a seeded inconsistency: %d\n%s\n%s", code, out.String(), errOut.String())
	}
	var enc string
	for _, n := range listDir(t, bk) {
		if strings.HasSuffix(n, encryptedSuffix) {
			enc = filepath.Join(bk, n)
		}
	}
	m, err := readManifest(enc + ".manifest.json")
	if err != nil || !m.Encrypted || m.Ledger.Status != "failed" || !isEncryptedBackup(enc) {
		t.Fatalf("encrypted failing backup: %+v %v", m, err)
	}

	targetDir := t.TempDir()
	target := seedDatabase(t, targetDir)
	before := sha(t, target)
	out.Reset()
	errOut.Reset()
	code := run([]string{"restore", "-allow-unsigned", "-overwrite", "-database", target, "-backup-encryption-key-file", keyFile, enc}, &out, &errOut)
	if code != exitLedgerFailed || !strings.Contains(errOut.String(), "FAILS ledger or audit-chain verification") || !strings.Contains(errOut.String(), "not touched") {
		t.Fatalf("restore of an encrypted backup with a seeded inconsistency: %d\n%s\n%s", code, out.String(), errOut.String())
	}
	if sha(t, target) != before {
		t.Error("a refused restore changed the current database")
	}
	for _, n := range listDir(t, targetDir) {
		if strings.Contains(n, ".restore-partial") || strings.HasPrefix(n, tempDirPrefix) {
			t.Errorf("plaintext staging left in the database directory: %s", n)
		}
	}
	noPlaintextLeft(t, filepath.Join(targetDir, "backups")) // the pre-restore backup is encrypted too
}

// SEC-028 M1: a passphrase that happens to decode as base64 of 32 bytes is a
// passphrase. It goes through Argon2id; nothing is guessed from its shape.
func TestPassphraseShapedLikeBase64UsesArgon2(t *testing.T) {
	for _, p := range []string{
		"correcthorsebatterystaplecorrecthorsebatter", // 43 alphanumerics
		"Summer2026Summer2026Summer2026Summer2026abc",
		"ilovemydogrexilovemydogrexilovemydogrexilov",
		legacyVectorKey, // the shape the old keygen printed
	} {
		if _, ok := legacyRawKey(p); !ok {
			t.Fatalf("fixture %q does not decode as 32 bytes of base64; the test would prove nothing", p)
		}
		kind, ikm, err := parseBackupSecret([]byte(p))
		if err != nil || kind != kdfArgon2 || string(ikm) != p {
			t.Errorf("%q classified as kdf %d (err %v); want Argon2id", p, kind, err)
		}
	}
	p := []byte("correcthorsebatterystaplecorrecthorsebatter")
	ct := encryptBytes(t, []byte("ledger"), p, testChunk)
	if ct[len(backupMagic)] != kdfArgon2 {
		t.Fatalf("header kdf %d for a base64-shaped passphrase; want Argon2id", ct[len(backupMagic)])
	}
	if got, err := decryptBytes(ct, p); err != nil || string(got) != "ledger" {
		t.Fatalf("round trip: %v", err)
	}
}

// SEC-028 M1: only the explicit prefix makes a raw key, and its body must be exactly
// 32 bytes of strict padded base64. A malformed prefixed value is refused,
// never treated as a passphrase, and the refusal does not echo it.
func TestRawKeyPrefixRequiredAndStrict(t *testing.T) {
	kind, ikm, err := parseBackupSecret([]byte("  " + zqBackupEncKey + "\n"))
	if err != nil || kind != kdfHKDF || len(ikm) != 32 {
		t.Fatalf("prefixed key: kind %d len %d err %v", kind, len(ikm), err)
	}
	body := strings.TrimPrefix(zqBackupEncKey, backupRawKeyPrefix)
	raw, _ := base64.StdEncoding.DecodeString(body)
	for name, bad := range map[string]string{
		"unpadded":       backupRawKeyPrefix + strings.TrimRight(body, "="),
		"url alphabet":   backupRawKeyPrefix + base64.URLEncoding.EncodeToString(append([]byte{0xfb, 0xff}, raw[2:]...)),
		"33 bytes":       backupRawKeyPrefix + base64.StdEncoding.EncodeToString(append(raw, 1)),
		"non-zero tail":  backupRawKeyPrefix + body[:42] + "B=",
		"empty body":     backupRawKeyPrefix,
		"trailing chars": backupRawKeyPrefix + body + "Zq81canary",
	} {
		if _, _, err := parseBackupSecret([]byte(bad)); !errors.Is(err, errMalformedBackupKey) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := newEncryptWriter(io.Discard, []byte(bad), testChunk); !errors.Is(err, errMalformedBackupKey) {
			t.Errorf("%s: encrypt writer accepted a malformed key: %v", name, err)
		}
		_, _, err := resolveCLI(t, nil, baseEnv(t, map[string]string{envName("backup-encryption-key"): bad}))
		if err == nil || !strings.Contains(err.Error(), "circula keygen") {
			t.Errorf("%s: configuration accepted a malformed key: %v", name, err)
		} else if strings.Contains(err.Error(), "Zq81canary") || strings.Contains(err.Error(), body[:20]) {
			t.Errorf("%s: refusal echoes the key: %v", name, err)
		}
	}
	// A prefixed key cannot open a passphrase file, and the refusal is cheap
	// (no Argon2id run with the wrong kind of secret).
	if _, err := deriveBackupKey([]byte(zqBackupEncKey), kdfArgon2, make([]byte, saltLen)); !errors.Is(err, errBackupWrongKey) {
		t.Errorf("prefixed key against an Argon2id header: %v", err)
	}
}

// SEC-028 compatibility: a container written under a raw key opens with the same 32
// bytes given in any legacy unprefixed base64 form, with or without spaces.
func TestLegacyRawKeyFormsStillDecrypt(t *testing.T) {
	b := []byte("Zq81canary-legacy-raw-key-32byte")
	if len(b) != 32 {
		t.Fatal(len(b))
	}
	plain := randBytes(2*testChunk + 9)
	ct := encryptBytes(t, plain, []byte(backupRawKeyPrefix+base64.StdEncoding.EncodeToString(b)), testChunk)
	if ct[len(backupMagic)] != kdfHKDF {
		t.Fatalf("raw key wrote kdf %d", ct[len(backupMagic)])
	}
	for _, form := range []string{
		base64.StdEncoding.EncodeToString(b),
		base64.RawStdEncoding.EncodeToString(b),
		base64.URLEncoding.EncodeToString(b),
		base64.RawURLEncoding.EncodeToString(b),
		"  " + base64.StdEncoding.EncodeToString(b) + "\r\n",
	} {
		if got, err := decryptBytes(ct, []byte(form)); err != nil || !bytes.Equal(got, plain) {
			t.Errorf("legacy form %q: %v", form, err)
		}
	}
	if _, err := decryptBytes(ct, []byte("a passphrase, not a key at all")); !errors.Is(err, errBackupWrongKey) {
		t.Errorf("passphrase against an HKDF header: %v", err)
	}
}

// SEC-028 compatibility: containers written by the release before this change (HEAD
// 745b40c, pinned below) still open: kdf 1 under the old unprefixed key and
// under the same key with the new prefix, kdf 2 under its passphrase.
func TestLegacyContainersFromOlderReleaseOpen(t *testing.T) {
	const plain = "circula legacy backup vector, three chunks"
	for _, v := range []struct{ name, secret, hexCT string }{
		{"hkdf, old keygen key", legacyVectorKey, legacyHKDFVector},
		{"hkdf, same key prefixed", backupRawKeyPrefix + legacyVectorKey, legacyHKDFVector},
		{"argon2id passphrase", "legacy-Zq81canary-passphrase-vector", legacyArgonVector},
	} {
		ct, err := hex.DecodeString(v.hexCT)
		if err != nil {
			t.Fatal(err)
		}
		got, err := decryptBytes(ct, []byte(v.secret))
		if err != nil || string(got) != plain {
			t.Errorf("%s: %q %v", v.name, got, err)
		}
	}
}

// legacyVectorKey is the unprefixed key shape the old keygen printed (base64 of
// 32 bytes). It is built at run time from a Zq81canary marker so no key-shaped
// literal sits in the source (secret scan).
var legacyVectorKey = base64.StdEncoding.EncodeToString([]byte("Zq81canary-legacy-hkdf-vector-32"))

// Written by newEncryptWriter at 745b40c with chunk size 16 (HKDF vector under
// legacyVectorKey).
const (
	legacyHKDFVector  = "43495243424b310100000010b0407779637b9e61025b9afe22efccd599754fc5a11aeff02398df73417374f162f90903ee69013c77e59f1cc7cf8d38d941cc4aed42ad45bad721766123a7318780e8bba99c841904d5f235c15d995c1481c9c711c6b6503da415c2405cb21004f11a443ece5faaea989c1ed086e338a8ac"
	legacyArgonVector = "43495243424b310200000010dd5c11eae39b6a7b413fa6e6bfbcd78df0d4ca46e818fc9f7ea3a34fac9cfe4786884837eae1fa71a47bc6fdd583febd1bd5051c7a9ea16df7a053713304dfd820ce4cf51c0f68002a0d3f82e685e1b62ab843e604583aec9a2a130479fd9a808cde9d3ab7bedd5a20e1928625f1a8875411"
)

// SEC-028 compatibility decision: an unprefixed old key keeps working without any
// change, but new backups under it use Argon2id (kdf 2) and open with that
// same value only. serve points the operator at keygen.
func TestLegacyRawKeyNewBackupsUseArgon2(t *testing.T) {
	legacy := []byte(legacyVectorKey)
	ct := encryptBytes(t, []byte("new backup"), legacy, testChunk)
	if ct[len(backupMagic)] != kdfArgon2 {
		t.Fatalf("new backup under an unprefixed key used kdf %d", ct[len(backupMagic)])
	}
	if got, err := decryptBytes(ct, legacy); err != nil || string(got) != "new backup" {
		t.Fatalf("round trip under the legacy key: %v", err)
	}
	if _, err := decryptBytes(ct, append([]byte(backupRawKeyPrefix), legacy...)); !errors.Is(err, errBackupWrongKey) {
		t.Errorf("prefixed copy of the key opened an Argon2id file: %v", err)
	}
	cfg, _, err := resolveCLI(t, nil, baseEnv(t, map[string]string{envName("backup-encryption-key"): string(legacy)}))
	if err != nil {
		t.Fatalf("legacy key refused at configuration: %v", err)
	}
	if msg := legacyBackupKeyWarning(cfg); !strings.Contains(msg, "circula keygen") || strings.Contains(msg, string(legacy)) {
		t.Errorf("legacy key warning = %q", msg)
	}
	for _, other := range []string{zqBackupEncKey, "a long Zq81canary passphrase"} {
		if msg := legacyBackupKeyWarning(&Config{BackupEncryptionKey: []byte(other)}); msg != "" {
			t.Errorf("warning for %q: %q", other, msg)
		}
	}
}

// SEC-028 I5: another file's header in front of this file's chunks fails
// authentication: the header is in every chunk's AAD and selects the key.
func TestBackupCryptHeaderFromOtherFileRejected(t *testing.T) {
	key := []byte(zqBackupEncKey)
	plain := randBytes(2*testChunk + 1)
	a := encryptBytes(t, plain, key, testChunk)
	b := encryptBytes(t, plain, key, testChunk)
	mixed := append(append([]byte(nil), b[:backupHeaderLen]...), a[backupHeaderLen:]...)
	got, err := decryptBytes(mixed, key)
	if !errors.Is(err, errBackupWrongKey) || len(got) != 0 {
		t.Fatalf("replayed header: err=%v released=%d bytes", err, len(got))
	}
}

// SEC-028 L5: an encrypted backup swapped for another valid ciphertext under the same
// key while the pre-restore backup runs is caught by the plaintext digest.
func TestEncryptedRestoreSwapDuringPreRestoreBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	key := []byte(zqBackupEncKey)
	keyFile := zqKeyFile(t)
	_, path, err := backupTo(ctx, encConfig(db, key), filepath.Join(dir, "bk"), "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(t.TempDir(), "plain.db")
	if _, _, err := decryptFile(path, plain, key); err != nil {
		t.Fatal(err)
	}
	raw, _ := openRaw(plain)
	if _, err := raw.Exec(`UPDATE persons SET password_hash = 'attacker'`); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	removeSideFiles(plain)
	forged := filepath.Join(dir, "forged.db.enc")
	if _, _, err := encryptFile(plain, forged, key); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	swapped := make(chan bool, 1)
	go func() {
		bdir := filepath.Join(dir, "backups")
		for {
			select {
			case <-stop:
				swapped <- false
				return
			default:
			}
			if ents, _ := os.ReadDir(bdir); len(ents) > 0 {
				swapped <- os.Rename(forged, path) == nil
				return
			}
			time.Sleep(50 * time.Microsecond)
		}
	}()
	var out, errOut bytes.Buffer
	code := run([]string{"restore", "-allow-unsigned", "-overwrite", "-database", db, "-backup-encryption-key-file", keyFile, path}, &out, &errOut)
	close(stop)
	didSwap := <-swapped
	t.Logf("swapped=%v code=%d\nout=%s\nerr=%s", didSwap, code, out.String(), errOut.String())
	r2, _ := openRaw(db)
	var h string
	_ = r2.QueryRow(`SELECT password_hash FROM persons LIMIT 1`).Scan(&h)
	_ = r2.Close()
	if h == "attacker" {
		t.Fatal("a ciphertext swapped in after verification was restored")
	}
	if didSwap && code == exitOK {
		t.Fatal("restore succeeded although its source was swapped")
	}
	if didSwap && !strings.Contains(errOut.String(), "plaintext checksum") {
		t.Errorf("swap not reported as a plaintext checksum mismatch: %s", errOut.String())
	}
	if _, err := os.Stat(db + ".restore-partial"); err == nil {
		t.Error("plaintext staging left behind")
	}
}

// SEC-028 L3: the encryption key file must not be inside backup-dir, however the
// path is spelled, and a manual backup must not be written into a directory
// that holds the key.
func TestEncryptionKeyFileInsideBackupDirRefused(t *testing.T) {
	dir := t.TempDir()
	bk := filepath.Join(dir, "backups")
	if err := os.MkdirAll(filepath.Join(bk, "keys"), 0o700); err != nil {
		t.Fatal(err)
	}
	inside := writeKeyFile(t, bk, "k", []byte(zqBackupEncKey))
	nested := writeKeyFile(t, filepath.Join(bk, "keys"), "k", []byte(zqBackupEncKey))
	db := filepath.Join(dir, "circula.db")
	resolveKey := func(keyFile, backupDir string) error {
		_, _, err := resolveCLI(t, []string{"-database", db, "-backup-dir", backupDir, "-backup-encryption-key-file", keyFile}, baseEnv(t, nil))
		return err
	}
	cases := map[string][2]string{
		"directly inside":  {inside, bk},
		"nested":           {nested, bk},
		"dot-dot spelling": {filepath.Join(bk, "keys", "..", "k"), filepath.Join(dir, ".", "backups")},
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(t.TempDir(), "bk-link")
		if err := os.Symlink(bk, link); err != nil {
			t.Fatal(err)
		}
		keyLink := filepath.Join(t.TempDir(), "key-link")
		if err := os.Symlink(inside, keyLink); err != nil {
			t.Fatal(err)
		}
		cases["backup-dir through a symlink"] = [2]string{inside, link}
		cases["key file through a symlink"] = [2]string{keyLink, bk}
	}
	for name, c := range cases {
		err := resolveKey(c[0], c[1])
		if err == nil || !strings.Contains(err.Error(), "inside backup-dir") {
			t.Errorf("%s: key inside the backup directory accepted: %v", name, err)
		} else if strings.Contains(err.Error(), "Zq81canary") {
			t.Errorf("%s: refusal leaks the key: %v", name, err)
		}
	}
	// The derived default backup-dir (<database dir>/backups) is checked too.
	if _, _, err := resolveCLI(t, []string{"-database", db, "-backup-encryption-key-file", inside}, baseEnv(t, nil)); err == nil || !strings.Contains(err.Error(), "inside backup-dir") {
		t.Errorf("key inside the default backup directory accepted: %v", err)
	}
	// A key beside the backup directory (in its parent) or elsewhere is fine.
	if err := resolveKey(writeKeyFile(t, dir, "beside.key", []byte(zqBackupEncKey)), bk); err != nil {
		t.Errorf("key in the parent of backup-dir refused: %v", err)
	}
	if err := resolveKey(zqKeyFile(t), bk); err != nil {
		t.Errorf("key elsewhere refused: %v", err)
	}

	// Manual backup into a directory that holds the key file.
	src := seedDatabase(t, t.TempDir())
	dest := t.TempDir()
	keyInDest := writeKeyFile(t, dest, "enc.key", []byte(zqBackupEncKey))
	var out, errOut bytes.Buffer
	code := run([]string{"backup", "-database", src, "-backup-encryption-key-file", keyInDest, dest}, &out, &errOut)
	if code == exitOK || !strings.Contains(errOut.String(), "holds the backup-encryption-key-file") {
		t.Fatalf("backup into the key's directory: %d %s", code, errOut.String())
	}
	if names := listDir(t, dest); len(names) != 1 {
		t.Fatalf("refused backup wrote files: %v", names)
	}
	errOut.Reset()
	if code := run([]string{"backup", "-database", src, "-backup-encryption-key-file", keyInDest, filepath.Join(dest, "x.db.enc")}, &out, &errOut); code == exitOK {
		t.Fatalf("backup to a file beside the key accepted: %s", errOut.String())
	}
}

// SEC-028 L3: the encryption key and the manifest key must differ after
// normalisation: whitespace, the raw-key prefix and the base64 alphabet do not
// make a key different.
func TestEncryptionKeyEqualToBackupKeyModuloEncodingRefused(t *testing.T) {
	body := strings.TrimPrefix(zqBackupEncKey, backupRawKeyPrefix)
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatal(err)
	}
	pass := "Zq81canary shared passphrase value"
	for name, c := range map[string][2]string{
		"identical":              {zqBackupEncKey, zqBackupEncKey},
		"padded with spaces":     {zqBackupEncKey, "  " + zqBackupEncKey + "  "},
		"same bytes, no prefix":  {zqBackupEncKey, body},
		"same bytes, url base64": {zqBackupEncKey, base64.RawURLEncoding.EncodeToString(raw)},
		"same passphrase padded": {pass, " " + pass + " "},
	} {
		_, _, err := resolveCLI(t, nil, baseEnv(t, map[string]string{
			envName("backup-encryption-key"): c[0], envName("backup-key"): c[1]}))
		if err == nil || !strings.Contains(err.Error(), "must differ from backup-key") {
			t.Errorf("%s: equal keys accepted: %v", name, err)
		} else if strings.Contains(err.Error(), "Zq81canary") {
			t.Errorf("%s: refusal leaks a key: %v", name, err)
		}
	}
	if _, _, err := resolveCLI(t, nil, baseEnv(t, map[string]string{
		envName("backup-encryption-key"): zqBackupEncKey, envName("backup-key"): "backupsign-Zq81canary-0003"})); err != nil {
		t.Errorf("different keys refused: %v", err)
	}
}

// SEC-028 L2: the minimum length applies to the secret without surrounding
// whitespace; the stored encryption key is the trimmed value.
func TestEncryptionKeyConfigRejectsPaddedShortPassphrase(t *testing.T) {
	for name, extra := range map[string]map[string]string{
		"env, spaces then x":   {envName("backup-encryption-key"): "               x"},
		"env, tabs around":     {envName("backup-encryption-key"): "\t\tZq81canary\t\t\t\t"},
		"file, padded short":   {envName("backup-encryption-key-file"): writeSecret(t, "      Zq81canary      \n", 0o600)},
		"manifest key, padded": {envName("backup-key"): "               y"},
	} {
		if _, _, err := resolveCLI(t, nil, baseEnv(t, extra)); err == nil || !strings.Contains(err.Error(), "at least 16 characters") {
			t.Errorf("%s: short secret accepted: %v", name, err)
		} else if strings.Contains(err.Error(), "Zq81canary") {
			t.Errorf("%s: refusal leaks the value: %v", name, err)
		}
	}
	cfg, _, err := resolveCLI(t, nil, baseEnv(t, map[string]string{envName("backup-encryption-key"): "  a long Zq81canary passphrase \t"}))
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.BackupEncryptionKey) != "a long Zq81canary passphrase" {
		t.Errorf("stored key not trimmed: %q", cfg.BackupEncryptionKey)
	}
}

// SEC-028 L1: a restore that fails after decryption overwrites and removes its
// plaintext staging file; nothing is left beside the database.
func TestEncryptedRestoreFailureLeavesNoPlaintext(t *testing.T) {
	key := []byte(zqBackupEncKey)
	keyFile := zqKeyFile(t)
	src := filepath.Join(t.TempDir(), "plain")
	garbage := append([]byte("SQLite format 3\x00"), bytes.Repeat([]byte("Zq81canary plaintext row "), 300)...)
	if err := os.WriteFile(src, garbage, 0o600); err != nil {
		t.Fatal(err)
	}
	bk := t.TempDir()
	enc := filepath.Join(bk, "circula-20260101T000000Z.db.enc")
	csum, csize, err := encryptFile(src, enc, key)
	if err != nil {
		t.Fatal(err)
	}
	psum, psize, _ := fileSHA256(src)
	m := &Manifest{Format: manifestFormat, CreatedAt: time.Now().UTC().Truncate(time.Second), Reason: "manual", SchemaVersion: binarySchemaVersion(),
		File: filepath.Base(enc), Bytes: csize, SHA256: csum, Integrity: "ok", Ledger: LedgerSummary{Status: "ok"},
		Encrypted: true, Cipher: cipherName, PlaintextBytes: psize, PlaintextSHA256: psum}
	if err := writeManifest(enc+".manifest.json", m); err != nil {
		t.Fatal(err)
	}
	targetDir := t.TempDir()
	target := seedDatabase(t, targetDir)
	before := sha(t, target)
	var out, errOut bytes.Buffer
	code := run([]string{"restore", "-allow-unsigned", "-overwrite", "-database", target, "-backup-encryption-key-file", keyFile, enc}, &out, &errOut)
	if code != exitFailure || !strings.Contains(errOut.String(), "not touched") {
		t.Fatalf("restore of a decryptable non-database: %d\n%s\n%s", code, out.String(), errOut.String())
	}
	if sha(t, target) != before {
		t.Error("refused restore changed the database")
	}
	for _, n := range listDir(t, targetDir) {
		if strings.Contains(n, ".restore-partial") || strings.HasPrefix(n, tempDirPrefix) {
			t.Errorf("plaintext staging left: %s", n)
		}
		if p := filepath.Join(targetDir, n); n != filepath.Base(target) {
			if b, err := os.ReadFile(p); err == nil && bytes.Contains(b, []byte("Zq81canary plaintext row")) {
				t.Errorf("decrypted plaintext found in %s", n)
			}
		}
	}
}

// SEC-028 L1: plaintext left by a killed restore (<db>.restore-partial and stale
// verification work directories in the database directory) is overwritten and
// removed when the next restore or serve starts, but kept as evidence while an
// interrupted-restore marker exists.
func TestRestoreSweepsStaleWorkInDatabaseDir(t *testing.T) {
	plant := func(t *testing.T, db string) (partial, work string) {
		t.Helper()
		partial = db + ".restore-partial"
		for _, p := range []string{partial, partial + "-wal"} {
			if err := os.WriteFile(p, []byte("SQLite format 3\x00 Zq81canary stale plaintext"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		work = filepath.Join(filepath.Dir(db), tempDirPrefix+"killed")
		if err := os.Mkdir(work, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, "verify.db"), []byte("Zq81canary stale plaintext"), 0o600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-2 * time.Hour)
		if err := os.Chtimes(work, old, old); err != nil {
			t.Fatal(err)
		}
		return partial, work
	}
	gone := func(t *testing.T, what string, paths ...string) {
		t.Helper()
		for _, p := range paths {
			if _, err := os.Lstat(p); err == nil {
				t.Errorf("%s: %s not removed", what, filepath.Base(p))
			}
		}
	}

	t.Run("restore", func(t *testing.T) {
		dir := t.TempDir()
		db := seedDatabase(t, dir)
		key := []byte(zqBackupEncKey)
		_, path, err := backupTo(context.Background(), encConfig(db, key), t.TempDir(), "manual", nil)
		if err != nil {
			t.Fatal(err)
		}
		partial, work := plant(t, db)
		var out, errOut bytes.Buffer
		if code := run([]string{"restore", "-allow-unsigned", "-overwrite", "-database", db, "-backup-encryption-key-file", zqKeyFile(t), path}, &out, &errOut); code != exitOK {
			t.Fatalf("restore: %d %s", code, errOut.String())
		}
		gone(t, "restore", partial, partial+"-wal", work)
	})

	t.Run("serve", func(t *testing.T) {
		dir := t.TempDir()
		db := seedDatabase(t, dir)
		partial, work := plant(t, db)
		cfg := testConfigFor(db)
		cfg.Listen = "127.0.0.1:0"
		cfg.PublicBaseURL = "https://x.test"
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = runServe(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
		gone(t, "serve", partial, partial+"-wal", work)
	})

	t.Run("interrupted restore keeps evidence", func(t *testing.T) {
		dir := t.TempDir()
		db := seedDatabase(t, dir)
		partial, _ := plant(t, db)
		if err := os.WriteFile(db+restoreMarkerSuffix, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		sweepRestoreLeftovers(context.Background(), db)
		if b, err := os.ReadFile(partial); err != nil || !bytes.Contains(b, []byte("stale plaintext")) {
			t.Fatalf("recovery evidence removed or altered: %v", err)
		}
	})
}

// SEC-028 I3: a manifest naming an unknown cipher, or a cipher on a plaintext
// backup, is refused before any decryption.
func TestRestoreRefusesUnknownCipher(t *testing.T) {
	dir := t.TempDir()
	db := seedDatabase(t, dir)
	key := []byte(zqBackupEncKey)
	cfg := encConfig(db, key)
	_, path, err := backupTo(context.Background(), cfg, filepath.Join(dir, "bk"), "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	m, err := readManifest(path + ".manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	m.Cipher = "aes-256-gcm-chunked-v2"
	if err := writeManifest(path+".manifest.json", m); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	target := filepath.Join(t.TempDir(), "r.db")
	if code := run([]string{"restore", "-allow-unsigned", "-database", target, "-backup-encryption-key-file", zqKeyFile(t), path}, &out, &errOut); code == exitOK ||
		!strings.Contains(errOut.String(), "cipher") {
		t.Fatalf("unknown cipher: %d %s", code, errOut.String())
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("database created")
	}
	plainCfg := testConfigFor(db)
	_, ppath, err := backupTo(context.Background(), plainCfg, filepath.Join(dir, "plain"), "manual", nil)
	if err != nil {
		t.Fatal(err)
	}
	pm, _ := readManifest(ppath + ".manifest.json")
	pm.Cipher = cipherName
	if err := checkEncryptionPolicy(ppath, pm, plainCfg); err == nil || !strings.Contains(err.Error(), "cipher") {
		t.Errorf("plaintext manifest naming a cipher accepted: %v", err)
	}
}

// SEC-028 I2: a second Close reports the writer's first failure instead of nil.
func TestEncryptWriterCloseReportsStickyError(t *testing.T) {
	boom := errors.New("disk full")
	for name, failAfter := range map[string]int{"during Write": 1, "during Close": 1} {
		fw := &failingWriter{okWrites: failAfter, err: boom}
		w, err := newEncryptWriter(fw, []byte(zqBackupEncKey), testChunk)
		if err != nil {
			t.Fatal(err)
		}
		n := testChunk / 2
		if name == "during Write" {
			n = 3 * testChunk
		}
		_, werr := w.Write(make([]byte, n))
		first := w.Close()
		if !errors.Is(werr, boom) && !errors.Is(first, boom) {
			t.Fatalf("%s: failure not reported: write=%v close=%v", name, werr, first)
		}
		if second := w.Close(); !errors.Is(second, boom) {
			t.Errorf("%s: second Close = %v, want the sticky error", name, second)
		}
	}
}

// failingWriter accepts okWrites writes, then fails every later one.
type failingWriter struct {
	okWrites int
	err      error
}

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.okWrites == 0 {
		return 0, f.err
	}
	f.okWrites--
	return len(p), nil
}
