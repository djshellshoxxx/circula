package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 test oracle
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/store"
)

// canarySecrets maps every configured secret (secretDefs) to a distinct,
// recognisable value. "Zq81canary" is allowlisted in .gitleaks.toml.
var canarySecrets = map[string]string{
	"setup-secret":          "setup-Zq81canary-0001",
	"metrics-token":         "metrics-Zq81canary-0002",
	"backup-key":            "backupsign-Zq81canary-0003",
	"mfa-secret":            "mfaseal-Zq81canary-0004",
	"backup-encryption-key": "backupenc-Zq81canary-0005",
	"audit-anchor-key":      "anchor-Zq81canary-0006",
}

func canaryTOTP(t *testing.T, b32 string, at time.Time) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(b32)
	if err != nil {
		t.Fatal(err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(at.Unix()/30)) //nolint:gosec // positive
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	s := m.Sum(nil)
	o := s[19] & 15
	v := binary.BigEndian.Uint32(s[o:o+4]) & 0x7fffffff
	var out [6]byte
	for i := 5; i >= 0; i-- {
		out[i] = byte('0' + v%10)
		v /= 10
	}
	return string(out[:])
}

// canaryForms lists every encoding of v a leak could take: raw, hex in both
// cases and the four base64 alphabets. Base64 is produced at all three byte
// alignments (a value embedded at any offset of a base64 stream) with the
// alignment-dependent head and tail characters trimmed.
func canaryForms(v string) map[string][]byte {
	forms := map[string][]byte{
		"raw": []byte(v), "hex": []byte(hex.EncodeToString([]byte(v))),
		"HEX": []byte(strings.ToUpper(hex.EncodeToString([]byte(v)))),
	}
	encs := map[string]*base64.Encoding{"std": base64.StdEncoding, "rawstd": base64.RawStdEncoding,
		"url": base64.URLEncoding, "rawurl": base64.RawURLEncoding}
	for name, enc := range encs {
		for pad := 0; pad < 3; pad++ {
			s := enc.EncodeToString(append(bytes.Repeat([]byte{'x'}, pad), v...))
			s = s[(pad*4+2)/3+1 : len(s)-3]
			forms["base64-"+name+"-"+string(rune('0'+pad))] = []byte(s)
		}
	}
	return forms
}

