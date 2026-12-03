package web

import (
	"html"
	"regexp"
	"strings"
	"testing"
)

// This structural test guard permits the owner-approved navigation destination,
// while keeping remotely loaded resources and inline code/style forbidden.
func hasUnsafePageResources(body string) bool {
	if regexp.MustCompile(`(?is)<style\b|<script\b[^>]*>[^<]`).MatchString(body) {
		return true
	}
	tags := regexp.MustCompile(`(?is)<([a-z][a-z0-9-]*)\b((?:"[^"]*"|'[^']*'|[^'">])*)>`)
	attrs := regexp.MustCompile(`(?i)([a-z][a-z0-9_-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?`)
	for _, tag := range tags.FindAllStringSubmatch(body, -1) {
		values := map[string]string{}
		for _, attr := range attrs.FindAllStringSubmatch(tag[2], -1) {
			name := strings.ToLower(attr[1])
			if name == "style" {
				return true
			}
			value := attr[2] + attr[3] + attr[4]
			if _, duplicate := values[name]; duplicate {
				return true
			}
			values[name] = html.UnescapeString(value)
		}
		if strings.EqualFold(tag[1], "script") && strings.TrimSpace(values["src"]) == "" {
			return true
		}
		for _, name := range []string{"src", "href"} {
			value := values[name]
			lower := strings.ToLower(strings.TrimSpace(value))
			if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "//") {
				continue
			}
			allowed := strings.EqualFold(tag[1], "a") && name == "href" && value == "https://djshellshoxxx.github.io/circuitdriftlabs/"
			referrerProtected := false
			for _, rel := range strings.Fields(values["rel"]) {
				if strings.EqualFold(rel, "noreferrer") {
					referrerProtected = true
				}
			}
			if !allowed || !referrerProtected {
				return true
			}
		}
	}
	return false
}

func TestBrandingResourceBoundary(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		bad  bool
	}{
		"local assets":                           {`<link rel="stylesheet" href="/static/style.css"><script src="/static/app.js"></script>`, false},
		"authorized navigation":                  {`<a href="https://djshellshoxxx.github.io/circuitdriftlabs/" rel="noreferrer">Circuit Drift Labs</a>`, false},
		"navigation without referrer protection": {`<a href="https://djshellshoxxx.github.io/circuitdriftlabs/">CDL</a>`, true},
		"unapproved navigation":                  {`<a href="https://elsewhere.example/" rel="noreferrer">Elsewhere</a>`, true},
		"single quoted approved navigation":      {`<A HREF = 'https://djshellshoxxx.github.io/circuitdriftlabs/' REL = 'noopener noreferrer'>CDL</A>`, false},
		"mixed case external resource":           {`<SCRIPT SRC = 'HTTPS://elsewhere.example/code.js'></SCRIPT>`, true},
		"encoded external resource":              {`<img src="https:&#47;&#47;elsewhere.example/logo.svg">`, true},
		"duplicate resource attribute":           {`<script src="https://elsewhere.example/x.js" src="/static/app.js"></script>`, true},
		"duplicate link attribute":               {`<a href="https://elsewhere.example/" href="https://djshellshoxxx.github.io/circuitdriftlabs/" rel="noreferrer">CDL</a>`, true},
		"quoted greater than":                    {`<img alt=">" src="https://elsewhere.example/x.svg">`, true},
		"external stylesheet":                    {`<link href="https://djshellshoxxx.github.io/circuitdriftlabs/" rel="stylesheet">`, true},
		"external script":                        {`<script src="https://elsewhere.example/code.js"></script>`, true},
		"external image":                         {`<img src="https://elsewhere.example/logo.svg">`, true},
		"relative protocol resource":             {`<script src="//elsewhere.example/code.js"></script>`, true},
		"boolean duplicate rel":                  {`<a href="https://djshellshoxxx.github.io/circuitdriftlabs/" rel rel="noreferrer">CDL</a>`, true},
		"empty inline script":                    {`<script></script>`, true},
		"comment prefixed inline script":         {"<script><!--\nalert(1)\n//--></script>", true},
		"inline script":                          {`<script>alert(1)</script>`, true},
		"inline style attribute":                 {`<p style="color:red">Text</p>`, true},
		"inline style block":                     {`<style>p{color:red}</style>`, true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := hasUnsafePageResources(tc.body); got != tc.bad {
				t.Fatalf("unsafe=%v, want %v", got, tc.bad)
			}
		})
	}
}
