package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/gdbforge/internal/gdb"
	"github.com/yairgd/gdbforge/internal/gdbforge/backend"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugger"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugstate"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/gdbforge/internal/mcp"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
	"github.com/yairgd/termforge/ptyx"
)

type stubInferiorHost struct {
	log   *widgets.OutputWidget
	tabs  *widgets.InferiorTabsWidget
	procs *models.Session
}

func (s *stubInferiorHost) OutputWidget() *widgets.OutputWidget { return s.log }
func (s *stubInferiorHost) IOTabs() *widgets.InferiorTabsWidget { return s.tabs }
func (s *stubInferiorHost) ClipboardIO() termforge.ClipboardIO  { return termforge.ClipboardIO{} }
func (s *stubInferiorHost) State() *platform.AppState           { return nil }
func (s *stubInferiorHost) GDBWidget() *widgets.GDBWidget       { return nil }
func (s *stubInferiorHost) Debug() *debugstate.State            { return nil }
func (s *stubInferiorHost) Backend() backend.Backend            { return nil }
func (s *stubInferiorHost) Processes() *models.Session          { return s.procs }
func (s *stubInferiorHost) GdbMcp() *mcp.GdbMcpService          { return nil }
func (s *stubInferiorHost) PostInterrupt(any)                   {}
func (s *stubInferiorHost) RequestFrame()                       {}

func newIOTestCtl(t *testing.T) (*inferiorIOCtl, *stubInferiorHost, *[]*ptyx.TTY) {
	t.Helper()
	h := &stubInferiorHost{log: widgets.NewOutputWidget(), procs: models.NewSession()}
	c := &inferiorIOCtl{host: h}
	opened := &[]*ptyx.TTY{}
	c.openTTY = func() (*ptyx.TTY, error) {
		tty, err := ptyx.Open()
		if err == nil {
			*opened = append(*opened, tty)
		}
		return tty, err
	}
	h.tabs = c.init(h.log)
	t.Cleanup(func() { c.close(); h.procs.Close() })
	return c, h, opened
}

func infs(current int, ids ...int) []models.InferiorInfo {
	out := make([]models.InferiorInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, models.InferiorInfo{ID: id, Current: id == current})
	}
	return out
}

func slotIDs(c *inferiorIOCtl) []int {
	var ids []int
	for _, it := range c.infos {
		ids = append(ids, it.ID)
	}
	return ids
}

func TestIOTabsSingleInferior(t *testing.T) {
	c, h, opened := newIOTestCtl(t)
	if h.tabs.Selected() != 1 {
		t.Fatalf("i1 must show first, got %d", h.tabs.Selected())
	}
	h.tabs.Show(widgets.LogTabID)
	c.sync(infs(1, 1))
	if len(*opened) != 0 || h.tabs.Selected() != widgets.LogTabID {
		t.Fatalf("opened %d, selected %d", len(*opened), h.tabs.Selected())
	}
}

func TestIOTabsSyncByID(t *testing.T) {
	c, h, opened := newIOTestCtl(t)
	c.sync(infs(1, 1, 3, 7))
	if !slices.Equal(slotIDs(c), []int{1, 3, 7}) || len(*opened) != 2 {
		t.Fatalf("slots %v, opened %d", slotIDs(c), len(*opened))
	}
	h.tabs.Show(7)
	c.sync(infs(1, 1, 3, 7)) // same current: the manual choice stays
	if h.tabs.Selected() != 7 {
		t.Fatalf("manual selection lost: %d", h.tabs.Selected())
	}
	c.sync(infs(3, 1, 3, 7))
	if h.tabs.Selected() != 3 {
		t.Fatalf("follow current: %d", h.tabs.Selected())
	}
	c.sync(infs(1, 1, 7))
	if (*opened)[0].HasMaster() || !(*opened)[1].HasMaster() {
		t.Fatal("only the removed inferior's PTY is closed")
	}
	c.close()
	h.procs.Close()
	if (*opened)[1].HasMaster() {
		t.Fatal("shutdown closes the PTYs")
	}
}

// Inferior 1's PTY stays for the session, even without its tab.
func TestIOTabsLeaveFirstPTYOpen(t *testing.T) {
	c, h, _ := newIOTestCtl(t)
	tty, err := ptyx.Open()
	if err != nil {
		t.Skip(err)
	}
	defer tty.Close()
	h.procs.SetTTY(1, tty)
	c.wire(tty)
	c.sync(infs(2, 2))
	if !tty.HasMaster() {
		t.Fatal("closed inferior 1's PTY")
	}
	if c.mainOut() != c.host.OutputWidget() {
		t.Fatal("without inferior 1 the main tab is the log")
	}
}

func TestIOTabsOpenFailure(t *testing.T) {
	c, h, _ := newIOTestCtl(t)
	c.openTTY = func() (*ptyx.TTY, error) { return nil, errors.New("out of ptys") }
	c.sync(infs(2, 1, 2))
	if !slices.Equal(slotIDs(c), []int{1, 2}) || h.tabs.Selected() != 2 {
		t.Fatalf("slots %v, selected %d", slotIDs(c), h.tabs.Selected())
	}
	for _, id := range []int{2, widgets.LogTabID} {
		h.tabs.Show(id)
		if got := drawnText(h.tabs, 100, 8); !strings.Contains(got, "out of ptys") {
			t.Fatalf("tab %d: %q", id, got)
		}
	}
}

