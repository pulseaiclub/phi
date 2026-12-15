package pane

import (
	"fmt"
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

// Board content caps. Draw runs per frame, so the results column truncates
// each summary and the tool log caps its history: the board is an overview,
// and unbounded wrapping would burn CPU for text past the fold. Full results
// live in the transcript and the job store.
const (
	maxResultLines = 10
	maxToolRows    = 1000
)

// Agents is the /agents board: a full-screen three-column overlay. The left
// column groups sub-agents by role, the middle shows the selected agent's
// tool-call log, the right shows every agent's result. Data arrives per frame
// from the editor (projected from the transcript's SubagentStore).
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
	// each left box's window; the results column always re-anchors to the
	// selection.
	toolScroll  int
	roleScroll  [3]int
	rightScroll int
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

// SetTheme updates chrome colors.
func (p *Agents) SetTheme(th components.Theme) { p.theme = th }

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
		p.setSel(len(p.agents) - 1)
	case ke.Code == xui.KeyPageUp:
		p.follow = false
		p.toolScroll = clampScroll(p.toolScroll-p.page(), p.toolLines()-p.viewH)
	case ke.Code == xui.KeyPageDown:
		p.follow = false
		p.toolScroll = clampScroll(p.toolScroll+p.page(), p.toolLines()-p.viewH)
	default:
		ctx.Consume = true
		return
	}
	ctx.ConsumeAndRedraw()
}

func (p *Agents) page() int { return max(p.viewH/2, 1) }

func (p *Agents) setSel(i int) {
	p.sel = min(max(i, 0), max(len(p.agents)-1, 0))
	p.follow = true
	p.toolScroll = 0 // re-anchored when the middle column paints
}

func (p *Agents) clampSel() { p.setSel(p.sel) }

// toolLines is the selected agent's middle-column row count, used to clamp
// manual scrolling between frames.
func (p *Agents) toolLines() int {
	if p.sel < 0 || p.sel >= len(p.agents) {
		return 0
	}
	return len(p.agents[p.sel].Tools)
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

	// Title row: pane name left, live totals right.
	fillRow(&s, 0, w, th.Title)
	s.Print(1, 0, "Agents", th.TitleOrForeground(), ctx.Method)
	summary := boardSummary(entries)
	s.Print(max(w-1-xui.StringWidth(summary, ctx.Method), 1), 0, summary, th.TitleOrForeground(), ctx.Method)

	// Title row above, status row below, and each bordered box spends two
	// rows on its own edges: inner body height = h - 4.
	bodyH := max(h-4, 1)
	p.viewH = bodyH
	leftW, midW := boardColumns(w)
	rightW := max(w-leftW-midW, 10)

	// Board order groups the spawn-order entries by role, so the selection
	// walks explore agents first, then workers, then reviews.
	groups := splitRoleGroups(entries)
	posOf := make(map[string]int, len(entries))
	total := 0
	for gi := range groups {
		for i := range groups[gi].entries {
			posOf[groups[gi].ids[i]] = total
			total++
		}
	}
	selPos, okSel := posOf[keyOf(entries, p.sel)]
	if !okSel {
		selPos = 0
	}

	leftInner := splitHeights(max(bodyH-2*3, 3), groupCounts(groups))
	x := 0
	for gi := range groups {
		box := components.NewSurface(leftW, leftInner[gi]+2, nil)
		p.drawRoleBox(&box, &groups[gi], selPos, posOf)
		s.Children = append(s.Children, components.SubSurface{Origin: components.Point{X: x, Y: 1}, Surface: box})
		x += leftW
	}
	mid := components.NewSurface(midW, bodyH+2, nil)
	p.drawMiddle(&mid, selEntry(entries, p.sel))
	s.Children = append(s.Children, components.SubSurface{Origin: components.Point{X: x, Y: 1}, Surface: mid})
	x += midW
	right := components.NewSurface(rightW, bodyH+2, nil)
	p.drawResults(&right, entries, selPos)
	s.Children = append(s.Children, components.SubSurface{Origin: components.Point{X: x, Y: 1}, Surface: right})

	codeview.PaintStatus(&s, w, h, codeview.Model{
		Theme:  th,
		Status: boardStatus(selPos, total),
		Help:   agentsHelp,
	}, ctx.Method)
	return s
}

