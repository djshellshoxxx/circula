package pwlist

import (
	"crypto/sha1" //nolint:gosec // test mirrors the list format
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func digest(pw string) string {
	s := sha1.Sum([]byte(pw)) //nolint:gosec // list format
	return strings.ToUpper(hex.EncodeToString(s[:]))
}

// writeList writes lines built from passwords: sorted digests, each followed
// by suffix(i) (for example ":12"), joined by sep, with an optional final sep.
func writeList(t *testing.T, pws []string, lower bool, suffix func(int) string, sep string, trailing bool) string {
	t.Helper()
	ds := make([]string, len(pws))
	for i, p := range pws {
		ds[i] = digest(p)
	}
	sort.Strings(ds)
	var b strings.Builder
	for i, d := range ds {
		if lower {
			d = strings.ToLower(d)
		}
		b.WriteString(d + suffix(i))
		if i < len(ds)-1 || trailing {
			b.WriteString(sep)
		}
	}
	return writeRaw(t, b.String())
}

func writeRaw(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "list.txt")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustOpen(t *testing.T, p string) *List {
	t.Helper()
	l, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func contains(t *testing.T, l *List, pw string) bool {
	t.Helper()
	ok, err := l.Contains(pw)
	if err != nil {
		t.Fatalf("Contains(%q): %v", pw, err)
	}
	return ok
}

// Every listed password is found and unlisted ones are not, across list sizes,
// digest case, counts, CRLF and a missing final newline.
func TestContainsMatchesSetMembership(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	variants := []struct {
		name     string
		lower    bool
		suffix   func(int) string
		sep      string
		trailing bool
	}{
		{"hibp", false, func(i int) string { return fmt.Sprintf(":%d", i*7+1) }, "\r\n", true},
		{"bare-lf", false, func(int) string { return "" }, "\n", true},
		{"lower-no-final-newline", true, func(int) string { return ":3" }, "\n", false},
		{"crlf-no-final-newline", false, func(int) string { return "" }, "\r\n", false},
	}
	for _, v := range variants {
		for _, n := range []int{1, 2, 3, 7, 64, 65, 500} {
			t.Run(fmt.Sprintf("%s/%d", v.name, n), func(t *testing.T) {
				listed := make([]string, n)
				for i := range listed {
					listed[i] = fmt.Sprintf("listed-%d-%d", n, rng.Uint64())
				}
				l := mustOpen(t, writeList(t, listed, v.lower, v.suffix, v.sep, v.trailing))
				for _, p := range listed {
					if !contains(t, l, p) {
						t.Fatalf("listed password %q not found", p)
					}
				}
				for i := 0; i < 200; i++ {
					p := fmt.Sprintf("absent-%d", rng.Uint64())
					if contains(t, l, p) {
						t.Fatalf("absent password %q reported as listed", p)
					}
				}
			})
		}
	}
}

// Boundary digests just below the first and above the last line are absent.
func TestContainsExtremes(t *testing.T) {
	l := mustOpen(t, writeRaw(t, strings.Repeat("0", 39)+"1:5\n"+strings.Repeat("F", 39)+"E:1\n"))
	for key, want := range map[string]bool{
		strings.Repeat("0", 40):       false,
		strings.Repeat("0", 39) + "1": true,
		strings.Repeat("8", 40):       false,
		strings.Repeat("F", 39) + "E": true,
		strings.Repeat("F", 40):       false,
	} {
		got, err := l.containsKey([]byte(key))
		if err != nil || got != want {
			t.Fatalf("containsKey(%s) = %v, %v; want %v", key, got, err, want)
		}
	}
}

// Open refuses lists that do not match the documented format, so a wrong file
// fails at start-up rather than silently allowing or refusing passwords.
func TestOpenRejectsMalformedLists(t *testing.T) {
	a, b := strings.Repeat("A", 40), strings.Repeat("B", 40)
	cases := map[string]string{
		"empty":           "",
		"not hex":         strings.Repeat("G", 40) + "\n",
		"short digest":    strings.Repeat("A", 39) + "\n",
		"unsorted":        b + "\n" + a + "\n",
		"duplicate":       a + "\n" + a + "\n",
		"bad count":       a + ":x\n",
		"empty count":     a + ":\n",
		"no colon":        a + " 3\n",
		"blank last line": a + "\n\n",
		"overlong line":   a + ":" + strings.Repeat("1", 200) + "\n",
		"plaintext":       "password\n123456\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			l, err := Open(writeRaw(t, content))
			if err == nil {
				_ = l.Close()
				t.Fatalf("Open accepted %q", content)
			}
			if name != "empty" && !errors.Is(err, ErrMalformed) {
				t.Fatalf("error %v does not wrap ErrMalformed", err)
			}
		})
	}
	if _, err := Open(t.TempDir()); err == nil {
		t.Fatal("Open accepted a directory")
	}
	if _, err := Open(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("Open accepted a missing file")
	}
}

// A malformed line that the sample missed is reported by Contains, not
// treated as a miss.
func TestContainsReportsUnsampledDamage(t *testing.T) {
	var lines []string
	for i := 0; i < 2003; i++ { // odd count: the first probe is not a sampled line
		lines = append(lines, fmt.Sprintf("%040X", i+1))
	}
	content := strings.Join(lines, "\n") + "\n"
	// Damage the line found first by the search: the one starting just after the middle.
	mid := len(content) / 2
	start := strings.IndexByte(content[mid-1:], '\n') + mid
	damaged := content[:start] + "ZZ" + content[start+2:]
	l, err := Open(writeRaw(t, damaged))
	if err != nil {
		t.Fatalf("sample covered the damaged line; adjust the fixture: %v", err)
	}
	defer func() { _ = l.Close() }()
	if _, err := l.containsKey([]byte(fmt.Sprintf("%040X", 1))); !errors.Is(err, ErrMalformed) {
		t.Fatalf("Contains error = %v, want ErrMalformed", err)
	}
}

// Arbitrary file bytes never panic Open or Contains, and an accepted list
// answers without error for listed and unlisted keys or reports ErrMalformed.
func FuzzOpenContains(f *testing.F) {
	f.Add([]byte(strings.Repeat("A", 40)+":1\r\n"+strings.Repeat("B", 40)+":2\r\n"), "x")
	f.Add([]byte("\n\n\n"), "")
	f.Add([]byte(strings.Repeat("0", 40)), "password")
	f.Fuzz(func(t *testing.T, content []byte, pw string) {
		p := filepath.Join(t.TempDir(), "l")
		if err := os.WriteFile(p, content, 0o600); err != nil {
			t.Fatal(err)
		}
		l, err := Open(p)
		if err != nil {
			return
		}
		defer func() { _ = l.Close() }()
		if _, err := l.Contains(pw); err != nil && !errors.Is(err, ErrMalformed) {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
