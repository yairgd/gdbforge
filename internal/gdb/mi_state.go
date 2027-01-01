package gdb

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/yairgd/gdbforge/internal/gdbforge/mitext"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

// MiStopMsg is the location of a *stopped record (also built by the Delve backend).
type MiStopMsg struct {
	Reason   string
	ThreadId string
	File     string // fullname or file from frame
	Func     string
	Line     int // 1-based
}

// MiUpdate is produced as soon as complete MI lines arrive — no debounce wait.
type MiUpdate struct {
	DisplayLines []string // console (~), make/shell raw PTY text, errors
	TargetLines  []string // inferior target stream (@) — legacy MI path
	PromptReady  bool
	// PromptLine is the exact MI prompt record GDB emitted (e.g. "(gdb)").
	// Empty unless PromptReady. UI must paint this text — never invent a prompt.
	PromptLine string
	State      GdbState
	// Running is the target's run state after this batch: set by ^running / *running and
	// cleared by *stopped and thread-group-exited. Unlike State it persists across batches,
	// so a bare (gdb) prompt that GDB prints while the target runs does not read as "stopped".
	Running            bool
	ErrorMsg           string
	Stopped            *MiStopMsg
	BreakpointsChanged bool
	// InferiorsChanged is set when processes are added, started, exited, removed or switched.
	InferiorsChanged bool
	// InferiorExited is set on =thread-group-exited when no started process is left.
	InferiorExited bool
	// FrameSelected is set from =thread-selected when it includes frame={…}
	// (CLI frame / f / up / down). Lets the UI sync Code without a Query race.
	FrameSelected *MiFrameMsg
}

// MiFrameMsg is a stack frame carried by =thread-selected (or similar).
type MiFrameMsg struct {
	Level int
	Func  string
	File  string
	Line  int
	Addr  string
}

// GdbInputState splits PTY chunks into MI lines and streams display updates.
type GdbInputState struct {
	lineBuf string
	state   GdbState
	running bool

	// Procs gets every process start, exit, run and stop; the client's tree once wired.
	Procs        *models.Session
	threadGroups map[string]int // thread id → inferior number, from =thread-created
}

// Alive reports whether a process GDB reported as started has not exited yet.
func (m *GdbInputState) Alive() bool {
	return len(m.Procs.Live()) > 0
}

// groupNum turns a thread group id ("i2") into the inferior number, 0 if it is none.
func groupNum(group string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(group, "i"))
	return n
}

var switchingInferiorRe = regexp.MustCompile(`^\[Switching to inferior (\d+) `)

func NewGdbInputState() *GdbInputState {
	return &GdbInputState{state: Done, Procs: models.NewSession()}
}

func (m *GdbInputState) Clear() {
	m.lineBuf = ""
	m.state = Done
	m.running = false
	m.threadGroups = nil
	for _, p := range m.Procs.Live() {
		m.Procs.Exited(p.ID, "")
	}
}

// PushRaw accepts raw PTY chunks, splits on '\n', and processes each complete
// MI record immediately (streams, results, async, prompt).
func (m *GdbInputState) PushRaw(data string) MiUpdate {
	var out MiUpdate
	if data == "" {
		return out
	}
	m.lineBuf += data

	for {
		i := strings.IndexByte(m.lineBuf, '\n')
		if i == -1 {
			break
		}
		line := m.lineBuf[:i]
		m.lineBuf = m.lineBuf[i+1:]
		m.consumeLine(line, &out)
	}
	out.Running = m.running
	return out
}

