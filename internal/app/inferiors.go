package app

import (
	"context"
	"time"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/gdbforge/internal/gdbforge/debugger"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge"
)

type inferiorsUIMsg struct {
	items []models.InferiorInfo
}

// InferiorsVisible reports whether the Inferiors pane is in the current layout.
func (a *DebuggerApp) InferiorsVisible() bool {
	lay, w := a.Layout(), a.debugInfo.InferiorWidget()
	return lay != nil && w != nil && lay.FindLeaf(func(x termforge.Widget) bool { return x == w }) != nil
}

// scheduleInferiors re-queries the list, only while the pane is visible.
func (c *debugInfoCtl) scheduleInferiors() {
	if h := c.host; h != nil && h.InferiorsVisible() {
		c.queryInferiors()
	}
}

// queryInferiors also runs with the pane hidden: the IO tabs follow the list.
func (c *debugInfoCtl) queryInferiors() {
	h := c.host
	if h == nil || h.GdbMcp() == nil || h.Backend() == nil {
		return
	}
	// kgdb: GDB cannot answer while the target runs.
	if d := h.Debug(); d != nil && d.KgdbMode() && d.InferiorRunning() {
		return
	}
	c.inferiorRun.Schedule(c.runInferiors)
}

func (c *debugInfoCtl) runInferiors() {
	h := c.host
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	m := h.GdbMcp()
	// Token queries wait for their own reply; a stop's trailing prompt cannot cut them short.
	q := queryFunc(func(cmd string) (string, error) { return m.QueryToken(ctx, cmd, 3*time.Second) })
	be := h.Backend()
	if be == nil { // session closed meanwhile
		return
	}
	items, ok := be.ListInferiors(ctx, q)
	if !ok {
		return
	}
	if scr := h.Screen(); scr != nil {
		_ = scr.PostEvent(tcell.NewEventInterrupt(inferiorsUIMsg{items: items}))
	}
}

// noteInferiors follows one batch of debugger output.
func (c *debugInfoCtl) noteInferiors(upd debugger.ConsoleUpdate) {
	h := c.host
	if h == nil || c.inferiorW == nil {
		return
	}
	switch {
	case upd.InferiorsChanged:
		c.queryInferiors()
	case upd.Stopped != nil || upd.FrameSelected != nil || upd.InferiorExited:
		c.scheduleInferiors()
	case upd.TargetRunning:
		// Relabel without a query, so stepping costs nothing extra.
		items := c.inferiorW.Items()
		for i := range items {
			if items[i].ThreadID != "" {
				items[i].State, items[i].File, items[i].Line = models.InferiorRunning, "", 0
			}
		}
		c.inferiorW.SetItems(items)
	}
}

func (c *debugInfoCtl) onInferiors(msg inferiorsUIMsg) {
	h := c.host
	if h == nil || c.inferiorW == nil {
		return
	}
	previous := 0 // the current inferior in the list shown until now
	for _, it := range c.inferiorW.Items() {
		if it.Current {
			previous = it.ID
		}
	}
	c.inferiorW.SetItems(msg.items)
	h.SyncIOTabs(msg.items)
	if !h.InferiorsVisible() {
		h.RequestFrame()
		return // startup syncs with the pane hidden: that must not wipe Code
	}
	for _, it := range msg.items {
		if !it.Current {
			continue
		}
		if it.ThreadID == "" {
			h.ClearInferiorViews()
		} else if it.ID != previous && it.State == models.InferiorStopped {
			c.scheduleRefresh()
		}
	}
	h.RequestFrame()
}

func (c *debugInfoCtl) onInferiorActivate(msg events.InferiorActivateMsg) {
	h := c.host
	if h == nil || h.Backend() == nil {
		return
	}
	inf := msg.Inferior
	// The IO tab and the table row follow the click even when GDB cannot switch now.
	if c.inferiorW != nil {
		c.inferiorW.Select(inf.ID)
	}
	h.ShowInferiorTab(inf.ID)
	if c.refuseWhileRunning("switching") {
		return
	}
	h.NoteInferiorSwitch(inf.ID)
	// GDB reports no switch back to the MI client that asked for it.
	h.Processes().SetCurrent(inf.ID)
	h.BumpCodeNav()
	if inf.ThreadID != "" {
		c.activateThread(models.ThreadInfo{ID: inf.ThreadID, File: inf.File, Line: inf.Line, Func: inf.Func})
		c.scheduleRefresh()
	} else {
		h.Backend().SelectInferior(c.cmdEnv(), inf.ID)
		h.ClearInferiorViews()
	}
	c.scheduleInferiors()
}

// refuseWhileRunning reports a running target: sending a command now would interrupt it.
func (c *debugInfoCtl) refuseWhileRunning(what string) bool {
	h := c.host
	if d := h.Debug(); d == nil || !d.InferiorRunning() {
		return false
	}
	c.say("interrupt the program before " + what)
	return true
}

func (c *debugInfoCtl) say(line string) {
	if gw := c.host.GDBWidget(); gw != nil {
		gw.AppendLines([]string{"inferiors: " + line})
		c.host.RequestFrame()
	}
}

func (c *debugInfoCtl) onInferiorRestart(msg events.InferiorRestartMsg) {
	h := c.host
	if h == nil || h.Backend() == nil || c.refuseWhileRunning("restarting") {
		return
	}
	inf := msg.Inferior
	if inf.Executable == "" {
		c.say("no program to run")
		return
	}
	h.BumpCodeNav()
	h.Backend().RestartInferior(c.cmdEnv(), inf.ID, inf.PID != "")
	c.scheduleInferiors()
}

func (a *DebuggerApp) noteInferiors(upd debugger.ConsoleUpdate) { a.debugInfo.noteInferiors(upd) }

// DeadInferior reports a selected inferior with no process (not run / exited): late
// replies are dropped. With the Inferiors pane hidden nothing says so, so never block.
func (a *DebuggerApp) DeadInferior() bool {
	if !a.InferiorsVisible() {
		return false
	}
	state := a.Processes().Current().State
	return state == models.InferiorNotRun || state == models.InferiorExited
}

// ClearInferiorViews drops what showed the previous process. Breakpoints stay.
func (a *DebuggerApp) ClearInferiorViews() {
	a.debugInfo.clearModels()
	a.clearCodePane()
	a.asm.clear()
	a.RequestFrame()
}

func (c *asmCtl) clear() {
	c.hasCtx = false
	if c.widget != nil {
		c.widget.SetContext(nil)
		c.widget.SetItems(nil, "", "", "")
	}
	if c.list != nil {
		c.list.Set(nil, "")
	}
}
