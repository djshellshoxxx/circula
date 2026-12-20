package service_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/service"
)

func TestCPSNetworkAccess(t *testing.T) {
	var suite struct {
		Protocol string
		Cases    []struct {
			Action            domain.Scope
			Scopes            []domain.Scope
			Reset, Member     bool
			Binding, Expected string
		}
	}
	data, err := os.ReadFile("../../docs/protocols/network-access-vectors.json")
	noErr(t, err)
	noErr(t, json.Unmarshal(data, &suite))
	if suite.Protocol != "CPS-015" || len(suite.Cases) != 96 {
		t.Fatal("unexpected scope suite")
	}
	w := newWorld(t, nil)
	outsider := w.Person("outside@example.org")
	for i, c := range suite.Cases {
		actor := w.a
		if !c.Member {
			actor = outsider
		}
		actor.Scopes = c.Scopes
		actor.MustChangePassword = c.Reset
		switch c.Binding {
		case "same":
			actor.NetworkScope = w.net.ID
		case "other":
			actor.NetworkScope = "other"
		case "any":
			actor.NetworkScope = ""
		default:
			t.Fatal(c.Binding)
		}
		switch c.Action {
		case domain.ScopeRead:
			_, err = w.Svc.GetNetwork(w.Ctx, actor, w.net.ID)
		case domain.ScopeWrite:
			_, err = w.propose(actor, w.bM, service.ProposerPays, 1)
		default:
			t.Fatal(c.Action)
		}
		got := "continue"
		if err != nil {
			got = string(domain.CodeOf(err))
		}
		if got != c.Expected {
			t.Errorf("case %d: got %q (%v), want %q", i, got, err, c.Expected)
		}
	}
}
