//go:build ignore

// Offline CPS-013 adapter for synthetic audit events. Reads a JSON array of
// events on stdin and writes an array of {"hash": ...} computed by the real
// integrity.AuditHash. Not an API, not wired, no database access.
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

type eventIn struct {
	PrevHash         string   `json:"prev_hash"`
	ID               string   `json:"id"`
	NetworkID        string   `json:"network_id"`
	Seq              string   `json:"seq"`
	OccurredAtUnixMs string   `json:"occurred_at_unix_ms"`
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

func main() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(2)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in []eventIn
	if err := dec.Decode(&in); err != nil {
		os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(2)
	}
	out := make([]map[string]string, len(in))
	for i, e := range in {
		seq, err1 := strconv.ParseInt(e.Seq, 10, 64)
		ms, err2 := strconv.ParseInt(e.OccurredAtUnixMs, 10, 64)
		if err1 != nil || err2 != nil {
			os.Stderr.WriteString("bad integer\n")
			os.Exit(2)
		}
		ev := &domain.AuditEvent{
			ID: e.ID, NetworkID: e.NetworkID, Seq: seq, OccurredAt: time.UnixMilli(ms),
			ActorType: domain.ActorType(e.ActorType), ActorID: e.ActorID, Action: e.Action,
			TargetType: e.TargetType, TargetID: e.TargetID, RequestID: e.RequestID, IdemRef: e.IdemRef,
			SummaryBefore: e.SummaryBefore, SummaryAfter: e.SummaryAfter, Reason: e.Reason,
			SubjectIDs: e.SubjectIDs, PrevHash: e.PrevHash,
		}
		out[i] = map[string]string{"hash": integrity.AuditHash(ev)}
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		os.Exit(2)
	}
}
