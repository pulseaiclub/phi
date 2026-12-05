package pane

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pulseaiclub/xui"

	"github.com/pulseaiclub/phi/internal/components"
	"github.com/pulseaiclub/phi/internal/components/codeview"
	"github.com/pulseaiclub/phi/internal/editbuf"
)

// armedAction is the dangerous action waiting behind a dirty guard: the first
// key press warns and arms, the immediate repeat commits.
type armedAction int

const (
	armNone armedAction = iota
	armClose
	armReload
)

// caret is the pane's caret in buffer coordinates.
func (p *Code) caret() editbuf.Loc {
	return editbuf.Loc{Line: p.line, Col: p.col}
}

// apply moves the caret to an edit's result and refreshes everything the edit
// invalidated.
func (p *Code) apply(ctx *components.EventContext, c editbuf.Loc) {
	p.line, p.col = c.Line, c.Col
	p.afterEdit(ctx)
}

// hlLiveMax caps live re-highlighting. The lexer costs ~30µs per line, so
// refreshing a 300-line file on every keystroke stays inside a frame budget;
// bigger files keep their loaded colors until insert mode ends or the file
// saves, and only the colors lag — never the text or the caret.
const hlLiveMax = 300

// afterEdit re-derives everything an edit stale-dates: highlight, search
// caches, caret bounds, scroll.
func (p *Code) afterEdit(ctx *components.EventContext) {
	if p.buf.LineCount() <= hlLiveMax {
		p.hl = codeview.Highlight(p.abs, p.buf.Lines(), p.styles)
	} else {
		p.hlStale = true
	}
	p.lowered = nil
	p.matches = nil
	p.clamp()
	p.reveal()
	ctx.ConsumeAndRedraw()
}

// refreshHighlight re-lexes the buffer unless it already matches the content.
func (p *Code) refreshHighlight() {
	if !p.hlStale {
		return
	}
	p.hl = codeview.Highlight(p.abs, p.buf.Lines(), p.styles)
	p.hlStale = false
}

// exitInsert hands the keys back to the viewer and catches up on any
// highlight the big-file edit budget deferred.
func (p *Code) exitInsert(ctx *components.EventContext) {
	p.insert = false
	p.refreshHighlight()
	ctx.ConsumeAndRedraw()
}

// enterInsert starts edit mode with the caret at col. A selection cannot
// survive typing: it is dropped, not grown.
func (p *Code) enterInsert(col int) {
	p.insert = true
	p.selecting = false
	p.col = clampCol(p.lineText(), col)
	p.reveal()
}

// insertCol is where i/I/A put the caret before the first keystroke.
func (p *Code) insertCol(r rune) int {
	switch r {
	case 'I':
		return firstNonBlank(p.lineText())
	case 'A':
		return len(p.lineText())
	}
	return p.col
}

// openLine is o/O: split out a fresh line below or above the caret line, park
// the caret on it, and start typing — the new line inherits the indentation.
func (p *Code) openLine(ctx *components.EventContext, below bool) {
	c := editbuf.Loc{Line: p.line, Col: 0}
	if below {
		c = p.buf.Newline(editbuf.Loc{Line: p.line, Col: len(p.lineText())})
	} else {
		c = p.buf.Newline(c)
	}
	p.line, p.col = c.Line, c.Col
	if !below {
		p.moveLine(-1)
		p.col = 0
	}
	p.enterInsert(p.col)
	p.afterEdit(ctx)
}

// handleInsertKey consumes keys while the caret writes text. Navigation
// mirrors the viewer so scrolling never costs the edit position.
func (p *Code) handleInsertKey(ctx *components.EventContext, e xui.KeyEvent) {
	switch e.Code {
	case xui.KeyEscape:
		p.exitInsert(ctx)
	case xui.KeyEnter:
		p.apply(ctx, p.buf.Newline(p.caret()))
	case xui.KeyBackspace:
		p.apply(ctx, p.buf.Backspace(p.caret()))
	case xui.KeyDelete:
		p.apply(ctx, p.buf.DeleteForward(p.caret()))
	case xui.KeyTab:
		p.apply(ctx, p.buf.Tab(p.caret()))
	case xui.KeyUp:
		p.moveLine(-1)
		ctx.ConsumeAndRedraw()
	case xui.KeyDown:
		p.moveLine(1)
		ctx.ConsumeAndRedraw()
	case xui.KeyPageUp:
		p.moveLine(-p.page())
		ctx.ConsumeAndRedraw()
	case xui.KeyPageDown:
		p.moveLine(p.page())
		ctx.ConsumeAndRedraw()
	case xui.KeyHome:
		p.col = 0
		p.reveal()
		ctx.ConsumeAndRedraw()
	case xui.KeyEnd:
		p.col = len(p.lineText())
		p.reveal()
		ctx.ConsumeAndRedraw()
	case xui.KeyLeft:
		if e.Mods&(xui.ModCtrl|xui.ModAlt) != 0 {
			p.wordBackward()
		} else {
			p.moveCol(-1)
		}
		ctx.ConsumeAndRedraw()
	case xui.KeyRight:
		if e.Mods&(xui.ModCtrl|xui.ModAlt) != 0 {
			p.wordForward()
		} else {
			p.moveCol(1)
		}
		ctx.ConsumeAndRedraw()
	case xui.KeyRune:
		p.insertRune(ctx, e)
	default:
		ctx.Consume = true
	}
}

