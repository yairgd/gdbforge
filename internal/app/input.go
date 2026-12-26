package app

import (
	"strconv"
	"strings"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/gdbforge/internal/gdbforge/backend"
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
)

// withGlobalKeys runs mode-independent shortcuts (Ctrl-Z, Ctrl-C, Ctrl-D)
// before a mode handler. Policy lives on Activity (C/Z) and Confirm (D) —
// Mode only owns keymaps.
func (a *DebuggerApp) withGlobalKeys(h termforge.KeyHandler) termforge.KeyHandler {
	return func(ev *tcell.EventKey) bool {
		if a.tryGlobalSuspend(ev) {
			return true
		}
		if a.tryGlobalInterrupt(ev) {
			return true
		}
		if a.tryGlobalEOF(ev) {
			return true
		}
		if a.tryDropDlvRunningEnter(ev) {
			return true
		}
		if a.tryDropRunningArrows(ev) {
			return true
		}
		return h(ev)
	}
}

// tryGlobalSuspend handles Ctrl-Z in any mode/focus via the Activity table.
func (a *DebuggerApp) tryGlobalSuspend(ev *tcell.EventKey) bool {
	if !isCtrlZ(ev) {
		return false
	}
	a.onActivityCtrlZ()
	return true
}

// tryGlobalInterrupt handles Ctrl-C in any mode/focus via Activity (+ Confirm).
// When a terminal pane has a text selection, copy instead of interrupting.
func (a *DebuggerApp) tryGlobalInterrupt(ev *tcell.EventKey) bool {
	if !isCtrlC(ev) {
		return false
	}
	if w := a.focusedWidget(); w != nil {
		if ts, ok := w.(termforge.TerminalSelectionPane); ok && ts.HasTerminalSelection() {
			a.HandleEvent(ev)
			a.RequestFrame()
			return true
		}
	}
	a.onActivityCtrlC()
	return true
}

// tryDropDlvRunningEnter swallows a bare Enter or a typed resume (`c`, `n`, …)
// in the Delve console while the target runs. Delve queues it behind the
// running target (CLI repeats the last command on an empty line), so it
// re-resumes as soon as the target stops (breakpoint or Ctrl-C): Ctrl-C can
// no longer halt it and the console stays busy until the program exits.
func (a *DebuggerApp) tryDropDlvRunningEnter(ev *tcell.EventKey) bool {
	if ev.Key() != tcell.KeyEnter || !a.focusedIsGdb() || a.backend == nil || !a.backend.WireCLILineTap() {
		return false
	}
	line := strings.TrimSpace(string(a.console.dlvLine.buf))
	if line != "" && !backend.IsRunCmd(line) {
		return false // other commands: let Delve queue them
	}
	running := a.backendSaysRunning()
	if line == "" && a.Debug() != nil && a.Debug().InferiorRunning() {
		running = true // bare Enter: the flag is enough (no rpc2 client to ask)
	}
	if running && line != "" {
		// Ctrl-U erases the typed resume from Delve's line editor.
		if tty := debuggerCLITTY(a.backend); tty != nil {
			_ = tty.SendRaw("\x15")
		}
		a.console.dlvLine.reset()
		a.gdbWidget.AppendHostLine("target is running: `" + line + "` ignored (Ctrl-C to halt first)")
	}
	return running
}

// tryDropRunningArrows swallows Up/Down in the GDB console while the target runs: GDB
// is not editing a line then, so the terminal only echoes "^[[A".
func (a *DebuggerApp) tryDropRunningArrows(ev *tcell.EventKey) bool {
	if ev.Key() != tcell.KeyUp && ev.Key() != tcell.KeyDown {
		return false
	}
	return a.focusedIsGdb() && a.backend != nil && a.backend.Kind() == backend.GDB &&
		a.console.targetRunning
}

// tryGlobalEOF handles Ctrl-D in any mode/focus via the Confirm facade.
func (a *DebuggerApp) tryGlobalEOF(ev *tcell.EventKey) bool {
	if !isCtrlD(ev) {
		return false
	}
	a.onConfirmCtrlD()
	return true
}

