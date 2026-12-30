package controller

import (
	"github.com/pulseaiclub/phi/internal/core"
	"github.com/pulseaiclub/phi/internal/project"
	"github.com/pulseaiclub/phi/internal/project/model"
)

// resolveModelConfig resolves a switchable model name. A name unknown to
// config.yaml keeps the primary connection and only swaps the name
// (arbitrary-model workflow).
func resolveModelConfig(cfg *project.Config, name string) core.ModelConfig {
	if m, ok := cfg.FindModel(name); ok {
		return m
	}
	m := cfg.Model()
	m.Name = name
	if _, ok := model.Lookup(name); ok {
		m.Preset = ""
	}
	if model.ValidateThinking(m) != nil {
		m.Think = fallbackThinking(m)
	}
	return m
}

func fallbackThinking(m core.ModelConfig) core.ThinkConfig {
	if preset, ok := model.Lookup(m.Name); ok {
		cand := m
		cand.Think = preset.Config.Think
		if model.ValidateThinking(cand) == nil {
			return preset.Config.Think
		}
	}
	modes := model.ThinkingModes(m)
	mode := modes[len(modes)-1]
	return core.ThinkConfig{Mode: mode, Enabled: mode != core.Off}
}
