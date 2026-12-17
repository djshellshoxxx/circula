package web

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

var (
	ux027TagRe         = regexp.MustCompile(`(?is)<(/?)(button|input|select|textarea|form|fieldset|div|p)\b([^>]*)>`)
	ux027DisabledRe    = regexp.MustCompile(`(?i)(?:^|\s)disabled(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]+))?(?:\s|$)`)
	ux027AttrRe        = regexp.MustCompile(`(?is)([a-zA-Z_:][a-zA-Z0-9_.:-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	ux027IDOpenTagRe   = regexp.MustCompile(`(?is)<([a-zA-Z0-9]+)\b[^>]*\bid\s*=\s*(?:"([^"]+)"|'([^']+)')[^>]*>`)
	ux027HTMLTagStrip  = regexp.MustCompile(`(?s)<[^>]+>`)
	ux027TmplStrip     = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	ux027FormBlockRe   = regexp.MustCompile(`(?is)<form\b[^>]*>(.*?)</form>`)
	ux027FieldsetRe    = regexp.MustCompile(`(?is)<fieldset\b[^>]*>(.*?)</fieldset>`)
	ux027ControlElemRe = regexp.MustCompile(`(?is)<(button|input|select|textarea)\b[^>]*>.*?</(?:button|select|textarea)>|<(input)\b[^>]*>`)
)

func ux027ExtractIDTexts(src string) map[string]string {
	idTexts := map[string]string{}
	low := strings.ToLower(src)
	for _, m := range ux027IDOpenTagRe.FindAllStringSubmatchIndex(src, -1) {
		tag := strings.ToLower(src[m[2]:m[3]])
		id := ""
		if m[4] >= 0 {
			id = src[m[4]:m[5]]
		} else if m[6] >= 0 {
			id = src[m[6]:m[7]]
		}
		if id == "" {
			continue
		}
		closeTag := "</" + tag + ">"
		end := strings.Index(low[m[1]:], closeTag)
		if end < 0 {
			continue
		}
		inner := src[m[1] : m[1]+end]
		txt := strings.TrimSpace(ux027TmplStrip.ReplaceAllString(ux027HTMLTagStrip.ReplaceAllString(inner, " "), " "))
		if txt != "" {
			idTexts[id] = txt
		}
	}
	return idTexts
}

// ux027CheckDisabledControls parses HTML (or template source) and fails if any
// disabled button, input, select, or textarea lacks an accessible explanation
// via aria-describedby pointing to a non-empty element ID or visible text
// within the same form/fieldset/notice container.
func ux027CheckDisabledControls(src string) []string {
	idTexts := ux027ExtractIDTexts(src)

	var problems []string
	for _, m := range ux027TagRe.FindAllStringSubmatchIndex(src, -1) {
		closing := src[m[2]:m[3]] == "/"
		tag := strings.ToLower(src[m[4]:m[5]])
		if closing || (tag != "button" && tag != "input" && tag != "select" && tag != "textarea") {
			continue
		}
		attrsRaw := src[m[6]:m[7]]
		if !ux027DisabledRe.MatchString(" " + attrsRaw + " ") {
			continue
		}
		attrs := map[string]string{}
		for _, am := range ux027AttrRe.FindAllStringSubmatch(attrsRaw, -1) {
			val := am[2]
			if val == "" {
				val = am[3]
			}
			if val == "" {
				val = am[4]
			}
			attrs[strings.ToLower(am[1])] = val
		}

		// 1. Accessible aria-describedby pointing to an existing non-empty ID.
		described := false
		for _, id := range strings.Fields(attrs["aria-describedby"]) {
			if idTexts[id] != "" {
				described = true
				break
			}
		}
		if described {
			continue
		}

		// 2. Adjacent visible explanation within the same form or fieldset.
		pos := m[0]
		if hasExplanationInScope(src, pos, ux027FieldsetRe) || hasExplanationInScope(src, pos, ux027FormBlockRe) {
			continue
		}

		problems = append(problems, "bare disabled <"+tag+"> without aria-describedby or adjacent explanation: "+src[m[0]:m[1]])
	}
	return problems
}

func hasExplanationInScope(src string, pos int, blockRe *regexp.Regexp) bool {
	for _, loc := range blockRe.FindAllStringSubmatchIndex(src, -1) {
		if pos >= loc[0] && pos <= loc[1] {
			inner := src[loc[2]:loc[3]]
			withoutControls := ux027ControlElemRe.ReplaceAllString(inner, " ")
			textOnly := strings.TrimSpace(ux027TmplStrip.ReplaceAllString(ux027HTMLTagStrip.ReplaceAllString(withoutControls, " "), " "))
			if len(textOnly) >= 8 {
				return true
			}
		}
	}
	return false
}

