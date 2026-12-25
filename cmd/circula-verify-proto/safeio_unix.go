//go:build unix

package main

import "syscall"

const safeOpenFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
