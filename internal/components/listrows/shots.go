package listrows

import (
	"strings"

	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/listpicker"
	"github.com/pulseaiclub/phi/internal/shots"
)

// ShotConfig returns chrome copy for the shots picker.
func ShotConfig() listpicker.ShowConfig {
	return listpicker.ShowConfig{
		Title:       "Shots",
		FilterHint:  "filter shots…",
		Empty:       "No shots found",
		EmptyFilter: "No shots match %q",
		Hint:        chrome.ListHint("insert"),
	}
}

// ShotItems maps loaded shots into generic list rows.
func ShotItems(list []shots.Shot) []listpicker.Item {
	out := make([]listpicker.Item, 0, len(list))
	for _, shot := range list {
		detail := shot.Description
		if detail == "" {
			detail = strings.Join(strings.Fields(shot.Prompt), " ")
		}
		out = append(out, listpicker.Item{
			ID:       shot.Name,
			Primary:  shot.Name,
			Detail:   detail,
			Keywords: shot.Name + " " + shot.Description + " " + shot.Prompt,
		})
	}
	return out
}
