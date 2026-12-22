package controller

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ext "github.com/pulseaiclub/phi/internal/extension/api"
	extensioncore "github.com/pulseaiclub/phi/internal/extension/core"
	"github.com/pulseaiclub/phi/internal/project"
)

func TestExtensionModelConfig(t *testing.T) {
	route := extensioncore.ModelRoute{Reg: ext.Model{
		Name: "gateway", API: "OpenAI", BaseURL: "https://example.test", APIKey: "secret",
		ContextWindow: 42000, ImageEnabled: true, ThinkEnabled: true, ThinkLevel: "high",
	}}
	cfg, err := extensionModelConfig(route, &project.Config{})
	require.NoError(t, err)
	assert.Equal(t, "gateway", cfg.Name)
	assert.Equal(t, "https://example.test", cfg.BaseURL)
	assert.Equal(t, "secret", cfg.APIKey)
	assert.Equal(t, 42000, cfg.ContextWindow)
	assert.True(t, cfg.ImageEnabled)
	assert.True(t, cfg.Think.Enabled)
}

func TestDirectExtensionModelRequiresBaseURL(t *testing.T) {
	_, err := extensionModelConfig(extensioncore.ModelRoute{Reg: ext.Model{Name: "bad"}}, &project.Config{})
	require.ErrorContains(t, err, "base_url")
}