func isCtrlZ(ev *tcell.EventKey) bool {
	if ev == nil {
		return false
	}
	if ev.Key() == tcell.KeyCtrlZ {
		return true
	}
	// ASCII SUB (0x1A): some NewEventKey paths use Key(26) instead of KeyCtrlZ.
	if ev.Key() == tcell.Key(0x1a) {
		return true
	}
	if ev.Key() == tcell.KeyRune && ev.Rune() == 0x1a {
		return true
	}
	// KeyCtrlZ events also carry Rune 'z' + ModCtrl; KeyRune+ModCtrl variants too.
	if (ev.Rune() == 'z' || ev.Rune() == 'Z') && ev.Modifiers()&tcell.ModCtrl != 0 {
		return true
	}
	return false
}

func isCtrlC(ev *tcell.EventKey) bool {
	if ev == nil {
		return false
	}
	if ev.Key() == tcell.KeyCtrlC {
		return true
	}
	if ev.Key() == tcell.KeyRune && (ev.Rune() == 'c' || ev.Rune() == 'C') &&
		ev.Modifiers()&tcell.ModCtrl != 0 {
		return true
	}
	return false
}

func isCtrlD(ev *tcell.EventKey) bool {
	if ev == nil {
		return false
	}
	if ev.Key() == tcell.KeyCtrlD {
		return true
	}
	if ev.Key() == tcell.KeyRune && (ev.Rune() == 'd' || ev.Rune() == 'D') &&
		ev.Modifiers()&tcell.ModCtrl != 0 {
		return true
	}
	return false
}

func (a *DebuggerApp) handleInsertKey(ev *tcell.EventKey) bool {
	// GDB console insert: pass all keys through so typing is native (Space, n,
	// etc.). Only Esc leaves insert mode; Tab runs completion + wildmenu
	// (MI -complete for GDB, gdbforge.* for Lua REPL).
	if a.focusedIsGdb() {
		if key, ok := platform.KeyFromEvent(ev); ok {
			if key.Key == tcell.KeyEscape {
				a.onEscape()
				return true
			}
			if key.Key == tcell.KeyTAB {
				a.comp.gdbTabComplete()
				return true
			}
		}
		a.HandleEvent(ev)
		return true
	}
	if a.focusedIsLuaConsole() {
		if key, ok := platform.KeyFromEvent(ev); ok {
			if key.Key == tcell.KeyEscape {
				a.onEscape()
				return true
			}
			if key.Key == tcell.KeyTAB {
				a.comp.luaTabComplete()
				return true
			}
		}
		a.HandleEvent(ev)
		return true
	}
	if a.tryKeyBindings(a.insertKeys, ev) {
		return true
	}
	a.HandleEvent(ev)
	return true
}

func (a *DebuggerApp) handleNormalKey(ev *tcell.EventKey) bool {
	// Layout hook reserved for future layout-specific binds (currently no-op).
	if a.currentLayoutBehavior().HandleNormalKey(a, ev) {
		return true
	}
	if a.tryKeyBindings(a.keyBindings, ev) {
		return true
	}
	if isCopyKey(ev) {
		a.HandleEvent(ev)
		return true
	}
	// Focused scrollable panes (e.g. Log) handle their bindings without insert mode.
	if w := a.focusedWidget(); w != nil {
		if h, ok := w.(termforge.FocusKeyHandler); ok && h.HandleFocusKey(ev) {
			return true
		}
	}
	return true
}

func (a *DebuggerApp) handleCommandKey(ev *tcell.EventKey) bool {
	// Cmdline owns completion — never keep a prior GDB wildmenu session.
	a.comp.setForGDB(false)
	a.cmdWidget.HandleEvent(ev)
	if ev.Key() == tcell.KeyTAB {
		if a.comp.active() || (a.cmdWidget != nil && len(a.cmdWidget.CompletionNames()) > 1) {
			a.comp.setForGDB(false)
			a.comp.setForLua(false)
			a.SetMode(platform.ModeCompletion)
			a.RequestFrame()
			return true
		}
	}
	if ev.Key() == tcell.KeyEnter {
		a.comp.clear()
		a.cmdWidget.Deativate()
		if a.Mode() == platform.ModeCommand {
			a.SetMode(platform.ModeNormal)
		}
	}
	return true
}