// UX-027: static guard across all templates and client scripts, plus negative
// self-test proving bare disabled controls are caught.
func TestUX027StaticTemplatesAndScriptsHaveNoSilentDisabledControls(t *testing.T) {
	// Self-test: bare disabled controls must be rejected.
	bare := `<form method="post"><button type="submit" disabled>Send</button></form>`
	if got := ux027CheckDisabledControls(bare); len(got) == 0 {
		t.Fatal("guard failed to detect bare disabled button")
	}
	bareInput := `<input type="text" name="x" disabled>`
	if got := ux027CheckDisabledControls(bareInput); len(got) == 0 {
		t.Fatal("guard failed to detect bare disabled input")
	}
	// Explained disabled controls must pass.
	withAria := `<form><button type="submit" disabled aria-describedby="why">Send</button><p id="why">Paused.</p></form>`
	if got := ux027CheckDisabledControls(withAria); len(got) != 0 {
		t.Fatalf("guard rejected aria-describedby disabled button: %v", got)
	}
	withContainerNote := `<form><p class="hint">Account suspended; trading disabled.</p><button type="submit" disabled>Send</button></form>`
	if got := ux027CheckDisabledControls(withContainerNote); len(got) != 0 {
		t.Fatalf("guard rejected form-explained disabled button: %v", got)
	}

	files, err := fs.Glob(assets, "templates/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob templates: %v", err)
	}
	for _, f := range files {
		raw, err := fs.ReadFile(assets, f)
		if err != nil {
			t.Fatal(err)
		}
		if probs := ux027CheckDisabledControls(string(raw)); len(probs) > 0 {
			t.Errorf("%s has unexplained disabled control(s): %v", f, probs)
		}
	}

	js, err := fs.ReadFile(assets, "static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	jsLower := strings.ToLower(string(js))
	if strings.Contains(jsLower, ".disabled") || strings.Contains(jsLower, `setattribute("disabled"`) || strings.Contains(jsLower, `setattribute('disabled'`) {
		t.Errorf("static/app.js mutates disabled state; verify accessible explanation")
	}
}

// UX-027: rendered key pages (suspended member, frozen network, zero available
// credit, single-admin departure, trade forms, admin actions) never render a
// silently disabled control and always surface visible explanations when
// capabilities are restricted.
func TestUX027RenderedPagesHaveNoSilentlyDisabledControls(t *testing.T) {
	w := newWorld(t)
	base := w.base()

	// Seed a pending trade so trade detail/action pages are exercised.
	prop, err := w.env.Svc.ProposeTransaction(w.env.Ctx, w.alice, w.net.ID, service.ProposeInput{
		CounterpartyID: w.bobM.ID,
		Direction:      service.ProposerPays,
		Amount:         w.net.Policy.DefaultCreditLimit, // consumes all of alice's available credit
		Note:           "Full limit trade",
		IdempotencyKey: w.env.Key(),
	})
	if err != nil {
		t.Fatal(err)
	}

	checkPage := func(t *testing.T, b *browser, path string, wants ...string) {
		t.Helper()
		pg := b.get(path)
		if pg.Status != http.StatusOK {
			t.Fatalf("GET %s status = %d", path, pg.Status)
		}
		if probs := ux027CheckDisabledControls(pg.Body); len(probs) > 0 {
			t.Errorf("GET %s has unexplained disabled control(s): %v", path, probs)
		}
		if len(wants) > 0 {
			b.mustContain(pg, wants...)
		}
	}

	t.Run("zero available credit", func(t *testing.T) {
		alice := w.browser(t)
		alice.login("alice@example.org")
		checkPage(t, alice, base, "No credit available right now")
		checkPage(t, alice, base+"/trades/new", "Who is the trade with?")
	})

	t.Run("trade forms and actions", func(t *testing.T) {
		alice := w.browser(t)
		alice.login("alice@example.org")
		checkPage(t, alice, base+"/trades")
		checkPage(t, alice, base+"/trades/"+prop.ID)
		checkPage(t, alice, base+"/trades/"+prop.ID+"/cancel")

		bob := w.browser(t)
		bob.login("bob@example.org")
		checkPage(t, bob, base+"/trades/"+prop.ID)
		checkPage(t, bob, base+"/trades/"+prop.ID+"/accept")
		checkPage(t, bob, base+"/trades/"+prop.ID+"/decline")
	})

	t.Run("single-admin departure", func(t *testing.T) {
		adm := w.browser(t)
		adm.login("admin@example.org")
		checkPage(t, adm, base+"/leave", "You cannot leave yet:", "last active administrator")
	})

	t.Run("admin actions", func(t *testing.T) {
		adm := w.browser(t)
		adm.login("admin@example.org")
		for _, p := range []string{
			base + "/admin",
			base + "/admin/members",
			base + "/admin/members/" + w.bobM.ID + "/limit",
			base + "/admin/members/" + w.bobM.ID + "/suspend",
			base + "/admin/network",
			base + "/admin/policy",
			base + "/admin/invitations",
			base + "/admin/adjust",
			base + "/admin/reverse",
		} {
			checkPage(t, adm, p)
		}
	})

	t.Run("suspended member", func(t *testing.T) {
		if err := w.env.Svc.SuspendMember(w.env.Ctx, w.admin, w.net.ID, w.bobM.ID, "paused for review"); err != nil {
			t.Fatal(err)
		}
		bob := w.browser(t)
		bob.login("bob@example.org")
		checkPage(t, bob, base, "suspended")
		checkPage(t, bob, base+"/trades", "suspended")
		checkPage(t, bob, base+"/history", "suspended")
		checkPage(t, bob, base+"/leave", "suspended")
		if pg := bob.get(base + "/listings"); pg.Status != http.StatusForbidden {
			t.Fatalf("suspended member GET listings status = %d, want 403", pg.Status)
		} else if probs := ux027CheckDisabledControls(pg.Body); len(probs) > 0 {
			t.Errorf("GET %s/listings (403) has unexplained disabled control(s): %v", base, probs)
		}
	})

	t.Run("frozen network", func(t *testing.T) {
		w.env.Svc.FreezeNetwork(w.net.ID, "ledger verification mismatch")
		alice := w.browser(t)
		alice.login("alice@example.org")
		checkPage(t, alice, base, "This network is read-only while its ledger is being checked")
		checkPage(t, alice, base+"/listings", "This network is read-only while its ledger is being checked")
		checkPage(t, alice, base+"/trades", "This network is read-only while its ledger is being checked")
		adm := w.browser(t)
		adm.login("admin@example.org")
		checkPage(t, adm, base+"/admin", "This network is read-only", "Frozen since")
	})

	// Ensure unused import is satisfied if domain package is only referenced via status constants.
	_ = domain.MemberSuspended
}
