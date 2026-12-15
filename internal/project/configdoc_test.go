package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
)

func parseConfigFile(path string) (*Config, error) {
	return parseConfigFileWithEnv(path, false)
}

func TestSetDefaultModel(t *testing.T) {
	global := GlobalLayout{root: t.TempDir()}
	path := global.ConfigFile()
	require.NoError(t, os.WriteFile(path, []byte(configDocFixture), 0o600))
	t.Setenv("PHI_API_KEY", "environment-key-must-not-be-saved")
	t.Setenv("PHI_BASE_URL", "https://env.example/v1")
	t.Setenv("PHI_MODEL", "environment-model")

	expected, err := ReadConfigDoc(path)
	require.NoError(t, err)
	expected.Models[0].Default = false
	expected.Models[1].Default = true
	require.NoError(t, SetDefaultModel(global, "model-b"))
	saved, err := ReadConfigDoc(path)
	require.NoError(t, err)
	assert.Equal(t, expected, saved, "only the default flags should change")
	backup, err := os.ReadFile(path + ".bak")
	require.NoError(t, err)
	assert.Equal(t, configDocFixture, string(backup))
	loaded, err := parseConfigFile(path)
	require.NoError(t, err)
	assert.Equal(t, "model-b", loaded.Model().Name)
	envConfig, err := parseConfigFileWithEnv(path, true)
	require.NoError(t, err)
	assert.Equal(t, "model-b", envConfig.Model().Name, "configured model takes precedence over PHI_MODEL")
}

// Saving a theme must touch nothing but the theme key: aliases are canonicalized,
// models keep their place, and the previous file lands in the backup.
func TestSetTheme(t *testing.T) {
	global := GlobalLayout{root: t.TempDir()}
	path := global.ConfigFile()
	require.NoError(t, os.WriteFile(path, []byte(configDocFixture), 0o600))
	t.Setenv("PHI_API_KEY", "environment-key-must-not-be-saved")

	require.NoError(t, SetTheme(global, "sakura"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(data), "theme: Pink\n")
	assert.NotContains(t, string(data), "sakura")
	assert.NotContains(t, string(data), "environment-key")
	backup, err := os.ReadFile(path + ".bak")
	require.NoError(t, err)
	assert.Equal(t, configDocFixture, string(backup))

	doc, err := ReadConfigDoc(path)
	require.NoError(t, err)
	expected, err := ReadConfigDoc(path + ".bak")
	require.NoError(t, err)
	expected.Theme = "Pink"
	assert.Equal(t, expected, doc, "only the theme key should change")
	loaded, err := parseConfigFile(path)
	require.NoError(t, err)
	assert.Equal(t, "Pink", loaded.ThemeName)
	assert.Equal(t, components.PinkTheme(), loaded.Theme())
}

// An unknown name is refused before anything is written; an empty one is the
// product default, written out explicitly.
func TestSetThemeFailurePreservesConfig(t *testing.T) {
	global := GlobalLayout{root: t.TempDir()}
	path := global.ConfigFile()
	require.NoError(t, os.WriteFile(path, []byte(configDocFixture), 0o600))

	require.ErrorContains(t, SetTheme(global, "neon"), `unknown theme "neon"`)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, configDocFixture, string(data), "a rejected name must leave the file alone")
	assert.NoFileExists(t, path+".bak")

	require.NoError(t, SetTheme(global, ""))
	doc, err := ReadConfigDoc(path)
	require.NoError(t, err)
	assert.Equal(t, components.DefaultThemeName(), doc.Theme)
}

func TestSetDefaultModelFailurePreservesConfig(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string
		model  string
		err    string
	}{
		{"unknown model", configDocFixture, "extension-only", "add it with phi config"},
		{"missing file", "", "environment-only", "add it with phi config"},
		{"invalid yaml", "models: [", "model-b", "parse"},
		{"missing api key", "models:\n  - name: model-b\n", "model-b", "missing api_key"},
		{"backup failure", configDocFixture, "model-b", "backup config"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			global := GlobalLayout{root: t.TempDir()}
			path := global.ConfigFile()
			if tc.config != "" {
				require.NoError(t, os.WriteFile(path, []byte(tc.config), 0o600))
			}
			if tc.name == "backup failure" {
				require.NoError(t, os.Mkdir(path+".bak", 0o700))
			}
			require.ErrorContains(t, SetDefaultModel(global, tc.model), tc.err)
			if tc.config == "" {
				assert.NoFileExists(t, path)
				return
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, tc.config, string(data))
		})
	}
}

const configDocFixture = `models:
  - name: model-a
    api_key: key-a
    base_url: https://a.example/v1
    context_window: 1000
    max_tokens: 900
    image_enabled: true
    default: true
  - name: model-b
    api_key: key-b
    base_url: https://b.example/v1
agents:
  enabled: false
  max_concurrent: 6
`

