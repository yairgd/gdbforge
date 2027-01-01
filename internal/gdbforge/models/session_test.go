package models

import (
	"testing"

	"github.com/yairgd/termforge/ptyx"
)

func openTTY(t *testing.T) *ptyx.TTY {
	t.Helper()
	tty, err := ptyx.Open()
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(tty.Close)
	return tty
}

func TestSessionRemoveKeepsOtherNumbers(t *testing.T) {
	s := NewSession()
	one, two, three := openTTY(t), openTTY(t), openTTY(t)
	s.SetTTY(1, one)
	s.SetTTY(2, two)
	s.SetTTY(3, three)
	s.Remove(2)
	if two.HasMaster() || s.TTY(2) != nil {
		t.Fatal("removed inferior's PTY must close")
	}
	if s.TTY(3) != three || !three.HasMaster() {
		t.Fatal("i3 keeps its number and terminal")
	}
	s.Remove(1)
	if s.TTY(1) != one || !one.HasMaster() {
		t.Fatal("inferior 1's terminal stays")
	}
	s.Close()
	if one.HasMaster() || three.HasMaster() {
		t.Fatal("Close must close every PTY")
	}
}
