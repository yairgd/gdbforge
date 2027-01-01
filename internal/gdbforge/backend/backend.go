package backend

import (
	"context"

	"github.com/yairgd/gdbforge/internal/gdb"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugger"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge/platform"
	"github.com/yairgd/termforge/ptyx"
)

// Backend is the GDB vs Delve policy surface. DebuggerApp wires UI to Session
// and calls these methods instead of scattering isDLV() branches.
type Backend interface {
	Kind() Kind
	Session() ptyx.Session
	Close()

	TakeStartupOutput() string
	InferiorTTY() *ptyx.TTY
	// Processes is what the debugger reported about its inferiors; nil with no client.
	Processes() *models.Session
	ConfigureInferiorTTY() error
	// AssignInferiorTTY gives inferior num its own stdio terminal (GDB only).
	AssignInferiorTTY(ctx context.Context, q Querier, num int, path string) error
	// SetInferiorTTYPath switches inferior stdio ("internal" / empty → IO pane).
	SetInferiorTTYPath(path string) error
	PromptToken() string
	// SetGdbTargetPrint is true when program stdout should also paint in the debugger console (Delve).
	PaintTargetInConsole() bool

	SupportsAssembly() bool
	SupportsSourceFileList() bool
	SupportsLiveInferiorTTY() bool

	MapExec(cmd string) (sendCmd string, marksRunning bool)
	MapBreak(cmd string) string
	DefaultBreakMain() string
	InfoRegistersCmd() string
	InfoThreadsCmd() string
	SelectFrameCmd(level int) string
	SelectThreadCmd(id string) string

	// BreakRefreshImmediate is true when applyBreakIntent should call onBreakpointsChanged now (GDB).
	BreakRefreshImmediate() bool

	// ListInferiors is false when the backend has no inferiors (GDB only).
	ListInferiors(ctx context.Context, q Querier) ([]models.InferiorInfo, bool)
	SelectInferior(env CommandEnv, num int)
	// RestartInferior runs inferior num from the start, killing its process first when alive.
	RestartInferior(env CommandEnv, num int, alive bool)

	FetchBreakpoints(ctx context.Context, q Querier) ([]models.BreakInfo, bool)
	RefreshThreadsAndStack(ctx context.Context, q Querier, log LogFn) (threads []models.ThreadInfo, frames []models.StackFrame, threadsOK, stackOK bool)

	Complete(sess ptyx.Session, state *platform.AppState, text string) gdb.CompleteResult
	EnrichLinespecMenu(text string, menu []string, sess ptyx.Session, state *platform.AppState) []string

	// Interrupt sends SIGINT / cancel-confirm according to backend rules.
	Interrupt(inferiorRunning, confirming bool) error
	// TargetRunning asks the debugger whether the target is executing right now.
	// ok is false when the backend cannot answer (GDB MI has no such query).
	TargetRunning() (running, ok bool)
	// SuspendInferior is GDB-only (SIGTSTP); DLV returns ErrNotSupported.
	SuspendInferior() error
	// SendLine writes a console line (UI owner must wrap if needed).
	SendLine(cmd string) error

	// PushConsoleOutput feeds PTY text into the backend input parser.
	PushConsoleOutput(data string) debugger.ConsoleUpdate

	// Confirming is true while a y/n quit or Delve confirm gate is open.
	Confirming() bool

	// InferiorTTYPath returns the inferior stdio path when external, else "".
	InferiorTTYPath() string
	// UsesExternalInferiorTTY reports whether program stdio is on an external tty.
	UsesExternalInferiorTTY() bool
	// RequiresInferiorTTYRestart reports whether :set inferior-tty needs a session restart.
	RequiresInferiorTTYRestart() bool

	// --- Semantic debugger commands (controllers use these instead of MI strings) ---

	SendMappedBreak(env CommandEnv, cmd string)
	InsertBreakpoint(env CommandEnv, file string, line int)
	ClearBreakpointAt(env CommandEnv, file string, line int, number int)
	ClearBreakpointAddr(env CommandEnv, addr string, number int)
	DisableBreakpoint(env CommandEnv, number int)
	EnableBreakpoint(env CommandEnv, number int)
	SetBreakpointCondition(env CommandEnv, number int, cond string)
	InsertBreakpointAddr(env CommandEnv, addr string)
	InsertDefaultBreakMain(env CommandEnv)
	SelectFrame(env CommandEnv, level int, opts NavigationOpts)
	SelectThread(env CommandEnv, id string, opts NavigationOpts)
	Exec(env CommandEnv, cmd string)
	ExecUI(env CommandEnv, cmd string)
	CurrentFrame(ctx context.Context, q Querier) (models.StackFrame, bool)
	FetchStackList(ctx context.Context, q Querier, longCapture bool) ([]models.StackFrame, bool)
	ListSourceFiles(ctx context.Context, q Querier) ([]string, bool)

	NavigationAsync() bool
	ConsoleEOFCommand() string
	WireCLILineTap() bool
	DeferBreakpointRefresh() bool
}

// ErrNotSupported is returned for capability-gated ops (e.g. SuspendInferior on Delve).
var ErrNotSupported = errNotSupported{}

type errNotSupported struct{}

func (errNotSupported) Error() string { return "backend: not supported" }
