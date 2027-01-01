package models

import (
	"testing"
)

func TestCallStackFirstWithFile(t *testing.T) {
	var cs CallStack
	cs.Set([]StackFrame{
		{Level: 0, Func: "foo"},
		{Level: 1, Func: "main", File: "/tmp/a.c", Line: 10},
	})
	fr, ok := cs.FirstWithFile()
	if !ok || fr.File != "/tmp/a.c" || fr.Line != 10 {
		t.Fatalf("got %#v ok=%v", fr, ok)
	}
}
