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
	Processes() *models.Session // owns the inferior PTYs; nil with no client
	GdbMcp() *mcp.GdbMcpService
	PostInterrupt(payload any)
	RequestFrame()
}

// inferiorIOCtl owns the program stdio domain: the IO pane tabs and internal/external
// tty switches. The PTYs belong to the debugger client's models.Session.
// DebuggerApp wires it; the ctl owns the domain.
type inferiorIOCtl struct {
	host    inferiorHost
	outs    map[int]*widgets.OutputWidget // by inferior number
	infos   []models.InferiorInfo         // tab order and titles, as last synced
	current int                           // GDB's current inferior at the last sync
	openTTY func() (*ptyx.TTY, error)     // ptyx.Open; tests replace it
}

// ttyAssignFailedMsg reports a GDB ^error for -inferior-tty-set.
type ttyAssignFailedMsg struct {
	id  int
	err error
}

// init creates the tab of inferior 1 and returns the tabbed IO pane.
func (c *inferiorIOCtl) init(log *widgets.OutputWidget) *widgets.InferiorTabsWidget {
	c.current = 1
	c.infos = []models.InferiorInfo{{ID: 1}}
	c.outs = map[int]*widgets.OutputWidget{1: c.newOutput()}
	return widgets.NewInferiorTabsWidget(c.tabs(log), 1)
}

func (c *inferiorIOCtl) newOutput() *widgets.OutputWidget {
	out := widgets.NewOutputWidget()
	if c.host != nil {
		out.SetClipboard(c.host.ClipboardIO())
	}
	return out
}

func (c *inferiorIOCtl) info(id int) (models.InferiorInfo, bool) {
	for _, it := range c.infos {
		if it.ID == id {
			return it, true
		}
	}
	return models.InferiorInfo{}, false
}

// mainOut is where the program tty, external-tty notice and serial console go:
// inferior 1's tab, or the log once that inferior was removed.
func (c *inferiorIOCtl) mainOut() *widgets.OutputWidget {
	if out := c.outs[1]; out != nil {
		return out
	}
	if c.host == nil {
		return nil
	}
	return c.host.OutputWidget()
}

func (c *inferiorIOCtl) tabs(log *widgets.OutputWidget) []widgets.IOTab {
	tabs := []widgets.IOTab{{ID: widgets.LogTabID, Title: "log", Out: log}}
	for _, it := range c.infos {
		title := fmt.Sprintf("i%d", it.ID)
		if it.Executable != "" {
			title += ":" + filepath.Base(it.Executable)
		}
		tabs = append(tabs, widgets.IOTab{ID: it.ID, Title: title, Out: c.outs[it.ID]})
	}
	return tabs
}

// sync records GDB's inferior list and matches the tabs to it by ID.
func (c *inferiorIOCtl) sync(items []models.InferiorInfo) {
	h := c.host
	if h == nil || h.IOTabs() == nil || len(items) == 0 {
		return
	}
	h.Processes().Report(items)
	current := c.current
	listed := map[int]bool{}
	for _, it := range items {
		listed[it.ID] = true
		if c.outs[it.ID] == nil {
			c.addTab(it)
		}
		if it.Current {
			current = it.ID
		}
	}
	for id := range c.outs {
		if !listed[id] {
			c.release(id)
		}
	}
	c.infos = slices.Clone(items)
	h.IOTabs().SetTabs(c.tabs(h.OutputWidget()))
	// Only on a change, so a tab the user picked stays.
	if current != c.current {
		c.current = current
		h.IOTabs().Show(current)
	}
	h.RequestFrame()
}

// addTab creates its tab and, but for inferior 1, its terminal.
func (c *inferiorIOCtl) addTab(it models.InferiorInfo) {
	out := c.newOutput()
	c.outs[it.ID] = out
	if it.ID == 1 {
		return
	}
	open := c.openTTY
	if open == nil {
		open = ptyx.Open
	}
	tty, err := open()
	if err != nil {
		c.reportTTY(it.ID, err)
		return
	}
	c.host.Processes().SetTTY(it.ID, tty)
	c.wireTo(out, tty)
	if it.PID != "" {
		out.AppendHostLine("already running: its output may be on another terminal (a forked child keeps its parent's)")
	}
	c.assign(it.ID, tty.SlaveName())
}

// release detaches a removed inferior's widget before its PTY closes.
func (c *inferiorIOCtl) release(id int) {
	c.outs[id].Detach()
	delete(c.outs, id)
	c.host.Processes().Remove(id)
}

// close detaches every tab; the client closes the PTYs.
func (c *inferiorIOCtl) close() {
	for _, out := range c.outs {
		out.Detach()
	}
	c.outs, c.infos = nil, nil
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
	c.reportTTY(msg.id, msg.err)
}

// pickInferiorTab switches GDB to the inferior whose IO tab was clicked, as Enter in
// the Inferiors pane does (which also selects the row). The log tab switches nothing.
func (a *DebuggerApp) pickInferiorTab(id int) {
	info, ok := a.inferiorIO.info(id)
	// Only GDB has inferiors. Always send: with the Inferiors pane hidden, a stop can
	// have moved GDB without us knowing.
	if !ok || a.backend == nil || a.backend.Kind() != backend.GDB {
		return
	}
	info.File, info.Line, info.Func = "", 0, "" // may be old: show what GDB answers
	a.debugInfo.onInferiorActivate(events.InferiorActivateMsg{Inferior: info})
}

// reportTTY writes the error to the inferior's tab (if it still has one) and to the log.
func (c *inferiorIOCtl) reportTTY(id int, err error) {
	h := c.host
	line := fmt.Sprintf("inferior %d has no terminal here: %v", id, err)
	if out := c.outs[id]; out != nil {
		out.AppendHostLine(line)
	}
	if log := h.OutputWidget(); log != nil {
		log.AppendHostLine(line)
	}
	h.RequestFrame()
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
