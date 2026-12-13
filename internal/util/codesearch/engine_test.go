package codesearch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateMatchesWithColumns(t *testing.T) {
	e := New([]string{"alpha one", "beta Two", "alpha three", "gamma"})
	e.Update("alpha")
	require.Len(t, e.Hits(), 2)
	assert.Equal(t, Hit{Line: 0, Col: 0}, e.Hits()[0])
	assert.Equal(t, Hit{Line: 2, Col: 0}, e.Hits()[1])
	assert.True(t, e.Folded(), "an all-lowercase query folds")

	e.Update("WO")
	assert.False(t, e.Folded(), "an uppercase rune unfolds")
	assert.Empty(t, e.Hits(), "exact case: WO does not match two")

	e.Update("Two")
	require.Len(t, e.Hits(), 1)
	assert.Equal(t, Hit{Line: 1, Col: 5}, e.Hits()[0], "exact case hits Two, not two")

	e.Update("")
	assert.Empty(t, e.Hits())
	assert.False(t, e.Folded())
}

// A query that rewrites rather than extends the answered one can change the
// case policy: "A" and "a" share a lowering, so a lowered-prefix check alone
// would let "a" reuse the exact-case set — and read a lowercase copy the
// exact query never built.
func TestUpdateRescansWhenTheQueryRewritesItsCasePolicy(t *testing.T) {
	e := New([]string{"A", "a"})
	e.Update("A")
	require.Len(t, e.Hits(), 1, "exact: only the capital line")

	e.Update("a")
	require.Len(t, e.Hits(), 2, "folded: both lines, rescanned on a fresh copy")
	assert.Equal(t, []Hit{{Line: 0, Col: 0}, {Line: 1, Col: 0}}, e.Hits())

	e.Update("A")
	assert.Equal(t, []Hit{{Line: 0, Col: 0}}, e.Hits(), "back to exact: the lowercase line drops")

	// An exact query then a folded growth must rescan the document too:
	// filtering would only revisit lines the exact query had matched, and
	// never see the lines only folding reaches.
	grown := New([]string{"A", "ab"})
	grown.Update("A")
	require.Len(t, grown.Hits(), 1)
	grown.Update("ab")
	assert.Equal(t, []Hit{{Line: 1, Col: 0}}, grown.Hits(), "folded ab matches the second line only")
}

func TestUpdateGrowthRetestsOnlyMatchedLines(t *testing.T) {
	doc := []string{"alpha", "alpha beta", "alphabet", "beta"}
	e := New(doc)
	e.Update("alpha")
	require.Len(t, e.Hits(), 3)

	// A grown query can only shrink the set, and each survivor's col follows
	// the longer query: "alpha " sits at the head of "alpha beta".
	e.Update("alpha ")
	require.Len(t, e.Hits(), 1)
	assert.Equal(t, Hit{Line: 1, Col: 0}, e.Hits()[0])

	// Shrinking reopens the whole document: matches reappear anywhere.
	e.Update("alpha")
	require.Len(t, e.Hits(), 3)
	assert.Equal(t, []Hit{{Line: 0, Col: 0}, {Line: 1, Col: 0}, {Line: 2, Col: 0}}, e.Hits())

	// Growing from a set that holds several hits per line must not duplicate
	// a line's rebuilt hits.
	multi := New([]string{"aa", "aba"})
	multi.Update("a")
	require.Len(t, multi.Hits(), 4) // aa: two, aba: two
	multi.Update("ab")
	assert.Equal(t, []Hit{{Line: 1, Col: 0}}, multi.Hits())

	// A fresh prompt (empty in between) also rescans, never filters.
	e.Update("")
	e.Update("alpha")
	require.Len(t, e.Hits(), 3)
}

func TestUpdateFoldBuildsOneLowercaseCopy(t *testing.T) {
	e := New([]string{"Alpha One", "beta two"})
	assert.Nil(t, e.lowered, "no copy before the first folded query")

	e.Update("a")
	require.Len(t, e.lowered, len(e.lines))
	assert.Equal(t, "alpha one", e.lowered[0])
	require.Len(t, e.Hits(), 3, "per-line memo scan still finds every hit")
	first := &e.lowered[0]

	e.Update("alpha one")
	assert.Same(t, first, &e.lowered[0], "later folded queries reuse the copy, not a rebuild")

	// The copy is not rebuilt when an exact-case query runs, and a folded
	// query after it still finds the memo in place.
	e.Update("Alpha")
	e.Update("alpha")
	require.Len(t, e.lowered, len(e.lines))

	// An exact-case query from a fresh engine never pays for the copy.
	exact := New([]string{"Alpha", "beta"})
	exact.Update("Beta")
	assert.Nil(t, exact.lowered)
}

