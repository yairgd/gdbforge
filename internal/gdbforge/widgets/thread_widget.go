package widgets

import (
	"fmt"
	"path/filepath"
	"time"

	tcell "github.com/gdamore/tcell/v2"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugstate"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
)

// ThreadWidget shows GDB threads.
//
//	j/k or Up/Down — move selection and ActivateThread (like Enter)
//	wheel — same as j/k (Code / GDB follow the selected thread)
//	Enter / click — ActivateThread
type ThreadWidget struct {
	*termforge.TableWidget
	state *debugstate.State

	items []models.ThreadInfo

	mouse       listMouse // click handling of the list
	lastActID   string
	lastActTime time.Time
}

func NewThreadWidget() *ThreadWidget {
	tw := termforge.NewTableWidget(platform.NewAppContext())
	tw.PaneName = "Threads"
	tbl := tw.Table()
	tbl.SetShowHeader(false)
	tbl.SetGutter(2)
	tbl.AddColumn("ID")
	tbl.AddColumn("State")
	tbl.AddColumn("Loc")

	w := &ThreadWidget{TableWidget: tw}
	w.mouse = listMouse{tw: tw, move: w.move, activate: w.activateSelected}
	tw.SetRowStyleFunc(w.rowStyle)
	tw.SetFill(w.fillTable)
	w.initKeyBindings()
	return w
}

func (w *ThreadWidget) SetAppState(st *debugstate.State) { w.state = st }

func (w *ThreadWidget) initKeyBindings() {
	w.BindKeyFunc("up", func(args ...any) { w.move(-1); w.activateSelected() }, "<Up>", "k")
	w.BindKeyFunc("down", func(args ...any) { w.move(1); w.activateSelected() }, "<Down>", "j")
	w.BindKeyFunc("scroll-left", func(args ...any) { w.PanLeft() }, "<Left>")
	w.BindKeyFunc("scroll-right", func(args ...any) { w.PanRight() }, "<Right>")
	w.BindKeyFunc("activate", func(args ...any) { w.activateSelected() }, "<Enter>", "<C-m>")
}

func (w *ThreadWidget) rowStyle(lineIdx int) tcell.Style {
	st := tcell.StyleDefault
	if len(w.items) == 0 {
		return st.Foreground(w.state.MutedColor())
	}
	if lineIdx == w.SelectedRow() {
		bg := w.state.MarkDimColor()
		if w.Focused() {
			bg = w.state.MarkColor()
		}
		return st.Bold(true).Background(bg).Foreground(platform.ContrastColor(bg))
	}
	if w.isCurrentThread(lineIdx) && w.atProgramPoint(lineIdx) {
		bg := w.state.StackBreakColor()
		return st.Bold(true).Background(bg).Foreground(platform.ContrastColor(bg))
	}
	return st
}

func (w *ThreadWidget) atProgramPoint(lineIdx int) bool {
	if w.state == nil || lineIdx < 0 || lineIdx >= len(w.items) {
		return false
	}
	it := w.items[lineIdx]
	return sameSourceLoc(it.File, it.Line, w.state.StopFile(), w.state.StopLine())
}

func (w *ThreadWidget) isCurrentThread(lineIdx int) bool {
	if lineIdx < 0 || lineIdx >= len(w.items) {
		return false
	}
	return w.items[lineIdx].Current
}

func (w *ThreadWidget) move(delta int) {
	if len(w.items) == 0 {
		return
	}
	moveRow(w.TableWidget, delta, w.state != nil && w.state.ListWrap())
}

func (w *ThreadWidget) activateSelected() {
	if len(w.items) == 0 {
		return
	}
	row := w.SelectedRow()
	if row < 0 || row >= len(w.items) {
		return
	}
	th := w.items[row]
	now := time.Now()
	if th.ID == w.lastActID && now.Sub(w.lastActTime) < 300*time.Millisecond {
		return
	}
	w.lastActID = th.ID
	w.lastActTime = now
	w.Publish(events.ThreadActivateMsg{Thread: th})
}

func (w *ThreadWidget) SetItems(items []models.ThreadInfo) {
	prevID := ""
	row := w.SelectedRow()
	if row >= 0 && row < len(w.items) {
		prevID = w.items[row].ID
	}
	prevCur := currentThreadID(w.items)
	w.items = append([]models.ThreadInfo(nil), items...)
	w.ResetHorizontalPan()
	// The highlight follows the debugger when its current thread moves (inferior switch).
	if cur := currentThreadID(w.items); cur != prevCur || prevID == "" {
		prevID = cur
	}
	sel := 0
	for i, it := range w.items {
		if it.ID == prevID {
			sel = i
			break
		}
	}
	w.SetSelectedRow(sel)
	w.EnsureRowVisible()
}

func currentThreadID(items []models.ThreadInfo) string {
	for _, it := range items {
		if it.Current {
			return it.ID
		}
	}
	return ""
}

func (w *ThreadWidget) fillTable(t *termforge.Table) {
	if len(w.items) == 0 {
		t.AddRow("no threads")
		return
	}
	for _, it := range w.items {
		loc := "-"
		if it.File != "" && it.Line > 0 {
			loc = fmt.Sprintf("%s:%d", filepath.Base(it.File), it.Line)
		}
		state := it.State
		if state == "" {
			state = "-"
		}
		t.AddRow(it.ID, state, loc)
	}
}

func (w *ThreadWidget) HandleEvent(ev tcell.Event) {
	switch e := ev.(type) {
	case *tcell.EventMouse:
		w.mouse.handle(e)
	case *tcell.EventKey:
		w.HandleFocusKey(e)
	}
}

func (w *ThreadWidget) SetFocused(focused bool) {
	w.TableWidget.SetFocused(focused)
	if !focused {
		w.mouse.cancel()
	}
}

func (w *ThreadWidget) Selected() int { return w.SelectedRow() }

func (w *ThreadWidget) Items() []models.ThreadInfo {
	return append([]models.ThreadInfo(nil), w.items...)
}

func (w *ThreadWidget) LinesForTest() []string {
	tbl := w.Table()
	tbl.ClearRows()
	w.fillTable(tbl)
	if len(w.items) == 0 {
		return []string{"no threads"}
	}
	out := make([]string, tbl.NumRows())
	for i := 0; i < tbl.NumRows(); i++ {
		out[i] = tbl.RowDisplayLine(i)
	}
	return out
}

func (w *ThreadWidget) ViewportLeftForTest() int {
	return w.HorizontalPan()
}
