package pane

import (
	"fmt"
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/codeview"
	"github.com/pulseaiclub/phi/internal/components/diagram"
)

// Diagram is a full-screen drawing of one Mermaid source. It draws at the
// pane's width, so it shows what the transcript row had to cut off; s swaps
// the drawing for the source, c copies the source. Reading, key handling and
// painting all happen on the UI goroutine, so the state needs no lock.
type Diagram struct {
	theme   components.Theme
	method  xui.WidthMethod
	cwd     string
	onToast func(msg string, ok bool) // ok mirrors whether the action succeeded
	onCopy  func(text string) bool

	active bool
	path   string // the open file, cwd-relative, for the title and status
	title  string
	source string
	view   diagramView
	// problem is why the source could not be drawn, shown in the status row
	// while the source is on screen.
	problem string
	// loadErr is why the file could not be read; it replaces the body.
	loadErr string

	lines   []string // what is on screen: the drawing or the source
	maxW    int      // display columns of the widest on-screen line
	scroll  int
	xScroll int
	viewW   int
	viewH   int

	pendingG bool

	// art is re-made only when what it depends on changes: the renderer
	// runs on the UI goroutine, on every frame while the pane is visible.
	// artDone caches failed renders too, so an undrawable source costs one
	// Paint per change, not one per frame.
	art      []components.RichLine     // the drawing, styled
	artHL    map[int][]components.Span // art by row, for codeview.Highlight
	artDone  bool
	artW     int
	artTheme components.Theme
}

type diagramView int

const (
	viewArt diagramView = iota
	viewSource
)

// NewDiagram builds an inactive pane over cwd. onCopy copies text and reports
// success; onToast reports the outcome of an action, ok saying whether it
// succeeded so the shell can style the toast. Either may be nil.
func NewDiagram(
	theme components.Theme,
	cwd string,
	onCopy func(string) bool,
	onToast func(msg string, ok bool),
) *Diagram {
	return &Diagram{
		theme:   theme,
		method:  xui.WidthUnicode,
		cwd:     cwd,
		onCopy:  onCopy,
		onToast: onToast,
	}
}

// Active reports whether the overlay is showing.
func (p *Diagram) Active() bool {
	return p.active
}

// SetTheme re-draws the art under the new palette on the next frame.
func (p *Diagram) SetTheme(th components.Theme) {
	p.theme = th
}

// Open shows source under title from the top, drawing first.
func (p *Diagram) Open(title, source string) {
	p.active = true
	p.path, p.loadErr = "", ""
	p.title, p.source = title, source
	p.resetView()
	p.layout()
}

// OpenFile shows the Mermaid file at path, relative to the pane cwd. A file
// that cannot be read opens the pane on its error, the way the code viewer
// does: closing on the user with no explanation would read as a lost click.
func (p *Diagram) OpenFile(path string) {
	p.active = true
	p.path, p.loadErr = "", ""
	p.title, p.source = "", ""
	abs := resolvePath(p.cwd, path)
	lines, err := readFileLines(abs)
	if err != nil {
		p.loadErr = loadMessage(p.cwd, err)
		p.resetView()
		p.layout()
		return
	}
	p.path = relPath(p.cwd, abs)
	p.title, p.source = p.path, strings.Join(lines, "\n")
	p.resetView()
	p.layout()
}

// resetView drops everything the last drawing left behind; content follows.
func (p *Diagram) resetView() {
	p.view = viewArt
	p.problem = ""
	p.pendingG = false
	p.art, p.artHL, p.artDone = nil, nil, false
	p.scroll, p.xScroll = 0, 0
}

// Close hides the overlay.
func (p *Diagram) Close() {
	p.active = false
	p.pendingG = false
}

