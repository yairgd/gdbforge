package mcp

import (
	"context"
	"testing"
	"time"

	"github.com/yairgd/termforge/ptyx"
)

// A quitting GDB sends no reply: Close must free the write lock for the session teardown.
func TestCloseCancelsQueryInFlight(t *testing.T) {
	tty, err := ptyx.Open()
	if err != nil {
		t.Skip(err)
	}
	defer tty.Close()
	s := NewGdbMcpService(tty, nil)
	done := make(chan error, 1)
	go func() {
		_, err := s.QueryToken(context.Background(), "-list-thread-groups", time.Minute)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	s.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("query still waiting after Close")
	}
}
