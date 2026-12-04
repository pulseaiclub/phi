package composer

import (
	"fmt"
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/layout"
	"github.com/pulseaiclub/phi/internal/session"
)

// Status is the run-state read model the composer's bottom-left slot renders:
// the activity line while a turn runs, the token/context readout when idle.
//
// The inputs come from two upstream owners and are read-only here — the sentence
// itself is controller.ActivityHandler.Label, the counts are session.TokenUsage —
// so the composer never restates either. Only the escalation rule below is the
// frame's own: it decides how loud the context readout gets, which is a display
// policy, not the compaction rule (compaction keeps a token headroom, see
// session/compaction.ShouldCompact).
type Status struct {
	// Activity is the activity line to show; empty means idle.
	Activity string
	// Animate lights the activity text cell by cell through Spinner.
	Animate bool
	// Spinner animates the activity text; nil leaves it flat.
	Spinner FlowSpinner
	// Usage is the newest reported token usage in the session.
	Usage session.TokenUsage
	// Window is the effective context window in tokens; zero hides the fill.
	Window int
}

// FlowSpinner lights the cells of a message in sequence (status.Spinner).
type FlowSpinner interface {
	ForEachFlowCell(string, func(string, bool))
}

// SetStatus renders s into the composer's bottom-left slot. An empty readout
// clears the slot rather than leaving a stale label behind.
func (c *ComposerPane) SetStatus(s Status) {
	label := s.Label(c.theme)
	if !label.Visible() {
		c.Chat.BottomLeftLabel = layout.BorderLabel{}
		return
	}
	c.Chat.BottomLeftLabel = label
}

// Label derives the ambient bottom-left label: activity while a turn runs,
// otherwise usage, with the context fill escalating alone under pressure.
func (s Status) Label(th components.Theme) layout.BorderLabel {
	if s.Activity != "" {
		return s.activityLabel(th)
	}
	return s.usageLabel(th)
}

func (s Status) activityLabel(th components.Theme) layout.BorderLabel {
	dim := chrome.AmbientLabel(th)
	if !s.Animate || s.Spinner == nil {
		return layout.BorderLabel{Text: s.Activity, Style: dim}
	}
	on := th.Foreground
	spans := make([]layout.BorderSpan, 0, len(s.Activity)+1)
	s.Spinner.ForEachFlowCell(s.Activity, func(ch string, lit bool) {
		st := dim
		if lit {
			st = on
		}
		spans = append(spans, layout.BorderSpan{Text: ch, Style: st})
	})
	return layout.BorderLabel{Spans: spans}
}

func (s Status) usageLabel(th components.Theme) layout.BorderLabel {
	stats := formatUsageStats(s.Usage)
	ctx := formatContextLabel(s.Usage, s.Window)
	ambient := chrome.AmbientLabel(th)
	if stats == "" && ctx == "" {
		return layout.BorderLabel{}
	}
	if ctx == "" {
		return layout.BorderLabel{Text: stats, Style: ambient}
	}
	pressure := s.contextPressureStyle(th)
	if stats == "" {
		return layout.BorderLabel{Text: ctx, Style: pressure}
	}
	if s.fillLevel() <= contextFillRecommend {
		return layout.BorderLabel{Text: joinParts(stats, ctx), Style: ambient}
	}
	return layout.BorderLabel{Spans: []layout.BorderSpan{
		{Text: stats + " ", Style: ambient},
		{Text: ctx, Style: pressure},
	}}
}

// formatUsageStats builds "↑1.2k ↓800 C900 W200 Σ3.0k" (empty when unknown).
// The buckets are disjoint copies of the provider's: ↑ is the input that missed
// the cache, C and W are the cache traffic, Σ their sum (or the reported total).
func formatUsageStats(usage session.TokenUsage) string {
	if !usage.Reported() {
		return ""
	}
	parts := make([]string, 0, 5)
	if usage.PromptTokens > 0 {
		parts = append(parts, "↑"+components.FormatTokens(usage.PromptTokens))
	}
	if usage.CompletionTokens > 0 {
		parts = append(parts, "↓"+components.FormatTokens(usage.CompletionTokens))
	}
	if usage.CachedTokens > 0 {
		parts = append(parts, "C"+components.FormatTokens(usage.CachedTokens))
	}
	if usage.CacheWriteTokens > 0 {
		parts = append(parts, "W"+components.FormatTokens(usage.CacheWriteTokens))
	}
	total := usage.ContextTokens()
	if total > 0 {
		parts = append(parts, "Σ"+components.FormatTokens(total))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ")
}

// formatContextLabel builds a "4%/128k" fill label (empty when unknown).
func formatContextLabel(usage session.TokenUsage, window int) string {
	if window <= 0 {
		return ""
	}
	used := usage.ContextTokens()
	if used <= 0 {
		return ""
	}
	pct := min(max(int(fillRatio(used, window)*100), 0), 100)
	if window >= 1000 {
		return fmt.Sprintf("%d%%/%s", pct, components.FormatTokens(window))
	}
	return fmt.Sprintf("%d%%", pct)
}

func joinParts(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

// contextFillLevel ranks context-window pressure for the readout.
type contextFillLevel int

const (
	contextFillOK contextFillLevel = iota
	contextFillRecommend
	contextFillWarning
	contextFillDanger
)

func fillRatio(used, window int) float64 {
	if window <= 0 || used <= 0 {
		return 0
	}
	return float64(used) / float64(window)
}

func (s Status) fillLevel() contextFillLevel {
	// Tiers scale with the window: very large windows tolerate higher fills,
	// because the same percentage leaves them more absolute headroom.
	var recommend, warning, danger float64
	switch {
	case s.Window >= 900000:
		recommend, warning, danger = 0.2, 0.8, 0.9
	case s.Window >= 400000:
		recommend, warning, danger = 0.7, 0.8, 0.9
	default:
		recommend, warning, danger = 0.8, 0.9, 0.95
	}
	ratio := fillRatio(s.Usage.ContextTokens(), s.Window)
	switch {
	case ratio >= danger:
		return contextFillDanger
	case ratio >= warning:
		return contextFillWarning
	case ratio >= recommend:
		return contextFillRecommend
	default:
		return contextFillOK
	}
}

// contextPressureStyle colors only the context-fill fragment under pressure.
// At rest it matches AmbientLabel so usage stats never shout ToolName cyan.
func (s Status) contextPressureStyle(th components.Theme) xui.Style {
	switch s.fillLevel() {
	case contextFillDanger:
		return th.Destructive
	case contextFillWarning:
		return th.Warning
	default:
		return chrome.AmbientLabel(th)
	}
}
