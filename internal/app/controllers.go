package app

import (
	"strings"

	"github.com/yairgd/gdbforge/internal/gdbforge/backend"
	"github.com/yairgd/gdbforge/internal/gdbforge/debugstate"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/gdbforge/internal/luahost"
	"github.com/yairgd/gdbforge/internal/mcp"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
	"github.com/yairgd/termforge/ptyx"

	tcell "github.com/gdamore/tcell/v2"
)

// breakHost is the narrow surface breakCtl needs from the composition root.
// DebuggerApp implements it; breakCtl must not depend on *DebuggerApp.
type breakHost interface {
	Backend() backend.Backend
	Processes() *models.Session
	Session() ptyx.Session
	State() *platform.AppState
	Debug() *debugstate.State
	BPWidget() *widgets.BreakpointWidget
	AssemblyWidget() *widgets.AssemblyWidget
	FileBuffers() map[string]*widgets.CodeWidget
	PrimaryCode() *widgets.CodeWidget
	GDBWidget() *widgets.GDBWidget
	Screen() tcell.Screen
	PublishBreakpointsChanged()
	DeferBPRefresh()
	IsConfirming() bool
	GdbMcp() *mcp.GdbMcpService
	RequestFrame()
	ActivateBreakpoint(bp models.BreakInfo)
	FocusCode()
}

// breakCtl owns breakpoint domain logic and BP model state.
// DebuggerApp wires callbacks into it; ActivateBreakpoint stays on DebuggerApp.
type breakCtl struct {
	host        breakHost
	list        *models.BreakpointList
	snapshot    []models.BreakInfo
	snapshotSet bool
	coalesce    termforge.CoalesceRunner
}

// searchHost is the narrow surface searchCtl needs from the composition root.
type searchHost interface {
	State() *platform.AppState
	RequestFrame()
	CmdWidget() *termforge.CmdWidget
	FocusedWidget() termforge.NodeWidget
	ActiveCodeWidget() *widgets.CodeWidget
}

// searchCtl owns '/' / n/N / */# SearchHost policy and the last search target.
// Mode entry/exit and search-vs-GDB-next stay on *DebuggerApp (orchestration).
type searchCtl struct {
	host   searchHost
	target termforge.SearchHost
}

// luaCtl is declared in lua.go (owns scripting state and domain methods).
// dlvCtl is declared in dlv_ctl.go (owns Delve confirm + stop/frame sync).
// asmCtl, bufferCtl, debugInfoCtl, consoleCtl, inferiorIOCtl and completionCtl
// are declared next to their domain code (assembly.go, buffers.go, …).

// initControllers points every controller at the composition root. DebuggerApp
// only wires; each ctl owns its own domain state and behavior.
func (a *DebuggerApp) initControllers() {
	a.breaks.host = a
	a.asm.host = a
	a.bufs.host = a
	a.debugInfo.host = a
	a.console.host = a
	a.inferiorIO.host = a
	a.comp.host = a
	a.cmd.host = a
	a.search.host = a
	a.lua.host = a
	a.dlv.host = a
	a.serial.app = a
}

func (a *DebuggerApp) registerUIComponents() {
	if a == nil || a.ctx.Bus == nil {
		return
	}
	for _, c := range []platform.UIComponent{
		&a.comp,
		&a.breaks,
		&a.cmd,
		&a.console,
		&a.asm,
		&a.debugInfo,
		&a.dlv,
		&a.lua,
		&a.search,
		&a.bufs,
	} {
		c.Register(a.ctx.Bus)
	}
	platform.Subscribe(a.ctx.Bus, a.onFocusCode)
	platform.Subscribe(a.ctx.Bus, a.onExecClosed)
	platform.Subscribe(a.ctx.Bus, a.onExecDismissed)
}

func (a *DebuggerApp) onFocusCode(_ events.FocusCodeMsg) {
	a.FocusCode()
}

func (a *DebuggerApp) onExecClosed(_ events.ExecClosedMsg) {
	if a.execClient != nil {
		a.execClient.Close()
	}
}

func (a *DebuggerApp) onExecDismissed(_ events.ExecDismissedMsg) {
	if a.execClient != nil {
		a.execClient.Close()
		a.execClient = nil
	}
	a.execWidget = nil
	if a.builtins != nil {
		delete(a.builtins, "exec")
	}
	a.JumpBack()
	a.RequestFrame()
}

// --- Composition-root adapters (host interfaces) ---
//
// Controller hosts reuse the DebuggerApp helpers they need; the adapters below
// only add the surface a ctl cannot reach on its own (peer controllers, owned
// widgets, and bus publishing).

