package app

import (
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/termforge"
)

// Named leaf marks on the active split tree (workspace role names).
const (
	leafMarkCode = "code"
	leafMarkGDB  = "gdb"
	leafMarkAsm  = "asm"
	// leafMarkLast is the Esc restore target when the user last focused a pane
	// that is neither Code nor GDB (breakpoints, callstack, …). Focusing Code
	// clears it; focusing GDB leaves it unchanged.
	leafMarkLast = "last"
)

const widgetJumpMax = 32

// LayoutShell owns gdbforge workspace policy above a termforge.TileLayout:
// pane marks, placement, focus activation (Code/GDB/last), layout apply, and
// focused-pane widget swap / jump-back.
//
// It does not own debugger domain state (breakpoints, stops, threads, …).
// Generic pane operations stay on the layout — callers use Layout(), which
// returns it concretely so nothing here forwards.
//
// LayoutShell is the split-tree policy layer; the DebuggerApp that embeds it is
// the termforge.Layout a Workbench tab shows (workbench.go).
type LayoutShell struct {
	lay        *termforge.TileLayout
	host       layoutHost
	widgetJump []termforge.NodeWidget
}

func initLayoutShell(app *DebuggerApp, lay *termforge.TileLayout) {
	if app == nil {
		return
	}
	app.lay = lay
	app.host = app
}

// Layout returns the split layout for direct pane, focus and mark operations.
// Typed concretely so callers need no assertion.
//
// Returns nil before the shell is wired. Callers must nil-check: only some
// TileLayout methods guard a nil receiver, so the navigation and split calls
// panic on a nil layout.
func (w *LayoutShell) Layout() *termforge.TileLayout {
	if w == nil {
		return nil
	}
	return w.lay
}

func isCodeWidget(w termforge.Widget) bool {
	_, ok := w.(*widgets.CodeWidget)
	return ok
}

// isCodeSlot is the startup code leaf: Logo / Code, or single-pane Assembly
// when there is no dedicated :vs asm / :sp asm leaf.
func isCodeSlot(w termforge.Widget) bool {
	if isCodeWidget(w) {
		return true
	}
	if _, ok := w.(*widgets.LogoWidget); ok {
		return true
	}
	return isAssemblyWidget(w)
}

// isSourceCodeSlot is a leaf that shows source (or the logo placeholder).
func isSourceCodeSlot(w termforge.Widget) bool {
	if isCodeWidget(w) {
		return true
	}
	_, ok := w.(*widgets.LogoWidget)
	return ok
}
