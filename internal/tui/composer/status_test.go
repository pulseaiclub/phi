package composer

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/status"
	"github.com/pulseaiclub/phi/internal/session"
)

func TestStatusLabelUsesSnapshotUsage(t *testing.T) {
	th := components.DefaultTheme()
	label := Status{
		Usage:  session.TokenUsage{PromptTokens: 1200, CompletionTokens: 800, TotalTokens: 2000},
		Window: 128000,
	}.Label(th)
	assert.Contains(t, label.Text, "↑1.2k")
	assert.Contains(t, label.Text, "↓800")

	cleared := Status{Window: 128000}.Label(th)
	assert.False(t, cleared.Visible())
}

// Activity replaces the usage readout, and the spinner lights it cell by cell.
func TestStatusLabelSwapsActivityAndUsage(t *testing.T) {
	th := components.DefaultTheme()
	spin := status.NewSpinner(th.ToolName)
	label := Status{
		Activity: "Generating…",
		Animate:  true,
		Spinner:  spin,
		Usage:    session.TokenUsage{PromptTokens: 1200, CompletionTokens: 800, TotalTokens: 2000},
		Window:   128000,
	}.Label(th)
	assert.Empty(t, label.Text)
	require.NotEmpty(t, label.Spans)
	var joined strings.Builder
	for _, sp := range label.Spans {
		joined.WriteString(sp.Text)
	}
	assert.Equal(t, "Generating…", joined.String())

	idle := Status{
		Usage:  session.TokenUsage{PromptTokens: 1200, CompletionTokens: 800, TotalTokens: 2000},
		Window: 128000,
	}.Label(th)
	assert.Contains(t, idle.Text, "↑1.2k")
	assert.Empty(t, idle.Spans)
}

// Without a spinner the activity line still paints, as one flat run.
func TestStatusLabelActivityWithoutSpinner(t *testing.T) {
	th := components.DefaultTheme()
	label := Status{Activity: "Waiting for approval…"}.Label(th)
	assert.Equal(t, "Waiting for approval…", label.Text)
	assert.Equal(t, chrome.AmbientLabel(th), label.Style)
}

func TestFormatContextLabel(t *testing.T) {
	u := session.TokenUsage{PromptTokens: 5120, TotalTokens: 6000}
	require.Equal(t, "4%/128k", formatContextLabel(u, 128000))
	require.Empty(t, formatContextLabel(session.TokenUsage{}, 128000), "empty usage should hide label")
	require.Empty(t, formatContextLabel(u, 0), "zero window should hide label")
}

// A cache-heavy turn is mostly cache reads, so the fill must count the whole
// context (total, or the bucket sum) and not collapse to 0% of a 1M window.
func TestFormatContextLabelCountsCachedPrompt(t *testing.T) {
	// Gross prompt 35272 of which 33792 came from cache.
	u := session.TokenUsage{
		PromptTokens: 1480, CachedTokens: 33792, CompletionTokens: 1789, TotalTokens: 37061,
	}
	require.Equal(t, "3%/1.0M", formatContextLabel(u, 1_000_000))

	// Same turn without a provider total: the buckets still size the window.
	noTotal := session.TokenUsage{PromptTokens: 1480, CachedTokens: 33792, CompletionTokens: 1789}
	require.Equal(t, "3%/1.0M", formatContextLabel(noTotal, 1_000_000))
}

func TestFormatUsageStats(t *testing.T) {
	got := formatUsageStats(session.TokenUsage{
		PromptTokens:     1200,
		CompletionTokens: 800,
		TotalTokens:      2000,
	})
	require.Equal(t, "↑1.2k ↓800 Σ2.0k", got)

	// Cache traffic is disjoint from ↑: the buckets sum to the total.
	got = formatUsageStats(session.TokenUsage{
		PromptTokens:     1200,
		CompletionTokens: 800,
		CachedTokens:     900,
		CacheWriteTokens: 100,
		TotalTokens:      3000,
	})
	require.Equal(t, "↑1.2k ↓800 C900 W100 Σ3.0k", got)

	// No reported total: Σ falls back to the bucket sum.
	got = formatUsageStats(session.TokenUsage{
		PromptTokens: 1200, CompletionTokens: 800, CachedTokens: 900,
	})
	require.Equal(t, "↑1.2k ↓800 C900 Σ2.9k", got)
}

func TestJoinParts(t *testing.T) {
	require.Equal(t, "↑1.2k Σ2.0k 4%/128k", joinParts("↑1.2k Σ2.0k", "4%/128k"))
	require.Equal(t, "4%/128k", joinParts("", "4%/128k"))
	require.Equal(t, "↑1.2k", joinParts("↑1.2k", ""))
	require.Empty(t, joinParts("", ""))
}

func TestStatusLabelAmbient(t *testing.T) {
	th := components.DefaultTheme()
	label := Status{
		Usage:  session.TokenUsage{PromptTokens: 1200, CompletionTokens: 800, TotalTokens: 2000},
		Window: 128000,
	}.Label(th)
	assert.Equal(t, chrome.AmbientLabel(th), label.Style)
	assert.Contains(t, label.Text, "↑1.2k")
	assert.Contains(t, label.Text, "%/128k")
	assert.Empty(t, label.Spans)
}

// Pressure escalates the context fragment alone; the token stats stay ambient.
func TestStatusLabelPressureEscalatesContextOnly(t *testing.T) {
	th := components.DefaultTheme()
	// 95% of 100k → danger tier on the default window thresholds.
	label := Status{
		Usage:  session.TokenUsage{PromptTokens: 95000, TotalTokens: 95000},
		Window: 100000,
	}.Label(th)
	require.NotEmpty(t, label.Spans)
	assert.Equal(t, chrome.AmbientLabel(th), label.Spans[0].Style)
	assert.Equal(t, th.Destructive, label.Spans[1].Style)
	assert.Contains(t, label.Spans[1].Text, "%")
}

// A window that tolerates 95% (1M) must not shout at 30%: the tiers scale.
func TestStatusLabelLargeWindowToleratesHigherFill(t *testing.T) {
	th := components.DefaultTheme()
	label := Status{
		Usage:  session.TokenUsage{PromptTokens: 300000, TotalTokens: 300000},
		Window: 1_000_000,
	}.Label(th)
	assert.Empty(t, label.Spans, "30% of a 1M window stays ambient")
	assert.Equal(t, chrome.AmbientLabel(th), label.Style)
}
