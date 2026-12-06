package diagram

import (
	"strconv"
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
)

// Styles is the per-part palette of a drawing. The renderer emits
// theme-independent style keys (node, edge, arrow, label, …) and this maps
// them onto a phi theme, the way syntax.Styles maps chroma tokens.
type Styles struct {
	Node          xui.Style // box borders
	Label         xui.Style // text inside nodes
	Edge          xui.Style // lines between nodes
	Arrow         xui.Style // arrowheads
	EdgeLabel     xui.Style // condition and cardinality labels on an edge
	Subgraph      xui.Style // cluster frame
	SubgraphLabel xui.Style
	Default       xui.Style
	// Sections cycles through the theme accents for sectionfg:N keys (gantt,
	// timeline), so adjacent sections stay distinguishable.
	Sections []xui.Style
}

// ThemeStyles derives the drawing styles from th.
func ThemeStyles(th components.Theme) Styles {
	node := th.Foreground
	node.Bold = true
	edgeLabel := th.Muted
	edgeLabel.Italic = true
	return Styles{
		Node:          node,
		Label:         th.Foreground,
		Edge:          th.Muted,
		Arrow:         th.Identity,
		EdgeLabel:     edgeLabel,
		Subgraph:      th.Muted,
		SubgraphLabel: th.TitleOrForeground(),
		Default:       th.Foreground,
		Sections:      []xui.Style{th.Identity, th.Success, th.Warning, th.Accent},
	}
}

// For maps one renderer style key onto its style. Unknown keys (class:<name>,
// a future type's own parts) take Default so a drawing never loses text.
func (s Styles) For(key string) xui.Style {
	switch {
	case key == "node":
		return s.Node
	case key == "label":
		return s.Label
	case key == "edge":
		return s.Edge
	case key == "arrow":
		return s.Arrow
	case key == "edge_label":
		return s.EdgeLabel
	case key == "subgraph":
		return s.Subgraph
	case key == "subgraph_label":
		return s.SubgraphLabel
	case strings.HasPrefix(key, "sectionfg:"):
		return s.section(key)
	case strings.HasPrefix(key, "section:"):
		// The bar fill behind a gantt row: the default style keeps the bars
		// readable under a theme whose accents are dim.
		return s.Default
	default:
		return s.Default
	}
}

// section picks the Nth accent for a sectionfg:N key.
func (s Styles) section(key string) xui.Style {
	n, err := strconv.Atoi(strings.TrimPrefix(key, "sectionfg:"))
	if err != nil || n < 0 || len(s.Sections) == 0 {
		return s.EdgeLabel
	}
	return s.Sections[n%len(s.Sections)]
}
