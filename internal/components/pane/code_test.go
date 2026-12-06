package pane

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chat"
)

// harness collects the pane's side effects so tests can assert on them.
type harness struct {
	pane   *Code
	cwd    string
	toasts []string
	refs   []chat.Ref
	nav    *navFake
}

func newHarness(t *testing.T, files map[string]string) *harness {
	t.Helper()
	cwd := t.TempDir()
	for name, body := range files {
		path := filepath.Join(cwd, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
	h := &harness{cwd: cwd, nav: &navFake{}}
	h.pane = NewCode(
		components.DefaultTheme(),
		cwd,
		h.nav,
		func(ref chat.Ref) { h.refs = append(h.refs, ref) },
		func(msg string) { h.toasts = append(h.toasts, msg) },
	)
	return h
}

// absJoin resolves a repo-relative path the way the pane does, for building
// site expectations against absolute LSP answers.
func (h *harness) absJoin(rel string) string {
	return filepath.Join(h.cwd, rel)
}

// navFake is an in-process CodeNav double: each query records its request and
// answers from the response set for its kind. The pane queries on a
// goroutine, so the fake's state is mutex-guarded.
type navFake struct {
	mu   sync.Mutex
	def  NavResult
	refs NavResult
	reqs []NavRequest
}

func (f *navFake) Definition(_ context.Context, path string, pos Pos) ([]Site, error) {
	return f.answer(NavDefinition, path, pos)
}

func (f *navFake) References(_ context.Context, path string, pos Pos) ([]Site, error) {
	return f.answer(NavReferences, path, pos)
}

func (f *navFake) answer(kind NavKind, path string, pos Pos) ([]Site, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, NavRequest{Kind: kind, Path: path, Pos: pos})
	res := f.def
	if kind == NavReferences {
		res = f.refs
	}
	return res.Sites, res.Err
}

// setResponse plants the answer the fake gives to the next query of kind.
func (f *navFake) setResponse(kind NavKind, res NavResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if kind == NavReferences {
		f.refs = res
	} else {
		f.def = res
	}
}

func (f *navFake) requests() []NavRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]NavRequest(nil), f.reqs...)
}

// settle waits for the pane's in-flight query to land and be applied: the
// query runs on a goroutine and the answer rides the inbox into the next
// drain, so tests drain until the pane reports no query pending.
func (h *harness) settle(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		h.pane.drainNav()
		return h.pane.navKind == NavNone
	}, 2*time.Second, time.Millisecond, "navigation query did not settle")
}

func (h *harness) key(t *testing.T, r rune) {
	t.Helper()
	ctx := &components.EventContext{}
	h.pane.Handle(ctx, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: r})
}

// chord presses a ctrl combination, e.g. ctrl-o.
func (h *harness) chord(t *testing.T, r rune) {
	t.Helper()
	h.pane.Handle(&components.EventContext{}, xui.KeyEvent{
		Press: true, Code: xui.KeyRune, Rune: r, Mods: xui.ModCtrl,
	})
}

func (h *harness) code(t *testing.T, code xui.KeyCode) {
	t.Helper()
	h.pane.Handle(&components.EventContext{}, xui.KeyEvent{Press: true, Code: code})
}

func (h *harness) draw() components.Surface {
	return h.pane.Draw(components.DrawContext{
		Max:    components.Size{Width: 60, Height: 12},
		Method: xui.WidthUnicode,
	})
}

func TestOpenLoadsFileAndActivates(t *testing.T) {
	h := newHarness(t, map[string]string{"src/a.go": "package main\n\nfunc main() {}\n"})

	assert.False(t, h.pane.Active())
	h.pane.Open("src/a.go")
	require.True(t, h.pane.Active())
	assert.Equal(t, "src/a.go", h.pane.rel)
	assert.Equal(t, []string{"package main", "", "func main() {}"}, h.pane.lines)
	assert.NotEmpty(t, h.pane.hl, "a known language is syntax highlighted")
	assert.Contains(t, components.SurfaceText(h.draw()), "src/a.go")
}

