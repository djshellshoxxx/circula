//go:build unix || windows

package main

// Expectations follow the supported platform set, never the predicate under test.
const testHasNativeLinkCount = true
