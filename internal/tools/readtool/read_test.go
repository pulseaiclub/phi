package readtool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/tools/tooldef"
)

func TestReadTool_SkillResources(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
	instructions := "---\nname: demo\n---\nRun the script.\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(instructions), 0o644))
	asset := filepath.Join(dir, "scripts", "demo.sh")
	require.NoError(t, os.WriteFile(asset, []byte("#!/bin/sh\r\necho demo\r\nexit 0\r\n"), 0o644))
	cwd := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(cwd, "demo"), []byte("ordinary file\n"), 0o644))

	read := ReadTool(nil, root)
	ctx := tooldef.WithCwd(t.Context(), cwd)
	for _, tc := range []struct {
		input      readInput
		path, body string
	}{
		{readInput{Path: "skills://demo"}, filepath.Join(dir, "SKILL.md"), "1|---\n2|name: demo\n3|---\n4|Run the script.\n"},
		{readInput{Path: "skills://demo/scripts/demo.sh", Offset: 2, Limit: 1}, asset, "2|echo demo\n... truncated at 1 lines. Next offset: 3\n"},
		{readInput{Path: "demo"}, "demo", "1|ordinary file\n"},
	} {
		args, err := json.Marshal(tc.input)
		require.NoError(t, err)
		out, err := read.Run(ctx, args)
		require.NoError(t, err, tc.input)
		assert.Equal(t, tc.input.Path, out.Detail)
		assert.Equal(t, "@file "+filepath.ToSlash(tc.path)+"\n"+tc.body, out.Content)
	}

	require.NoError(t, os.Truncate(asset, readMaxFileBytes+1))
	_, err := read.Run(ctx, json.RawMessage(`{"path":"skills://demo/scripts/demo.sh"}`))
	require.ErrorContains(t, err, "read limit")
}

func TestRunRead_RelativeHeader(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "src"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o644))
	t.Chdir(root)

	out, err := runRead(t.Context(), nil, readInput{Path: "src/main.go"})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out.Content, "@file src/main.go\n"))
	assert.Equal(t, "src/main.go", out.Detail)
}

func TestRunRead_OffsetPastTheLastLine(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644))
	t.Chdir(root)

	out, err := runRead(t.Context(), nil, readInput{Path: "a.txt", Offset: 100})
	require.NoError(t, err)
	assert.Equal(t, "@file a.txt\n(offset 100 is past the last line; this file has 3 lines)\n", out.Content)
}

func TestRunRead_LastLineIsNotFollowedByAPhantomLine(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644))
	t.Chdir(root)

	// The file ends in a newline, so it holds three lines, not four: offset 4
	// has nothing to read and must say so instead of printing "4|".
	out, err := runRead(t.Context(), nil, readInput{Path: "a.txt", Offset: 4})
	require.NoError(t, err)
	assert.Equal(t, "@file a.txt\n(offset 4 is past the last line; this file has 3 lines)\n", out.Content)
}

func TestRunRead_LastLineIsReadableAtItsOwnOffset(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644))
	t.Chdir(root)

	out, err := runRead(t.Context(), nil, readInput{Path: "a.txt", Offset: 3})
	require.NoError(t, err)
	assert.Equal(t, "@file a.txt\n3|three\n", out.Content)
}

func TestRunRead_OneLineFileCountsOneLine(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "a.txt"), []byte("only\n"), 0o644))
	t.Chdir(root)

	out, err := runRead(t.Context(), nil, readInput{Path: "a.txt", Offset: 2})
	require.NoError(t, err)
	assert.Equal(t, "@file a.txt\n(offset 2 is past the last line; this file has 1 line)\n", out.Content)
}
