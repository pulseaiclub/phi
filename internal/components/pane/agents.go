package pane

import (
	"strconv"
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/block"
	"github.com/pulseaiclub/phi/internal/components/chrome"
	"github.com/pulseaiclub/phi/internal/components/codeview"
	"github.com/pulseaiclub/phi/internal/components/layout"
)

// AgentState is the board's display lifecycle for one sub-agent.
type AgentState int

// Board states. AgentFailed covers failed and timed-out jobs; AgentStopped
// covers user cancellation.
const (
	AgentRunning AgentState = iota
	AgentDone
	AgentFailed
	AgentStopped
)

// AgentEntry is one board row, projected by the editor from the transcript's
// subagent store. The pane stays dumb: it renders and navigates, and the data
// is re-handed in on every Draw, so live job progress repaints without the
// pane owning any domain state beyond selection and scroll.
type AgentEntry struct {
	JobID   string
	Label   string
	Role    string // "explore" | "worker" | "review"
	State   AgentState
	Elapsed string // preformatted run time of a running agent; empty when unknown
	Result  string
	Error   string
	Tools   []block.ChildTool
}

// maxToolRows caps the middle column's history. Draw runs per frame, so
// unbounded rendering would burn CPU for text past the fold.
const maxToolRows = 1000

// Agents is the /agents board: a full-screen three-column overlay. The left
// column groups sub-agents by role, the middle shows the selected agent's
// tool-call log, the right shows that agent's result document. Data arrives
// per frame from the editor (projected from the transcript's SubagentStore).
type Agents struct {
	theme  components.Theme
	method xui.WidthMethod

	active bool
	agents []AgentEntry
	sel    int
	viewH  int

	// follow pins the middle column to its newest row; a manual PageUp/Down
	// releases it until the selection changes.
	follow bool
	// toolScroll is the middle column's first visible row. roleScroll keeps
	// each left box's window; resScroll is the result document's top row.
	toolScroll int
	roleScroll [3]int
	resScroll  int
	// order maps a board position to its entry index; rebuilt each Draw.
	order []int
	// selIdx is the selected entry index resolved from p.sel by the last
	// Draw; Handle needs it to size the tool log between frames.
	selIdx int
	// Wrapped-line cache for the result column, keyed by job id + text.
	resJob     string
	resText    string
	resWrapped []components.RichLine
}

// NewAgents builds an inactive board.
func NewAgents(theme components.Theme) *Agents {
	return &Agents{theme: theme, follow: true}
}

// Active reports whether the overlay is showing.
func (p *Agents) Active() bool { return p.active }

// Open shows the board with whatever data the next Draw brings.
func (p *Agents) Open() {
	p.active = true
	p.follow = true
	p.clampSel()
}

// Close hides the overlay.
func (p *Agents) Close() { p.active = false }

// SetTheme updates chrome colors and drops the result wrap cache, whose
// lines carry the old theme's styles.
func (p *Agents) SetTheme(th components.Theme) {
	p.theme = th
	p.resJob, p.resText, p.resWrapped = "", "", nil
}

