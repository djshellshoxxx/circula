package web

import (
	"bytes"
	"html"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// UX-023: every amount input states its accepted format in helper text, opens
// the numeric keypad (inputmode="decimal") and keeps both when it shows an
// error. These tests cover the listing price and the network setup amounts,
// which the trade, member limit, policy, adjustment, reversal and dispute
// forms already assert in their own catalogue tests.

var (
	ux023InputTag  = regexp.MustCompile(`<input\b[^>]*>`)
	ux023Attr      = regexp.MustCompile(`\s([a-zA-Z][a-zA-Z0-9-]*)(?:="([^"]*)")?`)
	ux023AmountKey = regexp.MustCompile(`(?i)amount|price|limit|grant|credit|fee|cost|balance`)
	ux023Format    = regexp.MustCompile(`(?i)amount in .*decimal place`)
)

type ux023Input struct {
	Name  string
	Attrs map[string]string
	Label string
	Hint  string
}

func ux023Render(t *testing.T, tpl string, p *page) string {
	t.Helper()
	var b bytes.Buffer
	if err := mustLoadTemplates()[tpl].ExecuteTemplate(&b, "base", p); err != nil {
		t.Fatalf("%s: %v", tpl, err)
	}
	return b.String()
}

// ux023Amounts returns every text-like input whose name looks like an amount,
// keyed by name, plus the label and hint text that belong to it. Discovery is
// by name, not by inputmode, so a field that lost its inputmode is still found.
func ux023Amounts(t *testing.T, body string) map[string]ux023Input {
	t.Helper()
	out := map[string]ux023Input{}
	for _, tag := range ux023InputTag.FindAllString(body, -1) {
		attrs := map[string]string{}
		for _, m := range ux023Attr.FindAllStringSubmatch(strings.TrimSuffix(strings.TrimPrefix(tag, "<input"), ">"), -1) {
			attrs[strings.ToLower(m[1])] = html.UnescapeString(m[2])
		}
		switch attrs["type"] {
		case "hidden", "checkbox", "radio", "password":
			continue
		}
		name := attrs["name"]
		if !ux023AmountKey.MatchString(name) {
			continue
		}
		in := ux023Input{Name: name, Attrs: attrs}
		id := attrs["id"]
		if m := regexp.MustCompile(`<label for="` + regexp.QuoteMeta(id) + `">(.*?)</label>`).FindStringSubmatch(body); m != nil {
			in.Label = html.UnescapeString(m[1])
		}
		for _, ref := range strings.Fields(attrs["aria-describedby"]) {
			if !strings.HasPrefix(ref, "h-") {
				continue
			}
			if m := regexp.MustCompile(`<p class="hint" id="` + regexp.QuoteMeta(ref) + `">(.*?)</p>`).FindStringSubmatch(body); m != nil {
				in.Hint = html.UnescapeString(m[1])
			}
		}
		if _, dup := out[name]; dup {
			t.Fatalf("amount input %q rendered twice", name)
		}
		out[name] = in
	}
	return out
}

func ux023Check(t *testing.T, page string, body string, want []string) {
	t.Helper()
	got := ux023Amounts(t, body)
	var names []string
	for n := range got {
		names = append(names, n)
	}
	sort.Strings(names)
	sort.Strings(want)
	// An exact match: a missing field and an unreviewed new amount field both fail.
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("%s: amount inputs found %v, expected %v", page, names, want)
	}
	if len(got) != len(want) {
		t.Fatalf("%s: found %d amount inputs, expected %d", page, len(got), len(want))
	}
	for _, name := range want {
		in := got[name]
		if in.Attrs["inputmode"] != "decimal" {
			t.Errorf("%s: %s lacks inputmode=\"decimal\" (has %q)", page, name, in.Attrs["inputmode"])
		}
		if in.Label == "" {
			t.Errorf("%s: %s has no label", page, name)
		}
		if in.Hint == "" {
			t.Errorf("%s: %s has no helper text reachable through aria-describedby=%q", page, name, in.Attrs["aria-describedby"])
		} else if !ux023Format.MatchString(in.Hint) {
			t.Errorf("%s: %s helper text %q does not state the amount format and decimal places", page, name, in.Hint)
		}
	}
}

func TestUX023ListingPriceDecimalKeypadAndFormat(t *testing.T) {
	for _, tc := range []struct{ tpl, hint string }{
		{"listing_form", "Leave empty if open to offers."},
		{"listing_edit", "Empty removes the price."},
	} {
		base := func() *page {
			return &page{Slug: "town", D: "listing-id", CSRF: "csrf-value", Idem: "idem-value", Unit: "credit", Dec: 2,
				V: map[string]string{"title": "Bike", "price": "1.25", "type": "offer", "status": "active"}}
		}
		body := ux023Render(t, tc.tpl, base())
		ux023Check(t, tc.tpl, body, []string{"price"})
		if ux023Amounts(t, body)["price"].Hint != "Amount in credits, up to 2 decimal places. "+tc.hint {
			t.Errorf("%s: price hint lost %q", tc.tpl, tc.hint)
		}
		// A refused price keeps the keypad and the format hint next to the error.
		p := base()
		p.Errors = []fieldErr{{"price", "Price: use at most 2 decimal places."}}
		body = ux023Render(t, tc.tpl, p)
		ux023Check(t, tc.tpl+" with error", body, []string{"price"})
		if !strings.Contains(body, `aria-describedby="h-price e-price"`) || !strings.Contains(body, `aria-invalid="true"`) {
			t.Errorf("%s: price error is not tied to the field next to its hint", tc.tpl)
		}
	}
}

func TestUX023SetupAmountsDecimalKeypadAndFormat(t *testing.T) {
	want := []string{"default_credit_limit", "signup_grant"}
	for _, secret := range []bool{true, false} {
		p := &page{Title: "Create a network", D: secret, CSRF: "csrf-value",
			V: map[string]string{"name": "Town", "decimals": "2", "default_credit_limit": "100", "signup_grant": "10"}}
		ux023Check(t, "setup", ux023Render(t, "setup", p), want)

		p.Errors = []fieldErr{
			{"default_credit_limit", "Default credit limit: use at most 2 decimal places."},
			{"signup_grant", "Sign-up grant: use at most 2 decimal places."},
		}
		body := ux023Render(t, "setup", p)
		ux023Check(t, "setup with errors", body, want)
		for _, name := range want {
			if !strings.Contains(body, `aria-describedby="h-`+name+` e-`+name+`"`) {
				t.Errorf("setup: %s error is not tied to the field next to its hint", name)
			}
		}
	}
}
