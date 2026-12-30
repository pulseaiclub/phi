package controller

import (
	"testing"

	"github.com/stretchr/testify/assert"

	domain "github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/project"
)

func testModelConfig() *project.Config {
	return &project.Config{
		Models: []domain.ModelConfig{{
			Name: "primary", APIKey: "sk-p", BaseURL: "http://primary.example/v1", ContextWindow: 8,
		}},
		SkillPaths: []string{"/skills"},
	}
}

func TestResolveModelConfig(t *testing.T) {
	cfg := testModelConfig()

	m := resolveModelConfig(cfg, "primary")
	assert.Equal(t, "primary", m.Name)

	// Unknown names keep the primary connection and swap the name only
	// (arbitrary-model workflow).
	m = resolveModelConfig(cfg, "some-other-model")
	assert.Equal(t, "some-other-model", m.Name)
	assert.Equal(t, "http://primary.example/v1", m.BaseURL)
	assert.Equal(t, "sk-p", m.APIKey)

	// Switching an unconfigured model onto a primary connection clears any old
	// preset binding and falls back when the primary ThinkMode is unsupported.
	offPrimary := &project.Config{
		Models: []domain.ModelConfig{{
			Name: "claude-sonnet-4-6", Preset: "claude-sonnet-4-6",
			API: domain.Anthropic, BaseURL: "https://api.anthropic.com", APIKey: "sk-ant",
			Think: domain.ThinkConfig{Enabled: false, Mode: domain.Off},
		}},
	}
	m = resolveModelConfig(offPrimary, "claude-opus-5-5")
	assert.Empty(t, m.Preset)
	assert.Equal(t, domain.ThinkConfig{Enabled: true, Mode: domain.High}, m.Think)

	// Unrecognized gateway names keep the primary connection's preset binding.
	m = resolveModelConfig(offPrimary, "opaque-route-v2")
	assert.Equal(t, "claude-sonnet-4-6", m.Preset)
	assert.Equal(t, domain.ThinkConfig{Enabled: false, Mode: domain.Off}, m.Think)

	xhighPrimary := &project.Config{
		Models: []domain.ModelConfig{{
			Name: "claude-opus-5-5", API: domain.Anthropic, BaseURL: "https://api.anthropic.com", APIKey: "sk-ant",
			Think: domain.ThinkConfig{Enabled: true, Mode: domain.XHigh},
		}},
	}
	m = resolveModelConfig(xhighPrimary, "claude-sonnet-4-6")
	assert.Equal(t, domain.ThinkConfig{Enabled: true, Mode: domain.High}, m.Think)
}
