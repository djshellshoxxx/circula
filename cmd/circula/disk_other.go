//go:build !unix

package main

func diskSpace(string) (freeBytes, totalBytes uint64, ok bool) {
	return 0, 0, false
}
