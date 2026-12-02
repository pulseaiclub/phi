package editor

import (
	"testing"

	"github.com/stretchr/testify/assert"

	ext "github.com/pulseaiclub/phi/ext/go"
	"github.com/pulseaiclub/phi/internal/tui/controller"
)

func TestEditorAppliesAndClearsProgress(t *testing.T) {
	e := &Editor{}
	first := ext.ProgressRequest{Key: "download", Label: "Download", Current: 1, Total: 3}
	second := ext.ProgressRequest{Key: "index", Label: "Indexing"}
	e.Update(controller.ExtProgressMsg{Progress: first})
	e.Update(controller.ExtProgressMsg{Progress: second})
	assert.Equal(t, "Download 1/3 · Indexing", formatExtProgress(e.extProgress))

	first.Done = true
	e.Update(controller.ExtProgressMsg{Progress: first})
	assert.Equal(t, map[string]ext.ProgressRequest{"index": second}, e.extProgress)
}

func TestFormatExtProgressUsesStableKeyOrder(t *testing.T) {
	progress := map[string]ext.ProgressRequest{
		"z": {Key: "z", Label: "Indexing"},
		"a": {Key: "a", Label: "Download", Current: 2, Total: 5},
		"b": {Key: "b", Current: 3, Total: 0},
	}

	assert.Equal(t, "Download 2/5 · b · Indexing", formatExtProgress(progress))
	assert.Empty(t, formatExtProgress(nil))
}
