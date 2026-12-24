package web

import (
	"sort"
	"strings"
	"testing"
	"text/template/parse"
)

// emptyStateExempt lists the range loops that have no empty branch, keyed
// "template/define: range pipeline", with the reason the list can never be
// empty or why rendering nothing is the empty state. A new list without an
// empty branch fails TestListsDefineAnEmptyState until it gets one or a reason.
var emptyStateExempt = map[string]string{
	"admin_announcements/content: range .D.Options":               "optional \"replaces\" select, shown only when there is an announcement to replace",
	"admin_check/content: range .Findings":                        "findings listed only when the check fails; the pass or fail headline states the result",
	"admin_network/content: range $.BlockerLinks .Blockers false": "closure blocker list shown inside {{if .Blockers}} ... {{else}} closure form",
	"admin_policy/content: range .Lines":                          "change lines of a scheduled policy change, inside its notice",
	"dashboard/content: range .Notices":                           "announcements section shown only when there are announcements",
	"dashboard/content: range .Items":                             "onboarding checklist shown only while a step is open ({{with .Onboard}}); it hides itself when every step is done",
	"leave/content: range $.BlockerLinks .D.Blockers true":        "blocker notice shown only when departure is blocked",
	"rules/content: range .Lines":                                 "change lines of one rules version; a version without listed changes shows none",
	"shared/base: range .Errors":                                  "form error summary shown only when the form has errors",
	"trade_detail/content: range .Row.ReversedBy":                 "reversal links shown only for a reversed trade",
	"admin_home/content: range .Rows":                             "fixed overview rows, always rendered with counts",
	"admin_inactive/content: range .Actions":                      "per-row action links; a row with none shows no link",
	"admin_members/content: range .Actions":                       "per-row action links; a row with none shows no link",
	"shared/base: range .Nav":                                     "site navigation, never empty",
	"shared/histlist: range .ReversedBy":                          "per-row reversal links; a row that was not reversed has none",
	"shared/histlist: range .Rows":                                "callers guard the rows; checked by the call-site rule below",
	"shared/select: range .Opts":                                  "option lists; callers supply a first \"choose\" option or a fixed set",
	"shared/termsbox: range $.D.Paras":                            "inside {{with .D.Terms}}: published terms have paragraphs",
	"shared/txlist: range .Rows":                                  "callers guard the rows; checked by the call-site rule below",
	"dispute_view/content: range .Events":                         "a dispute's timeline always starts with its opening",
	"mfa_recovery/content: range .D":                              "a fresh set of recovery codes is never empty",
	"review_queue/content: range .Filters":                        "fixed status filter options",
	"terms/content: range $.D.Paras":                              "inside {{with .D.Terms}}: published terms have paragraphs",
	"rules/content: range .D.Rows":                                "a network always has its initial rules version",
	"admin_break_glass/content: range $.D.Outcomes":               "fixed review outcome select options",
	"admin_delegations/content: range .ScopeDescs":                "fixed list of the five narrow delegated scopes and their limits",
	"governance/content: range .MyDelegations":                    "optional section shown only when the caller holds active delegated scopes",
	"governance_proposals/content: range .Filters":                "fixed status filter options",
	"governance_reviewers/content: range .Objections":             "objections listed only when recorded; the count line states zero otherwise",
}

// listTemplates are shared list definitions; every {{template}} call of one
// must sit inside an {{if}} or {{with}} over the rows it passes.
var listTemplates = map[string]bool{"txlist": true, "histlist": true}

