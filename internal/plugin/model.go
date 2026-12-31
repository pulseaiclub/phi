package plugin

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"

	"github.com/pulseaiclub/lug"

	"github.com/pulseaiclub/phi/internal/core"
)

// ModelProvider is a plugin-declared endpoint serving one or more models, in
// the shape of core.ModelConfig connection defaults.
type ModelProvider struct {
	ID      string
	API     core.RouterType
	BaseURL string
	Models  []ModelSpec
}

// ModelSpec describes one model served by a ModelProvider.
type ModelSpec struct {
	ID            string
	ContextWindow int
	MaxTokens     int
	ImageEnabled  bool
}

// Configs converts the provider into app-level model configs named
// "<provider>/<model>", carrying the connection defaults. api_key stays empty:
// local endpoints work as-is, hosted ones take a key from a same-named
// models[] entry in config.yaml (config wins over the registration).
func (p ModelProvider) Configs() []core.ModelConfig {
	configs := make([]core.ModelConfig, 0, len(p.Models))
	for _, m := range p.Models {
		configs = append(configs, core.ModelConfig{
			Name:          p.ID + "/" + m.ID,
			BaseURL:       p.BaseURL,
			API:           p.API,
			ContextWindow: m.ContextWindow,
			MaxTokens:     m.MaxTokens,
			ImageEnabled:  m.ImageEnabled,
		})
	}
	return configs
}

var modelAPIs = map[core.RouterType]bool{
	core.OpenAI:          true,
	core.OpenAIResponses: true,
	core.Anthropic:       true,
	core.Gemini:          true,
}

// parseModel validates one plugin.model{...} declaration. Errors surface as
// setup-phase diagnostics: a bad declaration contributes nothing. The runtime
// parameter is unused; the parse signature is shared across kinds.
func parseModel(table *lug.Table, _ *PluginRuntime) (ModelProvider, error) {
	allowed := map[string]bool{"id": true, "api": true, "base_url": true, "models": true}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || !allowed[name] {
			return ModelProvider{}, fmt.Errorf("provider has unknown field %q", name)
		}
	}
	id, ok := lug.AsString(table.Get(lug.String("id")))
	if !ok || !packageNamePattern.MatchString(id) {
		return ModelProvider{}, errors.New("provider id must match [a-zA-Z0-9][a-zA-Z0-9_.-]* and be non-empty")
	}
	apiText, ok := lug.AsString(table.Get(lug.String("api")))
	if !ok {
		return ModelProvider{}, errors.New("provider api must be a string")
	}
	api := core.RouterType(apiText)
	if !modelAPIs[api] {
		return ModelProvider{}, fmt.Errorf(
			"provider api must be OpenAI, OpenAIResponses, Anthropic, or Gemini, got %q", apiText)
	}
	baseURL, ok := lug.AsString(table.Get(lug.String("base_url")))
	if !ok {
		return ModelProvider{}, errors.New("provider base_url must be a string")
	}
	if err := checkEndpoint(baseURL); err != nil {
		return ModelProvider{}, err
	}
	items, err := denseArray(table.Get(lug.String("models")))
	if err != nil {
		return ModelProvider{}, err
	}
	provider := ModelProvider{ID: id, API: api, BaseURL: baseURL}
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		spec, err := parseModelSpec(item)
		if err != nil {
			return ModelProvider{}, fmt.Errorf("models[%d]: %w", i+1, err)
		}
		if seen[spec.ID] {
			return ModelProvider{}, fmt.Errorf("models[%d]: duplicate model id %q", i+1, spec.ID)
		}
		seen[spec.ID] = true
		provider.Models = append(provider.Models, spec)
	}
	return provider, nil
}

func parseModelSpec(value lug.Value) (ModelSpec, error) {
	table := value.Table()
	if table == nil {
		return ModelSpec{}, errors.New("expected a table")
	}
	allowed := map[string]bool{"id": true, "context_window": true, "max_tokens": true, "image_enabled": true}
	for key, _, ok := table.Next(lug.Nil); ok; key, _, ok = table.Next(key) {
		name, isString := lug.AsString(key)
		if !isString || !allowed[name] {
			return ModelSpec{}, fmt.Errorf("unknown field %q", name)
		}
	}
	// Colons are legal in model ids (Ollama tags like "gpt-oss:20b"); only the
	// provider segment forms the namespace, so just ban "/" and whitespace.
	id, ok := lug.AsString(table.Get(lug.String("id")))
	if !ok || id == "" || id != strings.TrimSpace(id) || strings.ContainsAny(id, " \t\r\n/") {
		return ModelSpec{}, errors.New("id must be a non-empty string without '/' or whitespace")
	}
	window, err := positiveInt(table.Get(lug.String("context_window")), "context_window")
	if err != nil {
		return ModelSpec{}, err
	}
	tokens, err := positiveInt(table.Get(lug.String("max_tokens")), "max_tokens")
	if err != nil {
		return ModelSpec{}, err
	}
	if tokens > window {
		return ModelSpec{}, errors.New("max_tokens cannot exceed context_window")
	}
	image := false
	if value := table.Get(lug.String("image_enabled")); !value.IsNil() {
		var ok bool
		image, ok = lug.AsBool(value)
		if !ok {
			return ModelSpec{}, errors.New("image_enabled must be a boolean")
		}
	}
	return ModelSpec{ID: id, ContextWindow: window, MaxTokens: tokens, ImageEnabled: image}, nil
}

// denseArray reads a dense 1..n Lua array. Len only counts the dense part, so
// holes or stray hash keys must be rejected before reading by index.
func denseArray(value lug.Value) ([]lug.Value, error) {
	t := value.Table()
	if t == nil {
		return nil, errors.New("expected an array with consecutive integer keys starting at 1")
	}
	seen := make(map[int64]bool)
	for key, _, ok := t.Next(lug.Nil); ok; key, _, ok = t.Next(key) {
		index, integral := lug.AsInt(key)
		if !integral || index < 1 || seen[index] {
			return nil, errors.New("expected an array with consecutive integer keys starting at 1")
		}
		seen[index] = true
	}
	items := make([]lug.Value, len(seen))
	for i := range items {
		items[i] = t.Get(lug.Int(int64(i + 1)))
	}
	return items, nil
}

func positiveInt(value lug.Value, field string) (int, error) {
	number := value.Num()
	// MaxInt rounds up as a float64; the exclusive bound is exactly representable.
	const intLimit = math.MaxInt + 1
	if value.Type() != "number" || number < 1 || number >= intLimit || math.Trunc(number) != number {
		return 0, fmt.Errorf("%s must be a positive integer", field)
	}
	return int(number), nil
}

func checkEndpoint(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" ||
		parsed.User != nil || strings.Contains(raw, "#") {
		return errors.New("base_url must be an absolute HTTP(S) URL without user info or fragment")
	}
	return nil
}
