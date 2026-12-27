//go:build unix

package main

import "os"

// Unix targets retain their existing native link-count checks.
func confirmedSingleLink(_ string, fi os.FileInfo) bool { return singleLink(fi) }

func confirmedSingleLinkFile(_ *os.File, fi os.FileInfo) bool { return singleLink(fi) }