// handleSearchKey owns keys while ModeSearch ('/' cmdline) is active.
// Same edit line as command mode, but no tab-completion / command parse —
// edits live-preview matches on the search target; Enter commits.
func (a *DebuggerApp) handleSearchKey(ev *tcell.EventKey) bool {
	a.comp.setForGDB(false)
	a.comp.clear()
	a.cmdWidget.HandleEvent(ev)
	if !a.cmdWidget.Active() && a.Mode() == platform.ModeSearch {
		a.SetMode(platform.ModeNormal)
	}
	a.RequestFrame()
	return true
}

// trySearchOrGdbNext is normal-mode n: on Code always GDB next (like s/c);
// elsewhere search-next when a pattern is active, else GDB next.
func (a *DebuggerApp) trySearchOrGdbNext() bool {
	if a.focusedIsCode() {
		a.sendGdbExec("next")
		return true
	}
	if a.search.hasActivePattern() {
		a.search.nextMatch()
		return true
	}
	a.sendGdbExec("next")
	return true
}

// handleCompletionKey owns keys while the wildmenu is open (ModeCompletion).
// Tab/arrows only move selection. Letters/backspace edit the source line
// (GDB console or cmdline) and re-query completions into the menu — no local filter.
func (a *DebuggerApp) handleCompletionKey(ev *tcell.EventKey) bool {
	if !a.comp.hasMenu() {
		a.comp.leaveMode()
		return true
	}
	// Typing can narrow the wildmenu to 0/1 candidates while ModeCompletion
	// stays on (so further edits keep refreshing). Enter must still submit the
	// line it was typed into rather than being eaten closing an empty menu.
	if isEnterKey(ev) && !a.comp.active() {
		forConsole := a.comp.isForGDB() || a.comp.isForLua()
		a.comp.leaveMode()
		if forConsole {
			a.HandleEvent(ev)
			a.RequestFrame()
		}
		return true
	}
	if a.tryKeyBindings(a.completionKeys, ev) {
		return true
	}
	isType := ev.Key() == tcell.KeyRune && ev.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) == 0
	isBS := ev.Key() == tcell.KeyBackspace || ev.Key() == tcell.KeyBackspace2
	if isType || isBS {
		if a.comp.useGDBInput() {
			if isType {
				a.gdbWidget.InsertInputRune(ev.Rune())
			} else {
				a.gdbWidget.BackspaceInput()
			}
			a.comp.refreshGDBMenu()
			a.RequestFrame()
			return true
		}
		if a.comp.useLuaInput() {
			if isType {
				a.luaConsoleWidget.InsertInputRune(ev.Rune())
			} else {
				a.luaConsoleWidget.BackspaceInput()
			}
			a.comp.refreshLuaMenu()
			a.RequestFrame()
			return true
		}
		if a.cmdWidget != nil {
			a.comp.setForGDB(false)
			a.cmdWidget.HandleEvent(ev)
			if !a.cmdWidget.Active() {
				a.comp.clear()
				a.SetMode(platform.ModeNormal)
				a.RequestFrame()
				return true
			}
			a.comp.refreshCmdMenu()
			a.RequestFrame()
			return true
		}
	}
	// Other keys: leave wildmenu and continue editing.
	a.comp.clear()
	if a.comp.isForGDB() || a.comp.isForLua() {
		a.comp.setForGDB(false)
		a.comp.setForLua(false)
		a.SetMode(platform.ModeInsert)
		a.HandleEvent(ev)
	} else {
		a.SetMode(platform.ModeCommand)
		a.cmdWidget.HandleEvent(ev)
	}
	a.RequestFrame()
	return true
}

func isEnterKey(ev *tcell.EventKey) bool {
	if ev == nil {
		return false
	}
	switch ev.Key() {
	case tcell.KeyEnter, tcell.KeyCtrlM, tcell.KeyCtrlJ:
		return true
	default:
		return false
	}
}

func isCopyKey(ev *tcell.EventKey) bool {
	if ev.Key() == tcell.KeyCtrlC || ev.Key() == tcell.KeyCtrlX || ev.Key() == tcell.KeyCtrlV {
		return true
	}
	if ev.Modifiers()&tcell.ModCtrl == 0 || ev.Key() != tcell.KeyRune {
		return false
	}
	switch ev.Rune() {
	case 'c', 'C', 'x', 'X', 'v', 'V':
		return true
	}
	return false
}

