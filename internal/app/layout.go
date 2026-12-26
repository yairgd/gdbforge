package app

import (
	"strings"

	"github.com/yairgd/gdbforge/internal/gdbforge/layout"
	"github.com/yairgd/gdbforge/internal/gdbforge/widgets"
	"github.com/yairgd/termforge"
)

// OnLayout applies a named workspace layout (:layout panels|default|classic|wide|inferiors).
// With no name, re-applies the wide (startup).
//
// :layout <name> asm attaches Assembly to that workspace:
//   - horizontal-based layouts (classic, wide) → asm to the right of Code
//   - vertical-based layouts (panels, default) → asm below Code
func (a *DebuggerApp) OnLayout(args ...any) {
	name := layout.Wide
	withAsm := false
	if len(args) > 0 {
		if s, ok := args[0].(string); ok && strings.TrimSpace(s) != "" {
			name = strings.TrimSpace(s)
		}
	}
	if len(args) > 1 {
		if s, ok := args[1].(string); ok && isAsmLayoutType(s) {
			withAsm = true
		}
	}
	a.ApplyLayout(name)
	if withAsm {
		a.attachAsmForLayout(name)
	}
	a.debugInfo.scheduleInferiors()
}

func isAsmLayoutType(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "asm" || s == "assembly"
}

// attachAsmForLayout places the dedicated asm leaf according to the named
// layout: classic/wide/panels put asm right of Code; default puts it below.
func (a *DebuggerApp) attachAsmForLayout(name string) {
	if a.layoutPrefersAsmRight(name) {
		a.SplitAsmRight()
		return
	}
	a.SplitAsmBelow()
}

// layoutPrefersAsmRight is true for layouts whose asm view should open to the
// right of Code rather than below it.
func (a *DebuggerApp) layoutPrefersAsmRight(name string) bool {
	return layout.AsmSplitRight(name)
}

func (a *DebuggerApp) layoutCompletions(prefix string, _ bool) []string {
	fields := strings.Fields(prefix)
	trailingSpace := len(prefix) > 0 && (prefix[len(prefix)-1] == ' ' || prefix[len(prefix)-1] == '\t')

	// :layout <name> <asm|assembly>
	if len(fields) >= 1 && a.State().HasLayout(fields[0]) {
		switch {
		case len(fields) == 1 && trailingSpace:
			return []string{"asm", "assembly"}
		case len(fields) >= 2 && !trailingSpace:
			last := fields[len(fields)-1]
			var out []string
			for _, n := range []string{"asm", "assembly"} {
				if strings.HasPrefix(n, last) {
					out = append(out, n)
				}
			}
			return out
		case len(fields) >= 2 && trailingSpace:
			return nil
		}
	}

	var out []string
	for _, name := range a.State().Layouts() {
		if prefix == "" || strings.HasPrefix(name, prefix) {
			out = append(out, name)
		}
	}
	return out
}

func (a *DebuggerApp) layoutCodePane() termforge.NodeWidget {
	if w := a.layoutCodeWidget(); w != nil {
		return w
	}
	if a.logoWidget != nil {
		return a.logoWidget
	}
	a.logoWidget = widgets.NewLogoWidget()
	return a.logoWidget
}

func (a *DebuggerApp) layoutCodeWidget() *widgets.CodeWidget {
	if path := a.Debug().CurrentFile(); path != "" {
		if w, _ := a.bufs.ensure(path); w != nil {
			return w
		}
	}
	return a.bufs.Primary()
}

func (a *DebuggerApp) registerLayouts() {
	for _, name := range []string{layout.Wide, layout.Panels, layout.Default, layout.Classic, layout.Inferiors} {
		a.State().RegisterLayout(name)
	}
	a.State().SetCurrentLayout(layout.Wide)
}

func (a *DebuggerApp) debugPanes(code termforge.NodeWidget) layout.Panes {
	return layout.Panes{
		Code:        code,
		GDB:         a.gdbWidget,
		Output:      a.outputWidget,
		Breakpoints: a.bpWidget,
		Threads:     a.debugInfo.ThreadWidget(),
		Callstack:   a.debugInfo.CallStackWidget(),
		Inferiors:   a.debugInfo.InferiorWidget(),
	}
}

// newStartupLayout builds the initial wide workspace.
func (a *DebuggerApp) newStartupLayout(code termforge.NodeWidget) *termforge.TileLayout {
	return layout.BuildWide(a.debugPanes(code))
}
