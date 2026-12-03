package app

import (
	"github.com/yairgd/gdbforge/internal/gdbforge/backend"
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/termforge/platform"
)

// activeCodeWidget returns the CodeWidget buffer Esc / global keys should drive.
func (a *DebuggerApp) activeCodeWidget() *widgets.CodeWidget {
	if cw := a.focusedCode(); cw != nil {
		return cw
	}
	if path := a.Debug().CurrentFile(); path != "" {
		if w, _ := a.bufs.ensure(path); w != nil {
			return w
		}
	}
	if pc := a.bufs.Primary(); pc != nil {
		return pc
	}
	for _, w := range a.bufs.Buffers() {
		if w != nil {
			return w
		}
	}
	return a.layoutCodeWidget()
}

// onEscape leaves insert/normal Esc handling. When AppState.EscToCode is set
// (default), focuses the last non-code/non-gdb pane if one was active, else
// the CodeWidget leaf; otherwise only leaves insert → normal.
func (a *DebuggerApp) onEscape() {
	if a.State().EscToCode() {
		a.activateLastOrCodePane()
		return
	}
	if lay := a.Layout(); lay != nil {
		lay.SetInsertActive(false)
	}
	a.SetMode(platform.ModeNormal)
	a.RequestRedraw()
}

// sendGdbExec sends an execution command on the shared debugger PTY.
// GDB: prefer MI -exec-* so stops update Code via *stopped without dumping a
// CLI source listing into the console. Delve: keep CLI (no MI mapping).
func (a *DebuggerApp) sendGdbExec(cmd string) {
	if a.gdbWidget == nil || cmd == "" || a.backend == nil {
		return
	}
	// Delve queues a resume sent while the target runs (backend drops it too);
	// say why nothing happens.
	if a.backend.WireCLILineTap() && backend.IsRunCmd(cmd) && a.backendSaysRunning() {
		a.gdbWidget.AppendHostLine("target is running: `" + cmd + "` ignored (Ctrl-C to halt first)")
		a.RequestFrame()
		return
	}
	a.backend.ExecUI(backend.CommandEnv{
		Session:  a.GDB(),
		App:      a.State(),
		Inferior: a.Debug(),
	}, cmd)
}
