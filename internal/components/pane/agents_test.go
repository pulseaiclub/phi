package pane

import (
	"strings"
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/block"
	"github.com/pulseaiclub/phi/internal/components/status"
)

func drawBoard(t *testing.T, p *Agents, w, h int, entries []AgentEntry) string {
	t.Helper()
	return components.SurfaceText(p.Draw(components.DrawContext{
		Max:    components.Size{Width: w, Height: h},
		Method: xui.WidthUnicode,
	}, entries))
}

func boardEntry(jobID, role, label string, st AgentState, tools ...block.ChildTool) AgentEntry {
	return AgentEntry{
		JobID:  jobID,
		Label:  label,
		Role:   role,
		State:  st,
		Tools:  tools,
		Result: "done work",
	}
}

func TestAgentsEmptyBoard(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	require.True(t, p.Active())

	text := drawBoard(t, p, 100, 24, nil)
	assert.Contains(t, text, "Explore", "the three role boxes always render")
	assert.Contains(t, text, "Worker")
	assert.Contains(t, text, "Review")
	assert.Contains(t, text, "no agents")
	assert.NotContains(t, text, "Agents", "no pane title row")
	assert.NotContains(t, text, "agent 1/1", "no selection position in the status row")
}

func TestAgentsBoardShowsAgentsToolsAndResults(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entries := []AgentEntry{
		boardEntry("j1", "explore", "explore: find auth", AgentRunning,
			block.ChildTool{Name: "grep", Detail: "auth", Status: status.ToolRunning}),
		boardEntry("j2", "worker", "worker: patch login", AgentDone),
	}
	entries[1].Result = "patched login flow"

	text := drawBoard(t, p, 120, 30, entries)
	assert.Contains(t, text, "explore: find auth", "selected agent on the middle border")
	assert.Contains(t, text, "grep", "middle column tool rows")
	assert.Contains(t, text, "auth")
	assert.Contains(t, text, "done work", "the selected agent's result")
	assert.NotContains(t, text, "patched login flow", "other agents' results stay hidden")
	assert.NotContains(t, text, "1/2 done", "no per-column done badge")
	assert.NotContains(t, text, "running\n", "no totals row above the columns")

	head, _, _ := strings.Cut(text, "\n")
	assert.NotContains(t, head, "running", "no live totals on a title row")
	assert.NotContains(t, head, "done", "no done count on a title row")
}

// The board order walks the roles in sequence: the selection lands on the
// first explore agent even when a worker was spawned first, and the middle
// column must show that agent, not the first-spawned one.
func TestAgentsSelectionGroupsByRole(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entries := []AgentEntry{
		boardEntry("j1", "worker", "worker: first spawn", AgentRunning),
		boardEntry("j2", "explore", "explore: second spawn", AgentRunning),
		boardEntry("j3", "review", "review: third spawn", AgentDone),
	}
	drawBoard(t, p, 120, 30, entries)
	require.Equal(t, 0, p.sel, "selection starts on the first explore agent")
	require.Equal(t, []int{1, 0, 2}, p.order, "board order: explore, worker, review")

	p.setSel(1) // board position 1 = the worker (spawned first)
	assert.Equal(t, 0, p.order[1], "board position 1 maps to the worker entry")

	text := drawBoard(t, p, 120, 30, entries)
	assert.Contains(t, text, "worker: first spawn", "the middle border follows the selection")
}

func TestAgentsNavigationClampsAndWrapsNothing(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entries := []AgentEntry{
		boardEntry("j1", "explore", "one", AgentRunning),
		boardEntry("j2", "worker", "two", AgentRunning),
	}
	drawBoard(t, p, 120, 30, entries)

	p.setSel(5)
	require.Equal(t, 1, p.sel, "selection clamps to the last agent")
	p.setSel(-3)
	require.Equal(t, 0, p.sel, "selection clamps to the first agent")
}

func TestAgentsKeysCloseAndMove(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entries := []AgentEntry{
		boardEntry("j1", "explore", "one", AgentRunning),
		boardEntry("j2", "explore", "two", AgentRunning),
	}
	drawBoard(t, p, 120, 30, entries)
	ctx := &components.EventContext{}

	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyDown, Press: true})
	require.Equal(t, 1, p.sel, "arrow moves the selection")

	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyRune, Rune: 'G', Press: true})
	require.Equal(t, 1, p.sel, "G parks on the last agent")

	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyEscape, Press: true})
	assert.False(t, p.Active(), "esc closes the board")

	p.Open()
	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyRune, Rune: 'q', Press: true})
	assert.False(t, p.Active(), "q closes the board")
}

