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
	require.Contains(t, txt, "├──")
	require.Contains(t, txt, "╰──")
	require.Contains(t, txt, "read")
	require.Contains(t, txt, "bash")
	require.Contains(t, txt, "Findings")
	require.Contains(t, txt, "fixed")
	require.NotContains(t, txt, `"job_id"`)
	require.NotContains(t, txt, `"summary"`)
}

// With HideName the role is a green badge and the label keeps its own style.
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
	require.Contains(t, txt, " Explore  find auth")
	require.NotContains(t, txt, "explore:")
	require.NotContains(t, txt, "agent_spawn")
	require.NotContains(t, a.CopyText(), "agent_spawn")
	assert.Equal(t, "explore: find auth", a.CopyText())

	badge := s.Buffer[2:11]
	// Literal values, not shade()/tint() calls: an expectation derived with
	// the function under test still passes if the badge stops being shaded.
	// DarkTheme success #7dc3a0, halved / tinted 0.4 toward white.
	wantBg := xui.RGBColor(0x3e, 0x61, 0x50)
	wantFg := xui.RGBColor(0xb1, 0xdb, 0xc6)
	for i, cell := range badge {
		assert.Equal(t, wantBg, cell.Style.Bg, "badge cell %d", i)
		assert.Equal(t, wantFg, cell.Style.Fg, "badge cell %d", i)
	}
	label := s.Buffer[12]
	assert.Equal(t, th.IdentityOrSuccess(), label.Style)
	assert.Empty(t, label.Style.Bg.Kind)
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
