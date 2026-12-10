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
	globalPath := filepath.Join(dir, "global.md")
	projectPath := filepath.Join(dir, "project.md")
	writeFile(t, globalPath, `# Shots

## Simplify

Simplify the diff.

## Review

Review correctness.
`)
	writeFile(t, projectPath, `## Simplify

Simplify without changing public APIs.

## Test

Add focused tests.
`)

	got, err := Load(globalPath, projectPath)
	require.NoError(t, err)
	assert.Equal(t, []Shot{
		{Name: "Simplify", Prompt: "Simplify without changing public APIs."},
		{Name: "Test", Prompt: "Add focused tests."},
		{Name: "Review", Prompt: "Review correctness."},
	}, got)
}

func TestLoadMissingFilesReturnsNoShots(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.md")
	got, err := Load(missing, missing)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestLoadPreservesMarkdownPrompt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shots.md")
	writeFile(t, path, `Preamble is not part of a shot.

## Review *carefully*

First line.

- second paragraph
- keeps its newlines

### Prompt section

`+"```markdown\n## This is code, not a shot\n```\n")

	got, err := Load("", path)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Review carefully", got[0].Name)
	assert.Equal(
		t,
		"First line.\n\n- second paragraph\n- keeps its newlines\n\n### Prompt section\n\n```markdown\n## This is code, not a shot\n```",
		got[0].Prompt,
	)
}

func TestLoadPreservesPromptEdgeWhitespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shots.md")
	writeFile(t, path, "## Code\n\n    indented first line  \n\n## Line break\nSoft line  \nNext line.\n")

	got, err := Load("", path)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "    indented first line", got[0].Prompt)
	assert.Equal(t, "Soft line  \nNext line.", got[1].Prompt)
}

func TestLoadRecognizesSetextShotHeading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shots.md")
	writeFile(t, path, "Review\n------\r\nCheck correctness.\r\n")

	got, err := Load("", path)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, Shot{Name: "Review", Prompt: "Check correctness."}, got[0])
}

func TestLoadRejectsInvalidFile(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    string
	}{
		{name: "missing name", content: "##\nPrompt.\n", want: "shot heading has no name"},
		{name: "missing prompt", content: "## Review\n\n## Test\nWork.\n", want: `shot "Review" has no prompt`},
		{name: "whitespace prompt", content: "## Review\n  \n\t\n", want: `shot "Review" has no prompt`},
		{
			name:    "duplicate name",
			content: "## Review\nFirst.\n## Review\nSecond.\n",
			want:    `duplicate shot name "Review"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shots.md")
			writeFile(t, path, tt.content)

			_, err := Load(path, "")
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.want)
			assert.ErrorContains(t, err, path)
		})
	}
}

func TestLoadReportsProjectError(t *testing.T) {
	globalPath := filepath.Join(t.TempDir(), "global.md")
	projectPath := filepath.Join(t.TempDir(), "project.md")
	writeFile(t, globalPath, "## Review\nWork.\n")
	writeFile(t, projectPath, "## Review\n")

	_, err := Load(globalPath, projectPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, projectPath)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}
