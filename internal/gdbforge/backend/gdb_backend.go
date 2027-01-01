package backend

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/yairgd/gdbforge/internal/gdb"
	"github.com/yairgd/gdbforge/internal/gdb/parse"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugger"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge/platform"
	"github.com/yairgd/termforge/ptyx"
)

// GDBBackend is the MI/GDB implementation of Backend.
type GDBBackend struct {
	Client  *gdb.GDBClient
	Input   *gdb.GdbInputState
	cliExec bool // CLI next/step/continue instead of MI -exec-* (kgdb serial)

	inferiorMu sync.Mutex // see AssignInferiorTTY
}

func NewGDB(client *gdb.GDBClient) *GDBBackend {
	in := gdb.NewGdbInputState()
	if procs := client.Processes(); procs != nil {
		in.Procs = procs
	}
	return &GDBBackend{Client: client, Input: in}
}

func (b *GDBBackend) Kind() Kind            { return GDB }
func (b *GDBBackend) Session() ptyx.Session { return b.client() }
func (b *GDBBackend) Close() {
	if c := b.client(); c != nil {
		c.Close()
	}
}
func (b *GDBBackend) client() *gdb.GDBClient {
	if b == nil {
		return nil
	}
	return b.Client
}

func (b *GDBBackend) Processes() *models.Session { return b.client().Processes() }

func (b *GDBBackend) TakeStartupOutput() string {
	if c := b.client(); c != nil {
		return c.TakeStartupOutput()
	}
	return ""
}
func (b *GDBBackend) InferiorTTY() *ptyx.TTY {
	if c := b.client(); c != nil {
		return c.InferiorTTY()
	}
	return nil
}
func (b *GDBBackend) ConfigureInferiorTTY() error {
	if c := b.client(); c != nil {
		return c.ConfigureInferiorTTY()
	}
	return nil
}

func (b *GDBBackend) SetInferiorTTYPath(path string) error {
	if c := b.client(); c != nil {
		return c.SetInferiorTTYPath(path)
	}
	return ErrNotSupported
}
func (b *GDBBackend) PromptToken() string        { return gdb.MIPromptToken }
func (b *GDBBackend) PaintTargetInConsole() bool { return false }

func (b *GDBBackend) SupportsAssembly() bool        { return true }
func (b *GDBBackend) SupportsSourceFileList() bool  { return true }
func (b *GDBBackend) SupportsLiveInferiorTTY() bool { return true }
func (b *GDBBackend) BreakRefreshImmediate() bool   { return true }

func (b *GDBBackend) SetCLIExec(v bool) {
	if b == nil {
		return
	}
	b.cliExec = v
}

func (b *GDBBackend) MapExec(cmd string) (string, bool) {
	if b != nil && b.cliExec {
		return cmd, IsRunCmd(cmd)
	}
	send := gdb.CLIExecToMI(cmd)
	return send, IsRunCmd(cmd)
}
func (b *GDBBackend) MapBreak(cmd string) string { return cmd }
func (b *GDBBackend) DefaultBreakMain() string   { return "break main" }
func (b *GDBBackend) InfoRegistersCmd() string   { return "info registers" }
func (b *GDBBackend) InfoThreadsCmd() string     { return "info threads" }
func (b *GDBBackend) SelectFrameCmd(level int) string {
	return fmt.Sprintf("-stack-select-frame %d", level)
}
func (b *GDBBackend) SelectThreadCmd(id string) string {
	return "-thread-select " + id
}

func (b *GDBBackend) FetchBreakpoints(ctx context.Context, q Querier) ([]models.BreakInfo, bool) {
	if q == nil {
		return nil, false
	}
	raw, err := q.Query(ctx, "-break-list")
	if err != nil {
		return nil, false
	}
	if !strings.Contains(raw, "BreakpointTable") && !strings.Contains(raw, "bkpt={") {
		return nil, false
	}
	return parse.ParseBreakList(raw), true
}

func (b *GDBBackend) RefreshThreadsAndStack(ctx context.Context, q Querier, log LogFn) ([]models.ThreadInfo, []models.StackFrame, bool, bool) {
	b.inferiorMu.Lock() // AssignInferiorTTY switches inferiors for a moment
	defer b.inferiorMu.Unlock()
	threads, frames, threadsOK, stackOK := ThreadsAndStack(ctx, GDB, q, log)
	// -thread-info lists every process; the extra queries are needed only with several.
	if threadsOK && b.Input != nil && len(b.Input.Procs.Live()) > 1 {
		threads = currentInferiorThreads(ctx, q, threads)
	}
	return threads, frames, threadsOK, stackOK
}

func (b *GDBBackend) Complete(sess ptyx.Session, state *platform.AppState, text string) gdb.CompleteResult {
	return gdb.Complete(sess, state, text)
}

func (b *GDBBackend) EnrichLinespecMenu(text string, menu []string, sess ptyx.Session, state *platform.AppState) []string {
	if !gdb.CompletingLinespec(text) {
		return menu
	}
	if sigs := gdb.FunctionSignatures(sess, state); len(sigs) > 0 {
		return gdb.EnrichLinespecMenuNames(text, menu, sigs)
	}
	return menu
}

func (b *GDBBackend) Interrupt(inferiorRunning, confirming bool) error {
	_ = confirming
	c := b.client()
	if c == nil {
		return nil
	}
	if inferiorRunning {
		return c.Interrupt()
	}
	// Idle prompt: ^C on GDB's terminal prints "Quit" like real GDB, whereas
	// -exec-interrupt would answer "The program is not being run."
	return c.InterruptIdle()
}

// TargetRunning is unanswerable for GDB: MI has no run-state query, so the
// caller keeps using its own InferiorRunning bookkeeping.
func (b *GDBBackend) TargetRunning() (bool, bool) { return false, false }

func (b *GDBBackend) SuspendInferior() error {
	if c := b.client(); c != nil {
		return c.SuspendInferior()
	}
	return nil
}

func (b *GDBBackend) SendLine(cmd string) error {
	if c := b.client(); c != nil {
		return c.Send(cmd)
	}
	return nil
}

func (b *GDBBackend) PushConsoleOutput(data string) debugger.ConsoleUpdate {
	if b.Input == nil {
		return debugger.ConsoleUpdate{}
	}
	u := b.Input.PushRaw(data)
	if c := b.client(); c != nil {
		c.Quit.Observe(u)
	}
	return debugger.FromGDBUpdate(u)
}

func (b *GDBBackend) Confirming() bool {
	if c := b.client(); c != nil {
		return c.Quit.Confirming()
	}
	return false
}

func (b *GDBBackend) InferiorTTYPath() string {
	if c := b.client(); c != nil {
		return c.InferiorTTYPath()
	}
	return ""
}

func (b *GDBBackend) UsesExternalInferiorTTY() bool {
	if c := b.client(); c != nil {
		return c.UsesExternalInferiorTTY()
	}
	return false
}

func (b *GDBBackend) RequiresInferiorTTYRestart() bool { return false }

// IsRunCmd reports continue/step/run-style commands (shared by GDB/DLV exec arming).
func IsRunCmd(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	switch strings.Fields(cmd)[0] {
	case "c", "continue", "n", "next", "s", "step", "stepout", "finish", "nexti", "ni", "stepi", "si", "restart", "run", "start":
		return true
	default:
		return false
	}
}
