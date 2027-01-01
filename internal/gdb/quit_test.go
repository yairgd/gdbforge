package gdb

import (
	"strings"
	"testing"

	"github.com/yairgd/gdbforge/internal/gdbforge/models"
)

func liveGate() *QuitGate {
	procs := models.NewSession()
	procs.Started(1, "99")
	return &QuitGate{procs: procs}
}

func TestQuitGateRequestQuitConfirm(t *testing.T) {
	g := liveGate()
	if g.RequestQuit() != QuitShowConfirm || !g.Confirming() {
		t.Fatalf("alive RequestQuit: confirming=%v", g.Confirming())
	}
	if g.RequestQuit() != QuitSendQ {
		t.Fatal("second RequestQuit while confirming should send q")
	}
}

func TestQuitGateRequestQuitNoInferior(t *testing.T) {
	var g QuitGate
	if g.RequestQuit() != QuitSendQ {
		t.Fatal("no inferior should SendQ")
	}
}

func TestQuitGateSubmitAndAnswer(t *testing.T) {
	g := liveGate()
	if g.SubmitQuitCommand("break main") != QuitNoop {
		t.Fatal("non-quit should be Noop")
	}
	if g.SubmitQuitCommand("q") != QuitShowConfirm {
		t.Fatal("q should confirm")
	}
	if g.Answer("maybe") != QuitReprompt || !g.Confirming() {
		t.Fatal("bad answer should reprompt")
	}
	if g.Answer("n") != QuitSendEmpty || g.Confirming() {
		t.Fatal("n should cancel")
	}
	_ = g.SubmitQuitCommand("quit")
	if g.Answer("y") != QuitSendQuit {
		t.Fatal("y should SendQuit")
	}
}

func TestQuitGateObserveExit(t *testing.T) {
	g := liveGate()
	g.confirming = true
	g.procs.Exited(1, "0")
	g.Observe(MiUpdate{InferiorExited: true})
	if g.InferiorAlive() || g.Confirming() {
		t.Fatal("exit should clear alive/confirm")
	}
}

func TestQuitGateOneOfTwoProcessesExits(t *testing.T) {
	st := NewGdbInputState()
	g := QuitGate{procs: st.Procs}
	feed := func(s string) { g.Observe(st.PushRaw(s + "\n")) }
	feed(`=thread-group-started,id="i1",pid="10"`)
	feed(`=thread-group-started,id="i2",pid="20"`)
	// Separate reads, in GDB's order: group exit, then the stop.
	feed(`=thread-group-exited,id="i2",exit-code="0"`)
	feed(`*stopped,reason="exited-normally"`)
	if live := st.Procs.Live(); !g.InferiorAlive() || len(live) != 1 || live[0].PID != "10" {
		t.Fatalf("alive=%v live=%+v", g.InferiorAlive(), live)
	}
	feed(`=thread-group-exited,id="i1",exit-code="0"`)
	feed(`*stopped,reason="exited-normally"`)
	if g.InferiorAlive() {
		t.Fatal("the last exit must end the session")
	}
}

func TestIsQuitCmd(t *testing.T) {
	if !IsQuitCmd("q") || !IsQuitCmd("Quit") || IsQuitCmd("break") {
		t.Fatal("IsQuitCmd mismatch")
	}
}

func TestQuitConfirmLines(t *testing.T) {
	lines := QuitConfirmLines("42")
	if len(lines) < 3 || !strings.Contains(lines[2], "42") {
		t.Fatalf("lines=%v", lines)
	}
	if QuitConfirmHost == "" || len(QuitRepromptLines()) == 0 {
		t.Fatal("missing quit chrome text")
	}
}