// UX-028: every list a screen renders defines its empty state. A range loop
// passes when it has its own {{else}}, or when it sits inside an {{if}} or
// {{with}} over the same value (alone or as an argument of or/and) that has an
// {{else}}, which is then the empty state. Anything else, such as an optional
// section left out when there is nothing to list, must be listed in
// emptyStateExempt with a reason. Loading (the shared live region) and error
// states (error.html) are common to all screens and tested elsewhere.
func TestListsDefineAnEmptyState(t *testing.T) {
	seen := map[string]bool{}
	var missing []string
	for page, tmpl := range mustLoadTemplates() {
		for _, def := range tmpl.Templates() {
			if def.Tree == nil || def.Tree.Root == nil {
				continue
			}
			// Named definitions (base.html, and helpers such as histlist) are
			// shared by every page that loads them: check each once.
			owner := page
			if def.Name() != "content" && def.Name() != page {
				owner = "shared"
			}
			walkCalls(def.Tree.Root, nil, func(call *parse.TemplateNode, rows string, guarded bool) {
				if !guarded {
					missing = append(missing, owner+"/"+def.Name()+": template "+call.Name+" with Rows "+rows)
				}
			})
			walkRanges(def.Tree.Root, nil, func(r *parse.RangeNode, guarded bool) {
				key := owner + "/" + def.Name() + ": range " + r.Pipe.String()
				if seen[key] {
					return
				}
				seen[key] = true
				if r.ElseList != nil || guarded {
					if _, ok := emptyStateExempt[key]; ok {
						t.Errorf("%s has an empty branch; remove it from emptyStateExempt", key)
					}
					return
				}
				if reason, ok := emptyStateExempt[key]; !ok || strings.TrimSpace(reason) == "" {
					missing = append(missing, key)
				}
			})
		}
	}
	sort.Strings(missing)
	for _, k := range missing {
		t.Errorf("%s: no empty state ({{else}} or a guarding {{if}}/{{with}} ... {{else}}) and no exemption", k)
	}
	for k := range emptyStateExempt {
		if !seen[k] {
			t.Errorf("emptyStateExempt entry %q matches no range loop", k)
		}
	}
}

// walkRanges calls fn for every range node under n. guarded reports whether an
// enclosing if/with with an else branch tests the same value (or is a with
// whose dot the range iterates).
func walkRanges(n parse.Node, guards []*parse.BranchNode, fn func(*parse.RangeNode, bool)) {
	switch x := n.(type) {
	case *parse.ListNode:
		if x == nil {
			return
		}
		for _, c := range x.Nodes {
			walkRanges(c, guards, fn)
		}
	case *parse.IfNode:
		walkRanges(x.List, append(guards, &x.BranchNode), fn)
		walkRanges(x.ElseList, guards, fn)
	case *parse.WithNode:
		walkRanges(x.List, append(guards, &x.BranchNode), fn)
		walkRanges(x.ElseList, guards, fn)
	case *parse.RangeNode:
		fn(x, isGuarded(x, guards))
		walkRanges(x.List, nil, fn) // a nested range iterates per item: outer guards do not apply
		walkRanges(x.ElseList, guards, fn)
	}
}

func isGuarded(r *parse.RangeNode, guards []*parse.BranchNode) bool {
	rp := r.Pipe.String()
	for i := len(guards) - 1; i >= 0; i-- {
		if guards[i].ElseList != nil && (testsValue(guards[i], rp) || (guards[i].NodeType == parse.NodeWith && rp == ".")) {
			return true
		}
	}
	return false
}

// testsValue reports whether the guard's pipeline is v or has v as an argument
// (for example {{if or .Waiting .Disputes}} tests .Disputes).
func testsValue(g *parse.BranchNode, v string) bool {
	if g.Pipe.String() == v {
		return true
	}
	for _, c := range g.Pipe.Cmds {
		for _, a := range c.Args {
			if a.String() == v {
				return true
			}
		}
	}
	return false
}

// walkCalls reports each {{template}} call of a list template with the Rows
// value it passes (from dict "Rows" X) and whether a guard with an else branch
// tests that value.
func walkCalls(n parse.Node, guards []*parse.BranchNode, fn func(*parse.TemplateNode, string, bool)) {
	switch x := n.(type) {
	case *parse.ListNode:
		if x == nil {
			return
		}
		for _, c := range x.Nodes {
			walkCalls(c, guards, fn)
		}
	case *parse.IfNode:
		walkCalls(x.List, append(guards, &x.BranchNode), fn)
		walkCalls(x.ElseList, guards, fn)
	case *parse.WithNode:
		walkCalls(x.List, append(guards, &x.BranchNode), fn)
		walkCalls(x.ElseList, guards, fn)
	case *parse.RangeNode:
		walkCalls(x.List, nil, fn)
		walkCalls(x.ElseList, guards, fn)
	case *parse.TemplateNode:
		if !listTemplates[x.Name] || x.Pipe == nil || len(x.Pipe.Cmds) != 1 {
			return
		}
		args := x.Pipe.Cmds[0].Args
		rows := ""
		for i := 0; i+1 < len(args); i++ {
			if a, ok := args[i].(*parse.StringNode); ok && a.Text == "Rows" {
				rows = args[i+1].String()
			}
		}
		guarded := false
		for i := len(guards) - 1; i >= 0 && !guarded; i-- {
			guarded = rows != "" && guards[i].ElseList != nil && testsValue(guards[i], rows)
		}
		fn(x, rows, guarded)
	}
}
