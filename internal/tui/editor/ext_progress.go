package editor

import (
	"fmt"
	"sort"
	"strings"

	ext "github.com/pulseaiclub/phi/ext/go"
)

func formatExtProgress(progress map[string]ext.ProgressRequest) string {
	keys := make([]string, 0, len(progress))
	for key := range progress {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		item := progress[key]
		label := strings.TrimSpace(item.Label)
		if label == "" {
			label = key
		}
		if item.Total > 0 {
			label = fmt.Sprintf("%s %d/%d", label, item.Current, item.Total)
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, " · ")
}