func TestOpenAtPutsCursorOnLine(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\nthree\n"})
	h.pane.OpenAt("a.go", 3)
	assert.Equal(t, 2, h.pane.line)
}

func TestOpenAtClampsPastEnd(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	h.pane.OpenAt("a.go", 99)
	assert.Equal(t, 1, h.pane.line)
}

func TestOpenMissingFileShowsError(t *testing.T) {
	h := newHarness(t, nil)
	h.pane.Open("nope.go")
	require.True(t, h.pane.Active())
	assert.Contains(t, h.pane.loadErr, "no such file")
	assert.Contains(t, components.SurfaceText(h.draw()), "no such file")
}

func TestOpenRefusesBinaryAndDirectories(t *testing.T) {
	h := newHarness(t, nil)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "blob.bin"), []byte{'a', 0, 'b'}, 0o600))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub"), 0o750))

	h.pane.Open(filepath.Join(dir, "blob.bin"))
	assert.Contains(t, h.pane.loadErr, "binary")

	h.pane.Open(filepath.Join(dir, "sub"))
	assert.Contains(t, h.pane.loadErr, "is a directory")
}

func TestEscapeClosesPane(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\n"})
	h.pane.Open("a.go")
	h.code(t, xui.KeyEscape)
	assert.False(t, h.pane.Active())
}

func TestMoveAndJumpKeys(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\nthree\n"})
	h.pane.Open("a.go")

	h.key(t, 'j')
	assert.Equal(t, 1, h.pane.line)
	h.key(t, 'k')
	assert.Equal(t, 0, h.pane.line)
	h.key(t, 'G')
	assert.Equal(t, 2, h.pane.line)
	h.key(t, 'g')
	h.key(t, 'g')
	assert.Equal(t, 0, h.pane.line)
}

func TestHorizontalKeysMoveTheCaret(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "0123456789\n"})
	h.pane.Open("a.go")

	h.key(t, 'l')
	assert.Equal(t, 1, h.pane.col, "l steps right")
	h.key(t, 'h')
	assert.Equal(t, 0, h.pane.col)
	h.key(t, 'h')
	assert.Equal(t, 0, h.pane.col, "h stops at the start of the line")

	h.key(t, '$')
	assert.Equal(t, 10, h.pane.col)
	h.key(t, 'l')
	assert.Equal(t, 10, h.pane.col, "l stops at the end of the line")
	h.key(t, '0')
	assert.Equal(t, 0, h.pane.col)
}

func TestArrowKeysMoveTheCaret(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "0123456789\n"})
	h.pane.Open("a.go")

	h.code(t, xui.KeyRight)
	assert.Equal(t, 1, h.pane.col)
	h.code(t, xui.KeyLeft)
	assert.Equal(t, 0, h.pane.col)
	h.code(t, xui.KeyEnd)
	assert.Equal(t, 10, h.pane.col)
	h.code(t, xui.KeyHome)
	assert.Equal(t, 0, h.pane.col)
}

func TestColumnCursorStopsAtRuneBoundaries(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "日本語\n"})
	h.pane.Open("a.go")

	h.code(t, xui.KeyRight)
	assert.Equal(t, 3, h.pane.col, "one arrow crosses one rune, not one byte")
	h.code(t, xui.KeyRight)
	assert.Equal(t, 6, h.pane.col)
	h.key(t, '$')
	assert.Equal(t, 9, h.pane.col)
	h.code(t, xui.KeyRight)
	assert.Equal(t, 9, h.pane.col, "the caret stops at end of line")
	h.key(t, 'h')
	assert.Equal(t, 6, h.pane.col, "h crosses one rune backwards")
}