// Handle consumes keyboard input while the overlay is active.
func (p *Agents) Handle(ctx *components.EventContext, ev xui.Event) {
	if !p.Active() {
		return
	}
	ke, ok := ev.(xui.KeyEvent)
	if !ok {
		ctx.Consume = true
		return
	}
	if !ke.Press {
		return
	}
	plain := !ke.Mods.Has(xui.ModCtrl) && !ke.Mods.Has(xui.ModAlt)
	switch {
	case ke.Code == xui.KeyEscape,
		ke.Code == xui.KeyRune && ke.Rune == 'q' && plain:
		p.Close()
	case ke.Code == xui.KeyUp, ke.Code == xui.KeyRune && ke.Rune == 'k' && plain:
		p.setSel(p.sel - 1)
	case ke.Code == xui.KeyDown, ke.Code == xui.KeyRune && ke.Rune == 'j' && plain:
		p.setSel(p.sel + 1)
	case ke.Code == xui.KeyHome, ke.Code == xui.KeyRune && ke.Rune == 'g' && plain:
		p.setSel(0)
	case ke.Code == xui.KeyEnd, ke.Code == xui.KeyRune && ke.Rune == 'G' && plain:
		p.setSel(len(p.order) - 1)
	case ke.Code == xui.KeyPageUp:
		if p.resultPage() {
			p.resScroll = max(p.resScroll-p.page(), 0)
		} else {
			p.follow = false
			p.toolScroll = max(p.toolScroll-p.page(), 0)
		}
	case ke.Code == xui.KeyPageDown:
		if p.resultPage() {
			p.resScroll = min(p.resScroll+p.page(), p.resMaxScroll())
		} else {
			p.follow = false
			p.toolScroll = min(p.toolScroll+p.page(), p.toolMaxScroll())
		}
	default:
		ctx.Consume = true
		return
	}
	ctx.ConsumeAndRedraw()
}

func (p *Agents) page() int { return max(p.viewH/2, 1) }

func (p *Agents) setSel(i int) {
	next := min(max(i, 0), max(len(p.order)-1, 0))
	if next == p.sel {
		return // a no-op move must not re-pin a released scroll
	}
	p.sel = next
	p.follow = true
	p.toolScroll = 0 // re-anchored when the middle column paints
	p.resScroll = 0  // a fresh agent's result reads from the top
}

// clampSel bounds the stored position against this frame's board size
// without touching scroll state; Handle and Draw both need that.
func (p *Agents) clampSel() {
	p.sel = min(max(p.sel, 0), max(len(p.order)-1, 0))
}

// toolMaxScroll is the middle column's bottom-most scroll offset: rows minus
// the visible window.
func (p *Agents) toolMaxScroll() int {
	return max(p.toolRows()-p.viewH, 0)
}

// resMaxScroll is the result column's bottom-most scroll offset.
func (p *Agents) resMaxScroll() int {
	return max(len(p.resWrapped)-p.viewH, 0)
}

// toolRows is the selected agent's middle-column row count. selIdx is the
// entry index Draw resolved from the board position; a board position would
// pick the wrong agent whenever roles interleave in spawn order.
func (p *Agents) toolRows() int {
	if p.selIdx < 0 || p.selIdx >= len(p.agents) {
		return 0
	}
	return len(p.agents[p.selIdx].Tools)
}

// agentsHelp is the bottom shortcut ribbon.
var agentsHelp = []codeview.Hint{
	{Key: "↑↓", Action: "AGENT"},
	{Key: "g/G", Action: "TOP/BOTTOM"},
	{Key: "PGUP/DN", Action: "SCROLL"},
	{Key: "esc", Action: "CLOSE"},
	{Key: "q", Action: "QUIT"},
}

