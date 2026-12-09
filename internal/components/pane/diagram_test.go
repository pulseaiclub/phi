package pane

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
)

const diagramFlow = "flowchart TD\n  A[Agent] --> B[Executor]\n"

// chain is a flowchart of n edges between named boxes, in the given direction.
func chain(dir string, n int, box bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "flowchart %s\n", dir)
	for i := range n {
		if box {
			fmt.Fprintf(&b, "  n%d[Node%d] --> n%d[Node%d]\n", i, i, i+1, i+1)
		} else {
			fmt.Fprintf(&b, "  n%d --> n%d\n", i, i+1)
		}
	}
	return b.String()
}

func drawDiagram(p *Diagram, w, h int) components.Surface {
	return p.Draw(components.DrawContext{Max: components.Size{Width: w, Height: h}, Method: xui.WidthUnicode})
}

func diagramKey(p *Diagram, r rune) {
	p.Handle(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: r})
}

func diagramCode(p *Diagram, code xui.KeyCode) {
	p.Handle(&components.EventContext{}, xui.KeyEvent{Press: true, Code: code})
}

func TestDiagramPaneDrawsArtThenSource(t *testing.T) {
	var copied []string
	var toasts []string
	var toastOK []bool
	var failCopy bool
	p := NewDiagram(
		components.DefaultTheme(),
		t.TempDir(),
		func(s string) bool { copied = append(copied, s); return !failCopy },
		func(msg string, ok bool) { toasts = append(toasts, msg); toastOK = append(toastOK, ok) },
	)
	require.False(t, p.Active())
	p.Open("wiring", diagramFlow)
	require.True(t, p.Active())

	s := drawDiagram(p, 90, 20)
	text := components.SurfaceText(s)
	assert.Contains(t, text, "draw · wiring")
	assert.Contains(t, text, "┌", "the drawing is on screen")
	assert.Contains(t, text, "Agent")
	assert.NotContains(t, text, "-->", "not the source")
	assert.Contains(t, text, "flowchart · ", "status names the type and size")
	assert.Contains(t, text, "<s> SOURCE")
	assert.Nil(t, s.Cursor, "no caret over a drawing")
	// No gutter: the first drawing row starts at column 0.
	assert.True(t, strings.HasPrefix(strings.Split(text, "\n")[1], "┌"), "row 1 starts at column 0: %q",
		strings.Split(text, "\n")[1])

	diagramKey(p, 's')
	text = components.SurfaceText(drawDiagram(p, 90, 20))
	assert.Contains(t, text, "-->", "the source is on screen")
	assert.Contains(t, text, "mermaid source · 2 lines")
	assert.NotContains(t, text, "┌")

	diagramKey(p, 's')
	assert.Contains(t, components.SurfaceText(drawDiagram(p, 90, 20)), "┌", "back to the drawing")

	diagramKey(p, 'c')
	require.Equal(t, []string{diagramFlow}, copied)
	require.Len(t, toastOK, 1)
	assert.Equal(t, "copied source", toasts[0])
	assert.True(t, toastOK[0], "a successful copy toasts in the success tone")

	// A failed clipboard write must say so, in the failure tone.
	failCopy = true
	diagramKey(p, 'c')
	require.Len(t, toastOK, 2)
	assert.Equal(t, "copy failed", toasts[1])
	assert.False(t, toastOK[1])

	diagramCode(p, xui.KeyEscape)
	assert.False(t, p.Active())
	p.Open("wiring", diagramFlow)
	diagramKey(p, 'q')
	assert.False(t, p.Active())
}