// A long line must not push the caret off the right edge: the view follows it.
func TestCaretScrollsIntoView(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "x" + strings.Repeat("y", 120) + "\n"})
	h.pane.Open("a.go")
	h.draw() // sets the viewport width

	h.key(t, '$')
	codeW := h.pane.viewW - gutterWidth(len(h.pane.lines))
	require.Positive(t, h.pane.xScroll, "the caret at end of line scrolls the view")
	assert.Less(t, displayCol(h.pane.lineText(), h.pane.col, xui.WidthUnicode)-h.pane.xScroll, codeW)

	h.key(t, 'g')
	h.key(t, 'g')
	assert.Equal(t, 0, h.pane.xScroll, "gg returns to the origin on both axes")
}

func TestScrollFollowsCaretDown(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\nthree\nfour\nfive\nsix\n"})
	h.pane.Open("a.go")
	h.pane.viewH = 3

	for range 5 {
		h.key(t, 'j')
	}
	assert.Equal(t, 5, h.pane.line)
	assert.Equal(t, 3, h.pane.scroll, "the caret line stays inside the body")
}

func TestInactivePaneIgnoresInput(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	ctx := &components.EventContext{}
	h.pane.Handle(ctx, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: 'j'})
	assert.False(t, ctx.Consume)
	assert.False(t, h.pane.Active())
}

func TestDrawSetsCursorOnCaretCell(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	h.pane.OpenAt("a.go", 2)
	h.code(t, xui.KeyRight)

	surf := h.draw()
	require.NotNil(t, surf.Cursor)
	assert.Equal(t, 2, surf.Cursor.Y, "line index 1 is the second body row")
	assert.Equal(t, gutterWidth(2)+1, surf.Cursor.X)
}

func TestDrawReportsCaretInStatus(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	h.pane.OpenAt("a.go", 2)
	assert.Contains(t, components.SurfaceText(h.draw()), "a.go:2:1")
}

// A jump must land on the code, not in the indentation.
func TestJumpLandsOnFirstNonBlank(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "package main\n\n\t\tfunc deep() {}\n"})
	h.pane.OpenAt("a.go", 3)
	assert.Equal(t, 2, h.pane.col)
}

func TestSelectAndAddRef(t *testing.T) {
	h := newHarness(t, map[string]string{"src/a.go": "one\ntwo\nthree\n"})
	h.pane.OpenAt("src/a.go", 2)

	h.key(t, 'v')
	h.key(t, 'j')
	assert.True(t, h.pane.selecting)
	assert.Contains(t, components.SurfaceText(h.draw()), "2 lines selected")

	h.key(t, 'a')
	require.Len(t, h.refs, 1)
	ref := h.refs[0]
	assert.Equal(t, "src/a.go", ref.Path)
	assert.Equal(t, 2, ref.Start)
	assert.Equal(t, 3, ref.End)
	assert.Equal(t, "go", ref.Lang)
	assert.Equal(t, "two\nthree", ref.Text)
	assert.False(t, h.pane.selecting, "adding a ref drops the selection")
	assert.Contains(t, h.toasts, "added src/a.go:2-3 to chat")
}

// The status row counts what v picked, singular included.
func TestSelectionStatusCountsLines(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	h.pane.Open("a.go")

	h.key(t, 'v')
	assert.Contains(t, components.SurfaceText(h.draw()), "1 line selected")

	h.key(t, 'j')
	assert.Contains(t, components.SurfaceText(h.draw()), "2 lines selected")
}

// A load failure is what the user needs to see, selection or not.
func TestSelectionDoesNotHideLoadError(t *testing.T) {
	h := newHarness(t, nil)
	h.pane.Open("nope.go")

	h.key(t, 'v')
	text := components.SurfaceText(h.draw())
	assert.Contains(t, text, "no such file")
	assert.NotContains(t, text, "selected")
}

// Without v, a adds the caret line alone.
func TestAddRefWithoutSelectionUsesTheCaretLine(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	h.pane.OpenAt("a.go", 2)

	h.key(t, 'a')
	require.Len(t, h.refs, 1)
	assert.Equal(t, 2, h.refs[0].Start)
	assert.Equal(t, 2, h.refs[0].End)
	assert.Equal(t, "two", h.refs[0].Text)
}

