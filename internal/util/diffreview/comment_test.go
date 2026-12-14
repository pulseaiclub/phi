package diffreview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildCommentIndexResolvesSingleLineComment(t *testing.T) {
	rows := []Row{
		{Kind: RowAdd, Code: "one", Review: Anchor{Path: "main.go", Line: 1, Side: SideRight}},
		{Kind: RowAdd, Code: "two", Review: Anchor{Path: "main.go", Line: 2, Side: SideRight}},
	}
	drafts := []CommentDraft{{Path: "main.go", Line: 2, Side: SideRight, Body: "looks good"}}

	idx := BuildCommentIndex(rows, drafts)
	got := idx.DraftsForRow(1)
	require.Len(t, got, 1)
	assert.Equal(t, "looks good", got[0].Body)
	assert.Equal(t, []int{1}, idx.TargetRows())
}

func TestBuildCommentIndexResolvesLeftSideComment(t *testing.T) {
	rows := []Row{
		{Kind: RowDelete, Code: "old", Review: Anchor{Path: "main.go", Line: 7, Side: SideLeft}},
		{Kind: RowAdd, Code: "new", Review: Anchor{Path: "main.go", Line: 8, Side: SideRight}},
	}
	drafts := []CommentDraft{{Path: "main.go", Line: 7, Side: SideLeft, Body: "left note"}}

	idx := BuildCommentIndex(rows, drafts)
	got := idx.DraftsForRow(0)
	require.Len(t, got, 1)
	assert.Equal(t, SideLeft, got[0].Side)
}

func TestBuildCommentIndexSkipsUnmatchedComments(t *testing.T) {
	rows := []Row{{Kind: RowAdd, Code: "one", Review: Anchor{Path: "main.go", Line: 1, Side: SideRight}}}
	drafts := []CommentDraft{
		{Path: "other.go", Line: 1, Side: SideRight, Body: "wrong path"},
		{Path: "main.go", Line: 2, Side: SideRight, Body: "wrong line"},
	}

	idx := BuildCommentIndex(rows, drafts)
	assert.Empty(t, idx.TargetRows())
}

func TestFormatPrompt(t *testing.T) {
	out := FormatPrompt([]CommentDraft{
		{Path: "a.go", Line: 4, Side: SideRight, Body: "rename this"},
		{Path: "b.go", Line: 1, Body: "   "},
	})
	assert.Contains(t, out, "a.go:4 (RIGHT)")
	assert.Contains(t, out, "rename this")
	assert.NotContains(t, out, "b.go")
}

func writeFile(t *testing.T, dir, name string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644))
}