// insertRune routes modified runes: the ctrl chords are editor commands, the
// alt chords are readline's word motion, and ctrl+anything else is not text.
func (p *Code) insertRune(ctx *components.EventContext, e xui.KeyEvent) {
	switch {
	case e.Mods.Has(xui.ModCtrl):
		switch e.Rune {
		case 's', 'S':
			p.notify(p.save())
			ctx.ConsumeAndRedraw()
		case 'z', 'Z':
			p.undoEdit(ctx)
		case 'r', 'R':
			p.redoEdit(ctx)
		default:
			ctx.Consume = true
		}
	case e.Mods.Has(xui.ModAlt):
		switch e.Rune {
		case 'b':
			p.wordBackward()
			ctx.ConsumeAndRedraw()
		case 'f':
			p.wordForward()
			ctx.ConsumeAndRedraw()
		default:
			ctx.Consume = true
		}
	default:
		p.apply(ctx, p.buf.Type(p.caret(), e.Rune))
	}
}

// undoEdit steps the buffer back one edit group and rides the returned caret.
func (p *Code) undoEdit(ctx *components.EventContext) string {
	c, ok := p.buf.Undo()
	if !ok {
		ctx.ConsumeAndRedraw()
		return "nothing to undo"
	}
	p.apply(ctx, c)
	return ""
}

// redoEdit re-applies the most recently undone group.
func (p *Code) redoEdit(ctx *components.EventContext) string {
	c, ok := p.buf.Redo()
	if !ok {
		ctx.ConsumeAndRedraw()
		return "nothing to redo"
	}
	p.apply(ctx, c)
	return ""
}

// wordForward is w: the next word boundary, or the next line's first word
// when the caret line has none left.
func (p *Code) wordForward() {
	col := editbuf.WordForward(p.lineText(), p.col)
	if col >= len(p.lineText()) && p.line < p.buf.LineCount()-1 {
		p.jumpToLine(p.line + 1)
		return
	}
	p.col = clampCol(p.lineText(), col)
	p.reveal()
}

// wordBackward is b: the previous word boundary, or the previous line's first
// word when the caret line has none before the caret.
func (p *Code) wordBackward() {
	col := editbuf.WordBackward(p.lineText(), p.col)
	if col == 0 && p.line > 0 {
		p.jumpToLine(p.line - 1)
		return
	}
	p.col = col
	p.reveal()
}

// save writes the buffer back in the file's original shape. An mtime moved
// since the load means someone else — often the agent — changed the file, and
// clobbering that from a stale pane is not a decision a keypress should make.
func (p *Code) save() string {
	if p.abs == "" || p.loadErr != "" {
		return "no file open"
	}
	if st, err := os.Stat(p.abs); err == nil && !st.ModTime().Equal(p.modTime) {
		return "changed on disk since opened — R reloads, save skipped"
	}
	// The trailing newline is appended before the CRLF rewrite so every line
	// ending, the last one included, matches the file's convention.
	content := p.buf.Text()
	if p.finalNL && content != "" {
		content += "\n"
	}
	if p.crlf {
		content = strings.ReplaceAll(content, "\n", "\r\n")
	}
	if err := writeFileAtomic(p.abs, content); err != nil {
		return "save failed: " + err.Error()
	}
	if st, err := os.Stat(p.abs); err == nil {
		p.modTime = st.ModTime()
	}
	p.buf.MarkSaved()
	p.refreshHighlight()
	return "saved " + p.rel
}

// reload re-reads the file from disk, discarding in-pane edits. The read runs
// before any state changes, so a failed reload keeps the current buffer.
func (p *Code) reload(ctx *components.EventContext, armed armedAction) string {
	if p.abs == "" {
		ctx.ConsumeAndRedraw()
		return "no file open"
	}
	ft, err := readFileText(p.abs)
	if err != nil {
		ctx.ConsumeAndRedraw()
		return loadMessage(p.cwd, err)
	}
	if p.buf.Dirty() && armed != armReload {
		// Same bargain as closing: warn once, then let the repeat commit.
		p.armed = armReload
		ctx.ConsumeAndRedraw()
		return "discard edits and reload? press R again"
	}
	line := p.line
	p.adopt(ft, p.abs)
	p.jumpToLine(clampLine(line, p.buf.LineCount()))
	p.afterEdit(ctx)
	return "reloaded " + p.rel
}

// writeFileAtomic writes content through a sibling temp file and a rename, so
// a crash mid-write cannot leave half a file behind. The original mode is
// preserved across the rename.
func writeFileAtomic(path, content string) error {
	mode := fs.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".phi-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	// No-op once the rename succeeds; otherwise the temp file goes away.
	defer os.Remove(name)
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close() // the rename never happens; the error that matters is err
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}
