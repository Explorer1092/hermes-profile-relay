package relay

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const DefaultConfigPath = "~/.hermes/profile-relay.yaml"

type Config struct {
	Listen   ListenConfig    `yaml:"listen" json:"listen"`
	Profiles []ProfileConfig `yaml:"profiles" json:"profiles"`
}

type ListenConfig struct {
	Host string `yaml:"host" json:"host"`
	Port int    `yaml:"port" json:"port"`
	Key  string `yaml:"key" json:"-"`
}

type ProfileConfig struct {
	Name    string   `yaml:"name" json:"name"`
	Port    int      `yaml:"port" json:"port"`
	Key     string   `yaml:"key" json:"-"`
	Enabled *bool    `yaml:"enabled" json:"-"`
	Command []string `yaml:"command" json:"command,omitempty"`
}

func LoadConfig(path string) (Config, error) {
	if path == "" {
		path = DefaultConfigPath
	}
	expanded, err := ExpandPath(path)
	if err != nil {
		return Config{}, err
	}
	data, err := os.ReadFile(expanded)
	if err != nil {
		return Config{}, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func ExpandPath(path string) (string, error) {
	if path == "" || path[0] != '~' {
		return path, nil
	}
	if len(path) > 1 && path[1] != '/' {
		return "", fmt.Errorf("unsupported home path %q", path)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if len(path) == 1 {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}

func (c *Config) ApplyDefaults() {
	if c.Listen.Host == "" {
		c.Listen.Host = "127.0.0.1"
	}
}

func (c Config) Validate() error {
	if c.Listen.Port < 0 || c.Listen.Port > 65535 {
		return fmt.Errorf("listen port %d is out of range", c.Listen.Port)
	}

	seen := map[string]struct{}{}
	for i, profile := range c.Profiles {
		if profile.Name == "" {
			return fmt.Errorf("profiles[%d].name is required", i)
		}
		if _, ok := seen[profile.Name]; ok {
			return fmt.Errorf("duplicate profile name %q", profile.Name)
		}
		seen[profile.Name] = struct{}{}
		if profile.Port <= 0 || profile.Port > 65535 {
			return fmt.Errorf("profiles[%d].port %d is out of range", i, profile.Port)
		}
	}
	return nil
}

func (p ProfileConfig) IsEnabled() bool {
	return p.Enabled == nil || *p.Enabled
}

func (p ProfileConfig) BackendURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", p.Port)
}

type Status struct {
	Listen   StatusListen    `json:"listen"`
	Profiles []StatusProfile `json:"profiles"`
}

type StatusListen struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type StatusProfile struct {
	Name       string   `json:"name"`
	Port       int      `json:"port"`
	Enabled    bool     `json:"enabled"`
	BackendURL string   `json:"backend_url"`
	Command    []string `json:"command,omitempty"`
}

func NewStatus(cfg Config) Status {
	status := Status{
		Listen: StatusListen{
			Host: cfg.Listen.Host,
			Port: cfg.Listen.Port,
		},
		Profiles: make([]StatusProfile, 0, len(cfg.Profiles)),
	}
	for _, profile := range cfg.Profiles {
		status.Profiles = append(status.Profiles, StatusProfile{
			Name:       profile.Name,
			Port:       profile.Port,
			Enabled:    profile.IsEnabled(),
			BackendURL: profile.BackendURL(),
			Command:    append([]string(nil), profile.Command...),
		})
	}
	return status
}

func WriteStatusJSON(cfg Config, out interface{ Write([]byte) (int, error) }) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(NewStatus(cfg))
}

func (l ListenConfig) Address() string {
	host := l.Host
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, fmt.Sprint(l.Port))
}

func ConfigPathFromArgs(path string) string {
	if path == "" {
		return DefaultConfigPath
	}
	return path
}

var ErrUnauthorized = errors.New("unauthorized")
