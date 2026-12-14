package specialist_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/specialist"
)

func writeFile(dir, name, content string) error {
	return os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600)
}

func TestParseFullFrontmatter(t *testing.T) {
	data := []byte(
		"---\nname: api-review\ndescription: Reviews API changes.\nextends: review\nmodel: big-model\ntools:\n  - read-only\n  - bash\n---\n\nCheck compatibility.\n",
	)
	m, err := specialist.Parse("api-review.md", data)
	require.NoError(t, err)
	assert.Equal(t, specialist.Manifest{
		Name:        "api-review",
		Description: "Reviews API changes.",
		Extends:     "review",
		Model:       "big-model",
		Tools:       []string{"read-only", "bash"},
		Prompt:      "Check compatibility.",
	}, m)
}

func TestParseStemFallbackName(t *testing.T) {
	m, err := specialist.Parse("lone.md", []byte("---\ndescription: d\n---\nbody"))
	require.NoError(t, err)
	assert.Equal(t, "lone", m.Name)
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{"missing description", "---\nname: x\n---\nbody", "description is required"},
		{"missing body", "---\nname: x\ndescription: d\n---\n", "instructions body is required"},
		{"bad name", "---\nname: Big Cat\ndescription: d\n---\nbody", `name "Big Cat" is invalid`},
		{"unclosed frontmatter", "---\nname: x\ndescription: d\nbody only", "frontmatter is never closed"},
		{"reserved tool", "---\nname: x\ndescription: d\ntools:\n  - agent_spawn\n---\nbody", "reserved"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := specialist.Parse("x.md", []byte(tt.content))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

func TestParseWithoutFrontmatterRequiresDescription(t *testing.T) {
	// A bare body has no description, so it is rejected rather than guessed.
	_, err := specialist.Parse("x.md", []byte("just instructions"))
	require.Error(t, err)
}

func TestBuiltinsParseAndCarryTools(t *testing.T) {
	ms, err := specialist.Builtins()
	require.NoError(t, err)
	names := make([]string, 0, len(ms))
	for _, m := range ms {
		names = append(names, m.Name)
	}
	assert.Equal(t, []string{"explore", "review", "worker"}, names)
	for _, m := range ms {
		assert.NotEmpty(t, m.Description, m.Name)
		assert.NotEmpty(t, m.Prompt, m.Name)
		assert.NotEmpty(t, m.Tools, m.Name)
	}
}

func TestRegistryResolveAppliesExtendsChain(t *testing.T) {
	reg := loadTestRegistry(t, map[string]string{
		"base.md":   "---\nname: base\ndescription: base desc\nmodel: base-model\ntools:\n  - read-only\n---\nbase prompt",
		"child.md":  "---\nname: child\ndescription: child desc\nextends: base\n---\nchild prompt",
		"edit.md":   "---\nname: edit\ndescription: edit desc\ntools:\n  - edit\n---\nedit prompt",
		"hybrid.md": "---\nname: hybrid\ndescription: hybrid desc\nextends: edit\nmodel: hybrid-model\n---\n",
	})
	m, err := reg.Resolve("child")
	require.NoError(t, err)
	assert.Equal(t, "child", m.Name)
	assert.Equal(t, "child desc", m.Description, "child overrides base")
	assert.Equal(t, "base-model", m.Model, "empty child field inherits base")
	assert.Equal(t, []string{"read-only"}, m.Tools)
	assert.Equal(t, "child prompt", m.Prompt)
	assert.Empty(t, m.Extends)

	// Every field of a resolved manifest can be overridden individually.
	m, err = reg.Resolve("hybrid")
	require.NoError(t, err)
	assert.Equal(t, "edit prompt", m.Prompt, "empty body inherits the base prompt")
	assert.Equal(t, "hybrid-model", m.Model)
	assert.Equal(t, []string{"edit"}, m.Tools)
}

func TestRegistryResolveErrors(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		target  string
		wantErr string
	}{
		{
			name:    "unknown specialist lists available",
			files:   map[string]string{"a.md": "---\nname: alpha\ndescription: d\n---\nbody"},
			target:  "ghost",
			wantErr: `unknown specialist "ghost" (available: alpha: d;`,
		},
		{
			name: "missing extends target",
			files: map[string]string{
				"a.md":     "---\nname: alpha\ndescription: d\nextends: ghost\n---\nbody",
				"other.md": "---\nname: other\ndescription: o\n---\nbody",
			},
			target:  "alpha",
			wantErr: `unknown specialist "ghost"`,
		},
		{
			name: "extends cycle",
			files: map[string]string{
				"a.md": "---\nname: alpha\ndescription: d\nextends: beta\n---\nbody",
				"b.md": "---\nname: beta\ndescription: d\nextends: alpha\n---\nbody",
			},
			target:  "alpha",
			wantErr: "extends chain deeper than",
		},
		{
			name:    "self extends",
			files:   map[string]string{"a.md": "---\nname: alpha\ndescription: d\nextends: alpha\n---\nbody"},
			target:  "alpha",
			wantErr: "extends itself",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := loadTestRegistry(t, tt.files)
			_, err := reg.Resolve(tt.target)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestRegistryLaterScopeOverrides(t *testing.T) {
	user := t.TempDir()
	proj := t.TempDir()
	require.NoError(t, writeFile(user, "explore.md", "---\nname: explore\ndescription: user explore\n---\nuser prompt"))
	require.NoError(
		t,
		writeFile(proj, "explore.md", "---\nname: explore\ndescription: project explore\n---\nproject prompt"),
	)
	require.NoError(t, writeFile(proj, "team.md", "---\nname: team\ndescription: team-only\n---\nteam prompt"))

	reg, err := specialist.Load(user, proj)
	require.NoError(t, err)
	m, err := reg.Resolve("explore")
	require.NoError(t, err)
	assert.Equal(t, "project explore", m.Description, "project beats user beats builtin")
	assert.Equal(t, "project prompt", m.Prompt)

	_, err = reg.Resolve("team")
	require.NoError(t, err)
	assert.Contains(t, reg.Names(), "team")
	assert.Equal(
		t,
		"explore: project explore; review: Inspects diffs and runs checks without edits; reports findings, does not implement fixes.; team: team-only; worker: Reads and writes files plus bash; implements a scoped, self-contained change and verifies it.",
		reg.Describe(),
	)
}

func TestLoadFailsOnBrokenManifest(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, writeFile(dir, "broken.md", "---\nname: Broken Name\ndescription: d\n---\nbody"))
	_, err := specialist.Load(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "broken.md")
}

func TestLoadMissingDirIsNotAnError(t *testing.T) {
	reg, err := specialist.Load(t.TempDir() + "/absent")
	require.NoError(t, err)
	m, err := reg.Resolve("explore")
	require.NoError(t, err)
	assert.Equal(t, "explore", m.Name)
}

func loadTestRegistry(t *testing.T, files map[string]string) *specialist.Registry {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		require.NoError(t, writeFile(dir, name, content))
	}
	reg, err := specialist.Load(dir)
	require.NoError(t, err)
	return reg
}
