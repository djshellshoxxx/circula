//go:build !unix

package disclosure

// noFollowOpenFlags is zero on platforms without O_NOFOLLOW/O_NONBLOCK;
// callers still enforce os.Lstat + f.Stat + os.SameFile checks.
const noFollowOpenFlags = 0
