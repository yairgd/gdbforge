package app

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/commands"
	"github.com/yairgd/termforge/platform"
)

// Workbench is the process shell above the debug sessions:
//
//	termforge.App          loop, screen, mode, clipboard
//	└── Workbench          the open DebuggerApps, mode dispatch, tab bar, -serve
//	    └── TabWidget      one tab per DebuggerApp
//	        └── DebuggerApp    one debug session, a termforge.Layout over its own TileLayout
//
// A DebuggerApp reaches the App only through appShell (see appHost). The Workbench
// routes everything the App delivers to the right session:
//
//	keys / mouse / paint  → the active app
//	worker events         → the app that posted them (appMsg, see routedScreen)
type Workbench struct {
	app    *termforge.App
	shell  tabShell // app, as far as the workbench needs it (a fake in tests)
	apps   []*DebuggerApp
	cur    int
	closed bool

	// root has one tab per app (a TabWidget cannot drop a tab, so root and bar are
	// rebuilt when the set changes, see syncTabs). The bar is painted only while
	// there is more than one tab.
	root    *termforge.TabWidget
	bar     *termforge.TabBarWidget
	syncing bool
}

// tabShell is the part of termforge.App the workbench drives when the active tab changes.
type tabShell interface {
	SetCmdline(w termforge.Widget)
	Mode() platform.Mode
	SetMode(m platform.Mode)
	RequestFrame()
}

// appShell is what a DebuggerApp needs from the process. It is embedded in
// DebuggerApp, so a.RequestFrame(), a.State() … work as if it still embedded the App.
type appShell interface {
	RequestFrame()
	RequestRedraw()
	Exit()
	State() *platform.AppState
	Mode() platform.Mode
	SetMode(m platform.Mode)
	ClipboardIO() termforge.ClipboardIO
	Screen() tcell.Screen // posts through it are tagged with the owning app (routedScreen)
	PostInterrupt(payload any)
	Suspend()                          // gdbforge itself (Ctrl-Z)
	RunForeground(argv []string) error // a program that owns the terminal until it exits
}

// appHost gives one DebuggerApp the App's services; only Screen and PostInterrupt
// differ, so worker events come back to that app.
type appHost struct {
	*termforge.App
	owner *DebuggerApp
}

func (h appHost) Screen() tcell.Screen {
	scr := h.App.Screen()
	if scr == nil {
		return nil
	}
	return routedScreen{Screen: scr, app: h.owner}
}

func (h appHost) PostInterrupt(payload any) {
	if scr := h.Screen(); scr != nil {
		_ = scr.PostEvent(tcell.NewEventInterrupt(payload))
	}
}

// NewWorkbench starts the first session and the terminal. version is the link-time
// stamp from package main (":b about" shows "not for release" for "dev").
func NewWorkbench(cfg SessionConfig, version string) (*Workbench, error) {
	first := &DebuggerApp{cfg: cfg, version: version}
	first.initControllers()
	// Start the debugger before tcell Init() so a missing gdb/dlv binary
	// exits on the normal terminal (cgdb-style) instead of leaving alt-screen on.
	if err := first.initBackend(); err != nil {
		return nil, err
	}
	app := termforge.NewApp()
	wb := &Workbench{app: app, shell: app}
	app.Api = wb
	app.State().SetEqualAlways(true)
	// The workspace fills the screen; the cmdline is a pinned 1-row leaf at the
	// bottom of each app's tree, so the line above it is that split's own separator.
	app.AddWidget(wb)
	wb.registerModeHandlers()
	first.joinWorkbench(wb)
	if err := first.InitB(); err != nil {
		first.closeTab()
		app.Close()
		return nil, err
	}
	wb.apps = []*DebuggerApp{first}
	wb.syncTabs()
	app.SetCmdline(first.cmdWidget) // later tabs take it over in activate
	return wb, nil
}

// joinWorkbench wires a new session to the process.
func (a *DebuggerApp) joinWorkbench(wb *Workbench) {
	a.wb = wb
	a.appShell = appHost{App: wb.app, owner: a}
	a.commandReg = commands.NewCommandRegistry()
}

