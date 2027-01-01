package app

import (
	"testing"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/gdbforge/internal/gdb"
	"github.com/yairgd/gdbforge/internal/gdbforge/backend"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugger"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugstate"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

// An "exited" stop clears the breakpoint model only when no other process is alive.
func TestExitedStopKeepsBreakpointsWhileOthersAlive(t *testing.T) {
	for _, others := range []bool{true, false} {
		a := newLocationLeafApp()
		a.appShell = noScreenShell{}
		a.debug = &debugstate.State{}
		in := gdb.NewGdbInputState()
		if others {
			in.PushRaw("=thread-group-started,id=\"i1\",pid=\"10\"\n")
		}
		a.backend = &backend.GDBBackend{Input: in}
		a.breaks.host = a
		a.breaks.list = &models.BreakpointList{}
		a.breaks.list.MergeFromGDB([]models.BreakInfo{{Number: 1, File: "/tmp/a.c", Line: 3}})
		a.debugInfo.host = procsHost{a, in.Procs} // no client to own the tree
		a.debugInfo.setStackFrames([]models.StackFrame{{Func: "main"}})
		a.dlv.host = a

		a.onGdbStopped(&debugger.StopInfo{Reason: "exited-normally"})

		if kept := len(a.breaks.list.Items()) == 1; kept != others {
			t.Fatalf("others=%v: breakpoints kept=%v", others, kept)
		}
		if n := len(a.debugInfo.Stack().Items()); n != 0 {
			t.Fatalf("others=%v: stale stack, %d frames", others, n)
		}
	}
}

type procsHost struct {
	*DebuggerApp
	procs *models.Session
}

func (h procsHost) Processes() *models.Session { return h.procs }

// noScreenShell lets the armed Threads/Stack refresh finish with nowhere to post.
type noScreenShell struct{ fakeAppShell }

func (noScreenShell) Screen() tcell.Screen { return nil }
