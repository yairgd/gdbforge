package backend

import (
	"context"
	"slices"
	"strings"
	"testing"
)

type scriptQuerier struct {
	sent    []string
	threads []string // successive -thread-info answers
}

func (s *scriptQuerier) Query(_ context.Context, cmd string) (string, error) {
	s.sent = append(s.sent, cmd)
	switch {
	case strings.HasPrefix(cmd, "-data-evaluate"):
		return `^done,value="1"`, nil
	case cmd == "-thread-info":
		id := s.threads[0]
		s.threads = s.threads[1:]
		return `^done,current-thread-id="` + id + `"`, nil
	}
	return "^done", nil
}

func TestAssignInferiorTTYRestoresSelection(t *testing.T) {
	q := &scriptQuerier{threads: []string{"3", "1"}}
	if err := (&GDBBackend{}).AssignInferiorTTY(context.Background(), q, 2, "/dev/pts/9"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`-data-evaluate-expression "$_inferior"`, "-thread-info",
		"-inferior-tty-set --thread-group i2 /dev/pts/9",
		"-list-features --thread-group i1", "-thread-info", "-thread-select 3",
	}
	if !slices.Equal(q.sent, want) {
		t.Fatalf("sent %q", q.sent)
	}
}