func TestDiagramPaneUndrawableSourceShowsReason(t *testing.T) {
	p := NewDiagram(components.DefaultTheme(), t.TempDir(), nil, nil)
	p.Open("x", "not a diagram")
	text := components.SurfaceText(drawDiagram(p, 90, 20))
	assert.Contains(t, text, "not a diagram", "falls back to the source")
	assert.Contains(t, text, "Unknown diagram type 'not'.", "the reason sits above the source")
	assert.NotContains(t, text, "Supported types", "without the advice list")
	assert.Contains(t, text, "cannot draw", "and the status row says so")
	diagramKey(p, 's')
	assert.Contains(t, components.SurfaceText(drawDiagram(p, 90, 20)), "Unknown diagram type",
		"toggling back cannot draw what was never drawable")
}

func TestDiagramPaneScrollAndPan(t *testing.T) {
	p := NewDiagram(components.DefaultTheme(), t.TempDir(), nil, nil)
	p.Open("tall", chain("TD", 14, false))
	drawDiagram(p, 60, 10)
	require.Positive(t, p.maxScroll(), "the drawing is taller than the pane")

	p.scroll = 3
	diagramCode(p, xui.KeyDown)
	assert.Equal(t, 4, p.scroll)
	diagramCode(p, xui.KeyUp)
	assert.Equal(t, 3, p.scroll)
	diagramCode(p, xui.KeyUp)
	diagramCode(p, xui.KeyUp)
	diagramCode(p, xui.KeyUp)
	assert.Equal(t, 0, p.scroll, "clamped at the top")
	diagramKey(p, 'G')
	assert.Equal(t, p.maxScroll(), p.scroll, "G lands on the last screen")
	diagramKey(p, 'g')
	diagramKey(p, 'g')
	assert.Equal(t, 0, p.scroll, "gg returns to the top")
	// An interrupted gg is cancelled by the key in between, like gg in the
	// code viewer: g, j, g must scroll, not jump.
	p.scroll = 4
	diagramKey(p, 'g')
	diagramKey(p, 'j')
	diagramKey(p, 'g')
	assert.Equal(t, 5, p.scroll, "the j scrolled; the second g opened a new wait")
	diagramKey(p, 'g')
	diagramKey(p, 'g')
	assert.Equal(t, 0, p.scroll, "a fresh gg completes")
	diagramCode(p, xui.KeyPageDown)
	assert.Equal(t, p.viewH, p.scroll)
	p.Handle(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: 'u', Mods: xui.ModCtrl})
	assert.Equal(t, p.viewH/2, p.scroll, "ctrl-u scrolls half a page up")
	p.Handle(&components.EventContext{}, xui.KeyEvent{Press: true, Code: xui.KeyRune, Rune: 'd', Mods: xui.ModCtrl})
	assert.Equal(t, p.viewH, p.scroll, "ctrl-d scrolls half a page down")

	// The source view pans horizontally for a line wider than the pane.
	p.Open("wide", "flowchart LR\n  A[Node] --> B[Node] --> C[Node] --> D[Node] --> E[Node]\n")
	diagramKey(p, 's')
	drawDiagram(p, 30, 10)
	diagramKey(p, 'l')
	assert.Equal(t, 2, p.xScroll)
	diagramKey(p, '$')
	assert.Equal(t, p.maxPan(), p.xScroll)
	diagramKey(p, '0')
	assert.Equal(t, 0, p.xScroll)
	diagramCode(p, xui.KeyRight)
	assert.Equal(t, 2, p.xScroll)
	diagramCode(p, xui.KeyLeft)
	assert.Equal(t, 0, p.xScroll)
}

// A drawing too wide even for the fit is shown at its natural width, and
// panning reaches what a fit would have cut off.
func TestDiagramPanePansWhenTooWide(t *testing.T) {
	p := NewDiagram(components.DefaultTheme(), t.TempDir(), nil, nil)
	p.Open("wide", chain("LR", 12, true))
	drawDiagram(p, 60, 20)
	require.Positive(t, p.maxPan(), "the natural drawing is wider than the pane")
	assert.Contains(t, p.status(), "flowchart · ", "the status reports the natural size")

	diagramKey(p, '$')
	text := components.SurfaceText(drawDiagram(p, 60, 20))
	assert.Contains(t, text, "Node12", "panning right reaches the last node")
	assert.NotContains(t, text, "Node0", "and leaves the first node behind")
}