// registerModeHandlers installs one handler per mode for the whole App; each runs the active app's own.
func (h *Workbench) registerModeHandlers() {
	for _, m := range []struct {
		mode platform.Mode
		key  func(a *DebuggerApp) termforge.KeyHandler
	}{
		{platform.ModeNormal, func(a *DebuggerApp) termforge.KeyHandler { return a.handleNormalKey }},
		{platform.ModeInsert, func(a *DebuggerApp) termforge.KeyHandler { return a.handleInsertKey }},
		{platform.ModeCommand, func(a *DebuggerApp) termforge.KeyHandler { return a.handleCommandKey }},
		{platform.ModeSearch, func(a *DebuggerApp) termforge.KeyHandler { return a.handleSearchKey }},
		{platform.ModeCompletion, func(a *DebuggerApp) termforge.KeyHandler { return a.handleCompletionKey }},
		{platform.ModeLua, func(a *DebuggerApp) termforge.KeyHandler { return a.lua.handleKey }},
	} {
		key := m.key
		h.app.RegisterModeHandler(m.mode, h.byMode(func(a *DebuggerApp) termforge.KeyHandler { return a.withGlobalKeys(key(a)) }))
	}
}

// Run is the event loop; it returns when the program exits.
func (h *Workbench) Run() { h.app.Run() }

// Close ends the whole program: every session, then the terminal.
func (h *Workbench) Close() {
	if h.closed {
		return
	}
	h.closed = true
	if len(h.apps) > 0 {
		h.apps[0].saveCmdlineHistoryOnQuit()
	}
	for _, a := range append([]*DebuggerApp(nil), h.apps...) {
		a.closeTab()
	}
	h.app.Close()
}

// RESTHandler is the -serve handler; it drives the first session.
func (h *Workbench) RESTHandler() http.Handler { return h.apps[0].RESTHandler() }

var (
	_ termforge.Widget = (*Workbench)(nil)
	_ termforge.AppApi = (*Workbench)(nil)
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

// Screen is nil-safe (tests, a session not yet joined to a workbench).
func (a *DebuggerApp) Screen() tcell.Screen {
	if a == nil || a.appShell == nil {
		return nil
	}
	return a.appShell.Screen()
}

// PostInterrupt posts payload to the UI thread, tagged with this app (see appHost).
func (a *DebuggerApp) PostInterrupt(payload any) {
	if scr := a.Screen(); scr != nil {
		_ = scr.PostEvent(tcell.NewEventInterrupt(payload))
	}
}

func (h *Workbench) current() *DebuggerApp { return h.apps[h.cur] }

func (h *Workbench) indexOf(a *DebuggerApp) int {
	for i, t := range h.apps {
		if t == a {
			return i
		}
	}
	return -1
}

// --- termforge.AppApi ---

func (h *Workbench) HandleMouse(ev *tcell.EventMouse) {
	if _, y := ev.Position(); y == 0 && len(h.apps) > 1 && h.bar != nil {
		h.bar.HandleEvent(ev)
		return
	}
	h.current().HandleMouse(ev)
}

func (h *Workbench) HandleInterrupt(ev *tcell.EventInterrupt) {
	if m, ok := ev.Data().(appMsg); ok {
		if h.indexOf(m.app) >= 0 { // a closed tab's late events are dropped
			m.app.HandleInterrupt(tcell.NewEventInterrupt(m.data))
		}
		return
	}
	h.current().HandleInterrupt(ev)
}

func (h *Workbench) HandleTTYResume() {
	for _, t := range h.apps {
		t.HandleTTYResume()
	}
}

// --- termforge.Widget (the workspace fill widget) ---

func (h *Workbench) Size() (int, int) { return 0, 0 }

func (h *Workbench) HandleEvent(ev tcell.Event) { h.root.HandleEvent(ev) }

func (h *Workbench) Draw(c termforge.Canvas) {
	if len(h.apps) > 1 && h.bar != nil && c.H() > 1 {
		h.bar.Draw(c.WithRect(c.ChildRect(0, 0, c.W(), 1)))
		c = c.WithRect(c.ChildRect(0, 1, c.W(), c.H()-1))
	}
	h.root.Draw(c)
}

// byMode builds the mode handler the App calls: it runs the active app's own.
func (h *Workbench) byMode(pick func(a *DebuggerApp) termforge.KeyHandler) termforge.KeyHandler {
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

// syncTabs rebuilds root (one tab per app) and the bar after the set of apps changed.
func (h *Workbench) syncTabs() {
	h.root = termforge.NewTabWidget(h.apps[0].tabTitle(), h.apps[0])
	for _, t := range h.apps[1:] {
		h.root.AddTab(t.tabTitle(), t)
	}
	h.root.SetActive(h.cur)
	h.root.OnSwitch = func(i int) { // bar click
		if !h.syncing {
			h.switchTo(i)
		}
	}
	h.bar = nil
	if len(h.apps) > 1 {
		h.bar = termforge.NewTabBarWidget(h.root)
	}
}

// switchTo makes tab i the active one, carrying the cmdline and mode over.
func (h *Workbench) switchTo(i int) bool {
	if i < 0 || i >= len(h.apps) || i == h.cur {
		return false
	}
	h.current().tabMode = h.shell.Mode()
	h.cur = i
	h.activate()
	return true
}

// activate points the shared App at the current tab.
func (h *Workbench) activate() {
	next := h.current()
	h.shell.SetCmdline(next.cmdWidget)
	mode := next.tabMode
	switch mode {
	case platform.ModeCommand, platform.ModeSearch, platform.ModeCompletion:
		mode = platform.ModeNormal
	}
	h.shell.SetMode(mode)
	h.syncing = true
	h.root.SetActive(h.cur)
	h.syncing = false
	h.shell.RequestFrame()
}

// newTab starts a second gdbforge session with the same debugger, program and
// arguments, and switches to it.
func (h *Workbench) newTab() error {
	from := h.current()
	from.tabMode = h.shell.Mode()
	cfg := from.cfg
	cfg.LogFile = "" // the new tab shares the first one's log sink (below), not its own file
	child := &DebuggerApp{cfg: cfg, version: from.version, tabMode: platform.ModeInsert}
	child.initControllers()
	if err := child.initBackend(); err != nil {
		return err
	}
	child.joinWorkbench(h)
	if err := child.InitB(); err != nil {
		child.closeTab()
		return err
	}
	if from.fileLog != nil && child.ctx.Log != nil {
		child.ctx.Log.AddSink(from.fileLog) // one log file for all tabs
	}
	h.apps = append(h.apps, child)
	h.cur = len(h.apps) - 1
	h.syncTabs()
	h.activate()
	return nil
}

// gotoTab is :tabnext N / gt with a number: tab N (1-based).
func (h *Workbench) gotoTab(n int) { h.switchTo(n - 1) }

func (h *Workbench) next() { h.switchTo((h.cur + 1) % len(h.apps)) }

func (h *Workbench) prev() { h.switchTo((h.cur - 1 + len(h.apps)) % len(h.apps)) }

// closeApp ends one tab's session. The last tab is not closed here: the caller
// exits the program instead.
func (h *Workbench) closeApp(a *DebuggerApp) {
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
	h.syncTabs()
	h.activate()
	a.closeTab()
}

// exitTab ends this app's session: only its tab while others remain, else the program.
func (a *DebuggerApp) exitTab() {
	if a.wb != nil && len(a.wb.apps) > 1 {
		a.wb.closeApp(a)
		return
	}
	a.Exit()
}

// --- commands ---

func (a *DebuggerApp) OnTabNew(args ...any) {
	if err := a.wb.newTab(); err != nil {
		a.hostLine("tabnew: " + err.Error())
	}
}

// OnTabNext is :tabnext [N]; with N it jumps to tab N like gt.
func (a *DebuggerApp) OnTabNext(args ...any) {
	if s := joinCmdArgs(args); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			a.wb.gotoTab(n)
		}
		return
	}
	a.wb.next()
}

