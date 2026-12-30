package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/yairgd/gdbforge/internal/gdbforge/backend"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugstate"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/gdbforge/internal/mcp"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
	"github.com/yairgd/termforge/ptyx"
)

// inferiorHost is the narrow surface inferiorIOCtl needs from the composition
// root. DebuggerApp implements it; inferiorIOCtl must not depend on *DebuggerApp.
type inferiorHost interface {
	OutputWidget() *widgets.OutputWidget // the log tab
	IOTabs() *widgets.InferiorTabsWidget
	ClipboardIO() termforge.ClipboardIO
	State() *platform.AppState
	GDBWidget() *widgets.GDBWidget
	Debug() *debugstate.State
	Backend() backend.Backend
	GdbMcp() *mcp.GdbMcpService
	PostInterrupt(payload any)
	RequestFrame()
}

// inferiorSlot is one inferior's tab in the IO pane.
type inferiorSlot struct {
	info models.InferiorInfo
	tty  *ptyx.TTY // nil for inferior 1: GDBClient owns and closes its PTY
	out  *widgets.OutputWidget
}

// inferiorIOCtl owns the program stdio domain: the inferior PTYs, the IO pane
// tabs, and internal/external tty switches.
// DebuggerApp wires it; the ctl owns the domain.
type inferiorIOCtl struct {
	host    inferiorHost
	slots   []*inferiorSlot
	current int                       // GDB's current inferior at the last sync
	openTTY func() (*ptyx.TTY, error) // ptyx.Open; tests replace it
}

// ttyAssignFailedMsg reports a GDB ^error for -inferior-tty-set.
type ttyAssignFailedMsg struct {
	id  int
	err error
}

// init creates the tab of inferior 1 and returns the tabbed IO pane.
func (c *inferiorIOCtl) init(log *widgets.OutputWidget) *widgets.InferiorTabsWidget {
	c.current = 1
	c.slots = []*inferiorSlot{{info: models.InferiorInfo{ID: 1}, out: c.newOutput()}}
	return widgets.NewInferiorTabsWidget(c.tabs(log), 1)
}

func (c *inferiorIOCtl) newOutput() *widgets.OutputWidget {
	out := widgets.NewOutputWidget()
	if c.host != nil {
		out.SetClipboard(c.host.ClipboardIO())
	}
	return out
}

func (c *inferiorIOCtl) slot(id int) *inferiorSlot {
	for _, s := range c.slots {
		if s.info.ID == id {
			return s
		}
	}
	return nil
}

// mainOut is where the program tty, external-tty notice and serial console go:
// inferior 1's tab, or the log once that inferior was removed.
func (c *inferiorIOCtl) mainOut() *widgets.OutputWidget {
	if s := c.slot(1); s != nil {
		return s.out
	}
	if c.host == nil {
		return nil
	}
	return c.host.OutputWidget()
}

func (c *inferiorIOCtl) tabs(log *widgets.OutputWidget) []widgets.IOTab {
	tabs := []widgets.IOTab{{ID: widgets.LogTabID, Title: "log", Out: log}}
	for _, s := range c.slots {
		title := fmt.Sprintf("i%d", s.info.ID)
		if s.info.Executable != "" {
			title += ":" + filepath.Base(s.info.Executable)
		}
		tabs = append(tabs, widgets.IOTab{ID: s.info.ID, Title: title, Out: s.out})
	}
	return tabs
}

// sync matches the tabs to GDB's inferior list by ID.
func (c *inferiorIOCtl) sync(items []models.InferiorInfo) {
	h := c.host
	if h == nil || h.IOTabs() == nil || len(items) == 0 {
		return
	}
	slots := make([]*inferiorSlot, 0, len(items))
	current := c.current
	for _, it := range items {
		s := c.slot(it.ID)
		if s == nil {
			s = c.addSlot(it)
		}
		s.info = it
		slots = append(slots, s)
		if it.Current {
			current = it.ID
		}
	}
	for _, s := range c.slots {
		if !slices.Contains(slots, s) {
			s.release()
		}
	}
	c.slots = slots
	h.IOTabs().SetTabs(c.tabs(h.OutputWidget()))
	// Only on a change, so a tab the user picked stays.
	if current != c.current {
		c.current = current
		h.IOTabs().Show(current)
	}
	h.RequestFrame()
}

func (c *inferiorIOCtl) addSlot(it models.InferiorInfo) *inferiorSlot {
	s := &inferiorSlot{info: it, out: c.newOutput()}
	open := c.openTTY
	if open == nil {
		open = ptyx.Open
	}
	tty, err := open()
	if err != nil {
		c.reportTTY(s, it.ID, err)
		return s
	}
	s.tty = tty
	c.wireTo(s.out, tty)
	if it.PID != "" {
		s.out.AppendHostLine("already running: its output may be on another terminal (a forked child keeps its parent's)")
	}
	c.assign(it.ID, tty.SlaveName())
	return s
}