func (a *DebuggerApp) Backend() backend.Backend { return a.backend }
func (a *DebuggerApp) Session() ptyx.Session    { return a.GDB() }

// LayoutShell returns the embedded workspace policy layer above TabWidget.
func (a *DebuggerApp) Shell() *LayoutShell {
	if a == nil {
		return nil
	}
	return &a.LayoutShell
}

func (a *DebuggerApp) BPWidget() *widgets.BreakpointWidget {
	return a.bpWidget
}
func (a *DebuggerApp) AssemblyWidget() *widgets.AssemblyWidget {
	return a.asm.Widget()
}
func (a *DebuggerApp) FileBuffers() map[string]*widgets.CodeWidget {
	return a.bufs.Buffers()
}
func (a *DebuggerApp) PrimaryCode() *widgets.CodeWidget    { return a.bufs.Primary() }
func (a *DebuggerApp) CodeBufferForB() *widgets.CodeWidget { return a.bufs.codeBufferForB() }
func (a *DebuggerApp) GDBWidget() *widgets.GDBWidget       { return a.gdbWidget }
func (a *DebuggerApp) LuaConsoleWidget() *widgets.LuaConsoleWidget {
	return a.luaConsoleWidget
}
func (a *DebuggerApp) LuaGdbforgeComplete(text string) (string, []string) {
	return a.lua.replGdbforgeComplete(text)
}
func (a *DebuggerApp) GdbMcp() *mcp.GdbMcpService          { return a.gdbMcp }
func (a *DebuggerApp) CmdWidget() *termforge.CmdWidget     { return a.cmdWidget }
func (a *DebuggerApp) LogoWidget() *widgets.LogoWidget     { return a.logoWidget }
func (a *DebuggerApp) OutputWidget() *widgets.OutputWidget { return a.outputWidget }

func (a *DebuggerApp) IOTabs() *widgets.InferiorTabsWidget { return a.ioTabs }

// Processes is the debugger's session tree, nil with no debugger.
func (a *DebuggerApp) Processes() *models.Session {
	if a.backend == nil {
		return nil
	}
	return a.backend.Processes()
}

func (a *DebuggerApp) SyncIOTabs(items []models.InferiorInfo) { a.inferiorIO.sync(items) }

func (a *DebuggerApp) ShowInferiorTab(id int) {
	if a.ioTabs != nil {
		a.ioTabs.Show(id)
	}
}

// NoteInferiorSwitch records a switch we asked for, so a later sync does not move the tab again.
func (a *DebuggerApp) NoteInferiorSwitch(id int)           { a.inferiorIO.current = id }
func (a *DebuggerApp) ExecWidget() *widgets.ExecWidget     { return a.execWidget }
func (a *DebuggerApp) FocusedWidget() termforge.NodeWidget { return a.focusedWidget() }
func (a *DebuggerApp) ActiveCodeWidget() *widgets.CodeWidget {
	return a.activeCodeWidget()
}
func (a *DebuggerApp) FileListWidget() *widgets.FileListWidget {
	return a.fileListWidget
}
func (a *DebuggerApp) Builtins() map[string]termforge.NodeWidget { return a.builtins }

// LogError writes a controller-side error to the named log area (nil-safe).
func (a *DebuggerApp) LogError(area, msg string) {
	if a == nil || a.ctx.Log == nil {
		return
	}
	a.ctx.Log.Named(area).Error(msg)
}

func (a *DebuggerApp) LogGdbMILines(msg events.GdbOutputMsg) {
	if a == nil || a.miLog == nil {
		return
	}
	if !a.Debug().InferiorRunning() {
		for _, line := range strings.Split(msg.Data, "\n") {
			a.miLog.Info(line)
		}
		if msg.Err != nil && !isExpectedPtyClose(msg.Err) {
			a.miLog.Error(msg.Err.Error())
		}
	} else if msg.Err != nil && !isExpectedPtyClose(msg.Err) {
		a.miLog.Error(msg.Err.Error())
	}
}

func (a *DebuggerApp) AppContext() platform.AppContext { return a.ctx }

func (a *DebuggerApp) PublishBreakpointsChanged() {
	if a == nil || a.ctx.Bus == nil {
		return
	}
	a.ctx.Bus.Dispatch(BreakpointsChangedMsg{})
}

func (a *DebuggerApp) PublishCompletion(msg termforge.CompletionMsg) {
	if a == nil || a.ctx.Bus == nil {
		return
	}
	a.ctx.Bus.Dispatch(msg)
}

