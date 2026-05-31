package relay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigReadsYAMLAndDefaultsListenHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile-relay.yaml")
	data := []byte(`
listen:
  port: 18080
  key: relay-key
profiles:
  - name: alpha
    port: 10001
    key: alpha-key
  - name: beta
    port: 10002
    key: beta-key
    enabled: false
    command: ["hermes", "--profile", "beta", "serve"]
`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Listen.Host != "127.0.0.1" {
		t.Fatalf("host = %q, want 127.0.0.1", cfg.Listen.Host)
	}
	if cfg.Listen.Port != 18080 {
		t.Fatalf("port = %d, want 18080", cfg.Listen.Port)
	}
	if cfg.Listen.Key != "relay-key" {
		t.Fatalf("key = %q, want relay-key", cfg.Listen.Key)
	}
	if len(cfg.Profiles) != 2 {
		t.Fatalf("profiles = %d, want 2", len(cfg.Profiles))
	}
	if !cfg.Profiles[0].IsEnabled() {
		t.Fatal("profile without enabled should default to enabled")
	}
	if cfg.Profiles[1].IsEnabled() {
		t.Fatal("profile with enabled false should be disabled")
	}
	if got := cfg.Profiles[1].Command; len(got) != 4 || got[0] != "hermes" || got[3] != "serve" {
		t.Fatalf("command = %#v", got)
	}
}

func TestStatusPayloadIncludesListenProfilesAndBackendURLs(t *testing.T) {
	cfg := Config{
		Listen: ListenConfig{Host: "0.0.0.0", Port: 18080, Key: "relay-key"},
		Profiles: []ProfileConfig{
			{Name: "alpha", Port: 10001, Key: "alpha-key"},
			{Name: "beta", Port: 10002, Key: "beta-key", Enabled: boolPtr(false), Command: []string{"hermes", "serve"}},
		},
	}

	payload := NewStatus(cfg)
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	var decoded struct {
		Listen struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		} `json:"listen"`
		Profiles []struct {
			Name       string   `json:"name"`
			Port       int      `json:"port"`
			Enabled    bool     `json:"enabled"`
			BackendURL string   `json:"backend_url"`
			Command    []string `json:"command,omitempty"`
		} `json:"profiles"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}

	if decoded.Listen.Host != "0.0.0.0" || decoded.Listen.Port != 18080 {
		t.Fatalf("listen = %#v", decoded.Listen)
	}
	if decoded.Profiles[0].BackendURL != "http://127.0.0.1:10001/v1/chat/completions" {
		t.Fatalf("backend_url = %q", decoded.Profiles[0].BackendURL)
	}
	if !decoded.Profiles[0].Enabled {
		t.Fatal("alpha should be enabled")
	}
	if decoded.Profiles[1].Enabled {
		t.Fatal("beta should be disabled")
	}
}