func (m *GdbInputState) consumeLine(line string, out *MiUpdate) {
	line = strings.TrimSpace(line)
	line = stripMILinePrefix(line)
	if line == "" {
		return
	}

	switch {
	case strings.HasPrefix(line, "~\""):
		text := decodeStreamPayload(line)
		out.DisplayLines = append(out.DisplayLines, text...)
		// The only sign of switching to an inferior that has not started.
		for _, t := range text {
			if sw := switchingInferiorRe.FindStringSubmatch(t); sw != nil {
				out.InferiorsChanged = true
				n, _ := strconv.Atoi(sw[1])
				m.Procs.SetCurrent(n)
			}
		}

	case strings.HasPrefix(line, "@\""):
		// Target stream: optional legacy paint in GDB console (:set gdbtargetprint).
		out.TargetLines = append(out.TargetLines, decodeStreamPayload(line)...)

	case strings.HasPrefix(line, "&\""):
		// Log stream: mostly CLI echo (UI already EchoSubmit). Still surface
		// Ctrl-C feedback (&"Quit\n" / &"❌️ Quit\n") and similar markers.
		for _, p := range decodeStreamPayload(line) {
			if isCtrlCQuitLog(p) {
				out.DisplayLines = append(out.DisplayLines, p)
			}
		}

	case strings.HasPrefix(line, "^error"):
		m.state = Error
		out.State = Error
		msg := ExtractMIField(line, "msg")
		out.ErrorMsg = msg
		out.DisplayLines = append(out.DisplayLines, displayLines(msg)...)

	case strings.HasPrefix(line, "^running"):
		m.state = Running
		out.State = Running
		m.running = true

	case strings.HasPrefix(line, "*running"):
		m.running = true
		if id := ExtractMIField(line, "thread-id"); id == "all" {
			m.Procs.SetState(0, models.InferiorRunning)
		} else if n := m.threadGroups[id]; n > 0 {
			m.Procs.SetState(n, models.InferiorRunning)
		}

	case strings.HasPrefix(line, "^done"), strings.HasPrefix(line, "^connected"), strings.HasPrefix(line, "^exit"):
		m.state = Done
		out.State = Done

	case strings.HasPrefix(line, "*stopped"):
		stop := MiStopMsg{
			Reason:   ExtractMIField(line, "reason"),
			ThreadId: ExtractMIField(line, "thread-id"),
			File:     ExtractMIField(line, "fullname"),
			Func:     ExtractMIField(line, "func"),
		}
		if stop.File == "" {
			stop.File = ExtractMIField(line, "file")
		}
		if ln := ExtractMIField(line, "line"); ln != "" {
			if n, err := strconv.Atoi(ln); err == nil {
				stop.Line = n
			}
		}
		out.Stopped = &stop
		// GDB selects the thread that stopped. Non-stop mode stops only that one.
		num := m.threadGroups[stop.ThreadId]
		m.Procs.SetCurrent(num)
		if ExtractMIField(line, "stopped-threads") == "all" {
			m.Procs.SetState(0, models.InferiorStopped)
		} else if num > 0 {
			m.Procs.SetState(num, models.InferiorStopped)
		}
		m.running = false
		// Inferior is no longer running — clear so a same-batch (gdb) prompt
		// does not leave State==Running and re-arm InferiorRunning (Ctrl-Z).
		m.state = Done
		out.State = Done
		// Ctrl-C / signals: ensure the classic GDB one-liner appears even when
		// ~ streams were fragmented or prefixed with a ^C PTY echo.
		if stop.Reason == "signal-received" {
			if msg := formatSignalReceived(line); msg != "" && !displayHasSignalMsg(out.DisplayLines) {
				out.DisplayLines = append(out.DisplayLines, msg)
			}
		}

	case IsMIPromptRecord(line):
		out.PromptReady = true
		out.PromptLine = line

	case strings.HasPrefix(line, "=breakpoint-created"),
		strings.HasPrefix(line, "=breakpoint-deleted"):
		out.BreakpointsChanged = true

	case strings.HasPrefix(line, "=breakpoint-modified"):
		// At a stop this is "disable N" and the like. While running it is a hit
		// count ("n"/continue), which raced -break-list and desynced the widgets.
		if !m.running {
			out.BreakpointsChanged = true
		}

	case strings.HasPrefix(line, "=thread-group-added"),
		strings.HasPrefix(line, "=thread-group-removed"):
		out.InferiorsChanged = true

	case strings.HasPrefix(line, "=thread-group-started"):
		out.InferiorsChanged = true
		m.Procs.Started(groupNum(ExtractMIField(line, "id")), ExtractMIField(line, "pid"))

	case strings.HasPrefix(line, "=thread-group-exited"):
		out.InferiorsChanged = true
		// With other processes alive the session goes on.
		m.Procs.Exited(groupNum(ExtractMIField(line, "id")), ExtractMIField(line, "exit-code"))
		if !m.Alive() {
			out.InferiorExited = true
			m.running = false
		}

	case strings.HasPrefix(line, "=thread-created"):
		if m.threadGroups == nil {
			m.threadGroups = map[string]int{}
		}
		m.threadGroups[ExtractMIField(line, "id")] = groupNum(ExtractMIField(line, "group-id"))

	case strings.HasPrefix(line, "=thread-exited"):
		delete(m.threadGroups, ExtractMIField(line, "id"))

	case strings.HasPrefix(line, "=thread-selected"):
		m.Procs.SetCurrent(m.threadGroups[ExtractMIField(line, "id")])
		// CLI frame/f/up/down emit this with frame={level=…,fullname=…,line=…}.
		if fr, ok := parseMiFrame(line); ok {
			out.FrameSelected = &fr
		}

	default:
		// make / shell write child stdout as raw PTY text — not wrapped in
		// ~/"@" streams. Paint it so the console matches classic GDB.
		// Other MI records we chose not to handle above stay silent
		// (including +download status async during load).
		if len(line) > 0 {
			switch line[0] {
			case '~', '@', '&', '^', '*', '=', '+':
				return
			}
		}
		out.DisplayLines = append(out.DisplayLines, ExpandTabs(line, 8))
	}
}

