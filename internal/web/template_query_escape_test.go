package web

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// Every value a template interpolates into a query string with printf must
// pass through qv (url.QueryEscape). In a URL-start context html/template
// only normalises, so a raw "&", "#" or "=" in a reflected filter would add
// parameters to, or truncate, the page's own pager link.
func TestTemplateQueryValuesAreEscaped(t *testing.T) {
	format := regexp.MustCompile(`printf "([^"]*\?[^"]*)"`)
	err := fs.WalkDir(assets, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		b, err := fs.ReadFile(assets, path)
		if err != nil {
			return err
		}
		for n, line := range strings.Split(string(b), "\n") {
			for _, m := range format.FindAllStringSubmatchIndex(line, -1) {
				f := line[m[2]:m[3]]
				query := f[strings.IndexByte(f, '?'):]
				want := strings.Count(query, "%s") + strings.Count(query, "%v")
				// The arguments follow the format up to the end of the action.
				args := line[m[1]:]
				if i := strings.Index(args, "}}"); i >= 0 {
					args = args[:i]
				}
				if got := strings.Count(args, "(qv "); got < want {
					t.Errorf("%s:%d: %d query value(s) in %q, %d passed through qv", path, n+1, want, f, got)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
