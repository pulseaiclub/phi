// Package footer draws the bottom row with an optional update hint on the
// right. The composer's status and token
// readout is not a footer: it belongs to the composer frame (composer.Status).
package footer

import (
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
)

// FooterChrome only owns drawing configuration. Runtime status is assembled by
// the editor from controller and transcript state and passed to Draw.
type FooterChrome struct {
	theme components.Theme
}

// State contains the ambient text rendered on the bottom row.
type State struct {
	UpdateHint string
}

// NewFooterChrome builds footer drawing configuration.
func NewFooterChrome(theme components.Theme) *FooterChrome {
	return &FooterChrome{theme: theme}
}

// SetTheme updates footer drawing styles.
func (f *FooterChrome) SetTheme(th components.Theme) {
	f.theme = th
}

// Draw renders the bottom row.
func (f *FooterChrome) Draw(ctx components.DrawContext, width int, state State) components.Surface {
	footer := components.NewSurface(width, 1, nil)
	x := 1
	hint := strings.TrimSpace(state.UpdateHint)
	if hint != "" {
		hw := xui.StringWidth(hint, ctx.Method)
		hx := width - hw - 1
		hx = max(hx, x+2)
		if hx+hw <= width {
			st := f.theme.TitleOrForeground()
			st.Bold = false
			footer.Print(hx, 0, hint, st, ctx.Method)
		}
	}
	return footer
}
