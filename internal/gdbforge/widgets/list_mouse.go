package widgets

import (
	tcell "github.com/gdamore/tcell/v2"
	"github.com/yairgd/termforge"
)

// listMouse is the mouse handling shared by the debug list panes (threads, call stack,
// breakpoints): the wheel moves and activates, a press on a row selects it, and the release
// after that press activates (not the press, so a double-click word copy or a drag does not
// activate). down is the press-to-release pairing.
type listMouse struct {
	tw       *termforge.TableWidget
	move     func(delta int)
	activate func()
	down     bool
}

// moveRow moves tw's selection by delta. Without wrap it stops at the first/last row
// (termforge's MoveSelection always wraps).
func moveRow(tw *termforge.TableWidget, delta int, wrap bool) {
	if wrap {
		tw.MoveSelection(delta)
		return
	}
	tw.SetSelectedRow(tw.SelectedRow() + delta) // clamped to the row range
	tw.EnsureRowVisible()
}

// cancel forgets a press whose release will not arrive (the pane lost focus).
func (m *listMouse) cancel() { m.down = false }

func (m *listMouse) handle(e *tcell.EventMouse) {
	if m.tw.TryDoubleClickWord(e) {
		return
	}
	btns := e.Buttons()
	switch {
	case btns&tcell.WheelUp != 0:
		m.move(-1)
		m.activate()
	case btns&tcell.WheelDown != 0:
		m.move(1)
		m.activate()
	case btns&tcell.ButtonPrimary != 0:
		if row, ok := m.tw.HitDataRow(e.Position()); ok {
			m.tw.SetSelectedRow(row)
			m.down = true
		}
	case m.down:
		m.down = false
		if row, ok := m.tw.HitDataRow(e.Position()); ok {
			m.tw.SetSelectedRow(row)
		}
		m.activate()
	}
}