func TestAtOrAfterAnchorsOnTheOpeningLine(t *testing.T) {
	e := New([]string{"x", "filler", "x", "filler", "x"})
	e.Update("x")

	hit, ok := e.AtOrAfter(1)
	require.True(t, ok)
	assert.Equal(t, Hit{Line: 2, Col: 0}, hit, "the first hit below the anchor")

	hit, ok = e.AtOrAfter(5)
	require.True(t, ok)
	assert.Equal(t, Hit{Line: 0, Col: 0}, hit, "nothing below: wrap to the first hit")

	_, ok = e.AtOrAfter(0)
	assert.True(t, ok, "a live query always has a hit to offer")

	empty := New([]string{"nothing here"})
	empty.Update("zzz")
	_, ok = empty.AtOrAfter(0)
	assert.False(t, ok)
}

func TestAfterAndBeforeStepHitWise(t *testing.T) {
	e := New([]string{"a x x b", "x", "x x"})
	e.Update("x")
	require.Equal(t, []Hit{
		{Line: 0, Col: 2},
		{Line: 0, Col: 4},
		{Line: 1, Col: 0},
		{Line: 2, Col: 0},
		{Line: 2, Col: 2},
	}, e.Hits())

	// n walks hits, not lines: two hits on one line are two steps apart.
	next, ok := e.After(Hit{Line: 0, Col: 2})
	require.True(t, ok)
	assert.Equal(t, Hit{Line: 0, Col: 4}, next)

	// Off a hit, the next hit after the caret still answers.
	next, _ = e.After(Hit{Line: 0, Col: 3})
	assert.Equal(t, Hit{Line: 0, Col: 4}, next)

	// At the file's last hit, n wraps to the first.
	next, _ = e.After(Hit{Line: 2, Col: 2})
	assert.Equal(t, Hit{Line: 0, Col: 2}, next)

	prev, ok := e.Before(Hit{Line: 2, Col: 2})
	require.True(t, ok)
	assert.Equal(t, Hit{Line: 2, Col: 0}, prev)

	// At the first hit, N wraps to the last.
	prev, _ = e.Before(Hit{Line: 0, Col: 2})
	assert.Equal(t, Hit{Line: 2, Col: 2}, prev)

	// A caret position on no hit steps to the neighbors around it.
	prev, _ = e.Before(Hit{Line: 1, Col: 0})
	assert.Equal(t, Hit{Line: 0, Col: 4}, prev)

	empty := New(nil)
	empty.Update("x")
	_, ok = empty.After(Hit{Line: 0, Col: 0})
	assert.False(t, ok)
	_, ok = empty.Before(Hit{Line: 0, Col: 0})
	assert.False(t, ok)
}

func TestRangesFindsFoldedAndOverlapping(t *testing.T) {
	assert.Equal(t, [][2]int{{4, 10}, {15, 21}}, Ranges("one needle two needle", "needle", false))
	assert.Equal(t, [][2]int{{2, 8}}, Ranges("a NEEDLE", "needle", true))
	assert.Nil(t, Ranges("abc", "zz", false))
	assert.Nil(t, Ranges("abc", "", false))
}

// Lowercasing can change a rune's byte length (İ -> i, U+212A K -> k), so an
// offset found in the lowered copy sits somewhere else in the original line.
// Hits and paint ranges must both land on the original bytes.
func TestFoldedOffsetsMapBackToTheOriginalText(t *testing.T) {
	e := New([]string{"İ x", "\u212a x"})
	e.Update("x")
	assert.Equal(t, []Hit{{Line: 0, Col: 3}, {Line: 1, Col: 4}}, e.Hits(),
		"İ holds two bytes, KELVIN SIGN three: the original x follows them")

	assert.Equal(t, [][2]int{{3, 4}}, Ranges("İ x", "x", true))
	assert.Equal(t, [][2]int{{4, 5}}, Ranges("\u212a x", "x", true))
	// Same byte length under lowering: offsets pass through untouched.
	assert.Equal(t, [][2]int{{3, 4}}, Ranges("É x", "x", true))
}

func TestEngineSurvivesAnEmptyDocument(t *testing.T) {
	e := New(nil)
	e.Update("x")
	assert.Empty(t, e.Hits())
	hit, ok := e.AtOrAfter(0)
	assert.False(t, ok)
	assert.Equal(t, Hit{}, hit)

	e.Update("")
	assert.Empty(t, e.Hits())
}
