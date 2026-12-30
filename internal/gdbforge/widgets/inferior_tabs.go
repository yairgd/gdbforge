package widgets

import (
	"slices"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/termforge"
)

// IOTab is one tab of the IO pane. ID is the GDB inferior number; LogTabID is the log.
type IOTab struct {
	ID    int
	Title string
	Out   *OutputWidget
}

// LogTabID is the tab for Lua print and gdbforge messages.
const LogTabID = 0

// InferiorTabsWidget is the IO pane: a tab bar over one terminal per inferior.
type InferiorTabsWidget struct {
	termforge.BaseWidget
	rows termforge.RowLayout

	items    []IOTab
	selected int // tab ID, so it survives a rebuild

	cols, height int  // last terminal size
	stale        bool // tabs changed: hidden terminals need that size

	// OnPick runs when the user clicks a tab; Show does not call it.
	OnPick func(id int)
}

// outputPage makes a terminal usable as termforge tab content.
type outputPage struct{ *OutputWidget }

func (outputPage) BuildLayout(termforge.Canvas) {}

func NewInferiorTabsWidget(tabs []IOTab, selected int) *InferiorTabsWidget {
	w := &InferiorTabsWidget{BaseWidget: termforge.BaseWidget{PaneName: "IO"}, selected: selected}
	w.SetTabs(tabs)
	return w
}

// SetTabs replaces the tabs. The terminals are reused, so output, scroll and input survive.
func (w *InferiorTabsWidget) SetTabs(tabs []IOTab) {
	if len(tabs) == 0 {
		return
	}
	if slices.Equal(w.items, tabs) {
		return
	}
	w.items = slices.Clone(tabs)
	if w.index(w.selected) < 0 {
		w.selected = w.items[0].ID
	}
	root := termforge.NewTabWidget(w.items[0].Title, outputPage{w.items[0].Out})
	for _, t := range w.items[1:] {
		root.AddTab(t.Title, outputPage{t.Out})
	}
	root.SetActive(w.index(w.selected))
	root.OnSwitch = func(i int) { // bar click
		w.selected = w.items[i].ID
		if w.OnPick != nil {
			w.OnPick(w.selected)
		}
	}
	w.rows = termforge.RowLayout{}
	w.rows.AddRowWidget(termforge.NewTabBarWidget(root), 1)
	w.rows.AddWidget(root)
	w.stale = true
}

func (w *InferiorTabsWidget) index(id int) int {
	return slices.IndexFunc(w.items, func(t IOTab) bool { return t.ID == id })
}

// Show selects the tab with id; an unknown id changes nothing.
func (w *InferiorTabsWidget) Show(id int) {
	if i := w.index(id); i >= 0 && id != w.selected {
		items := w.items
		w.items = nil // force the rebuild: the bar reads the index off the TabWidget
		w.selected = id
		w.SetTabs(items)
	}
}

// Selected is the ID of the tab on screen.
func (w *InferiorTabsWidget) Selected() int { return w.selected }

// Active is the terminal on screen.
func (w *InferiorTabsWidget) Active() *OutputWidget {
	if i := w.index(w.selected); i >= 0 {
		return w.items[i].Out
	}
	return nil
}

func (w *InferiorTabsWidget) Draw(c termforge.Canvas) {
	active := w.Active()
	if active == nil {
		return
	}
	active.SetFocused(w.Focused())
	w.rows.BuildLayout(c)
	w.rows.Draw(c)
	cols, rows := c.W(), c.H()-1
	if cols <= 0 || rows <= 0 || (!w.stale && cols == w.cols && rows == w.height) {
		return
	}
	w.cols, w.height, w.stale = cols, rows, false
	for _, t := range w.items {
		if t.Out != active {
			t.Out.Resize(cols, rows) // a hidden program sees the size too
		}
	}
}

// HandleEvent gives clicks on the top row to the tab bar and everything else to the terminal.
func (w *InferiorTabsWidget) HandleEvent(ev tcell.Event) {
	if m, ok := ev.(*tcell.EventMouse); ok && w.rows.HandleRowMouse(m) {
		return
	}
	if out := w.Active(); out != nil {
		out.HandleEvent(ev)
	}
}

func (w *InferiorTabsWidget) HandleFocusKey(ev *tcell.EventKey) bool {
	out := w.Active()
	return out != nil && out.HandleFocusKey(ev)
}

func (w *InferiorTabsWidget) SetMouseOrigin(screenX, screenY int) {
	if out := w.Active(); out != nil {
		out.SetMouseOrigin(screenX, screenY+1) // below the tab bar
	}
}

func (w *InferiorTabsWidget) HasTerminalSelection() bool {
	out := w.Active()
	return out != nil && out.HasTerminalSelection()
}

// Clear is :clear on the pane: only the tab on screen.
func (w *InferiorTabsWidget) Clear() {
	if out := w.Active(); out != nil {
		out.Clear()
		w.stale = true
	}
}

func (w *InferiorTabsWidget) ResetTerminalInput() {
	for _, t := range w.items {
		t.Out.ResetTerminalInput()
	}
}
