package agent_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/agent"
)

func TestParseSpecFull(t *testing.T) {
	content := "---\nname: planner\ndescription: \"Plan first\"\ntools:\n  - read-only\n  - bash\n---\n\nBody line one.\n\nBody line two.\n"
	spec, err := agent.ParseSpec("custom.md", content)
	require.NoError(t, err)
	assert.Equal(t, "planner", spec.Name)
	assert.Equal(t, "Plan first", spec.Description)
	assert.Equal(t, []string{"read-only", "bash"}, spec.Tools)
	assert.Equal(t, "Body line one.\n\nBody line two.", spec.Body)
	assert.Equal(t, "custom.md", spec.Path)
}

func TestParseSpecInlineList(t *testing.T) {
	spec, err := agent.ParseSpec("x.md", "---\nname: x\ntools: [read-only, bash]\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"read-only", "bash"}, spec.Tools)
}

func TestParseSpecScalarTools(t *testing.T) {
	spec, err := agent.ParseSpec("x.md", "---\nname: x\ntools: default\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"default"}, spec.Tools)
}

func TestParseSpecNoTools(t *testing.T) {
	spec, err := agent.ParseSpec("x.md", "---\nname: x\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Empty(t, spec.Tools)
}

func TestParseSpecUnknownKeysIgnored(t *testing.T) {
	spec, err := agent.ParseSpec("x.md", "---\nname: x\nmodel: sonnet\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "x", spec.Name)
}

func TestParseSpecErrors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    error
	}{
		{"no frontmatter", "body only", agent.ErrSpecFrontmatter},
		{"unclosed frontmatter", "---\nname: x\n", agent.ErrSpecFrontmatterOp},
		{"missing name", "---\ndescription: d\n---\n\nbody\n", agent.ErrSpecMissingName},
		{"empty body", "---\nname: x\n---\n", agent.ErrSpecMissingBody},
		{"bad line", "---\nname\n---\n\nbody\n", agent.ErrSpecInvalid},
		{"name not a slug", "---\nname: has space\n---\n\nbody\n", agent.ErrSpecInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := agent.ParseSpec("x.md", tc.content)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestParseSpecFoldedName(t *testing.T) {
	// job.ParseRole lowercases at spawn, so the spec name folds too —
	// otherwise a "Planner" spec could be listed but never spawned.
	spec, err := agent.ParseSpec("x.md", "---\nname: Planner\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "planner", spec.Name)
}

func TestParseSpecFrontmatterValueWithDashes(t *testing.T) {
	// "---" inside a value must not split the frontmatter.
	spec, err := agent.ParseSpec("x.md", "---\ndescription: alpha --- beta\nname: x\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "alpha --- beta", spec.Description)
	assert.Equal(t, "body", spec.Body)
}

func TestParseSpecBodyWithDashes(t *testing.T) {
	spec, err := agent.ParseSpec("x.md", "---\nname: x\n---\n\nintro\n\n---\n\noutro\n")
	require.NoError(t, err)
	assert.Equal(t, "intro\n\n---\n\noutro", spec.Body)
}

func TestParseSpecKeyAfterBlockList(t *testing.T) {
	spec, err := agent.ParseSpec(
		"x.md",
		"---\nname: x\ntools:\n  - read-only\n\ndescription: after the block\n---\n\nbody\n",
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"read-only"}, spec.Tools)
	assert.Equal(t, "after the block", spec.Description)
}

func TestParseSpecCRLF(t *testing.T) {
	spec, err := agent.ParseSpec("x.md", "---\r\nname: x\r\n---\r\n\r\nbody\r\n")
	require.NoError(t, err)
	assert.Equal(t, "x", spec.Name)
	assert.Equal(t, "body", spec.Body)
}

func specNames(specs []*agent.Spec) []string {
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return names
}

func TestBuiltinSpecs(t *testing.T) {
	specs := agent.LoadSpecs(nil)
	assert.Equal(t, []string{"explore", "review", "worker"}, specNames(specs))
	for _, s := range specs {
		assert.NotEmpty(t, s.Description)
		assert.NotEmpty(t, s.Body)
		assert.NotEmpty(t, s.Tools)
	}
}

func TestLoadSpecsCustomAddsRole(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "planner.md"),
		[]byte("---\nname: planner\ndescription: plans\ntools: [read-only]\n---\n\nplan things\n"), 0o600))

	assert.Equal(t, []string{"explore", "review", "worker", "planner"}, specNames(agent.LoadSpecs([]string{dir})))

	resolved := agent.ResolveSpec("planner", []string{dir})
	require.NotNil(t, resolved)
	assert.Equal(t, "planner", resolved.Name)
}

func TestLoadSpecsCustomOverridesBuiltin(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "explore.md"),
		[]byte("---\nname: explore\ndescription: custom explore\ntools: [default]\n---\n\nrewritten body\n"), 0o600))

	spec := agent.ResolveSpec("explore", []string{dir})
	assert.Equal(t, "custom explore", spec.Description)
	assert.Equal(t, "rewritten body", spec.Body)
	assert.Equal(t, []string{"default"}, spec.Tools)
}

func TestLoadSpecsFirstDirWins(t *testing.T) {
	proj := t.TempDir()
	user := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(proj, "planner.md"),
		[]byte("---\nname: planner\n---\n\nproject version\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(user, "planner.md"),
		[]byte("---\nname: planner\n---\n\nuser version\n"), 0o600))

	spec := agent.ResolveSpec("planner", []string{proj, user})
	assert.Equal(t, "project version", spec.Body)
}

func TestLoadSpecsProjectOverridesUserOverridesBuiltin(t *testing.T) {
	proj := t.TempDir()
	user := t.TempDir()
	spec := func(desc string) []byte {
		return []byte("---\nname: explore\ndescription: " + desc + "\n---\n\nbody\n")
	}
	require.NoError(t, os.WriteFile(filepath.Join(proj, "explore.md"), spec("project"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(user, "explore.md"), spec("user"), 0o600))

	got := agent.ResolveSpec("explore", []string{proj, user})
	assert.Equal(t, "project", got.Description, "the project dir must win over the user dir")
}

func TestLoadSpecsSkipsInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.md"), []byte("no frontmatter"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty-body.md"),
		[]byte("---\nname: y\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignored"), 0o600))

	assert.Equal(t, []string{"explore", "review", "worker"}, specNames(agent.LoadSpecs([]string{dir})))
}

func TestResolveSpecUnknownFallsBackToExplore(t *testing.T) {
	assert.Equal(t, "explore", agent.ResolveSpec("nonexistent", nil).Name)
	assert.Equal(t, "explore", agent.ResolveSpec("", nil).Name)
}

func TestResolveSpecCaseInsensitive(t *testing.T) {
	assert.Equal(t, "worker", agent.ResolveSpec("WORKER", nil).Name)
}
