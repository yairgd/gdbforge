package backend

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-delve/delve/service/api"

	"github.com/yairgd/gdbforge/internal/dlv"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge/platform"
)

func (b *DLVBackend) rpcClient() *dlv.Client {
	c := b.client()
	if c == nil || c.RPC == nil {
		return nil
	}
	return c
}

// idleRPCClient is rpcClient for read-only refreshes. While the target runs,
// Delve blocks such calls until the next stop, and they run on the UI thread
// (e.g. `c` typed twice: the second resume starts before the stop refresh
// finishes), so report "busy" instead.
func (b *DLVBackend) idleRPCClient() (c *dlv.Client, busy bool) {
	c = b.rpcClient()
	if c == nil {
		return nil, false
	}
	if running, ok := c.TargetRunning(); ok && running {
		return c, true
	}
	return c, false
}

// targetBusy reports a running target. Selecting a frame/goroutine then would
// block on Delve until the next stop (rpc on the UI thread, or a CLI line
// queued behind `continue`), leaving Ctrl-C unanswered.
func (b *DLVBackend) targetBusy() bool {
	_, busy := b.idleRPCClient()
	return busy
}

// boundedRPC runs fn but stops waiting when ctx ends, so a stalled Delve call
// cannot freeze the caller. The call itself finishes in the background.
func boundedRPC[T any](ctx context.Context, fn func() (T, bool)) (T, bool) {
	type res struct {
		v  T
		ok bool
	}
	ch := make(chan res, 1)
	go func() {
		v, ok := fn()
		ch <- res{v, ok}
	}()
	select {
	case r := <-ch:
		return r.v, r.ok
	case <-ctx.Done():
		var zero T
		return zero, false
	}
}

func (b *DLVBackend) FetchBreakpoints(ctx context.Context, q Querier) ([]models.BreakInfo, bool) {
	if c, busy := b.idleRPCClient(); c != nil {
		if busy {
			return nil, false
		}
		return boundedRPC(ctx, func() ([]models.BreakInfo, bool) {
			bps, err := c.RPC.ListBreakpoints(false)
			if err != nil {
				return nil, false
			}
			return dlv.BreakpointsFromAPI(bps), true
		})
	}
	if q == nil {
		return nil, false
	}
	raw, err := q.Query(ctx, "breakpoints")
	if err != nil {
		return nil, false
	}
	items := dlv.ParseBreakpoints(raw)
	low := strings.ToLower(raw)
	if len(items) == 0 {
		if strings.Contains(low, "no breakpoints") {
			return items, true
		}
		if strings.Contains(low, "breakpoint") {
			return nil, false
		}
		return nil, false
	}
	return items, true
}

func (b *DLVBackend) RefreshThreadsAndStack(ctx context.Context, q Querier, log LogFn) ([]models.ThreadInfo, []models.StackFrame, bool, bool) {
	if c, busy := b.idleRPCClient(); c != nil {
		if busy {
			return nil, nil, false, false
		}
		type out struct {
			th []models.ThreadInfo
			fr []models.StackFrame
			a  bool
			b  bool
		}
		r, ok := boundedRPC(ctx, func() (out, bool) {
			th, fr, a, bb := b.refreshThreadsAndStackRPC(c, log)
			return out{th, fr, a, bb}, true
		})
		if !ok {
			return nil, nil, false, false
		}
		return r.th, r.fr, r.a, r.b
	}
	return ThreadsAndStack(ctx, DLV, q, log)
}

func (b *DLVBackend) refreshThreadsAndStackRPC(c *dlv.Client, log LogFn) ([]models.ThreadInfo, []models.StackFrame, bool, bool) {
	st, err := c.RPC.GetState()
	if err != nil {
		if log != nil {
			log("threads", err.Error())
		}
		return nil, nil, false, false
	}
	gid := dlv.CurrentGoroutineID(st)
	gs, _, err := c.RPC.ListGoroutines(0, 256)
	if err != nil {
		if log != nil {
			log("threads", err.Error())
		}
		return nil, nil, false, false
	}
	if len(gs) == 0 {
		return nil, nil, false, false
	}
	threads := dlv.GoroutinesFromAPI(gs, gid)
	var frames []models.StackFrame
	var stackOK bool
	if gid != 0 {
		if stack, err := c.RPC.Stacktrace(gid, 50, 0, api.StacktraceSimple, nil); err == nil {
			frames = dlv.StackFromAPI(stack)
			stackOK = len(frames) > 0
		} else if log != nil {
			log("callstack", err.Error())
		}
	}
	return threads, frames, true, stackOK
}

