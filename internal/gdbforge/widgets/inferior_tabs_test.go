package widgets

import (
	"strings"
	"testing"

	tcell "github.com/gdamore/tcell/v2"

	"github.com/yairgd/termforge"
)

func tabsFixture() (*InferiorTabsWidget, []IOTab) {
	tabs := []IOTab{
		{ID: LogTabID, Title: "log", Out: NewOutputWidget()},
		{ID: 1, Title: "i1", Out: NewOutputWidget()},
		{ID: 4, Title: "i4:worker", Out: NewOutputWidget()}, // IDs need not be contiguous
	}
	return NewInferiorTabsWidget(tabs, 1), tabs
}

func drawTabs(w *InferiorTabsWidget, cols, rows int) *termforge.Grid {
	g := termforge.NewGrid(cols, rows)
	w.Draw(termforge.NewCanvas(g).WithRect(termforge.NewRect(0, 0, cols, rows)))
	return g
}

func screenRow(g *termforge.Grid, y int) string {
	var b strings.Builder
	for x := range g.Cells {
		if r := g.Cells[x][y].Rune; r != 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func TestInferiorTabsKeepSelectionAndOutput(t *testing.T) {
	w, tabs := tabsFixture()
	w.Show(4)
	tabs[2].Out.AppendHostLine("from four")

	tabs = append(tabs, IOTab{ID: 7, Title: "i7", Out: NewOutputWidget()})
	w.SetTabs(tabs)
	if w.Selected() != 4 || w.Active() != tabs[2].Out {
		t.Fatalf("selected %d after rebuild", w.Selected())
	}
	s := drawTabs(w, 60, 6)
	if got := screenRow(s, 0); !strings.Contains(got, "3 i4:worker") {
		t.Fatalf("bar: %q", got)
	}
	if got := screenRow(s, 1); !strings.Contains(got, "from four") {
		t.Fatalf("output lost: %q", got)
	}
	// Hidden terminals got the size of the area below the bar.
	if o := tabs[0].Out; o.cols != 60 || o.rows != 5 {
		t.Fatalf("hidden size %dx%d", o.cols, o.rows)
	}

	w.SetTabs(tabs[:2]) // the selected tab is gone
	if w.Selected() != LogTabID {
		t.Fatalf("selected %d", w.Selected())
	}
}

func TestInferiorTabsBarClick(t *testing.T) {
	w, _ := tabsFixture()
	s := drawTabs(w, 60, 6)
	x := strings.Index(screenRow(s, 0), "log")
	w.HandleEvent(tcell.NewEventMouse(x, 0, tcell.ButtonPrimary, 0))
	w.HandleEvent(tcell.NewEventMouse(x, 0, tcell.ButtonNone, 0))
	if w.Selected() != LogTabID {
		t.Fatalf("selected %d", w.Selected())
	}
}

func TestInferiorTabsResizeHiddenOnChangeOnly(t *testing.T) {
	w, tabs := tabsFixture()
	drawTabs(w, 60, 6)
	hidden := tabs[0].Out
	hidden.cols = 1 // marker
	drawTabs(w, 60, 6)
	if hidden.cols != 1 {
		t.Fatal("resized without a size change")
	}
	drawTabs(w, 70, 6)
	if hidden.cols != 70 {
		t.Fatalf("cols %d", hidden.cols)
	}
}

func TestInferiorTabsForwardKeysAndMouse(t *testing.T) {
	w, tabs := tabsFixture()
	var sent []string
	for _, tab := range tabs {
		name := tab.Title
		tab.Out.term.Controller().SetInputHandler(func(b []byte) error {
			sent = append(sent, name+":"+string(b))
			return nil
		})
	}
	w.HandleEvent(tcell.NewEventKey(tcell.KeyRune, 'x', 0))
	if len(sent) != 1 || sent[0] != "i1:x" {
		t.Fatalf("keys: %v", sent)
	}
	tabs[1].Out.AppendHostLine("hello")
	drawTabs(w, 60, 6)
	// Double-click on the first text row, one below the pane origin because of the bar.
	w.SetMouseOrigin(0, 0)
	for range 2 {
		w.HandleEvent(tcell.NewEventMouse(1, 1, tcell.ButtonPrimary, 0))
		w.HandleEvent(tcell.NewEventMouse(1, 1, tcell.ButtonNone, 0))
	}
	if !w.HasTerminalSelection() {
		t.Fatal("no selection: wrong mouse origin")
	}
}

func TestInferiorTabsPickOnClickOnly(t *testing.T) {
	w, _ := tabsFixture()
	var picked []int
	w.OnPick = func(id int) { picked = append(picked, id) }
	w.Show(4)
	g := drawTabs(w, 60, 6)
	x := strings.Index(screenRow(g, 0), "2 i1")
	w.HandleEvent(tcell.NewEventMouse(x, 0, tcell.ButtonPrimary, 0))
	w.HandleEvent(tcell.NewEventMouse(x, 0, tcell.ButtonNone, 0))
	if len(picked) != 1 || picked[0] != 1 {
		t.Fatalf("picked %v", picked)
	}
}