func TestIOTabsAssignFailure(t *testing.T) {
	c, h, _ := newIOTestCtl(t)
	c.sync(infs(1, 1, 2))
	c.onAssignFailed(ttyAssignFailedMsg{id: 2, err: errors.New("no such thread group")})
	for _, id := range []int{2, widgets.LogTabID} {
		h.tabs.Show(id)
		if got := drawnText(h.tabs, 100, 8); !strings.Contains(got, "no such thread group") {
			t.Fatalf("tab %d: %q", id, got)
		}
	}
}

func drawnText(w termforge.Widget, cols, rows int) string {
	g := termforge.NewGrid(cols, rows)
	w.Draw(termforge.NewCanvas(g).WithRect(termforge.NewRect(0, 0, cols, rows)))
	var b strings.Builder
	for y := range rows {
		for x := range cols {
			if r := g.Cells[x][y].Rune; r != 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// stateShell has an AppState, which the run-state bookkeeping needs.
type stateShell struct{ fakeAppShell }

func (stateShell) State() *platform.AppState          { return platform.NewAppState() }
func (stateShell) ClipboardIO() termforge.ClipboardIO { return termforge.ClipboardIO{} }
func (stateShell) RequestFrame()                      {}
func (stateShell) Screen() tcell.Screen               { return nil }

type syncSpyHost struct {
	stubDebugInfoHost
	synced, cleared int
}

func (s *syncSpyHost) SyncIOTabs([]models.InferiorInfo) { s.synced++ }
func (s *syncSpyHost) ClearInferiorViews()              { s.cleared++ }

func TestHiddenInferiorsPaneKeepsCode(t *testing.T) {
	h := &syncSpyHost{}
	c := &debugInfoCtl{host: h, inferiorW: widgets.NewInferiorWidget()}
	c.onInferiors(inferiorsUIMsg{items: infs(1, 1)}) // not run yet: no thread
	if h.synced != 1 || h.cleared != 0 {
		t.Fatalf("synced %d cleared %d", h.synced, h.cleared)
	}
}

func TestPromptWhileRunningKeepsInferiorRunning(t *testing.T) {
	a := &DebuggerApp{appShell: stateShell{}, DebugSession: DebugSession{debug: debugstate.New(nil)}}
	a.console.host = a
	a.debugInfo.host = a
	a.Debug().SetInferiorRunning(true)
	a.console.applyStopAndPromptSideEffects(debugger.ConsoleUpdate{PromptReady: true, TargetRunning: true})
	if !a.Debug().InferiorRunning() {
		t.Fatal("a query's prompt cleared InferiorRunning")
	}
	a.console.applyStopAndPromptSideEffects(debugger.ConsoleUpdate{PromptReady: true})
	if a.Debug().InferiorRunning() {
		t.Fatal("an idle prompt must clear it")
	}
}

// "continue" typed in the GDB console: MI reports only *running, no ^running and no prompt.
func TestConsoleContinueMarksInferiorRunning(t *testing.T) {
	a := &DebuggerApp{appShell: stateShell{}, DebugSession: DebugSession{debug: debugstate.New(nil)}}
	a.console.host = a
	a.debugInfo.host = a
	st := gdb.NewGdbInputState()
	push := func(line string) {
		a.console.applyStopAndPromptSideEffects(debugger.FromGDBUpdate(st.PushRaw(line + "\n")))
	}
	push(`=thread-group-started,id="i1",pid="42"`)
	push(`*running,thread-id="all"`)
	if !a.Debug().InferiorRunning() {
		t.Fatal("*running alone did not mark the inferior running")
	}
	push(`=thread-group-exited,id="i1",exit-code="0"`)
	if a.Debug().InferiorRunning() {
		t.Fatal("still running after the exit")
	}
}

// A tab click and a table click keep tab, row and GDB's inferior together.
func TestInferiorTabAndRowFollowEachOther(t *testing.T) {
	mi, err := ptyx.Open() // takes the commands a switch sends
	if err != nil {
		t.Skip(err)
	}
	defer mi.Close()
	be := backend.NewGDB(&gdb.GDBClient{MI: mi})
	a := &DebuggerApp{appShell: stateShell{}, DebugSession: DebugSession{debug: debugstate.New(nil), backend: be}}
	a.debugInfo.host = a
	a.inferiorIO.host = a
	a.outputWidget = widgets.NewOutputWidget()
	a.ioTabs = a.inferiorIO.init(a.outputWidget)
	a.debugInfo.inferiorW = widgets.NewInferiorWidget()
	items := infs(1, 1, 2)
	a.debugInfo.inferiorW.SetItems(items)
	a.inferiorIO.openTTY = func() (*ptyx.TTY, error) { return nil, errors.New("none") }
	a.inferiorIO.sync(items)
	defer a.inferiorIO.close()

	row := func() int { return a.debugInfo.inferiorW.SelectedRow() }
	a.debugInfo.onInferiorActivate(events.InferiorActivateMsg{Inferior: items[1]})
	if a.ioTabs.Selected() != 2 || a.inferiorIO.current != 2 || row() != 1 {
		t.Fatalf("table click: tab %d current %d row %d", a.ioTabs.Selected(), a.inferiorIO.current, row())
	}

	// Running: GDB cannot switch, the views still follow.
	a.Debug().SetInferiorRunning(true)
	a.ioTabs.Show(1)
	a.pickInferiorTab(1)
	if row() != 0 || a.inferiorIO.current != 2 {
		t.Fatalf("running tab click: row %d current %d", row(), a.inferiorIO.current)
	}
}
