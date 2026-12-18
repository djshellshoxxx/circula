package protocolcheck

import (
	"errors"
	"testing"

	"github.com/djshellshoxxx/circula/internal/domain"
)

type transactionModelDoc struct {
	States      []string `json:"states"`
	Initial     string   `json:"initial"`
	Terminal    []string `json:"terminal"`
	Transitions []struct {
		From   string `json:"from"`
		Event  string `json:"event"`
		To     string `json:"to"`
		Effect string `json:"effect"`
	} `json:"transitions"`
}

func TestTransactionStateConformance(t *testing.T) {
	var doc transactionModelDoc
	loadProtocolJSON(t, "transaction-model.json", &doc)

	modelStates := make(map[string]bool, len(doc.States))
	for _, s := range doc.States {
		modelStates[s] = true
	}

	// Every persisted status in domain.AllTxStatuses must appear in the model;
	// TxAccepted is a transient conceptual intermediate inside the atomic accept unit.
	domainSet := make(map[domain.TxStatus]bool, len(domain.AllTxStatuses))
	for _, s := range domain.AllTxStatuses {
		domainSet[s] = true
		if s == domain.TxAccepted {
			continue
		}
		if !modelStates[string(s)] {
			t.Errorf("domain status %q missing from transaction-model.json states", s)
		}
	}
	for _, s := range doc.States {
		if s == doc.Initial {
			continue
		}
		if !domainSet[domain.TxStatus(s)] {
			t.Errorf("model state %q missing from domain.AllTxStatuses", s)
		}
	}

	// Terminal status alignment.
	terminalSet := make(map[domain.TxStatus]bool, len(doc.Terminal))
	for _, s := range doc.Terminal {
		st := domain.TxStatus(s)
		terminalSet[st] = true
		if !st.IsTerminal() {
			t.Errorf("model terminal status %q reports IsTerminal() == false", st)
		}
	}
	for _, s := range domain.AllTxStatuses {
		wantTerminal := terminalSet[s] || s == domain.TxAccepted
		if s.IsTerminal() != wantTerminal {
			t.Errorf("status %q IsTerminal() = %t, want %t", s, s.IsTerminal(), wantTerminal)
		}
	}

	// Map CPS-003 model events to domain.TxCommand and verify every model transition.
	eventToCommands := map[string][]domain.TxCommand{
		"accept":                        {domain.CmdAccept},
		"decline":                       {domain.CmdDecline},
		"withdraw":                      {domain.CmdCancel},
		"admin_or_departure_cancel":     {domain.CmdCancel},
		"expire":                        {domain.CmdExpire},
		"open_dispute":                  {domain.CmdOpenDispute},
		"full_reversal":                 {domain.CmdReverseFull},
		"resolve_without_full_reversal": {domain.CmdCloseDispute},
		"full_upheld_reversal":          {domain.CmdReverseFull},
	}

	permitted := make(map[domain.TxStatus]map[domain.TxCommand]domain.TxStatus)
	addPermitted := func(from domain.TxStatus, cmd domain.TxCommand, to domain.TxStatus) {
		if permitted[from] == nil {
			permitted[from] = make(map[domain.TxCommand]domain.TxStatus)
		}
		permitted[from][cmd] = to
	}

	for _, tr := range doc.Transitions {
		if tr.From == doc.Initial {
			if tr.Event != "propose" || tr.To != string(domain.TxProposed) {
				t.Errorf("unexpected initial transition: %+v", tr)
			}
			continue
		}
		cmds, ok := eventToCommands[tr.Event]
		if !ok {
			t.Fatalf("unmapped model event %q", tr.Event)
		}
		from := domain.TxStatus(tr.From)
		wantTo := domain.TxStatus(tr.To)
		for _, cmd := range cmds {
			gotTo, err := domain.NextTxStatus(from, cmd)
			if err != nil || gotTo != wantTo {
				t.Errorf("transition %s --%s (%s)--> got (%s, %v), want (%s, nil)",
					from, tr.Event, cmd, gotTo, err, wantTo)
			}
			addPermitted(from, cmd, wantTo)
		}
	}

	// Partial reversals keep the current state (completed -> completed, disputed -> disputed).
	addPermitted(domain.TxCompleted, domain.CmdReversePartial, domain.TxCompleted)
	addPermitted(domain.TxDisputed, domain.CmdReversePartial, domain.TxDisputed)

	// Exhaustive cross-product check over all (status, command) pairs.
	for _, from := range domain.AllTxStatuses {
		for _, cmd := range domain.AllTxCommands {
			got, err := domain.NextTxStatus(from, cmd)
			if want, ok := permitted[from][cmd]; ok {
				if err != nil || got != want {
					t.Errorf("%s --%s--> got (%s, %v), want (%s, nil)", from, cmd, got, err, want)
				}
				continue
			}
			if err == nil {
				t.Errorf("invalid transition %s --%s--> succeeded with %s, want CodeInvalidState", from, cmd, got)
				continue
			}
			if gotCode := domain.CodeOf(err); gotCode != domain.CodeInvalidState {
				t.Errorf("invalid transition %s --%s--> code = %q, want %q", from, cmd, gotCode, domain.CodeInvalidState)
			}
			if !errors.Is(err, domain.ErrInvalidState) {
				t.Errorf("invalid transition %s --%s--> error %v does not match ErrInvalidState", from, cmd, err)
			}
			if got != from {
				t.Errorf("invalid transition %s --%s--> mutated state to %s", from, cmd, got)
			}
		}
	}
}