// OpenFile reads a Mermaid file: the drawing comes from disk, the title is
// the cwd-relative path, and a bad file opens the pane on its error.
func TestDiagramPaneOpenFile(t *testing.T) {
	cwd := t.TempDir()
	docs := filepath.Join(cwd, "docs")
	require.NoError(t, os.MkdirAll(docs, 0o750))
	arch := filepath.Join(docs, "arch.mmd")
	body := []byte("flowchart TD\n  A[Agent] --> B[Executor]\n")
	require.NoError(t, os.WriteFile(arch, body, 0o600))
	var copied []string
	p := NewDiagram(components.DefaultTheme(), cwd,
		func(s string) bool { copied = append(copied, s); return true },
		func(string, bool) {},
	)

	p.OpenFile("docs/arch.mmd")
	require.True(t, p.Active())
	text := components.SurfaceText(drawDiagram(p, 90, 20))
	assert.Contains(t, text, "draw · docs/arch.mmd", "the title is the cwd-relative path")
	assert.Contains(t, text, "┌")
	diagramKey(p, 'c')
	require.Equal(t, []string{"flowchart TD\n  A[Agent] --> B[Executor]"}, copied, "copy hands out the file's source")

	// Missing file: the pane stays open on the reason, with the usage line gone.
	p.OpenFile("docs/nope.mmd")
	require.True(t, p.Active())
	text = components.SurfaceText(drawDiagram(p, 90, 20))
	assert.Contains(t, text, "docs/nope.mmd: no such file")
	assert.NotContains(t, text, "usage:")
	diagramKey(p, 'c')
	assert.Len(t, copied, 1, "nothing to copy from a failed open")

	// A binary file is refused, not half-drawn.
	require.NoError(t, os.WriteFile(filepath.Join(cwd, "bin.mmd"), []byte("ok\x00binary"), 0o600))
	p.OpenFile("bin.mmd")
	text = components.SurfaceText(drawDiagram(p, 90, 20))
	assert.Contains(t, text, "bin.mmd looks binary")
}

func TestDiagramPaneRefitsOnResize(t *testing.T) {
	p := NewDiagram(components.DefaultTheme(), t.TempDir(), nil, nil)
	p.Open("wide", chain("LR", 4, true))
	drawDiagram(p, 120, 20)
	wide := p.maxW
	require.Positive(t, wide)
	require.Zero(t, p.maxPan(), "the natural drawing fits the wide pane")

	drawDiagram(p, 50, 20)
	assert.LessOrEqual(t, p.maxW, 48, "a narrower pane re-fits the drawing")
	assert.Less(t, p.maxW, wide)
	// Art is memoized: the same width does not re-render (art pointer stays).
	art := p.art
	drawDiagram(p, 50, 20)
	assert.Same(t, &art[0], &p.art[0])

	p.SetTheme(components.PinkTheme())
	drawDiagram(p, 50, 20)
	assert.NotSame(t, &art[0], &p.art[0], "a theme change re-draws")
	// The palette must survive rebuildArt and codeview: at a width where the
	// styled drawing fits, the arrowheads paint in the theme's identity hue,
	// not the row style under a new chrome.
	assert.Contains(t, bodyFgs(drawDiagram(p, 120, 20)), components.PinkTheme().Identity.Fg,
		"the drawing's own colors reach the surface")
}

// bodyFgs lists the foreground hues of the body rows, between the title and
// the status row.
func bodyFgs(surf components.Surface) []xui.Color {
	var fgs []xui.Color
	for y := 1; y < surf.Size.Height-1; y++ {
		for _, cell := range surf.Buffer[y*surf.Size.Width : (y+1)*surf.Size.Width] {
			if cell.Char != "" && cell.Char != " " {
				fgs = append(fgs, cell.Style.Fg)
			}
		}
	}
	return fgs
}
