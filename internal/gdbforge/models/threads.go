package models

import "slices"

// SetThreads records the current inferior's threads. A fetched stack stays with its thread.
func (s *Session) SetThreads(items []ThreadInfo) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inferior(s.current).setThreads(items)
}

// SetStack records the selected thread's stack; nil drops it.
func (s *Session) SetStack(frames []StackFrame) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setStack(frames)
}

// SetThreadsAndStack is both at once, so a reader never sees one without the other.
func (s *Session) SetThreadsAndStack(items []ThreadInfo, frames []StackFrame) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inferior(s.current).setThreads(items)
	s.setStack(frames)
}

// ClearThreads drops the current inferior's threads and stack.
func (s *Session) ClearThreads() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inferior(s.current).Threads = nil
}

// Threads lists the current inferior's threads.
func (s *Session) Threads() []ThreadInfo {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	inf := s.inferiors[s.current]
	if inf == nil {
		return nil
	}
	var out []ThreadInfo
	for _, th := range inf.Threads {
		if th.Info.ID != "" {
			out = append(out, th.Info)
		}
	}
	return out
}

// Stack is a copy of the current inferior's fetched stack; never nil.
func (s *Session) Stack() *CallStack {
	out := &CallStack{}
	if s == nil {
		return out
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if inf := s.inferiors[s.current]; inf != nil {
		_, frames := inf.stack()
		out.Set(frames)
	}
	return out
}

// setStack keeps one stack in the whole tree, so none can go stale. The caller holds mu.
func (s *Session) setStack(frames []StackFrame) {
	for _, inf := range s.inferiors {
		for i := range inf.Threads {
			inf.Threads[i].Frames = nil
		}
	}
	if len(frames) == 0 {
		return
	}
	inf := s.inferior(s.current)
	inf.thread("").Frames = slices.Clone(frames)
}

func (inf *Inferior) setThreads(items []ThreadInfo) {
	owner, frames := inf.stack()
	inf.Threads = nil
	for _, it := range items {
		inf.Threads = append(inf.Threads, Thread{Info: it})
	}
	if frames != nil {
		inf.thread(owner).Frames = frames
	}
}

// stack is the fetched stack and the id of its thread.
func (inf *Inferior) stack() (string, []StackFrame) {
	for _, th := range inf.Threads {
		if th.Frames != nil {
			return th.Info.ID, th.Frames
		}
	}
	return "", nil
}

// thread finds id, or with "" the selected thread. A stop can bring a frame before any
// thread is known (kgdb, Delve): it then goes under a thread without an id.
func (inf *Inferior) thread(id string) *Thread {
	for i := range inf.Threads {
		if th := &inf.Threads[i]; (id != "" && th.Info.ID == id) || (id == "" && th.Info.Current) {
			return th
		}
	}
	inf.Threads = append(inf.Threads, Thread{Info: ThreadInfo{Current: id == ""}})
	return &inf.Threads[len(inf.Threads)-1]
}