// assign runs in the background: GDB may be slow to answer.
func (c *inferiorIOCtl) assign(id int, path string) {
	h := c.host
	be, m := h.Backend(), h.GdbMcp()
	if be == nil || m == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		q := queryFunc(func(cmd string) (string, error) { return m.QueryToken(ctx, cmd, 3*time.Second) })
		if err := be.AssignInferiorTTY(ctx, q, id, path); err != nil {
			h.PostInterrupt(ttyAssignFailedMsg{id: id, err: err})
		}
	}()
}

func (c *inferiorIOCtl) onAssignFailed(msg ttyAssignFailedMsg) {
	c.reportTTY(c.slot(msg.id), msg.id, msg.err)
}

// pickInferiorTab switches GDB to the inferior whose IO tab was clicked, as Enter in
// the Inferiors pane does (which also selects the row). The log tab switches nothing.
func (a *DebuggerApp) pickInferiorTab(id int) {
	s := a.inferiorIO.slot(id)
	// Only GDB has inferiors. Always send: with the Inferiors pane hidden, a stop can
	// have moved GDB without us knowing.
	if s == nil || a.backend == nil || a.backend.Kind() != backend.GDB {
		return
	}
	info := s.info
	info.File, info.Line, info.Func = "", 0, "" // may be old: show what GDB answers
	a.debugInfo.onInferiorActivate(events.InferiorActivateMsg{Inferior: info})
}

// reportTTY writes the error to the inferior's tab (if it still has one) and to the log.
func (c *inferiorIOCtl) reportTTY(s *inferiorSlot, id int, err error) {
	h := c.host
	line := fmt.Sprintf("inferior %d has no terminal here: %v", id, err)
	if s != nil {
		s.out.AppendHostLine(line)
	}
	if log := h.OutputWidget(); log != nil {
		log.AppendHostLine(line)
	}
	h.RequestFrame()
}

func (s *inferiorSlot) release() {
	s.out.Detach()
	if s.tty != nil {
		s.tty.Close()
		s.tty = nil
	}
}

// close releases every tab's PTY.
func (c *inferiorIOCtl) close() {
	for _, s := range c.slots {
		s.release()
	}
	c.slots = nil
}

// wire attaches the program PTY (or serial console) to the main tab.
func (c *inferiorIOCtl) wire(tty *ptyx.TTY) { c.wireTo(c.mainOut(), tty) }

func (c *inferiorIOCtl) wireTo(out *widgets.OutputWidget, tty *ptyx.TTY) {
	h := c.host
	if h == nil || out == nil || tty == nil {
		return
	}
	opts := termforge.WireTTYOpts{PostFrame: h.RequestFrame}
	if h.Debug() != nil {
		opts.OnData = func(data string) {
			if gw := h.GDBWidget(); gw != nil && h.Debug().GdbTargetPrint() {
				gw.AppendTargetText(data)
			}
		}
	}
	out.WireInferiorOpts(tty, opts)
}

func (c *inferiorIOCtl) send(tty *ptyx.TTY, send func()) {
	if tty == nil || send == nil {
		return
	}
	if h := c.host; h != nil {
		if st := h.State(); st != nil {
			st.WithPTYOwner(platform.PTYOwnerUI, send)
			return
		}
	}
	send()
}

// unwire stops reading the program PTY into the IO pane.
func (c *inferiorIOCtl) unwire() {
	if out := c.mainOut(); out != nil {
		out.Detach()
	}
}

// markExternal clears the IO pane and notes that stdio is on an external tty.
func (c *inferiorIOCtl) markExternal(path string) {
	c.unwire()
	out := c.mainOut()
	if out == nil {
		return
	}
	out.Clear()
	msg := "stdio: external tty"
	if path != "" {
		msg += " " + path
	}
	msg += " (TUI / real terminal — not this pane)"
	out.AppendHostLine(msg)
}

// rewireInternal attaches the in-process inferior PTY to the IO pane.
func (c *inferiorIOCtl) rewireInternal(tty *ptyx.TTY) {
	out := c.mainOut()
	if tty == nil || out == nil {
		return
	}
	c.unwire()
	out.Clear()
	c.wire(tty)
	out.AppendHostLine("stdio: internal IO pane")
}

// restoreInferiorIO re-attaches the debug session inferior PTY after serial console teardown.
func (a *DebuggerApp) restoreInferiorIO() {
	a.syncInferiorIOView()
}

// wireSerialConsole attaches the UART console leg to the IO pane (in-app minicom).
func (a *DebuggerApp) wireSerialConsole() error {
	tty, err := a.serial.TermTTY()
	if err != nil || tty == nil {
		return err
	}
	a.inferiorIO.unwire()
	out := a.inferiorIO.mainOut()
	if out != nil {
		out.Clear()
	}
	a.inferiorIO.wire(tty)
	if out != nil {
		out.AppendHostLine("serial: console on " + a.serial.Device() + " (IO pane)")
	}
	if a.appShell != nil {
		a.RequestFrame()
	}
	return nil
}
