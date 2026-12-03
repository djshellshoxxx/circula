// Package pwlist checks passwords against an offline breached-password list
// (SEC-002, DEC-006 recommendation "offline breached-password check enabled").
//
// The list is a text file with one SHA-1 digest per line, 40 hexadecimal
// digits, optionally followed by ":<count>", sorted ascending by digest. This
// is the format of the Have I Been Pwned "Pwned Passwords" SHA-1 download, so
// an operator can use that file unchanged. Lookups binary-search the file on
// disk with ReadAt, so a multi-gigabyte list costs no memory and the List is
// safe for concurrent use. Digest case is ignored.
package pwlist

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // G505: SHA-1 is the list's lookup key, not a password hash
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

// maxLine bounds one line, including its newline: 40 hex digits, a colon, a
// count of up to 20 digits and CRLF fit with room to spare.
const maxLine = 128

// sampleLines is how many evenly spaced lines Open checks for format and order.
const sampleLines = 64

// ErrMalformed reports a list that does not have the documented format.
var ErrMalformed = errors.New("pwlist: malformed list")

// List is an open, sorted breached-password list.
type List struct {
	f    *os.File
	size int64
	path string
}

// Open opens and checks a list: it must be a non-empty regular file whose
// first, last and evenly spaced sample lines are well formed and in order.
// A full scan is not done; Contains still rejects any malformed line it reads.
func Open(path string) (*List, error) {
	f, err := os.Open(path) //nolint:gosec // G304: operator-supplied config path
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("pwlist: %s is not a regular file", path)
	}
	if fi.Size() == 0 {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %s is empty", ErrMalformed, path)
	}
	l := &List{f: f, size: fi.Size(), path: path}
	if err := l.checkSample(); err != nil {
		_ = f.Close()
		return nil, err
	}
	return l, nil
}

// Close releases the file.
func (l *List) Close() error { return l.f.Close() }

// Contains reports whether the SHA-1 digest of password is listed.
func (l *List) Contains(password string) (bool, error) {
	sum := sha1.Sum([]byte(password)) //nolint:gosec // G401: lookup key of the list format
	var want [40]byte
	hex.Encode(want[:], sum[:])
	return l.containsKey(bytes.ToUpper(want[:]))
}

// containsKey binary-searches line starts in [lo, hi). Invariant: lo is a line
// start, every line starting before lo sorts below key, and every line
// starting at or after hi sorts above it.
func (l *List) containsKey(key []byte) (bool, error) {
	lo, hi := int64(0), l.size
	for lo < hi {
		mid := lo + (hi-lo)/2
		start := lo
		if mid > lo {
			s, err := l.nextLineStart(mid)
			if err != nil {
				return false, err
			}
			if s >= hi {
				hi = mid
				continue
			}
			start = s
		}
		digest, next, err := l.lineAt(start)
		if err != nil {
			return false, err
		}
		switch bytes.Compare(digest, key) {
		case 0:
			return true, nil
		case -1:
			lo = next
		default:
			hi = start
		}
	}
	return false, nil
}

// nextLineStart returns the first line start at or after off (off > 0): the
// byte after the first newline at or after off-1, or the file size.
func (l *List) nextLineStart(off int64) (int64, error) {
	var buf [maxLine]byte
	n, err := l.f.ReadAt(buf[:], off-1)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	if i := bytes.IndexByte(buf[:n], '\n'); i >= 0 {
		return off + int64(i), nil
	}
	if off-1+int64(n) >= l.size {
		return l.size, nil
	}
	return 0, fmt.Errorf("%w: line longer than %d bytes near offset %d", ErrMalformed, maxLine, off)
}

// lineAt parses the line starting at off and returns its upper-case digest
// and the offset of the next line.
func (l *List) lineAt(off int64) ([]byte, int64, error) {
	var buf [maxLine]byte
	n, err := l.f.ReadAt(buf[:], off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, err
	}
	line := buf[:n]
	next := off + int64(n)
	if i := bytes.IndexByte(line, '\n'); i >= 0 {
		line, next = line[:i], off+int64(i)+1
	} else if off+int64(n) < l.size {
		return nil, 0, fmt.Errorf("%w: line longer than %d bytes at offset %d", ErrMalformed, maxLine, off)
	}
	digest, err := parseLine(line)
	if err != nil {
		return nil, 0, fmt.Errorf("%w at offset %d", err, off)
	}
	return digest, next, nil
}

// parseLine validates "<40 hex>[:<digits>][\r]" and returns the upper-case digest.
func parseLine(line []byte) ([]byte, error) {
	line = bytes.TrimSuffix(line, []byte{'\r'})
	if len(line) < 40 {
		return nil, fmt.Errorf("%w: line shorter than a SHA-1 digest", ErrMalformed)
	}
	digest := bytes.ToUpper(line[:40])
	for _, c := range digest {
		if (c < '0' || c > '9') && (c < 'A' || c > 'F') {
			return nil, fmt.Errorf("%w: digest is not hexadecimal", ErrMalformed)
		}
	}
	if rest := line[40:]; len(rest) > 0 {
		if rest[0] != ':' || len(rest) == 1 {
			return nil, fmt.Errorf("%w: expected \":<count>\" after the digest", ErrMalformed)
		}
		for _, c := range rest[1:] {
			if c < '0' || c > '9' {
				return nil, fmt.Errorf("%w: count is not a whole number", ErrMalformed)
			}
		}
	}
	return digest, nil
}

// checkSample reads the first line and evenly spaced lines through the last,
// and requires each to parse and to sort strictly after the one before.
func (l *List) checkSample() error {
	var prev []byte
	var lastStart int64 = -1
	for i := 0; i <= sampleLines; i++ {
		off := l.size * int64(i) / sampleLines
		if i == sampleLines {
			off = l.size - 1 // the final line, whether or not it ends in a newline
		}
		start := int64(0)
		if off > 0 {
			s, err := l.lastLineStartAtOrBefore(off)
			if err != nil {
				return err
			}
			start = s
		}
		if start == lastStart {
			continue
		}
		lastStart = start
		digest, _, err := l.lineAt(start)
		if err != nil {
			return fmt.Errorf("%s: %w", l.path, err)
		}
		if prev != nil && bytes.Compare(prev, digest) >= 0 {
			return fmt.Errorf("%w: %s is not sorted ascending by digest (offset %d)", ErrMalformed, l.path, start)
		}
		prev = digest
	}
	return nil
}

// lastLineStartAtOrBefore returns the start of the line containing off. A
// trailing newline at off belongs to the line it ends.
func (l *List) lastLineStartAtOrBefore(off int64) (int64, error) {
	from := off - maxLine
	if from < 0 {
		from = 0
	}
	var buf [maxLine]byte
	n, err := l.f.ReadAt(buf[:off-from], from)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
		return from + int64(i) + 1, nil
	}
	if from == 0 {
		return 0, nil
	}
	return 0, fmt.Errorf("%w: line longer than %d bytes before offset %d", ErrMalformed, maxLine, off)
}