func TestEscapeCancelsSelectionBeforeClosing(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "one\ntwo\n"})
	h.pane.Open("a.go")

	h.key(t, 'v')
	h.code(t, xui.KeyEscape)
	assert.False(t, h.pane.selecting)
	assert.True(t, h.pane.Active(), "escape drops the selection first, not the pane")

	h.code(t, xui.KeyEscape)
	assert.False(t, h.pane.Active())
}

func TestDisplayColCountsWideGlyphs(t *testing.T) {
	assert.Equal(t, 0, displayCol("日本", 0, xui.WidthUnicode))
	assert.Equal(t, 2, displayCol("日本", len("日"), xui.WidthUnicode))
	assert.Equal(t, 4, displayCol("日本", 99, xui.WidthUnicode))
}

func TestClampColSnapsToRuneBoundary(t *testing.T) {
	assert.Equal(t, 0, clampCol("日本", 1), "a byte inside a rune snaps back")
	assert.Equal(t, 3, clampCol("日本", 3))
	assert.Equal(t, 6, clampCol("日本", 99))
}

func TestRelPathFallsBackToAbsoluteOutsideCwd(t *testing.T) {
	cwd := t.TempDir()
	assert.Equal(t, "a/b.go", relPath(cwd, filepath.Join(cwd, "a", "b.go")))
	outside := filepath.Join(t.TempDir(), "x.go")
	// The fallback feeds titles and the status row, so it renders with forward
	// slashes too, not the os-native form.
	assert.Equal(t, filepath.ToSlash(outside), relPath(cwd, outside))
}

func TestHumanBytes(t *testing.T) {
	assert.Equal(t, "512 B", humanBytes(512))
	assert.Equal(t, "1.0 KB", humanBytes(1024))
	assert.Equal(t, "8.0 MB", humanBytes(maxFileBytes))
}

func TestFirstNonBlank(t *testing.T) {
	assert.Equal(t, 0, firstNonBlank(""))
	assert.Equal(t, 0, firstNonBlank("func f()"))
	assert.Equal(t, 3, firstNonBlank("   "), "an all-blank line parks at its end")
	assert.Equal(t, 2, firstNonBlank("  x"))
	assert.Equal(t, 3, firstNonBlank(" \t\tx"))
	assert.Equal(t, 2, firstNonBlank("  日"))
}

func TestSearchModeAndNextPrev(t *testing.T) {
	h := newHarness(t, map[string]string{
		"a.go": "alpha one\nbeta two\nalpha three\n",
	})
	h.pane.OpenAt("a.go", 2) // between the two matches

	h.key(t, '/')
	assert.True(t, h.pane.searchMode)

	for _, r := range "alpha" {
		h.key(t, r)
	}
	text := components.SurfaceText(h.draw())
	assert.Contains(t, text, "/alpha")
	assert.Contains(t, text, "2/2")
	assert.Equal(t, 2, h.pane.line, "the query lands on the first match below where / was pressed")

	h.code(t, xui.KeyEnter)
	assert.False(t, h.pane.searchMode)
	// Enter keeps the query for n/N, so the location has to stay next to it.
	text = components.SurfaceText(h.draw())
	assert.Contains(t, text, "a.go:3:1")
	assert.Contains(t, text, "2/2")

	h.key(t, 'n')
	assert.Equal(t, 0, h.pane.line, "n at the last match wraps to the first")
	assert.Contains(t, components.SurfaceText(h.draw()), "1/2")

	h.key(t, 'N')
	assert.Equal(t, 2, h.pane.line, "N at the first match wraps to the last")
	assert.Contains(t, components.SurfaceText(h.draw()), "2/2")

	// The counter follows the caret: off a match there is no position in the
	// match list to report, and saying nothing beats a stale "2/2".
	h.key(t, 'k')
	assert.Equal(t, 1, h.pane.line)
	text = components.SurfaceText(h.draw())
	assert.Contains(t, text, "a.go:2:1")
	assert.NotContains(t, text, "1/2")
	assert.NotContains(t, text, "2/2")

	h.key(t, 'n')
	assert.Equal(t, 2, h.pane.line)

	// Selection extends with search match navigation
	h.key(t, 'v')
	h.key(t, 'N')
	assert.True(t, h.pane.selecting)
	assert.Equal(t, 0, h.pane.line)
	lo, hi := h.pane.selectionLines()
	assert.Equal(t, 0, lo)
	assert.Equal(t, 2, hi)
}

