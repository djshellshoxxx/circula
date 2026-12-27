package main

import (
	"encoding/json"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"testing"
)

// This qualification-only witness checks the running binary's embedded build
// information against an independently observed private synthetic Git HEAD.
func TestQualificationEmbeddedBuildInfoWitness(t *testing.T) {
	targetGOMAXPROCS := runtime.GOMAXPROCS(0)
	if targetGOMAXPROCS != 1 {
		t.Fatalf("target GOMAXPROCS must be 1, got %d", targetGOMAXPROCS)
	}
	expectedRevision := os.Getenv("QUALIFICATION_EXPECTED_REVISION")
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(expectedRevision) {
		t.Fatal("qualification expected revision is missing or malformed")
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		t.Fatal("embedded build information unavailable")
	}
	if info.GoVersion != "go1.26.12" {
		t.Fatalf("embedded Go version mismatch: %q", info.GoVersion)
	}
	settings := make(map[string]string)
	for _, setting := range info.Settings {
		if _, duplicate := settings[setting.Key]; duplicate {
			t.Fatalf("duplicate embedded build setting: %q", setting.Key)
		}
		settings[setting.Key] = setting.Value
	}
	for key, want := range map[string]string{
		"GOOS":         "js",
		"GOARCH":       "wasm",
		"CGO_ENABLED":  "0",
		"vcs":          "git",
		"vcs.revision": expectedRevision,
		"vcs.modified": "false",
	} {
		got, present := settings[key]
		if !present || got != want {
			t.Fatalf("embedded build setting %q mismatch: got %q present %t", key, got, present)
		}
	}
	payload := struct {
		GoVersion  string               `json:"go_version"`
		GOMAXPROCS int                  `json:"gomaxprocs"`
		Settings   []debug.BuildSetting `json:"settings"`
	}{GoVersion: info.GoVersion, GOMAXPROCS: targetGOMAXPROCS, Settings: info.Settings}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("QUALIFICATION_BUILDINFO_JSON " + string(raw))
}