func (b *DLVBackend) CurrentFrame(ctx context.Context, q Querier) (models.StackFrame, bool) {
	if c, busy := b.idleRPCClient(); c != nil {
		if busy {
			return models.StackFrame{}, false
		}
		return boundedRPC(ctx, func() (models.StackFrame, bool) {
			st, err := c.RPC.GetState()
			if err != nil {
				return models.StackFrame{}, false
			}
			gid := dlv.CurrentGoroutineID(st)
			if gid == 0 {
				return models.StackFrame{}, false
			}
			stack, err := c.RPC.Stacktrace(gid, 1, 0, api.StacktraceSimple, nil)
			if err != nil || len(stack) == 0 {
				return models.StackFrame{}, false
			}
			frames := dlv.StackFromAPI(stack)
			if len(frames) == 0 {
				return models.StackFrame{}, false
			}
			return frames[0], true
		})
	}
	if q == nil {
		return models.StackFrame{}, false
	}
	raw, err := q.Query(ctx, "stack 1")
	if err != nil {
		return models.StackFrame{}, false
	}
	return dlv.ParseStackInfoFrame(raw)
}

func (b *DLVBackend) FetchStackList(ctx context.Context, q Querier, _ bool) ([]models.StackFrame, bool) {
	if c, busy := b.idleRPCClient(); c != nil {
		if busy {
			return nil, false
		}
		return boundedRPC(ctx, func() ([]models.StackFrame, bool) {
			st, err := c.RPC.GetState()
			if err != nil {
				return nil, false
			}
			gid := dlv.CurrentGoroutineID(st)
			if gid == 0 {
				return nil, false
			}
			stack, err := c.RPC.Stacktrace(gid, 50, 0, api.StacktraceSimple, nil)
			if err != nil {
				return nil, false
			}
			frames := dlv.StackFromAPI(stack)
			return frames, len(frames) > 0
		})
	}
	return StackList(ctx, DLV, q, false, nil)
}

