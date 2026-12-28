package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func init() {
	extraCommands["config-tool"] = cmdConfigTool
	extraUsage = append(extraUsage, "  config-tool show|validate|set  inspect, validate or safely update JSON configuration (SEC-027)")
}

const configToolUsage = `usage:
  circula config-tool show [-for-serve] [-json] [setting flags]
  circula config-tool validate [-for-serve] [-json] [setting flags]
  circula config-tool set -file <config.json> -key <k> -value <v> [-apply] [-create] [-for-serve] [-json]
`

type configSettingView struct {
	Key      string `json:"key"`
	Value    string `json:"value,omitempty"`
	Source   string `json:"source,omitempty"`
	Set      bool   `json:"set"`
	Required bool   `json:"required,omitempty"`
}

type configShowReport struct {
	ForServe bool                `json:"for_serve"`
	Settings []configSettingView `json:"settings"`
	Secrets  map[string]string   `json:"secrets"`
}

type configValidateReport struct {
	Valid    bool     `json:"valid"`
	ForServe bool     `json:"for_serve"`
	Errors   []string `json:"errors,omitempty"`
}

type configSetReport struct {
	File     string `json:"file"`
	Key      string `json:"key"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Changed  bool   `json:"changed"`
	Applied  bool   `json:"applied"`
	ForServe bool   `json:"for_serve"`
}

func cmdConfigTool(_ context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, configToolUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "show":
		return cmdConfigToolShow(rest, stdout, stderr)
	case "validate":
		return cmdConfigToolValidate(rest, stdout, stderr)
	case "set":
		return cmdConfigToolSet(rest, stdout, stderr)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, configToolUsage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "circula: config-tool: unknown subcommand %q\n%s", sub, configToolUsage)
		return exitUsage
	}
}

func buildConfigSettingsView(cfg *Config, vals map[string]resolved) []configSettingView {
	// Include derived state-dir and export-spool-dir if unset, matching backup-dir.
	effective := make(map[string]resolved, len(vals)+2)
	for k, v := range vals {
		effective[k] = v
	}
	if _, ok := effective["state-dir"]; !ok && cfg.StateDir != "" {
		effective["state-dir"] = resolved{value: cfg.StateDir, source: "derived"}
	}
	if _, ok := effective["export-spool-dir"]; !ok && cfg.ExportSpoolDir != "" {
		effective["export-spool-dir"] = resolved{value: cfg.ExportSpoolDir, source: "derived"}
	}
	out := make([]configSettingView, 0, len(settingDefs))
	for _, d := range settingDefs {
		if r, ok := effective[d.key]; ok {
			out = append(out, configSettingView{
				Key:      d.key,
				Value:    r.value,
				Source:   r.source,
				Set:      true,
				Required: d.required,
			})
		} else {
			out = append(out, configSettingView{
				Key:      d.key,
				Set:      false,
				Required: d.required,
			})
		}
	}
	return out
}

func cmdConfigToolShow(args []string, stdout, stderr io.Writer) int {
	var forServe, asJSON bool
	fs := newFlagSet("config-tool show", stderr)
	sf := bindSettingFlags(fs)
	fs.BoolVar(&forServe, "for-serve", false, "validate serve-mode requirements as well")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("config-tool show", fs.Args(), stderr) {
		return exitUsage
	}
	cfg, vals, err := sf.Resolve(os.LookupEnv, forServe)
	if err == nil && forServe {
		err = checkServeFiles(cfg)
	}
	if err != nil {
		fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		return exitUsage
	}
	rep := configShowReport{
		ForServe: forServe,
		Settings: buildConfigSettingsView(cfg, vals),
		Secrets:  secretStatusMap(cfg),
	}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
		return exitOK
	}
	for _, s := range rep.Settings {
		if !s.Set {
			if s.Required {
				fmt.Fprintf(stdout, "%s = <unset> (required)\n", s.Key)
			} else {
				fmt.Fprintf(stdout, "%s = <unset>\n", s.Key)
			}
			continue
		}
		fmt.Fprintf(stdout, "%s = %s (%s)\n", s.Key, s.Value, s.Source)
	}
	writeSecretStatus(stdout, cfg)
	return exitOK
}

func cmdConfigToolValidate(args []string, stdout, stderr io.Writer) int {
	var forServe, asJSON bool
	fs := newFlagSet("config-tool validate", stderr)
	sf := bindSettingFlags(fs)
	fs.BoolVar(&forServe, "for-serve", false, "validate serve-mode requirements and TLS/audit-mirror files")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("config-tool validate", fs.Args(), stderr) {
		return exitUsage
	}
	cfg, _, err := sf.Resolve(os.LookupEnv, forServe)
	if err == nil && (forServe || cfg.TLSCertFile != "" || cfg.TLSKeyFile != "" || cfg.AuditMirrorFile != "") {
		err = checkServeFiles(cfg)
	}
	if err != nil {
		rep := configValidateReport{
			Valid:    false,
			ForServe: forServe,
			Errors:   strings.Split(strings.TrimSpace(err.Error()), "\n"),
		}
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
		} else {
			fmt.Fprintf(stderr, "circula: invalid configuration:\n%v\n", err)
		}
		return exitUsage
	}
	rep := configValidateReport{Valid: true, ForServe: forServe}
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		fmt.Fprintf(stdout, "configuration valid (for_serve=%t)\n", forServe)
	}
	return exitOK
}

func isSecretKey(key string) (fileKey string, isSecret bool) {
	k := strings.ToLower(strings.TrimSpace(key))
	for _, sd := range secretDefs {
		if k == sd.name || k == strings.ReplaceAll(sd.name, "-", "_") {
			return sd.fileKey, true
		}
	}
	return "", false
}

func isKnownSettingKey(key string) bool {
	for _, d := range settingDefs {
		if d.key == key {
			return true
		}
	}
	return false
}

var boolSettingKeys = map[string]bool{
	"require-mfa-admins":               true,
	"cookie-secure":                    true,
	"maintenance":                      true,
	"allow-insecure-http":              true,
	"audit-anchor-with-backups":        true,
	"backup-require-encryption":        true,
	"backup-allow-plaintext-synthetic": true,
}

func rejectConfigPathSymlinks(path string, allowMissing bool) (exists bool, err error) {
	dir := filepath.Dir(path)
	pfi, err := os.Lstat(dir) // #nosec G703 -- operator-supplied config file directory; Lstat does not follow symlinks.
	if err != nil {
		return false, fmt.Errorf("config directory %s: %w", dir, err)
	}
	if pfi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing symlinked config directory %s", dir)
	}
	if !pfi.IsDir() {
		return false, fmt.Errorf("config parent %s is not a directory", dir)
	}
	fi, err := os.Lstat(path) // #nosec G703 -- operator-supplied config file path; Lstat does not follow symlinks.
	if errors.Is(err, fs.ErrNotExist) {
		if !allowMissing {
			return false, fmt.Errorf("config file %s does not exist (pass -create to create a new file)", path)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat config file %s: %w", path, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing symlinked config file %s", path)
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("config file %s is not a regular file", path)
	}
	return true, nil
}

const maxConfigFileBytes = 1 << 20

// loadConfigMapStrict reads and strictly validates a single JSON object from a
// non-symlink regular file, preserving scalar types for untouched keys.
func loadConfigMapStrict(path string) (map[string]any, error) {
	b, err := readBoundedRegularFile(path, maxConfigFileBytes)
	if err != nil {
		return nil, fmt.Errorf("read config file %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("config file %s: invalid JSON object: %w", path, err)
	}
	if raw == nil {
		return nil, fmt.Errorf("config file %s: invalid JSON object: expected an object", path)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("config file %s: invalid JSON object: trailing content", path)
	}
	var problems []string
	for k, v := range raw {
		if !isKnownSettingKey(k) {
			problems = append(problems, fmt.Sprintf("unknown setting %q", k))
			continue
		}
		switch v.(type) {
		case string, json.Number, bool:
		default:
			problems = append(problems, fmt.Sprintf("setting %q must be a string, number or boolean", k))
		}
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return nil, fmt.Errorf("config file %s: %s", path, strings.Join(problems, "; "))
	}
	return raw, nil
}

func scalarToString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	default:
		return fmt.Sprint(t)
	}
}

func cmdConfigToolSet(args []string, stdout, stderr io.Writer) int {
	var filePath, key, value string
	var apply, create, forServe, asJSON bool
	fs := newFlagSet("config-tool set", stderr)
	fs.StringVar(&filePath, "file", "", "path to the JSON configuration file (required)")
	fs.StringVar(&key, "key", "", "configuration setting key to modify (required; secrets refused)")
	fs.StringVar(&value, "value", "", "new value for -key (required)")
	fs.BoolVar(&apply, "apply", false, "write the validated change atomically (default: dry-run)")
	fs.BoolVar(&create, "create", false, "allow creating -file if it does not exist")
	fs.BoolVar(&forServe, "for-serve", false, "validate the resulting config under serve-mode rules")
	fs.BoolVar(&asJSON, "json", false, "output machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if !noExtraArgs("config-tool set", fs.Args(), stderr) {
		return exitUsage
	}
	valuePassed := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "value" {
			valuePassed = true
		}
	})
	if strings.TrimSpace(filePath) == "" || strings.TrimSpace(key) == "" || !valuePassed {
		fmt.Fprintln(stderr, "usage: circula config-tool set -file <config.json> -key <k> -value <v> [-apply] [-create] [-for-serve] [-json]")
		return exitUsage
	}

	// SEC-027: fail closed on ALL secret keys so secrets are never written to JSON config files.
	if fileKey, secret := isSecretKey(key); secret {
		fmt.Fprintf(stderr, "circula: config-tool set: refusing secret key %q; secrets must never be stored in JSON config files (SEC-027). Set %q or environment variable %s instead.\n",
			key, fileKey, envName(key))
		return exitUsage
	}
	if !isKnownSettingKey(key) {
		fmt.Fprintf(stderr, "circula: config-tool set: unknown setting key %q\n", key)
		return exitUsage
	}

	cleanPath := filepath.Clean(filePath)
	exists, err := rejectConfigPathSymlinks(cleanPath, create)
	if err != nil {
		fmt.Fprintf(stderr, "circula: config-tool set: %v\n", err)
		return exitFailure
	}

	raw := map[string]any{}
	if exists {
		raw, err = loadConfigMapStrict(cleanPath)
		if err != nil {
			fmt.Fprintf(stderr, "circula: config-tool set: %v\n", err)
			return exitFailure
		}
	}

	before := "<unset>"
	if prev, ok := raw[key]; ok {
		before = scalarToString(prev)
	}

	if boolSettingKeys[key] && (value == "true" || value == "false") {
		raw[key] = value == "true"
	} else {
		raw[key] = value
	}

	candidateBytes, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "circula: config-tool set: marshal JSON: %v\n", err)
		return exitFailure
	}
	candidateBytes = append(candidateBytes, '\n')

	// Validate the FULL resulting configuration using sf.Resolve before writing anything.
	if err := validateCandidateConfig(candidateBytes, forServe); err != nil {
		fmt.Fprintf(stderr, "circula: config-tool set: candidate configuration is invalid (file untouched):\n%v\n", err)
		return exitUsage
	}

	rep := configSetReport{
		File:     cleanPath,
		Key:      key,
		Before:   before,
		After:    value,
		Changed:  before != value,
		Applied:  false,
		ForServe: forServe,
	}

	if apply {
		// Re-check symlinks immediately before atomic write.
		if _, err := rejectConfigPathSymlinks(cleanPath, create); err != nil {
			fmt.Fprintf(stderr, "circula: config-tool set: %v\n", err)
			return exitFailure
		}
		if err := writeAtomicPrivateFile(cleanPath, candidateBytes); err != nil {
			fmt.Fprintf(stderr, "circula: config-tool set: write %s: %v\n", cleanPath, err)
			return exitFailure
		}
		rep.Applied = true
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		mode := "dry-run (pass -apply to write)"
		if rep.Applied {
			mode = "applied"
		}
		fmt.Fprintf(stdout, "config-tool set [%s]: %s\n", mode, rep.File)
		fmt.Fprintf(stdout, "  %s: %s -> %s\n", rep.Key, rep.Before, rep.After)
	}
	return exitOK
}

func validateCandidateConfig(candidateBytes []byte, forServe bool) error {
	tmpDir, err := os.MkdirTemp("", "circula-cfgcheck-*")
	if err != nil {
		return err
	}
	_ = os.Chmod(tmpDir, 0o700)
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpPath := filepath.Join(tmpDir, "candidate.json")
	if err := os.WriteFile(tmpPath, candidateBytes, 0o600); err != nil {
		return err
	}
	vfs := newFlagSet("config-tool validate-candidate", io.Discard)
	vsf := bindSettingFlags(vfs)
	if err := vfs.Parse([]string{"-config", tmpPath}); err != nil {
		return err
	}
	cfg, _, err := vsf.Resolve(os.LookupEnv, forServe)
	if err != nil {
		return err
	}
	if forServe || cfg.TLSCertFile != "" || cfg.TLSKeyFile != "" || cfg.AuditMirrorFile != "" {
		if err := checkServeFiles(cfg); err != nil {
			return err
		}
	}
	return nil
}
