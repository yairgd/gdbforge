package app

import (
	"path/filepath"
	"strconv"
	"strings"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/commands"
	"github.com/yairgd/termforge/platform"
)

// A tab is a whole DebuggerApp: own backend, widgets, controllers, cmdline and
// layout. The apps share only the termforge.App (screen, event loop, mode), and
// tabHost routes everything the App delivers to the right one:
//
//	keys / mouse / paint  → the active app
//	worker events         → the app that posted them (appMsg, see routedScreen)
type tabHost struct {
	app   *termforge.App
	shell tabShell // app, as far as the host needs it (a fake in tests)
	apps  []*DebuggerApp
	cur   int

	// bar is a termforge tab bar over a model TabWidget that only carries titles
	// (a TabWidget cannot drop a tab, so both are rebuilt when the set changes).
	// It is painted only while there is more than one tab.
	bar     *termforge.TabBarWidget
	model   *termforge.TabWidget
	syncing bool
}

// tabShell is the part of termforge.App the host drives when the active tab changes.
type tabShell interface {
	SetCmdline(w termforge.Widget)
	Mode() platform.Mode
	SetMode(m platform.Mode)
	RequestFrame()
}

func newTabHost(app *termforge.App) *tabHost {
	return &tabHost{app: app, shell: app}
}

var (
	_ termforge.Widget = (*tabHost)(nil)
	_ termforge.AppApi = (*tabHost)(nil)
)

// appMsg carries a worker event to the app that owns it, whichever tab is on screen.
type appMsg struct {
	app  *DebuggerApp
	data any
}

// routedScreen tags every interrupt an app posts with that app. Worker goroutines
// reach the screen through DebuggerApp.Screen, so they need no changes.
type routedScreen struct {
	tcell.Screen
	app *DebuggerApp
}

func (s routedScreen) PostEvent(ev tcell.Event) error {
	if in, ok := ev.(*tcell.EventInterrupt); ok {
		if _, wrapped := in.Data().(appMsg); !wrapped {
			ev = tcell.NewEventInterrupt(appMsg{app: s.app, data: in.Data()})
		}
	}
	return s.Screen.PostEvent(ev)
}

// Screen shadows termforge.App.Screen so posts are routed to this app.
func (a *DebuggerApp) Screen() tcell.Screen {
	if a == nil || a.App == nil {
		return nil
	}
	scr := a.App.Screen()
	if scr == nil {
		return nil
	}
	return routedScreen{Screen: scr, app: a}
}

// PostInterrupt shadows termforge.App.PostInterrupt (same routing).
func (a *DebuggerApp) PostInterrupt(payload any) {
	if scr := a.Screen(); scr != nil {
		_ = scr.PostEvent(tcell.NewEventInterrupt(payload))
	}
}

func (h *tabHost) current() *DebuggerApp { return h.apps[h.cur] }

func (h *tabHost) indexOf(a *DebuggerApp) int {
	for i, t := range h.apps {
		if t == a {
			return i
		}
	}
	return -1
}

// --- termforge.AppApi ---

func (h *tabHost) HandleMouse(ev *tcell.EventMouse) {
	if _, y := ev.Position(); y == 0 && len(h.apps) > 1 && h.bar != nil {
		h.bar.HandleEvent(ev)
		return
	}
	h.current().HandleMouse(ev)
}

func (h *tabHost) HandleInterrupt(ev *tcell.EventInterrupt) {
	if m, ok := ev.Data().(appMsg); ok {
		if h.indexOf(m.app) >= 0 { // a closed tab's late events are dropped
			m.app.HandleInterrupt(tcell.NewEventInterrupt(m.data))
		}
		return
	}
	h.current().HandleInterrupt(ev)
}

func (h *tabHost) HandleTTYResume() {
	for _, t := range h.apps {
		t.HandleTTYResume()
	}
}

// --- termforge.Widget (the workspace fill widget) ---

func (h *tabHost) Size() (int, int) { return 0, 0 }

func (h *tabHost) HandleEvent(ev tcell.Event) { h.current().Tab().HandleEvent(ev) }

func (h *tabHost) Draw(c termforge.Canvas) {
	if len(h.apps) > 1 && h.bar != nil && c.H() > 1 {
		h.bar.Draw(c.WithRect(c.ChildRect(0, 0, c.W(), 1)))
		c = c.WithRect(c.ChildRect(0, 1, c.W(), c.H()-1))
	}
	h.current().Tab().Draw(c)
}

// byMode builds the mode handler the App calls: it runs the active app's own.
func (h *tabHost) byMode(pick func(a *DebuggerApp) termforge.KeyHandler) termforge.KeyHandler {
	return func(ev *tcell.EventKey) bool { return pick(h.current())(ev) }
}

// --- tab operations ---