func TestSearchWrapsToTheTopFromBelow(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "alpha one\nbeta two\ngamma three\n"})
	h.pane.OpenAt("a.go", 3)

	h.key(t, '/')
	for _, r := range "alpha" {
		h.key(t, r)
	}
	assert.Equal(t, 0, h.pane.line, "nothing matches below: the top is the next match")
	assert.Contains(t, components.SurfaceText(h.draw()), "1/1")
}

func TestNextMatchStepsFromTheCaret(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "m0\nm1\nm2\nm3\nm4\n"})
	h.pane.Open("a.go")

	h.key(t, '/')
	h.key(t, 'm')
	h.code(t, xui.KeyEnter)
	require.Equal(t, 0, h.pane.line)

	for range 3 {
		h.key(t, 'j')
	}
	require.Equal(t, 3, h.pane.line)

	h.key(t, 'n')
	assert.Equal(t, 4, h.pane.line, "n steps from the caret, not from the last match it visited")
	h.key(t, 'n')
	assert.Equal(t, 0, h.pane.line, "and wraps at the end of the file")
	h.key(t, 'N')
	assert.Equal(t, 4, h.pane.line)
}

func TestSearchEscapeRestoresTheCaret(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "alpha one\nbeta two\nalpha three\n"})
	h.pane.Open("a.go")
	h.key(t, 'j')
	h.key(t, 'l')
	before := h.pane.pos()

	h.key(t, '/')
	for _, r := range "alpha" {
		h.key(t, r)
	}
	require.Equal(t, 2, h.pane.line, "typing walks the caret to the match")

	h.code(t, xui.KeyEscape)
	assert.Equal(t, before, h.pane.pos())
	assert.Empty(t, h.pane.searchQuery)
	text := components.SurfaceText(h.draw())
	assert.Contains(t, text, "a.go:2:2")
	assert.NotContains(t, text, "1/2")
}

func TestSearchEscapeRestoresTheScroll(t *testing.T) {
	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "filler"
	}
	lines[25] = "needle"
	h := newHarness(t, map[string]string{"a.go": strings.Join(lines, "\n") + "\n"})
	h.pane.Open("a.go")
	h.draw() // the viewport is only known once a frame has been painted

	h.key(t, '/')
	for _, r := range "needle" {
		h.key(t, r)
	}
	require.Equal(t, 25, h.pane.line)
	require.Positive(t, h.pane.scroll, "the match is scrolled into view")

	h.code(t, xui.KeyEscape)
	assert.Equal(t, 0, h.pane.line)
	assert.Equal(t, 0, h.pane.scroll, "Esc gives the scroll back too")
}

func TestSearchWithNothingToRepeat(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "alpha\n"})
	h.pane.Open("a.go")

	h.key(t, 'n')
	assert.Empty(t, h.toasts, "n with no query to repeat does nothing")

	h.key(t, '/')
	for _, r := range "zzz" {
		h.key(t, r)
	}
	assert.Contains(t, components.SurfaceText(h.draw()), "no matches")

	h.code(t, xui.KeyEnter)
	h.key(t, 'n')
	assert.Equal(t, []string{"no matches"}, h.toasts)
	assert.Contains(t, components.SurfaceText(h.draw()), "a.go:1:1")
}

