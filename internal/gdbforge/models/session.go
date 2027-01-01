package models

import (
	"slices"
	"sync"

	"github.com/yairgd/termforge/ptyx"
)

// Session is what the debugger has reported about its processes. Each client owns one.
// Backend queries read it off the UI thread, so the accessors return copies.
type Session struct {
	mu        sync.RWMutex
	inferiors map[int]*Inferior // by debugger number: 1 = i1; Delve and Python have only 1
	current   int
	breaks    []BreakInfo // debugger-wide, not per inferior
}

// Inferior is one process slot of the debugger.
type Inferior struct {
	Info    InferiorInfo
	TTY     *ptyx.TTY // its stdio; nil if it could not be opened
	Threads []Thread
}

// Thread is one thread (Delve: goroutine) of an inferior.
type Thread struct {
	Info   ThreadInfo   // Info.Current marks the selected thread
	Frames []StackFrame // nil: not fetched
}

// NewSession holds inferior 1, which every debugger starts with.
func NewSession() *Session {
	return &Session{inferiors: map[int]*Inferior{1: {Info: InferiorInfo{ID: 1}}}, current: 1}
}

// SetBreakpoints records the debugger's breakpoint list.
func (s *Session) SetBreakpoints(items []BreakInfo) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breaks = slices.Clone(items)
}

// Breakpoints is the last list the debugger reported.
func (s *Session) Breakpoints() []BreakInfo {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.breaks)
}

// inferior returns num's entry, adding it. The caller holds mu.
func (s *Session) inferior(num int) *Inferior {
	inf := s.inferiors[num]
	if inf == nil {
		inf = &Inferior{Info: InferiorInfo{ID: num}}
		s.inferiors[num] = inf
	}
	return inf
}

// Started records a new process of inferior num.
func (s *Session) Started(num int, pid string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inf := s.inferior(num)
	inf.Info.PID, inf.Info.ExitCode, inf.Info.State = pid, "", InferiorStopped
}

// Exited records the end of inferior num's process. GDB sends no exit code for a kill or detach.
func (s *Session) Exited(num int, exitCode string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inf := s.inferior(num)
	state := InferiorExited
	if exitCode == "" {
		state = InferiorNotRun
	}
	inf.Info = InferiorInfo{ID: num, Executable: inf.Info.Executable, State: state, ExitCode: exitCode}
	inf.Threads = nil
}

// SetState marks the live process of inferior num running or stopped; num 0 means all of them.
func (s *Session) SetState(num int, state InferiorState) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, inf := range s.inferiors {
		if (num == 0 || num == id) && inf.Info.PID != "" {
			inf.Info.State = state
		}
	}
}

// SetCurrent records which inferior the debugger has selected.
func (s *Session) SetCurrent(num int) {
	if s == nil || num <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = num
}

// Current is the selected inferior.
func (s *Session) Current() InferiorInfo {
	if s == nil {
		return InferiorInfo{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	info := InferiorInfo{ID: s.current}
	if inf := s.inferiors[s.current]; inf != nil {
		info = inf.Info
	}
	info.Current = true
	return info
}

// Live lists the inferiors that have a process, by number.
func (s *Session) Live() []InferiorInfo {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []InferiorInfo
	for _, inf := range s.inferiors {
		if inf.Info.PID != "" {
			out = append(out, inf.Info)
		}
	}
	slices.SortFunc(out, func(a, b InferiorInfo) int { return a.ID - b.ID })
	return out
}

// Info returns what is known about inferior num.
func (s *Session) Info(num int) (InferiorInfo, bool) {
	if s == nil {
		return InferiorInfo{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	inf := s.inferiors[num]
	if inf == nil {
		return InferiorInfo{}, false
	}
	return inf.Info, true
}

// Report records the debugger's inferior list.
func (s *Session) Report(items []InferiorInfo) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range items {
		if it.Current {
			s.current = it.ID
		}
		it.Current = false // current is kept once, on the session
		s.inferior(it.ID).Info = it
	}
}

// TTY is inferior num's terminal, or nil.
func (s *Session) TTY(num int) *ptyx.TTY {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if inf := s.inferiors[num]; inf != nil {
		return inf.TTY
	}
	return nil
}

// SetTTY gives inferior num a terminal and closes the one it had.
func (s *Session) SetTTY(num int, tty *ptyx.TTY) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inf := s.inferior(num)
	if inf.TTY != tty {
		closeTTY(inf.TTY)
		inf.TTY = tty
	}
}

// Remove drops inferior num and closes its terminal. Inferior 1's terminal stays:
// --tty and ":set inferior-tty" address it for the whole session.
func (s *Session) Remove(num int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inf := s.inferiors[num]
	switch {
	case inf == nil:
	case num == 1:
		inf.Info, inf.Threads = InferiorInfo{ID: 1}, nil
	default:
		closeTTY(inf.TTY)
		delete(s.inferiors, num)
	}
}

// Close closes every terminal gdbforge opened.
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, inf := range s.inferiors {
		if inf.TTY.HasMaster() {
			inf.TTY.Close()
			inf.TTY = nil
		}
	}
}

// closeTTY leaves an external terminal (a path only) alone.
func closeTTY(tty *ptyx.TTY) {
	if tty.HasMaster() {
		tty.Close()
	}
}