func TestConfigDocRoundTripThroughLoader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(configDocFixture), 0o600))

	doc, err := ReadConfigDoc(path)
	require.NoError(t, err)
	require.Len(t, doc.Models, 2)
	assert.Equal(t, "model-a", doc.Models[0].Name)
	assert.True(t, doc.Models[0].Default)
	require.NotNil(t, doc.Models[0].ImageEnabled)
	assert.True(t, *doc.Models[0].ImageEnabled)
	require.NotNil(t, doc.Agents)
	require.NotNil(t, doc.Agents.Enabled)
	assert.False(t, *doc.Agents.Enabled)

	// An edit then a save must load back with the same values the runtime uses.
	doc.Models[0].APIKey = "new-key"
	doc.Models = doc.Models[:1]
	require.NoError(t, doc.Save(path))

	loaded, err := parseConfigFile(path)
	require.NoError(t, err)
	require.Len(t, loaded.Models, 1)
	assert.Equal(t, "model-a", loaded.Model().Name)
	assert.Equal(t, "new-key", loaded.Model().APIKey)
	assert.Equal(t, 1000, loaded.Model().ContextWindow)
	assert.Equal(t, 900, loaded.Model().MaxTokens, "max_tokens survives an editor save")
	assert.True(t, loaded.Model().ImageEnabled)
	assert.False(t, loaded.Agents.Enabled)
	assert.Equal(t, 6, loaded.Agents.MaxConcurrent)

	// The previous file is kept as a backup.
	backup, err := os.ReadFile(path + ".bak")
	require.NoError(t, err)
	assert.Contains(t, string(backup), "model-b")
}

// max_concurrent below 1 is a config error, not a silent fallback to the
// loader default: a typo must stop the session, not half-apply.
func TestInvalidAgentsMaxConcurrentFailsConfigLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("agents:\n  max_concurrent: 0\n"), 0o600))
	_, err := parseConfigFile(path)
	require.ErrorContains(t, err, "agents.max_concurrent")
}

func TestInvalidRequestParametersFailConfigLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`models:
  - name: gpt-6-astra
    api_key: fake-key
    request_parameters: {input: null}
`), 0o600))
	_, err := parseConfigFile(path)
	require.ErrorContains(t, err, "input is managed by phi")
	doc, err := ReadConfigDoc(path)
	require.NoError(t, err)
	require.ErrorContains(t, doc.Validate(), "input is managed by phi")
}

func TestConfigDocKeepsAbsentKeysAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("models:\n  - name: m\n    api_key: k\n"), 0o600))

	doc, err := ReadConfigDoc(path)
	require.NoError(t, err)
	require.NoError(t, doc.Save(path))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	// Keys the editor never touched must not appear.
	for _, key := range []string{"skill_path", "theme", "agents", "image_enabled", "context_window"} {
		assert.NotContains(t, string(data), key)
	}
	assert.Contains(t, string(data), "name: m")
}

func TestConfigDocMissingFileIsEmpty(t *testing.T) {
	doc, err := ReadConfigDoc(filepath.Join(t.TempDir(), "nope.yaml"))
	require.NoError(t, err)
	assert.Empty(t, doc.Models)
}

func TestConfigDocMalformedFileFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte("models: [\n"), 0o600))
	_, err := ReadConfigDoc(path)
	require.Error(t, err)
}

func TestConfigDocValidate(t *testing.T) {
	cases := []struct {
		name    string
		doc     ConfigDoc
		wantErr string
	}{
		{"no models", ConfigDoc{}, "at least one model"},
		{"unnamed model", ConfigDoc{Models: []ModelDoc{{}}}, "has no name"},
		{"unknown theme", ConfigDoc{Models: []ModelDoc{{Name: "m", APIKey: "k"}}, Theme: "neon"}, "unknown theme"},
		{"theme alias", ConfigDoc{Models: []ModelDoc{{Name: "m", APIKey: "k"}}, Theme: "sakura"}, ""},
		{"duplicate names", ConfigDoc{Models: []ModelDoc{{Name: "m", APIKey: "k"}, {Name: "m"}}}, "duplicate"},
		{
			"two defaults",
			ConfigDoc{Models: []ModelDoc{
				{Name: "a", APIKey: "k", Default: true},
				{Name: "b", APIKey: "k", Default: true},
			}},
			"only one model",
		},
		{
			"default without key",
			ConfigDoc{Models: []ModelDoc{{Name: "a", Default: true}}},
			"missing api_key",
		},
		{"no explicit default is fine", ConfigDoc{Models: []ModelDoc{{Name: "a", APIKey: "k"}}}, ""},
		{
			"first model is the implicit default",
			ConfigDoc{Models: []ModelDoc{{Name: "a"}, {Name: "b", APIKey: "k"}}},
			"used by default",
		},
		{
			"keyless non-default model is fine",
			ConfigDoc{Models: []ModelDoc{{Name: "a", APIKey: "k"}, {Name: "b"}}},
			"",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.doc.Validate()
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}
