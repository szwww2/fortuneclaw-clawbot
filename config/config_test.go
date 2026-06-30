package config

import (
	"encoding/json"
	"testing"
)

func TestAgentConfigUnmarshalEnv(t *testing.T) {
	var cfg Config
	data := []byte(`{
		"agents": {
			"claude": {
				"type": "cli",
				"command": "claude",
				"env": {
					"ANTHROPIC_API_KEY": "test-key",
					"EMPTY": ""
				}
			}
		}
	}`)

	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal config: %v", err)
	}

	ag, ok := cfg.Agents["claude"]
	if !ok {
		t.Fatalf("expected claude agent config")
	}
	if got := ag.Env["ANTHROPIC_API_KEY"]; got != "test-key" {
		t.Fatalf("ANTHROPIC_API_KEY = %q, want %q", got, "test-key")
	}
	if got, ok := ag.Env["EMPTY"]; !ok || got != "" {
		t.Fatalf("EMPTY = %q, present=%v; want empty string present", got, ok)
	}
}

func TestAgentConfigMarshalEnvRoundTrip(t *testing.T) {
	cfg := Config{
		Agents: map[string]AgentConfig{
			"claude": {
				Type:    "cli",
				Command: "claude",
				Env: map[string]string{
					"ANTHROPIC_API_KEY": "test-key",
					"EMPTY":             "",
				},
			},
		},
	}

	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}

	var decoded Config
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("round-trip unmarshal: %v", err)
	}

	got := decoded.Agents["claude"].Env
	if got["ANTHROPIC_API_KEY"] != "test-key" || got["EMPTY"] != "" {
		t.Fatalf("round-trip env = %#v", got)
	}
}

func TestAgentConfigWithoutEnvStillLoads(t *testing.T) {
	var cfg Config
	data := []byte(`{
		"agents": {
			"claude": {
				"type": "cli",
				"command": "claude"
			}
		}
	}`)

	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("unmarshal config without env: %v", err)
	}

	if cfg.Agents["claude"].Env != nil {
		t.Fatalf("Env = %#v, want nil", cfg.Agents["claude"].Env)
	}
}

func TestDefaultConfigInitializesAgentsMap(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Agents == nil {
		t.Fatal("DefaultConfig() Agents = nil, want initialized map")
	}
}

func TestLoadEnvOverridesTopLevelOnly(t *testing.T) {
	t.Setenv("WECLAW_DEFAULT_AGENT", "codex")
	t.Setenv("WECLAW_API_ADDR", "127.0.0.1:18011")

	cfg := DefaultConfig()
	cfg.Agents["claude"] = AgentConfig{
		Type: "cli",
		Env: map[string]string{
			"KEEP": "value",
		},
	}

	loadEnv(cfg)

	if cfg.DefaultAgent != "codex" {
		t.Fatalf("DefaultAgent = %q, want %q", cfg.DefaultAgent, "codex")
	}
	if cfg.APIAddr != "127.0.0.1:18011" {
		t.Fatalf("APIAddr = %q, want %q", cfg.APIAddr, "127.0.0.1:18011")
	}
	if got := cfg.Agents["claude"].Env["KEEP"]; got != "value" {
		t.Fatalf("agent env = %q, want preserved value", got)
	}
}

func TestLoadEnvConfiguresFortuneClawAgent(t *testing.T) {
	t.Setenv("FORTUNECLAW_STREAM_URL", "https://api.example.com/api/chat/stream")
	t.Setenv("FORTUNECLAW_API_KEY", "test-token")
	t.Setenv("FORTUNECLAW_CHANNEL", "clawbot")
	t.Setenv("FORTUNECLAW_LOCALE", "zh-Hans")

	cfg := DefaultConfig()
	loadEnv(cfg)

	agentCfg := cfg.Agents["fortuneclaw"]
	if agentCfg.Type != "fortuneclaw" || agentCfg.Endpoint != "https://api.example.com/api/chat/stream" {
		t.Fatalf("unexpected fortuneclaw agent config: %#v", agentCfg)
	}
	if agentCfg.APIKey != "test-token" || agentCfg.Channel != "clawbot" || agentCfg.Locale != "zh-Hans" {
		t.Fatalf("unexpected fortuneclaw fields: %#v", agentCfg)
	}
	if cfg.DefaultAgent != "fortuneclaw" {
		t.Fatalf("DefaultAgent = %q, want fortuneclaw", cfg.DefaultAgent)
	}
}

func TestLoadEnvPrefersInternalFortuneClawEndpoint(t *testing.T) {
	t.Setenv("FORTUNECLAW_INTERNAL_STREAM_URL", "http://user:8081/api/clawbot/internal/chat/stream")
	t.Setenv("FORTUNECLAW_SERVICE_TOKEN", "service-token")
	t.Setenv("FORTUNECLAW_STREAM_URL", "https://api.example.com/api/chat/stream")
	t.Setenv("FORTUNECLAW_API_KEY", "user-token")

	cfg := DefaultConfig()
	loadEnv(cfg)

	agentCfg := cfg.Agents["fortuneclaw"]
	if agentCfg.Endpoint != "http://user:8081/api/clawbot/internal/chat/stream" {
		t.Fatalf("Endpoint = %q, want internal endpoint", agentCfg.Endpoint)
	}
	if agentCfg.ServiceToken != "service-token" {
		t.Fatalf("ServiceToken = %q, want service-token", agentCfg.ServiceToken)
	}
}
