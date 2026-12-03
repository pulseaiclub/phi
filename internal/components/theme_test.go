package components

import (
	"testing"

	"github.com/pulseaiclub/xui"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultThemeIsDark(t *testing.T) {
	assert.Equal(t, DarkTheme().ToolName.Fg, DefaultTheme().ToolName.Fg)
	assert.Equal(t, DarkTheme().Identity.Fg, DefaultTheme().Identity.Fg)
}

// The theme picker marks DefaultThemeName as the startup theme before any
// palette switch, so the name must resolve to DefaultTheme itself.
func TestDefaultThemeNameRoundTrips(t *testing.T) {
	th, ok := ThemeByName(DefaultThemeName())
	require.True(t, ok)
	assert.Equal(t, DefaultTheme().ToolName.Fg, th.ToolName.Fg)
	assert.Equal(t, DefaultTheme().Identity.Fg, th.Identity.Fg)
}

// Aliases and case fold to the display name, so a hand-written `theme: sakura`
// and the picker's "Pink" mark the same row.
func TestCanonicalThemeName(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"Dark", "Dark"},
		{" pink ", "Pink"},
		{"DARCULA", "Darcula"},
		{"dura", "Darcula"},
		{"sakura", "Pink"},
		{"terminal", "Terminal"},
	} {
		got, ok := CanonicalThemeName(tc.input)
		require.True(t, ok, tc.input)
		assert.Equal(t, tc.want, got, tc.input)
		th, ok := ThemeByName(tc.input)
		require.True(t, ok, tc.input)
		name, ok := ThemeNameOf(th)
		require.True(t, ok, tc.input)
		assert.Equal(t, tc.want, name, tc.input)
	}
	for _, unknown := range []string{"", "neon", "dark mode"} {
		_, ok := CanonicalThemeName(unknown)
		assert.False(t, ok, "%q", unknown)
		_, ok = ThemeByName(unknown)
		assert.False(t, ok, "%q", unknown)
	}
}

// ThemeNameOf identifies a built-in by value, which only works while every
// built-in is distinct.
func TestThemeNameOf(t *testing.T) {
	names := ThemeNames()
	for i, name := range names {
		th, ok := ThemeByName(name)
		require.True(t, ok, name)
		got, ok := ThemeNameOf(th)
		require.True(t, ok, name)
		assert.Equal(t, name, got)
		for _, other := range names[i+1:] {
			o, _ := ThemeByName(other)
			assert.NotEqual(t, th, o, "%s and %s must stay distinguishable", name, other)
		}
	}
	_, ok := ThemeNameOf(Theme{})
	assert.False(t, ok, "the zero Theme is not a built-in")
	custom := DarkTheme()
	custom.Border = xui.Style{Fg: xui.IndexedColor(9)}
	_, ok = ThemeNameOf(custom)
	assert.False(t, ok, "a tweaked palette is not a built-in")
}

func TestThemesSeparateIdentityFromSuccess(t *testing.T) {
	for _, name := range ThemeNames() {
		th, ok := ThemeByName(name)
		require.True(t, ok, name)
		assert.NotEqual(t, th.Success.Fg, th.Identity.Fg, "%s: Identity must not equal Success", name)
	}
}

func TestTitleOrForeground(t *testing.T) {
	th := DarkTheme()
	st := th.TitleOrForeground()
	assert.Equal(t, th.Title.Fg, st.Fg)
	assert.True(t, st.Bold)
}