func (a *DebuggerApp) OnTabPrev(args ...any) { a.wb.prev() }

func (a *DebuggerApp) OnTabClose(args ...any) {
	if len(a.wb.apps) < 2 {
		a.hostLine("tabclose: last tab (use :q)")
		return
	}
	a.wb.closeApp(a)
}

// hostLine reports a tab command result in the console of the tab the user is in.
func (a *DebuggerApp) hostLine(msg string) {
	if a.gdbWidget != nil {
		a.gdbWidget.AppendHostLine(msg)
		a.RequestFrame()
	}
}

// --- termforge.Layout: a DebuggerApp is the content of one tab ---

func (a *DebuggerApp) BuildLayout(c termforge.Canvas) {
	if lay := a.Layout(); lay != nil {
		lay.BuildLayout(c)
	}
}

func (a *DebuggerApp) HandleEvent(ev tcell.Event) {
	if lay := a.Layout(); lay != nil {
		lay.HandleEvent(ev)
	}
}

func (a *DebuggerApp) Draw(c termforge.Canvas) {
	if lay := a.Layout(); lay != nil {
		lay.Draw(c)
	}
	if a.compView != nil { // the wildmenu floats over the workspace
		a.compView.Draw(c.WithRect(a.compRect(c)))
	}
}

func (a *DebuggerApp) Size() (int, int) { return 0, 0 }

var _ termforge.Layout = (*DebuggerApp)(nil)
