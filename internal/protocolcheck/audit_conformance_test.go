package protocolcheck

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/djshellshoxxx/circula/internal/domain"
	"github.com/djshellshoxxx/circula/internal/integrity"
)

type auditEventJSON struct {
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
	Hash             string   `json:"hash,omitempty"`
}

type auditChainVectorsDoc struct {
	Vectors []struct {
		ID       string         `json:"id"`
		Input    auditEventJSON `json:"input"`
		Expected struct {
			Hash string `json:"hash"`
		} `json:"expected"`
	} `json:"vectors"`
	Chains []struct {
		ID     string           `json:"id"`
		Events []auditEventJSON `json:"events"`
		Head   *struct {
			Seq  int64  `json:"seq"`
			Hash string `json:"hash"`
		} `json:"head"`
		ExpectedOK       bool     `json:"expected_ok"`
		ExpectedFindings []string `json:"expected_findings"`
	} `json:"chains"`
}

func toDomainAuditEvent(in auditEventJSON) *domain.AuditEvent {
	return &domain.AuditEvent{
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
		SubjectIDs:    append([]string(nil), in.SubjectIDs...),
		PrevHash:      in.PrevHash,
		Hash:          in.Hash,
	}
}

func TestAuditHashVectorsConformance(t *testing.T) {
	var doc auditChainVectorsDoc
	loadProtocolJSON(t, "audit-chain-vectors.json", &doc)
	if len(doc.Vectors) == 0 {
		t.Fatal("audit-chain-vectors.json has no vectors")
	}

	for _, vec := range doc.Vectors {
		t.Run(vec.ID, func(t *testing.T) {
			ev := toDomainAuditEvent(vec.Input)
			origSubjects := append([]string(nil), ev.SubjectIDs...)

			gotHex := integrity.AuditHash(ev)
			if !slices.Equal(ev.SubjectIDs, origSubjects) {
				t.Errorf("integrity.AuditHash mutated SubjectIDs: got %v, want %v", ev.SubjectIDs, origSubjects)
			}
			if gotHex != vec.Expected.Hash {
				t.Fatalf("AuditHash = %s, want %s", gotHex, vec.Expected.Hash)
			}

			gotBytes, err := hex.DecodeString(gotHex)
			if err != nil {
				t.Fatalf("decode gotHex: %v", err)
			}
			wantBytes, err := hex.DecodeString(vec.Expected.Hash)
			if err != nil {
				t.Fatalf("decode wantHash: %v", err)
			}
			if len(gotBytes) != 32 || !bytes.Equal(gotBytes, wantBytes) {
				t.Fatalf("digest bytes = %x, want %x", gotBytes, wantBytes)
			}

			// Subject order invariance: reversing SubjectIDs must yield the same digest.
			if len(ev.SubjectIDs) > 1 {
				reordered := toDomainAuditEvent(vec.Input)
				slices.Reverse(reordered.SubjectIDs)
				if h2 := integrity.AuditHash(reordered); h2 != gotHex {
					t.Errorf("subject order affected hash: got %s, want %s", h2, gotHex)
				}
			}

			// Field tamper sensitivity: changing Reason must alter the digest.
			tampered := toDomainAuditEvent(vec.Input)
			tampered.Reason += "x"
			if hTampered := integrity.AuditHash(tampered); hTampered == gotHex {
				t.Errorf("tampered Reason produced identical hash %s", gotHex)
			}
		})
	}
}

func TestAuditChainPropertiesConformance(t *testing.T) {
	var doc auditChainVectorsDoc
	loadProtocolJSON(t, "audit-chain-vectors.json", &doc)
	if len(doc.Chains) == 0 {
		t.Fatal("audit-chain-vectors.json has no chains")
	}

	for _, ch := range doc.Chains {
		t.Run(ch.ID, func(t *testing.T) {
			var findings []string
			var after int64
			prev := ""

			for _, raw := range ch.Events {
				ev := toDomainAuditEvent(raw)
				switch {
				case ev.Seq != after+1:
					findings = append(findings, fmt.Sprintf("audit sequence gap before %d", ev.Seq))
				case ev.PrevHash != prev:
					findings = append(findings, fmt.Sprintf("audit event %d breaks the hash chain", ev.Seq))
				case integrity.AuditHash(ev) != ev.Hash:
					findings = append(findings, fmt.Sprintf("audit event %d content does not match its hash", ev.Seq))
				}
				after, prev = ev.Seq, ev.Hash
			}

			if ch.Head == nil {
				if after > 0 {
					findings = append(findings, fmt.Sprintf("audit head record missing (chain ends at %d)", after))
				}
			} else {
				hs, hh := ch.Head.Seq, ch.Head.Hash
				switch {
				case hs <= 0:
					findings = append(findings, fmt.Sprintf("recorded audit head has invalid sequence %d", hs))
				case hs != after || hh != prev:
					findings = append(findings, fmt.Sprintf(
						"audit chain ends at event %d but the recorded head is %d: events were removed or the head was altered", after, hs))
				}
			}

			gotOK := len(findings) == 0
			if gotOK != ch.ExpectedOK {
				t.Errorf("chain ok = %t, want %t (findings=%v)", gotOK, ch.ExpectedOK, findings)
			}
			wantFindings := ch.ExpectedFindings
			if len(wantFindings) == 0 {
				wantFindings = nil
			}
			if !reflect.DeepEqual(findings, wantFindings) {
				t.Errorf("findings = %#v, want %#v", findings, wantFindings)
			}
		})
	}
}
