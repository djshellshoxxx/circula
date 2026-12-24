//go:build unix

package disclosure

import "syscall"

// noFollowOpenFlags prevent following a symlink swapped in at the target path
// and prevent blocking on a FIFO.
const noFollowOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
