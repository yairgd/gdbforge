package mcp

import (
	"context"
	"testing"

	"github.com/yairgd/gdbforge/internal/gdb"
	"github.com/yairgd/termforge/ptyx"
)

// A background refresh can still be querying while its session closes.
func TestQueryAfterClientClose(t *testing.T) {
	tty, err := ptyx.Start([]string{"cat"}, ptyx.Options{})
	if err != nil {
		t.Skip(err)
	}
	cl := &gdb.GDBClient{TTY: tty}
	s := NewGdbMcpService(cl, nil)
	cl.Close()
	cl.Close()
	if raw, _ := s.Query(context.Background(), "-thread-info"); raw != "" {
		t.Fatalf("reply from a closed session: %q", raw)
	}
	if _, err := s.QueryToken(context.Background(), "-thread-info", 0); err == nil {
		t.Fatal("token query on a closed session must fail")
	}
}
