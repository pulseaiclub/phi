package listrows

import (
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/listpicker"
)

const replyModeColumn = 30

// ReplyConfig returns chrome copy and column sizing for the reply-mode picker.
func ReplyConfig() listpicker.ShowConfig {
	return listpicker.ShowConfig{
		Title:        "Reply modes",
		FilterHint:   "filter reply modes…",
		Empty:        "No reply modes",
		EmptyFilter:  "No reply modes match %q",
		Hint:         chrome.ListHint("select"),
		PrimaryWidth: replyModeColumn,
	}
}

// ReplyItems maps reply modes into generic list rows.
func ReplyItems(active string) []listpicker.Item {
	modes := []struct {
		id     string
		detail string
	}{
		{id: "standard", detail: "Use the default reply behavior"},
		{id: "brief", detail: "Keep replies short and direct"},
		{id: "detailed", detail: "Explain reasoning and relevant trade-offs"},
		{id: "critical", detail: "Call out risks, edge cases, and assumptions"},
	}
	items := make([]listpicker.Item, 0, len(modes))
	for _, mode := range modes {
		items = append(items, listpicker.Item{
			ID:      mode.id,
			Primary: mode.id,
			Detail:  mode.detail,
			Current: mode.id == active,
		})
	}
	return items
}