func TestSearchScansOneLowercaseCopy(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "Alpha One\nbeta two\n"})
	h.pane.Open("a.go")
	assert.Nil(t, h.pane.lowered, "no lowercase copy before the first search")

	h.key(t, '/')
	h.key(t, 'a')
	require.Len(t, h.pane.lowered, len(h.pane.lines))
	assert.Equal(t, "alpha one", h.pane.lowered[0])

	// Reopening drops the copy: it belongs to the lines it was built from.
	h.pane.Open("a.go")
	assert.Nil(t, h.pane.lowered)
}

func TestSelectParagraph(t *testing.T) {
	h := newHarness(t, map[string]string{
		"a.go": "line 1\nline 2\n\nline 3\nline 4\n",
	})
	h.pane.Open("a.go")

	h.key(t, 'j') // inside the first paragraph
	h.key(t, 'p')
	assert.True(t, h.pane.selecting)
	lo, hi := h.pane.selectionLines()
	assert.Equal(t, 0, lo)
	assert.Equal(t, 1, hi)

	h.key(t, 'p')
	assert.False(t, h.pane.selecting, "p again drops the paragraph")

	h.pane.line = 4 // the second paragraph
	h.key(t, 'p')
	lo, hi = h.pane.selectionLines()
	assert.Equal(t, 3, lo)
	assert.Equal(t, 4, hi)

	h.key(t, 'a')
	require.Len(t, h.refs, 1)
	assert.Equal(t, 4, h.refs[0].Start)
	assert.Equal(t, 5, h.refs[0].End)
}

func TestGotoLine(t *testing.T) {
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = "content"
	}
	h := newHarness(t, map[string]string{
		"a.go": strings.Join(lines, "\n") + "\n",
	})
	h.pane.Open("a.go")

	h.key(t, ':')
	assert.True(t, h.pane.gotoMode)

	h.key(t, '2')
	h.key(t, 'x') // only digits go into the buffer
	h.key(t, '5')
	text := components.SurfaceText(h.draw())
	assert.Contains(t, text, ":25")
	assert.Contains(t, text, "50 lines", "the prompt shows the range a number may land in")

	h.code(t, xui.KeyEnter)
	assert.False(t, h.pane.gotoMode)
	assert.Equal(t, 24, h.pane.line)

	// Selection extends with goto line
	h.key(t, 'v')
	h.key(t, ':')
	h.key(t, '3')
	h.key(t, '0')
	h.code(t, xui.KeyEnter)
	assert.True(t, h.pane.selecting)
	lo, hi := h.pane.selectionLines()
	assert.Equal(t, 24, lo)
	assert.Equal(t, 29, hi)

	h.code(t, xui.KeyEscape) // drop the selection, not the pane
	require.False(t, h.pane.selecting)

	// Past the end lands on the last line; a bare : goes nowhere.
	h.key(t, ':')
	for range 3 {
		h.key(t, '9')
	}
	h.code(t, xui.KeyEnter)
	assert.Equal(t, 49, h.pane.line)

	h.key(t, ':')
	h.code(t, xui.KeyEnter)
	assert.Equal(t, 49, h.pane.line)
}

func TestReopenDropsPromptState(t *testing.T) {
	h := newHarness(t, map[string]string{"a.go": "alpha\nbeta\n"})
	h.pane.Open("a.go")

	h.key(t, '/')
	h.key(t, 'a')
	h.code(t, xui.KeyEnter)
	require.Equal(t, "a", h.pane.searchQuery)

	h.pane.Close()
	assert.False(t, h.pane.searchMode)
	assert.Empty(t, h.pane.searchQuery)
	assert.Nil(t, h.pane.matches)

	h.pane.Open("a.go")
	h.key(t, ':')
	h.key(t, '1')
	require.True(t, h.pane.gotoMode)

	h.pane.Open("a.go")
	assert.False(t, h.pane.gotoMode)
	assert.Empty(t, h.pane.gotoBuf)
}

func navFiles() map[string]string {
	return map[string]string{
		"a.go":             "package main\n\nfunc main() {\n\twidget.Reset()\n}\n",
		"widget/widget.go": "package widget\n\n// Reset clears the state.\nfunc Reset() {}\n",
	}
}

