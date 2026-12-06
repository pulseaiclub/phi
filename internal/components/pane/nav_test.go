package pane

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWordSpan(t *testing.T) {
	tests := []struct {
		name  string
		line  string
		col   int
		start int
		end   int
		ok    bool
	}{
		{"mid word", "func Handler() {", 8, 5, 12, true},
		{"word start", "func Handler() {", 5, 5, 12, true},
		{"word end", "func Handler() {", 11, 5, 12, true},
		{"just past word", "foo bar", 3, 0, 3, true},
		{"file end", "foo", 3, 0, 3, true},
		{"past end clamps", "foo", 9, 0, 3, true},
		{"on space between words", "a  b", 2, 0, 0, false},
		{"on operator", "x = y", 2, 0, 0, false},
		{"empty line", "", 0, 0, 0, false},
		{"underscore and digits", "foo_1(", 4, 0, 5, true},
		{"multibyte letter", "héllo()", 2, 0, 6, true},
		{"punctuation call", "\twidget.Reset()", 8, 8, 13, true},
		{"indent is not a word", "\twidget.Reset()", 0, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, ok := wordSpan(tt.line, tt.col)
			assert.Equal(t, tt.ok, ok, "ok")
			if tt.ok {
				assert.Equal(t, tt.start, start, "start")
				assert.Equal(t, tt.end, end, "end")
			}
		})
	}
}

func TestSortSitesOrdersAndDeduplicates(t *testing.T) {
	sites := []Site{
		{Path: "/w/b.go", Line: 9, Col: 1},
		{Path: "/a/a.go", Line: 4, Col: 2},
		{Path: "/w/b.go", Line: 2, Col: 1},
		{Path: "/a/a.go", Line: 4, Col: 2}, // duplicate
	}
	got := sortSites(sites)
	assert.Equal(t, []Site{
		{Path: "/a/a.go", Line: 4, Col: 2},
		{Path: "/w/b.go", Line: 2, Col: 1},
		{Path: "/w/b.go", Line: 9, Col: 1},
	}, got)
}
