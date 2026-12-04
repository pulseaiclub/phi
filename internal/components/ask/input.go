package ask

import (
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/textfield"
)

// Input is a dumb single-line text panel. The caller owns submit/cancel policy;
// this component owns only text editing, masking and rendering.
type Input struct {
	Title       string
	Message     string
	Placeholder string
	Password    bool
	Field       textfield.Field
}

// SetDefault initializes the field before the panel is shown.
func (i *Input) SetDefault(value string) { i.Field.SetText(value) }

// Value returns the unmasked input.
func (i *Input) Value() string { return i.Field.Text() }

// HandleKey applies one editing key. enter or escape reports done; accept is
// false for escape. Other keys leave done false.
func (i *Input) HandleKey(e xui.KeyEvent) (done, accept bool) {
	if !e.Press {
		return false, false
	}
	switch e.Code {
	case xui.KeyEscape:
		return true, false
	case xui.KeyEnter:
		return true, true
	case xui.KeyLeft:
		i.Field.Move(-1)
	case xui.KeyRight:
		i.Field.Move(1)
	case xui.KeyHome:
		i.Field.Home()
	case xui.KeyEnd:
		i.Field.End()
	case xui.KeyBackspace:
		i.Field.DeleteBefore()
	case xui.KeyDelete:
		i.Field.DeleteAt()
	case xui.KeyRune:
		if e.Mods.Has(xui.ModCtrl) || e.Mods.Has(xui.ModAlt) {
			return false, false
		}
		i.Field.Insert(string(e.Rune))
	}
	return false, false
}

// Draw renders the title, optional message and input field. The returned
// surface fills the requested panel size.
func (i *Input) Draw(th components.Theme, width, height int, method xui.WidthMethod) components.Surface {
	if width <= 0 {
		width = 80
	}
	if height < 6 {
		height = 8
	}
	innerW := max(width-3, 1)
	var body []components.RichLine
	add := func(text string, style xui.Style) {
		body = append(body, components.WrapSpans([]components.Span{{Text: text, Style: style}}, innerW, method)...)
	}
	title := i.Title
	if title == "" {
		title = "Input"
	}
	add(title, xui.Style{Bold: true, Fg: th.TitleOrForeground().Fg})
	if i.Message != "" {
		for line := range strings.SplitSeq(i.Message, "\n") {
			add(line, th.Foreground)
		}
	}
	body = append(body, components.RichLine{})
	value := i.Value()
	if i.Password {
		value = strings.Repeat("•", len([]rune(value)))
	}
	if value == "" {
		value = i.Placeholder
		add(value, th.Muted)
	} else {
		add(value, th.Foreground)
	}
	body = append(
		body,
		components.WrapSpans(
			[]components.Span{{Text: chrome.AskHint("enter", "submit", "esc/cancel"), Style: th.Muted}},
			innerW,
			method,
		)...)
	return chrome.AskPanel(body, width, height, chrome.DecisionPrimary(th), method)
}
