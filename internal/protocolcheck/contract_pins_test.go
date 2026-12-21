package protocolcheck

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func protocolPath(rel string) string {
	return filepath.Join("..", "..", "docs", "protocols", filepath.FromSlash(rel))
}

func loadProtocolJSON(t *testing.T, rel string, dst any) {
	t.Helper()
	raw, err := os.ReadFile(protocolPath(rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("unmarshal %s: %v", rel, err)
	}
}

type interfaceContract struct {
	ContractVersion string `json:"contract_version"`
	ProtocolFamily  string `json:"protocol_family"`
	Modules         []struct {
		ID           string            `json:"id"`
		CPSVolume    string            `json:"cps_volume"`
		Models       []string          `json:"models"`
		Schemas      []string          `json:"schemas"`
		Vectors      []string          `json:"vectors"`
		Adapters     []string          `json:"adapters"`
		Conformance  []string          `json:"conformance"`
		PinnedSHA256 map[string]string `json:"pinned_sha256"`
	} `json:"modules"`
}

func TestInterfaceContractPins(t *testing.T) {
	var contract interfaceContract
	loadProtocolJSON(t, "interface-contract.json", &contract)

	if contract.ContractVersion != "1.0.0" {
		t.Fatalf("contract_version = %q, want %q", contract.ContractVersion, "1.0.0")
	}
	if len(contract.Modules) == 0 {
		t.Fatal("interface-contract.json has no modules")
	}

	pinnedTotal := 0
	for _, mod := range contract.Modules {
		if mod.ID == "" {
			t.Fatal("module with empty id")
		}
		if len(mod.PinnedSHA256) == 0 {
			t.Errorf("module %s has no pinned_sha256 entries", mod.ID)
			continue
		}

		// Verify all declared artifact paths exist on disk.
		for _, group := range [][]string{mod.Models, mod.Schemas, mod.Vectors, mod.Adapters, mod.Conformance} {
			for _, rel := range group {
				if rel == "" || strings.Contains(rel, "..") || filepath.IsAbs(rel) {
					t.Fatalf("module %s has invalid path %q", mod.ID, rel)
				}
				if _, err := os.Stat(protocolPath(rel)); err != nil {
					t.Errorf("module %s missing referenced file %s: %v", mod.ID, rel, err)
				}
			}
		}

		// Verify every SHA-256 checksum pin matches the file on disk.
		for rel, wantHex := range mod.PinnedSHA256 {
			pinnedTotal++
			if rel == "" || strings.Contains(rel, "..") || filepath.IsAbs(rel) {
				t.Fatalf("module %s has invalid pinned path %q", mod.ID, rel)
			}
			raw, err := os.ReadFile(protocolPath(rel))
			if err != nil {
				t.Errorf("module %s pinned file %s unreadable: %v", mod.ID, rel, err)
				continue
			}
			sum := sha256.Sum256(raw)
			gotHex := hex.EncodeToString(sum[:])
			if gotHex != wantHex {
				t.Errorf("module %s file %s sha256 = %s, want %s", mod.ID, rel, gotHex, wantHex)
			}
		}
	}

	if pinnedTotal == 0 {
		t.Fatal("verified zero pinned checksums")
	}
}