// Draw paints the board frame. entries is re-handed every frame; the pane
// keeps only navigation state between frames.
func (p *Agents) Draw(ctx components.DrawContext, entries []AgentEntry) components.Surface {
	w, h := ctx.Max.Width, ctx.Max.Height
	if w < 1 {
		w = 80
	}
	if h < 1 {
		h = 24
	}
	p.method = ctx.Method
	p.agents = entries
	p.clampSel()

	th := p.theme
	s := components.NewSurface(w, h, nil)

	// No title row: the columns run from the top of the frame; only the
	// status row below survives (help ribbon). Each bordered box spends two
	// rows on its own edges: inner body height = h - 3.
	bodyH := max(h-3, 1)
	p.viewH = bodyH
	leftW, midW := boardColumns(w)
	rightW := max(w-leftW-midW, 10)

	// Board order groups the spawn-order entries by role, so the selection
	// walks explore agents first, then workers, then reviews. flat maps a
	// board position to its entry index; p.sel is a board position.
	groups := splitRoleGroups(entries)
	flat := make([]int, 0, len(entries))
	for gi := range groups {
		flat = append(flat, groups[gi].idx...)
	}
	p.order = flat
	selPos := min(max(p.sel, 0), max(len(flat)-1, 0))
	selIdx := -1
	if len(flat) > 0 {
		selIdx = flat[selPos]
	}
	p.selIdx = selIdx

	// Inner budget = the side columns' full height minus the three boxes'
	// borders (2 rows each), so the stack's bottom border lines up with
	// theirs instead of stopping short.
	leftInner := splitHeights(max(bodyH-4, 3), groupCounts(groups))
	// The three role boxes stack vertically in the left column; the middle
	// and results columns sit beside the stack.
	y := 0
	for gi := range groups {
		box := components.NewSurface(leftW, leftInner[gi]+2, nil)
		p.drawRoleBox(&box, &groups[gi], selIdx)
		s.Children = append(s.Children, components.SubSurface{Origin: components.Point{X: 0, Y: y}, Surface: box})
		y += leftInner[gi] + 2
	}
	mid := components.NewSurface(midW, bodyH+2, nil)
	p.drawMiddle(&mid, selEntry(entries, selIdx))
	s.Children = append(s.Children, components.SubSurface{Origin: components.Point{X: leftW, Y: 0}, Surface: mid})
	right := components.NewSurface(rightW, bodyH+2, nil)
	p.drawResults(&right, entries, selIdx)
	s.Children = append(
		s.Children,
		components.SubSurface{Origin: components.Point{X: leftW + midW, Y: 0}, Surface: right},
	)

	// Status row carries only the shortcut ribbon; the selected agent's name
	// and state already sit on the middle column's border.
	codeview.PaintStatus(&s, w, h, codeview.Model{
		Theme: th,
		Help:  agentsHelp,
	}, ctx.Method)
	return s
}

func selEntry(entries []AgentEntry, sel int) *AgentEntry {
	if sel < 0 || sel >= len(entries) {
		return nil
	}
	return &entries[sel]
}

// boardColumns picks the left and middle column widths; the results column
// takes what is left. Floors keep every column workable on narrow terminals.
func boardColumns(w int) (leftW, midW int) {
	leftW = min(max(w*3/10, 16), 30)
	midW = min(max(w*4/10, 20), 56)
	if w-leftW-midW < 20 {
		midW = max(w-leftW-20, 12)
	}
	return leftW, midW
}

// roleGroup is one left-column box: a role and its entries in spawn order.
type roleGroup struct {
	role    string
	entries []AgentEntry
	idx     []int // entry indices aligned with entries, for selection lookup
}

func splitRoleGroups(entries []AgentEntry) []roleGroup {
	groups := []roleGroup{{role: "explore"}, {role: "worker"}, {role: "review"}}
	for i, a := range entries {
		groups[roleSlot(a.Role)].entries = append(groups[roleSlot(a.Role)].entries, a)
		groups[roleSlot(a.Role)].idx = append(groups[roleSlot(a.Role)].idx, i)
	}
	return groups
}

func roleSlot(role string) int {
	switch role {
	case "worker":
		return 1
	case "review":
		return 2
	default:
		return 0
	}
}

func groupCounts(groups []roleGroup) []int {
	out := make([]int, len(groups))
	for i, g := range groups {
		out[i] = max(len(g.entries), 1)
	}
	return out
}

// splitHeights divides exactly total inner rows among the role boxes,
// weighted by entry count, each at least one row tall.
func splitHeights(total int, weights []int) []int {
	out := make([]int, len(weights))
	sum := 0
	for _, wgt := range weights {
		sum += wgt
	}
	if total < len(weights) {
		total = len(weights)
	}
	used := 0
	for i, wgt := range weights {
		out[i] = max(total*wgt/sum, 1)
		used += out[i]
	}
	// The stack must end exactly where the side columns end: hand the
	// rounding remainder out round-robin, then claw back rows when the
	// per-box floors pushed the stack past the column.
	for i := 0; used < total; i = (i + 1) % len(out) {
		out[i]++
		used++
	}
	for i := 0; used > total; i = (i + 1) % len(out) {
		if out[i] > 1 {
			out[i]--
			used--
		}
	}
	return out
}