// tabTitle names an app's tab after the debugged program.
func (a *DebuggerApp) tabTitle() string {
	if p := strings.TrimSpace(a.cfg.Prog); p != "" {
		return filepath.Base(p)
	}
	return a.cfg.Kind
}

func (h *tabHost) rebuildBar() {
	if len(h.apps) < 2 {
		h.bar, h.model = nil, nil
		return
	}
	// Dummy content: TabWidget needs a Layout per tab, the bar only reads titles.
	h.model = termforge.NewTabWidget(h.apps[0].tabTitle(), &termforge.RowLayout{})
	for _, t := range h.apps[1:] {
		h.model.AddTab(t.tabTitle(), &termforge.RowLayout{})
	}
	h.model.SetActive(h.cur)
	h.model.OnSwitch = func(i int) { // bar click
		if !h.syncing {
			h.switchTo(i)
		}
	}
	h.bar = termforge.NewTabBarWidget(h.model)
}

// switchTo makes tab i the active one, carrying the cmdline and mode over.
func (h *tabHost) switchTo(i int) bool {
	if i < 0 || i >= len(h.apps) || i == h.cur {
		return false
	}
	h.current().tabMode = h.shell.Mode()
	h.cur = i
	h.activate()
	return true
}

// activate points the shared App at the current tab.
func (h *tabHost) activate() {
	next := h.current()
	h.shell.SetCmdline(next.cmdWidget)
	mode := next.tabMode
	switch mode {
	case platform.ModeCommand, platform.ModeSearch, platform.ModeCompletion:
		mode = platform.ModeNormal
	}
	h.shell.SetMode(mode)
	if h.model != nil {
		h.syncing = true
		h.model.SetActive(h.cur)
		h.syncing = false
	}
	h.shell.RequestFrame()
}

// newTab starts a second gdbforge session with the same debugger, program and
// arguments, and switches to it.
func (h *tabHost) newTab() error {
	from := h.current()
	from.tabMode = h.shell.Mode()
	child := &DebuggerApp{cfg: from.cfg, version: from.version, child: true, tabs: h, tabMode: platform.ModeInsert}
	child.App = h.app
	child.initControllers()
	if err := child.initBackend(); err != nil {
		return err
	}
	child.commandReg = commands.NewCommandRegistry()
	if err := child.InitB(); err != nil {
		child.closeTab()
		return err
	}
	if from.fileLog != nil && child.ctx.Log != nil {
		child.ctx.Log.AddSink(from.fileLog) // one log file for all tabs
	}
	h.apps = append(h.apps, child)
	h.cur = len(h.apps) - 1
	h.rebuildBar()
	h.activate()
	return nil
}

// gotoTab is :tabnext N / gt with a number: tab N (1-based).
func (h *tabHost) gotoTab(n int) { h.switchTo(n - 1) }

func (h *tabHost) next() { h.switchTo((h.cur + 1) % len(h.apps)) }

func (h *tabHost) prev() { h.switchTo((h.cur - 1 + len(h.apps)) % len(h.apps)) }

// closeApp ends one tab's session. The last tab is not closed here: the caller
// exits the program instead.
func (h *tabHost) closeApp(a *DebuggerApp) {
	i := h.indexOf(a)
	if i < 0 || len(h.apps) < 2 {
		return
	}
	wasCur := i == h.cur
	h.apps = append(h.apps[:i:i], h.apps[i+1:]...)
	switch {
	case wasCur:
		if h.cur >= len(h.apps) {
			h.cur = len(h.apps) - 1
		}
	case i < h.cur:
		h.cur--
	}
	h.rebuildBar()
	h.activate()
	a.closeTab()
}

// exitTab ends this app's session: only its tab while others remain, else the program.
func (a *DebuggerApp) exitTab() {
	if a.tabs != nil && len(a.tabs.apps) > 1 {
		a.tabs.closeApp(a)
		return
	}
	a.Exit()
}

// --- commands ---

func (a *DebuggerApp) OnTabNew(args ...any) {
	if err := a.tabs.newTab(); err != nil {
		a.hostLine("tabnew: " + err.Error())
	}
}

// OnTabNext is :tabnext [N]; with N it jumps to tab N like gt.
func (a *DebuggerApp) OnTabNext(args ...any) {
	if s := joinCmdArgs(args); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			a.tabs.gotoTab(n)
		}
		return
	}
	a.tabs.next()
}

func (a *DebuggerApp) OnTabPrev(args ...any) { a.tabs.prev() }

func (a *DebuggerApp) OnTabClose(args ...any) {
	if len(a.tabs.apps) < 2 {
		a.hostLine("tabclose: last tab (use :q)")
		return
	}
	a.tabs.closeApp(a)
}

// hostLine reports a tab command result in the console of the tab the user is in.
func (a *DebuggerApp) hostLine(msg string) {
	if a.gdbWidget != nil {
		a.gdbWidget.AppendHostLine(msg)
		a.RequestFrame()
	}
}
