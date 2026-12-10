package listrows

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/shots"
)

func TestShotItems(t *testing.T) {
	items := ShotItems([]shots.Shot{
		{Name: "review", Description: "Check the diff", Prompt: "Review correctness."},
		{Name: "simplify", Prompt: "Read the diff.\nRemove unnecessary code."},
	})
	require.Len(t, items, 2)

	assert.Equal(t, "review", items[0].ID)
	assert.Equal(t, "Check the diff", items[0].Detail)
	assert.Contains(t, items[0].Keywords, "Review correctness.")
	assert.Equal(t, "Read the diff. Remove unnecessary code.", items[1].Detail)
}

func TestShotConfig(t *testing.T) {
	cfg := ShotConfig()
	assert.Equal(t, "Shots", cfg.Title)
	assert.Contains(t, cfg.Hint, "insert")
	assert.NotEmpty(t, cfg.EmptyFilter)
}
