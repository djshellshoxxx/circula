package web

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/djshellshoxxx/circula/internal/statebridge"
	"github.com/djshellshoxxx/circula/internal/statecommit"
	"github.com/djshellshoxxx/circula/internal/verifyevidence"
)

func init() {
	extraRoutes = append(extraRoutes, func(s *server) {
		s.mux.HandleFunc("GET /n/{slug}/integrity", s.netH(s.agIntegrityPage))
		s.mux.HandleFunc("GET /n/{slug}/integrity/evidence.json", s.netH(s.agIntegrityEvidenceJSON))
	})
}

type agInclusionProofView struct {
	Query          string
	LeafIndex      int
	TreeSize       int
	LeafHashHex    string
	AuditPathHex   []string
	EntriesRoot    string
	CommitmentHash string
	RootVerified   bool
	StatusText     string
}

type agIntegrityData struct {
	Available         bool
	Verified          bool
	GuaranteeLevel    string
	ProtocolVersion   string
	InstanceID        string
	HasCommitment     bool
	Commitment        *statecommit.StateCommitment
	GenesisCommitment string
	TransitionCount   int
	AnomalyCount      int
	Anomalies         []statebridge.Anomaly
	OperatorWarning   string
	Prevention        []string
	Detection         []string
	Recovery          []string
	ProofRequested    bool
	ProofQuery        string
	ProofError        string
	Proof             *agInclusionProofView
	EvidenceHref      string
	CLIVerifyCmd      string
}

func (s *server) agIntegrityPage(w http.ResponseWriter, r *http.Request, c *rc) {
	now := s.opts.Clock.Now().UTC()
	queryEntry := strings.TrimSpace(r.URL.Query().Get("entry"))
	p := &page{
		Title: "State integrity and verification",
		V:     map[string]string{"entry": queryEntry},
	}

	baseline := statebridge.DefaultGuaranteeBoundaries(verifyevidence.GuaranteeSelfConsistentOnly)
	d := &agIntegrityData{
		OperatorWarning: statebridge.OperatorOnlyWarning,
		Prevention:      baseline.Prevention,
		Detection:       baseline.Detection,
		Recovery:        baseline.Recovery,
		EvidenceHref:    c.base() + "/integrity/evidence.json",
		CLIVerifyCmd:    "circula state-verify-offline -in circula-evidence.json",
	}

	if s.opts.State == nil {
		p.D = d
		s.render(w, r, c, "ag_integrity", http.StatusOK, p)
		return
	}

	report, err := s.opts.State.CommitNetwork(r.Context(), c.Net.ID, now)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	d.Available = true
	if report != nil {
		d.ProtocolVersion = report.Context.ProtocolVersion
		d.InstanceID = report.Context.InstanceID
		d.Commitment = report.Commitment
		d.HasCommitment = report.Commitment != nil
		d.GenesisCommitment = report.GenesisCommitment
		d.TransitionCount = len(report.Transitions)
		d.Anomalies = report.Anomalies
		d.AnomalyCount = len(report.Anomalies)
		if report.VerificationResult != nil {
			d.GuaranteeLevel = string(report.VerificationResult.GuaranteeLevel)
			d.Verified = report.VerificationResult.OK && len(report.Anomalies) == 0 && report.Commitment != nil
		}
		if len(report.GuaranteeBoundary.Prevention) > 0 {
			d.Prevention = report.GuaranteeBoundary.Prevention
		}
		if len(report.GuaranteeBoundary.Detection) > 0 {
			d.Detection = report.GuaranteeBoundary.Detection
		}
		if len(report.GuaranteeBoundary.Recovery) > 0 {
			d.Recovery = report.GuaranteeBoundary.Recovery
		}
	}

	if queryEntry != "" {
		d.ProofRequested = true
		d.ProofQuery = queryEntry
		proof, proofCommit, perr := s.opts.State.EntryInclusionProof(r.Context(), c.Net.ID, queryEntry, now)
		if perr != nil {
			if errors.Is(perr, statecommit.ErrEntryTampered) || errors.Is(perr, statebridge.ErrInvalidOptions) {
				d.ProofError = "No committed ledger entry matched the provided entry or transaction identifier."
			} else {
				d.ProofError = "An inclusion proof could not be computed because the network state commitment did not verify."
			}
		} else if proof != nil && proofCommit != nil {
			d.Proof = buildInclusionProofView(queryEntry, proof, proofCommit)
		}
	}

	p.D = d
	s.render(w, r, c, "ag_integrity", http.StatusOK, p)
}

func buildInclusionProofView(query string, proof *statecommit.InclusionProof, commit *statecommit.StateCommitment) *agInclusionProofView {
	auditPath := make([]string, len(proof.AuditPath))
	for i, node := range proof.AuditPath {
		auditPath[i] = hex.EncodeToString(node[:])
	}

	rootVerified := false
	statusText := "Verification failed: inclusion proof did not match the committed entries root."
	if rootBytes, err := statecommit.DecodeStrictLowerHex(commit.EntriesRoot, 32); err == nil {
		var root32 [32]byte
		copy(root32[:], rootBytes)
		if verr := statecommit.VerifyInclusionProofAgainst(proof, int(commit.EntryCount), root32); verr == nil {
			rootVerified = true
			statusText = "Verified: leaf hash and RFC 6962 audit path reconstruct the committed entries root."
		}
	}

	return &agInclusionProofView{
		Query:          query,
		LeafIndex:      proof.LeafIndex,
		TreeSize:       proof.TreeSize,
		LeafHashHex:    hex.EncodeToString(proof.LeafHash[:]),
		AuditPathHex:   auditPath,
		EntriesRoot:    commit.EntriesRoot,
		CommitmentHash: commit.CommitmentHash,
		RootVerified:   rootVerified,
		StatusText:     statusText,
	}
}

func (s *server) agIntegrityEvidenceJSON(w http.ResponseWriter, r *http.Request, c *rc) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="circula-evidence.json"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if s.opts.State == nil {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("{\"available\":false,\"reason\":\"state verification bridge not configured\"}\n"))
		return
	}

	exp, err := s.opts.State.ExportEvidence(r.Context(), c.Net.ID, s.opts.Clock.Now().UTC())
	if err != nil {
		s.log.Error("state evidence export failed", "request_id", reqID(r), "network", c.Net.ID, "err", err)
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"available": false,
			"reason":    "state evidence export could not be produced for the current network state",
		})
		return
	}

	raw, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		s.log.Error("state evidence marshal failed", "request_id", reqID(r), "network", c.Net.ID, "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("{\"available\":false,\"reason\":\"failed to serialize state evidence bundle\"}\n"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
}