// scanTree fails if any file under root contains any form of any canary. It
// returns the files and bytes read so the caller can prove the scan looked at
// something.
func scanTree(t *testing.T, root string) (files []string, size int64) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // test-owned temp tree
		if err != nil {
			return err
		}
		files = append(files, p)
		size += int64(len(b))
		for name, v := range canarySecrets {
			for form, needle := range canaryForms(v) {
				if bytes.Contains(b, needle) {
					t.Errorf("secret canary %q found in %s as %s", name, p, form)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files, size
}

// TestCanaryFormsDetectEncodings checks the scanner itself: each encoding of a
// canary, embedded at any alignment, must be found.
func TestCanaryFormsDetectEncodings(t *testing.T) {
	v := canarySecrets["setup-secret"]
	hits := func(stream string) bool {
		for _, needle := range canaryForms(v) {
			if bytes.Contains([]byte(stream), needle) {
				return true
			}
		}
		return false
	}
	for _, pad := range []string{"", "a", "ab"} {
		for name, enc := range map[string]*base64.Encoding{"std": base64.StdEncoding, "rawstd": base64.RawStdEncoding,
			"url": base64.URLEncoding, "rawurl": base64.RawURLEncoding} {
			if !hits(enc.EncodeToString([]byte(pad + v + "tail"))) {
				t.Errorf("scan misses base64 %s with %d-byte prefix", name, len(pad))
			}
		}
	}
	for _, in := range []string{hex.EncodeToString([]byte(v)), strings.ToUpper(hex.EncodeToString([]byte(v))), "xx" + v + "yy"} {
		if !hits(in) {
			t.Errorf("scan misses %q", in)
		}
	}
	if hits("nothing to see here, 0123456789abcdef") {
		t.Error("scan reports a canary in clean input")
	}
}

// TestNoSecretCanaryInDatabaseOrBackups proves OPS-009 acceptance criterion 3
// (SEC-027): with all six secrets set to canaries and every path that uses one
// exercised, no plaintext secret appears in the database (with its WAL and
// shared-memory files), the encrypted or plaintext backups, their manifests or
// the audit anchors. Each secret's use is asserted first, so a clean scan
// cannot be the result of a path that never ran.
func TestNoSecretCanaryInDatabaseOrBackups(t *testing.T) {
	allowSyntheticPlaintext(t)
	ctx := context.Background()
	data := t.TempDir()    // everything scanned lives here
	secrets := t.TempDir() // secret files live outside the scan tree
	db := filepath.Join(data, "db", "circula.db")
	backups := filepath.Join(data, "backups")
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := "http://" + ln.Addr().String()
	env := map[string]string{
		"CIRCULA_DATABASE":        db,
		"CIRCULA_BACKUP_DIR":      backups,
		"CIRCULA_PUBLIC_BASE_URL": base,
		"CIRCULA_COOKIE_SECURE":   "false",
	}
	// Half through the environment, half through <name>-file, covering both
	// supply paths of OPS-009.
	for i, def := range secretDefs {
		if i%2 == 0 {
			env[envName(def.name)] = canarySecrets[def.name]
			continue
		}
		p := filepath.Join(secrets, def.name)
		if err := os.WriteFile(p, []byte(canarySecrets[def.name]+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		env[envName(def.fileKey)] = p
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	cfg := resolveHTTPConfig(t, env)
	for name, got := range map[string]string{
		"setup-secret": cfg.SetupSecret, "metrics-token": cfg.MetricsToken, "backup-key": string(cfg.BackupKey),
		"mfa-secret": string(cfg.MFASecret), "backup-encryption-key": string(cfg.BackupEncryptionKey),
		"audit-anchor-key": string(cfg.AuditAnchorKey),
	} {
		if got != canarySecrets[name] {
			t.Fatalf("%s did not load into the configuration", name)
		}
	}

	fixed := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	r := &httpRun{t: t, ctx: ctx, cfg: cfg, base: base, memberID: map[string]string{},
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		metrics: newMetrics(fixed)}
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.h.ServeHTTP(w, req)
	})}}
	srv.Start()
	t.Cleanup(srv.Close)
	st0, err := store.Open(ctx, db)
	r.must(err, "create database")
	r.must(st0.Close(), "close bootstrap handle")
	var cleanupSvc func()
	r.st, r.svc, cleanupSvc, err = openDatabase(ctx, cfg)
	r.must(err, "open database")
	t.Cleanup(cleanupSvc)
	closed := false
	closeStore := func() {
		if !closed {
			closed = true
			_ = r.st.Close()
		}
	}
	t.Cleanup(closeStore)
	r.rebuild()

	// setup-secret: a wrong value is refused, the right one creates the network.
	f := r.newUser("founder@example.org")
	r.noError(r.postForm(f, "/register", r.get(f, "/register"), url.Values{"login": {f.login}, "password": {scenarioPassword}, "password2": {scenarioPassword}}), "register")
	r.noError(r.postForm(f, "/login", r.get(f, "/login"), url.Values{"login": {f.login}, "password": {scenarioPassword}}), "sign in")
	setupForm := func(secret string) url.Values {
		return url.Values{"name": {"Canary network"}, "slug": {"canary-net"}, "display_name": {"Founder"},
			"currency_name": {"credit"}, "decimals": {"2"}, "default_credit_limit": {"0.00"}, "signup_grant": {"0.00"},
			"join_mode": {"invite"}, "setup_secret": {secret}}
	}
	if bad := r.postForm(f, "/setup", r.get(f, "/setup"), setupForm("not-the-setup-secret-at-all")); strings.Contains(bad.body, "Network created and open") {
		t.Fatal("setup accepted a wrong setup secret: the secret is not enforced")
	}
	r.contains(r.postForm(f, "/setup", r.get(f, "/setup"), setupForm(canarySecrets["setup-secret"])), "Network created and open")

	// metrics-token: the endpoint refuses without it and serves with it.
	if p := r.get(f, "/metrics"); p.status != http.StatusUnauthorized {
		t.Fatalf("metrics without token = %d, want 401", p.status)
	}
	if p := r.send(f, http.MethodGet, "/metrics", map[string]string{"Authorization": "Bearer " + canarySecrets["metrics-token"]}, nil); p.status != http.StatusOK {
		t.Fatalf("metrics with token = %d, want 200", p.status)
	}

	// mfa-secret: enrol the founder; the seed must be stored sealed under it.
	mfaSvc, cleanupMFA, err := newServiceWithClock(r.st, cfg, &fakeClock{now: fixed})
	r.must(err, "build clocked service for mfa")
	t.Cleanup(cleanupMFA)
	token, person, err := mfaSvc.Login(ctx, f.login, scenarioPassword)
	r.must(err, "service login")
	actor, err := mfaSvc.Authenticate(ctx, token)
	r.must(err, "authenticate")
	en, err := mfaSvc.BeginMFAEnrolment(ctx, actor, scenarioPassword)
	r.must(err, "begin mfa enrolment")
	if _, err := mfaSvc.ConfirmMFAEnrolment(ctx, actor, scenarioPassword, canaryTOTP(t, en.Secret, fixed)); err != nil {
		t.Fatalf("confirm mfa enrolment: %v", err)
	}
	var stored string
	var enabled int
	r.must(r.st.DB().QueryRowContext(ctx, `SELECT secret, enabled FROM person_mfa WHERE person_id = ?`, person.ID).Scan(&stored, &enabled), "read mfa row")
	if enabled != 1 || !strings.HasPrefix(stored, "v1:") {
		t.Fatalf("mfa seed not stored sealed: enabled=%d prefix=%.4q", enabled, stored)
	}
	if strings.Contains(stored, en.Secret) {
		t.Fatal("TOTP seed stored in the clear")
	}

	checkpoint := func() {
		if _, err := r.st.DB().ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
			t.Fatalf("wal checkpoint: %v", err)
		}
	}
	checkpoint()

	// audit-anchor-key: write a signed anchor, verify it, refuse a wrong key.
	anchorFile := filepath.Join(data, "anchors", "anchor.json")
	if err := os.MkdirAll(filepath.Dir(anchorFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, out := runAnchor(t, db, "write", anchorFile); code != exitOK {
		t.Fatalf("anchor write = %d %s", code, out)
	}
	if b, _ := os.ReadFile(anchorFile); !bytes.Contains(b, []byte(`"mac"`)) {
		t.Fatal("anchor is not signed with audit-anchor-key")
	}
	if code, out := runAnchor(t, db, "verify", anchorFile); code != exitOK {
		t.Fatalf("anchor verify = %d %s", code, out)
	}
	t.Setenv(envName("audit-anchor-key-file"), "")
	t.Setenv(envName("audit-anchor-key"), "a-different-anchor-key-0000")
	if code, _ := runAnchor(t, db, "verify", anchorFile); code != exitLedgerFailed {
		t.Fatalf("anchor verified under the wrong key (exit %d)", code)
	}

	// backup-key and backup-encryption-key: one encrypted+signed backup and one
	// signed plaintext backup, both through the real backup path.
	encMF, encPath, err := backupTo(ctx, cfg, backups, "manual", r.st.DB())
	r.must(err, "encrypted backup")
	plainCfg := *cfg
	plainCfg.BackupEncryptionKey, plainCfg.BackupRequireEncryption = nil, false
	plainCfg.BackupAllowPlaintextSynthetic = true // synthetic canary data only (SEC-028)
	plainMF, plainPath, err := backupTo(ctx, &plainCfg, filepath.Join(data, "backups-plain"), "manual", r.st.DB())
	r.must(err, "plaintext backup")
	if !encMF.Encrypted || encMF.HMAC == "" || plainMF.Encrypted || plainMF.HMAC == "" {
		t.Fatalf("backups are not as configured: enc=%v plain=%v", encMF.Encrypted, plainMF.Encrypted)
	}
	for _, path := range []string{encPath, plainPath} {
		mf, err := readManifest(path + ".manifest.json")
		r.must(err, "read manifest")
		if ok, err := checkManifestAuth(mf, cfg.BackupKey); err != nil || !ok {
			t.Fatalf("manifest for %s does not verify under backup-key: %v", filepath.Base(path), err)
		}
		if _, err := checkManifestAuth(mf, []byte("a-different-backup-key-0000")); err == nil {
			t.Fatalf("manifest for %s verified under the wrong key", filepath.Base(path))
		}
	}
	ct, err := os.ReadFile(encPath)
	r.must(err, "read encrypted backup")
	if _, err := decryptBytes(ct, []byte("a-different-backup-enc-key-0000")); err == nil {
		t.Fatal("encrypted backup opened under the wrong key")
	}
	if _, err := decryptBytes(ct, cfg.BackupEncryptionKey); err != nil {
		t.Fatalf("encrypted backup does not open under backup-encryption-key: %v", err)
	}
	if pt, _ := os.ReadFile(plainPath); !bytes.HasPrefix(pt, []byte("SQLite format 3")) {
		t.Fatal("plaintext backup is not a SQLite file, so scanning it proves nothing")
	}

	// Scan with the database still open (WAL and shm present), then after a
	// clean close.
	checkpoint()
	scan := func(label string) {
		files, size := scanTree(t, data)
		var sawDB, sawWAL, sawSHM bool
		for _, f := range files {
			sawDB = sawDB || filepath.Base(f) == "circula.db"
			sawWAL = sawWAL || strings.HasSuffix(f, "-wal")
			sawSHM = sawSHM || strings.HasSuffix(f, "-shm")
		}
		if !sawDB || size < 100<<10 || len(files) < 6 {
			t.Fatalf("%s scan looked at too little: %d files, %d bytes", label, len(files), size)
		}
		if label == "open" && (!sawWAL || !sawSHM) {
			t.Errorf("open-database scan saw no -wal/-shm files (wal=%v shm=%v)", sawWAL, sawSHM)
		}
	}
	scan("open")
	closeStore()
	srv.Close()
	scan("closed")
}
