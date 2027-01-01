package serialmux

import (
	"sync"
	"testing"

	"github.com/creack/pty"
)

// These fail only under -race.

func TestCloseWhilePumpsStart(t *testing.T) {
	for range 20 {
		master, slave, err := pty.Open()
		if err != nil {
			t.Skip(err)
		}
		m, err := Open(slave.Name(), 115200)
		if err != nil {
			t.Skip("serialmux open on pty:", err)
		}
		m.Close()
		m.wg.Wait()
		_ = slave.Close()
		_ = master.Close()
	}
}

// Lua switches the line from a worker while the UI thread reports debugger state.
func TestSwitchWhileStateReported(t *testing.T) {
	m := &Mux{gdbLeg: &leg{}, gdbPumpOn: true}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			m.BeginDebugEntry()
			m.SwitchToGDB()
			m.SwitchToConsole()
		}
	}()
	for range 100 {
		m.OnDebuggerState(true, false, false)
		m.OnDebuggerState(false, false, true)
	}
	wg.Wait()
	if got := m.Owner(); got != OwnerTerminal {
		t.Fatalf("owner=%v after SwitchToConsole", got)
	}
}
