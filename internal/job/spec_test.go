package job_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/job"
)

func TestParseSpecFull(t *testing.T) {
	content := "---\nname: planner\ndescription: \"Plan first\"\ntools:\n  - read\n  - bash\n---\n\nBody line one.\n\nBody line two.\n"
	spec, err := job.ParseSpec("custom.md", content)
	require.NoError(t, err)
	assert.Equal(t, "planner", spec.Name)
	assert.Equal(t, "Plan first", spec.Description)
	assert.Equal(t, []string{"read", "bash"}, spec.Tools)
	assert.Equal(t, "Body line one.\n\nBody line two.", spec.Body)
	assert.Equal(t, "custom.md", spec.Path)
}

func TestParseSpecInlineList(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\nname: x\ntools: [read, bash]\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"read", "bash"}, spec.Tools)
}

func TestParseSpecScalarTools(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\nname: x\ntools: bash\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, []string{"bash"}, spec.Tools)
}

func TestParseSpecNoTools(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\nname: x\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Empty(t, spec.Tools)
}

func TestParseSpecUnknownKeysIgnored(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\nname: x\nmodel: sonnet\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "x", spec.Name)
}

func TestParseSpecErrors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    error
	}{
		{"no frontmatter", "body only", job.ErrSpecFrontmatter},
		{"unclosed frontmatter", "---\nname: x\n", job.ErrSpecFrontmatterOp},
		{"missing name", "---\ndescription: d\n---\n\nbody\n", job.ErrSpecMissingName},
		{"empty body", "---\nname: x\n---\n", job.ErrSpecMissingBody},
		{"bad line", "---\nname\n---\n\nbody\n", job.ErrSpecInvalid},
		{"name not a slug", "---\nname: has space\n---\n\nbody\n", job.ErrSpecInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := job.ParseSpec("x.md", tc.content)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestParseSpecFoldedName(t *testing.T) {
	// job.ParseRole lowercases at spawn, so the spec name folds too —
	// otherwise a "Planner" spec could be listed but never spawned.
	spec, err := job.ParseSpec("x.md", "---\nname: Planner\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "planner", spec.Name)
}

func TestParseSpecFrontmatterValueWithDashes(t *testing.T) {
	// "---" inside a value must not split the frontmatter.
	spec, err := job.ParseSpec("x.md", "---\ndescription: alpha --- beta\nname: x\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "alpha --- beta", spec.Description)
	assert.Equal(t, "body", spec.Body)
}

func TestParseSpecBodyWithDashes(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\nname: x\n---\n\nintro\n\n---\n\noutro\n")
	require.NoError(t, err)
	assert.Equal(t, "intro\n\n---\n\noutro", spec.Body)
}

func TestParseSpecKeyAfterBlockList(t *testing.T) {
	spec, err := job.ParseSpec(
		"x.md",
		"---\nname: x\ntools:\n  - read\n\ndescription: after the block\n---\n\nbody\n",
	)
	require.NoError(t, err)
	assert.Equal(t, []string{"read"}, spec.Tools)
	assert.Equal(t, "after the block", spec.Description)
}

func TestParseSpecCRLF(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\r\nname: x\r\n---\r\n\r\nbody\r\n")
	require.NoError(t, err)
	assert.Equal(t, "x", spec.Name)
	assert.Equal(t, "body", spec.Body)
}

func specNames(specs []*job.Spec) []string {
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		names = append(names, s.Name)
	}
	return names
}

func TestBuiltinSpecs(t *testing.T) {
	specs := job.LoadSpecs(nil)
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
		[]byte("---\nname: planner\ndescription: plans\ntools: [read]\n---\n\nplan things\n"), 0o600))

	assert.Equal(t, []string{"explore", "review", "worker", "planner"}, specNames(job.LoadSpecs([]string{dir})))

	resolved, err := job.LookupSpec("planner", []string{dir})
	require.NoError(t, err)
	assert.Equal(t, "planner", resolved.Name)
}

func TestLoadSpecsCustomOverridesBuiltin(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "explore.md"),
		[]byte("---\nname: explore\ndescription: custom explore\ntools: [bash]\n---\n\nrewritten body\n"), 0o600))

	spec, err := job.LookupSpec("explore", []string{dir})
	require.NoError(t, err)
	assert.Equal(t, "custom explore", spec.Description)
	assert.Equal(t, "rewritten body", spec.Body)
	assert.Equal(t, []string{"bash"}, spec.Tools)
}

func TestLoadSpecsFirstDirWins(t *testing.T) {
	proj := t.TempDir()
	user := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(proj, "planner.md"),
		[]byte("---\nname: planner\n---\n\nproject version\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(user, "planner.md"),
		[]byte("---\nname: planner\n---\n\nuser version\n"), 0o600))

	spec, err := job.LookupSpec("planner", []string{proj, user})
	require.NoError(t, err)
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

	got, err := job.LookupSpec("explore", []string{proj, user})
	require.NoError(t, err)
	assert.Equal(t, "project", got.Description, "the project dir must win over the user dir")
}

func TestLoadSpecsSkipsInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.md"), []byte("no frontmatter"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty-body.md"),
		[]byte("---\nname: y\n---\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignored"), 0o600))

	assert.Equal(t, []string{"explore", "review", "worker"}, specNames(job.LoadSpecs([]string{dir})))
}

func TestLookupSpecUnknownRoleFails(t *testing.T) {
	_, err := job.LookupSpec("nonexistent", nil)
	require.ErrorIs(t, err, job.ErrSpecNotFound)
	_, err = job.LookupSpec("", nil)
	require.ErrorIs(t, err, job.ErrSpecNotFound)
}

func TestLookupSpecCaseInsensitive(t *testing.T) {
	spec, err := job.LookupSpec("WORKER", nil)
	require.NoError(t, err)
	assert.Equal(t, "worker", spec.Name)
}

func TestParseSpecBlockScalarDescription(t *testing.T) {
	spec, err := job.ParseSpec(
		"x.md",
		"---\nname: x\ndescription: >\n  Reviews changes:\n  bugs first\ntools: read\n---\n\nbody\n",
	)
	require.NoError(t, err)
	assert.Equal(t, "Reviews changes: bugs first", spec.Description)
	assert.Equal(t, []string{"read"}, spec.Tools)
}

func TestParseSpecKeepsQuotesInBlockScalar(t *testing.T) {
	spec, err := job.ParseSpec("x.md", "---\nname: \"x\"\ndescription: >-\n  \"Review\"\n---\n\nbody\n")
	require.NoError(t, err)
	assert.Equal(t, "x", spec.Name)
	assert.Equal(t, `"Review"`, spec.Description)
}
