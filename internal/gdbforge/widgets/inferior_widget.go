package widgets

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	tcell "github.com/gdamore/tcell/v2"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugstate"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
)

const doubleClickTime = 400 * time.Millisecond

// InferiorWidget shows GDB inferiors; ">" marks the current one.
//
//	j/k, Up/Down or wheel — move selection only
//	Enter / click — ActivateInferior
//	r / double-click — restart the inferior
type InferiorWidget struct {
	*termforge.TableWidget
	state *debugstate.State

	items []models.InferiorInfo

	mouse listMouse // click handling of the list

	clickRow  int // last press, to spot a double-click
	clickAt   time.Time
	swallowUp bool // the rest of a double-click must not activate again
}

func NewInferiorWidget() *InferiorWidget {
	tw := termforge.NewTableWidget(platform.NewAppContext())
	tw.PaneName = "Inferiors"
	tbl := tw.Table()
	tbl.SetShowHeader(true)
	tbl.SetGutter(2)
	tbl.AddColumn("  ID")
	tbl.AddColumn("PID")
	tbl.AddColumn("Executable")
	tbl.AddColumn("State")
	tbl.AddColumn("Location")

	w := &InferiorWidget{TableWidget: tw}
	w.mouse = listMouse{tw: tw, move: w.move, activate: w.activateSelected}
	tw.SetRowStyleFunc(w.rowStyle)
	tw.SetFill(w.fillTable)
	w.initKeyBindings()
	return w
}

func (w *InferiorWidget) SetAppState(st *debugstate.State) { w.state = st }

func (w *InferiorWidget) initKeyBindings() {
	w.BindKeyFunc("up", func(args ...any) { w.move(-1) }, "<Up>", "k")
	w.BindKeyFunc("down", func(args ...any) { w.move(1) }, "<Down>", "j")
	w.BindKeyFunc("scroll-left", func(args ...any) { w.PanLeft() }, "<Left>")
	w.BindKeyFunc("scroll-right", func(args ...any) { w.PanRight() }, "<Right>")
	w.BindKeyFunc("activate", func(args ...any) { w.activateSelected() }, "<Enter>", "<C-m>")
	w.BindKeyFunc("restart", func(args ...any) { w.restartSelected() }, "r")
}

func (w *InferiorWidget) rowStyle(lineIdx int) tcell.Style {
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
	if lineIdx >= 0 && lineIdx < len(w.items) && w.items[lineIdx].Current {
		bg := w.state.StackBreakColor()
		return st.Bold(true).Background(bg).Foreground(platform.ContrastColor(bg))
	}
	return st
}

func (w *InferiorWidget) move(delta int) {
	if len(w.items) == 0 {
		return
	}
	moveRow(w.TableWidget, delta, w.state != nil && w.state.ListWrap())
}

func (w *InferiorWidget) activateSelected() {
	row := w.SelectedRow()
	if row < 0 || row >= len(w.items) {
		return
	}
	w.Publish(events.InferiorActivateMsg{Inferior: w.items[row]})
}

func (w *InferiorWidget) restartSelected() {
	row := w.SelectedRow()
	if row < 0 || row >= len(w.items) {
		return
	}
	w.Publish(events.InferiorRestartMsg{Inferior: w.items[row]})
}

// doubleClick handles the second press on a row; the first one went to listMouse.
func (w *InferiorWidget) doubleClick(e *tcell.EventMouse) bool {
	if e.Buttons()&tcell.ButtonPrimary == 0 {
		done := w.swallowUp
		w.swallowUp = false
		return done
	}
	if w.swallowUp {
		return true
	}
	if w.mouse.down {
		return false // drag of the same press
	}
	row, ok := w.HitDataRow(e.Position())
	if !ok {
		return false
	}
	if row == w.clickRow && e.When().Sub(w.clickAt) < doubleClickTime {
		w.clickAt, w.swallowUp = time.Time{}, true
		w.SetSelectedRow(row)
		w.restartSelected()
		return true
	}
	w.clickRow, w.clickAt = row, e.When()
	return false
}

// SetItems replaces the rows. The selection follows GDB's current inferior when
// that changes, and otherwise stays on the same inferior.
func (w *InferiorWidget) SetItems(items []models.InferiorInfo) {
	selID := 0
	if row := w.SelectedRow(); row >= 0 && row < len(w.items) {
		selID = w.items[row].ID
	}
	oldCur, newCur := currentInferiorID(w.items), currentInferiorID(items)
	if newCur != 0 && newCur != oldCur {
		selID = newCur
	}
	w.items = append([]models.InferiorInfo(nil), items...)
	w.ResetHorizontalPan()
	sel := 0
	for i, it := range w.items {
		if it.ID == selID {
			sel = i
			break
		}
	}
	w.SetSelectedRow(sel)
	w.EnsureRowVisible()
}

// Select moves the selection to inferior id; it activates nothing.
func (w *InferiorWidget) Select(id int) {
	for i, it := range w.items {
		if it.ID == id {
			w.SetSelectedRow(i)
			w.EnsureRowVisible()
			return
		}
	}
}

func currentInferiorID(items []models.InferiorInfo) int {
	for _, it := range items {
		if it.Current {
			return it.ID
		}
	}
	return 0
}

func (w *InferiorWidget) fillTable(t *termforge.Table) {
	if len(w.items) == 0 {
		t.AddRow("no inferiors")
		return
	}
	for _, it := range w.items {
		mark := " "
		if it.Current {
			mark = ">"
		}
		exe := "-"
		if it.Executable != "" {
			exe = filepath.Base(it.Executable)
		}
		loc := "-"
		if it.File != "" && it.Line > 0 {
			loc = fmt.Sprintf("%s:%d", filepath.Base(it.File), it.Line)
		}
		pid := it.PID
		if pid == "" {
			pid = "-"
		}
		t.AddRow(fmt.Sprintf("%s %d", mark, it.ID), pid, exe, inferiorStateText(it), loc)
	}
}

func inferiorStateText(it models.InferiorInfo) string {
	if it.State == "" {
		return "-"
	}
	if it.State != models.InferiorExited || it.ExitCode == "" {
		return string(it.State)
	}
	code := it.ExitCode
	// GDB reports the exit code in octal with a leading 0 ("010" is 8).
	if n, err := strconv.ParseInt(code, 0, 64); err == nil {
		code = strconv.FormatInt(n, 10)
	}
	return string(it.State) + " " + code
}

func (w *InferiorWidget) HandleEvent(ev tcell.Event) {
	switch e := ev.(type) {
	case *tcell.EventMouse:
		// listMouse activates on the wheel; here the wheel only moves.
		switch {
		case e.Buttons()&tcell.WheelUp != 0:
			w.move(-1)
		case e.Buttons()&tcell.WheelDown != 0:
			w.move(1)
		default:
			if !w.doubleClick(e) {
				w.mouse.handle(e)
			}
		}
	case *tcell.EventKey:
		w.HandleFocusKey(e)
	}
}

func (w *InferiorWidget) SetFocused(focused bool) {
	w.TableWidget.SetFocused(focused)
	if !focused {
		w.mouse.cancel()
	}
}

func (w *InferiorWidget) Items() []models.InferiorInfo {
	return append([]models.InferiorInfo(nil), w.items...)
}

func (w *InferiorWidget) LinesForTest() []string {
	tbl := w.Table()
	tbl.ClearRows()
	w.fillTable(tbl)
	out := make([]string, tbl.NumRows())
	for i := range out {
		out[i] = tbl.RowDisplayLine(i)
	}
	return out
}