// Handle consumes keyboard input while the overlay is active.
func (p *Diagram) Handle(ctx *components.EventContext, ev xui.Event) {
	if !p.Active() {
		return
	}
	e, ok := ev.(xui.KeyEvent)
	if !ok {
		ctx.Consume = true
		return
	}
	if !e.Press {
		return
	}
	ctrl := e.Mods.Has(xui.ModCtrl)
	if e.Code == xui.KeyEscape || (e.Code == xui.KeyRune && !ctrl && (e.Rune == 'q' || e.Rune == 'Q')) {
		p.Close()
		ctx.ConsumeAndRedraw()
		return
	}
	if p.handlePending(e) {
		p.clamp()
		ctx.ConsumeAndRedraw()
		return
	}
	switch {
	case ctrl && e.Code == xui.KeyRune && e.Rune == 'd':
		p.scrollBy(p.half())
	case ctrl && e.Code == xui.KeyRune && e.Rune == 'u':
		p.scrollBy(-p.half())
	case e.Code == xui.KeyDown || e.Code == xui.KeyPageDown:
		p.scrollBy(p.step(e.Code))
	case e.Code == xui.KeyUp || e.Code == xui.KeyPageUp:
		p.scrollBy(-p.step(e.Code))
	case e.Code == xui.KeyLeft:
		p.panBy(-2)
	case e.Code == xui.KeyRight:
		p.panBy(2)
	case e.Code == xui.KeyHome:
		p.xScroll = 0
	case e.Code == xui.KeyEnd:
		p.xScroll = p.maxPan()
	case e.Code == xui.KeyRune && !ctrl:
		if !p.handleRune(e.Rune) {
			ctx.Consume = true
			return
		}
	default:
		ctx.Consume = true
		return
	}
	p.clamp()
	ctx.ConsumeAndRedraw()
}

// handleRune applies a plain key; false means the key is not one of ours.
func (p *Diagram) handleRune(r rune) bool {
	switch r {
	case 'j':
		p.scrollBy(1)
	case 'k':
		p.scrollBy(-1)
	case 'h':
		p.panBy(-2)
	case 'l':
		p.panBy(2)
	case 'g':
		// A waiting gg was resolved in Handle; this g opens a new wait.
		p.pendingG = true
	case 'G':
		p.scroll = p.maxScroll()
	case '0':
		p.xScroll = 0
	case '$':
		p.xScroll = p.maxPan()
	case 's', 'S':
		p.toggleView()
	case 'c', 'C':
		p.copySource()
	default:
		return false
	}
	return true
}

// handlePending resolves a waiting gg the way the code viewer does: a second
// g completes it, any other key cancels the wait and is then handled normally.
func (p *Diagram) handlePending(e xui.KeyEvent) bool {
	if !p.pendingG {
		return false
	}
	p.pendingG = false
	if e.Code != xui.KeyRune || e.Mods.Has(xui.ModCtrl) || e.Rune != 'g' {
		return false
	}
	p.scroll = 0
	return true
}

func (p *Diagram) step(code xui.KeyCode) int {
	if code == xui.KeyPageDown || code == xui.KeyPageUp {
		return max(p.viewH, 1)
	}
	return 1
}

func (p *Diagram) half() int {
	return max(p.viewH/2, 1)
}

func (p *Diagram) scrollBy(n int) { p.scroll += n }
func (p *Diagram) panBy(n int)    { p.xScroll += n }

func (p *Diagram) maxScroll() int {
	return max(len(p.lines)-p.viewH, 0)
}

func (p *Diagram) maxPan() int {
	return max(p.maxW-p.codeW(), 0)
}

// codeW is the columns the text area has. The drawing is made to fit inside
// it with a two-column margin; the source may be wider and pans.
func (p *Diagram) codeW() int { return max(p.viewW-2, 1) }

func (p *Diagram) clamp() {
	p.scroll = min(max(p.scroll, 0), p.maxScroll())
	p.xScroll = min(max(p.xScroll, 0), p.maxPan())
}

func (p *Diagram) toggleView() {
	if p.view == viewArt {
		p.view = viewSource
	} else {
		p.view = viewArt
	}
	p.pendingG = false
	p.scroll, p.xScroll = 0, 0
	p.layout()
}

func (p *Diagram) copySource() {
	if p.onCopy == nil || strings.TrimSpace(p.source) == "" {
		return
	}
	if p.onToast == nil {
		p.onCopy(p.source)
		return
	}
	if p.onCopy(p.source) {
		p.onToast("copied source", true)
	} else {
		p.onToast("copy failed", false)
	}
}

