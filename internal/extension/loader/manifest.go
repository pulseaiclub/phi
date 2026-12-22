package loader

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Manifest describes one Lua model extension (phi.yaml).
type Manifest struct {
	Name        string `yaml:"name"                  json:"name"`
	Version     string `yaml:"version,omitempty"     json:"version,omitempty"`
	Entry       string `yaml:"entry"                 json:"entry"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Enabled     *bool  `yaml:"enabled,omitempty"     json:"enabled,omitempty"`
}

// IsEnabled defaults to true.
func (m Manifest) IsEnabled() bool { return m.Enabled == nil || *m.Enabled }

// ReadManifest loads phi.yaml or phi.yml from dir.
func ReadManifest(dir string) (Manifest, error) {
	for _, name := range []string{"phi.yaml", "phi.yml"} {
		path := filepath.Join(dir, name)
		b, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return Manifest{}, err
		}
		var m Manifest
		if err := yaml.Unmarshal(b, &m); err != nil {
			return Manifest{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if m.Name == "" {
			m.Name = filepath.Base(dir)
		}
		if m.Entry == "" {
			return Manifest{}, fmt.Errorf(
				"%s: entry is required; native PXB extensions were removed (use entry: index.lua)",
				path,
			)
		}
		if filepath.Ext(m.Entry) != ".lua" {
			return Manifest{}, fmt.Errorf("%s: entry %q must be a Lua file (.lua)", path, m.Entry)
		}
		return m, nil
	}
	return Manifest{}, os.ErrNotExist
}
