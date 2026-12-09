// Package shots loads reusable prompt drafts from YAML files.
package shots

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Shot is one named prompt that can be inserted into the composer.
type Shot struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Prompt      string `yaml:"prompt"`
}

type document struct {
	Shots []Shot `yaml:"shots"`
}

// Load merges global and project shots. Project shots come first and replace
// global shots with the same name.
func Load(globalPath, projectPath string) ([]Shot, error) {
	global, err := loadFile(globalPath)
	if err != nil {
		return nil, err
	}
	project, err := loadFile(projectPath)
	if err != nil {
		return nil, err
	}

	overridden := make(map[string]bool, len(project))
	for _, shot := range project {
		overridden[shot.Name] = true
	}
	merged := make([]Shot, 0, len(global)+len(project))
	merged = append(merged, project...)
	for _, shot := range global {
		if !overridden[shot.Name] {
			merged = append(merged, shot)
		}
	}
	return merged, nil
}

func loadFile(path string) ([]Shot, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read shots %s: %w", path, err)
	}
	var doc document
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse shots %s: %w", path, err)
	}

	seen := make(map[string]bool, len(doc.Shots))
	for i := range doc.Shots {
		shot := &doc.Shots[i]
		shot.Name = strings.TrimSpace(shot.Name)
		shot.Description = strings.TrimSpace(shot.Description)
		if shot.Name == "" {
			return nil, fmt.Errorf("parse shots %s: shot %d has no name", path, i+1)
		}
		if strings.TrimSpace(shot.Prompt) == "" {
			return nil, fmt.Errorf("parse shots %s: shot %q has no prompt", path, shot.Name)
		}
		if seen[shot.Name] {
			return nil, fmt.Errorf("parse shots %s: duplicate shot name %q", path, shot.Name)
		}
		seen[shot.Name] = true
	}
	return doc.Shots, nil
}
