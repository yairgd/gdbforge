package app

import (
	"testing"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
)

type fakeShell struct {
	mode   platform.Mode
	cmd    termforge.Widget
	frames int
}

func (f *fakeShell) SetCmdline(w termforge.Widget) { f.cmd = w }
func (f *fakeShell) Mode() platform.Mode           { return f.mode }
func (f *fakeShell) SetMode(m platform.Mode)       { f.mode = m }
func (f *fakeShell) RequestFrame()                 { f.frames++ }

type tabPing struct{ n int }

// testTabs builds n tabs on a fake shell. Each tab records the tabPing events its bus gets.
func testTabs(n int) (*Workbench, *fakeShell, []*DebuggerApp, [][]int) {
	sh := &fakeShell{mode: platform.ModeNormal}
	h := &Workbench{shell: sh}
	got := make([][]int, n)
	for i := 0; i < n; i++ {
		i := i
		a := &DebuggerApp{wb: h, tabMode: platform.ModeInsert}
		a.initControllers() // closeTab runs the controllers' teardown
		a.ctx.Bus = platform.NewEventBus()
		platform.Subscribe(a.ctx.Bus, func(m tabPing) { got[i] = append(got[i], m.n) })
		h.apps = append(h.apps, a)
	}
	h.syncTabs()
	return h, sh, h.apps, got
}

func interrupt(data any) *tcell.EventInterrupt { return tcell.NewEventInterrupt(data) }

func TestRoutedScreenTagsInterruptsWithOwner(t *testing.T) {
	sim := tcell.NewSimulationScreen("UTF-8")
	if err := sim.Init(); err != nil {
		t.Fatal(err)
	}
	defer sim.Fini()
	a := &DebuggerApp{}
	r := routedScreen{Screen: sim, app: a}

	if err := r.PostEvent(interrupt("hello")); err != nil {
		t.Fatal(err)
	}
	m, ok := sim.PollEvent().(*tcell.EventInterrupt).Data().(appMsg)
	if !ok || m.app != a || m.data != "hello" {
		t.Fatalf("got %+v, want appMsg{app, hello}", m)
	}

	// Already tagged (re-posted by the host): not wrapped twice.
	_ = r.PostEvent(interrupt(m))
	if again, ok := sim.PollEvent().(*tcell.EventInterrupt).Data().(appMsg); !ok || again.data != "hello" {
		t.Fatalf("double wrapped: %+v", again)
	}
}

func TestHandleInterruptRoutesToOwnerNotActiveTab(t *testing.T) {
	h, _, apps, got := testTabs(2)
	// Tab 0 is on screen; a worker of tab 1 posts.
	h.HandleInterrupt(interrupt(appMsg{app: apps[1], data: tabPing{7}}))
	if len(got[0]) != 0 || len(got[1]) != 1 || got[1][0] != 7 {
		t.Fatalf("tab0=%v tab1=%v, want event only on tab1", got[0], got[1])
	}
	// An untagged event (e.g. from the App itself) goes to the active tab.
	h.HandleInterrupt(interrupt(tabPing{8}))
	if len(got[0]) != 1 || got[0][0] != 8 {
		t.Fatalf("untagged: tab0=%v", got[0])
	}
}

func TestHandleInterruptDropsClosedTab(t *testing.T) {
	h, _, apps, got := testTabs(2)
	h.closeApp(apps[1])
	h.HandleInterrupt(interrupt(appMsg{app: apps[1], data: tabPing{1}}))
	if len(got[0]) != 0 || len(got[1]) != 0 {
		t.Fatalf("late event of a closed tab was delivered: %v", got)
	}
}