func (a *DebuggerApp) HandleMouse(ev *tcell.EventMouse) {
	x, y := ev.Position()
	primary := ev.Buttons()&tcell.ButtonPrimary != 0
	wheel := ev.Buttons()&(tcell.WheelUp|tcell.WheelDown) != 0
	middle := ev.Buttons()&tcell.ButtonMiddle != 0
	inCmd := a.cmdLineContains(x, y)

	if a.Mode() == platform.ModeCommand || a.Mode() == platform.ModeSearch || a.Mode() == platform.ModeCompletion {
		// Middle-click paste into the cmdline (Linux terminal convention).
		if a.cmdWidget != nil && middle {
			a.cmdWidget.HandleEvent(ev)
			a.RequestFrame()
			return
		}
		if primary && inCmd {
			a.clickCmdLine(x)
			return
		}
		if (primary || wheel) && !inCmd {
			// Click/wheel outside the cmdline: leave command/search mode (like Esc),
			// then fall through so the pane under the pointer can take focus.
			a.leaveCommandMode()
		} else {
			return
		}
	}

	if primary && inCmd {
		a.enterCommandMode()
		a.clickCmdLine(x)
		return
	}

	// Any pane interaction makes the pane under the pointer active. In
	// particular, middle-click must focus the GDB pane before pasting.
	if primary || wheel || middle {
		// FocusAt includes the status band, while separator hit-testing ignores
		// status rows that share a horizontal gutter, so Code status clicks
		// still focus rather than starting a drag.
		if lay := a.Layout(); lay != nil && lay.FocusAt(x, y) {
			a.rememberCodeLeafFromFocus()
			a.noteTextPane()
			if lw, ok := a.focusedWidget().(*widgets.LuaWidget); ok {
				a.lua.enterMode(lw)
			} else if a.focusedTakesText() {
				a.EnterInsertMode()
			} else {
				a.lua.leaveMode()
				if lay := a.Layout(); lay != nil {
					lay.SetInsertActive(false)
				}
				a.SetMode(platform.ModeNormal)
			}
		}
	}

	a.HandleEvent(ev)
	// Always repaint so green stop marks / selection update after clicks.
	a.RequestFrame()
}

// enterCommandMode activates the ':' cmdline (same as pressing ':').
// Leaves insert-active so the focused pane status is blue, matching Esc then ':'.
func (a *DebuggerApp) enterCommandMode() {
	a.lua.leaveMode()
	a.comp.setForGDB(false)
	a.comp.clear()
	if lay := a.Layout(); lay != nil {
		lay.SetInsertActive(false)
	}
	a.search.clearTarget()
	if a.cmdWidget != nil && !a.cmdWidget.Active() {
		a.cmdWidget.Activate()
	}
	a.SetMode(platform.ModeCommand)
	a.RequestFrame()
}

// enterSearchMode activates the '/' cmdline (same as pressing '/').
// Captures the last active (focused) pane — green/blue status — as search target.
func (a *DebuggerApp) enterSearchMode() {
	a.lua.leaveMode()
	a.comp.setForGDB(false)
	a.comp.clear()
	if lay := a.Layout(); lay != nil {
		lay.SetInsertActive(false)
	}
	a.search.captureFocused()
	if a.cmdWidget != nil {
		a.cmdWidget.ActivateSearch()
	}
	a.SetMode(platform.ModeSearch)
	a.RequestFrame()
}

// leaveCommandMode exits ':' / '/' / wildmenu (same as Esc).
func (a *DebuggerApp) leaveCommandMode() {
	wasSearch := a.Mode() == platform.ModeSearch ||
		(a.cmdWidget != nil && a.cmdWidget.Kind() == termforge.CmdKindSearch)
	a.comp.setForGDB(false)
	a.comp.clear()
	if wasSearch {
		a.search.revertPreview()
		// Keep search target so n/N and */# still work on the committed pattern.
	}
	if a.cmdWidget != nil {
		a.cmdWidget.Deativate()
	}
	a.SetMode(platform.ModeNormal)
	a.RequestFrame()
}

