package widgets

import (
	"slices"
	"strings"
	"testing"

	tcell "github.com/gdamore/tcell/v2"
	"github.com/yairgd/gdbforge/internal/gdbforge/events"
	"github.com/yairgd/gdbforge/internal/gdbforge/models"
	"github.com/yairgd/termforge"
	"github.com/yairgd/termforge/platform"
)

func testInferiors(current int) []models.InferiorInfo {
	items := []models.InferiorInfo{
		{ID: 1, PID: "14446", Executable: "/tmp/controller", State: models.InferiorStopped, File: "/src/ctl.c", Line: 3},
		{ID: 2, PID: "14449", Executable: "/tmp/worker_0", State: models.InferiorStopped, File: "worker.c", Line: 4},
		{ID: 3, Executable: "worker_1", State: models.InferiorNotRun},
		{ID: 4, State: models.InferiorExited, ExitCode: "010"},
	}
	for i := range items {
		items[i].Current = items[i].ID == current
	}
	return items
}

func TestInferiorWidgetSetItems(t *testing.T) {
	w := NewInferiorWidget()
	if got := w.LinesForTest(); len(got) != 1 || strings.TrimRight(got[0], " ") != "no inferiors" {
		t.Fatalf("empty=%q", got)
	}
	w.SetItems(testInferiors(2))
	want := []string{
		"  1  14446  controller  stopped  ctl.c:3",
		"> 2  14449  worker_0  stopped  worker.c:4",
		"  3  -  worker_1  not run  -",
		"  4  -  -  exited 8  -",
	}
	if got := w.LinesForTest(); !slices.Equal(got, want) {
		t.Fatalf("lines=%q", got)
	}
}

func TestInferiorWidgetSelectionFollowsCurrent(t *testing.T) {
	w := NewInferiorWidget()
	w.SetItems(testInferiors(2))
	if w.SelectedRow() != 1 {
		t.Fatalf("initial=%d", w.SelectedRow())
	}
	w.SetSelectedRow(2)
	w.SetItems(testInferiors(2))
	if w.SelectedRow() != 2 {
		t.Fatalf("same current moved selection to %d", w.SelectedRow())
	}
	w.SetItems(testInferiors(1))
	if w.SelectedRow() != 0 {
		t.Fatalf("new current: selection=%d", w.SelectedRow())
	}
}

func TestInferiorWidgetMoveDoesNotActivate(t *testing.T) {
	ctx := testWidgetCtx()
	var got []int
	platform.Subscribe(ctx.Bus, func(msg events.InferiorActivateMsg) { got = append(got, msg.Inferior.ID) })

	w := NewInferiorWidget()
	w.Ctx = ctx
	w.SetFocused(true)
	w.SetItems(testInferiors(1))
	w.HandleEvent(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModNone))
	w.HandleEvent(tcell.NewEventMouse(0, 0, tcell.WheelDown, tcell.ModNone))
	if w.SelectedRow() != 2 || len(got) != 0 {
		t.Fatalf("row=%d activated=%v", w.SelectedRow(), got)
	}
	w.HandleEvent(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
	if !slices.Equal(got, []int{3}) {
		t.Fatalf("enter activated=%v", got)
	}
}

func TestInferiorWidgetClickActivates(t *testing.T) {
	ctx := testWidgetCtx()
	var got []int
	platform.Subscribe(ctx.Bus, func(msg events.InferiorActivateMsg) { got = append(got, msg.Inferior.ID) })

	w := NewInferiorWidget()
	w.Ctx = ctx
	w.SetItems(testInferiors(1))
	g := termforge.NewGrid(60, 10)
	w.Draw(termforge.NewCanvas(g).WithRect(termforge.NewRect(0, 0, 60, 10)))
	// Screen row 0 is the header, so row 2 is inferior 2.
	w.HandleEvent(tcell.NewEventMouse(3, 2, tcell.ButtonPrimary, tcell.ModNone))
	w.HandleEvent(tcell.NewEventMouse(3, 2, tcell.ButtonNone, tcell.ModNone))
	if !slices.Equal(got, []int{2}) {
		t.Fatalf("click activated=%v", got)
	}
}

func TestInferiorWidgetRestart(t *testing.T) {
	w := NewInferiorWidget()
	w.SetItems([]models.InferiorInfo{{ID: 1, Current: true}, {ID: 2}})
	var got []int
	platform.Subscribe(w.Ctx.Bus, func(m events.InferiorRestartMsg) { got = append(got, m.Inferior.ID) })
	w.HandleEvent(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModNone))
	if len(got) != 1 || got[0] != 1 {
		t.Fatalf("r restarts the selected row, got %v", got)
	}
}
