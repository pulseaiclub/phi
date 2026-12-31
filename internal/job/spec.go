package job

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pulseaiclub/phi/internal/debuglog"
	"github.com/pulseaiclub/phi/internal/skills"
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
	Tools       []string // tool names selected by the frontmatter, in order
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
	// ErrSpecNotFound reports a role name that no spec defines. Fresh jobs
	// fail on it instead of silently running another role; only the legacy
	// unset-role path (agent.SpecForRole) falls back to explore.
	ErrSpecNotFound = errors.New("no agent spec defines role")
)

// ParseSpec parses one agent spec from markdown content. name labels the
// source in errors (file name or "builtin").
func ParseSpec(name, content string) (*Spec, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimPrefix(content, "\ufeff") // editors love BOMs
	fm, body, err := splitFrontmatter(content)
	if err != nil {
		return nil, err
	}

	spec := &Spec{Path: name}
	var tools []string
	lines := strings.Split(fm, "\n")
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
		text := unquoteSpec(val)
		if skills.IsYAMLBlockScalar(val) {
			// Quotes in a block scalar belong to the text.
			val, i = skills.ReadBlockScalar(lines, i+1)
			text = val
		}
		switch key {
		case "name":
			spec.Name = text
		case "description":
			spec.Description = text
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
	// Role names feed ParseRole at spawn, which lowercases; a spec name
	// that is not a slug (after the same fold) could never be spawned, so it
	// is rejected here instead of becoming a dead catalog entry.
	spec.Name = strings.ToLower(spec.Name)
	if !ValidRoleName(spec.Name) {
		return nil, fmt.Errorf("%w: name %q must be a [a-z][a-z0-9_-]* slug (max 64 chars)", ErrSpecInvalid, spec.Name)
	}
	spec.Body = strings.TrimSpace(body)
	if spec.Body == "" {
		return nil, ErrSpecMissingBody
	}
	return spec, nil
}

const frontmatterDelim = "---"

// splitFrontmatter splits content into frontmatter and body on delimiter
// lines. Splitting on the bare "---" substring would corrupt values that
// contain it, so only a line that is exactly "---" counts.
func splitFrontmatter(content string) (fm, body string, err error) {
	lines := strings.Split(content, "\n")
	if strings.TrimSpace(lines[0]) != frontmatterDelim {
		return "", "", ErrSpecFrontmatter
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != frontmatterDelim {
			continue
		}
		return strings.Join(lines[1:i], "\n"), strings.Join(lines[i+1:], "\n"), nil
	}
	return "", "", ErrSpecFrontmatterOp
}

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
// quotes, so "read, bash" and "[read, bash]" parse the same.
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
		// embed.FS names are always slash-separated regardless of host OS, so
		// this uses the path package; filepath would produce "agents\explore.md"
		// on Windows and fail the lookup at init.
		if entry.IsDir() || path.Ext(entry.Name()) != ".md" {
			continue
		}
		content, err := builtinSpecFS.ReadFile(path.Join(builtinSpecDir, entry.Name()))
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
		index[s.Name] = i // names are slugs since ParseSpec
	}
	claimed := make(map[string]struct{}) // names already decided by an earlier dir
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, spec := range loadSpecDir(dir) {
			key := spec.Name
			if i, dup := index[key]; dup {
				// First spec to claim a name wins: a built-in is replaced in
				// its canonical position, and no later directory overwrites an
				// earlier directory's choice.
				if i < builtinCount {
					if _, taken := claimed[key]; taken {
						continue
					}
					specs[i] = spec
					claimed[key] = struct{}{}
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
			debuglog.Handle(fmt.Errorf("agents: spec %s: %w", path, err))
			continue
		}
		spec, err := ParseSpec(path, string(content))
		if err != nil {
			// One malformed file must not hide the rest, but it should not
			// vanish either: a dropped custom role is hard to notice otherwise.
			debuglog.Handle(fmt.Errorf("agents: spec %s: %w", path, err))
			continue
		}
		specs = append(specs, spec)
	}
	return specs
}

// LookupSpec returns the spec defining a role name: exact match first, then
// a case-insensitive fold. Custom specs from dirs can replace built-ins by
// name. It errors when nothing matches so callers can reject the job instead
// of silently running it as another role.
func LookupSpec(role string, dirs []string) (*Spec, error) {
	spec, ok := findSpec(LoadSpecs(dirs), role)
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrSpecNotFound, role)
	}
	return spec, nil
}

// findSpec matches a trimmed role name against specs: exact first, then a
// case-insensitive fold.
func findSpec(specs []*Spec, role string) (*Spec, bool) {
	role = strings.TrimSpace(role)
	for _, s := range specs {
		if s.Name == role {
			return s, true
		}
	}
	for _, s := range specs {
		if strings.EqualFold(s.Name, role) {
			return s, true
		}
	}
	return nil, false
}
