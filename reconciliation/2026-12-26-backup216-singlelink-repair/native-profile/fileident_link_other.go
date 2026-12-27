//go:build !windows

package main

import "os"

// Non-Windows targets retain their existing link-count checks.
func confirmedSingleLink(_ string, fi os.FileInfo) bool { return singleLink(fi) }

func confirmedSingleLinkFile(_ *os.File, fi os.FileInfo) bool { return singleLink(fi) }