// agentGlyph is the board's status mark for one entry.
func agentGlyph(st AgentState, th components.Theme) (string, xui.Style) {
	switch st {
	case AgentDone:
		return chrome.Ok, th.Success
	case AgentFailed:
		return chrome.Err, th.Destructive
	case AgentStopped:
		return chrome.Stop, th.Muted
	default:
		return chrome.Busy, th.ToolName
	}
}

// stateWord names a state in the middle column's border.
func stateWord(st AgentState) string {
	switch st {
	case AgentDone:
		return "done"
	case AgentFailed:
		return "failed"
	case AgentStopped:
		return "cancelled"
	default:
		return "running"
	}
}

// drawRoleBox paints one left-column bordered box: role name, count badge,
// and its agents with the selected one marked. selIdx is the selected entry
// index, -1 when the board is empty.
func (p *Agents) drawRoleBox(box *components.Surface, g *roleGroup, selIdx int) {
	th := p.theme
	method := p.method
	inner := max(box.Size.Height-2, 1)
	count := len(g.entries)
	layout.DrawRoundedBorder(box, layout.BorderRounded, th.Border,
		&layout.BorderLabel{Text: strings.ToUpper(g.role[:1]) + g.role[1:], Style: th.TitleOrForeground()},
		&layout.BorderLabel{Text: strconv.Itoa(count), Style: th.Muted},
		nil, nil, method)

	if count == 0 {
		box.Print(2, 1, components.TruncateToWidth("no agents", max(box.Size.Width-4, 1), method), th.Muted, method)
		return
	}
	// Keep the selection's row inside this box's window; idle boxes keep
	// their window so checking one role does not scroll the others.
	lo := min(max(p.roleScroll[roleSlot(g.role)], 0), max(count-inner, 0))
	selInBox := -1
	for i, idx := range g.idx {
		if idx == selIdx {
			selInBox = i
			break
		}
	}
	if selInBox >= 0 {
		if selInBox < lo {
			lo = selInBox
		}
		if selInBox >= lo+inner {
			lo = selInBox - inner + 1
		}
	}
	p.roleScroll[roleSlot(g.role)] = lo

	textW := max(box.Size.Width-6, 1)
	for row := 0; row < inner && lo+row < count; row++ {
		a := &g.entries[lo+row]
		y := 1 + row
		x := 2
		marker := "  "
		markerSt := th.Foreground
		if lo+row == selInBox {
			marker, markerSt = chrome.FocusMarker+" ", th.TitleOrForeground()
		}
		box.Print(x, y, marker, markerSt, method)
		x += xui.StringWidth(marker, method)
		icon, iconSt := agentGlyph(a.State, th)
		box.Print(x, y, icon+" ", iconSt, method)
		x += xui.StringWidth(icon+" ", method)
		label := a.Label
		if label == "" {
			label = a.JobID
		}
		if a.State == AgentRunning && a.Elapsed != "" {
			label += chrome.Sep + a.Elapsed
		}
		box.Print(x, y, components.TruncateToWidth(label, max(textW-(x-2), 1), method), th.Foreground, method)
	}
}

