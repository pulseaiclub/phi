package shots

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadMergesProjectOverGlobal(t *testing.T) {
	dir := t.TempDir()
	globalPath := filepath.Join(dir, "global.yaml")
	projectPath := filepath.Join(dir, "project.yaml")
	writeFile(t, globalPath, `shots:
  - name: simplify
    description: global simplification
    prompt: |-
      Simplify the diff.
  - name: review
    prompt: |-
      Review correctness.
`)
	writeFile(t, projectPath, `shots:
  - name: simplify
    description: project simplification
    prompt: |-
      Simplify without changing public APIs.
  - name: test
    prompt: |-
      Add focused tests.
`)

	got, err := Load(globalPath, projectPath)
	require.NoError(t, err)
	assert.Equal(t, []Shot{
		{Name: "simplify", Description: "project simplification", Prompt: "Simplify without changing public APIs."},
		{Name: "test", Prompt: "Add focused tests."},
		{Name: "review", Prompt: "Review correctness."},
	}, got)
}

func TestLoadMissingFilesReturnsNoShots(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	got, err := Load(missing, missing)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestLoadPreservesMultilinePrompt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shots.yaml")
	writeFile(t, path, `shots:
  - name: review
    prompt: |
      First line.

      - second paragraph
      - keeps its newlines
`)

	got, err := Load("", path)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "First line.\n\n- second paragraph\n- keeps its newlines\n", got[0].Prompt)
}

func TestLoadRejectsInvalidFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "yaml", content: "shots: [\n", want: "parse shots"},
		{name: "missing name", content: "shots:\n  - prompt: work\n", want: "shot 1 has no name"},
		{name: "missing prompt", content: "shots:\n  - name: review\n", want: `shot "review" has no prompt`},
		{
			name: "duplicate name",
			content: "shots:\n" +
				"  - {name: review, prompt: first}\n" +
				"  - {name: review, prompt: second}\n",
			want: `duplicate shot name "review"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shots.yaml")
			writeFile(t, path, tt.content)

			_, err := Load(path, "")
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.want)
			assert.ErrorContains(t, err, path)
		})
	}
}

func TestLoadReportsProjectError(t *testing.T) {
	globalPath := filepath.Join(t.TempDir(), "global.yaml")
	projectPath := filepath.Join(t.TempDir(), "project.yaml")
	writeFile(t, globalPath, "shots:\n  - {name: review, prompt: work}\n")
	writeFile(t, projectPath, "shots: [\n")

	_, err := Load(globalPath, projectPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, projectPath)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