// cmdLineRect is the cmdline's screen rect. It comes from the layout, not the
// App chrome list, because the cmdline is a leaf pinned to the bottom of the
// workspace tree. The zero Rect contains no point, so hit tests fail closed.
func (a *DebuggerApp) cmdLineRect() termforge.Rect {
	lay := a.Layout()
	if lay == nil {
		return termforge.Rect{}
	}
	return lay.PinnedBottomRect()
}

func (a *DebuggerApp) cmdLineContains(x, y int) bool {
	if a.cmdWidget == nil {
		return false
	}
	return a.cmdLineRect().Contains(x, y)
}

func (a *DebuggerApp) clickCmdLine(screenX int) {
	if a.cmdWidget == nil {
		return
	}
	originX := a.cmdLineRect().X()
	if a.Mode() == platform.ModeCompletion {
		a.comp.setForGDB(false)
		a.comp.clear()
		if a.cmdWidget != nil && a.cmdWidget.Kind() == termforge.CmdKindSearch {
			a.SetMode(platform.ModeSearch)
			if !a.cmdWidget.Active() {
				a.cmdWidget.ActivateSearch()
			}
		} else {
			a.SetMode(platform.ModeCommand)
			if a.cmdWidget != nil && !a.cmdWidget.Active() {
				a.cmdWidget.Activate()
			}
		}
	}
	a.cmdWidget.SetCursorAtLocalX(screenX - originX)
	a.RequestFrame()
}

func (a *DebuggerApp) HandleTTYResume() {
	if a.gdbWidget != nil {
		a.gdbWidget.ResetTerminalInput()
	}
	if a.outputWidget != nil {
		a.outputWidget.ResetTerminalInput()
	}
	if a.execWidget != nil {
		a.execWidget.ResetTerminalInput()
	}
}

func (a *DebuggerApp) HandleInterrupt(ev *tcell.EventInterrupt) {
	data := ev.Data()
	if msg, ok := data.(startupRunMsg); ok {
		for _, c := range msg.cmds {
			a.sendGdbExec(c)
		}
		a.RequestFrame()
		return
	}
	if msg, ok := data.(inferiorTTYSetMsg); ok {
		if err := a.SetInferiorTTY(msg.path); err != nil {
			if a.outputWidget != nil {
				a.outputWidget.AppendHostLine("inferior-tty: " + err.Error())
			}
			if a.ctx.Log != nil {
				a.ctx.Log.Named("set").Error(err.Error())
			}
		}
		a.RequestFrame()
		return
	}
	if msg, ok := data.(dlvExternalReadyMsg); ok {
		err := msg.err
		if err == nil {
			err = a.ConnectDlv(msg.addr)
		}
		if err != nil && a.outputWidget != nil {
			a.outputWidget.AppendHostLine("inferior-tty: " + err.Error())
		}
		a.RequestFrame()
		return
	}
	if s, ok := data.(string); ok {
		if s == "gdb-exit" {
			a.exitTab()
			return
		}
		if a.gdbWidget != nil {
			a.gdbWidget.HandleEvent(ev)
		}
		if a.execWidget != nil {
			a.execWidget.HandleEvent(ev)
		}
		return
	}
	if a.ctx.Bus != nil {
		a.ctx.Bus.Dispatch(data)
	}
}

// tryGotoLineCmd handles Vim-style :N / :0 — jump browse cursor to line N
// in the active Code buffer (blue line). :0 goes to line 1.
func (a *DebuggerApp) tryGotoLineCmd(text string) bool {
	line, ok := parseGotoLineCmd(text)
	if !ok {
		return false
	}
	cw := a.activeCodeWidget()
	if focused := a.focusedCode(); focused != nil {
		cw = focused
	}
	if cw == nil {
		return true // consumed as goto, but no buffer
	}
	cw.GotoLine(line)
	a.RequestFrame()
	return true
}

// parseGotoLineCmd accepts ":42", "42", ":0" (→ line 1). Rejects non-numeric.
func parseGotoLineCmd(text string) (line int, ok bool) {
	s := strings.TrimSpace(text)
	if strings.HasPrefix(s, ":") {
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	if n < 1 {
		n = 1
	}
	return n, true
}
