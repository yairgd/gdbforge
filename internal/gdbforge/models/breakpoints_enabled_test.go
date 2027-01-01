package models

import "testing"

// "disable 1" typed in the console.
func TestMergeKeepsReportedDisabled(t *testing.T) {
	var b BreakpointList
	b.MergeFromGDB([]BreakInfo{{Number: 1, Enabled: true, File: "/tmp/a.c", Line: 5}})
	b.MergeFromGDB([]BreakInfo{{Number: 1, Enabled: false, File: "/tmp/a.c", Line: 5}})
	if it, _ := b.At(0); it.Enabled || it.Number != 1 {
		t.Fatalf("got %+v", it)
	}
}

// A disabled row from breakpoints.yaml, inserted and then disabled in the debugger.
func TestMergeKeepsRestoredDisabled(t *testing.T) {
	b := BreakpointList{items: []BreakInfo{{File: "/tmp/a.c", Line: 5}}}
	b.MergeFromGDB([]BreakInfo{{Number: 2, Enabled: false, File: "/tmp/a.c", Line: 5}})
	if it, _ := b.At(0); it.Enabled || it.Number != 2 || b.Len() != 1 {
		t.Fatalf("got %+v", b.Items())
	}
}

// disabledInDebugger is a list after "disable 1".
func disabledInDebugger() *BreakpointList {
	b := &BreakpointList{}
	b.MergeFromGDB([]BreakInfo{{Number: 1, File: "/tmp/a.c", Line: 5, Addr: "0x401126", Condition: "i == 3"}})
	return b
}

func TestEnableByNumber(t *testing.T) {
	for name, enable := range map[string]func(*BreakpointList) (BreakIntent, bool){
		"pane":  func(b *BreakpointList) (BreakIntent, bool) { return b.ToggleEnableAt(0) },
		"space": func(b *BreakpointList) (BreakIntent, bool) { return b.ToggleInsertClear("/tmp/a.c", 5) },
		"asm":   func(b *BreakpointList) (BreakIntent, bool) { return b.ToggleInsertClearAddr("0x401126") },
	} {
		b := disabledInDebugger()
		intent, ok := enable(b)
		it, _ := b.At(0)
		if !ok || intent.Kind != IntentEnableByNumber || intent.Number != 1 || b.Len() != 1 || !it.Enabled || it.Condition != "i == 3" {
			t.Fatalf("%s: intent=%+v rows=%+v", name, intent, b.Items())
		}
	}
}

func TestDeleteDisabledNumbered(t *testing.T) {
	b := disabledInDebugger()
	if intent, ok := b.DeleteAt(0); !ok || intent.Kind != IntentDeleteByNumber || intent.Number != 1 {
		t.Fatalf("intent=%+v", intent)
	}
	b = disabledInDebugger()
	b.MergeFromGDB(nil) // "delete 1" in the console
	if b.Len() != 0 {
		t.Fatalf("rows=%+v", b.Items())
	}
}

func TestPaneDisabledRowSurvivesRefresh(t *testing.T) {
	b := &BreakpointList{}
	b.MergeFromGDB([]BreakInfo{{Number: 1, Enabled: true, File: "/tmp/a.c", Line: 5}})
	b.ToggleEnableAt(0)
	b.MergeFromGDB(nil)
	if it, ok := b.At(0); !ok || it.Enabled || it.Number != 0 {
		t.Fatalf("rows=%+v", b.Items())
	}
}

func TestSessionBreakpointsAreCopies(t *testing.T) {
	s := NewSession()
	in := []BreakInfo{{Number: 1}}
	s.SetBreakpoints(in)
	in[0].Number = 2
	s.Breakpoints()[0].Number = 3
	if n := s.Breakpoints()[0].Number; n != 1 {
		t.Fatalf("number=%d", n)
	}
	var none *Session
	none.SetBreakpoints(in)
	if none.Breakpoints() != nil {
		t.Fatal("nil session")
	}
}
