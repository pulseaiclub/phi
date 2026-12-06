package editor

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/pulseaiclub/phi/internal/components/pane"
	"github.com/pulseaiclub/phi/internal/lsp"
)

func TestSitesFromMapsLocationsToSites(t *testing.T) {
	sites, err := sitesFrom([]lsp.Location{
		{Path: "/w/b.go", Range: lsp.Range{Start: lsp.Position{Line: 3, Column: 8}}},
	}, nil)

	require.NoError(t, err)
	assert.Equal(t, []pane.Site{{Path: "/w/b.go", Line: 3, Col: 8}}, sites,
		"lsp positions are already 1-based, so the mapping copies")
}

func TestSitesFromWrapsErrors(t *testing.T) {
	boom := errors.New("no language server for this file type")
	_, err := sitesFrom(nil, boom)
	assert.ErrorIs(t, err, boom)
}

func TestManagerNavImplementsCodeNavAndPassesPositions(t *testing.T) {
	var gotPos lsp.Position
	m := managerNav{m: &fakeLocator{
		onQuery: func(_ context.Context, _ string, pos lsp.Position) {
			gotPos = pos
		},
	}}

	sites, err := m.Definition(t.Context(), "/w/a.go", pane.Pos{Line: 4, Col: 9})
	require.NoError(t, err)
	assert.Equal(t, lsp.Position{Line: 4, Column: 9}, gotPos, "the query passes the position through")
	assert.Equal(t, []pane.Site{{Path: "/w/b.go", Line: 3, Col: 8}}, sites)
}

// fakeLocator lets managerNav tests answer queries without spawning a real
// language server; *lsp.Manager satisfies the same interface.
type fakeLocator struct {
	onQuery func(ctx context.Context, path string, pos lsp.Position)
}

func (f *fakeLocator) Definition(ctx context.Context, path string, pos lsp.Position) ([]lsp.Location, error) {
	f.onQuery(ctx, path, pos)
	return []lsp.Location{{Path: "/w/b.go", Range: lsp.Range{Start: lsp.Position{Line: 3, Column: 8}}}}, nil
}

func (f *fakeLocator) References(ctx context.Context, path string, pos lsp.Position) ([]lsp.Location, error) {
	f.onQuery(ctx, path, pos)
	return nil, nil
}