// stripMILinePrefix removes PTY echo noise glued onto MI records — especially
// Ctrl-C (\x03), which GDB prints immediately before the first ~"/&" record.
// Also peels numeric MI tokens ("42^done").
// Do not strip ESC (0x1b): make/gcc color SGR sequences must stay intact.
func stripMILinePrefix(line string) string {
	for len(line) > 0 {
		switch line[0] {
		case '~', '@', '&', '^', '*', '=', '+', '(':
			return line
		case '\x1b': // ANSI CSI/OSC — keep for console colorization
			return line
		case '\x03': // Ctrl-C echo glued onto the next MI record
			line = line[1:]
			continue
		}
		if line[0] >= '0' && line[0] <= '9' {
			i := 0
			for i < len(line) && line[i] >= '0' && line[i] <= '9' {
				i++
			}
			if i > 0 && i < len(line) {
				switch line[i] {
				case '^', '*', '=', '+':
					return line[i:]
				}
			}
			return line
		}
		// Other ASCII controls / DEL — drop and keep looking.
		if line[0] < 0x20 || line[0] == 0x7f {
			line = line[1:]
			continue
		}
		return line
	}
	return line
}

func formatSignalReceived(line string) string {
	name := ExtractMIField(line, "signal-name")
	meaning := ExtractMIField(line, "signal-meaning")
	if name == "" {
		return ""
	}
	if meaning != "" {
		return "Program received signal " + name + ", " + meaning + "."
	}
	return "Program received signal " + name + "."
}

func displayHasSignalMsg(lines []string) bool {
	for _, ln := range lines {
		if strings.Contains(ln, "received signal") {
			return true
		}
	}
	return false
}

// parseMiFrame extracts frame={…} fields from an MI record (=thread-selected, *stopped, …).
func parseMiFrame(line string) (MiFrameMsg, bool) {
	if !strings.Contains(line, "frame={") {
		return MiFrameMsg{}, false
	}
	fr := MiFrameMsg{
		Func: ExtractMIField(line, "func"),
		File: ExtractMIField(line, "fullname"),
		Addr: ExtractMIField(line, "addr"),
	}
	if fr.File == "" {
		fr.File = ExtractMIField(line, "file")
	}
	if lv := ExtractMIField(line, "level"); lv != "" {
		if n, err := strconv.Atoi(lv); err == nil {
			fr.Level = n
		}
	}
	if ln := ExtractMIField(line, "line"); ln != "" {
		if n, err := strconv.Atoi(ln); err == nil {
			fr.Line = n
		}
	}
	if fr.File == "" && fr.Func == "" && fr.Addr == "" {
		return MiFrameMsg{}, false
	}
	return fr, true
}

// Re-export MI prompt helpers from gdbforge/mitext for backend callers.
const (
	MIPromptToken    = mitext.MIPromptToken
	MIPromptLiveHost = mitext.MIPromptLiveHost
)

// IsMIPromptRecord reports whether line is GDB's MI prompt record.
func IsMIPromptRecord(line string) bool { return mitext.IsMIPromptRecord(line) }

func isCtrlCQuitLog(s string) bool {
	t := strings.TrimSpace(s)
	if t == "" {
		return false
	}
	return t == "Quit" || strings.HasSuffix(t, " Quit") || strings.Contains(t, "Quit")
}

func decodeStreamPayload(line string) []string {
	// ~"..." / @"..." / &"..."
	if len(line) < 3 || line[len(line)-1] != '"' {
		return nil
	}
	return displayLines(DecodeMIString(line[2 : len(line)-1]))
}

// displayLines splits decoded text into console rows.
func displayLines(text string) []string {
	text = ExpandTabs(text, 8)
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	// Drop a trailing empty segment from a final '\n'.
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	return parts
}