// --- breakCtl peers ---

func (a *DebuggerApp) PaintAsmBreaks() { a.breaks.paintAsmMarks(a.breaks.Items()) }
func (a *DebuggerApp) PaintCodeBreaks(w *widgets.CodeWidget, path string) {
	a.breaks.paintCodeWidget(w, path)
}

// --- asmCtl peers ---

func (a *DebuggerApp) OpenAssembly()       { a.asm.openBuffer() }
func (a *DebuggerApp) SetPreferAsm(v bool) { a.asm.setPreferAsm(v) }
func (a *DebuggerApp) IsDLV() bool         { return a.isDLV() }

// --- bufferCtl peers ---

func (a *DebuggerApp) ShowCodeAt(file string, line int) *widgets.CodeWidget {
	return a.bufs.showCodeAt(file, line)
}

// --- debugInfoCtl peers ---

func (a *DebuggerApp) SelectedFrameLevel() int { return a.debugInfo.selectedLevel() }

// --- dlvCtl peers ---

func (a *DebuggerApp) DeferBPRefresh() { a.dlv.deferBPRefresh() }
func (a *DebuggerApp) TakeDeferredBP() bool {
	return a.dlv.takeDeferredBP()
}
func (a *DebuggerApp) IsConfirming() bool {
	if a.backend == nil {
		return false
	}
	return a.backend.Confirming()
}
func (a *DebuggerApp) Confirming() bool { return a.IsConfirming() }
func (a *DebuggerApp) NoteStackNavDLV(cmd string, curLevel int) {
	a.dlv.noteStackNavDLV(cmd, curLevel)
}
func (a *DebuggerApp) NoteStackNavGDB()         { a.dlv.noteStackNavGDB() }
func (a *DebuggerApp) BumpCodeNav()             { a.dlv.bumpCodeNav() }
func (a *DebuggerApp) SuppressDlvStopUI()       { a.dlv.suppressStopUI++ }
func (a *DebuggerApp) SuppressStopUICount() int { return a.dlv.suppressStopUI }
func (a *DebuggerApp) ClearSuppressStopUI()     { a.dlv.clearSuppressStopUI() }
func (a *DebuggerApp) ApplyPendingFrameSync(promptReady, isError bool) bool {
	return a.dlv.applyPendingFrameSync(promptReady, isError)
}

func (a *DebuggerApp) MaybeEnableRemoteMode(cmd string) {
	a.maybeEnableRemoteMode(cmd)
}

func (a *DebuggerApp) serialActive() bool {
	return a.serial.Active()
}

func (a *DebuggerApp) serialOnState(stopped, promptReady, running bool) {
	a.maybeSwitchSerialConsoleOnRunning(running)
	a.serial.OnDebuggerState(stopped, promptReady, running)
}

// TriggerPendingDebugInfoIfReady runs a post-stop threads/stack refresh once the
// debugger prompt is back (dlvCtl drops the request when nothing is armed).
func (a *DebuggerApp) TriggerPendingDebugInfoIfReady(promptReady bool) {
	if !promptReady {
		return
	}
	a.dlv.triggerPendingDebugInfo()
}

func (a *DebuggerApp) TriggerPendingStackRefreshIfReady(promptReady bool) {
	if !promptReady {
		return
	}
	a.dlv.triggerPendingStackRefresh()
}

// --- consoleCtl / inferiorIOCtl / luaCtl peers ---

func (a *DebuggerApp) ConsoleSuspend() { a.console.onGdbConsoleSuspend() }

func (a *DebuggerApp) sendInferior(tty *ptyx.TTY, send func()) { a.inferiorIO.send(tty, send) }

func (a *DebuggerApp) LuaEnsureBuffer(name string, from *luahost.Runtime) bool {
	return a.lua.ensureBuffer(name, from)
}
func (a *DebuggerApp) OpenLuaConsole() { a.lua.openConsole() }

var (
	_ breakHost      = (*DebuggerApp)(nil)
	_ asmHost        = (*DebuggerApp)(nil)
	_ bufferHost     = (*DebuggerApp)(nil)
	_ debugInfoHost  = (*DebuggerApp)(nil)
	_ consoleHost    = (*DebuggerApp)(nil)
	_ inferiorHost   = (*DebuggerApp)(nil)
	_ completionHost = (*DebuggerApp)(nil)
	_ dlvHost        = (*DebuggerApp)(nil)
	_ layoutHost     = (*DebuggerApp)(nil)
)
