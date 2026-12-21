//go:build ignore

// Offline CPS-013 audit hash adapter for trusted synthetic test cases, not a public API.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

type auditEventInput struct {
	PrevHash         string   `json:"prev_hash"`
	ID               string   `json:"id"`
	NetworkID        string   `json:"network_id"`
	Seq              int64    `json:"seq"`
	OccurredAtUnixMs int64    `json:"occurred_at_unix_ms"`
	ActorType        string   `json:"actor_type"`
	ActorID          string   `json:"actor_id"`
	Action           string   `json:"action"`
	TargetType       string   `json:"target_type"`
	TargetID         string   `json:"target_id"`
	RequestID        string   `json:"request_id"`
	IdemRef          string   `json:"idem_ref"`
	SummaryBefore    string   `json:"summary_before"`
	SummaryAfter     string   `json:"summary_after"`
	Reason           string   `json:"reason"`
	SubjectIDs       []string `json:"subject_ids"`
}

type auditHashOutput struct {
	Hash string `json:"hash"`
}

func run() error {
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, (16<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return fmt.Errorf("input size")
	}
	var inputs []auditEventInput
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&inputs); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("trailing input")
	}
	if len(inputs) == 0 || len(inputs) > 4096 {
		return fmt.Errorf("request count")
	}
	out := make([]auditHashOutput, 0, len(inputs))
	for _, in := range inputs {
		origSubjects := append([]string(nil), in.SubjectIDs...)
		ev := &domain.AuditEvent{
			ID:            in.ID,
			NetworkID:     in.NetworkID,
			Seq:           in.Seq,
			OccurredAt:    time.UnixMilli(in.OccurredAtUnixMs).UTC(),
			ActorType:     domain.ActorType(in.ActorType),
			ActorID:       in.ActorID,
			Action:        in.Action,
			TargetType:    in.TargetType,
			TargetID:      in.TargetID,
			RequestID:     in.RequestID,
			IdemRef:       in.IdemRef,
			SummaryBefore: in.SummaryBefore,
			SummaryAfter:  in.SummaryAfter,
			Reason:        in.Reason,
			SubjectIDs:    in.SubjectIDs,
			PrevHash:      in.PrevHash,
		}
		h := integrity.AuditHash(ev)
		if !slices.Equal(ev.SubjectIDs, origSubjects) {
			return fmt.Errorf("AuditHash mutated SubjectIDs")
		}
		out = append(out, auditHashOutput{Hash: h})
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
