package listrows

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/chrome"
)

func TestReplyConfig(t *testing.T) {
	cfg := ReplyConfig()
	require.Equal(t, "Reply modes", cfg.Title)
	require.Equal(t, "filter reply modes…", cfg.FilterHint)
	require.Equal(t, chrome.ListHint("select"), cfg.Hint)
	require.Equal(t, 30, cfg.PrimaryWidth)
}

func TestReplyItems(t *testing.T) {
	items := ReplyItems("detailed")
	require.Len(t, items, 4)
	require.Equal(t, []string{"standard", "brief", "detailed", "critical"}, []string{
		items[0].ID, items[1].ID, items[2].ID, items[3].ID,
	})
	require.True(t, items[2].Current)
	require.False(t, items[0].Current)
	require.Equal(t, "Explain reasoning and relevant trade-offs", items[2].Detail)
}
