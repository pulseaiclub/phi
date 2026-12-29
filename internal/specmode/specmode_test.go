package specmode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fixedTime() time.Time {
	return time.Date(2026, 6, 9, 1, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
}

func TestSaveDraft(t *testing.T) {
	root := t.TempDir()
	opts := SaveOptions{WorkspaceRoot: root, Title: " ../../API v2: Redirect! ", Plan: " # Goal\n", Now: fixedTime}
	first, err := SaveDraft(opts)
	require.NoError(t, err)
	assert.Equal(t, "2026-06-08-api-v2-redirect", first.ID)
	assert.Equal(t, "../../API v2: Redirect!", first.Title)
	assert.Equal(t, ".phi/specs/2026-06-08-api-v2-redirect.md", first.RelativePath)
	assert.Equal(t, filepath.Join(root, filepath.FromSlash(first.RelativePath)), first.Path)

	opts.Plan = "Another plan"
	second, err := SaveDraft(opts)
	require.NoError(t, err)
	assert.Equal(t, first.ID+"-2", second.ID)
	data, err := os.ReadFile(first.Path)
	require.NoError(t, err)
	assert.Equal(t, "# Goal\n", string(data))
	for _, path := range []string{second.Path, second.RelativePath} {
		body, resolved, err := LoadSpecFile(root, path)
		require.NoError(t, err)
		assert.Equal(t, opts.Plan, body)
		assert.Equal(t, second.Path, resolved)
	}
}

func TestSlugify(t *testing.T) {
	assert.Equal(t, "spec", slugify("../.../你好"))
	assert.Equal(t, "a-b", slugify("a//你好...B"))
	assert.Equal(t, strings.Repeat("x", 60), slugify(strings.Repeat("X", 70)))
	assert.Equal(t, strings.Repeat("a", 59), slugify(strings.Repeat("a", 59)+" b"))
}

func TestSaveDraftRejectsEmptyInputs(t *testing.T) {
	root := t.TempDir()
	for _, opts := range []SaveOptions{
		{WorkspaceRoot: " ", Title: "Title", Plan: "Plan"},
		{WorkspaceRoot: root, Title: "\t", Plan: "Plan"},
		{WorkspaceRoot: root, Title: "Title", Plan: "\n"},
	} {
		_, err := SaveDraft(opts)
		require.Error(t, err)
	}
	assert.NoDirExists(t, filepath.Join(root, ".phi"))
}

func TestSubmitTool(t *testing.T) {
	root := t.TempDir()
	tool := SubmitTool(root, fixedTime)
	assert.Equal(t, "submit_spec", tool.Definition.Name)
	assert.False(t, tool.Definition.Readable)
	require.NotNil(t, tool.Definition.Params)
	assert.ElementsMatch(t, []string{"title", "plan"}, tool.Definition.Params.Required)

	args := []byte(`{"title":" Review Plan ","plan":"# Goal"}`)
	assert.Equal(t, "Review Plan", tool.DetailFromArgs(args))
	result, err := tool.Run(t.Context(), args)
	require.NoError(t, err)
	const rel = ".phi/specs/2026-06-08-review-plan.md"
	assert.Equal(t, rel, result.Detail)
	assert.Contains(t, result.Content, rel)
	assert.Contains(t, result.Output, rel)
	require.NotNil(t, result.Control)
	assert.Equal(t, "spec_review_required", result.Control.Kind)
	assert.Equal(t, map[string]string{
		"spec_id":        "2026-06-08-review-plan",
		"spec_title":     "Review Plan",
		"spec_file_path": filepath.Join(root, filepath.FromSlash(rel)),
		"relative_path":  rel,
	}, result.Control.Values)
	body, _, err := LoadSpecFile(root, result.Control.Values["spec_file_path"])
	require.NoError(t, err)
	assert.Equal(t, "# Goal", body)
}

func TestSubmitToolInvalidArguments(t *testing.T) {
	root := t.TempDir()
	tool := SubmitTool(root, nil)
	for _, input := range []string{
		`{`, `{"title":"x"}`, `{"plan":"x"}`, `{"title":" ","plan":"x"}`, `{"title":"x","plan":null}`,
		`{"title":1,"plan":"x"}`, `{"title":"x","plan":"y","path":"escape"}`, `{"title":"x","plan":"y"} {}`,
	} {
		result, err := tool.Run(t.Context(), []byte(input))
		require.Error(t, err, "accepted %s", input)
		assert.Nil(t, result.Control)
	}
	assert.NoDirExists(t, filepath.Join(root, ".phi"))
}

func TestImplementationPrompt(t *testing.T) {
	prompt := ImplementationPrompt("# Goal\n\nShip it.", ".phi/specs/plan.md", "session1", " Keep tests focused. ")
	for _, want := range []string{
		"Implement the following approved spec:", "User note: Keep tests focused.", "# Goal\n\nShip it.",
		"Spec file: .phi/specs/plan.md", "Planning session: session1",
	} {
		assert.Contains(t, prompt, want)
	}
	minimal := ImplementationPrompt("# Goal", "", "", " ")
	assert.NotContains(t, minimal, "User note:")
	assert.NotContains(t, minimal, "Spec file:")
	assert.NotContains(t, minimal, "Planning session:")
}

func TestLoadSpecFileRestrictions(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".phi", "specs")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "directory"), 0o755))
	outside := filepath.Join(root, "notes.md")
	require.NoError(t, os.WriteFile(outside, []byte("outside"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "empty.md"), []byte(" \n"), 0o600))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "link.md")))
	require.NoError(t, os.Symlink("../..", filepath.Join(dir, "escape")))
	for _, path := range []string{
		"", outside, "notes.md", ".phi/specs/../../notes.md", ".phi/specs/escape/notes.md",
		".phi/specs/directory", ".phi/specs/link.md", ".phi/specs/empty.md",
	} {
		_, _, err := LoadSpecFile(root, path)
		require.Error(t, err, "accepted %q", path)
	}
}