func TestAgentsMiddleFollowsNewRowsUntilUserScrolls(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entry := boardEntry("j1", "explore", "one", AgentRunning)
	entry.Tools = make([]block.ChildTool, 0, 40)
	for range 40 {
		entry.Tools = append(
			entry.Tools,
			block.ChildTool{Name: "read", Detail: strings.Repeat("f", 1), Status: status.ToolDone},
		)
	}
	// A second agent gives the selection somewhere to move when it re-pins.
	idle := boardEntry("j2", "worker", "two", AgentDone)
	drawBoard(t, p, 120, 16, []AgentEntry{entry, idle})
	require.Positive(t, p.toolScroll, "a full log sticks to the bottom")

	ctx := &components.EventContext{}
	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyPageUp, Press: true})
	require.False(t, p.follow, "PageUp releases the follow pin")
	require.Less(t, p.toolScroll, p.toolMaxScroll())

	// The released pin must survive the next frame; only a real selection
	// change re-pins the log (Draw calls clampSel every frame).
	drawBoard(t, p, 120, 16, []AgentEntry{entry, idle})
	require.False(t, p.follow, "a frame must not re-pin the released log")

	// PageDown reaches the true bottom: the newest row visible.
	for range 20 {
		p.Handle(ctx, xui.KeyEvent{Code: xui.KeyPageDown, Press: true})
	}
	require.Equal(t, p.toolMaxScroll(), p.toolScroll)
	text := drawBoard(t, p, 120, 16, []AgentEntry{entry, idle})
	assert.Contains(t, text, "f", "the last tool row is on screen at max scroll")

	// A real selection move re-pins the log (and back again); the pin lands
	// on the newest row when the frame paints.
	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyDown, Press: true})
	require.True(t, p.follow, "moving the selection re-pins the log")
	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyUp, Press: true})
	drawBoard(t, p, 120, 16, []AgentEntry{entry, idle})
	require.Equal(t, p.toolMaxScroll(), p.toolScroll, "re-pin lands on the newest row")
}

// Regression: the role boxes stack vertically in the left column and the
// middle/results columns must fit inside the frame. SurfaceText concatenates
// children unclipped, so text-only assertions cannot catch a sideways layout.
func TestAgentsColumnsFitInFrame(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entries := []AgentEntry{
		boardEntry("j1", "explore", "explore: one", AgentRunning),
		boardEntry("j2", "worker", "worker: two", AgentDone),
		boardEntry("j3", "review", "review: three", AgentFailed),
	}
	surf := p.Draw(components.DrawContext{
		Max:    components.Size{Width: 120, Height: 30},
		Method: xui.WidthUnicode,
	}, entries)
	require.GreaterOrEqual(t, len(surf.Children), 5, "three role boxes + middle + results")
	for i, c := range surf.Children {
		require.LessOrEqual(t, c.Origin.X+c.Surface.Size.Width, surf.Size.Width, "child %d overflows the frame", i)
		require.LessOrEqual(
			t,
			c.Origin.Y+c.Surface.Size.Height,
			surf.Size.Height-1,
			"child %d covers the status row",
			i,
		)
	}
	require.Zero(t, surf.Children[0].Origin.X, "role boxes share the left edge")
	require.Greater(t, surf.Children[1].Origin.Y, surf.Children[0].Origin.Y, "role boxes stack downward")
	require.Equal(t, surf.Children[0].Surface.Size.Width, surf.Children[3].Origin.X, "middle column beside the stack")

	// The stack fills the column: the Review box's bottom border lines up
	// with the middle and results columns' bottom border.
	mid := surf.Children[3]
	stackBottom := surf.Children[2].Origin.Y + surf.Children[2].Surface.Size.Height
	require.Equal(t, mid.Origin.Y+mid.Surface.Size.Height, stackBottom, "role stack bottom aligns with the panels")
}

// The result column shows exactly one document — the selected agent's — and
// PgUp/PgDn scrolls it once the agent is terminal (before that, the keys
// scroll the live tool log).
func TestAgentsResultColumnShowsSelectedOnly(t *testing.T) {
	p := NewAgents(components.DefaultTheme())
	p.Open()
	entries := []AgentEntry{
		boardEntry("j1", "explore", "explore: done one", AgentDone),
		boardEntry("j2", "worker", "worker: failed two", AgentFailed),
		boardEntry("j3", "review", "review: running three", AgentRunning),
	}
	entries[0].Result = strings.Repeat("explore summary line\n", 60)
	entries[1].Error = "boom reason"
	entries[2].Result = ""
	drawBoard(t, p, 120, 30, entries) // selection starts on the explore agent
	ctx := &components.EventContext{}

	text := drawBoard(t, p, 120, 30, entries)
	assert.Contains(t, text, "explore summary line")
	assert.NotContains(t, text, "boom reason", "only the selected agent's result")

	// Failed agent: the error renders as the document.
	p.setSel(1)
	text = drawBoard(t, p, 120, 30, entries)
	assert.Contains(t, text, "boom reason")
	assert.NotContains(t, text, "explore summary text")

	// Running agent with no result yet: a status line, and the tool log owns
	// PgUp/PgDn again.
	p.setSel(2)
	text = drawBoard(t, p, 120, 30, entries)
	assert.Contains(t, text, "agent still running")
	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyPageUp, Press: true})
	assert.False(t, p.follow, "a running agent's PgUp still scrolls the tool log")

	// Back on the terminal agent: PgDn scrolls the result document, whose
	// wrapped length exceeds the viewport. selIdx resolves at Draw, so the
	// frame renders before the keypress, as it does live.
	p.setSel(0)
	drawBoard(t, p, 120, 30, entries)
	for range 3 {
		p.Handle(ctx, xui.KeyEvent{Code: xui.KeyPageDown, Press: true})
	}
	assert.Positive(t, p.resScroll, "terminal agents scroll their result")
}