// drawMiddle paints the selected agent's tool-call log.
func (p *Agents) drawMiddle(box *components.Surface, a *AgentEntry) {
	th := p.theme
	method := p.method
	inner := max(box.Size.Height-2, 0)
	title := &layout.BorderLabel{Text: "no agent selected", Style: th.Muted}
	var status *layout.BorderLabel
	if a != nil {
		label := a.Label
		if label == "" {
			label = a.JobID
		}
		title = &layout.BorderLabel{Text: label, Style: th.TitleOrForeground()}
		word := stateWord(a.State)
		if a.State == AgentRunning && a.Elapsed != "" {
			word += chrome.Sep + a.Elapsed
		}
		wordSt := th.Muted
		switch a.State {
		case AgentRunning:
			wordSt = th.ToolName
		case AgentDone:
			wordSt = th.Success
		case AgentFailed:
			wordSt = th.Destructive
		}
		status = &layout.BorderLabel{Text: word, Style: wordSt}
	}
	layout.DrawRoundedBorder(box, layout.BorderRounded, th.Border, title, status, nil, nil, method)

	if a == nil || len(a.Tools) == 0 {
		msg := "no tool calls yet"
		if a == nil {
			msg = "select an agent on the left"
		}
		box.Print(2, 1, components.TruncateToWidth(msg, max(box.Size.Width-4, 1), method), th.Muted, method)
		return
	}

	// The newest row matters most while an agent runs, so the log sticks to
	// the bottom until PageUp/Down releases it.
	rows := min(len(a.Tools), maxToolRows)
	lo := p.toolScroll
	if p.follow {
		lo = max(rows-inner, 0)
	}
	lo = min(max(lo, 0), max(rows-inner, 0))
	p.toolScroll = lo

	textW := max(box.Size.Width-4, 1)
	for row := 0; row < inner && lo+row < rows; row++ {
		c := a.Tools[lo+row]
		y := 1 + row
		x := 2
		box.Print(x, y, chrome.ChildIcon(c.Status)+" ", th.Muted, method)
		x += 2
		name := c.Name
		box.Print(x, y, components.TruncateToWidth(name, max(textW-(x-2), 1), method), th.ToolName, method)
		x += xui.StringWidth(name, method)
		if c.Detail != "" && x < box.Size.Width-2 {
			box.Print(
				x+1,
				y,
				components.TruncateToWidth(c.Detail, max(textW-(x-1), 1), method),
				th.IdentityOrSuccess(),
				method,
			)
		}
	}
}

// drawResults paints the selected agent's result alone (selIdx; -1 when the
// board is empty): a terminal agent reads as one document, not a digest of
// every job. Errors render for failed / cancelled agents.
func (p *Agents) drawResults(box *components.Surface, entries []AgentEntry, selIdx int) {
	th := p.theme
	method := p.method
	inner := max(box.Size.Height-2, 0)
	layout.DrawRoundedBorder(box, layout.BorderRounded, th.Border,
		&layout.BorderLabel{Text: "Result", Style: th.TitleOrForeground()},
		nil, nil, nil, method)

	innerW := max(box.Size.Width-4, 1)
	msg := func(s string) {
		box.Print(2, 1, components.TruncateToWidth(s, max(box.Size.Width-4, 1), method), th.Muted, method)
	}
	if selIdx < 0 || selIdx >= len(entries) {
		msg("no agent selected")
		return
	}
	a := &entries[selIdx]
	text := strings.TrimSpace(a.Result)
	st := th.Muted
	if a.State == AgentFailed || a.State == AgentStopped {
		text, st = strings.TrimSpace(a.Error), th.Destructive
	}
	if text == "" {
		if a.State == AgentRunning {
			msg("agent still running")
		} else {
			msg("no result")
		}
		return
	}

	// Wrap once per (job, text) and cache: results are terminal-only but can
	// be thousands of lines, and Draw runs per frame. Theme switches clear
	// the cache so stale styles never leak into the next frame.
	if a.JobID != p.resJob || text != p.resText {
		p.resWrapped = components.WrapSpans([]components.Span{{Text: text, Style: st}}, innerW, method)
		p.resJob, p.resText = a.JobID, text
	}
	maxScroll := max(len(p.resWrapped)-inner, 0)
	lo := min(max(p.resScroll, 0), maxScroll)
	p.resScroll = lo
	for n := lo; n < min(lo+inner, len(p.resWrapped)); n++ {
		components.PaintSpans(box, 2, 1+n-lo, p.resWrapped[n], method)
	}
}

// resultPage reports whether PgUp/PgDn should scroll the result column: a
// terminal agent's log is frozen, so the document is what the user reads.
func (p *Agents) resultPage() bool {
	if p.selIdx < 0 || p.selIdx >= len(p.agents) {
		return false
	}
	return p.agents[p.selIdx].State != AgentRunning
}