func TestSwitchKeepsModeAndCmdlinePerTab(t *testing.T) {
	h, sh, apps, _ := testTabs(2)
	sh.mode = platform.ModeNormal
	apps[1].tabMode = platform.ModeInsert

	if !h.switchTo(1) || h.cur != 1 || sh.mode != platform.ModeInsert {
		t.Fatalf("cur=%d mode=%v", h.cur, sh.mode)
	}
	if apps[0].tabMode != platform.ModeNormal {
		t.Fatalf("tab0 mode not saved: %v", apps[0].tabMode)
	}
	sh.mode = platform.ModeCommand // typing ':' on tab 1, then gt-like switch
	h.switchTo(0)
	if sh.mode != platform.ModeNormal {
		t.Fatalf("tab0 restored in %v, want Normal", sh.mode)
	}
	h.switchTo(1)
	if sh.mode == platform.ModeCommand {
		t.Fatal("a cmdline mode must not be restored on another tab")
	}
	if h.switchTo(1) || h.switchTo(5) || h.switchTo(-1) {
		t.Fatal("switch to the same or a missing tab must be a no-op")
	}
}

func TestNextPrevWrap(t *testing.T) {
	h, _, _, _ := testTabs(3)
	h.next()
	h.next()
	h.next()
	if h.cur != 0 {
		t.Fatalf("next wraps: cur=%d", h.cur)
	}
	h.prev()
	if h.cur != 2 {
		t.Fatalf("prev wraps: cur=%d", h.cur)
	}
}

func TestCloseAppKeepsActiveTab(t *testing.T) {
	cases := []struct {
		name     string
		cur      int
		closeIdx int
		wantCur  int // index into the remaining tabs
		wantApp  int // which original tab must be active
	}{
		{"close tab left of active", 2, 0, 1, 2},
		{"close tab right of active", 0, 2, 0, 0},
		{"close active in the middle", 1, 1, 1, 2},
		{"close active last", 2, 2, 1, 1},
		{"close active first", 0, 0, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _, apps, _ := testTabs(3)
			h.cur = tc.cur
			h.closeApp(apps[tc.closeIdx])
			if len(h.apps) != 2 || h.cur != tc.wantCur || h.current() != apps[tc.wantApp] {
				t.Fatalf("apps=%d cur=%d active=%p, want cur=%d app=%d",
					len(h.apps), h.cur, h.current(), tc.wantCur, tc.wantApp)
			}
			if !apps[tc.closeIdx].closed {
				t.Fatal("closed tab's session was not torn down")
			}
			if h.indexOf(apps[tc.closeIdx]) >= 0 {
				t.Fatal("closed tab still listed")
			}
		})
	}
}

func TestCloseLastTabIsRefusedAndBarFollowsCount(t *testing.T) {
	h, _, apps, _ := testTabs(2)
	h.syncTabs()
	if h.bar == nil {
		t.Fatal("two tabs must show the bar")
	}
	h.closeApp(apps[0])
	if h.bar != nil {
		t.Fatal("one tab must hide the bar")
	}
	h.closeApp(apps[1]) // the only tab: the caller exits the program instead
	if len(h.apps) != 1 || apps[1].closed {
		t.Fatal("the last tab must not be closed by closeApp")
	}
}

// fakeAppShell stands in for the process in tests that need a non-nil appShell.
type fakeAppShell struct{ appShell }

func (fakeAppShell) RequestFrame() {}

func (fakeAppShell) State() *platform.AppState { return nil }

func (fakeAppShell) Suspend() {}

func TestRootHasOneTabPerApp(t *testing.T) {
	h, _, apps, _ := testTabs(3)
	if h.root.Count() != 3 || h.bar == nil {
		t.Fatalf("tabs=%d bar=%v, want 3 tabs and a bar", h.root.Count(), h.bar != nil)
	}
	h.switchTo(2)
	if h.root.ActiveIndex() != 2 || h.root.Layout() != termforge.Layout(apps[2]) {
		t.Fatalf("root active=%d, want the third app's layout", h.root.ActiveIndex())
	}
	h.closeApp(apps[1])
	if h.root.Count() != 2 || h.root.ActiveIndex() != 1 {
		t.Fatalf("after close: tabs=%d active=%d", h.root.Count(), h.root.ActiveIndex())
	}
}
