package editor

import (
	"context"

	"github.com/pulseaiclub/phi/internal/components/pane"
	"github.com/pulseaiclub/phi/internal/lsp"
)

// locator is the slice of the LSP manager the viewer needs — satisfied by
// *lsp.Manager and by test doubles. The manager is constructed and closed
// outside the editor (cmd owns the lifecycle); the editor only hands it to
// the code pane through this adapter.
type locator interface {
	Definition(ctx context.Context, path string, pos lsp.Position) ([]lsp.Location, error)
	References(ctx context.Context, path string, pos lsp.Position) ([]lsp.Location, error)
}

type managerNav struct {
	m locator
}

var _ pane.CodeNav = managerNav{}

func (n managerNav) Definition(ctx context.Context, path string, pos pane.Pos) ([]pane.Site, error) {
	return sitesFrom(n.m.Definition(ctx, path, lsp.Position{Line: pos.Line, Column: pos.Col}))
}

func (n managerNav) References(ctx context.Context, path string, pos pane.Pos) ([]pane.Site, error) {
	return sitesFrom(n.m.References(ctx, path, lsp.Position{Line: pos.Line, Column: pos.Col}))
}

// sitesFrom maps manager locations onto viewer sites. Both position shapes
// are 1-based lines and byte columns, so the mapping is a straight copy.
func sitesFrom(locs []lsp.Location, err error) ([]pane.Site, error) {
	if err != nil {
		return nil, err
	}
	sites := make([]pane.Site, 0, len(locs))
	for _, loc := range locs {
		sites = append(sites, pane.Site{
			Path: loc.Path,
			Line: loc.Range.Start.Line,
			Col:  loc.Range.Start.Column,
		})
	}
	return sites, nil
}
