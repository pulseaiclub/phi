// Package specreview renders the decision panel for a saved spec draft.
package specreview

import (
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
)

// Panel shows the file the user can review outside the terminal.
type Panel struct {
	Title string
	Path  string
}

func (p Panel) PreferredHeight(width int, method xui.WidthMethod) int {
	body, actions := p.lines(components.Theme{}, width, method)
	return len(body) + len(actions) + 2
}

func (p Panel) Draw(th components.Theme, width, height int, method xui.WidthMethod) components.Surface {
	body, actions := p.lines(th, width, method)
	// Keep the keys visible even if the terminal is too short for all the copy.
	body = body[:min(len(body), max(0, height-2-len(actions)))]
	return chrome.AskPanel(append(body, actions...), width, height, chrome.ModalBorder(th), method)
}

func (p Panel) lines(th components.Theme, width int, method xui.WidthMethod) (body, actions []components.RichLine) {
	inner := width - 4
	if inner < 1 {
		return nil, nil
	}
	wrap := func(spans ...components.Span) {
		body = append(body, components.WrapSpans(spans, inner, method)...)
	}
	wrap(components.Span{Text: "SPEC DRAFT READY", Style: chrome.PanelTitle(th)})
	title := strings.Join(strings.Fields(p.Title), " ")
	wrap(components.Span{Text: "title: ", Style: th.Muted}, components.Span{
		Text: components.TruncateToWidthSuffix(title, max(1, inner-7), "…", method), Style: th.Foreground,
	})
	wrap(components.Span{Text: "saved: ", Style: th.Muted}, components.Span{Text: p.Path, Style: th.ToolName})
	body = append(body, nil)
	wrap(components.Span{Text: "Read-only draft. Approve to start implementation.", Style: th.Foreground})

	// Break between actions rather than separating a key from its label.
	var row components.RichLine
	used := 0
	sep := xui.StringWidth(chrome.Sep, method)
	for _, action := range []components.Span{
		{Text: "A approve", Style: th.Success},
		{Text: "R reject", Style: th.Warning},
		{Text: "E edit file", Style: th.Accent},
		{Text: "Esc keep draft", Style: th.ToolName},
	} {
		w := xui.StringWidth(action.Text, method)
		if used > 0 && used+sep+w > inner {
			actions = append(actions, row)
			row, used = nil, 0
		}
		if used > 0 {
			row = append(row, components.Span{Text: chrome.Sep, Style: th.Muted})
			used += sep
		}
		action.Text = components.TruncateToWidthSuffix(action.Text, inner, "…", method)
		row = append(row, action)
		used += w
	}
	return body, append(actions, row)
}