// putCaretOnReset parks the caret on Reset's R in a.go line 4.
func putCaretOnReset(t *testing.T, h *harness) {
	t.Helper()
	h.pane.OpenAt("a.go", 4)
	require.Equal(t, 3, h.pane.line)
	h.pane.col = 8 // byte offset of Reset inside "\twidget.Reset()"
}

func TestGoToDefinitionRequestsSymbolPosition(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)

	h.key(t, 'g')
	h.key(t, 'd')
	h.settle(t)

	reqs := h.nav.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, NavDefinition, reqs[0].Kind)
	assert.Equal(t, h.pane.abs, reqs[0].Path)
	assert.Equal(t, Pos{Line: 4, Col: 9}, reqs[0].Pos, "aimed at the word's first byte")
	assert.Equal(t, "Reset", h.pane.navWord)
}

func TestReferencesRequestCarriesKind(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)

	h.key(t, 'g')
	h.key(t, 'r')
	h.settle(t)

	reqs := h.nav.requests()
	require.Len(t, reqs, 1)
	assert.Equal(t, NavReferences, reqs[0].Kind)
}

func TestSingleDefinitionJumpsAndBackReturns(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavDefinition, NavResult{
		Sites: []Site{{Path: h.absJoin("widget/widget.go"), Line: 4}},
	})
	h.key(t, 'g')
	h.key(t, 'd')
	h.settle(t)

	assert.Contains(t, h.pane.abs, "widget.go", "lone hit jumps straight there")
	assert.Equal(t, 3, h.pane.line, "caret lands on the definition line")
	assert.Empty(t, h.toasts, "a clean jump stays quiet")
	assert.Equal(t, NavNone, h.pane.navKind)

	h.chord(t, 'o')
	assert.Contains(t, h.pane.abs, "a.go", "ctrl+o walks back to where the jump started")
	assert.Equal(t, 3, h.pane.line)
	assert.Equal(t, 8, h.pane.col, "the exact caret is restored, not just the line")
}

func TestMultipleDefinitionsOpenResultList(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavDefinition, NavResult{Sites: []Site{
		{Path: h.absJoin("a.go"), Line: 4},
		{Path: h.absJoin("widget/widget.go"), Line: 4},
	}})
	h.key(t, 'g')
	h.key(t, 'd')
	h.settle(t)

	assert.True(t, h.pane.sites.Open, "several hits open the result list")
	require.Len(t, h.pane.sites.Items, 2)
	assert.Contains(t, h.pane.sites.Items[0].Primary, "a.go:4")
	assert.Contains(t, h.pane.sites.Items[1].Primary, "widget.go:4")
	assert.Contains(t, h.pane.sites.Items[1].Detail, "func Reset()", "rows quote the source line")

	// Enter accepts the highlighted row and opens that site.
	h.code(t, xui.KeyEnter)
	assert.False(t, h.pane.sites.Open)
	assert.Contains(t, h.pane.abs, "a.go", "rows sort by path, so the first is a.go")
	assert.Equal(t, 3, h.pane.line)
}

func TestResultListEscapeKeepsPaneOpen(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavReferences, NavResult{Sites: []Site{
		{Path: h.absJoin("a.go"), Line: 4},
		{Path: h.absJoin("widget/widget.go"), Line: 4},
	}})
	h.key(t, 'g')
	h.key(t, 'r')
	h.settle(t)
	require.True(t, h.pane.sites.Open)

	h.code(t, xui.KeyEscape)
	assert.False(t, h.pane.sites.Open, "esc closes the list")
	assert.True(t, h.pane.Active(), "the pane stays open underneath")
}

func TestEmptyReferencesToast(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavReferences, NavResult{})
	h.key(t, 'g')
	h.key(t, 'r')
	h.settle(t)

	require.Len(t, h.toasts, 1)
	assert.Equal(t, "no references found", h.toasts[0])
}

