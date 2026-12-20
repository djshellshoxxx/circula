package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/djshellshoxxx/circula/internal/api"
	"github.com/djshellshoxxx/circula/internal/service"
)

// exportSpoolPattern matches the archive files the API spools exports into
// (internal/api, os.CreateTemp pattern circula-export-*.zip).
const exportSpoolPattern = "circula-export-*.zip"

// applyExportConfig populates service export size and duration bounds from
// operator configuration (FR-095, OQ-FR-3).
func applyExportConfig(sc *service.Config, cfg *Config) {
	if sc == nil || cfg == nil {
		return
	}
	if cfg.ExportMaxBytes > 0 {
		sc.ExportMaxBytes = cfg.ExportMaxBytes
	}
	if cfg.ExportMaxDuration > 0 {
		sc.ExportMaxDuration = cfg.ExportMaxDuration
	}
}

// applyAPIExportOptions populates API per-export archive bounds from operator
// configuration (FR-095, OQ-FR-3).
func applyAPIExportOptions(opt *api.Options, cfg *Config) {
	if opt == nil || cfg == nil {
		return
	}
	if cfg.ExportMaxBytes > 0 {
		opt.ExportMaxBytes = cfg.ExportMaxBytes
	}
}

// prepareExportSpool makes export-spool-dir ready before serving (BR-06): it
// creates the directory (0700) when missing, removes archives a stopped
// process left behind (on POSIX they are unlinked at once, so only other
// platforms leave any), and proves that a file can be created there. A
// directory that fails any step stops the start, rather than every export
// failing later.
func prepareExportSpool(dir string) error {
	if dir == "" {
		return errors.New("no directory configured")
	}
	if fi, err := os.Stat(dir); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	} else if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	// List the directory and match names only: filepath.Glob would also read
	// glob metacharacters in dir itself, so a directory such as "spool[1]"
	// kept its stale archives (or failed with a pattern error) and "spool*"
	// would reach into sibling directories.
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if ok, _ := filepath.Match(exportSpoolPattern, e.Name()); !ok {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("remove stale export archive: %w", err)
		}
	}
	f, err := os.CreateTemp(dir, exportSpoolPattern)
	if err != nil {
		return fmt.Errorf("%s is not writable: %w", dir, err)
	}
	name := f.Name()
	cerr := f.Close()
	if err := os.Remove(name); err != nil {
		return err
	}
	return cerr
}