func (b *DLVBackend) ListSourceFiles(_ context.Context, _ Querier) ([]string, bool) {
	c := b.rpcClient()
	if c == nil {
		return nil, false
	}
	files, err := c.RPC.ListSources("")
	if err != nil || len(files) == 0 {
		return nil, false
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		f = dlv.ResolveSourcePath(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out, len(out) > 0
}

func (b *DLVBackend) SupportsSourceFileList() bool {
	return b.rpcClient() != nil
}

func (b *DLVBackend) execViaRPC(env CommandEnv, cmd string, ui bool) bool {
	c := b.rpcClient()
	if c == nil {
		return false
	}
	send, marksRunning := b.MapExec(cmd)
	// A second resume while one is in flight would queue on the server and
	// fire as soon as the first stops, running straight past the breakpoint.
	// targetBusy also catches a target resumed from the Delve console.
	switch strings.TrimSpace(send) {
	case "continue", "next", "step", "stepout", "nexti", "stepi":
		if b.targetBusy() || !b.resuming.CompareAndSwap(false, true) {
			return true
		}
	case "restart":
		if !b.resuming.CompareAndSwap(false, true) {
			return true
		}
	}
	if marksRunning {
		if rs, ok := env.Inferior.(interface{ SetInferiorRunning(bool) }); ok {
			rs.SetInferiorRunning(true)
		}
	}
	run := func() { b.runRPCExec(c, send) }
	if ui && env.App != nil {
		env.App.WithPTYOwner(platform.PTYOwnerUI, run)
	} else {
		run()
	}
	return true
}

func (b *DLVBackend) runRPCExec(c *dlv.Client, cmd string) {
	done := func() { b.resuming.Store(false) }
	// step runs one resume RPC and reports its stop like a console banner would.
	step := func(fn func() (*api.DebuggerState, error)) {
		go func() {
			defer done()
			st, err := fn()
			b.noteStop(st, err)
		}()
	}
	switch strings.TrimSpace(cmd) {
	case "continue":
		go func() {
			defer done()
			var last *api.DebuggerState
			ch := c.RPC.Continue()
			if ch != nil {
				for st := range ch {
					last = st
				}
			}
			if last != nil {
				b.noteStop(last, last.Err)
			}
		}()
	case "next":
		step(c.RPC.Next)
	case "step":
		step(c.RPC.Step)
	case "stepout":
		step(c.RPC.StepOut)
	case "nexti":
		step(func() (*api.DebuggerState, error) { return c.RPC.StepInstruction(false) })
	case "stepi":
		step(func() (*api.DebuggerState, error) { return c.RPC.StepInstruction(true) })
	case "restart":
		go func() { defer done(); _, _ = c.RPC.Restart(false) }()
	default:
		_ = b.SendLine(cmd)
	}
}

// noteStop feeds the result of an rpc2 resume into the same parser a Delve console banner goes
// through (OnStopText). The console never prints a banner for an rpc2 resume, so without this the
// running flag, Code, Threads and Call Stack would not follow the stop.
func (b *DLVBackend) noteStop(st *api.DebuggerState, err error) {
	if b.OnStopText == nil {
		return
	}
	var sb strings.Builder
	// The parser buffers a half-typed console line (no newline yet); start a
	// new line so the banner is not glued to it and lost.
	sb.WriteString("\n")
	switch {
	case st != nil && st.Exited: // Delve also sets Err ("Process N has exited") for this
		fmt.Fprintf(&sb, "Process has exited with status %d\n", st.ExitStatus)
	case err != nil:
		fmt.Fprintf(&sb, "Command failed: %v\n", err)
	case st == nil:
		return
	default:
		th := st.CurrentThread
		if th == nil || th.File == "" {
			return
		}
		fn := ""
		if th.Function != nil {
			fn = th.Function.Name()
		}
		fmt.Fprintf(&sb, "> %s() %s:%d (PC: %#x)\n", fn, th.File, th.Line, th.PC)
	}
	sb.WriteString(dlv.PromptToken + "\n")
	b.OnStopText(sb.String())
}

func (b *DLVBackend) insertBreakpointRPC(file string, line int) bool {
	c := b.rpcClient()
	if c == nil {
		return false
	}
	_, err := c.RPC.CreateBreakpoint(&api.Breakpoint{File: file, Line: line})
	return err == nil
}

func (b *DLVBackend) insertBreakpointAddrRPC(addr string) bool {
	c := b.rpcClient()
	if c == nil || addr == "" {
		return false
	}
	loc := "*" + models.NormalizeAddr(addr)
	locs, _, err := c.RPC.FindLocation(api.EvalScope{}, loc, false, nil)
	if err != nil || len(locs) == 0 {
		return false
	}
	bp := &api.Breakpoint{File: locs[0].File, Line: locs[0].Line}
	if locs[0].PC != 0 {
		bp.Addrs = []uint64{locs[0].PC}
	}
	_, err = c.RPC.CreateBreakpoint(bp)
	return err == nil
}

func (b *DLVBackend) clearBreakpointRPC(file string, line int, addr string, number int) bool {
	c := b.rpcClient()
	if c == nil {
		return false
	}
	if number > 0 {
		_, err := c.RPC.ClearBreakpoint(number)
		return err == nil
	}
	bps, err := c.RPC.ListBreakpoints(false)
	if err != nil {
		return false
	}
	wantAddr := models.NormalizeAddr(addr)
	for _, bp := range bps {
		if bp == nil {
			continue
		}
		if file != "" && line > 0 && models.SameSourcePath(bp.File, file) && bp.Line == line {
			_, err := c.RPC.ClearBreakpoint(bp.ID)
			return err == nil
		}
		if wantAddr != "" {
			for _, a := range bp.Addrs {
				if models.NormalizeAddr(fmt.Sprintf("0x%x", a)) == wantAddr {
					_, err := c.RPC.ClearBreakpoint(bp.ID)
					return err == nil
				}
			}
		}
	}
	return false
}

func (b *DLVBackend) setBreakpointDisabledRPC(number int, disabled bool) bool {
	c := b.rpcClient()
	if c == nil || number < 1 {
		return false
	}
	bp, err := c.RPC.GetBreakpoint(number)
	if err != nil || bp == nil || bp.Disabled == disabled {
		return err == nil
	}
	_, err = c.RPC.ToggleBreakpoint(number)
	return err == nil
}

func (b *DLVBackend) setBreakpointConditionRPC(number int, cond string) bool {
	c := b.rpcClient()
	if c == nil || number < 1 || strings.TrimSpace(cond) == "" {
		return false
	}
	bp, err := c.RPC.GetBreakpoint(number)
	if err != nil || bp == nil {
		return false
	}
	bp.Cond = cond
	return c.RPC.AmendBreakpoint(bp) == nil
}

func (b *DLVBackend) insertDefaultBreakMainRPC() bool {
	c := b.rpcClient()
	if c == nil {
		return false
	}
	_, err := c.RPC.CreateBreakpoint(&api.Breakpoint{
		FunctionName: "main.main",
	})
	return err == nil
}

func (b *DLVBackend) selectGoroutineRPC(id string) bool {
	c := b.rpcClient()
	if c == nil || id == "" {
		return false
	}
	gid, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return false
	}
	_, err = c.RPC.SwitchGoroutine(gid)
	return err == nil
}
