// Package shots loads reusable prompt drafts from Markdown files.
package shots

import (
	"bytes"
	"fmt"
	"os"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	goldtext "github.com/yuin/goldmark/text"
)

var mdParser = goldmark.New().Parser()

// Shot is one named prompt that can be inserted into the composer.
type Shot struct {
	Name   string
	Prompt string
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

type section struct {
	heading *ast.Heading
	stop    int
}

func loadFile(path string) ([]Shot, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read shots %s: %w", path, err)
	}

	doc := mdParser.Parse(goldtext.NewReader(data))
	var sections []section
	for node := doc.FirstChild(); node != nil; node = node.NextSibling() {
		heading, ok := node.(*ast.Heading)
		if !ok || heading.Level != 2 {
			continue
		}
		if len(sections) > 0 {
			sections[len(sections)-1].stop = heading.Pos()
		}
		sections = append(sections, section{heading: heading, stop: len(data)})
	}

	shots := make([]Shot, 0, len(sections))
	seen := make(map[string]bool, len(sections))
	for _, section := range sections {
		name := strings.TrimSpace(headingName(section.heading, data))
		line := 1 + bytes.Count(data[:section.heading.Pos()], []byte("\n"))
		if name == "" {
			return nil, fmt.Errorf("parse shots %s:%d: shot heading has no name", path, line)
		}
		prompt := trimPrompt(string(data[promptStart(data, section.heading):section.stop]))
		if prompt == "" {
			return nil, fmt.Errorf("parse shots %s:%d: shot %q has no prompt", path, line, name)
		}
		if seen[name] {
			return nil, fmt.Errorf("parse shots %s:%d: duplicate shot name %q", path, line, name)
		}
		seen[name] = true
		shots = append(shots, Shot{Name: name, Prompt: prompt})
	}
	return shots, nil
}

func headingName(heading ast.Node, source []byte) string {
	var name strings.Builder
	for node := heading.FirstChild(); node != nil; node = node.NextSibling() {
		switch node := node.(type) {
		case *ast.Text:
			name.Write(node.Segment.Value(source))
			if node.SoftLineBreak() {
				name.WriteByte(' ')
			}
		default:
			if node.HasChildren() {
				name.WriteString(headingName(node, source))
			}
		}
	}
	return name.String()
}

// trimPrompt removes framing blank lines without eating indentation or the
// trailing spaces Markdown uses for hard line breaks.
func trimPrompt(prompt string) string {
	for {
		trimmed := strings.TrimLeft(prompt, " \t")
		if !strings.HasPrefix(trimmed, "\r\n") && !strings.HasPrefix(trimmed, "\n") {
			break
		}
		prompt = strings.TrimPrefix(strings.TrimPrefix(trimmed, "\r\n"), "\n")
	}
	return strings.TrimRight(prompt, " \t\r\n")
}

// promptStart skips the heading but otherwise slices the original Markdown so
// parsing never rewrites code fences, links, indentation, or line endings.
func promptStart(source []byte, heading *ast.Heading) int {
	start := heading.Pos()
	if heading.Lines().Len() > 0 {
		start = heading.Lines().At(heading.Lines().Len() - 1).Stop
	}
	start = afterLine(source, start)
	if heading.Lines().Len() > 0 && source[heading.Pos()] != '#' {
		start = afterLine(source, start)
	}
	return start
}

func afterLine(source []byte, start int) int {
	if newline := bytes.IndexByte(source[start:], '\n'); newline >= 0 {
		return start + newline + 1
	}
	return len(source)
}