func TestSaveDraftRejectsRedirectedDirectories(t *testing.T) {
	for _, name := range []string{".phi", ".phi/specs"} {
		t.Run(name, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			link := filepath.Join(root, name)
			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o755))
			require.NoError(t, os.Symlink(outside, link))
			_, err := SaveDraft(SaveOptions{WorkspaceRoot: root, Title: "Test", Plan: "Plan"})
			require.Error(t, err)
			entries, err := os.ReadDir(outside)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestSpecStoreLifecycle(t *testing.T) {
	root := t.TempDir()
	saved, err := SaveDraft(SaveOptions{WorkspaceRoot: root, Title: "Store test", Plan: "# Plan"})
	require.NoError(t, err)
	store := NewSpecStore(root)
	require.NoError(t, store.RegisterDraft(saved, "draft-session"))

	record, err := store.Load(saved.ID)
	require.NoError(t, err)
	assert.Equal(t, SpecStatusDraft, record.Status)
	assert.Equal(t, "draft-session", record.DraftSessionID)
	byPath, err := store.LoadByPath(saved.RelativePath)
	require.NoError(t, err)
	assert.Equal(t, record, byPath)

	approved, err := store.Approve(saved.ID, "implementation-session")
	require.NoError(t, err)
	assert.Equal(t, SpecStatusApproved, approved.Status)
	repeated, err := store.Approve(saved.ID, "different-session")
	require.NoError(t, err)
	assert.Equal(t, "implementation-session", repeated.ImplementationSessionID)
	_, err = store.Reject(saved.ID, "too late")
	require.Error(t, err)
}

func TestSpecStoreRejectsUnsafePathsAndMissingMetadata(t *testing.T) {
	root := t.TempDir()
	store := NewSpecStore(root)
	_, err := store.Load("missing")
	require.ErrorContains(t, err, "metadata")
	_, err = store.LoadByPath(filepath.Join(root, "notes.md"))
	require.Error(t, err)
	_, err = store.Approve("../escape", "session")
	require.Error(t, err)
}
