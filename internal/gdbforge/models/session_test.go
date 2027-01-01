package models

import (
	"testing"

	"github.com/yairgd/termforge/ptyx"
)

func openTTY(t *testing.T) *ptyx.TTY {
	t.Helper()
	tty, err := ptyx.Open()
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(tty.Close)
	return tty
}

func TestSessionRemoveKeepsOtherNumbers(t *testing.T) {
	s := NewSession()
	one, two, three := openTTY(t), openTTY(t), openTTY(t)
	s.SetTTY(1, one)
	s.SetTTY(2, two)
	s.SetTTY(3, three)
	s.Remove(2)
	if two.HasMaster() || s.TTY(2) != nil {
		t.Fatal("removed inferior's PTY must close")
	}
	if s.TTY(3) != three || !three.HasMaster() {
		t.Fatal("i3 keeps its number and terminal")
	}
	s.Remove(1)
	if s.TTY(1) != one || !one.HasMaster() {
		t.Fatal("inferior 1's terminal stays")
	}
	s.Close()
	if one.HasMaster() || three.HasMaster() {
		t.Fatal("Close must close every PTY")
	}
}

func stackFunc(s *Session) string {
	fr, _ := s.Stack().At(0)
	return fr.Func
}

func TestSessionThreadsAndStack(t *testing.T) {
	s := NewSession()
	threads := []ThreadInfo{{ID: "1", Current: true}, {ID: "2"}}
	s.SetThreadsAndStack(threads, []StackFrame{{Func: "main"}})
	threads[0].ID = "x"
	if got := s.Threads(); len(got) != 2 || got[0].ID != "1" || stackFunc(s) != "main" {
		t.Fatalf("threads=%v stack=%q", got, stackFunc(s))
	}
	// A selection change keeps the stack until the new one arrives, which replaces it.
	s.SetThreads([]ThreadInfo{{ID: "1"}, {ID: "2", Current: true}})
	if stackFunc(s) != "main" {
		t.Fatalf("stack=%q after a thread refresh", stackFunc(s))
	}
	s.SetStack([]StackFrame{{Func: "worker"}})
	if n := s.Stack().Len(); n != 1 || stackFunc(s) != "worker" {
		t.Fatalf("stack=%q len=%d", stackFunc(s), n)
	}
	s.ClearThreads()
	if s.Threads() != nil || s.Stack().Len() != 0 {
		t.Fatal("ClearThreads must drop threads and stack")
	}
}

func TestSessionStackBeforeThreads(t *testing.T) {
	s := NewSession()
	s.SetStack([]StackFrame{{Func: "isr"}})
	s.SetStack([]StackFrame{{Func: "main"}})
	if s.Threads() != nil || stackFunc(s) != "main" {
		t.Fatalf("threads=%v stack=%q", s.Threads(), stackFunc(s))
	}
	s.SetThreads([]ThreadInfo{{ID: "1", Current: true}})
	if len(s.Threads()) != 1 || stackFunc(s) != "main" {
		t.Fatalf("threads=%v stack=%q", s.Threads(), stackFunc(s))
	}
}

func TestSessionThreadsPerInferior(t *testing.T) {
	s := NewSession()
	s.SetThreadsAndStack([]ThreadInfo{{ID: "1", Current: true}}, []StackFrame{{Func: "parent"}})
	s.SetCurrent(2)
	if s.Threads() != nil || s.Stack().Len() != 0 {
		t.Fatal("i2 must not show i1's threads")
	}
	s.SetThreadsAndStack([]ThreadInfo{{ID: "2", Current: true}}, []StackFrame{{Func: "child"}})
	s.SetCurrent(1)
	if got := s.Threads(); len(got) != 1 || got[0].ID != "1" || s.Stack().Len() != 0 {
		t.Fatalf("i1 threads=%v, frames=%d (only one stack is kept)", got, s.Stack().Len())
	}
	s.Exited(1, "0")
	if s.Threads() != nil {
		t.Fatal("an exited process has no threads")
	}
}

// Refreshes write from worker goroutines while the panes read; run with -race.
func TestSessionThreadsConcurrent(t *testing.T) {
	s := NewSession()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 200 {
			s.SetThreadsAndStack([]ThreadInfo{{ID: "1", Current: true}}, []StackFrame{{Func: "main"}})
			s.SetStack(nil)
		}
	}()
	for range 200 {
		s.Threads()
		s.Stack()
	}
	<-done
}
