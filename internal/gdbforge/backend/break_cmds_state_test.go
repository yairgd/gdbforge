package backend

import (
	"testing"

	"github.com/yairgd/gdbforge/internal/dlv"
)

func TestBreakStateNum(t *testing.T) {
	for got, want := range map[string]string{
		BreakEnableNum(GDB, 2):                   "enable 2",
		BreakDisableNum(GDB, 2):                  "disable 2",
		dlv.MapBreakCmd(BreakEnableNum(DLV, 2)):  "toggle 2",
		dlv.MapBreakCmd(BreakDisableNum(DLV, 2)): "toggle 2",
	} {
		if got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}
