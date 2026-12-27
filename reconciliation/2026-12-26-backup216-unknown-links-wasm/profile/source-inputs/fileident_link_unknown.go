//go:build !unix && !windows

package main

import "os"

// Other targets cannot establish a single link with a supported native check.
// Refuse the best-effort overwrite; callers may still unlink the inspected name.
func confirmedSingleLink(_ string, _ os.FileInfo) bool { return false }

func confirmedSingleLinkFile(_ *os.File, _ os.FileInfo) bool { return false }
