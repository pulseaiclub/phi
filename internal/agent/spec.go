package agent

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed agents/*.md
var builtinSpecFS embed.FS

const builtinSpecDir = "agents"

// Spec is one sub-agent role definition, parsed from a markdown file: YAML
// frontmatter (name, description, tools) plus a body that acts as the role
// prompt. Built-in roles live in agents/*.md; users can define or override
// roles by dropping *.md files into the agent spec directories.
type Spec struct {
	Name        string
	Description string   // one-liner for the role catalog and the spawn tool docs
	Tools       []string // selection tokens: "read-only", "default", or tool names
	Body        string   // role prompt; every task for this role ends with it
	Path        string   // source file name; "" for built-ins
}

// Spec parse errors. Loaders skip invalid files so one bad spec cannot hide
// the rest; the errors surface in debug logs and tests.
var (
	ErrSpecFrontmatter   = errors.New("agent spec must start with --- frontmatter")
	ErrSpecFrontmatterOp = errors.New("agent spec frontmatter not closed with ---")
	ErrSpecInvalid       = errors.New("agent spec frontmatter is invalid")
	ErrSpecMissingName   = errors.New(`agent spec needs a "name:" field`)
	ErrSpecMissingBody   = errors.New("agent spec body is empty")
)

// ParseSpec parses one agent spec from markdown content. name labels the
// source in errors (file name or "builtin").
func ParseSpec(name, content string) (*Spec, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(content, frontmatterDelim+"\n") && content != frontmatterDelim {
		return nil, ErrSpecFrontmatter
	}
	parts := strings.SplitN(content, frontmatterDelim, 3)
	if len(parts) < 3 {
		return nil, ErrSpecFrontmatterOp
	}

	spec := &Spec{Path: name}
	var tools []string
	lines := strings.Split(parts[1], "\n")
	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("%w: %q", ErrSpecInvalid, trimmed)
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		switch key {
		case "name":
			spec.Name = unquoteSpec(val)
		case "description":
			spec.Description = unquoteSpec(val)
		case "tools":
			if val == "" {
				// Block list: consume the "- item" lines that follow. Any other
				// line ends the list and is re-read as a key by the outer loop.
				i = readBlockTokens(lines, i+1, &tools)
				continue
			}
			// A scalar or an inline [a, b] both end up as tokens.
			tok, rest, isList := strings.Cut(val, "[")
			if isList {
				tools = appendSpecTokens(tools, tok)
				tail, _, found := strings.Cut(rest, "]")
				if !found {
					return nil, fmt.Errorf("%w: unclosed tools list", ErrSpecInvalid)
				}
				tools = appendSpecTokens(tools, tail)
				continue
			}
			tools = appendSpecTokens(tools, val)
		default:
			// Indented continuation lines belong to a block list; orphans are a
			// typo, not a key.
			if lines[i] != "" && (lines[i][0] == ' ' || lines[i][0] == '\t') {
				return nil, fmt.Errorf("%w: %q", ErrSpecInvalid, trimmed)
			}
		}
	}
	spec.Tools = tools

	if spec.Name == "" {
		return nil, ErrSpecMissingName
	}
	spec.Body = strings.TrimSpace(parts[2])
	if spec.Body == "" {
		return nil, ErrSpecMissingBody
	}
	return spec, nil
}

const frontmatterDelim = "---"

// readBlockTokens collects "- item" entries after a bare "tools:" key and
// returns the index of the last consumed line. Blank lines are skipped; the
// first non-item line ends the block (the caller re-reads it as a key).
func readBlockTokens(lines []string, start int, tokens *[]string) int {
	i := start
	for ; i < len(lines); i++ {
		item := strings.TrimSpace(lines[i])
		if item == "" {
			continue
		}
		if !strings.HasPrefix(item, "- ") {
			return i - 1
		}
		if tok := unquoteSpec(strings.TrimSpace(strings.TrimPrefix(item, "- "))); tok != "" {
			*tokens = append(*tokens, tok)
		}
	}
	return i - 1
}

// appendSpecTokens splits a comma-separated token run and drops empties and
// quotes, so "read-only, bash" and "[read-only, bash]" parse the same.
func appendSpecTokens(tokens []string, run string) []string {
	for tok := range strings.SplitSeq(run, ",") {
		if tok = unquoteSpec(strings.TrimSpace(tok)); tok != "" {
			tokens = append(tokens, tok)
		}
	}
	return tokens
}

func unquoteSpec(val string) string {
	if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
		return val[1 : len(val)-1]
	}
	return val
}

// builtinSpecs holds the compiled-in role specs in canonical order
// (explore, review, worker). A builtin that fails to parse is a programming
// error and panics, like template.Must.
var builtinSpecs = mustBuiltinSpecs()

func mustBuiltinSpecs() []*Spec {
	entries, err := builtinSpecFS.ReadDir(builtinSpecDir)
	if err != nil {
		panic("agent: builtin specs: " + err.Error())
	}
	specs := make([]*Spec, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".md" {
			continue
		}
		content, err := builtinSpecFS.ReadFile(filepath.Join(builtinSpecDir, entry.Name()))
		if err != nil {
			panic("agent: builtin spec " + entry.Name() + ": " + err.Error())
		}
		spec, err := ParseSpec("", string(content))
		if err != nil {
			panic("agent: builtin spec " + entry.Name() + ": " + err.Error())
		}
		specs = append(specs, spec)
	}
	return specs
}

// LoadSpecs returns the built-in specs followed by custom specs from dirs.
// Later directories have lower priority: when two files define the same role
// name, the earlier one wins, and any custom spec overrides a built-in with
// the same name. Custom files are read top-level only (no recursion), sorted
// by file name for deterministic ordering. Invalid files are skipped.
// Directories that do not exist are silently empty.
func LoadSpecs(dirs []string) []*Spec {
	specs := slices.Clone(builtinSpecs)
	builtinCount := len(specs)
	index := make(map[string]int, builtinCount)
	for i, s := range specs {
		index[strings.ToLower(s.Name)] = i
	}
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, spec := range loadSpecDir(dir) {
			key := strings.ToLower(spec.Name)
			if i, dup := index[key]; dup {
				// A built-in is replaced in its canonical position; an earlier
				// custom spec (higher-priority directory) already won.
				if i < builtinCount {
					specs[i] = spec
				}
				continue
			}
			index[key] = len(specs)
			specs = append(specs, spec)
		}
	}
	return specs
}

// loadSpecDir reads top-level *.md files from one directory, sorted by name.
func loadSpecDir(dir string) []*Spec {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var specs []*Spec
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		spec, err := ParseSpec(path, string(content))
		if err != nil {
			continue
		}
		specs = append(specs, spec)
	}
	return specs
}

// ResolveSpec returns the spec for a role name, falling back to the explore
// spec when the name matches nothing (empty or unknown legacy roles). Custom
// specs from dirs can replace built-ins by name.
func ResolveSpec(role string, dirs []string) *Spec {
	specs := LoadSpecs(dirs)
	role = strings.TrimSpace(role)
	for _, s := range specs {
		if s.Name == role {
			return s
		}
	}
	for _, s := range specs {
		if strings.EqualFold(s.Name, role) {
			return s
		}
	}
	return specs[0] // explore is always first; a builtin parse failure panics at init
}