// Draw paints the overlay.
func (p *Diagram) Draw(ctx components.DrawContext) components.Surface {
	p.method = ctx.Method
	p.viewW = ctx.Max.Width
	p.viewH = max(ctx.Max.Height-2, 1)
	if !p.artDone || p.artW != p.codeW() || p.artTheme != p.theme {
		p.rebuildArt()
		p.layout()
	}
	p.clamp()
	hl := p.artHL
	if p.view != viewArt {
		hl = nil // the source reads in the row style, not the drawing's colors
	}
	return codeview.Paint(ctx, codeview.Model{
		Theme:      p.theme,
		Title:      "draw" + chrome.Sep + p.title,
		Status:     p.status(),
		Help:       diagramHelp,
		Lines:      p.lines,
		Highlight:  hl,
		CursorLine: -1,
		NoGutter:   true,
		Scroll:     p.scroll,
		XScroll:    p.xScroll,
		ViewH:      p.viewH,
		Empty:      p.emptyText(),
	})
}

// emptyText is what the body row says when there is nothing to draw.
func (p *Diagram) emptyText() string {
	switch {
	case p.loadErr != "":
		return p.loadErr
	case p.path == "" && p.source == "":
		return "usage: /code <path>"
	case len(p.lines) == 0:
		return "empty file"
	}
	return ""
}

// rebuildArt draws the source at the current width and theme. An undrawable
// source still opens the pane, on its source, with the reason in the status
// row: closing on the user with no explanation would read as a lost click.
func (p *Diagram) rebuildArt() {
	p.artW, p.artTheme = p.codeW(), p.theme
	p.art, p.artHL, p.problem = nil, nil, ""
	p.artDone = true
	src := strings.TrimSpace(p.source)
	if src == "" {
		p.view = viewSource
		return
	}
	lines, ok, clipped := diagram.Paint(src, p.artW, p.theme, p.method)
	if !ok {
		p.view = viewSource
		p.problem = firstSentence(diagram.Problem(src))
		return
	}
	if clipped {
		// Panning beats a cut-off right edge: show the drawing at its natural
		// width and let h/l reach the rest.
		if natural, ok := diagram.PaintNatural(src, p.theme); ok {
			lines = natural
		}
	}
	p.art = lines
	// codeview copies spans before touching them, so the rows can be shared
	// with the drawing they came from.
	p.artHL = make(map[int][]components.Span, len(lines))
	for i, line := range lines {
		p.artHL[i] = line
	}
}

// layout puts the current view's lines on screen.
func (p *Diagram) layout() {
	if p.view == viewArt && p.art != nil {
		p.lines = make([]string, len(p.art))
		for i, line := range p.art {
			p.lines[i] = spansText(line)
		}
	} else {
		// No source: emptyText speaks instead of a blank body row.
		p.lines = nil
		if p.source != "" {
			p.lines = strings.Split(strings.TrimRight(p.source, "\n"), "\n")
		}
		if p.problem != "" {
			// The reason sits above the source it explains, where it has
			// room; the status row is too short for a sentence.
			p.lines = append([]string{p.problem, ""}, p.lines...)
		}
	}
	p.maxW = 0
	for _, line := range p.lines {
		p.maxW = max(p.maxW, xui.StringWidth(line, p.method))
	}
}

// spansText joins a RichLine's text: a drawing's on-screen lines are plain
// text, with the color carried by Highlight.
func spansText(line components.RichLine) string {
	var b strings.Builder
	for _, sp := range line {
		b.WriteString(sp.Text)
	}
	return b.String()
}

func (p *Diagram) status() string {
	if p.loadErr != "" {
		return p.loadErr
	}
	if strings.TrimSpace(p.source) == "" {
		return "no drawing"
	}
	if p.view == viewArt && p.art != nil {
		return fmt.Sprintf("%s · %d cols × %d rows", diagram.Kind(p.source), p.maxW, len(p.lines))
	}
	if p.problem != "" {
		return fmt.Sprintf("cannot draw%smermaid source · %d lines", chrome.Sep, len(p.lines)-2)
	}
	return fmt.Sprintf("mermaid source · %d lines", len(p.lines))
}

// firstSentence keeps the diagnosis and drops the advice list that follows it.
func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	return s
}

// diagramHelp is the bottom shortcut ribbon, ordered for responsive truncation.
var diagramHelp = []codeview.Hint{
	{Key: "j/k", Action: "SCROLL"},
	{Key: "h/l", Action: "PAN"},
	{Key: "s", Action: "SOURCE"},
	{Key: "c", Action: "COPY"},
	{Key: "esc", Action: "CLOSE"},
	{Key: "q", Action: "QUIT"},
}
