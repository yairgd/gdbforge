package parse

import "testing"

func TestParseBreakList(t *testing.T) {
	raw := `^done,BreakpointTable={body=[bkpt={number="1",enabled="y",fullname="/tmp/hello.c",line="22"},bkpt={number="2",enabled="n",fullname="/tmp/hello.c",line="10"},bkpt={number="3",enabled="y",file="util.c",line="5"}]}`
	got := ParseBreakList(raw)
	if len(got) != 3 {
		t.Fatalf("got %d, want 3", len(got))
	}
	if got[0].Number != 1 || !got[0].Enabled || got[0].Line != 22 {
		t.Fatalf("first=%+v", got[0])
	}
	if got[1].Number != 2 || got[1].Enabled {
		t.Fatalf("second should be disabled: %+v", got[1])
	}
	enabled := 0
	for _, it := range got {
		if it.Enabled {
			enabled++
		}
	}
	if enabled != 2 {
		t.Fatalf("enabled=%d", enabled)
	}
}

func TestParseBreakListCondition(t *testing.T) {
	raw := `^done,BreakpointTable={body=[bkpt={number="7",type="breakpoint",disp="keep",enabled="y",addr="0x0000000000401126",func="main",file="hello.c",fullname="/tmp/hello.c",line="22",cond="i == 3",times="0"}]}`
	got := ParseBreakList(raw)
	if len(got) != 1 {
		t.Fatalf("got %d, want 1", len(got))
	}
	if got[0].Condition != "i == 3" || !got[0].Conditional() {
		t.Fatalf("cond=%+v", got[0])
	}
}

func TestParseBreakListAddrOnly(t *testing.T) {
	raw := `^done,BreakpointTable={body=[bkpt={number="4",enabled="y",addr="0x0000000000401126",at="<main+22>"}]}`
	got := ParseBreakList(raw)
	if len(got) != 1 {
		t.Fatalf("got %d, want 1: %+v", len(got), got)
	}
	if got[0].Number != 4 || got[0].Addr != "0x401126" || got[0].File != "" {
		t.Fatalf("addr-only=%+v", got[0])
	}
}

func TestParseBreakListAllKeepsWatchpointsAndHits(t *testing.T) {
	raw := `^done,BreakpointTable={body=[bkpt={number="1",type="breakpoint",disp="del",enabled="y",addr="0x0000000000401126",func="main",file="hello.c",fullname="/tmp/hello.c",line="22",times="4"},bkpt={number="2",type="hw watchpoint",disp="keep",enabled="y",addr="",what="counter",times="1"}]}`
	if got := ParseBreakList(raw); len(got) != 1 {
		t.Fatalf("the pane parser must keep dropping watchpoints, got %d rows", len(got))
	}
	got := ParseBreakListAll(raw)
	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2", len(got))
	}
	if !got[0].Temporary || got[0].Hits != 4 || got[0].Type != "breakpoint" {
		t.Fatalf("first=%+v", got[0])
	}
	if got[1].Type != "hw watchpoint" || got[1].What != "counter" || got[1].Hits != 1 {
		t.Fatalf("second=%+v", got[1])
	}
}

// Shape recorded from GDB 18.1 (mi2): the locations follow their breakpoint without a name.
func TestParseBreakListEnabledIsTheBreakpointsOwn(t *testing.T) {
	raw := `^done,BreakpointTable={body=[` +
		`bkpt={number="1",type="breakpoint",disp="keep",enabled="y",addr="<MULTIPLE>",times="0"},` +
		`{number="1.1",enabled="n",addr="0x11b2",func="twice<int>(int)",fullname="/tmp/w.cpp",line="2"},` +
		`{number="1.2",enabled="y",addr="0x11c6",func="twice<double>(double)",fullname="/tmp/w.cpp",line="2"},` +
		`bkpt={number="2",type="breakpoint",disp="keep",enabled="n",addr="<MULTIPLE>",times="0"},` +
		`{number="2.1",enabled="y",addr="0x11b2",fullname="/tmp/w.cpp",line="3"}]}`
	got := ParseBreakList(raw)
	if len(got) != 2 {
		t.Fatalf("got %d rows, want 2: %+v", len(got), got)
	}
	if !got[0].Enabled || got[0].Line != 2 {
		t.Fatalf("one disabled location must not disable the breakpoint: %+v", got[0])
	}
	if got[1].Enabled {
		t.Fatalf("disabled breakpoint shown enabled: %+v", got[1])
	}
}