// keyOf maps the selection index to the id the board order speaks. Entries
// without a job id (spawn row not parsed yet) still need a stable slot.
func keyOf(entries []AgentEntry, sel int) string {
	if sel < 0 || sel >= len(entries) {
		return ""
	}
	id := entries[sel].JobID
	if id == "" {
		id = fmt.Sprintf("\x00%d", sel)
	}
	return id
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

// boardSummary is the title-row right side: the live totals.
func boardSummary(entries []AgentEntry) string {
	var running, done, failed int
	for _, a := range entries {
		switch a.State {
		case AgentRunning:
			running++
		case AgentDone:
			done++
		case AgentFailed, AgentStopped:
			failed++
		}
	}
	if running+done+failed == 0 {
		return "no sub-agents"
	}
	parts := make([]string, 0, 3)
	if running > 0 {
		parts = append(parts, fmt.Sprintf("%d running", running))
	}
	if done > 0 {
		parts = append(parts, fmt.Sprintf("%d done", done))
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	return strings.Join(parts, chrome.Sep)
}

// boardStatus is the status-row text: where the selection sits.
func boardStatus(selPos, total int) string {
	if total == 0 {
		return "spawn agents with agent_spawn"
	}
	return fmt.Sprintf("agent %d/%d", selPos+1, total)
}

// roleGroup is one left-column box: a role and its entries in spawn order.
type roleGroup struct {
	role    string
	entries []AgentEntry
	ids     []string // keyOf ids aligned with entries, for selection lookup
}

func splitRoleGroups(entries []AgentEntry) []roleGroup {
	groups := []roleGroup{{role: "explore"}, {role: "worker"}, {role: "review"}}
	for i, a := range entries {
		gi := roleSlot(a.Role)
		id := a.JobID
		if id == "" {
			id = fmt.Sprintf("\x00%d", i)
		}
		groups[gi].entries = append(groups[gi].entries, a)
		groups[gi].ids = append(groups[gi].ids, id)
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

// splitHeights divides inner rows among the role boxes, weighted by entry
// count, each at least one row tall.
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
	// Hand back rows when rounding pushed the boxes past the column.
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
// and its agents with the selected one marked.
func (p *Agents) drawRoleBox(box *components.Surface, g *roleGroup, selPos int, posOf map[string]int) {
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
	for i, id := range g.ids {
		if posOf[id] == selPos {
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

// resultBlock is one right-column entry: header plus capped summary lines.
type resultBlock struct {
	header string
	icon   string
	iconSt xui.Style
	lines  []components.RichLine
	more   int
}

// drawResults paints every agent's result, anchored to the selection.
func (p *Agents) drawResults(box *components.Surface, entries []AgentEntry, selPos int) {
	th := p.theme
	method := p.method
	inner := max(box.Size.Height-2, 0)
	done := 0
	for _, a := range entries {
		if a.State == AgentDone {
			done++
		}
	}
	layout.DrawRoundedBorder(box, layout.BorderRounded, th.Border,
		&layout.BorderLabel{Text: "Results", Style: th.TitleOrForeground()},
		&layout.BorderLabel{Text: fmt.Sprintf("%d/%d done", done, len(entries)), Style: th.Muted},
		nil, nil, method)

	if len(entries) == 0 {
		box.Print(2, 1, components.TruncateToWidth("no results", max(box.Size.Width-4, 1), method), th.Muted, method)
		return
	}

	innerW := max(box.Size.Width-4, 1)
	blocks := make([]resultBlock, 0, len(entries))
	heights := make([]int, 0, len(entries))
	for i := range entries {
		a := &entries[i]
		icon, iconSt := agentGlyph(a.State, th)
		header := a.Label
		if header == "" {
			header = a.JobID
		}
		header += chrome.Sep + stateWord(a.State)
		block := resultBlock{
			header: components.TruncateToWidth(header, innerW, method),
			icon:   icon,
			iconSt: iconSt,
		}
		text := strings.TrimSpace(a.Result)
		st := th.Muted
		if a.State == AgentFailed || a.State == AgentStopped {
			text, st = strings.TrimSpace(a.Error), th.Destructive
		}
		if text != "" {
			wrapped := components.WrapSpans([]components.Span{{Text: text, Style: st}}, innerW, method)
			if len(wrapped) > maxResultLines {
				block.more = len(wrapped) - maxResultLines
				wrapped = wrapped[:maxResultLines]
			}
			block.lines = wrapped
		}
		blocks = append(blocks, block)
		heights = append(heights, 1+len(block.lines)+min(block.more, 1)+1) // header + body + (+N) + gap
	}

	// Anchor the window on the selected entry's header line.
	total := 0
	selTop := 0
	for i, hgt := range heights {
		if i == selPos {
			selTop = total
		}
		total += hgt
	}
	lo := min(max(p.rightScroll, 0), max(total-inner, 0))
	if selTop < lo || selTop >= lo+inner {
		lo = selTop
	}
	lo = min(max(lo, 0), max(total-inner, 0))
	p.rightScroll = lo

	y := 1
	skip := lo
	for i := range blocks {
		hgt := heights[i]
		if skip >= hgt {
			skip -= hgt
			continue
		}
		b := &blocks[i]
		if skip == 0 && y < 1+inner {
			paintResultHeader(box, 2, y, innerW, b, method)
			y++
		} else {
			skip--
		}
		for _, line := range b.lines {
			if y >= 1+inner {
				break
			}
			if skip > 0 {
				skip--
				continue
			}
			components.PaintSpans(box, 3, y, line, method)
			y++
		}
		if b.more > 0 && skip == 0 && y < 1+inner {
			box.Print(
				3,
				y,
				components.TruncateToWidth(fmt.Sprintf("… +%d more lines", b.more), innerW, method),
				th.Muted,
				method,
			)
			y++
		} else if b.more > 0 {
			skip--
		}
		if y >= 1+inner {
			break
		}
	}
}

// paintResultHeader draws one result block's leading row.
func paintResultHeader(box *components.Surface, x, y, w int, b *resultBlock, method xui.WidthMethod) {
	box.Print(x, y, b.icon+" ", b.iconSt, method)
	x += xui.StringWidth(b.icon+" ", method)
	box.Print(x, y, components.TruncateToWidth(b.header, max(w-(x-2), 1), method), xui.Style{Bold: true}, method)
}

func clampScroll(scroll, lines int) int {
	if scroll < 0 {
		return 0
	}
	if scroll > lines-1 {
		return max(lines-1, 0)
	}
	return scroll
}

func fillRow(s *components.Surface, y, w int, st xui.Style) {
	bg := xui.Style{Bg: st.Bg}
	for i := range w {
		s.SetCell(i, y, xui.Cell{Char: " ", Width: 1, Style: bg})
	}
}
