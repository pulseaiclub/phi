package block

import (
	"testing"

	"github.com/pulseaiclub/xui"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/status"
)

func TestAgentBlockRendersTreeAndMarkdown(t *testing.T) {
	a := &AgentBlock{
		Name:   "agent_spawn",
		Detail: "find bug",
		Status: status.ToolDone,
		Children: []ChildTool{
			{Name: "read", Detail: "a.go", Status: status.ToolDone},
			{Name: "bash", Detail: "go test", Status: status.ToolError},
		},
		Summary:  "## Findings\n\n- fixed",
		Expanded: true,
		Theme:    components.DefaultTheme(),
	}
	s := a.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 40}})
	txt := components.SurfaceText(s)
	require.Contains(t, txt, "agent_spawn")
	require.Contains(t, txt, "find bug")
	require.Contains(t, txt, "├─ ")
	require.Contains(t, txt, "╰─ ")
	require.Contains(t, txt, "read")
	require.Contains(t, txt, "bash")
	require.Contains(t, txt, "Findings")
	require.Contains(t, txt, "fixed")
	require.NotContains(t, txt, `"job_id"`)
	require.NotContains(t, txt, `"summary"`)
}

// With HideName the title reads "label ⟨role⟩": the label keeps its identity
// style and the role trails as a quiet tag — no filled pill behind it.
func TestAgentBlockHideName(t *testing.T) {
	th := components.DefaultTheme()
	a := &AgentBlock{
		Name:     "agent_spawn",
		Detail:   "explore: find auth",
		HideName: true,
		Status:   status.ToolDone,
		Theme:    th,
	}
	s := a.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 5}})
	txt := components.SurfaceText(s)
	require.Contains(t, txt, "find auth ⟨explore⟩")
	require.NotContains(t, txt, "explore:")
	require.NotContains(t, txt, "agent_spawn")
	require.NotContains(t, a.CopyText(), "agent_spawn")
	assert.Equal(t, "explore: find auth", a.CopyText())

	// "✓ " then the label; the ⟨explore⟩ tag is muted, with no pill behind
	// either span.
	label := s.Buffer[2]
	assert.Equal(t, th.IdentityOrSuccess(), label.Style)
	tag := s.Buffer[12]
	assert.Equal(t, th.Muted, tag.Style)
	assert.Empty(t, label.Style.Bg.Kind)
	assert.Empty(t, tag.Style.Bg.Kind)
}

// A running spawn card carries a live tool count; a finished one drops it
// because the full tree is right below.
func TestAgentBlockRunningToolCount(t *testing.T) {
	th := components.DefaultTheme()
	mk := func(st status.ToolStatus) *AgentBlock {
		return &AgentBlock{
			Name: "agent_spawn", Detail: "explore: find auth", HideName: true,
			Status: st, Expanded: true, Theme: th,
			Children: []ChildTool{
				{Name: "read", Detail: "a.go", Status: status.ToolDone},
				{Name: "grep", Detail: "tokens", Status: status.ToolRunning},
			},
		}
	}
	run := mk(status.ToolRunning)
	run.Spinner = status.NewSpinner(th.ToolName)
	s := run.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 5}})
	require.Contains(t, components.SurfaceText(s), "find auth ⟨explore⟩ · 2 tools")

	done := mk(status.ToolDone)
	s = done.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 5}})
	require.Contains(t, components.SurfaceText(s), "find auth ⟨explore⟩")
	require.NotContains(t, components.SurfaceText(s), "tools")
}

// agent_wait keeps its name; the mirrored job label reads secondary, not as a
// second bold identity next to the spawn card's.
func TestAgentBlockWaitLabelIsSecondary(t *testing.T) {
	th := components.DefaultTheme()
	a := &AgentBlock{
		Name:   "agent_wait",
		Detail: "explore: find auth",
		Status: status.ToolDone,
		Theme:  th,
	}
	s := a.Draw(components.DrawContext{Max: components.Size{Width: 80, Height: 5}})
	require.Contains(t, components.SurfaceText(s), "agent_wait explore: find auth")
	assert.Equal(t, th.Muted, s.Buffer[13].Style, "label after '✓ agent_wait' is muted")
}

func TestAgentBlockSummaryCacheTransitions(t *testing.T) {
	a := &AgentBlock{
		Name: "agent_spawn", Summary: blockCacheMarkdown, Expanded: true, Status: status.ToolRunning,
		Children: []ChildTool{{Name: "read", Detail: "main.go", Status: status.ToolRunning}},
		Spinner:  status.NewSpinner(components.DefaultTheme().Foreground),
	}
	ctx := components.DrawContext{Max: components.Size{Width: 48}, Method: xui.WidthUnicode}
	a.Draw(ctx)
	steps := []struct {
		name   string
		change func()
	}{
		{"warm", func() {}},
		{"summary", func() { a.Summary += "\nNew findings 中文." }},
		{"theme", func() { a.Theme = components.DefaultTheme(); a.Theme.Foreground = a.Theme.Destructive }},
		{"default theme", func() { a.Theme = components.Theme{} }},
		{"narrow", func() { ctx.Max.Width = 13 }},
		{"method", func() { ctx.Method = xui.WidthMethod(1) }},
		{"fallback width", func() { ctx.Max.Width = 0 }},
		{"animation", func() { a.Spinner.Tick() }},
		{"status", func() { a.Status = status.ToolDone; a.Children[0].Status = status.ToolDone }},
		{"error", func() { a.Error = "failed" }},
		{"title", func() { a.Detail = "updated title"; a.HideName = true }},
		{"collapse", func() { a.Expanded = false }},
		{"expand", func() { a.Expanded = true }},
		{"empty", func() { a.Summary = " \n " }},
		{"restore", func() { a.Summary = blockCacheMarkdown }},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			step.change()
			fresh := &AgentBlock{
				Name: a.Name, Detail: a.Detail, HideName: a.HideName, Status: a.Status,
				Children: a.Children, Summary: a.Summary, Error: a.Error, Expanded: a.Expanded,
				Theme: a.Theme, Spinner: a.Spinner,
			}
			assertBlockCacheSurface(t, a, ctx, fresh.Draw(ctx))
			assert.Equal(t, fresh.titleH, a.titleH)
		})
	}
}

// BenchmarkAgentBlockDraw pins the per-spinner-frame cost: title and tree
// rebuild every tick, so the whole draw must stay cheap; only the markdown
// summary is memoised. The running mode is the one the transcript repaints
// while a sub-agent streams tool rows.
func BenchmarkAgentBlockDraw(b *testing.B) {
	th := components.DefaultTheme()
	a := &AgentBlock{
		Name: "agent_spawn", Detail: "explore: find auth", HideName: true,
		Status: status.ToolRunning, Expanded: true, Theme: th,
		Spinner: status.NewSpinner(th.ToolName),
		Children: []ChildTool{
			{Name: "read", Detail: "internal/theme.go", Status: status.ToolDone},
			{Name: "grep", Detail: "tokens", Status: status.ToolRunning},
			{Name: "bash", Detail: "go test ./internal/...", Status: status.ToolRunning},
		},
		Summary: blockCacheMarkdown,
	}
	ctx := components.DrawContext{Max: components.Size{Width: 80}, Method: xui.WidthUnicode}
	a.Draw(ctx)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.Spinner.Tick()
		a.Draw(ctx)
	}
}