func TestNavErrorToastsWithKind(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavDefinition, NavResult{Err: errTestBoom})
	h.key(t, 'g')
	h.key(t, 'd')
	h.settle(t)

	require.Len(t, h.toasts, 1)
	assert.Contains(t, h.toasts[0], "definition")
	assert.Contains(t, h.toasts[0], "boom")
}

func TestStaleNavResultIsDropped(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavDefinition, NavResult{
		Sites: []Site{{Path: h.absJoin("a.go"), Line: 4}},
	})
	h.key(t, 'g')
	h.key(t, 'd')

	// The reader moves on while the query is in flight; the late answer is
	// stale by token and must not yank the reader back.
	h.pane.OpenAt("widget/widget.go", 1)
	h.pane.drainNav()

	assert.Contains(t, h.pane.abs, "widget.go", "the stale answer must not yank the reader back")
	assert.Empty(t, h.toasts)
	assert.False(t, h.pane.sites.Open)
}

func TestNewerNavTokenSupersedesOldResult(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavDefinition, NavResult{
		Sites: []Site{{Path: h.absJoin("widget/widget.go"), Line: 4}},
	})
	h.nav.setResponse(NavReferences, NavResult{Sites: []Site{
		{Path: h.absJoin("a.go"), Line: 4},
		{Path: h.absJoin("widget/widget.go"), Line: 4},
	}})
	h.key(t, 'g')
	h.key(t, 'd') // request 1 goes stale the moment request 2 is made
	h.key(t, 'g')
	h.key(t, 'r') // request 2
	h.settle(t)

	// Whatever order the goroutines land in, the definition answer is stale by
	// token and the references answer wins the inbox.
	assert.Contains(t, h.pane.abs, "a.go", "the stale definition answer must not jump")
	assert.True(t, h.pane.sites.Open, "the references answer opens its list")
	assert.Len(t, h.pane.sites.Items, 2)
}

var errTestBoom = errors.New("boom")

func TestNavWithoutAdapterToasts(t *testing.T) {
	h := newHarness(t, navFiles())
	h.pane.nav = nil
	h.pane.OpenAt("a.go", 4)

	h.key(t, 'g')
	h.key(t, 'd')

	assert.Empty(t, h.nav.requests())
	require.Len(t, h.toasts, 1)
	assert.Equal(t, "code navigation unavailable", h.toasts[0])
}

func TestNavWithoutSymbolUnderCaretToasts(t *testing.T) {
	h := newHarness(t, navFiles())
	h.pane.OpenAt("a.go", 2) // blank line

	h.key(t, 'g')
	h.key(t, 'd')

	assert.Empty(t, h.nav.requests())
	require.Len(t, h.toasts, 1)
	assert.Equal(t, "no symbol under cursor", h.toasts[0])
}

func TestJumpBackWithoutMarkToasts(t *testing.T) {
	h := newHarness(t, navFiles())
	h.pane.OpenAt("a.go", 1)

	h.chord(t, 'o')

	require.Len(t, h.toasts, 1)
	assert.Contains(t, h.toasts[0], "back")
}

func TestNavPendingShowsInStatusRow(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.nav.setResponse(NavDefinition, NavResult{})
	h.key(t, 'g')
	h.key(t, 'd')

	assert.Contains(t, h.pane.status(), "definition")
	assert.Contains(t, h.pane.status(), "Reset")

	h.settle(t)
	assert.NotContains(t, h.pane.status(), "definition", "the pending marker clears with the answer")
}

func TestOpenAtInvalidatesPendingNav(t *testing.T) {
	h := newHarness(t, navFiles())
	putCaretOnReset(t, h)
	h.key(t, 'g')
	h.key(t, 'd')

	require.NotEqual(t, NavNone, h.pane.navKind)
	h.pane.OpenAt("a.go", 1)
	assert.Equal(t, NavNone, h.pane.navKind, "a file switch forgets the in-flight query")
	assert.False(t, h.pane.sites.Open)
}
