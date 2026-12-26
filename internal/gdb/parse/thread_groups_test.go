package parse

import (
	"testing"

	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

// Shapes recorded from GDB 18.1.
func TestParseThreadGroups(t *testing.T) {
	raw := `14^done,groups=[{id="i1",type="process",pid="100",executable="/x/w",cores=["1"],threads=[{id="1",target-id="Thread 0x1 (LWP 100)",name="w",frame={level="0",addr="0x1",func="main",args=[],file="w.c",fullname="/x/w.c",line="4",arch="i386:x86-64"},state="stopped",core="1"},{id="2",target-id="Thread 0x2 (LWP 101)",name="w",state="running",core="2"}]},{id="i2",type="process",exit-code="03",executable="/x/w",threads=[]},{id="i3",type="process",executable="/x/w",threads=[]},{id="i4",type="process",threads=[]},{id="i5",type="process",pid="200",executable="/x/w",threads=[{id="3",target-id="Thread 0x3 (LWP 200)",name="w",state="running",core="3"}]}]` + "\n(gdb) \n"
	got, ok := ParseThreadGroups(raw)
	if !ok || len(got) != 5 {
		t.Fatalf("ok=%v got %+v", ok, got)
	}
	want := []models.InferiorInfo{
		{ID: 1, PID: "100", Executable: "/x/w", State: models.InferiorStopped, ThreadID: "1", File: "/x/w.c", Line: 4, Func: "main"},
		{ID: 2, Executable: "/x/w", State: models.InferiorExited, ExitCode: "03"},
		{ID: 3, Executable: "/x/w", State: models.InferiorNotRun},
		{ID: 4, State: models.InferiorNotRun},
		{ID: 5, PID: "200", Executable: "/x/w", State: models.InferiorRunning, ThreadID: "3"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d: got %+v want %+v", i, got[i], want[i])
		}
	}
	if _, ok := ParseThreadGroups(`^error,msg="x"`); ok {
		t.Fatal("error reply must not parse")
	}
}
