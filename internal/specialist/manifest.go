package specialist

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// ReservedTools are the agent_* tool names no manifest may enable. Children
// run in-process and must not spawn further sub-agents; filtering at parse
// time keeps that invariant out of every caller.
var ReservedTools = map[string]bool{
	"agent_spawn":  true,
	"agent_wait":   true,
	"agent_cancel": true,
}

// maxExtendsDepth bounds the extends chain so a hand-written manifest cannot
// recurse the resolver into stack exhaustion.
const maxExtendsDepth = 8

// namePattern constrains specialist ids to lowercase letters, digits, and
// dashes so names stay safe as labels and file stems.
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Manifest is one specialist sub-agent definition: YAML frontmatter plus an
// instructions body parsed from a markdown file.
//
// Every field except Name is inheritable through Extends: an empty value
// falls back to the base manifest; a set value replaces it.
type Manifest struct {
	// Name is the specialist id used by agent_spawn.
	Name string
	// Description is the one-line summary shown in listings and tool schemas.
	Description string
	// Extends names a base manifest to inherit from. Empty means no base.
	Extends string
	// Model is an optional configured model name. Empty inherits the parent
	// session model.
	Model string
	// Tools lists tool categories ("read-only", "edit") or tool ids ("bash",
	// "read", ...). The consumer maps them to concrete tools; an empty list
	// means read-only.
	Tools []string
	// Prompt is the markdown body: the instructions given to the child engine.
	Prompt string
}

// Parse decodes one specialist markdown file. filename is used in error
// messages only.
func Parse(filename string, data []byte) (Manifest, error) {
	stem, front, body, err := splitFrontmatter(filename, data)
	if err != nil {
		return Manifest{}, err
	}
	var doc struct {
		Name        string   `yaml:"name"`
		Description string   `yaml:"description"`
		Extends     string   `yaml:"extends"`
		Model       string   `yaml:"model"`
		Tools       []string `yaml:"tools"`
	}
	if len(front) > 0 {
		if err := yaml.Unmarshal(front, &doc); err != nil {
			return Manifest{}, fmt.Errorf("%s: frontmatter: %w", filename, err)
		}
	}
	if doc.Name = strings.TrimSpace(doc.Name); doc.Name == "" {
		// The file stem is the fallback id, so a lone markdown file still
		// resolves predictably; explicit names win.
		doc.Name = stem
	}
	m := Manifest{
		Name:        doc.Name,
		Description: strings.TrimSpace(doc.Description),
		Extends:     strings.TrimSpace(doc.Extends),
		Model:       strings.TrimSpace(doc.Model),
		Prompt:      strings.TrimSpace(string(body)),
	}
	for _, t := range doc.Tools {
		if t = strings.TrimSpace(t); t != "" {
			m.Tools = append(m.Tools, t)
		}
	}
	if err := m.validate(filename); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// splitFrontmatter splits "---\n<yaml>\n---\n<body>" into its parts. The
// frontmatter is optional; the body never is.
func splitFrontmatter(filename string, data []byte) (stem string, front, body []byte, err error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	lines := strings.SplitN(text, "\n", 3)
	stem = strings.TrimSuffix(filename, ".md")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		rest := strings.Join(lines[1:], "\n")
		frontText, bodyText, found := strings.Cut(rest, "\n---")
		if !found {
			return stem, nil, nil, fmt.Errorf("%s: frontmatter is never closed (want a second --- line)", filename)
		}
		front = []byte(frontText)
		body = []byte(strings.TrimPrefix(bodyText, "\n"))
		return stem, front, body, nil
	}
	return stem, nil, data, nil
}

func (m Manifest) validate(filename string) error {
	if !namePattern.MatchString(m.Name) {
		return fmt.Errorf("%s: name %q is invalid (want lowercase letters, digits, dashes)", filename, m.Name)
	}
	if m.Description == "" {
		return fmt.Errorf("%s: description is required", filename)
	}
	// An empty body is only acceptable when a base manifest supplies the
	// instructions; without extends there is nothing to inherit from.
	if m.Prompt == "" && m.Extends == "" {
		return fmt.Errorf("%s: instructions body is required (text below the frontmatter, or set extends)", filename)
	}
	for _, t := range m.Tools {
		if ReservedTools[t] {
			return fmt.Errorf("%s: tools entry %q is reserved; sub-agents cannot spawn sub-agents", filename, t)
		}
	}
	return nil
}
