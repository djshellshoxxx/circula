//go:build unix

package statebridge

import "syscall"

// safeReadOpenFlags fail closed on symlinks and avoid blocking on FIFOs.
const safeReadOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
