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
	assert.Contains(t, text, "Agents")
	assert.Contains(t, text, "no sub-agents")
	assert.Contains(t, text, "Explore", "the three role boxes always render")
	assert.Contains(t, text, "Worker")
	assert.Contains(t, text, "Review")
	assert.Contains(t, text, "no agents")
	assert.Contains(t, text, "spawn agents with agent_spawn")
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
	assert.Contains(t, text, "1 running", "title row totals")
	assert.Contains(t, text, "1 done")
	assert.Contains(t, text, "explore: find auth", "selected agent on the middle border")
	assert.Contains(t, text, "grep", "middle column tool rows")
	assert.Contains(t, text, "auth")
	assert.Contains(t, text, "patched login flow", "results column")
	assert.Contains(t, text, "1/2 done", "results column badge")
	assert.Contains(t, text, "agent 1/2", "status row position")
}

// The board order walks the roles in sequence: the selection lands on the
// first explore agent even when a worker was spawned first.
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

	p.setSel(2) // board position 2 = the review agent
	assert.Equal(t, "j3", entries[p.sel].JobID)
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
	for i := range 40 {
		entry.Tools = append(
			entry.Tools,
			block.ChildTool{Name: "read", Detail: strings.Repeat("f", 1), Status: status.ToolDone},
		)
		_ = i
	}
	drawBoard(t, p, 120, 16, []AgentEntry{entry})
	require.Greater(t, p.toolScroll, 0, "a full log sticks to the bottom")

	ctx := &components.EventContext{}
	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyPageUp, Press: true})
	require.False(t, p.follow, "PageUp releases the follow pin")
	require.Less(t, p.toolScroll, p.toolLines()-1)

	p.Handle(ctx, xui.KeyEvent{Code: xui.KeyDown, Press: true})
	assert.True(t, p.follow, "moving the selection re-pins the log")
}
